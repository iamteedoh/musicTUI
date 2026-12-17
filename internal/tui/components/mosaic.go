// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: Tito Valentin
// ## Name of Program: musicTUI mosaic artwork
// ## Date Created: 2026-12-16
// ## Description: Fit colored text characters to the edges and detail of a cover.

package components

import (
	"image"
	"math/bits"
)

const maxSampleWidth, maxSampleHeight = 12, 24

// Match the measured pixel grid where possible. In particular, the two
// halves of a seven-pixel-wide cell have different widths. Bound the work
// for very large fonts and use an even grid when no size was reported.
func (a *Artwork) sampleSize() (int, int) {
	switch a.style {
	case StyleBlocks:
		return 4, 8
	case StyleMosaic:
		if a.cellW <= 0 || a.cellH <= 0 {
			return 8, 16
		}
		return min(maxSampleWidth, max(4, a.cellW)), min(maxSampleHeight, max(8, a.cellH))
	}
	// Native image previews also use the portable dot grid.
	return 2, 4
}

// Restore a little of the local contrast lost when a whole photo is reduced
// to two colors per cell. Work across the grid, including cell boundaries.
// Keep flat colors and translucent logos intact.
func sharpenCover(src *image.RGBA, radius int) *image.RGBA {
	dst := image.NewRGBA(src.Bounds())
	copy(dst.Pix, src.Pix)
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	dx, dy := radius*4, radius*src.Stride
	p := src.Pix
	for y := radius; y < h-radius; y++ {
		for x := radius; x < w-radius; x++ {
			i := y*src.Stride + x*4
			left, right, above, below := i-dx, i+dx, i-dy, i+dy
			if p[i+3]&p[left+3]&p[right+3]&p[above+3]&p[below+3] != 255 {
				continue
			}
			for k := range 3 {
				l, r, u, d := int(p[left+k]), int(p[right+k]), int(p[above+k]), int(p[below+k])
				blur := (l + r + u + d + 2) / 4
				v := int(p[i+k])
				// Keep the sharpened edge inside its local color range.
				// Overshoot makes a visible halo on flat backgrounds.
				detail := min(48, max(-48, (v-blur)/2))
				lo, hi := min(v, l, r, u, d), max(v, l, r, u, d)
				dst.Pix[i+k] = uint8(min(hi, max(lo, v+detail)))
			}
		}
	}
	return dst
}

// A shape's ink can cover different numbers of pixels on each side of
// an odd-sized cell. Keep its area together with the color sums.
type region struct {
	colorSum
	n int
}

func (s region) add(t region) region { return region{s.plus(t.colorSum), s.n + t.n} }
func (s region) sub(t region) region { return region{s.minus(t.colorSum), s.n - t.n} }
func (s region) average() rgbColor   { return s.mean(s.n) }

// Unicode assigns octants in mask order (top left is bit zero), skipping
// patterns represented elsewhere. Only use the contiguous U+1CD00–1CDE5
// range covered by the font check. A zero entry is not a drawable shape.
var octants = func() [256]rune {
	var glyphs [256]rune
	g := rune(0x1cd00)
	for mask := 1; mask < 255; mask++ {
		switch mask {
		case 1, 2, 3, 5, 10, 15, 20, 40, 63, 64, 80, 85, 90, 95,
			128, 160, 165, 170, 175, 192, 240, 245, 250, 252:
			continue
		}
		glyphs[mask] = g
		g++
	}
	return glyphs
}()

// Rank shapes by the color variance they explain. The foreground and
// background colors of the winning shape are the averages on either side.
// Use floats before squaring the sums so large cells also work on 32-bit.
type cellMatch struct {
	total, ink region
	glyph      rune
	score      float64
}

func colorEnergy(r, g, b int) float64 {
	return 2*float64(r)*float64(r) + 4*float64(g)*float64(g) + float64(b)*float64(b)
}

func (m *cellMatch) consider(g rune, s region) {
	t := m.total
	score := colorEnergy(s.r*t.n-t.r*s.n, s.g*t.n-t.g*s.n, s.b*t.n-t.b*s.n) / float64(s.n*(t.n-s.n))
	if score > m.score {
		m.glyph, m.ink, m.score = g, s, score
	}
}

// Prefix sums over the two halves of each row let us measure any band of
// a cell without rescanning the pixels for each shape.
type cellRows [maxSampleHeight + 1][2]region

func (r *cellRows) top(y int) region { return r[y][0].add(r[y][1]) }

func (r *cellRows) bands(cuts ...int) [8]region {
	var parts [8]region
	for i := 1; i < len(cuts); i++ {
		for side := range 2 {
			parts[2*(i-1)+side] = r[cuts[i]][side].sub(r[cuts[i-1]][side])
		}
	}
	return parts
}

// Build each mask from a smaller one and the region at its lowest set
// bit. Looking at all shapes also finds edges between equally bright colors.
func (m *cellMatch) blocks(rows *cellRows, h int, detail coverDetail) {
	var parts [8]region
	var sums [256]region
	combine := func(mask int) region {
		sums[mask] = sums[mask&(mask-1)].add(parts[bits.TrailingZeros(uint(mask))])
		return sums[mask]
	}
	if detail >= sextantMosaic {
		third := (h + 1) / 3
		parts = rows.bands(0, third, 2*third, h)
		// A sextant and its complement have identical error.
		for mask := 1; mask < 32; mask++ {
			m.consider(sextant(mask), combine(mask))
		}
	}

	// A font-drawn octant can leave a pixel of background above
	// four equal bands. Count that pixel as background in both the
	// normal and inverse versions of each pattern.
	start := 0
	if detail == octantMosaic && h%4 == 1 {
		start = 1
	}
	cut := func(i int) int { return start + ((h-start)*i+2)/4 }
	parts = rows.bands(start, cut(1), cut(2), cut(3), h)
	if detail == octantMosaic {
		for mask := 1; mask < 255; mask++ {
			s := combine(mask)
			// Font margins can leave hairlines across a flat field. If
			// every filled part extends to the same edge, let the background
			// or a built-in block fill that edge. Keep enclosed strokes.
			// A separate top margin is already accounted for above.
			const top, base = 0b00000011, 0b11000000
			gapsBelow := (mask &^ base) &^ (mask >> 2)
			gapsAbove := (mask &^ top) &^ (mask << 2)
			if mask&base == base && gapsBelow == 0 ||
				start == 0 && mask&top == top && gapsAbove == 0 {
				continue
			}
			if g := octants[mask]; g != 0 {
				m.consider(g, s)
			}
		}
		return
	}

	// Dots are less dense than blocks. Only use them when the contour
	// is distinct and has no good solid representation.
	var bright region
	var mask rune
	luma := m.total.average().luma()
	for i, part := range parts {
		if part.average().luma() > luma {
			bright = bright.add(part)
			mask |= rune(dotBit[i%2][i/2])
		}
	}
	if mask != 0 && mask != 255 {
		n := m.total.n
		dots := cellMatch{total: m.total, score: max(m.score*1.8, float64(7*n*n*28*28/4))}
		dots.consider(0x2800+mask, bright)
		if dots.glyph != 0 {
			*m = dots
		}
	}
}

func fitCell(tile []rgbColor, w, h int, detail coverDetail) coverCell {
	var rows cellRows
	var cols [maxSampleWidth]region
	squares := 0
	for y := range h {
		rows[y+1] = rows[y]
		for x, p := range tile[y*w : (y+1)*w] {
			s := region{colorSum{int(p.R), int(p.G), int(p.B)}, 1}
			squares += 2*s.r*s.r + 4*s.g*s.g + s.b*s.b
			side := 0
			if x >= (w+1)/2 {
				side = 1
			}
			rows[y+1][side] = rows[y+1][side].add(s)
			cols[x] = cols[x].add(s)
		}
	}
	total := rows.top(h)
	avg := total.average()
	variance := float64(squares)*float64(total.n) - colorEnergy(total.r, total.g, total.b)
	// Two levels of RGB difference between halves look cleaner as a flat field.
	best := cellMatch{total: total, score: float64(7 * total.n * total.n)}
	if variance <= best.score {
		return solidCell(avg)
	}

	mid := (h + 1) / 2
	left := rows[h][0]
	best.consider('▀', rows.top(mid))
	best.consider('▌', left)
	best.consider('▘', rows[mid][0])
	best.consider('▚', rows[mid][0].add(rows[h][1].sub(rows[mid][1])))
	best.consider('▛', left.add(rows[mid][1]))
	best.consider('▙', total.sub(rows[mid][1]))
	best.consider('▜', rows[h][1].add(rows[mid][0]))
	var strip region
	col := 0
	for i, g := range [...]rune{'▏', '▎', '▍', '▌', '▋', '▊', '▉'} {
		if w == 4 && i%2 == 0 {
			continue
		}
		for col < (w*(i+1)+4)/8 {
			strip = strip.add(cols[col])
			col++
		}
		best.consider(g, strip)
	}
	for i, g := range [...]rune{'▁', '▂', '▃', '▄', '▅', '▆', '▇'} {
		best.consider(g, total.sub(rows.top(h-h*(i+1)/8)))
	}

	if detail != basicBlocks && best.score < variance {
		best.blocks(&rows, h, detail)
	}
	if best.glyph == 0 {
		return solidCell(avg)
	}
	cell := coverCell{best.glyph, best.ink.average(), total.sub(best.ink).average()}
	if cell.glyph >= 0x2800 && cell.glyph <= 0x28ff {
		return dotColors(cell, avg, bits.OnesCount8(uint8(cell.glyph)))
	}
	if detail != basicBlocks && variance > best.score {
		// Replace some contrast lost to the two-color approximation.
		// A clean edge that fits exactly needs no extra sharpening.
		gain := int(35 * min(1, variance/best.score-1))
		cell.fg = boostContrast(cell.fg, avg, gain)
		cell.bg = boostContrast(cell.bg, avg, gain)
	}
	return cell
}

func boostContrast(c, avg rgbColor, gain int) rgbColor {
	boost := func(v, mean uint8) uint8 {
		d := min(32, max(-32, (int(v)-int(mean))*gain/100))
		return uint8(min(255, max(0, int(v)+d)))
	}
	return rgbColor{boost(c.R, avg.R), boost(c.G, avg.G), boost(c.B, avg.B)}
}

// Unicode omits the two half blocks from its sequence of sextant masks.
func sextant(mask int) rune {
	switch {
	case mask == 21:
		return '▌'
	case mask == 42:
		return '▐'
	case mask > 42:
		mask -= 2
	case mask > 21:
		mask--
	}
	return 0x1fb00 + rune(mask-1)
}
