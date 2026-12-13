// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI spectrum lights
// ## Date Created: 2026-12-12
// ## Description: Draw measured bands as mirrored light and radial filaments.

package components

import (
	"math"
	"math/bits"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/lucasb-eyer/go-colorful"
)

const hues = 64

type glowPalette struct {
	style spectrumStyle
	light bool
	ink   [hues][16]string
	bloom [hues][16]string
	glow  bool
	reset string
}

// Compile the terminal's native color sequences once, outside the frame loop.
// The central filaments approach white. The fringes fade toward indigo.
func newGlowPalette(light bool, background string, style spectrumStyle, coverHue float64) *glowPalette {
	p := &glowPalette{style: style, light: light, glow: ColorProfileName() == "TrueColor"}
	bg, err := colorful.Hex(background)
	if err != nil {
		bg = colorful.Color{R: .06, G: .07, B: .11}
		if light {
			bg = colorful.Color{R: .96, G: .96, B: .97}
		}
	}
	scheme := styles[style]
	if style == mariposa && coverHue >= 0 {
		scheme.from, scheme.to = coverHue-88, coverHue+44
	}
	for x := range hues {
		t := float64(x) / (hues - 1)
		hue := math.Mod(360+scheme.from+(scheme.to-scheme.from)*t, 360)
		tint := colorful.Hsl(hue, .95, .56)
		if light {
			tint = colorful.Hsl(hue, .88, .36)
		}
		for i := range 16 {
			power := float64(i) / 15
			luminance := .40 + .31*power + .24*math.Pow(power, 5)
			if light {
				luminance = .79 - .54*power
			}
			color := colorful.Hsl(hue, .94, luminance)
			if i < 8 {
				color = bg.BlendRgb(color, .18+.10*float64(i))
			}
			s := lipgloss.NewStyle().Foreground(lipgloss.Color(color.Hex())).Render("M")
			p.ink[x][i], p.reset, _ = strings.Cut(s, "M")
			if p.glow {
				if i < 3 {
					p.bloom[x][i] = "\x1b[49m"
					continue
				}
				shade := bg.BlendRgb(tint, .38*power*power)
				code := lipgloss.NewStyle().Background(lipgloss.Color(shade.Hex())).Render("M")
				p.bloom[x][i], _, _ = strings.Cut(code, "M")
			}
		}
	}
	return p
}

type pixel struct{ mask, hue, light, glow, tint uint8 }

var dotBit = [2][4]uint8{{1, 2, 4, 64}, {8, 16, 32, 128}}

// One Braille cell holds a 2×4 grid. The brightest contributing dot owns
// the cell color, preserving a fine bright core through overlapping rays.
func (v *MiniVisualizer) dot(cells, x, y, hue, light int) {
	p := &v.pixels[(y/4)*cells+x/2]
	p.mask |= dotBit[x%2][y%4]
	if uint8(light) >= p.light {
		p.light = uint8(light)
		p.hue = uint8(hue)
	}
}

// Spread light over a small, cell-aspect-corrected neighborhood. This
// changes only the background, never the measured size of a band.
func (v *MiniVisualizer) bloom(cells, height int) {
	for i, p := range v.pixels {
		if p.mask == 0 {
			continue
		}
		level := int(p.light) * (8 + bits.OnesCount8(p.mask)) / 16
		x, y := i%cells, i/cells
		for dy := max(-2, -y); dy <= min(2, height-1-y); dy++ {
			for dx := max(-4, -x); dx <= min(4, cells-1-x); dx++ {
				k := i + dy*cells + dx
				intensity := level * 6 / (6 + dx*dx + 4*dy*dy)
				if intensity > int(v.pixels[k].glow) {
					v.pixels[k].glow = uint8(intensity)
					v.pixels[k].tint = p.hue
				}
			}
		}
	}
}

func (v *MiniVisualizer) paint(cells, height int) string {
	if v.palette.glow {
		v.bloom(cells, height)
	}
	var out strings.Builder
	out.Grow(cells * height * 9)
	for y := range height {
		if y > 0 {
			out.WriteByte('\n')
		}
		out.WriteString("  ")
		last, bg := "", ""
		for _, p := range v.pixels[y*cells : (y+1)*cells] {
			if v.palette.glow {
				shade := v.palette.bloom[p.tint][p.glow]
				if shade != bg {
					out.WriteString(shade)
					bg = shade
				}
			}
			if p.mask == 0 {
				out.WriteByte(' ')
				continue
			}
			ink := v.palette.ink[p.hue][p.light]
			if ink != last {
				out.WriteString(ink)
				last = ink
			}
			out.WriteRune(0x2800 + rune(p.mask))
		}
		out.WriteString(v.palette.reset)
		out.WriteString("  ")
	}
	return out.String()
}

// Mirror each frequency about a common spine. Only brightness responds to
// the pulse, so a kick cannot manufacture a treble spike.
func (v *MiniVisualizer) mirror(cells, height int) {
	mid := height * 2
	for x, h := range v.heights {
		if x%2 == 0 && height >= 8 {
			h = max(h, v.heights[x+1])
		}
		n := int(math.Round(clamp01(h*v.peakGain) * float64(mid)))
		hue := x * (hues - 1) / (len(v.heights) - 1)
		for y := range n {
			if x%2 == 1 && y > n/4 && height >= 8 {
				continue
			}
			brightness := min(15, 14+int(v.pulse*2)-10*y/n)
			v.dot(cells, x, mid-1-y, hue, brightness)
			v.dot(cells, x, mid+y, hue, brightness)
		}
	}
}

// Map bass to the top of the circle and sweep clockwise. Every ray covers a
// continuous set of bands, even when the terminal is very small.
func (v *MiniVisualizer) ring(cells, height int) {
	cx, cy := float64(cells)-.5, float64(2*height)-.5
	limit := math.Min(cx, cy) - .5
	radius := limit * (.50 + .045*v.pulse)
	var peak float64
	for _, h := range v.heights {
		peak = max(peak, h*v.peakGain)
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
			n := int(math.Round(clamp01(h*v.peakGain) * limit * .32))
			for y := range n {
				if x%2 == 1 && y > 0 {
					continue
				}
				light := 10 - 6*y/n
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
		power = clamp01(power * v.peakGain)
		hue := int((hues - 1) * (.5 + .5*dx))
		plot := func(r float64, light int) {
			x, y := int(math.Round(cx+dx*r)), int(math.Round(cy-dy*r))
			v.dot(cells, x, y, hue, light)
		}
		plot(radius, 14+int(v.pulse))
		x, y := math.Sincos((float64(i) + .5) * 2 * math.Pi / float64(rays))
		v.dot(cells, int(math.Round(cx+x*radius)), int(math.Round(cy-y*radius)), hue, 12)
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
