/// Estimated voiced component of the music mix for desktop visuals.
#[derive(Clone, Copy, Debug, Default, serde::Serialize)]
pub struct Vocal {
    pub level: f32,
    pub pitch: f32,
}

/// Independent attack envelopes for low drums, snares and cymbals.
#[derive(Clone, Copy, Debug, Default, serde::Serialize)]
pub struct Percussion {
    pub low: f32,
    pub mid: f32,
    pub high: f32,
}

/// Frequency band energy levels
#[derive(Debug, Clone, Default)]
pub struct BandEnergy {
    pub bass: f32,
    pub mids: f32,
    pub highs: f32,
}

/// Processed audio spectrum data shared between FFT thread and TUI renderer.
///
/// Updated by the FFT processor at ~60 Hz and read by visualizers during render.
#[derive(Debug, Clone)]
pub struct SpectrumData {
    pub vocal: Option<Vocal>,
    pub percussion: Option<Percussion>,
    /// Frequency magnitude bins (logarithmically scaled), typically 64-128 bins
    pub magnitudes: Vec<f32>,

    /// Raw waveform samples for the current window (for oscilloscope/waveform views)
    pub waveform: Vec<f32>,

    /// A short PCM window with the original stereo phase for the scope.
    pub scope: Vec<[i16; 2]>,

    /// Peak values per bin (with slow decay for "peak hold" effect)
    pub peaks: Vec<f32>,

    /// Pre-computed band energy
    pub bands: BandEnergy,

    /// Overall energy (RMS of magnitudes)
    pub energy: f32,

    /// Real stereo channel energy (RMS from raw audio, not FFT)
    pub left_energy: f32,
    pub right_energy: f32,

    /// Beat detection flag — true only on the analysis frame an onset fires.
    pub beat: bool,

    /// Continuous beat envelope (0..1): jumps to 1.0 on a detected onset and
    /// decays smoothly. Unlike `beat`, this is safe to sample at a lower rate
    /// (the emit loop) without missing transient pulses, and drives smooth
    /// beat-reactive motion in the renderer.
    pub beat_intensity: f32,

    /// Estimated tempo in beats per minute (0.0 until enough onsets are seen).
    pub bpm: f32,

    /// Sample rate of the audio stream
    pub sample_rate: u32,
}

impl Default for SpectrumData {
    fn default() -> Self {
        let num_bins = 128;
        Self {
            vocal: None,
            percussion: None,
            magnitudes: vec![0.0; num_bins],
            waveform: vec![0.0; 1024],
            scope: vec![[0; 2]; 512],
            peaks: vec![0.0; num_bins],
            bands: BandEnergy::default(),
            energy: 0.0,
            left_energy: 0.0,
            right_energy: 0.0,
            beat: false,
            beat_intensity: 0.0,
            bpm: 0.0,
            sample_rate: 44100,
        }
    }
}

impl SpectrumData {
    /// Get magnitude for a normalized position (0.0 = lowest freq, 1.0 = highest)
    pub fn magnitude_at(&self, pos: f32) -> f32 {
        if self.magnitudes.is_empty() {
            return 0.0;
        }
        let idx = (pos * (self.magnitudes.len() - 1) as f32).round() as usize;
        self.magnitudes[idx.min(self.magnitudes.len() - 1)]
    }
}
