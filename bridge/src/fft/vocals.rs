// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI vocal contour
// ## Date Created: 2026-12-12
// ## Description: Estimate voiced energy and pitch from the existing stereo transform.

use super::{Complex32, LONG, RATE, SHORT};
use crate::spectrum::Vocal;

const HZ: f32 = RATE as f32 / LONG as f32;
const LIMIT: usize = (4200. / HZ) as usize;

// Decompose packed stereo FFT bin k into mid, side, total power and L/R balance.
// In the packed FFT (L + iR):
//   2*L[k] = Z[k] + conj(Z[N-k])
//   2*R[k] = -i*(Z[k] - conj(Z[N-k]))
//   2*(L+R) = (a.re + b.re + a.im + b.im) + i*(a.im - b.im - a.re + b.re)
// A real centered vocal with stereo reverb/doubling/wide backing still has
// balanced L/R power (lr_balance ≈ 0.85..1.0) and mid > side (in_phase > 0.60),
// whereas panned instruments have low lr_balance and anti-phase sides have low in_phase.
fn stereo_metrics(fft: &[Complex32], k: usize) -> (f32, f32, f32) {
    let (a, b) = (fft[k], fft[fft.len() - k]);
    let l_re = a.re + b.re;
    let l_im = a.im - b.im;
    let r_re = a.im + b.im;
    let r_im = b.re - a.re;
    let l_pow = l_re * l_re + l_im * l_im;
    let r_pow = r_re * r_re + r_im * r_im;
    let total = 2. * (l_pow + r_pow);
    let m_re = l_re + r_re;
    let m_im = l_im + r_im;
    let mid = m_re * m_re + m_im * m_im;
    let balance = 2. * (l_pow * r_pow).sqrt() / (l_pow + r_pow + 1e-12);
    (mid, total, balance)
}

// Center-channel spectral extraction (Mid minus Side) gated by L/R panning balance.
// Subtracts wide stereo guitars, synths and reverb while preserving centered lead vocals.
fn center_magnitude(fft: &[Complex32], k: usize) -> f32 {
    let (mid, total, balance) = stereo_metrics(fft, k);
    let bal_gate = ((balance - 0.75) / 0.25).clamp(0., 1.);
    if bal_gate <= 0. {
        return 0.;
    }
    let side = (total - mid).max(0.);
    let excess = (mid - side).max(0.);
    excess.sqrt() * bal_gate / fft.len() as f32
}

// Broad regions for vowel resonances (F1, F2, F3). Require energy across at
// least two bands so a single pure tone cannot trigger the vocal response,
// while warm vowels ("oo"/"oh") with softer F3 still track cleanly.
const VOICE_LOW: f32 = 300.;
const VOICE_HIGH: f32 = 3800.;

#[derive(Default)]
struct VoiceBands([f32; 3]);

impl VoiceBands {
    fn include(&mut self, hz: f32, amplitude: f32) {
        let band = if hz < 900. {
            0
        } else if hz < 1800. {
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

// The 23 ms window follows consonants, rap cadence and rapid vowel changes
// that smear together in the 93 ms window used for musical pitch.
fn syllable_level(short: &[Complex32]) -> f32 {
    const BIN: f32 = RATE as f32 / SHORT as f32;
    let mut bands = VoiceBands::default();
    let mut voice_energy = 0f32;
    for k in (VOICE_LOW / BIN) as usize..=(VOICE_HIGH / BIN) as usize {
        let amp = center_magnitude(short, k);
        voice_energy += amp * amp;
        bands.include(k as f32 * BIN, amp);
    }
    // Discount broadband snare/hi-hat noise bursts that spill flat energy above 5 kHz.
    let mut hf_noise = 0f32;
    for k in (5000. / BIN) as usize..=(11000. / BIN) as usize {
        let amp = center_magnitude(short, k);
        hf_noise += amp * amp;
    }
    if hf_noise > voice_energy * 0.45 {
        return 0.;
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
    last_note: f32,
    last_resonance: f32,
    skip: u8,
}

impl Tracker {
    pub(super) fn update(&mut self, fft: &[Complex32], short: &[Complex32]) -> Vocal {
        // Measure the heavier long-FFT pitch/harmonic series every 2 hops (~11.6 ms),
        // while updating fast short-window syllables every single hop (~5.8 ms) so
        // rapid vocal articulations never lag.
        if self.skip == 0 {
            self.skip = 1;
            let (pitch, mut note, resonance) = self.measure(fft);
            // One isolated match is often a chord or a drum attack. Confirm
            // the same pitched sound on the next estimate before lighting up.
            if self.contour.pitch == 0. && (pitch - self.candidate).abs() > pitch * 0.08 {
                note = 0.;
            }
            self.candidate = pitch;
            self.last_note = note;
            self.last_resonance = resonance;
            let v = &mut self.contour;
            if note > 0. {
                if v.pitch == 0. || v.level < 0.05 {
                    v.pitch = pitch;
                } else {
                    v.pitch += 0.45 * (pitch - v.pitch);
                }
            }
        } else {
            self.skip -= 1;
        }
        // Speech & rap can move the trace without holding a fixed pitch. Require
        // short and long center-extracted windows to agree, while keeping sung
        // phrases lively and continuous across vibrato and stereo backing.
        let floor = (self.recent_peak * 0.055).max(0.01);
        let syllable = ((syllable_level(short) - floor) * 13.).clamp(0., 1.);
        let speech = (self.last_resonance * syllable).sqrt();
        let note = self.last_note;
        let confidence = (note * 2.8 - 0.3).clamp(0.32, 1.);
        let target = speech.max(note.min(note * confidence + syllable * 0.85));
        let v = &mut self.contour;
        let rate = if target > v.level { 0.65 } else { 0.32 };
        v.level += (target - v.level) * rate;
        if v.level < 0.04 {
            *v = Vocal::default();
        }
        *v
    }

    fn measure(&mut self, fft: &[Complex32]) -> (f32, f32, f32) {
        // Ignore the kick region. Low voices still have higher partials.
        // Use center-extracted magnitudes so wide stereo backing cannot drown
        // out centered lead vocals or inflate the local RMS floor.
        let mut spectrum = [0.; LIMIT + 4];
        let mut peaks = [0f32; LIMIT + 2];
        let mut total = 0.;
        for (k, x) in spectrum.iter_mut().enumerate().skip(11) {
            *x = center_magnitude(fft, k);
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
            let centered = (VOICE_LOW..VOICE_HIGH).contains(&hz) && x > rms * 0.01 && {
                let (mid, power, balance) = stereo_metrics(fft, k);
                balance >= 0.78 && mid > 0.60 * power
            };
            if centered {
                bands.include(hz, x);
            }
            if x <= spectrum[k - 1] || x < spectrum[k + 1] {
                continue;
            }
            let strength = x - 1.12 * spectrum[k - 3].max(spectrum[k + 3]);
            if strength < 0.00035 {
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
        // Reject broadband percussion bursts via upper-spectrum noise ratio.
        let mut hf_noise = 0f32;
        for k in (5000. / HZ) as usize..=((10000. / HZ) as usize).min(LONG / 2 - 1) {
            let amp = center_magnitude(fft, k);
            hf_noise += amp * amp;
        }
        let noise_ok = hf_noise <= total * 0.35;
        // Require rich formant peak structure for unpitched speech/rap; simple
        // 6-partial harmonic synths are rejected here and in pitched_note below.
        let resonance = if centered_peaks >= 7 && noise_ok {
            let bass = spectrum[11..22].iter().copied().fold(0f32, f32::max);
            let floor = (0.02 * self.recent_peak).max(0.005) + 0.025 * bass;
            ((bands.level() - floor) * 19.).clamp(0., 0.96)
        } else {
            0.
        };
        let (pitch, note) = self.pitched_note(fft, &peaks, rms);
        (pitch, note, resonance)
    }

    fn pitched_note(&self, fft: &[Complex32], peaks: &[f32], rms: f32) -> (f32, f32) {
        // Score a harmonic series rather than the loudest bin. Discount a
        // solitary strong partial and penalize missing low harmonics.
        // Use a perceptually uniform quarter-tone log grid (~160 candidates instead
        // of 361) then refine locally for sub-Hz accuracy at ~2.2x lower CPU.
        const INV_HZ: f32 = 1. / HZ;
        const LOW_CUT: f32 = 15. * HZ;
        let score_pitch = |f: f32| -> (f32, f32) {
            let step = f * INV_HZ;
            let mut sum = 0.;
            let mut strongest = 0f32;
            let mut hits = 0u32;
            let mut previous = false;
            let mut adjacent = 0u32;
            let mut pos = step;
            for _ in 1..=14 {
                let k = (pos + 0.5) as usize;
                pos += step;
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
                return (0., 0.);
            }
            // Below the low cut, bass overtones can resemble a second voice.
            let support = (sum - strongest) * (f / LOW_CUT).min(1.).sqrt();
            let continuity = if (f - self.contour.pitch).abs() < f * 0.08 {
                1.12
            } else {
                1.
            };
            let score = support * (adjacent as f32 / hits as f32).sqrt() * continuity;
            (score, support)
        };

        let mut best = 0.;
        let mut pitch = 0.;
        let mut amplitude = 0.;
        let mut f = 80f32;
        while f <= 800. {
            let (score, support) = score_pitch(f);
            if score > best {
                best = score;
                pitch = f;
                amplitude = support;
            }
            f *= 1.0145453; // quarter-tone (~25 cents)
        }
        // Fine local refinement around the winning pitch candidate.
        if pitch > 0. {
            let span = (pitch * 0.015).max(1.);
            for d in [-2, -1, 1, 2] {
                let cand = (pitch + d as f32 * span * 0.5).clamp(80., 800.);
                let (score, support) = score_pitch(cand);
                if score > best {
                    best = score;
                    pitch = cand;
                    amplitude = support;
                }
            }
        }
        // Track the phrase through stereo reverb, vocal doubling, and wide mixes.
        // Panning balance separates centered singers from panned backing instruments
        // without requiring an unrealistic >91% pure-mono signal.
        let continuing = self.contour.pitch > 0.;
        let (min_support, min_center, min_balance) = if continuing {
            (0.12, 0.58, 0.76)
        } else {
            (0.18, 0.64, 0.80)
        };
        if best < rms * min_support {
            return (0., 0.);
        }
        // Score the winning harmonics together. Individual centered peaks
        // can belong to different instruments spread across the stereo mix.
        let mut center = 0.;
        let mut combined = 0.;
        let mut bal_weight = 0.;
        let mut partials = 0;
        let mut low = [0.; 3];
        // Below the low cut the first usable partial is the octave.
        let start = if pitch < 14.5 * HZ { 2 } else { 1 };
        for harmonic in start..=14 {
            let k = (harmonic as f32 * pitch / HZ + 0.5) as usize;
            if k > LIMIT {
                break;
            }
            if k < 15 || peaks[k] <= 0.035 * rms {
                continue;
            }
            if let Some(x) = low.get_mut(harmonic - start) {
                *x = peaks[k];
            }
            let (mid, power, balance) = stereo_metrics(fft, k);
            center += mid;
            combined += power;
            bal_weight += balance * power;
            partials += 1;
        }
        if partials < 3
            || combined <= 0.
            || center < combined * min_center
            || bal_weight < combined * min_balance
        {
            return (0., 0.);
        }
        // A very centered voice can have a missing fundamental. Require
        // both low partials when the stereo image is less conclusive.
        let [first, second, third] = low;
        let low_pair = first > 0. && second > 0.;
        let centered = center >= combined * 0.90 && (first > 0. || second > 0.);
        if !continuing && !low_pair && !centered {
            return (0., 0.);
        }
        // A simple instrumental tone (e.g. sawtooth 1/i) has strictly declining
        // overtones without vocal-tract formant boost.
        if second < 0.7 * first && third < second && (!continuing || third > 0.) {
            return (0., 0.);
        }
        let concentration = ((best / rms - 0.11) * 2.9).clamp(0., 1.);
        let level = (amplitude / (amplitude + 0.045)) * concentration;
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

    #[test]
    fn tracks_real_mix_vocal_with_stereo_reverb_and_wide_backing() {
        let mut a = desktop();
        // Simulate a commercial pop/rock chorus: centered lead vocal with heavy
        // stereo reverb/doubling (side = 0.55 * delayed vocal) over wide stereo
        // synths/guitars. Previously rejected because mid/total < 0.91.
        run(&mut a, 80, |t| {
            let lead = vowel(t, 247.);
            let reverb_l = 0.5 * vowel(t - 0.011, 247.);
            let reverb_r = 0.5 * vowel(t - 0.019, 247.);
            let wide_pad = 0.7 * vowel(t, 165.);
            [
                lead + reverb_l + wide_pad,
                lead + reverb_r - wide_pad,
            ]
        });
        let v = a.data.vocal.unwrap();
        assert!(
            v.level > 0.4 && (v.pitch - 247.).abs() < 8.,
            "dropped real-mix vocal with reverb: {v:?}"
        );
    }
}
