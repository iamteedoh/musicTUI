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
	eclipse
	eventHorizon
	styleCount
)

// VisualizerResponse matches musicGUI's 5 response modes exactly.
type VisualizerResponse string

const (
	ResponseBlend  VisualizerResponse = "Blend"
	ResponseFocus  VisualizerResponse = "Focus"
	ResponseRhythm VisualizerResponse = "Rhythm"
	ResponseBeats  VisualizerResponse = "Beats"
	ResponseOff    VisualizerResponse = "Off"
)

var responseOrder = []VisualizerResponse{
	ResponseBlend,
	ResponseFocus,
	ResponseRhythm,
	ResponseBeats,
	ResponseOff,
}

var responseLabels = map[VisualizerResponse]string{
	ResponseBlend:  "Blend",
	ResponseFocus:  "Vocal focus",
	ResponseRhythm: "Rhythm only",
	ResponseBeats:  "Beats only",
	ResponseOff:    "Original",
}

// Precomputed percussion spectral lobes matching desktop/ui/visuals.js.
var (
	pulseShapeLobe [audio.NumBins]float64
	kickLobe       [audio.NumBins]float64
	snareLobe      [audio.NumBins]float64
	cymbalLobe     [audio.NumBins]float64
)

const drumTraceLen = 96

func init() {
	lobe := func(dst *[audio.NumBins]float64, center, width float64) {
		for i := range dst {
			d := (float64(i) - center) / width
			dst[i] = math.Exp(-d * d)
		}
	}
	lobe(&pulseShapeLobe, float64(audio.NumBins-1)/2, 32)
	lobe(&kickLobe, 21, 16)
	lobe(&snareLobe, 69, 23)
	lobe(&cymbalLobe, 110, 14)
}

type MiniVisualizer struct {
	spectrum                               *audio.SharedSpectrum
	isPlaying                              bool
	heights                                []float64
	bins                                   [audio.NumBins]float64
	drums                                  [2][drumTraceLen]float64
	traceFrames                            int
	style                                  spectrumStyle
	response                               VisualizerResponse
	volumeReactive                         bool
	visualIntensity                        int
	playerLevel                            float64
	outputLevel                            float64
	preMixer                               bool
	intensity                              float64
	signalGain                             float64
	voice                                  float64
	pitch                                  float64
	energy                                 float64
	kickHit, snareHit, hatHit              float64
	motion                                 sceneMotion
	horizon                                horizonState
	trackSeed, coverHue                    float64
	Background                             string
	CellAspect                             float64
	themeKey                               string
	themeColors                            *[5]string
	noiseReduction, dynRangeCoef, peakGain float64
	palette                                *glowPalette
	pixels                                 []pixel
	buf                                    strings.Builder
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
func (v *MiniVisualizer) StyleIndex() int {
	return int(v.style)
}
func (v *MiniVisualizer) SetStyleIndex(i int) {
	n := int(styleCount)
	v.style = spectrumStyle(((i % n) + n) % n)
}
func (v *MiniVisualizer) SetStyleByName(name string) {
	for i := spectrumStyle(0); i < styleCount; i++ {
		if strings.EqualFold(styles[i].name, name) {
			v.style = i
			return
		}
	}
}
func StyleNames() []string {
	names := make([]string, styleCount)
	for i := spectrumStyle(0); i < styleCount; i++ {
		names[i] = styles[i].name
	}
	return names
}
func (v *MiniVisualizer) Mariposa() { v.style = mariposa }
func (v *MiniVisualizer) SelectScene(index int) {
	if index >= 0 && index < 10 {
		v.style = nebula + spectrumStyle(index)
	}
}

func (v *MiniVisualizer) Response() VisualizerResponse { return v.response }
func (v *MiniVisualizer) ResponseLabel() string {
	if lbl, ok := responseLabels[v.response]; ok {
		return lbl
	}
	return "Blend"
}
func (v *MiniVisualizer) SetResponse(key string) {
	r := VisualizerResponse(key)
	if _, ok := responseLabels[r]; ok {
		v.response = r
	} else {
		v.response = ResponseBlend
	}
	v.resetSignal()
}
func (v *MiniVisualizer) CycleResponse() string {
	for i, r := range responseOrder {
		if r == v.response {
			v.response = responseOrder[(i+1)%len(responseOrder)]
			v.resetSignal()
			return v.ResponseLabel()
		}
	}
	v.response = ResponseBlend
	return v.ResponseLabel()
}
func (v *MiniVisualizer) percussionOnly() bool {
	return v.response == ResponseRhythm || v.response == ResponseBeats
}

func (v *MiniVisualizer) SetVolumeReactive(enabled bool) {
	v.volumeReactive = enabled
	v.refreshVolume()
}
func (v *MiniVisualizer) SetVisualIntensity(pct int) {
	v.visualIntensity = min(200, max(0, pct))
	v.refreshVolume()
}
func (v *MiniVisualizer) SetPlayerVolume(pct int, preMixer bool) {
	v.playerLevel = float64(min(100, max(0, pct))) / 100.0
	v.preMixer = preMixer
	v.refreshVolume()
}
func (v *MiniVisualizer) SetOutputVolume(pct int) {
	v.outputLevel = float64(min(100, max(0, pct))) / 100.0
	v.refreshVolume()
}

// SetThemePalette syncs visualizer colors to an explicit theme, or nil for Auto.
func (v *MiniVisualizer) SetThemePalette(key string, colors *[5]string) {
	if key == v.themeKey && (colors == nil) == (v.themeColors == nil) {
		return
	}
	v.themeKey = key
	if colors != nil {
		cp := *colors
		v.themeColors = &cp
	} else {
		v.themeColors = nil
	}
	v.palette = nil
}

func (v *MiniVisualizer) refreshVolume() {
	scale := float64(v.visualIntensity) / 100.0
	next := 1.0
	if v.volumeReactive {
		next = math.Sqrt(v.playerLevel*v.outputLevel) * scale
	}
	gain := next
	if v.volumeReactive && !v.preMixer {
		gain = math.Sqrt(v.outputLevel) * scale
	}
	v.intensity = next
	v.signalGain = gain
	if next == 0 {
		v.resetSignal()
	}
}

// Nonlinear soft-boost above 100% intensity (matches desktop/ui/visuals.js).
func (v *MiniVisualizer) amplify(value float64) float64 {
	if v.signalGain <= 1 {
		return value * v.signalGain
	}
	return (value * v.signalGain) / (1 + (v.signalGain-1)*math.Abs(value))
}

func NewMiniVisualizer() *MiniVisualizer {
	setting := func(key string, fallback, low, high float64) float64 {
		value, err := strconv.ParseFloat(strings.TrimSpace(os.Getenv("MUSICTUI_VIZ_"+key)), 64)
		if err != nil || math.IsNaN(value) || math.IsInf(value, 0) {
			return fallback
		}
		return min(high, max(low, value))
	}
	v := &MiniVisualizer{
		clock:           time.Now,
		coverHue:        -1,
		response:        ResponseBlend,
		volumeReactive:  true,
		visualIntensity: 100,
		playerLevel:     1,
		outputLevel:     1,
		preMixer:        true,
		intensity:       1,
		signalGain:      1,
		noiseReduction:  setting("SMOOTHING", 32, 0, 100),
		dynRangeCoef:    setting("DYNRANGE_DB", 60, 1, 120) / 60,
		peakGain:        setting("GAIN", 2, 0.01, 20),
	}
	return v
}

func (v *MiniVisualizer) resetSignal() {
	v.horizon = horizonState{}
	clear(v.bins[:])
	clear(v.drums[0][:])
	clear(v.drums[1][:])
	v.traceFrames = 0
	v.voice, v.pitch, v.energy = 0, 0, 0
	v.kickHit, v.snareHit, v.hatHit = 0, 0, 0
}

func (v *MiniVisualizer) Reset() {
	clear(v.heights)
	v.resetSignal()
	v.motion = sceneMotion{}
	v.bpm = 0
	v.pulse = 0
	v.lastFrame = time.Time{}
}
func (v *MiniVisualizer) Pulse() float64 { return v.pulse }
func (v *MiniVisualizer) Voice() float64 { return v.voice }
func (v *MiniVisualizer) Pitch() float64 { return v.pitch }

func (v *MiniVisualizer) SetSpectrum(s *audio.SharedSpectrum) { v.spectrum = s }
func (v *MiniVisualizer) Update(playing bool)                 { v.isPlaying = playing }

// LastBPM returns the most recent tempo estimate (0 if unknown).
func (v *MiniVisualizer) LastBPM() int { return v.bpm }

func (v *MiniVisualizer) followVoice(voc audio.Vocal) {
	if v.response == ResponseOff {
		v.voice, v.pitch = 0, 0
		return
	}
	level := max(0.0, float64(voc.Level)-0.04)
	mult := 1.3
	if v.response == ResponseFocus {
		mult = 1.65
	}
	v.voice = min(1.0, math.Sqrt(level)*mult)
	if v.voice == 0 {
		v.pitch = 0
		return
	}
	targetPitch := 0.0
	if voc.Pitch > 0 {
		targetPitch = math.Tanh(math.Log2(float64(voc.Pitch)/220.0) * 0.85)
	}
	if v.pitch != 0 {
		v.pitch += (targetPitch - v.pitch) * 0.55
	} else {
		v.pitch = targetPitch
	}
}

func (v *MiniVisualizer) followRhythm(p audio.Percussion) {
	v.voice, v.pitch = 0, 0
	low, mid, high := float64(p.Low), float64(p.Mid), float64(p.High)
	v.kickHit = low
	copy(v.drums[0][:drumTraceLen-1], v.drums[0][1:])
	copy(v.drums[1][:drumTraceLen-1], v.drums[1][1:])
	if v.response == ResponseBeats {
		v.snareHit, v.hatHit = 0, 0
		e := max(0.0, (low-0.08)/0.92)
		v.energy = e
		v.pulse = e
		for i := range v.bins {
			v.bins[i] = pulseShapeLobe[i] * e
		}
		v.drums[0][drumTraceLen-1] = e
		v.drums[1][drumTraceLen-1] = e
	} else {
		v.snareHit = mid
		v.hatHit = high
		v.pulse = clamp01(max(low, mid*0.88, high*0.65))
		v.energy = clamp01(max(low, mid, high))
		for i := range v.bins {
			v.bins[i] = max(kickLobe[i]*low, snareLobe[i]*mid, cymbalLobe[i]*high)
		}
		v.drums[0][drumTraceLen-1] = low
		v.drums[1][drumTraceLen-1] = max(mid, high)
	}
	if v.energy > 0 {
		v.traceFrames = drumTraceLen
	} else if v.traceFrames > 0 {
		v.traceFrames--
	}
}

func (v *MiniVisualizer) View(th theme.Theme, width, height int) string {
	if width < 5 || height < 1 {
		return ""
	}
	if v.style != eventHorizon && v.horizon.fade > 0 {
		v.horizon = horizonState{}
	}
	cells := width - 4
	numBars := cells * 2
	if len(v.heights) != numBars {
		v.heights = make([]float64, numBars)
	}
	if v.palette == nil || v.palette.style != v.style || v.palette.light != (th.Tier == theme.TierLight) || v.palette.themeKey != v.themeKey {
		v.palette = newGlowPalette(th.Tier == theme.TierLight, v.Background, v.style, v.coverHue, v.themeKey, v.themeColors)
	}
	dt := 1. / 60
	now := v.clock()
	if !v.lastFrame.IsZero() {
		dt = min(0.25, max(0., now.Sub(v.lastFrame).Seconds()))
	}
	v.lastFrame = now
	var data audio.SpectrumData
	if v.spectrum != nil && v.isPlaying && v.intensity > 0 {
		data = v.spectrum.Read()
		v.step(data, numBars, dt)
	} else {
		v.pulse = 0
		v.bpm = 0
		v.voice *= math.Exp(-14 * dt)
		if v.voice < 0.01 {
			v.voice = 0
		}
		v.kickHit, v.snareHit, v.hatHit = 0, 0, 0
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
	} else if v.style == eventHorizon {
		v.newCanvas(cells, height).eventHorizon(dt, &data)
	} else if v.style == eclipse || (v.style >= mariposa && v.style <= digitalRain) {
		v.scene(cells, height, dt, &data)
	} else {
		v.mirror(cells, height)
	}
	if v.voice > 0.02 && !v.percussionOnly() && v.response != ResponseOff {
		v.drawContour(cells, height)
	}
	return v.paint(cells, height)
}

func (v *MiniVisualizer) columns(cells, height int) string {
	v.buf.Reset()
	out := &v.buf
	levels := [9]rune{' ', '▁', '▂', '▃', '▄', '▅', '▆', '▇', '█'}
	for row := range height {
		if row > 0 {
			out.WriteByte('\n')
		}
		out.WriteString("  ")
		bottom := (height - row - 1) * 8
		last := ""
		for c := range cells {
			k := 2 * c
			level := int(math.Round(8 * float64(height) * clamp01(v.amplify(v.peakGain*max(v.heights[k], v.heights[k+1])))))
			if level <= bottom {
				out.WriteByte(' ')
				continue
			}
			ink := v.palette.ink[c*(hues-1)/max(1, cells-1)][4+row*8/height]
			if ink != last {
				out.WriteString(ink)
				last = ink
			}
			out.WriteRune(levels[min(8, level-bottom)])
		}
		out.WriteString(v.palette.reset)
		out.WriteString("  ")
	}
	return out.String()
}

func (v *MiniVisualizer) step(data audio.SpectrumData, numBars int, dt float64) {
	v.bpm = int(data.BPM + 0.5)
	release := math.Exp(-dt / (0.018 + v.noiseReduction*0.002))

	if v.percussionOnly() {
		v.followRhythm(data.Percussion)
	} else if v.response == ResponseFocus {
		v.followVoice(data.Vocal)
		v.kickHit, v.snareHit, v.hatHit = 0, 0, 0
		v.energy = v.voice*0.88 + float64(data.Energy)*0.12
		v.pulse = clamp01(v.voice * 0.85)
		centerBin := 58.0 + v.pitch*26.0
		formant2 := centerBin + 20.0
		formant3 := centerBin + 36.0
		for i := range v.bins {
			src := float64(data.Magnitudes[i])
			target := src * 0.15
			if v.voice > 0 {
				d1 := (float64(i) - centerBin) / 14.0
				d2 := (float64(i) - formant2) / 16.0
				d3 := (float64(i) - formant3) / 14.0
				vocalShape := math.Exp(-d1*d1) + 0.65*math.Exp(-d2*d2) + 0.4*math.Exp(-d3*d3)
				bandGate := 0.0
				if i >= 28 && i <= 104 {
					bandGate = src * v.voice * 0.72
				}
				target = min(1.0, max(target, v.voice*min(1.0, vocalShape*0.92), bandGate))
			}
			v.bins[i] = target
		}
	} else {
		v.followVoice(data.Vocal)
		p := data.Percussion
		v.kickHit = max(float64(p.Low), float64(data.BeatIntensity)*0.75)
		v.snareHit = float64(p.Mid)
		v.hatHit = float64(p.High)
		v.energy = min(1.0, float64(data.Energy)*0.85+v.voice*0.25)
		v.pulse = clamp01(max(float64(data.BeatIntensity), v.kickHit*0.95, v.snareHit*0.5, v.voice*0.45))
		centerBin := 58.0 + v.pitch*26.0
		for i := range v.bins {
			target := float64(data.Magnitudes[i])
			if v.voice > 0 && i >= 24 && i <= 108 {
				d := (float64(i) - centerBin) / 18.0
				target = min(1.0, target+v.voice*0.28*math.Exp(-d*d))
			}
			v.bins[i] = target
		}
	}

	for n := range numBars {
		var mag float64
		if numBars <= audio.NumBins {
			lo, hi := n*audio.NumBins/numBars, (n+1)*audio.NumBins/numBars
			for _, x := range v.bins[lo:hi] {
				mag = max(mag, x)
			}
		} else {
			pos := float64(n) * (audio.NumBins - 1) / float64(numBars-1)
			lo := min(int(pos), audio.NumBins-2)
			frac := pos - float64(lo)
			mag = (1-frac)*v.bins[lo] + frac*v.bins[lo+1]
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

// Overture is a still illustration. It has its own canvas so opening a
// source or returning home cannot advance a song's animation or meters.
func Overture(th theme.Theme, width, height int, cellAspect float64) string {
	if height < 6 || width < 25 {
		return SpectrumMark(th)
	}
	cols := min(120, width) - 4
	v := &MiniVisualizer{intensity: 1, signalGain: 1, peakGain: 1, pulse: .35, CellAspect: cellAspect}
	v.palette = newGlowPalette(th.Tier == theme.TierLight, "", eclipse, -1, "", nil)
	v.pixels = make([]pixel, cols*height)
	v.heights = make([]float64, 2*cols)
	for i := range v.heights {
		v.heights[i] = .3 + .55*seed(i)
	}
	c := v.newCanvas(cols, height)
	c.fade, c.bass, c.mids, c.highs, c.travel = 1, .65, .5, .6, 1.7
	c.eclipse()
	return v.paint(cols, height)
}
