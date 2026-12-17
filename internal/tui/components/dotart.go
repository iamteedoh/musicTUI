// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: Tito Valentin
// ## Name of Program: musicTUI dot artwork
// ## Date Created: 2026-12-16
// ## Description: Render covers on a uniform two-by-four grid of colored Braille dots.

package components

import (
	"image"
	"image/color"
	"strconv"

	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"
)

// RGBA is premultiplied. Composite translucent edges over the terminal
// color while leaving completely transparent cells to the caller.
func flattenPixel(p, matte color.RGBA) rgbColor {
	alpha := int(255 - p.A)
	return rgbColor{
		p.R + uint8(int(matte.R)*alpha/255),
		p.G + uint8(int(matte.G)*alpha/255),
		p.B + uint8(int(matte.B)*alpha/255),
	}
}

// Each character represents two columns of four dots. Evaluate contours
// across the entire image so a diagonal can cross a terminal cell boundary.
type dotGrid struct {
	samples []dotSample
	matte   rgbColor
	w, h    int
	paper   bool
	limited bool
}

type dotSample struct {
	rgbColor
	level, alpha uint8
}

// A white sleeve needs dark ink on a light field. Pick one polarity for
// the entire cover from its perimeter, never independently per character.
func newDotGrid(src *image.RGBA, matte color.RGBA, profile termenv.Profile) *dotGrid {
	w, h := src.Rect.Dx(), src.Rect.Dy()
	at := func(x, y int) color.RGBA { return src.RGBAAt(src.Rect.Min.X+x, src.Rect.Min.Y+y) }
	bright := 0
	check := func(x, y int) {
		p := flattenPixel(at(x, y), matte)
		if min(p.R, p.G, p.B) >= 192 {
			bright++
		}
	}
	for x := range w {
		check(x, 0)
		check(x, h-1)
	}
	for y := range h {
		check(0, y)
		check(w-1, y)
	}
	g := &dotGrid{
		w: w, h: h, samples: make([]dotSample, w*h),
		matte:   rgbColor{matte.R, matte.G, matte.B},
		paper:   bright*2 >= 3*(w+h), // three quarters of the perimeter
		limited: profile == termenv.Ascii || profile == termenv.ANSI,
	}
	if profile == termenv.Ascii {
		// With no background escapes, the terminal supplies the paper.
		g.paper = g.matte.luma() >= 128
	}
	for y := range h {
		for x := range w {
			p := at(x, y)
			c := g.ink(flattenPixel(p, matte))
			g.samples[y*w+x] = dotSample{c, uint8(dotLevel(c) * int(p.A) / 255), p.A}
		}
	}
	return g
}

func (g *dotGrid) ink(c rgbColor) rgbColor {
	if g.paper {
		return rgbColor{255 - c.R, 255 - c.G, 255 - c.B}
	}
	return c
}

// Include the strongest channel so a saturated blue or red line survives
// even when it is almost as dark as the background by luminance alone.
func dotLevel(c rgbColor) int { return (2*c.luma() + int(max(c.R, c.G, c.B))) / 3 }

// A fixed Bayer pattern keeps flat tones regular and avoids noisy frames.
// The local contrast term keeps narrow lines and faces distinct. Include
// the cell mean along with the eight neighbors because all its dots share
// one foreground color.
func (g *dotGrid) lit(x, y, mean int) bool {
	bayer := [4][4]int{{0, 8, 2, 10}, {12, 4, 14, 6}, {3, 11, 1, 9}, {15, 7, 13, 5}}
	level := func(x, y int) int { return int(g.samples[y*g.w+x].level) }
	v := level(x, y)
	// Ignore compression noise on blank paper. A faint mark on black
	// can still be an important part of the design.
	if v < 4 || (g.paper && v < 13) {
		return false
	}
	l, r := max(0, x-1), min(g.w-1, x+1)
	u, d := max(0, y-1), min(g.h-1, y+1)
	nearby := level(l, u) + level(x, u) + level(r, u) +
		level(l, y) + level(r, y) +
		level(l, d) + level(x, d) + level(r, d)
	detail := v - (nearby+4*mean+6)/12
	threshold := bayer[y%4][x%4]
	if g.limited {
		// With fewer colors, encode more of the tone as dot density.
		return v+3*detail >= 10+14*threshold
	}
	return v+4*detail >= 8+6*threshold
}

func (g *dotGrid) cell(x, y int) coverCell {
	var tile [8]rgbColor
	sum, opacity := 0, 0
	for i := range tile {
		p := g.samples[(y*4+i/2)*g.w+x*2+i%2]
		tile[i] = p.rgbColor
		sum += int(p.level)
		opacity += int(p.alpha)
	}
	if opacity == 0 {
		return coverCell{}
	}
	avg := meanColor(tile[:])
	mean := (sum + 4) / 8
	var lit colorSum
	n := 0
	glyph := rune(0x2800)
	for i, p := range tile {
		if g.lit(2*x+i%2, 4*y+i/2, mean) {
			glyph |= rune(dotBit[i%2][i/2])
			lit = lit.plus(colorSum{int(p.R), int(p.G), int(p.B)})
			n++
		}
	}
	// Keep the space between dots close to the paper on sparse strokes.
	// On dark covers a small base tint also carries the color in fonts
	// that paint a Braille dot with just one pixel.
	coverage := n
	if !g.paper {
		coverage += 2
	}
	tint := func(v uint8) uint8 { return uint8(int(v) * coverage / 16) }
	bg := g.ink(rgbColor{tint(avg.R), tint(avg.G), tint(avg.B)})
	if opacity < 8*255 {
		// A logo can end midway through a cell. Let the terminal matte
		// show through instead of drawing a hard rectangular border.
		blend := func(c, b uint8) uint8 { return uint8((int(c)*opacity + int(b)*(8*255-opacity)) / (8 * 255)) }
		bg = rgbColor{blend(bg.R, g.matte.R), blend(bg.G, g.matte.G), blend(bg.B, g.matte.B)}
	}
	if n == 0 {
		return coverCell{glyph, bg, bg}
	}

	// Use the color of the lit dots, not the average of the whole cell.
	// Lift dark ink with the same gain in all channels to preserve hue.
	fg := lit.mean(n)
	peak := int(max(fg.R, fg.G, fg.B))
	lift := func(v uint8) uint8 { return uint8(min(255, int(v)+int(v)*(255-peak)*3/(2*(peak+205)))) }
	return coverCell{glyph, g.ink(rgbColor{lift(fg.R), lift(fg.G), lift(fg.B)}), bg}
}

// Map the two inks without replacing dots with a block or shade glyph.
func (g *dotGrid) indexed(c coverCell, profile termenv.Profile) (rune, lipgloss.Color, lipgloss.Color) {
	fg, bg := 0, 0
	if profile == termenv.ANSI256 {
		fg, _ = c.fg.index256()
		bg, _ = c.bg.index256()
	} else {
		fg = c.fg.ansiHue()
		if g.paper {
			bg = 15
			if fg == 8 || fg == 7 || max(c.fg.R, c.fg.G, c.fg.B) < 80 {
				fg = 0
			}
		} else if fg == 8 || fg == 7 {
			fg = 15
		} else {
			fg += 8
		}
	}
	return c.glyph, lipgloss.Color(strconv.Itoa(fg)), lipgloss.Color(strconv.Itoa(bg))
}
