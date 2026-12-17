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
