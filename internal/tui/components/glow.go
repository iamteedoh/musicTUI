// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI spectrum lights
// ## Date Created: 2026-12-12
// ## Description: Draw measured bands as mirrored light, radial filaments, and vocal contours.

package components

import (
	"math"
	"math/bits"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/lucasb-eyer/go-colorful"
	"github.com/muesli/termenv"
)

const hues = 64

type glowPalette struct {
	style    spectrumStyle
	light    bool
	themeKey string
	ink      [hues][16]string
	bloom    [hues][16]string
	vocalInk [16]string
	glow     bool
	reset    string
}

// Compile the terminal's native color sequences once, outside the frame loop.
// When themeColors is non-nil (an explicit non-Auto theme), the gradient sweeps
// smoothly through the theme's 5 luminous stops just like musicGUI's canvas.
func newGlowPalette(light bool, background string, style spectrumStyle, coverHue float64, themeKey string, themeColors *[5]string) *glowPalette {
	profile := lipgloss.ColorProfile()
	p := &glowPalette{style: style, light: light, themeKey: themeKey, glow: profile == termenv.TrueColor}
	bg, err := colorful.Hex(background)
	if err != nil {
		bg = colorful.Color{R: .06, G: .07, B: .11}
		if light {
			bg = colorful.Color{R: .96, G: .96, B: .97}
		}
	}
	var stops [5]colorful.Color
	useTheme := themeColors != nil
	if useTheme {
		for i, hex := range themeColors {
			c, err := colorful.Hex(hex)
			if err != nil {
				useTheme = false
				break
			}
			stops[i] = c
		}
	}
	scheme := styles[style]
	if !useTheme && style == mariposa && coverHue >= 0 {
		scheme.from, scheme.to = coverHue-88, coverHue+44
	}
	for x := range hues {
		t := float64(x) / (hues - 1)
		var base colorful.Color
		if useTheme {
			pos := t * 4
			idx := min(3, int(pos))
			base = stops[idx].BlendRgb(stops[idx+1], pos-float64(idx))
		} else {
			hue := math.Mod(360+scheme.from+(scheme.to-scheme.from)*t, 360)
			if light {
				base = colorful.Hsl(hue, .88, .36)
			} else {
				base = colorful.Hsl(hue, .95, .56)
			}
		}
		bh, bs, _ := base.Hsl()
		for i := range 16 {
			power := float64(i) / 15
			luminance := .40 + .31*power + .24*math.Pow(power, 5)
			if light {
				luminance = .79 - .54*power
			}
			color := colorful.Hsl(bh, max(.62, bs), luminance)
			if i < 8 {
				color = bg.BlendRgb(color, .18+.10*float64(i))
			}
			// Without a background bloom a deep blue dot can disappear
			// into the terminal after quantization. Preserve a progression
			// from faint stars to bright peaks in the smaller palettes.
			if profile == termenv.ANSI256 || profile == termenv.ANSI {
				luma := .21*color.R + .72*color.G + .07*color.B
				target := .17 + .46*power
				if light && luma > 1-target {
					color = color.BlendRgb(colorful.Color{}, (luma+target-1)/luma)
				} else if !light && luma < target {
					color = color.BlendRgb(colorful.Color{R: 1, G: 1, B: 1}, (target-luma)/(1-luma))
				}
			}
			s := lipgloss.NewStyle().Foreground(lipgloss.Color(color.Hex())).Render("M")
			p.ink[x][i], p.reset, _ = strings.Cut(s, "M")
			if p.glow {
				if i < 3 {
					p.bloom[x][i] = "\x1b[49m"
					continue
				}
				shade := bg.BlendRgb(base, .38*power*power)
				code := lipgloss.NewStyle().Background(lipgloss.Color(shade.Hex())).Render("M")
				p.bloom[x][i], _, _ = strings.Cut(code, "M")
			}
		}
	}
	// Precompile the warm vocal contour ramp (#FF8064 -> #FFDB8F -> bright gold)
	// matching musicGUI's vocalGradient so vocal phrases pop over cool scenes.
	coral, _ := colorful.Hex("#FF8064")
	gold, _ := colorful.Hex("#FFDB8F")
	if light {
		coral, _ = colorful.Hex("#C94A2A")
		gold, _ = colorful.Hex("#9E5B08")
	}
	for i := range 16 {
		power := float64(i) / 15
		col := coral.BlendRgb(gold, power)
		if i < 6 {
			col = bg.BlendRgb(col, .30+.11*float64(i))
		}
		s := lipgloss.NewStyle().Foreground(lipgloss.Color(col.Hex())).Render("M")
		p.vocalInk[i], _, _ = strings.Cut(s, "M")
	}
	return p
}

type pixel struct{ mask, hue, light, glow, tint, vocal uint8 }

var dotBit = [2][4]uint8{{1, 2, 4, 64}, {8, 16, 32, 128}}

// One Braille cell holds a 2×4 grid. The brightest contributing dot owns
// the cell color, preserving a fine bright core through overlapping rays.
func (v *MiniVisualizer) dot(cells, x, y, hue, light int) {
	p := &v.pixels[(y/4)*cells+x/2]
	p.mask |= dotBit[x%2][y%4]
	if uint8(light) >= p.light {
		p.light = uint8(light)
		p.hue = uint8(hue)
		p.vocal = 0
	}
}

// vocalDot paints a warm syllable contour dot on top of the scene without
// disturbing the underlying measured spectrum bins.
func (v *MiniVisualizer) vocalDot(cells, x, y, light int) {
	p := &v.pixels[(y/4)*cells+x/2]
	p.mask |= dotBit[x%2][y%4]
	if uint8(light) >= p.light || p.vocal == 0 {
		p.light = max(p.light, uint8(light))
		p.vocal = 1
	}
}

// Spread light over a small, cell-aspect-corrected neighborhood. This
// changes only the background, never the measured size of a band.
func (v *MiniVisualizer) bloom(cells, height int) {
	rx, ry := 4, 2
	// Keep 60fps on very large terminals by tightening the bloom kernel slightly
	// when cell count is high; visual glow radius stays proportional.
	if cells*height > 4000 {
		rx, ry = 3, 1
	}
	px := v.pixels
	for y := range height {
		rowBase := y * cells
		yLo := max(-ry, -y)
		yHi := min(ry, height-1-y)
		for x := range cells {
			p := px[rowBase+x]
			if p.mask == 0 || p.light < 3 {
				continue
			}
			level := int(p.light) * (8 + bits.OnesCount8(p.mask)) >> 4
			if level < 3 {
				continue
			}
			xLo := max(-rx, -x)
			xHi := min(rx, cells-1-x)
			hue := p.hue
			for dy := yLo; dy <= yHi; dy++ {
				kRow := (y+dy)*cells + x
				dy4 := 6 + 4*dy*dy
				for dx := xLo; dx <= xHi; dx++ {
					intensity := level * 6 / (dy4 + dx*dx)
					if intensity > int(px[kRow+dx].glow) {
						px[kRow+dx].glow = uint8(intensity)
						px[kRow+dx].tint = hue
					}
				}
			}
		}
	}
}

func (v *MiniVisualizer) paint(cells, height int) string {
	if v.palette.glow && v.intensity > 0.01 {
		v.bloom(cells, height)
	}
	v.buf.Reset()
	if need := cells * height * 10; v.buf.Cap() < need {
		v.buf.Grow(need)
	}
	out := &v.buf
	pal := v.palette
	px := v.pixels
	for y := range height {
		if y > 0 {
			out.WriteByte('\n')
		}
		out.WriteString("  ")
		last, bg := "", ""
		row := px[y*cells : (y+1)*cells]
		for i := range row {
			p := row[i]
			if pal.glow {
				shade := pal.bloom[p.tint][p.glow]
				if shade != bg {
					out.WriteString(shade)
					bg = shade
				}
			}
			if p.mask == 0 {
				out.WriteByte(' ')
				continue
			}
			var ink string
			if p.vocal != 0 {
				ink = pal.vocalInk[p.light]
			} else {
				ink = pal.ink[p.hue][p.light]
			}
			if ink != last {
				out.WriteString(ink)
				last = ink
			}
			out.WriteRune(0x2800 + rune(p.mask))
		}
		out.WriteString(pal.reset)
		out.WriteString("  ")
	}
	return out.String()
}

// Mirror each frequency about a common spine. Only brightness responds to
// the pulse, so a kick cannot manufacture a treble spike.
func (v *MiniVisualizer) mirror(cells, height int) {
	mid := height * 2
	dim := 1.0
	if v.response == ResponseFocus {
		dim = 0.58
	}
	for x, h := range v.heights {
		if x%2 == 0 && height >= 8 {
			h = max(h, v.heights[x+1])
		}
		n := int(math.Round(clamp01(v.amplify(h*v.peakGain)) * float64(mid)))
		hue := x * (hues - 1) / (len(v.heights) - 1)
		for y := range n {
			if x%2 == 1 && y > n/4 && height >= 8 {
				continue
			}
			brightness := min(15, int(float64(14+int(v.pulse*2)-10*y/n)*dim))
			if brightness > 0 {
				v.dot(cells, x, mid-1-y, hue, brightness)
				v.dot(cells, x, mid+y, hue, brightness)
			}
		}
	}
}

// Map bass to the top of the circle and sweep clockwise. Every ray covers a
// continuous set of bands, even when the terminal is very small.
func (v *MiniVisualizer) ring(cells, height int) {
	c := v.newCanvas(cells, height)
	limit := c.radius - .5
	radius := limit * (.50 + .045*v.pulse)
	var peak float64
	for _, h := range v.heights {
		peak = max(peak, v.amplify(h*v.peakGain))
	}
	if peak*limit < .5 {
		return
	}
	// Pool to one fine spoke per two dots around the circumference.
	rays := int(math.Ceil(math.Pi * limit / 2))
	// On a landscape terminal, the two wings read from bass nearest the
	// ring to treble at each outside edge. Keep the center unobstructed.
	span := cells - int(limit) - 4
	if span >= 18 {
		for x := range span {
			lo, hi := x*len(v.heights)/span, (x+1)*len(v.heights)/span
			h := 0.
			for _, m := range v.heights[lo:hi] {
				h = max(h, m)
			}
			n := int(math.Round(clamp01(v.amplify(h*v.peakGain)) * limit * c.rowScale * .32))
			for y := range n {
				if x%2 == 1 && y > 0 {
					continue
				}
				light := int(float64(10-6*y/n) * c.dim)
				if light <= 0 {
					continue
				}
				for _, row := range [2]int{height*2 - 1 - y, height*2 + y} {
					v.dot(cells, span-1-x, row, x*20/span, light)
					v.dot(cells, 2*cells-span+x, row, hues-1-x*20/span, light)
				}
			}
		}
	}
	for i := range rays {
		t := float64(i) / float64(rays)
		dx, dy := math.Sincos(t * 2 * math.Pi)
		lo, hi := i*len(v.heights)/rays, (i+1)*len(v.heights)/rays
		power := v.heights[lo]
		for _, h := range v.heights[lo:hi] {
			power = max(power, h)
		}
		power = clamp01(v.amplify(power * v.peakGain))
		hue := int((hues - 1) * (.5 + .5*dx))
		plot := func(r float64, light int) {
			l := int(float64(light) * c.dim)
			if l <= 0 {
				return
			}
			x, y := int(math.Round(c.cx+dx*r)), int(math.Round((c.cy-dy*r)*c.rowScale))
			if x >= 0 && x < cells*2 && y >= 0 && y < height*4 {
				v.dot(cells, x, y, hue, l)
			}
		}
		plot(radius, 14+int(v.pulse))
		x, y := math.Sincos((float64(i) + .5) * 2 * math.Pi / float64(rays))
		rx, ry := int(math.Round(c.cx+x*radius)), int(math.Round((c.cy-y*radius)*c.rowScale))
		if rx >= 0 && rx < cells*2 && ry >= 0 && ry < height*4 {
			v.dot(cells, rx, ry, hue, max(1, int(12*c.dim)))
		}
		// A thinner interior reflection and separated outer filaments.
		for r := .75; r <= power*(limit-radius); r += .75 {
			plot(radius+r, 12-int(9*r/(limit-radius)))
			if r < radius*.54 {
				plot(radius-r*.55, 8-int(7*r/radius))
			}
		}
		if i%2 == 0 {
			plot(radius*.62, 3+int(v.pulse*5))
		}
	}
}
