// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: Tito Valentin
// ## Name of Program: musicTUI Event Horizon
// ## Date Created: 2026-12-18
// ## Description: Project a lensed accretion disk onto the terminal's Braille grid.

package components

import (
	"math"

	"github.com/iamteedoh/musicTUI/internal/audio"
)

type horizonState struct {
	bands            [audio.NumBins]float64
	kick, snare, hat float64
	spin, fade       float64
}

// Follow the same independent inputs as musicGUI. The shared pulse includes
// vocals and snares, and the other scenes' bins can contain synthetic drums.
func (c canvas) eventHorizon(dt float64, data *audio.SpectrumData) {
	m := &c.horizon
	attack := 1 - math.Exp(-dt/.022)
	release := 1 - math.Exp(-dt/(.018+c.noiseReduction*.002))
	follow := func(value, target float64) float64 {
		if target > value {
			return value + (target-value)*attack
		}
		return value + (target-value)*release
	}
	kick := float64(data.Percussion.Low)
	if c.response == ResponseBeats {
		kick = c.pulse
	} else if c.response == ResponseFocus {
		kick = 0
	}
	m.kick = follow(m.kick, c.amplify(kick))
	m.snare = follow(m.snare, c.amplify(c.snareHit))
	m.hat = follow(m.hat, c.amplify(c.hatHit))
	active := max(kick, c.snareHit, c.hatHit, c.voice)
	if !c.percussionOnly() {
		for i, raw := range data.Magnitudes {
			level := clamp01(c.amplify(.5 * c.peakGain * math.Pow(clamp01(float64(raw)), c.dynRangeCoef)))
			if c.response == ResponseFocus {
				level *= .15
			}
			active = max(active, level)
			m.bands[i] = follow(m.bands[i], level)
		}
	}

	// Fade on silence or pause, never scale the entire scene by the loudest
	// note. In drum modes keep the backdrop still between hits during a song.
	if active > .001 || (m.fade > 0 && c.percussionOnly() && data.Energy > 0) {
		m.fade = 1
	} else {
		m.fade *= math.Exp(-10 * dt)
		if m.fade < .04 {
			*m = horizonState{}
			return
		}
	}
	c.fade = m.fade * min(1., .58+.42*c.intensity)
	if !c.percussionOnly() {
		tempo := 1.
		if c.bpm > 0 {
			tempo = float64(c.bpm) / 120
		}
		elapsed := dt * (.2 + .8*c.intensity)
		c.motion.time += elapsed
		m.spin += elapsed * tempo * .48
	}
	c.drawHorizon()
}

// Keep a narrow panel from skipping a frequency between two Braille dots.
func (m *horizonState) column(x, width int) float64 {
	var level float64
	if width < len(m.bands) {
		for _, b := range m.bands[x*len(m.bands)/width : (x+1)*len(m.bands)/width] {
			level = max(level, b)
		}
	} else {
		at := float64(x) * (audio.NumBins - 1) / float64(width-1)
		i := min(int(at), audio.NumBins-2)
		level = m.bands[i] + (at-float64(i))*(m.bands[i+1]-m.bands[i])
	}
	return 2 * level / (1 + level)
}

// Work in shadow radii before rotating into physical dot coordinates. Project
// the strands directly so even a shallow Now Playing panel has a continuous rim.
func (c canvas) drawHorizon() {
	m := &c.horizon
	r := .59 * c.radius
	cy := 1.064 * c.cy
	s, co := math.Sincos(-.157)
	project := func(x, y, light float64) {
		col := c.cx + r*(x*co-y*s)
		hue := .48 + .47*x
		if c.themeColors != nil {
			hue = col / (2 * c.cx)
		}
		c.point(col, cy+r*(x*s+y*co), hue, light)
	}

	for i := range c.w * c.h / 90 {
		x, y := 2*c.cx*seed(i+311), 2*c.cy*seed(i+829)
		if (x-c.cx)*(x-c.cx)+(y-cy)*(y-cy) > 1.3*r*r {
			spark := 10*m.bands[98+i%30] + 8*m.hat
			hue := x / (2 * c.cx)
			c.point(x, y, hue, 2+4*seed(i+33)+spark)
			// A second dot keeps bright attacks visible without truecolor.
			if spark > 2+10*seed(i+51) {
				c.point(x+1, y, hue, spark)
			}
		}
	}

	// Unwrap the bass range below the shadow and mids above. Smooth within
	// each range, so a note near the boundary doesn't move both images.
	var arcs [98]float64
	vocal := c.amplify(c.voice)
	for i := range arcs {
		lo, hi := 0, 44
		if i >= 45 {
			lo, hi = 45, 97
			offset := (float64(i) - 71 - c.pitch*21) / 6
			arcs[i] = 1.4 * vocal * math.Exp(-offset*offset)
		}
		arcs[i] += (m.bands[max(lo, i-1)] + 2*m.bands[i] + m.bands[min(hi, i+1)]) / 4
	}
	arc := func(at float64) float64 {
		i := int(at)
		return arcs[i] + (at-float64(i))*(arcs[min(i+1, 97)]-arcs[i])
	}

	layers := max(3, int(r*.45))
	span := min(4., c.cx/r+.4)
	for i := -int(span * r * 1.5); i <= int(span*r*1.5); i++ {
		x := float64(i) / (1.5 * r)
		bend := func(b float64) float64 {
			a := x / b
			return b / math.Pow(1+a*a*a*a, .86)
		}
		at := .5 + math.Atan2(x, bend(1.2))/math.Pi
		upper, lower := arc(45+52*at), arc(44*at)
		for layer := range layers {
			t := float64(layer) / float64(layers-1)
			speed := m.spin * (2.9 - 1.6*t)
			flow := math.Sin(5*x+speed+14*t) + .45*math.Sin(13*x+2*speed-8*t)
			if layer > 0 && seed((i+c.w)*97+layer) < .84*t-.14*flow {
				continue
			}
			// Lift the outer strands locally while the inner edge stays put.
			q := t + .033*flow
			light := (11 + 2*flow - 8*t) * (1 - .11*max(-1., min(1., x)))
			y := bend(1.085 + .44*q*(1+.85*upper/(1+upper)))
			if x*x+y*y > 1 {
				project(x, -y, light+9*upper)
			}
			y = bend(1.045 + .204*q*(1+.85*lower/(1+lower)))
			if x*x+y*y > 1 {
				project(x, y, light*.72+10*lower)
			}
		}
	}

	// A kick lights the rim and its narrow outer halo. The shadow stays fixed.
	for i, n := 0, int(math.Ceil(tau*r*1.8)); i < n; i++ {
		y, x := math.Sincos(tau * float64(i) / float64(n))
		project(x, y, 12+5*m.kick)
		if m.kick > .04 && seed(i+208) < 1.5*m.kick {
			d := 1 + max(1/r, .046)
			project(d*x, d*y, 14*m.kick)
		}
	}

	// Only the front of the disk crosses the shadow. Snare attacks catch
	// this material without changing the speed of either orbit.
	for layer := range layers {
		t := float64(layer) / float64(layers-1)
		radius := 1.55 + 3.1*t*t
		n := int(math.Ceil(math.Pi * r * radius))
		for i := 0; i <= n; i++ {
			a := math.Pi * float64(i) / float64(n)
			sa, ca := math.Sincos(a)
			x := radius * ca
			flow := math.Sin(8*a - 9*m.spin/radius + 19*t)
			if layer > 0 && seed(i+layer*379) < .75*t-.18*flow {
				continue
			}
			y := .13*radius*sa - .073 - .025*math.Cos(1.8*x) + .017*flow
			project(x, y, (11-7*t+1.5*flow+9*m.snare)*(1-.14*ca)*clamp01(2*radius*sa))
		}
	}

	// Map the foreground filament and nearby dust to the full screen width.
	for i := range c.w {
		x := float64(i) - c.cx
		y := cy + x*s/co
		band := m.column(i, c.w)
		hue := float64(i) / float64(c.w-1)
		c.point(float64(i), y-.26*r*band, hue, 17*band+7*m.snare)
		if math.Abs(x) < r*1.07 || band < .035 {
			continue
		}
		for j := range max(1, int(r/12)) {
			k := i*37 + j
			offset := (seed(k) - .5) * r * (.25 + 2*band)
			c.point(float64(i), y+offset, hue, (4+10*seed(k+1))*band)
		}
	}
}
