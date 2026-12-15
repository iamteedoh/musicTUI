// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI Plex player
// ## Date Created: 2026-12-12
// ## Description: Stream authenticated audio parts into the shared monitor.

use crate::sink::{output, Clock, Frame, RATE};
use crate::SpectrumData;
use reqwest::{
    blocking::{Client, Response},
    redirect::Policy,
    StatusCode,
};
use ringbuf::{traits::*, HeapProd};
use rodio::{
    conversions::{ChannelCountConverter, SampleRateConverter},
    Decoder, OutputStream, Source,
};
use std::io::{self, Read, Seek, SeekFrom};
use std::sync::atomic::AtomicBool;
use std::sync::{atomic::Ordering::Relaxed, mpsc, Arc, RwLock};
use std::time::{Duration, Instant};

// A seekable, bounded-memory stream for containers with indexes at EOF.
// Never print an HTTP error, credential, or user-supplied server address.
struct Part {
    client: Client,
    url: String,
    token: String,
    response: Response,
    pos: u64,
    size: Option<u64>,
    interrupted: Arc<AtomicBool>,
}

impl Part {
    fn open(url: String, token: String) -> Result<Self, &'static str> {
        #[cfg(target_os = "linux")]
        let _ = rustls::crypto::aws_lc_rs::default_provider().install_default();

        // Use connect + read timeouts instead of a total-request timeout so
        // long tracks throttled by ring-buffer backpressure never expire mid-song.
        let client = Client::builder()
            .redirect(Policy::none())
            .connect_timeout(Duration::from_secs(10))
            .tcp_keepalive(Duration::from_secs(30))
            .build()
            .map_err(|_| "Cannot initialize Plex connection")?;
        let response = client
            .get(&url)
            .header("X-Plex-Token", &token)
            .send()
            .map_err(|_| "Cannot reach Plex server")?;
        if response.status() != StatusCode::OK {
            return Err("Plex refused playback. Check the token and library access.");
        }
        let size = response.content_length();
        Ok(Self {
            client,
            url,
            token,
            response,
            pos: 0,
            size,
            interrupted: Arc::default(),
        })
    }

    fn reconnect(&mut self) -> io::Result<()> {
        let resp = self
            .client
            .get(&self.url)
            .header("X-Plex-Token", &self.token)
            .header("Range", format!("bytes={}-", self.pos))
            .send()
            .map_err(|_| io::ErrorKind::ConnectionAborted)?;
        if resp.status() != StatusCode::PARTIAL_CONTENT
            && !(self.pos == 0 && resp.status() == StatusCode::OK)
        {
            return Err(io::ErrorKind::ConnectionReset.into());
        }
        self.response = resp;
        Ok(())
    }
}

impl Read for Part {
    fn read(&mut self, buf: &mut [u8]) -> io::Result<usize> {
        if buf.is_empty() {
            return Ok(0);
        }
        for attempt in 0..3 {
            match self.response.read(buf) {
                Ok(0) => {
                    if self.size.is_some_and(|size| self.pos < size) {
                        if attempt < 2 && self.pos > 0 && self.reconnect().is_ok() {
                            continue;
                        }
                        self.interrupted.store(true, Relaxed);
                    }
                    return Ok(0);
                }
                Ok(n) => {
                    self.pos += n as u64;
                    return Ok(n);
                }
                Err(err) => {
                    if attempt < 2 && self.pos > 0 {
                        std::thread::sleep(Duration::from_millis(150 * (attempt as u64 + 1)));
                        if self.reconnect().is_ok() {
                            continue;
                        }
                    }
                    self.interrupted.store(true, Relaxed);
                    return Err(err);
                }
            }
        }
        self.interrupted.store(true, Relaxed);
        Err(io::ErrorKind::ConnectionAborted.into())
    }
}

impl Seek for Part {
    fn seek(&mut self, from: SeekFrom) -> io::Result<u64> {
        let pos = match from {
            SeekFrom::Start(p) => Some(p),
            SeekFrom::Current(d) => self.pos.checked_add_signed(d),
            SeekFrom::End(d) => self.size.and_then(|s| s.checked_add_signed(d)),
        }
        .ok_or(io::ErrorKind::InvalidInput)?;
        if pos != self.pos {
            let resp = self
                .client
                .get(&self.url)
                .header("X-Plex-Token", &self.token)
                .header("Range", format!("bytes={pos}-"))
                .send()
                .map_err(|_| io::ErrorKind::ConnectionAborted)?;
            if resp.status() != StatusCode::PARTIAL_CONTENT
                && !(pos == 0 && resp.status() == StatusCode::OK)
            {
                return Err(io::ErrorKind::Unsupported.into());
            }
            self.response = resp;
            self.pos = pos;
        }
        Ok(pos)
    }
}

fn open_source(
    url: String,
    token: String,
) -> Result<(Decoder<Part>, Arc<AtomicBool>), &'static str> {
    let part = Part::open(url, token)?;
    let interrupted = part.interrupted.clone();
    let mut builder = Decoder::builder();
    if let Some(size) = part.size {
        builder = builder.with_byte_len(size).with_seekable(true);
    }
    if let Some((_, ext)) = part.url.rsplit_once('.') {
        builder = builder.with_hint(ext);
    }
    let source = builder
        .with_data(part)
        .build()
        .map_err(|_| "Cannot decode this Plex audio format")?;
    Ok((source, interrupted))
}

fn decode(
    url: String,
    token: String,
    mut tx: HeapProd<Frame>,
    start_ms: u32,
) -> Result<u64, &'static str> {
    let (mut source, mut interrupted) = open_source(url.clone(), token.clone())?;
    if start_ms > 0
        && source
            .try_seek(Duration::from_millis(start_ms.into()))
            .is_err()
    {
        // Some containers cannot seek or the server lacks range support.
        // Reopen at zero and skip on the decoder thread, never on output.
        (source, interrupted) = open_source(url, token)?;
        let frames = u64::from(source.sample_rate()) * u64::from(start_ms) / 1000;
        let mut samples = frames * u64::from(source.channels());
        while samples > 0 {
            if !tx.read_is_held() {
                return Ok(0);
            }
            let n = samples.min(4096);
            if source.nth(n as usize - 1).is_none() {
                return Err("Saved position is beyond the end of the song");
            }
            samples -= n;
        }
    }
    // A Vorbis setup packet may have zero samples. UniformSourceIterator
    // treats that first span as EOF. Convert the whole track continuously
    // to retain resampler phase across decoder packet boundaries.
    let (rate, channels) = (source.sample_rate(), source.channels());
    let converted = SampleRateConverter::new(source, rate, RATE, channels);
    let mut pcm = ChannelCountConverter::new(converted, channels, 2);
    let mut total = 0;
    let mut chunk = [[0.; 2]; 1024];
    while tx.read_is_held() {
        let mut count = 0;
        for frame in &mut chunk {
            let (Some(l), Some(r)) = (pcm.next(), pcm.next()) else {
                break;
            };
            *frame = [l, r];
            count += 1;
        }
        if count == 0 {
            break;
        }
        let mut left = &chunk[..count];
        while !left.is_empty() {
            if !tx.read_is_held() {
                return Ok(total);
            }
            left = &left[tx.push_slice(left)..];
            if !left.is_empty() {
                std::thread::sleep(Duration::from_millis(5));
            }
        }
        total += count as u64;
    }
    if interrupted.load(Relaxed) {
        return Err("Plex stream interrupted. Check the connection.");
    }
    if total == 0 {
        return Err("Plex sent no playable audio");
    }
    Ok(total)
}

pub enum Input {
    Plex(String, String),
    Pcm,
}

// The desktop supervises the network reader and FFmpeg. Only decoded
// stereo samples reach this dedicated bridge via an inherited pipe.
fn read_pcm(mut tx: HeapProd<Frame>) -> Result<u64, &'static str> {
    let mut input = std::io::BufReader::with_capacity(
        64 * 1024,
        std::fs::File::open("/dev/fd/3").map_err(|_| "Audio pipe unavailable")?,
    );
    let mut total = 0;
    let mut raw = [0u8; 4096];
    let mut carry = 0usize;
    let mut chunk = [[0.; 2]; 512];
    while tx.read_is_held() {
        let read = match input.read(&mut raw[carry..]) {
            Ok(0) => break,
            Ok(n) => n + carry,
            Err(e) if e.kind() == io::ErrorKind::Interrupted => continue,
            Err(_) => break,
        };
        let frames = read / 8;
        let used = frames * 8;
        for (dst, src) in chunk[..frames].iter_mut().zip(raw[..used].chunks_exact(8)) {
            *dst = [
                f32::from_le_bytes(src[..4].try_into().unwrap()),
                f32::from_le_bytes(src[4..].try_into().unwrap()),
            ];
        }
        carry = read - used;
        if carry > 0 {
            raw.copy_within(used..read, 0);
        }
        if frames == 0 {
            continue;
        }
        let mut left = &chunk[..frames];
        while !left.is_empty() && tx.read_is_held() {
            left = &left[tx.push_slice(left)..];
            if !left.is_empty() {
                std::thread::sleep(Duration::from_millis(4));
            }
        }
        total += frames as u64;
    }
    if total == 0 {
        Err("No playable audio received")
    } else {
        Ok(total)
    }
}

pub struct PlexPlayer {
    device: OutputStream,
    pub clock: Arc<Clock>,
    finished: mpsc::Receiver<Result<u64, &'static str>>,
    total: Option<u64>,
    reported_playing: bool,
    start_ms: u32,
    last_ms: u32,
    drained: Option<Instant>,
}

impl PlexPlayer {
    pub fn start(
        source: Input,
        volume: u8,
        start_ms: u32,
        spectrum: Arc<RwLock<SpectrumData>>,
        previous: Option<Self>,
        fade_ms: u32,
    ) -> Result<Self, &'static str> {
        let previous = previous.filter(|_| fade_ms > 0);
        let clock = Arc::new(Clock {
            fade_frames: if previous.is_some() {
                u64::from(fade_ms.min(12000)) * u64::from(RATE) / 1000
            } else {
                0
            },
            ..Default::default()
        });
        clock.volume.store(volume.min(100) as u32, Relaxed);
        // Buffer up to 6 s of decoded PCM so YouTube/HLS/podcast/Plex network
        // jitter never starves the audio callback, with zero added startup delay.
        const STREAM_BUFFER_FRAMES: usize = RATE as usize * 6;
        let (device, tx) = if let Some(prev) = previous {
            let tx = crate::sink::attach(
                &prev.device,
                spectrum,
                clock.clone(),
                STREAM_BUFFER_FRAMES,
            );
            let _ = prev.clock.successor.set(clock.clone());
            (prev.device, tx)
        } else {
            output(spectrum, clock.clone(), STREAM_BUFFER_FRAMES)
                .map_err(|_| "Cannot open audio output")?
        };
        let (done, finished) = mpsc::channel();
        std::thread::spawn(move || {
            let result = match source {
                Input::Plex(url, token) => decode(url, token, tx, start_ms),
                Input::Pcm => read_pcm(tx),
            };
            let _ = done.send(result);
        });
        Ok(Self {
            device,
            clock,
            finished,
            total: None,
            reported_playing: false,
            start_ms,
            last_ms: start_ms,
            drained: None,
        })
    }

    pub fn poll(&mut self) -> Result<Option<(&'static str, u32)>, &'static str> {
        if self.total.is_none() {
            match self.finished.try_recv() {
                Ok(result) => self.total = Some(result?),
                Err(mpsc::TryRecvError::Disconnected) => return Err("Plex decoder stopped"),
                Err(mpsc::TryRecvError::Empty) => {}
            }
        }
        let frames = self.clock.frames.load(Relaxed);
        let ms = self
            .start_ms
            .saturating_add((frames * 1000 / RATE as u64) as u32);
        let playing = !self.clock.paused.load(Relaxed);
        // The callback finishes before the final device buffer is heard.
        // Keep the stream alive long enough for that buffer to play out.
        let event = if self.total == Some(frames)
            && self.drained.get_or_insert_with(Instant::now).elapsed() >= Duration::from_millis(80)
        {
            "end_of_track"
        } else if frames > 0 && playing != self.reported_playing {
            self.reported_playing = playing;
            if playing {
                "playing"
            } else {
                "paused"
            }
        } else if playing && ms >= self.last_ms + 40 {
            "position"
        } else {
            return Ok(None);
        };
        self.last_ms = ms;
        Ok(Some((event, ms)))
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use ringbuf::HeapRb;
    use std::io::{BufRead, BufReader, Write};
    use std::net::TcpListener;

    #[test]
    fn decode_authenticated_mono_wav_to_stereo_without_a_device() {
        let server = TcpListener::bind("127.0.0.1:0").unwrap();
        let url = format!(
            "http://{}/library/parts/4/test.wav",
            server.local_addr().unwrap()
        );
        let handle = std::thread::spawn(move || {
            let (mut socket, _) = server.accept().unwrap();
            let headers: Vec<_> = BufReader::new(&socket)
                .lines()
                .map(Result::unwrap)
                .take_while(|s| !s.is_empty())
                .collect();
            assert!(headers[0].starts_with("GET /library/parts/4/test.wav HTTP/"));
            assert!(headers
                .iter()
                .any(|s| s.eq_ignore_ascii_case("x-plex-token: fixture")));
            let mut wav = b"RIFF".to_vec();
            wav.extend(2084u32.to_le_bytes());
            wav.extend(b"WAVEfmt ");
            wav.extend(16u32.to_le_bytes());
            wav.extend([1, 0, 1, 0]);
            wav.extend(RATE.to_le_bytes());
            wav.extend((2 * RATE).to_le_bytes());
            wav.extend([2, 0, 16, 0]);
            wav.extend(b"data");
            wav.extend(2048u32.to_le_bytes());
            wav.extend([0, 64].repeat(1024));
            write!(
                socket,
                "HTTP/1.1 200 OK\r\nContent-Length: {}\r\nConnection: close\r\n\r\n",
                wav.len()
            )
            .unwrap();
            socket.write_all(&wav).unwrap();
        });
        let (tx, mut rx) = HeapRb::new(2048).split();
        assert_eq!(decode(url, "fixture".into(), tx, 0), Ok(1024));
        assert_eq!(rx.try_pop(), Some([0.5, 0.5]));
        handle.join().unwrap();
    }

    #[test]
    fn decode_seeks_forward_using_http_range() {
        let server = TcpListener::bind("127.0.0.1:0").unwrap();
        let addr = server.local_addr().unwrap();
        let url = format!("http://{addr}/library/parts/9/seek.wav");
        // 1 second of mono 16-bit PCM WAV at RATE (44100 Hz)
        let samples = RATE as usize;
        let data_bytes = (samples * 2) as u32;
        let mut wav = b"RIFF".to_vec();
        wav.extend((36 + data_bytes).to_le_bytes());
        wav.extend(b"WAVEfmt ");
        wav.extend(16u32.to_le_bytes());
        wav.extend([1u8, 0, 1, 0]);
        wav.extend(RATE.to_le_bytes());
        wav.extend((2 * RATE).to_le_bytes());
        wav.extend([2u8, 0, 16, 0]);
        wav.extend(b"data");
        wav.extend(data_bytes.to_le_bytes());
        for i in 0..samples {
            // First half 0, second half +0.5 so we can verify seek landed in second half.
            let sample: i16 = if i < samples / 2 { 0 } else { 16384 };
            wav.extend(sample.to_le_bytes());
        }
        let wav_len = wav.len();
        let handle = std::thread::spawn(move || {
            let mut saw_range = false;
            for _ in 0..4 {
                let Ok((mut socket, _)) = server.accept() else {
                    break;
                };
                let headers: Vec<_> = BufReader::new(&socket)
                    .lines()
                    .map_while(Result::ok)
                    .take_while(|s| !s.is_empty())
                    .collect();
                if headers.is_empty() {
                    break;
                }
                let range_start = headers
                    .iter()
                    .find_map(|h| {
                        let (k, v) = h.split_once(':')?;
                        if k.eq_ignore_ascii_case("range") {
                            v.trim()
                                .strip_prefix("bytes=")?
                                .strip_suffix('-')?
                                .parse::<usize>()
                                .ok()
                        } else {
                            None
                        }
                    });
                if let Some(start) = range_start {
                    saw_range = true;
                    let slice = &wav[start.min(wav_len)..];
                    let end = wav_len.saturating_sub(1);
                    let _ = write!(
                        socket,
                        "HTTP/1.1 206 Partial Content\r\nContent-Range: bytes {start}-{end}/{wav_len}\r\nContent-Length: {}\r\nConnection: close\r\n\r\n",
                        slice.len()
                    );
                    let _ = socket.write_all(slice);
                } else {
                    let _ = write!(
                        socket,
                        "HTTP/1.1 200 OK\r\nAccept-Ranges: bytes\r\nContent-Length: {wav_len}\r\nConnection: close\r\n\r\n"
                    );
                    let _ = socket.write_all(&wav);
                }
            }
            saw_range
        });
        let (tx, mut rx) = HeapRb::new(samples).split();
        let decoded = decode(url, "fixture".into(), tx, 500).unwrap();
        // Seeking to 500ms of a 1000ms track leaves ~500ms (~22050 frames).
        assert!(decoded >= 20000 && decoded <= 24000, "decoded={decoded}");
        assert_eq!(rx.try_pop(), Some([0.5, 0.5]));
        // Drop rx/tx done; connect once more only if server still waiting -> unblock by closing
        drop(rx);
        let _ = std::net::TcpStream::connect(addr);
        let _ = std::net::TcpStream::connect(addr);
        let _ = std::net::TcpStream::connect(addr);
        assert!(handle.join().unwrap(), "expected HTTP Range seek request");
    }
}
