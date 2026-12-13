// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI audio output
// ## Date Created: 2026-12-12
// ## Description: Tap stereo frames as the output device consumes them.

use std::sync::atomic::{AtomicBool, AtomicU32, AtomicU64, Ordering::Relaxed};
use std::sync::{Arc, RwLock};
use std::time::{Duration, Instant};

use librespot::playback::audio_backend::{Sink, SinkError, SinkResult};
use librespot::playback::convert::Converter;
use librespot::playback::decoder::AudioPacket;
use ringbuf::{traits::*, HeapCons, HeapProd, HeapRb};
use rodio::{OutputStream, OutputStreamBuilder, Source};

use crate::{fft, SpectrumData};

pub type Frame = [f32; 2];
pub const RATE: u32 = 44100;

#[derive(Default)]
pub struct Clock {
    pub paused: AtomicBool,
    pub frames: AtomicU64,
    pub volume: AtomicU32,
    pub fade_frames: u64,
    // The outgoing deck follows the incoming frame counter, so a paused
    // or buffering decoder cannot burn through the transition in silence.
    pub successor: std::sync::OnceLock<Arc<Clock>>,
}

fn envelope(frame: u64, length: u64) -> (f32, f32) {
    if frame >= length {
        return (0., 1.);
    }
    let theta = frame as f32 / length as f32 * std::f32::consts::FRAC_PI_2;
    (theta.cos(), theta.sin())
}

// Both decoders can be hundreds of milliseconds ahead of the speakers.
// Only the device callback knows which frames have actually been requested.
// Never block, allocate or perform network I/O on this thread.
struct Monitor {
    eq: crate::equalizer::Equalizer,
    pcm: HeapCons<Frame>,
    analysis: HeapProd<Frame>,
    clock: Arc<Clock>,
    right: Option<f32>,
    smooth_gain: Option<f32>,
}

impl Iterator for Monitor {
    type Item = f32;
    fn next(&mut self) -> Option<f32> {
        if let Some(r) = self.right.take() {
            return Some(r);
        }
        let mut mix = 1.;
        let master = if let Some(next) = self.clock.successor.get() {
            mix = envelope(next.frames.load(Relaxed), next.fade_frames).0;
            if mix == 0. || next.successor.get().is_some() {
                return None;
            }
            next.as_ref()
        } else {
            if self.clock.fade_frames != 0 {
                mix = envelope(self.clock.frames.load(Relaxed), self.clock.fade_frames).1;
            }
            self.clock.as_ref()
        };
        let frame = if master.paused.load(Relaxed) {
            [0.; 2]
        } else if let Some(pair) = self.pcm.try_pop() {
            self.clock.frames.fetch_add(1, Relaxed);
            pair
        } else if self.pcm.write_is_held() {
            [0.; 2]
        } else {
            return None;
        };
        let frame = self.eq.process(frame);
        let _ = self.analysis.try_push(frame);
        let target_vol = master.volume.load(Relaxed) as f32 / 100.;
        // Smooth volume slider steps (~5 ms full-scale ramp) to prevent clicks.
        let vol = match self.smooth_gain {
            Some(prev) => {
                let step = 0.0045;
                let next_v = if (target_vol - prev).abs() <= step {
                    target_vol
                } else if target_vol > prev {
                    prev + step
                } else {
                    prev - step
                };
                self.smooth_gain = Some(next_v);
                next_v
            }
            None => {
                self.smooth_gain = Some(target_vol);
                target_vol
            }
        };
        let gain = vol * mix;
        self.right = Some(frame[1] * gain);
        Some(frame[0] * gain)
    }
}

impl Source for Monitor {
    fn channels(&self) -> u16 {
        2
    }
    fn sample_rate(&self) -> u32 {
        RATE
    }
    fn current_span_len(&self) -> Option<usize> {
        None
    }
    fn total_duration(&self) -> Option<Duration> {
        None
    }
}

pub fn output(
    spectrum: Arc<RwLock<SpectrumData>>,
    clock: Arc<Clock>,
    capacity: usize,
) -> SinkResult<(OutputStream, HeapProd<Frame>)> {
    let mut stream = OutputStreamBuilder::open_default_stream()
        .map_err(|e| SinkError::ConnectionRefused(e.to_string()))?;
    stream.log_on_drop(false);
    let tx = attach(&stream, spectrum, clock, capacity);
    Ok((stream, tx))
}

pub fn attach(
    stream: &OutputStream,
    spectrum: Arc<RwLock<SpectrumData>>,
    clock: Arc<Clock>,
    capacity: usize,
) -> HeapProd<Frame> {
    let (tx, pcm) = HeapRb::new(capacity).split();
    let (analysis, rx) = HeapRb::new(16384).split();
    fft::spawn_fft_thread(rx, spectrum);
    stream.mixer().add(Monitor {
        eq: Default::default(),
        pcm,
        analysis,
        clock,
        right: None,
        smooth_gain: None,
    });
    tx
}

pub struct AnalyzerSink {
    spectrum: Arc<RwLock<SpectrumData>>,
    device: Option<(OutputStream, HeapProd<Frame>)>,
}

impl AnalyzerSink {
    pub fn new(spectrum: Arc<RwLock<SpectrumData>>) -> Self {
        Self {
            spectrum,
            device: None,
        }
    }
}

impl Sink for AnalyzerSink {
    fn start(&mut self) -> SinkResult<()> {
        if self.device.is_none() {
            let clock = Arc::new(Clock::default());
            clock.volume.store(100, Relaxed); // librespot already applied the mixer
            self.device = Some(output(self.spectrum.clone(), clock, 8192)?);
        }
        Ok(())
    }

    fn stop(&mut self) -> SinkResult<()> {
        if let Some((_, tx)) = &self.device {
            let until = Instant::now() + Duration::from_millis(200);
            while !tx.is_empty() && Instant::now() < until {
                std::thread::sleep(Duration::from_millis(2));
            }
        }
        Ok(())
    }

    fn write(&mut self, packet: AudioPacket, converter: &mut Converter) -> SinkResult<()> {
        let samples = packet
            .samples()
            .map_err(|e| SinkError::OnWrite(e.to_string()))?;
        let pcm = converter.f64_to_f32(samples);
        let (_, tx) = self
            .device
            .as_mut()
            .ok_or_else(|| SinkError::NotConnected("Audio device closed".into()))?;
        let deadline = Instant::now() + Duration::from_secs(2);
        let (mut frames, _) = pcm.as_chunks::<2>();
        while !frames.is_empty() {
            frames = &frames[tx.push_slice(frames)..];
            if !frames.is_empty() {
                if Instant::now() > deadline {
                    return Err(SinkError::OnWrite("Audio device stalled".into()));
                }
                std::thread::sleep(Duration::from_millis(2));
            }
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn analysis_and_clock_follow_output_not_decoder_or_pause() {
        let (mut tx, pcm) = HeapRb::new(4).split();
        let (analysis, mut rx) = HeapRb::new(4).split();
        let clock = Arc::new(Clock::default());
        clock.volume.store(50, Relaxed);
        let mut src = Monitor {
            eq: Default::default(),
            pcm,
            analysis,
            clock: clock.clone(),
            right: None,
            smooth_gain: None,
        };
        tx.try_push([0.5, -0.5]).unwrap();
        assert!(rx.is_empty());
        clock.paused.store(true, Relaxed);
        assert_eq!((src.next(), src.next()), (Some(0.), Some(0.)));
        assert_eq!(rx.try_pop(), Some([0., 0.]));
        assert_eq!(clock.frames.load(Relaxed), 0);
        clock.paused.store(false, Relaxed);
        assert_eq!((src.next(), src.next()), (Some(0.25), Some(-0.25)));
        assert_eq!(rx.try_pop(), Some([0.5, -0.5]));
        assert_eq!(clock.frames.load(Relaxed), 1);
        drop(tx);
        assert_eq!(src.next(), None);
    }
}

#[test]
fn equal_power_overlap() {
    assert_eq!(envelope(0, 44100), (1., 0.));
    assert_eq!(envelope(44100, 44100), (0., 1.));
    for i in 1..44100 {
        let (a, b) = envelope(i, 44100);
        assert!(a > 0. && b > 0. && (a * a + b * b - 1.).abs() < 0.00001);
    }
}

#[test]
fn outgoing_deck_uses_incoming_frames_and_pause() {
    let (mut tx, pcm) = HeapRb::new(8).split();
    let (analysis, _rx) = HeapRb::new(8).split();
    let clock = Arc::new(Clock::default());
    let next = Arc::new(Clock {
        fade_frames: 100,
        ..Default::default()
    });
    next.volume.store(100, Relaxed);
    assert!(clock.successor.set(next.clone()).is_ok());
    let mut src = Monitor {
        eq: Default::default(),
        pcm,
        analysis,
        clock: clock.clone(),
        right: None,
        smooth_gain: None,
    };
    tx.push_slice(&[[0.5, 0.5]; 8]);
    assert_eq!((src.next(), src.next()), (Some(0.5), Some(0.5)));
    next.frames.store(50, Relaxed);
    next.paused.store(true, Relaxed);
    assert_eq!((src.next(), src.next()), (Some(0.), Some(0.)));
    assert_eq!(clock.frames.load(Relaxed), 1);
    next.paused.store(false, Relaxed);
    assert!((src.next().unwrap() - 0.5_f32.sqrt() * 0.5).abs() < 0.0001);
    let _ = src.next();
    next.frames.store(100, Relaxed);
    assert_eq!(src.next(), None);
}
