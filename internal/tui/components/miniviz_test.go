package components

import (
	"image"
	"image/color"
	"math"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/iamteedoh/musicTUI/internal/audio"
	"github.com/iamteedoh/musicTUI/internal/theme"
)

// fakeClock advances a MiniVisualizer's notion of time by a fixed step per
// frame, so the dt-driven physics is deterministic in tests.
func fakeClock(step time.Duration) func() time.Time {
	now := time.Unix(1000, 0)
	return func() time.Time {
		now = now.Add(step)
		return now
	}
}

// The rendered frame must always be exactly the requested number of rows;
// the panel layout stacks sections by line count, so an off-by-one here
// shifts every section below the visualizer.
func TestMiniVizRendersRequestedHeight(t *testing.T) {
	th := theme.FromName("")
	v := NewMiniVisualizer()
	v.clock = fakeClock(16 * time.Millisecond)
	for _, size := range []struct{ w, h int }{{40, 3}, {80, 10}, {120, 30}} {
		out := v.View(th, size.w, size.h)
		if got := len(strings.Split(out, "\n")); got != size.h {
			t.Fatalf("View(%d, %d) rendered %d rows, want %d", size.w, size.h, got, size.h)
		}
	}
}

// The decay at a fixed elapsed time must not depend on the refresh rate.
func TestMiniVizReleaseTracksRealTime(t *testing.T) {
	decay := func(step time.Duration, frames int) float64 {
		v := NewMiniVisualizer()
		v.clock = fakeClock(step)
		s := audio.NewSharedSpectrum()
		v.SetSpectrum(s)
		v.Update(true)
		data := audio.SpectrumData{}
		data.Magnitudes[0] = 1
		s.Write(data)
		v.View(theme.Nord(), 40, 4)
		s.Write(audio.SpectrumData{})
		for range frames {
			v.View(theme.Nord(), 40, 4)
		}
		return v.heights[0]
	}
	fast, slow := decay(16*time.Millisecond, 6), decay(32*time.Millisecond, 3)
	if fast <= 0 || fast >= .5 || math.Abs(fast-slow) > 1e-8 {
		t.Fatalf("decay after 96ms %v vs %v", fast, slow)
	}
}

func TestSceneAspectCompensatesForFont(t *testing.T) {
	v := NewMiniVisualizer()
	v.CellAspect = CellAspect(7, 17)
	c := v.newCanvas(80, 30)
	// Two dots per column, four per row. An equal step along either
	// axis of a circle should move the same physical distance.
	if math.Abs(c.rowScale*17/4-7.0/2) > 1e-6 || math.Abs(c.cy*c.rowScale-59.5) > 1e-6 {
		t.Fatalf("distorted or off-center scene: row scale %f center %f", c.rowScale, c.cy)
	}
	for _, style := range []spectrumStyle{oscilloscope, digitalRain} {
		v.style = style
		if v.newCanvas(80, 30).rowScale != 1 {
			t.Fatal("pixel-addressed scene must retain individual dot rows")
		}
	}
}

func TestStylesHaveNoFloatingPeakBars(t *testing.T) {
	v := NewMiniVisualizer()
	s := audio.NewSharedSpectrum()
	v.SetSpectrum(s)
	v.Update(true)
	v.clock = fakeClock(16 * time.Millisecond)
	for range styleCount {
		for _, size := range [][3]int{{20, 4, 16}, {42, 8, 12}, {100, 25, 19}, {60, 50, 22}} {
			v.CellAspect = CellAspect(8, size[2])
			var d audio.SpectrumData
			for i := range d.Magnitudes {
				d.Magnitudes[i] = 1
			}
			d.BeatIntensity = 1
			s.Write(d)
			v.View(theme.Nord(), size[0], size[1])
			s.Write(audio.SpectrumData{})
			for range 6 {
				view := ansi.Strip(v.View(theme.Nord(), size[0], size[1]))
				if strings.ContainsAny(view, "─━") {
					t.Fatalf("detached cap in %s", v.Style())
				}
				for _, line := range strings.Split(view, "\n") {
					if ansi.StringWidth(line) != size[0] {
						t.Fatalf("%s width %d", v.Style(), ansi.StringWidth(line))
					}
				}
			}
		}
		v.NextStyle()
	}
	if v.Style() != "Aurora" {
		t.Fatal("style loop must return to default")
	}
}

func TestAllBandsSurviveResizingAndSilence(t *testing.T) {
	for style := aurora; style < styleCount; style++ {
		for _, width := range []int{19, 68, 143} {
			v := NewMiniVisualizer()
			v.style = style
			s := audio.NewSharedSpectrum()
			v.SetSpectrum(s)
			v.Update(true)
			v.clock = fakeClock(time.Second / 60)
			for i := range audio.NumBins {
				v.Reset()
				data := audio.SpectrumData{BPM: 120, BeatIntensity: 1}
				data.Magnitudes[i] = 1
				s.Write(data)
				frame := v.View(theme.Nord(), width, 9)
				if strings.TrimSpace(ansi.Strip(frame)) == "" {
					t.Fatalf("lost bin %d at width %d", i, width)
				}
				if i == 0 && v.heights[len(v.heights)-1] != 0 {
					t.Fatal("bass leaked into treble")
				}
			}
			s.Write(audio.SpectrumData{})
			var frame string
			for i := 0; i < 60; i++ {
				frame = v.View(theme.Nord(), width, 9)
			}
			if v.LastBPM() != 0 || strings.TrimSpace(ansi.Strip(frame)) != "" {
				t.Fatal("stale peaks or tempo")
			}
		}
	}
}

func TestStereoScopePreservesPolarityAndTrails(t *testing.T) {
	v := NewMiniVisualizer()
	v.style = oscilloscope
	v.clock = fakeClock(time.Second / 30)
	s := audio.NewSharedSpectrum()
	v.SetSpectrum(s)
	v.Update(true)
	d := audio.SpectrumData{ScopeSize: audio.WaveformSize}
	d.Magnitudes[40] = .8
	for i := range d.Scope {
		d.Scope[i] = [2]int16{24000, -24000}
	}
	s.Write(d)
	rows := func() []string { return strings.Split(ansi.Strip(v.View(theme.Nord(), 64, 16)), "\n") }
	occupied := func(rows []string, y int) bool { return strings.TrimSpace(rows[y]) != "" }
	f := rows()
	if !occupied(f, 1) || !occupied(f, 14) || occupied(f, 6) || occupied(f, 9) {
		t.Fatal("scope lost the difference between left and right")
	}
	for i := range d.Scope {
		d.Scope[i] = [2]int16{-24000, 24000}
	}
	s.Write(d)
	f = rows()
	if !occupied(f, 1) || !occupied(f, 6) || !occupied(f, 9) || !occupied(f, 14) {
		t.Fatal("missing persistence")
	}
	for range 8 {
		f = rows()
	}
	if occupied(f, 1) || occupied(f, 14) {
		t.Fatal("phosphor trail didn't fade")
	}
}

func TestMariposaUsesCoverAndTrack(t *testing.T) {
	v := NewMiniVisualizer()
	v.Mariposa()
	v.SetTrack("track 1")
	first := v.trackSeed
	v.SetTrack("track 2")
	if first == v.trackSeed {
		t.Fatal("same wing pattern")
	}
	art := NewArtwork()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := range 8 {
		for x := range 8 {
			img.Set(x, y, color.RGBA{G: 255, A: 255})
		}
	}
	if !art.LoadURL("cover") || art.LoadURL("cover") {
		t.Fatal("duplicate cover request")
	}
	art.SetFullImage(img, "cover")
	v.SetCover(&art)
	if v.coverHue != 120 || art.LoadURL("cover") {
		t.Fatalf("green cover hue %.1f", v.coverHue)
	}
	art.LoadURL("new")
	art.SetFullImage(img, "cover")
	v.SetCover(&art)
	if v.coverHue >= 0 {
		t.Fatal("stale cover changed new song")
	}
}

func TestScenesAnimateAndFadeWhenPaused(t *testing.T) {
	s := audio.NewSharedSpectrum()
	d := audio.SpectrumData{}
	for i := range d.Magnitudes {
		d.Magnitudes[i] = .3 + .6*float32(i%10)/10
	}
	s.Write(d)
	for style := mariposa; style < styleCount; style++ {
		if style == oscilloscope || style == columns || style == orbit {
			continue
		} // a steady signal should trace steadily
		v := NewMiniVisualizer()
		v.style = style
		v.Update(true)
		v.SetSpectrum(s)
		v.clock = fakeClock(50 * time.Millisecond)
		frame := func() string { return ansi.Strip(v.View(theme.Nord(), 96, 22)) }
		first := frame()
		for range 3 {
			frame()
		}
		if first == frame() {
			t.Fatalf("%s did not move", v.Style())
		}
		v.Update(false)
		for range 15 {
			frame()
		}
		if strings.TrimSpace(frame()) != "" {
			t.Fatalf("%s stayed lit", v.Style())
		}
	}
}

func TestEventHorizonRimAndShadow(t *testing.T) {
	const cols, rows = 120, 28
	v := NewMiniVisualizer()
	v.SetStyleByName("Event Horizon")
	v.pixels = make([]pixel, cols*rows)
	c := v.newCanvas(cols, rows)
	c.fade = 1
	// Scan upwards through the empty shadow for the first bright dot.
	rim := func() int {
		clear(v.pixels)
		c.drawHorizon()
		x := cols
		for y := rows * 2; y >= 0; y-- {
			p := v.pixels[(y/4)*cols+x/2]
			if p.mask&dotBit[x%2][y%4] != 0 {
				if y > rows || p.light < 12 {
					t.Fatalf("expected a dark shadow up to a bright rim, got %v at row %d", p, y)
				}
				return y
			}
		}
		t.Fatal("missing event horizon")
		return -1
	}
	idle := rim()
	v.horizon.hat = 1
	if rim() != idle {
		t.Fatal("treble moved the rim")
	}
	v.horizon.kick = 1
	if rim() != idle {
		t.Fatal("kick moved the shadow")
	}
}

func TestEventHorizonResponseModes(t *testing.T) {
	s := audio.NewSharedSpectrum()
	for _, mode := range responseOrder {
		v := NewMiniVisualizer()
		v.SetStyleByName("Event Horizon")
		v.SetResponse(string(mode))
		v.SetSpectrum(s)
		v.Update(true)
		d := audio.SpectrumData{Vocal: audio.Vocal{Level: .7, Pitch: 220}, Percussion: audio.Percussion{Mid: 1}}
		d.Magnitudes[64] = .8
		s.Write(d)
		lit := func() bool {
			return strings.TrimSpace(ansi.Strip(v.View(theme.Nord(), 80, 14))) != ""
		}
		if lit() != (mode != ResponseBeats) {
			t.Fatalf("wrong response to voice and snare in %s", mode)
		}
		d.Percussion.Low = 1
		s.Write(d)
		if !lit() {
			t.Fatalf("missing frame in %s", mode)
		}
		hasVoice := false
		for _, p := range v.pixels {
			hasVoice = hasVoice || p.vocal != 0
		}
		if hasVoice != (mode == ResponseBlend || mode == ResponseFocus) {
			t.Fatalf("unexpected contour in %s", mode)
		}
	}
}

func TestEventHorizonIsolatesInstruments(t *testing.T) {
	const cols, rows = 120, 40
	// Compare the same instant in each scene, with the same full-mix beat.
	// A quiet backing note keeps the reference visible.
	frame := func(d audio.SpectrumData) []pixel {
		d.BeatIntensity = 1
		d.Magnitudes[2] = .16
		v := NewMiniVisualizer()
		v.SetStyleByName("Event Horizon")
		v.clock = fakeClock(time.Second / 60)
		s := audio.NewSharedSpectrum()
		s.Write(d)
		v.SetSpectrum(s)
		v.Update(true)
		v.View(theme.Nord(), cols+4, rows)
		return v.pixels
	}
	base := frame(audio.SpectrumData{})
	// Compare foreground dots and intensity, ignoring the background bloom
	// that can spill into adjacent cells on truecolor terminals.
	changes := func(p []pixel, x0, y0, x1, y1 int) int {
		count := 0
		for y := y0; y < y1; y++ {
			for x := x0; x < x1; x++ {
				i := y*cols + x
				if p[i].mask != base[i].mask || p[i].light != base[i].light {
					count++
				}
			}
		}
		return count
	}
	rim := func(p []pixel) int { return changes(p, 55, 8, 65, 11) }
	front := func(p []pixel) int { return changes(p, 50, 20, 70, 26) }
	sky := func(p []pixel) int { return changes(p, 0, 0, 32, 10) }
	kick := frame(audio.SpectrumData{Percussion: audio.Percussion{Low: 1}})
	snare := frame(audio.SpectrumData{Percussion: audio.Percussion{Mid: 1}})
	hat := frame(audio.SpectrumData{Percussion: audio.Percussion{High: 1}})
	if rim(kick) == 0 || front(kick) != 0 || sky(kick) != 0 {
		t.Error("kick should light only the rim")
	}
	if front(snare) == 0 || rim(snare) != 0 || sky(snare) != 0 {
		t.Error("snare should light the foreground")
	}
	if sky(hat) == 0 || rim(hat) != 0 || front(hat) != 0 {
		t.Error("cymbal should light stars outside the shadow")
	}

	var bass, mids audio.SpectrumData
	for i := range 7 {
		bass.Magnitudes[17+i] = 1
		mids.Magnitudes[66+i] = 1
	}
	b, m := frame(bass), frame(mids)
	if changes(b, 40, 1, 80, 9) != 0 || changes(m, 40, 1, 80, 9) == 0 {
		t.Error("upper arc should follow mids independently of bass")
	}
	if changes(b, 40, 33, 80, 40) == 0 || changes(m, 40, 33, 80, 40) != 0 {
		t.Error("lower arc should follow bass independently of mids")
	}
	if changes(b, 13, 12, 25, 31) == 0 || changes(m, 13, 12, 25, 31) != 0 {
		t.Error("left wing should respond to its local frequencies")
	}
	for _, pitch := range []float32{110, 440} {
		p := frame(audio.SpectrumData{Vocal: audio.Vocal{Level: 1, Pitch: pitch}})
		left, right := changes(p, 12, 2, 60, 16), changes(p, 60, 2, 108, 16)
		if (pitch < 220 && left <= right) || (pitch > 220 && left >= right) || changes(p, 40, 33, 80, 40) != 0 {
			t.Errorf("pitch %.0f should move the upper highlight alone, got %d left and %d right", pitch, left, right)
		}
	}
}

func TestEventHorizonKeepsAllFrequenciesOnNarrowPanels(t *testing.T) {
	for _, width := range []int{38, 90, 128, 256} {
		for bin := range audio.NumBins {
			var m horizonState
			m.bands[bin] = 1
			found := false
			for x := range width {
				if m.column(x, width) > 0 {
					found = true
					break
				}
			}
			if !found {
				t.Fatalf("lost band %d at width %d", bin, width)
			}
		}
	}
}
