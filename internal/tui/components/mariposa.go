// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI Mariposa
// ## Date Created: 2026-12-12
// ## Description: Draw a spectral butterfly with track-specific wings and cover colors.

package components

import (
	"hash/fnv"
	"math"

	"github.com/lucasb-eyer/go-colorful"
)

// Vary the number and spacing of the veins once per song, never per frame.
func (v *MiniVisualizer) SetTrack(id string) {
	h := fnv.New32a()
	_, _ = h.Write([]byte(id))
	v.trackSeed = float64(h.Sum32()) / 4294967296.
}

// Vote for a cover hue on a sparse grid. Weight chroma so that borders,
// lettering and black-and-white photography leave the default colors intact.
func (v *MiniVisualizer) SetCover(art *Artwork) {
	art.mu.RLock()
	img := art.img
	art.mu.RUnlock()
	hue := -1.
	if img != nil && !img.Bounds().Empty() {
		var votes [36]float64
		b := img.Bounds()
		best := 2.
		for y := range 16 {
			for x := range 16 {
				r, g, blue, _ := img.At(b.Min.X+(2*x+1)*b.Dx()/32, b.Min.Y+(2*y+1)*b.Dy()/32).RGBA()
				col := colorful.Color{R: float64(r) / 65535, G: float64(g) / 65535, B: float64(blue) / 65535}
				h, s, value := col.Hsv()
				i := int((h+5)/10) % len(votes)
				votes[i] += s * s * value
				if votes[i] > best {
					best = votes[i]
					hue = float64(i * 10)
				}
			}
		}
	}
	if hue != v.coverHue {
		v.coverHue = hue
		if v.style == mariposa {
			v.palette = nil
		}
	}
}

// Interpolate through the tip, fold and tail. Distance around the outline
// corresponds to frequency, and the two wings share the same pitch map.
func wing(u float64) (x, y float64) {
	curve := func(t, a, b, c, d float64) float64 {
		r := 1 - t
		return r*r*r*a + 3*r*r*t*b + 3*r*t*t*c + t*t*t*d
	}
	switch {
	case u < .30:
		t := u / .30
		return curve(t, 0, .23, .62, .96), curve(t, 0, -.50, -.92, -.92)
	case u < .55:
		t := (u - .30) / .25
		return curve(t, .96, .91, .90, .56), curve(t, -.92, -.57, -.04, .06)
	case u < .80:
		t := (u - .55) / .25
		return curve(t, .56, .79, .53, .34), curve(t, .06, .36, .71, .90)
	default:
		t := (u - .80) / .20
		return curve(t, .34, .20, .12, 0), curve(t, .90, .86, .15, .04)
	}
}

func (c canvas) mariposa() {
	c.stars(c.cy * 2)
	span := min(c.cx, c.cy*1.94)
	vocal := clamp01(c.amplify(c.voice))
	snare := clamp01(c.amplify(c.snareHit))
	flex := .83 + .075*math.Sin(2.2*c.travel) + .06*c.bass + .07*c.pulse + .12*vocal + .04*snare
	lift := 1.0 + vocal*(.12+.09*c.pitch)
	mid := c.cy * (1 + .038*math.Sin(1.3*c.t))
	veins := 12 + int(c.trackSeed*8)
	n := max(128, int(span*2))
	for i := range n {
		u := float64(i) / float64(n-1)
		x, y := wing(u)
		e := c.band(u)
		fold := math.Sin(math.Pi * u * float64(veins))
		d := .89 + .035*fold*fold + .135*e
		x *= span * d * flex
		y *= c.cy * d * lift
		hue := .1 + .8*u
		for side := -1.; side <= 1; side += 2 {
			plot := func(r, h, l float64) {
				bow := math.Sin(math.Pi*r) * (.10 + .06*c.mids) * math.Sin(tau*u+c.travel)
				c.point(c.cx+side*x*r, mid+y*r+bow*c.cy, h, l)
			}
			plot(1, hue, 9+6*e)
			plot(.92, hue, 4+7*c.highs)
			plot(.62+.20*e, 1-hue, 5+7*e)
			// The inner contour ripples independently of the outer edge.
			plot(.38+.08*math.Sin(tau*u*3+c.travel)+.12*e, hue, 7+6*e)
			if i*veins/n != (i+1)*veins/n {
				for j := range int(span) {
					r := float64(j) / span
					burst := math.Exp(-120 * math.Pow(r-frac(c.travel*.85), 2))
					plot(r, hue, 4+e*4+7*burst)
				}
			}
			// Iridescent scales gather just inside the rim and lift away
			// on treble attacks. Keep their positions coherent over time.
			for j := range c.h / 22 {
				k := i*37 + j
				r := .63 + .34*seed(k) + .10*math.Sin(c.t+tau*seed(k+16))*c.highs
				plot(r, hue, 2+7*e*seed(k+13))
			}
			if i%3 == 0 {
				plot(1.02+seed(i)*(.06+.32*c.highs), hue, 2+8*c.highs)
			}
		}
	}
	for side := -1.; side <= 1; side += 2 {
		for i := 0.; i < c.cy; i++ {
			t := i / c.cy
			c.point(c.cx+side*span*.13*t*t, mid-c.cy*(.10+.40*t), .24, 12-6*t)
		}
	}
	c.line(c.cx, mid-c.cy*.14, c.cx, mid+c.cy*.29, .5, 15)
}
