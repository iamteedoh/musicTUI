package components

import (
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/iamteedoh/musicTUI/internal/audio"
	"github.com/iamteedoh/musicTUI/internal/theme"
)

type spectrumStyle uint8

const (
	aurora spectrumStyle = iota
	mariposa
	nebula
	loom
	pulsar
	hyperdrive
	prism
	liquid
	northernLights
	singularity
	oscilloscope
	digitalRain
	orbit
	columns
	styleCount
)

type MiniVisualizer struct {
	spectrum                               *audio.SharedSpectrum
	isPlaying                              bool
	heights                                []float64
	style                                  spectrumStyle
	motion                                 sceneMotion
	trackSeed, coverHue                    float64
	Background                             string
	noiseReduction, dynRangeCoef, peakGain float64
	palette                                *glowPalette
	pixels                                 []pixel
	bpm                                    int
	pulse                                  float64
	clock                                  func() time.Time
	lastFrame                              time.Time
}

func (v *MiniVisualizer) Radial(width, height int) bool {
	return v.style == orbit && height >= 4 && width >= 20
}
func (v *MiniVisualizer) NextStyle()    { v.style = (v.style + 1) % styleCount }
func (v *MiniVisualizer) PrevStyle()    { v.style = (v.style + styleCount - 1) % styleCount }
func (v *MiniVisualizer) Style() string { return styles[v.style].name }
func (v *MiniVisualizer) Mariposa()     { v.style = mariposa }
func (v *MiniVisualizer) SelectScene(index int) {
	if index >= 0 && index < 10 {
		v.style = nebula + spectrumStyle(index)
	}
}

func NewMiniVisualizer() *MiniVisualizer {
	setting := func(key string, fallback, low, high float64) float64 {
		value, err := strconv.ParseFloat(strings.TrimSpace(os.Getenv("MUSICTUI_VIZ_"+key)), 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			return fallback
		}
		return min(high, max(low, value))
	}
	return &MiniVisualizer{
		clock:          time.Now,
		coverHue:       -1,
		noiseReduction: setting("SMOOTHING", 32, 0, 100),
		dynRangeCoef:   setting("DYNRANGE_DB", 60, 1, 120) / 60,
		peakGain:       setting("GAIN", 2, 0.01, 20),
	}
}

func (v *MiniVisualizer) Reset() {
	clear(v.heights)
	v.motion = sceneMotion{}
	v.bpm = 0
	v.pulse = 0
	v.lastFrame = time.Time{}
}
func (v *MiniVisualizer) Pulse() float64 { return v.pulse }

func (v *MiniVisualizer) SetSpectrum(s *audio.SharedSpectrum) { v.spectrum = s }
func (v *MiniVisualizer) Update(playing bool)                 { v.isPlaying = playing }

// LastBPM returns the most recent tempo estimate (0 if unknown).
func (v *MiniVisualizer) LastBPM() int { return v.bpm }

func (v *MiniVisualizer) View(th theme.Theme, width, height int) string {
	if width < 5 || height < 1 {
		return ""
	}
	cells := width - 4
	numBars := cells * 2
	if len(v.heights) != numBars {
		v.heights = make([]float64, numBars)
	}
	if v.palette == nil || v.palette.style != v.style || v.palette.light != (th.Tier == theme.TierLight) {
		v.palette = newGlowPalette(th.Tier == theme.TierLight, v.Background, v.style, v.coverHue)
	}
	dt := 1. / 60
	now := v.clock()
	if !v.lastFrame.IsZero() {
		dt = min(0.25, max(0., now.Sub(v.lastFrame).Seconds()))
	}
	v.lastFrame = now
	var data audio.SpectrumData
	if v.spectrum != nil && v.isPlaying {
		data = v.spectrum.Read()
		v.step(data, numBars, dt)
	} else {
		v.pulse = 0
		v.bpm = 0
		for i := range v.heights {
			v.heights[i] *= math.Exp(-10 * dt)
		}
	}
	if v.style == columns {
		return v.columns(cells, height)
	}
	if len(v.pixels) != cells*height {
		v.pixels = make([]pixel, cells*height)
	} else {
		clear(v.pixels)
	}
	if v.Radial(width, height) {
		v.ring(cells, height)
	} else if v.style >= mariposa && v.style <= digitalRain {
		v.scene(cells, height, dt, &data)
	} else {
		v.mirror(cells, height)
	}
	return v.paint(cells, height)
}

func (v *MiniVisualizer) columns(cells, height int) string {
	var out strings.Builder
	levels := [9]rune{' ', '▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}
	for row := range height {
		if row > 0 {
			out.WriteByte('\n')
		}
		out.WriteString("  ")
		bottom := (height - row - 1) * 8
		for c := range cells {
			k := 2 * c
			level := int(math.Round(8 * float64(height) * clamp01(v.peakGain*max(v.heights[k], v.heights[k+1]))))
			if level <= bottom {
				out.WriteByte(' ')
				continue
			}
			out.WriteString(v.palette.ink[c*(hues-1)/max(1, cells-1)][4+row*8/height])
			out.WriteRune(levels[min(8, level-bottom)])
		}
		out.WriteString(v.palette.reset)
		out.WriteString("  ")
	}
	return out.String()
}

func (v *MiniVisualizer) step(data audio.SpectrumData, numBars int, dt float64) {
	v.bpm = int(data.BPM + 0.5)
	v.pulse = clamp01(float64(data.BeatIntensity))
	release := math.Exp(-dt / (0.018 + v.noiseReduction*0.002))
	for n := range numBars {
		var mag float64
		if numBars <= audio.NumBins {
			lo, hi := n*audio.NumBins/numBars, (n+1)*audio.NumBins/numBars
			for _, x := range data.Magnitudes[lo:hi] {
				mag = max(mag, float64(x))
			}
		} else {
			pos := float64(n) * (audio.NumBins - 1) / float64(numBars-1)
			lo := min(int(pos), audio.NumBins-2)
			frac := pos - float64(lo)
			mag = (1-frac)*float64(data.Magnitudes[lo]) + frac*float64(data.Magnitudes[lo+1])
		}
		// Keep headroom for transients. A loud bass note must never turn down
		// unrelated treble bars, and a beat must never light a silent band.
		target := 0.5 * math.Pow(clamp01(mag), 1.18*v.dynRangeCoef)
		v.heights[n] = max(target, v.heights[n]*release)
	}
}

func clamp01(f float64) float64 {
	if f < 0 {
		return 0
	}
	if f > 1 {
		return 1
	}
	return f
}

// hslHex converts an HSL color to "#RRGGBB". h in [0,360), s and l in [0,1].
func hslHex(h, s, l float64) string {
	cc := (1 - math.Abs(2*l-1)) * s
	hp := math.Mod(h, 360) / 60.0
	x := cc * (1 - math.Abs(math.Mod(hp, 2)-1))
	var r, g, b float64
	switch {
	case hp < 1:
		r, g, b = cc, x, 0
	case hp < 2:
		r, g, b = x, cc, 0
	case hp < 3:
		r, g, b = 0, cc, x
	case hp < 4:
		r, g, b = 0, x, cc
	case hp < 5:
		r, g, b = x, 0, cc
	default:
		r, g, b = cc, 0, x
	}
	m := l - cc/2
	return fmt.Sprintf("#%02X%02X%02X",
		clamp8((r+m)*255), clamp8((g+m)*255), clamp8((b+m)*255))
}

func clamp8(f float64) int {
	if f < 0 {
		return 0
	}
	if f > 255 {
		return 255
	}
	return int(f)
}

// SpectrumMark is a stationary logotype, separate from measured audio.
func SpectrumMark(th theme.Theme) string {
	levels := []int{1, 3, 5, 3, 2, 6, 9, 7, 4, 2, 4, 8, 12, 9, 6, 4, 6, 8, 5, 3, 2, 6, 10, 7, 4, 2, 3, 5, 3, 1}
	var lines []string
	for row := 2; row >= 0; row-- {
		var line strings.Builder
		for i, h := range levels {
			n := max(0, min(4, h-row*4))
			light := 0.62
			if th.Tier == theme.TierLight {
				light = 0.4
			}
			color := lipgloss.Color(hslHex(166.+205.*float64(i)/float64(len(levels)-1), 0.78, light))
			line.WriteString(lipgloss.NewStyle().Foreground(color).Render(string([]rune(" ▂▄▆█")[n])))
		}
		lines = append(lines, line.String())
	}
	return strings.Join(lines, "\n")
}
