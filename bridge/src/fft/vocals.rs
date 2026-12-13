// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI vocal contour
// ## Date Created: 2026-12-12
// ## Description: Estimate voiced energy and pitch from the existing stereo transform.

use super::{Complex32, LONG, RATE, SHORT};
use crate::spectrum::Vocal;

const HZ: f32 = RATE as f32 / LONG as f32;
const LIMIT: usize = (4200. / HZ) as usize;

// Estimate voiced energy in the common part of the stereo image. A
// centered singer and a mono recording both have very little side power.
// In the packed FFT, L + R = ((1-i)Z[k] + (1+i)conj(Z[N-k]))/2.
fn stereo_power(fft: &[Complex32], k: usize) -> (f32, f32) {
    let (a, b) = (fft[k], fft[fft.len() - k]);
    let mid = Complex32::new(a.re + b.re + a.im + b.im, a.im - b.im - a.re + b.re);
    (mid.norm_sqr(), 4. * (a.norm_sqr() + b.norm_sqr()))
}

fn magnitude(fft: &[Complex32], k: usize) -> f32 {
    let (power, total) = stereo_power(fft, k);
    let fraction = power / (total + 1e-12);
    power.sqrt() * (0.1 + 0.9 * fraction.powi(4)) / LONG as f32
}

// Broad regions for vowel resonances. Require energy in all three so a
// single bright note cannot by itself trigger the fast syllable response.
const VOICE_LOW: f32 = 350.;
const VOICE_HIGH: f32 = 3800.;

#[derive(Default)]
struct VoiceBands([f32; 3]);

impl VoiceBands {
    fn include(&mut self, hz: f32, amplitude: f32) {
        let band = if hz < 900. {
            0
        } else if hz < 1600. {
            1
        } else {
            2
        };
        self.0[band] = self.0[band].max(amplitude);
    }

    fn level(&self) -> f32 {
        let [low, mid, high] = self.0;
        (low * (mid * high).sqrt()).sqrt()
    }
}

// The 23 ms window follows consonants and rapid changes of vowel that
// smear together in the 93 ms window used for musical pitch.
fn syllable_level(short: &[Complex32]) -> f32 {
    const BIN: f32 = RATE as f32 / SHORT as f32;
    let mut bands = VoiceBands::default();
    for k in (VOICE_LOW / BIN) as usize..=(VOICE_HIGH / BIN) as usize {
        let (mid, total) = stereo_power(short, k);
        let center = mid / (total + 1e-12);
        bands.include(k as f32 * BIN, mid.sqrt() * center.powi(3) / SHORT as f32);
    }
    // An isolated low tone can leak into the adjacent bands on attack.
    let [low, mid, high] = bands.0;
    if low > 8. * mid.max(high) {
        return 0.;
    }
    bands.level()
}

#[derive(Default)]
pub(super) struct Tracker {
    contour: Vocal,
    candidate: f32,
    recent_peak: f32,
    skip: u8,
}

impl Tracker {
    pub(super) fn update(&mut self, fft: &[Complex32], short: &[Complex32]) -> Vocal {
        // One estimate per 768 samples (~17 ms), independent of render rate.
        if self.skip > 0 {
            self.skip -= 1;
            return self.contour;
        }
        self.skip = 2;
        let (pitch, mut note, resonance) = self.measure(fft);
        // One isolated match is often a chord or a drum attack. Confirm
        // the same pitched sound on the next estimate before lighting up.
        if self.contour.pitch == 0. && (pitch - self.candidate).abs() > pitch * 0.08 {
            note = 0.;
        }
        self.candidate = pitch;
        let v = &mut self.contour;
        if note > 0. {
            if v.pitch == 0. || v.level < 0.05 {
                v.pitch = pitch;
            } else {
                v.pitch += 0.42 * (pitch - v.pitch);
            }
        }
        // Speech can move the trace without inventing a pitch. Require the
        // short and long windows to agree, but keep sustained sung notes
        // visible even when their upper resonances are weak.
        let floor = (self.recent_peak * 0.07).max(0.012);
        let syllable = ((syllable_level(short) - floor) * 11.).clamp(0., 1.);
        let speech = (resonance * syllable).sqrt();
        let confidence = (note * 3. - 0.5).clamp(0.26, 1.);
        let target = speech.max(note.min(note * confidence + syllable));
        let rate = if target > v.level { 0.76 } else { 0.58 };
        v.level += (target - v.level) * rate;
        if v.level < 0.04 {
            *v = Vocal::default();
        }
        *v
    }

    fn measure(&mut self, fft: &[Complex32]) -> (f32, f32, f32) {
        // Ignore the kick region. Low voices still have higher partials.
        // Retain only narrow peaks above the local floor so a snare or a
        // breath of noise cannot illuminate every possible pitch.
        let mut spectrum = [0.; LIMIT + 4];
        let mut peaks = [0f32; LIMIT + 2];
        let mut total = 0.;
        for (k, x) in spectrum.iter_mut().enumerate().skip(11) {
            *x = magnitude(fft, k);
            if k >= 15 {
                total += *x * *x;
            }
        }
        let rms = total.sqrt();
        // Follow changes in recording level over several seconds.
        self.recent_peak = (self.recent_peak * 0.994).max(rms);
        if total < 1e-6 {
            return (0., 0., 0.);
        }
        let mut bands = VoiceBands::default();
        let mut centered_peaks = 0;
        for k in 15..=LIMIT {
            let x = spectrum[k];
            let hz = k as f32 * HZ;
            // Count narrow peaks for evidence of a complex sound, but
            // include broad resonances too when measuring a sliding vowel.
            let centered = (VOICE_LOW..VOICE_HIGH).contains(&hz) && x > rms * 0.01 && {
                let (mid, power) = stereo_power(fft, k);
                mid > 0.91 * power
            };
            if centered {
                bands.include(hz, x);
            }
            if x <= spectrum[k - 1] || x < spectrum[k + 1] {
                continue;
            }
            let strength = x - 1.15 * spectrum[k - 3].max(spectrum[k + 3]);
            if strength < 0.0004 {
                continue;
            }
            if centered {
                centered_peaks += 1;
            }
            // Parabolic peak interpolation keeps a sliding note from
            // flickering between discrete FFT frequencies.
            let offset = 0.5 * (spectrum[k + 1] - spectrum[k - 1])
                / (2. * x - spectrum[k - 1] - spectrum[k + 1]);
            for (j, weight) in [
                (k - 1, 0.55 - offset),
                (k, 1. - 0.45 * offset.abs()),
                (k + 1, 0.55 + offset),
            ] {
                peaks[j] = peaks[j].max(strength * weight);
            }
        }
        // Sparse overtones and bass-heavy drum attacks are weak evidence
        // of speech. They still go through the pitched-note test below.
        let resonance = if centered_peaks >= 7 {
            let bass = spectrum[11..22].iter().copied().fold(0f32, f32::max);
            let floor = (0.025 * self.recent_peak).max(0.006) + 0.028 * bass;
            ((bands.level() - floor) * 17.).clamp(0., 0.94)
        } else {
            0.
        };
        let (pitch, note) = self.pitched_note(fft, &peaks, rms);
        (pitch, note, resonance)
    }

    fn pitched_note(&self, fft: &[Complex32], peaks: &[f32], rms: f32) -> (f32, f32) {
        // Score a harmonic series rather than the loudest bin. Discount a
        // solitary strong partial and penalize missing low harmonics.
        let mut best = 0.;
        let mut pitch = 0.;
        let mut amplitude = 0.;
        for hz in (80..=800).step_by(2) {
            let f = hz as f32;
            let mut sum = 0.;
            let mut strongest = 0f32;
            let mut hits = 0;
            let mut previous = false;
            let mut adjacent = 0;
            for harmonic in 1..=14 {
                let k = (harmonic as f32 * f / HZ + 0.5) as usize;
                if k > LIMIT {
                    break;
                }
                let x = peaks[k];
                let present = x > 0.0006;
                if present {
                    sum += x;
                    strongest = strongest.max(x);
                    hits += 1;
                    if previous {
                        adjacent += 1;
                    }
                }
                previous = present;
            }
            if hits < 3 || adjacent == 0 {
                continue;
            }
            // Below the low cut, bass overtones can resemble a second voice.
            let support = (sum - strongest) * (f / (15. * HZ)).min(1.).sqrt();
            let continuity = if (f - self.contour.pitch).abs() < f * 0.08 {
                1.12
            } else {
                1.
            };
            let score = support * (adjacent as f32 / hits as f32).sqrt() * continuity;
            if score > best {
                best = score;
                pitch = f;
                amplitude = support;
            }
        }
        // Track the phrase through changes of note. Requiring almost pure
        // mono at every onset loses doubled vocals and stereo reverb.
        let continuing = self.contour.pitch > 0.;
        let (min_support, min_center) = if continuing {
            (0.16, 0.86)
        } else {
            (0.26, 0.91)
        };
        if best < rms * min_support {
            return (0., 0.);
        }
        // Score the winning harmonics together. Individual centered peaks
        // can belong to different instruments spread across the stereo mix.
        let mut center = 0.;
        let mut combined = 0.;
        let mut partials = 0;
        let mut low = [0.; 3];
        // Below the low cut the first usable partial is the octave.
        let start = if pitch < 14.5 * HZ { 2 } else { 1 };
        for harmonic in start..=14 {
            let k = (harmonic as f32 * pitch / HZ + 0.5) as usize;
            if k > LIMIT {
                break;
            }
            if k < 15 || peaks[k] <= 0.04 * rms {
                continue;
            }
            if let Some(x) = low.get_mut(harmonic - start) {
                *x = peaks[k];
            }
            let (mid, power) = stereo_power(fft, k);
            center += mid;
            combined += power;
            partials += 1;
        }
        if partials < 3 || combined <= 0. || center < combined * min_center {
            return (0., 0.);
        }
        // A very centered voice can have a missing fundamental. Require
        // both low partials when the stereo image is less conclusive.
        let [first, second, third] = low;
        let low_pair = first > 0. && second > 0.;
        let centered = center >= combined * 0.99 && (first > 0. || second > 0.);
        if !continuing && !low_pair && !centered {
            return (0., 0.);
        }
        // A simple instrumental tone often has successively weaker overtones.
        if second < 0.7 * first && third < second && (!continuing || third > 0.) {
            return (0., 0.);
        }
        let concentration = ((best / rms - 0.14) * 2.8).clamp(0., 1.);
        let level = (amplitude / (amplitude + 0.05)) * concentration;
        (pitch, level)
    }
}

#[cfg(test)]
mod tests {
    use super::*;
    use crate::fft::{Analyzer, HOP};
    use std::f32::consts::TAU;

    fn desktop() -> Analyzer {
        let mut a = Analyzer::new();
        a.desktop = Some(Default::default());
        a
    }

    // Excite several partials as in a sustained vowel. No rhythmic envelope.
    fn vowel(t: f32, pitch: f32) -> f32 {
        [0.8, 0.6, 1., 0.4, 0.2, 0.15, 0.12, 0.2]
            .iter()
            .enumerate()
            .map(|(i, g)| g * (TAU * pitch * (i + 1) as f32 * t).sin())
            .sum::<f32>()
            * 0.08
    }

    fn run(a: &mut Analyzer, blocks: usize, mut signal: impl FnMut(f32) -> [f32; 2]) -> f32 {
        let mut peak = 0f32;
        for hop in 0..blocks {
            let frames =
                std::array::from_fn::<_, HOP, _>(|i| signal((hop * HOP + i) as f32 / RATE as f32));
            let v = a.process(&frames).vocal.unwrap();
            assert!(v.pitch.is_finite() && (0. ..=1.).contains(&v.level));
            peak = peak.max(v.level);
        }
        peak
    }

    #[test]
    fn follows_voiced_notes_between_beats_then_releases() {
        let mut a = desktop();
        for pitch in [98., 155., 220., 392., 660.] {
            run(&mut a, 92, |t| [vowel(t, pitch); 2]);
            let v = a.data.vocal.unwrap();
            assert!(
                v.level > 0.55 && (v.pitch - pitch).abs() < 6.,
                "{pitch}: {v:?}"
            );
        }
        assert!(
            a.data.beat_intensity < 0.03,
            "the high note outlasts the onset"
        );
        run(&mut a, 80, |_| [0.; 2]);
        assert_eq!(a.data.vocal.unwrap().level, 0.);
        assert_eq!(a.data.vocal.unwrap().pitch, 0.);
    }

    #[test]
    fn follows_a_widened_voice_across_a_change_of_note() {
        let mut a = desktop();
        // A delayed copy in the side channel simulates stereo doubling.
        // The second note has a wider image and jumps by more than 15%.
        for (pitch, width) in [(196., 0.22), (294., 0.35)] {
            run(&mut a, 64, |t| {
                let lead = vowel(t, pitch);
                let side = width * vowel(t - 0.003, pitch);
                [lead + side, lead - side]
            });
            let v = a.data.vocal.unwrap();
            assert!(
                v.level > 0.45 && (v.pitch - pitch).abs() < 6.,
                "{pitch}: {v:?}"
            );
        }
    }

    #[test]
    fn tracks_short_syllables_without_waiting_for_a_steady_note() {
        let mut a = desktop();
        for pitch in [155., 212., 185.] {
            // Sweep through a vowel in less than one long FFT window.
            // The three resonances move too quickly to hold a single pitch.
            let peak = run(&mut a, 15, |t| {
                let phase = TAU * (pitch * t + 680. * t * t);
                let envelope = (TAU * 6. * t).sin().max(0.);
                let sample = [0.7, 0.5, 1., 0.6, 0.4, 0.9, 0.3, 0.5, 0.7, 0.3]
                    .iter()
                    .enumerate()
                    .map(|(i, gain)| gain * (phase * (i + 1) as f32).sin())
                    .sum::<f32>();
                [0.08 * envelope * sample; 2]
            });
            assert!(peak > 0.18, "missed syllable at {pitch} Hz: {peak}");
            run(&mut a, 24, |_| [0.; 2]);
            assert_eq!(a.data.vocal.unwrap().level, 0.);
        }
    }

    #[test]
    fn rejects_kicks_noise_and_isolated_tones() {
        let mut a = desktop();
        let mut seed = 1u32;
        let drums = run(&mut a, 220, |t| {
            seed = seed.wrapping_mul(1664525).wrapping_add(1013904223);
            let noise = (seed as i32) as f32 / i32::MAX as f32;
            let x = t % 0.35;
            let kick = 0.7 * (TAU * 58. * x).sin() * (-17. * x).exp();
            [kick + 0.3 * noise * (-30. * (t + 0.175).rem_euclid(0.35)).exp(); 2]
        });
        assert!(drums < 0.12, "drums: {drums}");
        let tone = run(&mut a, 90, |t| [0.4 * (TAU * 440. * t).sin(); 2]);
        assert!(tone < 0.08, "tone: {tone}");
    }

    #[test]
    fn keeps_instrumental_harmonics_dark() {
        for pitch in [196., 262., 440.] {
            let mut a = desktop();
            // Centered synth with a fundamental and declining overtones.
            let synth = |t: f32| {
                let phase = TAU * pitch * t;
                let x = (1..=6)
                    .map(|i| (phase * i as f32).sin() / i as f32)
                    .sum::<f32>();
                [0.12 * x; 2]
            };
            assert_eq!(run(&mut a, 100, synth), 0., "synth at {pitch} Hz");
            run(&mut a, 70, |t| [vowel(t, pitch); 2]);
            assert!(a.data.vocal.unwrap().level > 0.5);
            run(&mut a, 36, synth);
            assert_eq!(a.data.vocal.unwrap().level, 0., "same pitch at {pitch} Hz");
        }
    }

    #[test]
    fn clears_voice_while_stereo_backing_continues() {
        let mut a = desktop();
        let backing = |t| {
            let x = vowel(t, 330.);
            [x, x * 0.4]
        };
        assert_eq!(run(&mut a, 70, backing), 0.);
        run(&mut a, 70, |t| [vowel(t, 196.); 2]);
        assert!(a.data.vocal.unwrap().level > 0.5);
        run(&mut a, 36, backing);
        assert_eq!(a.data.vocal.unwrap().level, 0.);
        assert_eq!(a.data.vocal.unwrap().pitch, 0.);
        assert_eq!(run(&mut a, 70, backing), 0.);
    }

    #[test]
    fn center_voice_survives_bass_and_wide_backing() {
        let mut a = desktop();
        run(&mut a, 90, |t| {
            let m = 0.5 * vowel(t, 196.) + 0.45 * (TAU * 65. * t).sin();
            let side = vowel(t, 310.);
            [m + side, m - side]
        });
        let v = a.data.vocal.unwrap();
        assert!(v.level > 0.45 && (v.pitch - 196.).abs() < 6., "{v:?}");
        let mut terminal = Analyzer::new();
        assert!(terminal.process(&[[0.; 2]; HOP]).vocal.is_none());
        assert!(terminal.data.percussion.is_none());
    }
}
