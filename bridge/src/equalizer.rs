// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: Stereo equalizer
// ## Date Created: 2026-12-12
// ## Description: Ten octave bands at the common device clock for Plex and Spotify.

use crate::sink::{Frame, RATE};
use std::sync::atomic::{AtomicU64, Ordering::Relaxed};

const HZ: [f32; 10] = [
    31., 62., 125., 250., 500., 1000., 2000., 4000., 8000., 16000.,
];
// Each bridge is one player. Publish all ten signed gains in one atomic
// operation, including when the next device hasn't opened yet.
static GAINS: AtomicU64 = AtomicU64::new(0);

pub fn set(gains: [i8; 10]) {
    let mut bits = 0;
    for (i, gain) in gains.iter().enumerate() {
        bits |= ((*gain).clamp(-12, 12) as u64 & 31) << (i * 5);
    }
    GAINS.store(bits, Relaxed);
}

#[derive(Default)]
struct Band {
    b0: f32,
    b1: f32,
    b2: f32,
    a2: f32,
    z1: Frame,
    z2: Frame,
}

#[derive(Default)]
struct Bank {
    bands: [Band; 10],
    count: usize,
    trim: f32,
}

impl Bank {
    fn new(bits: u64) -> Self {
        let mut bank = Self::default();
        let mut boost = 0;
        for (i, f) in HZ.iter().enumerate() {
            let gain = ((bits >> (5 * i)) as i8) << 3 >> 3;
            if gain == 0 {
                continue;
            }
            boost = boost.max(gain);
            // Normalized peaking biquad, Q = sqrt(2). a1 equals b1.
            let a = 10f32.powf(gain as f32 / 40.);
            let (sin, cos) = (std::f32::consts::TAU * f / RATE as f32).sin_cos();
            let alpha = sin / (2. * std::f32::consts::SQRT_2);
            let norm = 1. / (1. + alpha / a);
            bank.bands[bank.count] = Band {
                b0: (1. + alpha * a) * norm,
                b1: -2. * cos * norm,
                b2: (1. - alpha * a) * norm,
                a2: (1. - alpha / a) * norm,
                ..Band::default()
            };
            bank.count += 1;
        }
        bank.trim = 10f32.powf(-(boost as f32) / 20.);
        bank
    }
    fn run(&mut self, mut pair: Frame) -> Frame {
        if self.count == 0 {
            return pair;
        }
        for b in &mut self.bands[..self.count] {
            for (i, x) in pair.iter_mut().enumerate() {
                let y = b.b0 * *x + b.z1[i];
                b.z1[i] = b.b1 * (*x - y) + b.z2[i];
                b.z2[i] = b.b2 * *x - b.a2 * y;
                *x = y;
            }
        }
        pair.map(|v| (v * self.trim).clamp(-1., 1.))
    }
}

const FADE: u16 = 882;
#[derive(Default)]
pub struct Equalizer {
    active: Bank,
    prior: Bank,
    bits: u64,
    remaining: u16,
}

impl Equalizer {
    pub fn process(&mut self, frame: Frame) -> Frame {
        self.apply(frame, GAINS.load(Relaxed))
    }
    fn apply(&mut self, frame: Frame, bits: u64) -> Frame {
        if bits != self.bits && self.remaining == 0 {
            self.bits = bits;
            self.prior = std::mem::replace(&mut self.active, Bank::new(bits));
            self.remaining = FADE;
        }
        let out = self.active.run(frame);
        if self.remaining == 0 {
            return out;
        }
        let old = self.prior.run(frame);
        let t = self.remaining as f32 / FADE as f32;
        self.remaining -= 1;
        [
            out[0] + t * (old[0] - out[0]),
            out[1] + t * (old[1] - out[1]),
        ]
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    #[test]
    fn flat_is_transparent_and_cut_is_selective() {
        let mut eq = Equalizer::default();
        let pair = [0.23, -0.75];
        assert_eq!(eq.apply(pair, 0), pair);
        let cut = (32 - 12) << 25; // -12 dB at 1 kHz
        let mut power = [0.; 2];
        for n in 0..RATE {
            let phase = std::f32::consts::TAU * n as f32 / RATE as f32;
            let out = eq.apply([(phase * 1000.).sin(), (phase * 125.).sin()], cut);
            if n > RATE / 2 {
                for i in 0..2 {
                    power[i] += out[i] * out[i];
                }
            }
        }
        assert!((0.23..0.28).contains(&f32::sqrt(power[0] / power[1])));
        for _ in 0..FADE {
            eq.apply(pair, 0);
        }
        assert_eq!(eq.apply(pair, 0), pair);
    }
    #[test]
    fn boosts_keep_channels_separate_and_bounded() {
        let mut eq = Equalizer::default();
        for n in 0..RATE {
            let pair = eq.apply([(n as f32 * 0.17).sin(), 0.], 12 << 30);
            assert!(pair[0].abs() <= 1.);
            assert_eq!(pair[1], 0.);
        }
    }
}
