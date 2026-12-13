//! Minimal audio player bridge for the Go TUI.
//! Reads JSON commands from stdin, plays Spotify or Plex audio, outputs events on stderr.
//!
//! Commands (one JSON per line on stdin):
//!   {"cmd":"play","token":"...","track_id":"..."}
//!   {"cmd":"plex","url":"...","token":"...","value":75}
//!   {"cmd":"pause"}
//!   {"cmd":"resume"}
//!   {"cmd":"stop"}
//!   {"cmd":"seek","position_ms":12345}
//!   {"cmd":"volume","value":75}
//!
//! Events (one JSON per line on stderr):
//!   {"event":"loading","track_id":"..."}
//!   {"event":"playing","position_ms":0}
//!   {"event":"paused","position_ms":12345}
//!   {"event":"position","position_ms":12345}
//!   {"event":"stopped"}
//!   {"event":"end_of_track"}
//!   {"event":"error","message":"..."}

use std::io::{self, BufRead, Write};
use std::sync::{Arc, RwLock};

use audio_engine::spectrum::SpectrumData;
use audio_engine::{plex::PlexPlayer, AudioEvent, AudioPlayer};
use serde::{Deserialize, Serialize};
use std::sync::atomic::Ordering::Relaxed;
use tokio::sync::mpsc;

#[derive(Deserialize)]
struct Command {
    cmd: String,
    #[serde(default)]
    token: String,
    #[serde(default)]
    url: String,
    #[serde(default)]
    track_id: String,
    #[serde(default)]
    fade_ms: u32,
    #[serde(default)]
    position_ms: u32,
    #[serde(default)]
    value: u8,
    #[serde(default)]
    gains: Option<[i8; 10]>,
}

#[derive(Serialize, Default)]
struct EventOut {
    event: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    track_id: Option<String>,
    #[serde(skip_serializing_if = "Option::is_none")]
    position_ms: Option<u32>,
    #[serde(skip_serializing_if = "Option::is_none")]
    message: Option<String>,
}

fn emit(ev: EventOut) {
    if let Ok(json) = serde_json::to_string(&ev) {
        let stderr = io::stderr();
        let mut lock = stderr.lock();
        let _ = lock.write_all(json.as_bytes());
        let _ = lock.write_all(b"\n");
    }
}

fn is_silent(data: &SpectrumData) -> bool {
    data.energy < 1e-4
        && data.beat_intensity < 1e-4
        && !data.beat
        && data.bpm == 0.
        && data.vocal.map_or(true, |v| v.level < 1e-4)
        && data
            .percussion
            .map_or(true, |p| p.low < 1e-4 && p.mid < 1e-4 && p.high < 1e-4)
        && data.magnitudes.iter().all(|&m| m < 1e-4)
        && data.scope.iter().all(|&[l, r]| l == 0 && r == 0)
}

// Write compact spectrum JSON into a reused buffer: avoids per-frame Vec clones,
// cuts JSON payload ~60% (192 scope pairs, 4-decimal floats), and emits in one syscall.
fn emit_spectrum(buf: &mut Vec<u8>, data: &SpectrumData) {
    buf.clear();
    let _ = write!(buf, "{{\"event\":\"spectrum\",\"magnitudes\":[");
    for (i, &m) in data.magnitudes.iter().enumerate() {
        if i > 0 {
            buf.push(b',');
        }
        if m <= 0.0001 {
            buf.push(b'0');
        } else {
            let _ = write!(buf, "{m:.4}");
        }
    }
    let _ = write!(buf, "],\"scope\":[");
    const SCOPE_OUT: usize = 192;
    let src_len = data.scope.len();
    if src_len > 0 {
        for i in 0..SCOPE_OUT {
            if i > 0 {
                buf.push(b',');
            }
            let [l, r] = data.scope[i * src_len / SCOPE_OUT];
            let _ = write!(buf, "[{l},{r}]");
        }
    }
    let _ = write!(
        buf,
        "],\"bass\":{:.4},\"mids\":{:.4},\"highs\":{:.4},\"energy\":{:.4},\"beat\":{},\"beat_intensity\":{:.4},\"bpm\":{:.2}",
        data.bands.bass,
        data.bands.mids,
        data.bands.highs,
        data.energy,
        data.beat,
        data.beat_intensity,
        data.bpm
    );
    if let Some(v) = data.vocal {
        let _ = write!(
            buf,
            ",\"vocal\":{{\"level\":{:.4},\"pitch\":{:.2}}}",
            v.level, v.pitch
        );
    }
    if let Some(p) = data.percussion {
        let _ = write!(
            buf,
            ",\"percussion\":{{\"low\":{:.4},\"mid\":{:.4},\"high\":{:.4}}}",
            p.low, p.mid, p.high
        );
    }
    buf.extend_from_slice(b"}\n");
    let stderr = io::stderr();
    let mut lock = stderr.lock();
    let _ = lock.write_all(buf);
}

#[tokio::main]
async fn main() {
    #[cfg(target_os = "linux")]
    let _ = rustls::crypto::aws_lc_rs::default_provider().install_default();

    // Initialize env_logger so librespot's log:: macros actually emit to
    // stderr. Without this, every librespot error/warning was silently
    // swallowed, leaving us with an empty bridge.log and nothing to
    // diagnose from. Default to warn so we don't spam users; callers
    // can override with RUST_LOG.
    env_logger::Builder::from_env(env_logger::Env::default().default_filter_or("warn"))
        .target(env_logger::Target::Stderr)
        .init();

    let (cmd_tx, mut cmd_rx) = mpsc::unbounded_channel::<Command>();

    // Read commands from stdin in a blocking thread
    std::thread::spawn(move || {
        let stdin = io::stdin();
        for line in stdin.lock().lines() {
            match line {
                Ok(line) if !line.trim().is_empty() => {
                    if let Ok(cmd) = serde_json::from_str::<Command>(&line) {
                        if cmd_tx.send(cmd).is_err() {
                            break;
                        }
                    }
                }
                Err(_) => break,
                _ => {}
            }
        }
    });

    let mut plex: Option<PlexPlayer> = None;
    let mut player: Option<AudioPlayer> = None;
    let mut event_rx: Option<mpsc::UnboundedReceiver<AudioEvent>> = None;
    let mut spectrum: Option<Arc<RwLock<SpectrumData>>> = None;
    let mut spec_buf = Vec::with_capacity(6144);
    let mut sent_silence = false;

    // Spectrum at ~60Hz. The FFT thread analyses at ~172Hz; emitting at 60Hz
    // gives the renderer smooth, beat-accurate motion (10Hz aliased away every
    // transient). Spectrum frames are no longer mirrored to the debug log, so
    // this rate doesn't bloat it.
    let mut spectrum_interval = tokio::time::interval(tokio::time::Duration::from_millis(16));

    loop {
        tokio::select! {
            _ = spectrum_interval.tick() => {
                if let Some(p) = &mut plex {
                    match p.poll() {
                        Ok(Some((event, position_ms))) => {
                            if event == "end_of_track" {
                                plex = None;
                                spectrum = None;
                            }
                            emit(EventOut {event:event.into(),position_ms:Some(position_ms),..Default::default()});
                        }
                        Err(reason) => {
                            plex = None;
                            spectrum = None;
                            emit(EventOut {event:"error".into(), message:Some(reason.into()),..Default::default()});
                        }
                        _ => {}
                    }
                }
                if let Some(ref spec) = spectrum {
                    if let Ok(data) = spec.read() {
                        let silent = is_silent(&data);
                        if silent && sent_silence {
                            continue;
                        }
                        sent_silence = silent;
                        let snap = data.clone();
                        // A slow terminal must never stall the analyzer.
                        drop(data);
                        emit_spectrum(&mut spec_buf, &snap);
                    }
                }
            }
            command = cmd_rx.recv() => {
                let Some(cmd) = command else { break };
                if let Some(gains) = cmd.gains { audio_engine::equalizer::set(gains); }
                if cmd.cmd == "plex" || cmd.cmd == "pcm" {
                    event_rx = None;
                    if let Some(p) = player.take() { p.stop(); }
                    let spec = Arc::new(RwLock::new(SpectrumData::default()));
                    spectrum = None;
                    use audio_engine::plex::Input;
                    let input = if cmd.cmd=="plex" {Input::Plex(cmd.url,cmd.token)} else { Input::Pcm };
                    match PlexPlayer::start(input, cmd.value, cmd.position_ms, spec.clone(),plex.take(),cmd.fade_ms) {
                        Ok(p) => {
                            plex = Some(p);
                            spectrum = Some(spec);
                            sent_silence = false;
                        }
                        Err(reason) => emit(EventOut {event:"error".into(), message:Some(reason.into()),..Default::default()}),
                    }
                    continue;
                }
                if let Some(p) = &plex {
                    match cmd.cmd.as_str() {
                        "pause" => p.clock.paused.store(true, Relaxed),
                        "resume" => p.clock.paused.store(false, Relaxed),
                        "volume" => p.clock.volume.store(cmd.value.min(100) as u32,Relaxed),
                        "stop" | "play" => {
                            plex = None;
                            spectrum = None;
                            if cmd.cmd == "stop" { emit(EventOut {event:"stopped".into(),..Default::default()}); }
                        }
                        _ => {}
                    }
                }
                match cmd.cmd.as_str() {
                    "play" => {
                        // Create player if needed
                        if player.is_none() && !cmd.token.is_empty() {
                            let cache_dir = dirs::cache_dir().map(|d| d.join("musicTUI"));
                            match AudioPlayer::new(&cmd.token, cache_dir).await {
                                Ok((p, rx, spec)) => {
                                    player = Some(p);
                                    event_rx = Some(rx);
                                    spectrum = Some(spec);
                                    sent_silence = false;
                                }
                                Err(e) => {
                                    emit(EventOut {
                                        event: "error".into(),
                                        message: Some(format!("Failed to init player: {}", e)),
                                        ..Default::default()
                                    });
                                    continue;
                                }
                            }
                        }
                        if let Some(ref p) = player {
                            emit(EventOut { event: "loading".into(), track_id: Some(cmd.track_id.clone()), ..Default::default() });
                            p.set_volume_percent(cmd.value);
                            if let Err(e) = p.load_track(&cmd.track_id, true, cmd.position_ms) {
                                emit(EventOut { event: "error".into(), message: Some(e.to_string()), ..Default::default() });
                            }
                        }
                    }
                    "pause" => {
                        if let Some(ref p) = player { p.pause(); }
                    }
                    "resume" => {
                        if let Some(ref p) = player { p.play(); }
                    }
                    "stop" => {
                        if let Some(ref p) = player { p.stop(); }
                    }
                    "seek" => {
                        if let Some(ref p) = player { p.seek(cmd.position_ms); }
                    }
                    "volume" => {
                        if let Some(ref p) = player { p.set_volume_percent(cmd.value); }
                    }
                    _ => {}
                }
            }
            Some(ev) = async { match event_rx.as_mut() { Some(rx) => rx.recv().await, None => std::future::pending().await } } => {
                match ev {
                    AudioEvent::Loading => emit(EventOut { event: "loading".into(), ..Default::default() }),
                    AudioEvent::Playing { position_ms } => emit(EventOut { event: "playing".into(), position_ms: Some(position_ms), ..Default::default() }),
                    AudioEvent::Paused { position_ms } => emit(EventOut { event: "paused".into(), position_ms: Some(position_ms), ..Default::default() }),
                    AudioEvent::PositionChanged { position_ms } => emit(EventOut { event: "position".into(), position_ms: Some(position_ms), ..Default::default() }),
                    AudioEvent::Stopped => emit(EventOut { event: "stopped".into(), ..Default::default() }),
                    AudioEvent::EndOfTrack => emit(EventOut { event: "end_of_track".into(), ..Default::default() }),
                    AudioEvent::Unavailable { track_id } => emit(EventOut { event: "error".into(), message: Some(format!("Unavailable: {}", track_id)), ..Default::default() }),
                }
            }
            else => break,
        }
    }
}
