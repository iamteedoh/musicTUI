// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI rhythm analysis
// ## Date Created: 2026-12-12
// ## Description: Extract percussion attacks from the existing two stereo spectra.

use super::Complex32;
use crate::spectrum::Percussion;

#[derive(Default)]
pub(super) struct Tracker {
    low: Attack,
    mid: Attack,
    high: Attack,
}

#[derive(Default)]
struct Attack {
    recent: f32,
    pulse: f32,
}

impl Attack {
    // Require a fast rise above both the recent peak and a noise floor.
    // Release at the analysis clock so the GUI can sample between hits.
    fn update(&mut self, level: f32, floor: f32, ratio: f32, recent_decay: f32, release: f32) -> f32 {
        let rise = (level - ratio * self.recent - floor).max(0.);
        self.recent = level.max(self.recent * recent_decay);
        self.pulse = (rise / (rise + 3. * floor)).max(self.pulse * release);
        if self.pulse < 0.01 {
            self.pulse = 0.;
        }
        self.pulse
    }
}

// Sum mirror bins to preserve both channels, including out-of-phase hits.
fn power(fft: &[Complex32], k: usize) -> f32 {
    fft[k].norm_sqr() + fft[fft.len() - k].norm_sqr()
}

// A snare or cymbal excites many neighboring frequencies at once. Take
// the quietest bin in each group so isolated harmonics contribute little.
fn broadband(fft: &[Complex32], start: usize, end: usize) -> f32 {
    let mut noise = 0.;
    let mut total = 0.;
    for k in (start..end).step_by(4) {
        let mut quietest = f32::MAX;
        for i in k..k + 4 {
            let p = power(fft, i);
            total += p;
            quietest = quietest.min(p);
        }
        noise += quietest * 4.;
    }
    // Downweight loud voiced harmonics even when a few nearby bins leak.
    let spread = (5. * noise / (total + 1e-12)).min(1.);
    2. * spread * (noise / (end - start) as f32).sqrt() / fft.len() as f32
}

impl Tracker {
    pub(super) fn update(&mut self, long: &[Complex32], short: &[Complex32]) -> Percussion {
        // At 44.1 kHz the long FFT resolves the kick's 32 to 75 Hz body while
        // the short FFT catches the initial sub-bass transient ~25 ms earlier.
        // Discount leakage from stronger fundamentals just above that band.
        let peak = |fft: &[Complex32], range: std::ops::Range<usize>| {
            2. * range.map(|i| power(fft, i)).fold(0., f32::max).sqrt() / fft.len() as f32
        };
        let long_bass = (peak(long, 3..8) - 0.55 * peak(long, 8..15)).max(0.);
        let short_kick = (peak(short, 1..2) - 0.65 * peak(short, 2..5)).max(0.);
        // Only let the fast short-FFT transient boost when the long sub-bass band
        // confirms genuine low-end kick energy rather than vocal/mid leakage.
        let bass = if long_bass > 0.001 {
            long_bass.max(short_kick * 0.85)
        } else {
            long_bass
        };
        // The shorter window catches fast noise bursts at ~1 to 5 and 6 to 16 kHz.
        // Favor midrange hits with a high-frequency snap. Keep some response
        // to muffled snares, and use band-appropriate recent-peak decay so rapid
        // 16th-note hi-hats and snare rolls remain crisp.
        let mid = broadband(short, 24, 116);
        let high = broadband(short, 140, 372);
        Percussion {
            low: self.low.update(bass, 0.004, 1.20, 0.90, 0.94),
            mid: self
                .mid
                .update(mid.min(0.25 * mid + 4. * high), 0.00065, 1.95, 0.87, 0.92),
            high: self.high.update(high, 0.00045, 1.90, 0.83, 0.89),
        }
    }
}

#[cfg(test)]
mod tests {
    use crate::fft::{Analyzer, HOP, RATE};
    use std::f32::consts::TAU;

    #[test]
    fn finds_drum_hits_under_a_sustained_voice_and_releases() {
        let mut analyzer = Analyzer::new();
        analyzer.desktop = Some(Default::default());
        let mut seed = 1u32;
        let mut kick = 0f32;
        let mut snare = 0f32;
        let mut hats = 0f32;
        for hop in 0..340 {
            let frames = std::array::from_fn::<_, HOP, _>(|i| {
                let t = (hop * HOP + i) as f32 / RATE as f32;
                let phase = TAU * 196. * t;
                let voice = 0.1
                    * (phase.sin() + (2. * phase).sin() + (3. * phase).sin() + (4. * phase).sin());
                let x = t - 0.5;
                let drum = if x > 0. {
                    0.7 * (TAU * 60. * x).sin() * (-20. * x).exp()
                } else {
                    0.
                };
                seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
                let noise = if t > 1. {
                    (seed as i32 as f32 / i32::MAX as f32) * 0.5 * (-45. * (t - 1.)).exp()
                } else {
                    0.
                };
                // Wide percussion should still register against a centered voice.
                [voice + drum + noise, voice + drum - noise]
            });
            let frame = analyzer.process(&frames);
            let p = frame.percussion.unwrap();
            if (40..86).contains(&hop) || hop > 280 {
                assert!(frame.vocal.unwrap().level > 0.4);
                assert_eq!([p.low, p.mid, p.high], [0.; 3], "voiced frame {hop}");
            }
            if (86..100).contains(&hop) {
                kick = kick.max(p.low);
                assert_eq!([p.mid, p.high], [0.; 2]);
            }
            if (172..182).contains(&hop) {
                snare = snare.max(p.mid);
                hats = hats.max(p.high);
            }
        }
        assert!(
            kick > 0.5 && snare > 0.5 && hats > 0.5,
            "{kick}, {snare}, {hats}"
        );
    }
}
