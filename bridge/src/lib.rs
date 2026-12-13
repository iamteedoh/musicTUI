pub mod equalizer;
pub mod fft;
pub mod player;
pub mod plex;
pub mod sink;
pub mod spectrum;
pub mod visualizer;

pub use player::{AudioError, AudioEvent, AudioPlayer};
pub use spectrum::SpectrumData;
