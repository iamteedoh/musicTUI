// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: Tito Valentin
// ## Name of Program: musicTUI dot artwork tests
// ## Date Created: 2026-12-16
// ## Description: Exercise dot geometry, color, transparency and text-only cover selection.

package components

import (
	"image"
	"image/color"
	"math/bits"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/iamteedoh/musicTUI/internal/theme"
	"github.com/muesli/termenv"
)

func TestDotGridKeepsEveryMaskOnLightAndDarkCovers(t *testing.T) {
	// Surround the test cell with paper. A bright part of a picture must
	// not reverse the direction of the dots halfway across the cover.
	black, white := color.RGBA{A: 255}, color.RGBA{255, 255, 255, 255}
	order := [8]int{1, 8, 2, 16, 4, 32, 64, 128}
	for _, light := range []bool{false, true} {
		paper, ink := black, white
		if light {
			paper, ink = white, black
		}
		img := fillImage(6, 12, paper)
		for mask := range 256 {
			for i, bit := range order {
				c := paper
				if mask&bit != 0 {
					c = ink
				}
				img.SetRGBA(2+i%2, 4+i/2, c)
			}
			for _, profile := range []termenv.Profile{termenv.TrueColor, termenv.ANSI256, termenv.ANSI, termenv.Ascii} {
				grid := newDotGrid(img, paper, profile)
				c := grid.cell(1, 1)
				if grid.paper != light || c.glyph != 0x2800+rune(mask) || (mask != 0 && (c.fg.luma() < c.bg.luma()) != light) {
					t.Fatalf("profile %v, light background %t, mask %#x gave %+v", profile, light, mask, c)
				}
			}
		}
	}
}

func TestDotGridThinColorLineAcrossCells(t *testing.T) {
	img := fillImage(24, 12, color.RGBA{A: 255})
	for x := 0; x < 24; x++ {
		img.SetRGBA(x, x/2, color.RGBA{0, 0, 184, 255})
	}
	grid := newDotGrid(img, color.RGBA{A: 255}, termenv.TrueColor)
	for y := range 3 {
		for x := range 12 {
			c := grid.cell(x, y)
			want := rune(0x2800)
			if y == x/4 {
				want += []rune{0x09, 0x12, 0x24, 0xc0}[x%4]
				if c.fg.B < 184 || c.fg.R != 0 || c.fg.G != 0 {
					t.Fatalf("blue ink changed hue in cell %d: %+v", x, c)
				}
			}
			if c.glyph != want {
				t.Fatalf("broken diagonal at %d,%d got %U, want %U", x, y, c.glyph, want)
			}
		}
	}
}

func TestDotGridDensityAndBlankPaper(t *testing.T) {
	previous := -1
	for _, v := range []uint8{0, 42, 108, 182, 255} {
		img := fillImage(4, 4, color.RGBA{v, v, v, 255})
		g := newDotGrid(img, color.RGBA{A: 255}, termenv.Ascii)
		count := bits.OnesCount8(uint8(g.cell(0, 0).glyph)) + bits.OnesCount8(uint8(g.cell(1, 0).glyph))
		if count <= previous {
			t.Fatalf("level %d has %d dots following %d", v, count, previous)
		}
		previous = count
	}
	blank := fillImage(8, 8, color.RGBA{255, 255, 255, 255})
	blank.SetRGBA(4, 4, color.RGBA{247, 248, 246, 255})
	if c := newDotGrid(blank, color.RGBA{A: 255}, termenv.TrueColor).cell(2, 1); c.glyph != 0x2800 || c.bg != (rgbColor{255, 255, 255}) {
		t.Errorf("speckle on white paper: %+v", c)
	}
}

func TestDotGridTransparentEdge(t *testing.T) {
	img := image.NewRGBA(image.Rect(3, 4, 7, 8))
	img.SetRGBA(3, 4, color.RGBA{255, 0, 0, 255})
	matte := color.RGBA{16, 32, 48, 255}
	g := newDotGrid(img, matte, termenv.TrueColor)
	c := g.cell(0, 0)
	if c.glyph != '⠁' || c.fg != (rgbColor{255, 0, 0}) || c.bg.distance(g.matte) > 100 {
		t.Fatalf("logo edge must leave unused dots clear: %+v", c)
	}
	if empty := g.cell(1, 0); empty.glyph != 0 {
		t.Fatalf("painted transparent cell: %+v", empty)
	}
}

func TestDefaultCoverDotsWithoutTags(t *testing.T) {
	old := lipgloss.ColorProfile()
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
	th := theme.FromName("midnight_neon")
	a := NewArtwork()
	a.SetCellSize(7, 17)
	a.LoadURL("sunset")
	a.SetResult(a.Prepare(ArtworkResult{Img: ProbeTestImage(), URL: "sunset"}))
	for _, profile := range []termenv.Profile{termenv.TrueColor, termenv.ANSI256, termenv.ANSI, termenv.Ascii} {
		lipgloss.SetColorProfile(profile)
		out := a.Sleeve(th, 43, 17, false)
		masks := map[rune]bool{}
		for _, r := range stripAnsi(out) {
			if r == ' ' || r == '\n' {
				continue
			}
			if r < 0x2800 || r > 0x28ff {
				t.Fatalf("unexpected %U in %v drawing without tags", r, profile)
			}
			masks[r] = true
		}
		if len(masks) < 12 || lipgloss.Height(out) != 17 || lipgloss.Width(out) != 42 || strings.Contains(out, "\x1b") != (profile != termenv.Ascii) {
			t.Errorf("profile %v, got %d masks at %d × %d", profile, len(masks), lipgloss.Width(out), lipgloss.Height(out))
		}
		a.Sleeve(th, 21, 4, true)
		if a.Sleeve(th, 43, 17, false) != out || a.TakeOOB() != "" {
			t.Fatal("dot grid changed after resizing or wrote native image data")
		}
	}
}

func TestBrailleCoverKeepsMatchingPrint(t *testing.T) {
	a := loadPrintedCover(t, printedCover(t, false), StyleBraille)
	a.SetAlbumInfo("Open Sky - 2014 Remaster", "North S.U.N.")
	text := stripAnsi(a.Sleeve(theme.FromName(""), 43, 17, false))
	plain := strings.Join(strings.Fields(text), "")
	if !strings.Contains(plain, "northSUN") || !strings.Contains(plain, "opensky") || !strings.Contains(plain, "THEREMASTER") ||
		!strings.ContainsFunc(text, func(r rune) bool { return r > 0x2800 && r <= 0x28ff }) {
		t.Fatal("lost verified print or dot illustration")
	}
}
