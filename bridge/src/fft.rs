// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI spectrum analyzer
// ## Date Created: 2026-12-12
// ## Description: Measure stereo energy and musical onsets at the output clock.

use crate::sink::{Frame, RATE};
use crate::spectrum::{BandEnergy, SpectrumData};
use ringbuf::{traits::*, HeapCons};
use rustfft::{num_complex::Complex32, Fft, FftPlanner};
use std::collections::VecDeque;
use std::sync::{Arc, RwLock};
use std::time::Duration;

mod percussion;
mod vocals;

const HOP: usize = 256;
const FPS: f32 = RATE as f32 / HOP as f32;
const BINS: usize = 128;
const LONG: usize = 4096;
const SHORT: usize = 1024;
const BASS_END: usize = 45; // ~225 Hz
const MID_END: usize = 98; // ~4 kHz

struct Window {
    fft: Arc<dyn Fft<f32>>,
    hann: Vec<f32>,
    input: Vec<Complex32>,
    scratch: Vec<Complex32>,
    ranges: Vec<(usize, usize)>,
}

impl Window {
    fn new(size: usize) -> Self {
        let fft = FftPlanner::new().plan_fft_forward(size);
        let edge = |i: usize| {
            let hz = 20. * 1000f32.powf(i as f32 / BINS as f32);
            (hz * size as f32 / RATE as f32).round() as usize
        };
        Self {
            hann: (0..size)
                .map(|i| 0.5 - 0.5 * (std::f32::consts::TAU * i as f32 / size as f32).cos())
                .collect(),
            input: vec![Complex32::default(); size],
            scratch: vec![Complex32::default(); fft.get_inplace_scratch_len()],
            ranges: (0..BINS)
                .map(|i| {
                    let start = edge(i).max(1);
                    (start, edge(i + 1).max(start + 1))
                })
                .collect(),
            fft,
        }
    }

    fn measure(
        &mut self,
        samples: &[Frame],
        bins: &mut [f32; BINS],
        range: std::ops::Range<usize>,
    ) {
        let size = self.input.len();
        // Pack left and right into a complex transform. Summing the powers
        // of conjugate-frequency partners prevents phase cancellation.
        for ((z, &w), &[l, r]) in self
            .input
            .iter_mut()
            .zip(&self.hann)
            .zip(&samples[samples.len() - size..])
        {
            *z = Complex32::new(l * w, r * w);
        }
        self.fft
            .process_with_scratch(&mut self.input, &mut self.scratch);
        let inv_size = 2. / size as f32;
        for i in range {
            let (lo, hi) = self.ranges[i];
            let peak = (lo..hi)
                .map(|k| self.input[k].norm_sqr() + self.input[size - k].norm_sqr())
                .fold(0., f32::max);
            let amplitude = peak.sqrt() * inv_size;
            bins[i] = ((20. * amplitude.log10() + 72.) / 72.).clamp(0., 1.);
        }
    }
}

#[derive(Default)]
struct Rhythm {
    recent_flux: VecDeque<f32>,
    flux: VecDeque<f32>,
    cooldown: usize,
    quiet: usize,
    bpm: f32,
    estimates: VecDeque<f32>,
    pulse: f32,
    ticks: usize,
}

impl Rhythm {
    fn update(&mut self, flux: f32) -> bool {
        let n = self.recent_flux.len().max(1) as f32;
        let mean = self.recent_flux.iter().sum::<f32>() / n;
        let dev = (self
            .recent_flux
            .iter()
            .map(|v| (v - mean).powi(2))
            .sum::<f32>()
            / n)
            .sqrt();
        let threshold = (mean + 2. * dev).max(0.0085);
        let onset = self.cooldown == 0 && flux > threshold;
        self.cooldown = self.cooldown.saturating_sub(1);
        self.quiet += 1;
        if onset {
            self.cooldown = 16; // ~93 ms
            self.quiet = 0;
            // Scale pulse with excess strength above threshold so accents hit harder
            // than ghost notes, while still punching clearly on crisp beats.
            let excess = ((flux - threshold) / (threshold + 0.015)).clamp(0., 1.);
            self.pulse = (0.72 + 0.28 * excess).max(self.pulse);
        } else {
            self.pulse *= 0.90;
        }
        if self.quiet > (FPS * 1.6) as usize {
            self.bpm = 0.;
            self.recent_flux.clear();
            self.flux.clear();
            self.estimates.clear();
        }
        self.recent_flux.push_back(flux);
        if self.recent_flux.len() > 86 {
            self.recent_flux.pop_front();
        }
        self.flux.push_back((flux - mean).max(0.));
        if self.flux.len() > 860 {
            self.flux.pop_front();
        }
        self.ticks += 1;
        if self.ticks.is_multiple_of(43) && self.flux.len() >= 344 {
            let candidate = estimate_tempo(self.flux.make_contiguous());
            // Subdivisions often dominate the first few strums. Require a
            // full observation window before accepting a fast initial rate.
            if candidate <= 165. || self.flux.len() >= 860 {
                self.track_tempo(candidate);
            }
        }
        onset
    }

    // A strum and its subdivision can alternate as the strongest lag.
    // Prefer the slower beat when *both* are measured, but keep genuinely
    // fast material fast. The separate onset pulse never waits for a vote.
    fn track_tempo(&mut self, candidate: f32) {
        // A brief run of subdivisions should not unlock an established
        // beat. A change outside that neighborhood still wins a new vote.
        let candidate = if self.bpm > 0. && (candidate * 0.5 - self.bpm).abs() < self.bpm * 0.045 {
            candidate * 0.5
        } else {
            candidate
        };
        self.estimates.push_back(candidate);
        if self.estimates.len() > 7 {
            self.estimates.pop_front();
        }
        let mut support = 0;
        let mut tempo = 0.;
        for &base in &self.estimates {
            if base == 0. {
                continue;
            }
            let mut votes = 0;
            let mut sum = 0.;
            for &value in &self.estimates {
                let rate = if value > 165. && base < 110. {
                    value * 0.5
                } else {
                    value
                };
                if (rate - base).abs() < base * 0.045 {
                    votes += 1;
                    sum += rate;
                }
            }
            if votes > support {
                support = votes;
                tempo = sum / votes as f32;
            }
        }
        if support >= 4 {
            if (tempo - self.bpm).abs() > 1.5 {
                self.bpm = tempo.round();
            }
        } else if support < 2 {
            self.bpm = 0.;
        }
    }
}

// Only report a tempo for a repeating pattern. The displayed pulse is
// always driven by measured onsets, never by a free-running BPM oscillator.
fn estimate_tempo(env: &[f32]) -> f32 {
    let mut best = 0.21;
    let mut best_lag = 0usize;
    // Remove the positive novelty floor once. Otherwise even a sustained
    // texture scores at short lags and produces a false fast tempo.
    let mean = env.iter().sum::<f32>() / env.len() as f32;
    let mut centered = [0f32; 860];
    let n = env.len().min(centered.len());
    let mut energy = 0f32;
    for (dst, &v) in centered[..n].iter_mut().zip(&env[..n]) {
        let c = v - mean;
        *dst = c;
        energy += c * c;
    }
    if energy < 0.001 {
        return 0.;
    }
    let inv_energy = 1. / energy;
    let centered = &centered[..n];
    let corr = |d: usize| -> f32 {
        if d >= n {
            return 0.;
        }
        centered
            .iter()
            .zip(&centered[d..])
            .map(|(&a, &b)| a * b)
            .sum::<f32>()
            * inv_energy
    };
    let mut scores = [0f32; 174];
    for lag in 50..=172 {
        let score = corr(lag) + 0.35 * corr(2 * lag);
        scores[lag] = score;
        if score > best {
            best = score;
            best_lag = lag;
        }
    }
    if best_lag == 0 {
        return 0.;
    }
    // Parabolic interpolation refines the discrete hop lag to sub-0.2 BPM.
    let mut refined = best_lag as f32;
    if best_lag > 50 && best_lag < 172 {
        let y0 = scores[best_lag - 1];
        let y1 = scores[best_lag];
        let y2 = scores[best_lag + 1];
        let denom = 2. * (2. * y1 - y0 - y2);
        if denom > 1e-6 {
            refined += ((y2 - y0) / denom).clamp(-0.5, 0.5);
        }
    }
    60. * FPS / refined
}

#[derive(Default)]
struct DesktopAnalysis {
    vocals: vocals::Tracker,
    percussion: percussion::Tracker,
}

struct Analyzer {
    desktop: Option<DesktopAnalysis>,
    samples: [Frame; LONG],
    bass: Window,
    treble: Window,
    previous: [f32; BINS],
    prev_short_low: f32,
    rhythm: Rhythm,
    data: SpectrumData,
}

impl Analyzer {
    fn new() -> Self {
        Self {
            desktop: None,
            samples: [[0.; 2]; LONG],
            bass: Window::new(LONG),
            treble: Window::new(SHORT),
            previous: [0.; BINS],
            prev_short_low: 0.,
            rhythm: Rhythm::default(),
            data: SpectrumData::default(),
        }
    }

    fn process(&mut self, frames: &[Frame]) -> &SpectrumData {
        self.samples.copy_within(HOP.., 0);
        self.samples[LONG - HOP..].copy_from_slice(frames);
        let mut bins = [0.; BINS];
        self.bass.measure(&self.samples, &mut bins, 0..BASS_END);
        self.treble
            .measure(&self.samples, &mut bins, BASS_END..BINS);
        if let Some(d) = &mut self.desktop {
            self.data.vocal = Some(d.vocals.update(&self.bass.input, &self.treble.input));
            self.data.percussion = Some(d.percussion.update(&self.bass.input, &self.treble.input));
        }
        // Short-window low-end energy (43 to 215 Hz in 23 ms window) sharpens kick
        // onset timing compared to the 93 ms long bass window alone.
        let short_low_peak = (1..=5)
            .map(|k| {
                self.treble.input[k].norm_sqr() + self.treble.input[SHORT - k].norm_sqr()
            })
            .fold(0f32, f32::max);
        let short_low_amp = 2. * short_low_peak.sqrt() / SHORT as f32;
        let short_low = ((20. * short_low_amp.log10() + 72.) / 72.).clamp(0., 1.);
        let short_kick_flux = (short_low - self.prev_short_low).max(0.);
        self.prev_short_low = short_low;

        let mut flux = short_kick_flux * 8.;
        for (i, &v) in bins.iter().enumerate() {
            // Weight the kick but keep snare and high-frequency attacks.
            let weight = if i < BASS_END {
                1.5
            } else if i < MID_END {
                1.
            } else {
                0.8
            };
            flux += (v - self.previous[i]).max(0.) * weight;
            let mag = &mut self.data.magnitudes[i];
            *mag = v.max(*mag * 0.89); // immediate attack, ~50 ms release
            self.data.peaks[i] = mag.max(self.data.peaks[i] * 0.98);
        }
        self.previous = bins;
        let rms = |values: &[f32]| {
            (values.iter().map(|x| x * x).sum::<f32>() / values.len() as f32).sqrt()
        };
        self.data.bands = BandEnergy {
            bass: rms(&bins[..BASS_END]),
            mids: rms(&bins[BASS_END..MID_END]),
            highs: rms(&bins[MID_END..]),
        };
        self.data.energy = rms(&bins);
        self.data.beat = self.rhythm.update(flux / BINS as f32);
        self.data.beat_intensity = self.rhythm.pulse;
        self.data.bpm = self.rhythm.bpm;
        for (x, &[l, r]) in self
            .data
            .waveform
            .iter_mut()
            .rev()
            .zip(self.samples.iter().rev())
        {
            *x = (l + r) * 0.5;
        }
        // Trigger both traces on the SAME rising edge. Limit the search
        // to one hop so the scope stays within 6 ms of the output window.
        let end = LONG - self.data.scope.len();
        let start = (end - HOP..=end)
            .rev()
            .find(|&i| self.samples[i - 1][0] < 0. && self.samples[i][0] >= 0.)
            .unwrap_or(end);
        for (dst, src) in self.data.scope.iter_mut().zip(&self.samples[start..]) {
            *dst = src.map(|x| (x.clamp(-1., 1.) * 32767.).round() as i16);
        }
        let channel =
            |i: usize| (frames.iter().map(|s| s[i] * s[i]).sum::<f32>() / HOP as f32).sqrt();
        self.data.left_energy = channel(0);
        self.data.right_energy = channel(1);
        &self.data
    }
}

pub fn spawn_fft_thread(mut rx: HeapCons<Frame>, spectrum: Arc<RwLock<SpectrumData>>) {
    let delay = std::env::var("MUSICTUI_VIZ_DELAY_MS")
        .ok()
        .and_then(|v| v.parse::<usize>().ok())
        .unwrap_or(0)
        .min(2000)
        * RATE as usize
        / 1000;
    std::thread::spawn(move || {
        let mut analyzer = Analyzer::new();
        if std::env::args_os().any(|arg| arg == "--desktop-analysis") {
            analyzer.desktop = Some(DesktopAnalysis::default());
        }
        let mut buf = [[0.; 2]; HOP];
        let mut pending = VecDeque::from(vec![[0.; 2]; delay]);
        loop {
            if rx.occupied_len() < HOP {
                if !rx.write_is_held() {
                    break;
                }
                std::thread::sleep(Duration::from_millis(2));
                continue;
            }
            rx.pop_slice(&mut buf);
            if delay > 0 {
                pending.extend(buf);
                for s in &mut buf {
                    *s = pending.pop_front().unwrap();
                }
            }
            let data = analyzer.process(&buf);
            if let Ok(mut dst) = spectrum.try_write() {
                dst.clone_from(data);
            }
        }
    });
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn antiphase_tones_land_in_correct_bands() {
        for hz in [55., 440., 3200., 16000.] {
            let mut a = Analyzer::new();
            for hop in 0..LONG / HOP {
                a.process(&std::array::from_fn::<_, HOP, _>(|n| {
                    let x =
                        ((hop * HOP + n) as f32 * hz * std::f32::consts::TAU / RATE as f32).sin();
                    [x, -x]
                }));
            }
            assert!(a.data.scope.iter().any(|[l, _]| l.abs() > 30000));
            assert!(a.data.scope.iter().all(|[l, r]| *l == -*r));
            let (i, peak) = a
                .data
                .magnitudes
                .iter()
                .enumerate()
                .max_by(|a, b| a.1.total_cmp(b.1))
                .unwrap();
            let expected = (hz / 20.).log(1000.) * BINS as f32;
            assert!(
                *peak > 0.9 && (i as f32 - expected).abs() < 3.,
                "{hz}: {i} {peak}"
            );
        }
    }

    #[test]
    fn tempo_waits_for_consensus_and_ignores_subdivision_flicker() {
        let mut r = Rhythm::default();
        for v in [98., 195., 98.] {
            r.track_tempo(v);
        }
        assert_eq!(r.bpm, 0.);
        for v in [199., 98., 195., 98., 195., 98., 199.] {
            r.track_tempo(v);
            assert!((r.bpm - 98.).abs() <= 1.);
        }
        assert_eq!(estimate_tempo(&[0.1; 860]), 0.);
        for _ in 0..10 {
            r.track_tempo(196.);
            assert_eq!(r.bpm, 98.);
        }
        for _ in 0..8 {
            r.track_tempo(182.);
        }
        assert_eq!(r.bpm, 182.);
        for _ in 0..8 {
            r.track_tempo(0.);
        }
        assert_eq!(r.bpm, 0.);
    }

    #[test]
    fn measures_pulse_train_and_stops_on_silence() {
        let mut a = Analyzer::new();
        let mut hits = 0;
        for hop in 0..860 {
            let mut frames = [[0.; 2]; HOP];
            if hop % 86 == 0 {
                frames[0] = [1.; 2];
            }
            if a.process(&frames).beat {
                assert!(hop % 86 <= 5);
                hits += 1;
            }
        }
        assert_eq!(hits, 10);
        assert!((a.data.bpm - 120.).abs() < 1.);
        for _ in 0..350 {
            assert!(!a.process(&[[0.; 2]; HOP]).beat);
        }
        assert_eq!(a.data.bpm, 0.);
        assert!(a.data.magnitudes.iter().all(|v| *v < 0.001));
    }
}
