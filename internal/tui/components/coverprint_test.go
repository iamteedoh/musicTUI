// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: Tito Valentin
// ## Name of Program: musicTUI cover typography tests
// ## Date Created: 2026-12-16
// ## Description: Verify cover lettering and safe fallback in the terminal mosaic.

package components

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/iamteedoh/musicTUI/internal/theme"
	"github.com/muesli/termenv"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gomedium"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// Use a different weight and size from the templates. The synthetic cover
// includes a reversed label, an inset subject, and a two-line album title.
func printedCover(t *testing.T, sideLogo bool) *image.RGBA {
	t.Helper()
	img := fillImage(480, 480, color.RGBA{255, 255, 255, 255})
	f, err := opentype.Parse(gomedium.TTF)
	if err != nil {
		t.Fatal(err)
	}
	face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: 24, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		t.Fatal(err)
	}
	defer face.Close()
	red := image.NewUniform(color.RGBA{224, 24, 31, 255})
	blue := image.NewUniform(color.RGBA{25, 50, 190, 255})
	printAt := func(x, y, space int, s string, ink image.Image) {
		d := font.Drawer{Dst: img, Src: ink, Face: face, Dot: fixed.P(x, y)}
		for _, r := range s {
			d.DrawString(string(r))
			d.Dot.X += fixed.I(space)
		}
	}
	if sideLogo {
		printAt(52, 69, 35, "STARS", image.Black)
		draw.Draw(img, image.Rect(352, 22, 440, 158), red, image.Point{}, draw.Src)
		draw.Draw(img, image.Rect(38, 125, 440, 405), blue, image.Point{}, draw.Src)
	} else {
		printAt(127, 66, 4, "north", image.Black)
		draw.Draw(img, image.Rect(235, 40, 331, 75), image.Black, image.Point{}, draw.Src)
		printAt(252, 66, 7, "SUN", red)
		draw.Draw(img, image.Rect(180, 163, 300, 320), blue, image.Point{}, draw.Src)
		printAt(118, 405, 14, "open", image.Black)
		printAt(260, 405, 14, "sky", red)
		printAt(106, 457, 5, "THE REMASTER", red)
	}
	return img
}

func loadPrintedCover(t *testing.T, img image.Image, style ArtworkStyle) *Artwork {
	t.Helper()
	a := NewArtwork()
	a.SetStyle(style)
	a.SetCellSize(7, 17)
	a.LoadURL("cover")
	if !a.SetResult(a.Prepare(ArtworkResult{Img: img, URL: "cover"})) {
		t.Fatal("cover rejected")
	}
	return &a
}

func TestMosaicPrintedCover(t *testing.T) {
	old := lipgloss.ColorProfile()
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
	img := printedCover(t, false)
	original := bytes.Clone(img.Pix)
	a := loadPrintedCover(t, img, StyleMosaic)
	a.SetAlbumInfo("Open Sky - 2014 Remaster", "North S.U.N.")
	for _, profile := range []termenv.Profile{termenv.TrueColor, termenv.ANSI256, termenv.ANSI, termenv.Ascii} {
		lipgloss.SetColorProfile(profile)
		for _, width := range []int{43, 28, 17} {
			out := a.Sleeve(theme.FromName(""), width, 17, false)
			lines := strings.Split(stripAnsi(out), "\n")
			if len(lines) > 17 || lipgloss.Width(out) > width {
				t.Fatalf("overflow in %d columns", width)
			}
			if width != 43 {
				continue
			}
			plain := strings.Join(strings.Fields(strings.Join(lines, " ")), "")
			for _, word := range []string{"northSUN", "opensky", "THEREMASTER"} {
				if !strings.Contains(plain, word) {
					t.Errorf("%v missing %q in\n%s", profile, word, strings.Join(lines, "\n"))
				}
			}
			if profile == termenv.TrueColor && (!strings.Contains(out, "38;2;224;24;31") || !strings.Contains(out, "25;50;190")) {
				t.Error("ink or central illustration lost")
			}
			if profile == termenv.Ascii && strings.Contains(out, "\x1b[") {
				t.Error("unexpected escapes in monochrome artwork")
			}
		}
	}
	if !bytes.Equal(original, img.Pix) {
		t.Error("changed source artwork")
	}
}

func TestMosaicPrintedCoverFallback(t *testing.T) {
	img := printedCover(t, false)
	a := loadPrintedCover(t, img, StyleMosaic)
	th := theme.FromName("")
	plain := a.Sleeve(th, 43, 17, false)
	small := a.Sleeve(th, 25, 5, true)
	if a.print == nil {
		t.Fatal("expected a printed design")
	}
	rev := a.Revision()
	a.SetAlbumInfo("Open Sky (2014 Remaster)", "North S.U.N.")
	if a.Revision() == rev || a.Sleeve(th, 43, 17, false) == plain {
		t.Fatal("late metadata did not update the cover")
	}
	rev = a.Revision()
	a.SetAlbumInfo("Open Sky (2014 Remaster)", "North S.U.N.")
	if a.Revision() != rev {
		t.Error("unchanged metadata invalidated the cover")
	}
	if a.Sleeve(th, 25, 5, true) != small {
		t.Error("compact artwork changed")
	}
	for _, tags := range [][2]string{{"BAD WAXX", "WWWWW MMM"}, {"\x1b[31mOpen Sky", "North S.Ü.N."}, {"", ""}} {
		a.SetAlbumInfo(tags[0], tags[1])
		if a.Sleeve(th, 43, 17, false) != plain {
			t.Errorf("unverified text affected the drawing for %q", tags)
		}
	}
	a.LoadURL("next")
	if a.print != nil {
		t.Error("carried lettering to a different cover")
	}
	for _, style := range []ArtworkStyle{StyleBlocks, StyleITerm2, StyleSixel} {
		if loadPrintedCover(t, img, style).print != nil {
			t.Errorf("unexpected print analysis for style %v", style)
		}
	}
	img.SetRGBA(240, 240, color.RGBA{})
	if loadPrintedCover(t, img, StyleMosaic).print != nil {
		t.Error("analyzed transparent artwork")
	}
}

func TestMosaicPrintedCoverBesideLogo(t *testing.T) {
	img := printedCover(t, true)
	a := loadPrintedCover(t, img, StyleMosaic)
	a.SetAlbumInfo("Night", "Stars feat. Guest")
	const w, h = 41, 17
	samples := image.NewRGBA(image.Rect(0, 0, w*2, h*3))
	labels := a.print.draw(samples, a.preview, w, h, a.albumName, a.artist)
	if len(labels) != 1 {
		t.Fatalf("expected one isolated word, got %d", len(labels))
	}
	for _, l := range labels {
		if l.x < 1 || l.x+l.width >= 31 || !strings.Contains(strings.ReplaceAll(stripAnsi(l.text), " ", ""), "STARS") {
			t.Errorf("invalid wordmark %#v", l)
		}
	}
	if samples.RGBAAt(68, 6).R < 210 || samples.RGBAAt(40, 24).B < 175 {
		t.Error("wordmark covered nearby art")
	}
}

func TestMosaicKeepsAsymmetricArtInPlace(t *testing.T) {
	img := printedCover(t, false)
	// Move the illustration to the left, keeping both titles centered.
	draw.Draw(img, image.Rect(27, 163, 147, 320), img, image.Pt(180, 163), draw.Src)
	draw.Draw(img, image.Rect(180, 163, 300, 320), image.White, image.Point{}, draw.Src)
	a := loadPrintedCover(t, img, StyleMosaic)
	const w, h = 41, 17
	samples := image.NewRGBA(image.Rect(0, 0, w*7, h*17))
	labels := a.print.draw(samples, a.preview, w, h, "Open Sky - 2014 Remaster", "North S.U.N.")
	if len(labels) == 0 || samples.RGBAAt(48, 144).R > 50 || samples.RGBAAt(145, 144).R < 240 {
		t.Error("asymmetric cover lost its lettering or moved the illustration")
	}
}
