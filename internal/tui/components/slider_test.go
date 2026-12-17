// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: Tito Valentin
// ## Name of Program: musicTUI slider tests
// ## Date Created: 2026-12-16
// ## Description: Check continuous motion, rail coverage and terminal image reuse.

package components

import (
	"image"
	"math"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamteedoh/musicTUI/internal/theme"
	"github.com/muesli/termenv"
)

func sliderColors(t *testing.T) {
	t.Helper()
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
}

func TestSliderGlidesAcrossCell(t *testing.T) {
	sliderColors(t)
	for _, tc := range []struct {
		style ArtworkStyle
		w, h  int
	}{{StyleSixel, 7, 17}, {StyleKitty, 9, 20}, {StyleSixel, 14, 28}} {
		var s Slider
		s.Pixels(theme.MidnightNeon(), tc.style, "#111a20", tc.w, tc.h, 1, 1, 40, 0)
		var prev float64
		for phase := range PlayheadSteps {
			img := image.NewRGBA(image.Rect(0, 0, thumbCells*tc.w, tc.h))
			s.draw(img, phase)
			// The rail must touch the solid disk at every subpixel position.
			var mass, moment float64
			for x := range img.Rect.Dx() {
				if c := img.RGBAAt(x, (tc.h-1)/2); c.A != 255 || c == s.bg {
					t.Fatalf("%+v phase %d: gap at x=%d", tc, phase, x)
				}
				// Measure just the round part above and below the rail.
				for y := range tc.h {
					c := img.RGBAAt(x, y)
					if c.A == 0 || math.Abs(float64(y)+.5-float64(tc.h)/2) < 3 {
						continue
					}
					weight := float64(c.G) - float64(s.bg.G)
					mass += weight
					moment += weight * (float64(x) + .5)
				}
			}
			center := moment / mass
			want := float64(tc.w) * (1 + float64(phase)/PlayheadSteps)
			if mass <= 0 || math.Abs(center-want) > .1 || center <= prev {
				t.Fatalf("%+v phase %d: center %.3f after %.3f, want %.3f", tc, phase, center, prev, want)
			}
			prev = center
		}
	}
}

func TestSixelSliderMovesOnlyThreeCells(t *testing.T) {
	sliderColors(t)
	var s Slider
	draw := func(tick, h int) (string, string) {
		return s.Pixels(theme.MidnightNeon(), StyleSixel, "#111a20", 7, h, 6, 15, 40, tick)
	}
	bar, tx := draw(0, 17)
	if ansi.StringWidth(bar) != 40 || strings.Count(bar, SliderBlank) != 3 ||
		!strings.HasPrefix(tx, "\x1b7\x1b[15;6H\x1bP0;1;") || !strings.HasSuffix(tx, "\x1b8") {
		t.Fatalf("unexpected initial bar %q or placement %.22q", bar, tx)
	}
	if same, cached := draw(0, 17); same != bar || cached != tx {
		t.Fatal("paused slider changed")
	}
	if next, moved := draw(8, 17); next == bar || ansi.Strip(next) != ansi.Strip(bar) || moved == tx {
		t.Fatal("failed to move within the same character cell")
	}
	if next, resized := draw(0, 18); next == bar || resized == tx {
		t.Fatal("font resize left stale pixels under a paused playhead")
	}
	if last, end := draw(39*PlayheadSteps, 18); !strings.HasSuffix(ansi.Strip(last), strings.Repeat(SliderBlank, 3)) ||
		!strings.HasPrefix(end, "\x1b7\x1b[15;43H") {
		t.Fatalf("wrong final placement %.22q", end)
	}
}

func TestKittySliderReusesUpload(t *testing.T) {
	sliderColors(t)
	var s Slider
	draw := func(tick, w int) (string, string) {
		return s.Pixels(theme.MidnightNeon(), StyleKitty, "", w, 20, 1, 1, 80, tick)
	}
	bar, tx := draw(0, 9)
	id := s.kittyID
	if id == 0 || !strings.Contains(tx, "\x1b_Ga=t,") || !strings.HasSuffix(tx, kittyPlacement(id, 24, 32, 2)) {
		t.Fatal("missing Kitty image or virtual placement")
	}
	for _, tick := range []int{1, 8, 17, 256, 79 * PlayheadSteps} {
		next, cmd := draw(tick, 9)
		if next == bar || ansi.StringWidth(next) != 80 || strings.Count(next, string(placeholderRune)) != 3 || cmd != "" {
			t.Fatalf("tick %d did not advance using cached placeholders", tick)
		}
		bar = next
	}
	if _, resized := draw(0, 11); s.kittyID == id || !strings.HasPrefix(resized, kittyDelete(id)) {
		t.Fatal("did not replace the old image on a font change")
	}
}

func TestSliderFallsBackToText(t *testing.T) {
	sliderColors(t)
	var s Slider
	for _, tc := range []struct {
		style       ArtworkStyle
		w, h, width int
	}{{StyleBlocks, 7, 17, 80}, {StyleKitty, 0, 0, 80}, {StyleSixel, 1000, 500, 80}, {StyleSixel, 7, 17, 2}} {
		if bar, tx := s.Pixels(theme.MidnightNeon(), tc.style, "", tc.w, tc.h, 1, 1, tc.width, 0); bar != "" || tx != "" {
			t.Fatalf("unexpected graphics for %+v", tc)
		}
	}
	lipgloss.SetColorProfile(termenv.ANSI256)
	if bar, tx := s.Pixels(theme.MidnightNeon(), StyleKitty, "", 7, 17, 1, 1, 80, 0); bar != "" || tx != "" {
		t.Fatal("sent a true-color placeholder through a limited palette")
	}
}
