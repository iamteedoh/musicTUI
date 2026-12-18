// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI sound scenes
// ## Date Created: 2026-12-12
// ## Description: Project sound-driven landscapes and stereo traces onto terminal dots.

package components

import (
	"math"

	"github.com/iamteedoh/musicTUI/internal/audio"
)

// Hue endpoints can pass through 360 for warm scenes.
var styles = [styleCount]struct {
	name     string
	from, to float64
}{
	eclipse:        {"Eclipse", 164, 349},
	eventHorizon:   {"Event Horizon", 29, -110},
	aurora:         {"Aurora", 170, 331},
	mariposa:       {"Mariposa", 167, 315},
	nebula:         {"Nebula", 182, 330},
	loom:           {"Loom", 149, 324},
	pulsar:         {"Pulsar", 163, 277},
	hyperdrive:     {"Hyperdrive", 180, 315},
	prism:          {"Prism", 152, 378},
	liquid:         {"Liquid", 181, 326},
	northernLights: {"Northern Lights", 138, 283},
	singularity:    {"Singularity", 254, 404},
	oscilloscope:   {"Oscilloscope", 145, 213},
	digitalRain:    {"Digital Rain", 98, 186},
	orbit:          {"Orbit", 170, 331},
	columns:        {"Prism Columns", 170, 331},
}

type sceneMotion struct {
	time, travel float64
	phase        [3]float64
	traces       [4]audioTrace
}

type audioTrace struct {
	at  float64
	n   int
	pcm [audio.WaveformSize][2]int16
}

// A Braille cell holds two dots across and four down. Work in physical
// units (one horizontal dot), projecting onto the dot grid only at the end.
type canvas struct {
	*MiniVisualizer
	w, h                         int
	cx, cy, radius, fade         float64
	bass, mids, highs, t, travel float64
	dim, rowScale                float64
}

func (v *MiniVisualizer) newCanvas(cols, rows int) canvas {
	scale := 1.
	// The scope and rain address individual dot rows directly.
	if v.CellAspect > 0 && v.style != oscilloscope && v.style != digitalRain {
		scale = 2 / v.CellAspect
	}
	c := canvas{MiniVisualizer: v, w: cols * 2, h: rows * 4,
		cx: float64(cols) - .5, cy: (float64(rows*2) - .5) / scale, dim: 1, rowScale: scale}
	if v.response == ResponseFocus {
		c.dim = 0.58
	}
	c.radius = min(c.cx, c.cy)
	return c
}

func (v *MiniVisualizer) scene(cols, rows int, dt float64, data *audio.SpectrumData) {
	c := v.newCanvas(cols, rows)
	var peak float64
	for i, h := range v.heights {
		level := clamp01(v.amplify(h * v.peakGain))
		peak = max(peak, level)
		switch band := i * audio.NumBins / len(v.heights); {
		case band < 45:
			c.bass = max(c.bass, level)
		case band < 98:
			c.mids = max(c.mids, level)
		default:
			c.highs = max(c.highs, level)
		}
	}
	c.fade = clamp01(peak * 4)
	if v.percussionOnly() && v.energy == 0 && !(v.style == oscilloscope && v.traceFrames > 0) {
		c.fade = 0
	}
	if c.fade < .04 {
		v.motion.traces = [4]audioTrace{}
		return
	}
	tempo := 1.
	if v.bpm > 0 {
		tempo = float64(v.bpm) / 120
	}
	speedScale := 0.2 + 0.8*v.intensity
	if v.percussionOnly() {
		speedScale *= v.energy * 3
	}
	m := &v.motion
	m.time += dt * speedScale
	m.travel += dt * speedScale * (tempo*(.32+.5*c.bass) + 1.8*v.pulse)
	for i, e := range [...]float64{c.bass, c.mids, c.highs} {
		m.phase[i] += dt * speedScale * (.13 + .75*e + .35*v.pulse)
	}
	c.t, c.travel = m.time, m.travel
	switch v.style {
	case eclipse:
		c.eclipse()
	case mariposa:
		c.mariposa()
	case nebula:
		c.nebula()
	case loom:
		c.loom()
	case pulsar:
		c.pulsar()
	case hyperdrive:
		c.hyperdrive()
	case prism:
		c.prism()
	case liquid:
		c.liquid()
	case northernLights:
		c.curtains()
	case singularity:
		c.vortex()
	case oscilloscope:
		c.scope(data)
	case digitalRain:
		c.rain()
	}
}

const tau = math.Pi * 2

func frac(x float64) float64 { return x - math.Floor(x) }

// Every particle has a stable identity across frames, without random flicker.
func seed(i int) float64 {
	x := uint32(i+1) * 0x9e3779b9
	x ^= x >> 16
	x *= 0x7feb352d
	x ^= x >> 15
	return float64(x) / 4294967296.
}

func (c canvas) band(u float64) float64 {
	i := int(clamp01(u)*float64(c.w-1) + .5)
	return clamp01(c.amplify(c.heights[i] * c.peakGain))
}

func (c canvas) point(x, y, hue, light float64) {
	ix, iy := int(math.Floor(x+.5)), int(math.Floor(y*c.rowScale+.5))
	brightness := int(min(15., light*c.fade*c.dim) + .5)
	if ix >= 0 && ix < c.w && iy >= 0 && iy < c.h && brightness > 0 {
		c.dot(c.w/2, ix, iy, int(clamp01(hue)*(hues-1)), brightness)
	}
}

func (c canvas) line(x, y, x2, y2, hue, light float64) {
	dx, dy := x2-x, y2-y
	n := max(1, int(math.Ceil(max(math.Abs(dx), math.Abs(dy*c.rowScale)))))
	for i := 0; i <= n; i++ {
		t := float64(i) / float64(n)
		c.point(x+t*dx, y+t*dy, hue, light)
	}
}

func (c canvas) stars(yMax float64) {
	for i := range c.w * c.h / 135 {
		u := seed(i)
		c.point(2*c.cx*u, yMax*seed(i+720), seed(i+391), 3+2*math.Sin(c.t+float64(i))+8*c.band(u))
	}
}

// Wisps follow a slow curl field. Spectral energy opens the cloud and
// pushes individual points out of the thin, brighter gaseous filaments.
func (c canvas) nebula() {
	c.stars(2 * c.cy)
	for layer := range 4 {
		l := float64(layer)
		for x := range c.w {
			u := float64(x) / (2 * c.cx)
			a := tau*u + .21*c.t
			e := c.band(u)
			ridge := .47*math.Sin(a+.45*l) + .18*math.Sin(2.4*a-.5*c.t+l)
			y := c.cy * (1 + ridge + .10*math.Sin(5*a+l+c.travel))
			hue := .5 + .45*math.Sin(a+.87*l)
			c.point(float64(x), y, hue, 3+e*7)
			for i := range 1 + c.h/16 {
				k := (layer*c.w+x)*37 + i
				drift := math.Sin(c.t*.37 + tau*seed(k+152))
				spread := (.13 + e*.40 + .16*c.pulse) * c.cy
				d := drift * seed(k)
				c.point(float64(x)+4*drift, y+d*spread, hue, (1-math.Abs(d))*(3+e*8)+c.highs*2)
			}
		}
	}
}

// Interlace three threads of light. Frequency controls the width of the
// weave and the apparent depth determines which thread catches the light.
func (c canvas) loom() {
	for x := range c.w {
		u := float64(x) / (2 * c.cx)
		e := c.band(u)
		envelope := math.Sin(math.Pi * u)
		for strand := range 3 {
			phase := tau*(u*2.25+float64(strand)/3) + c.travel
			depth := math.Cos(phase)
			center := c.cy * (1 + envelope*(.47*math.Sin(phase)+.12*math.Sin(tau*u+c.t)))
			for i := -4; i <= 4; i++ {
				offset := float64(i) / 4
				y := center + offset*c.cy*envelope*(.08+.38*e)*(depth+.33)
				power := 7 + 4*depth + 5*e - 3*math.Abs(offset)
				c.point(float64(x), y, .12+.36*float64(strand)+offset*.11, power)
			}
			if frac(u*12-c.travel) < .08 {
				c.point(float64(x), center, .36*float64(strand), 15)
			}
		}
	}
}

func (c canvas) pulsar() {
	n := max(24, int(c.radius*7))
	for i := range n {
		u := float64(i) / float64(n)
		s, co := math.Sincos(tau * u)
		e := c.band(1 - math.Abs(2*u-1))
		core := (.29 + .08*c.bass + .04*c.pulse) * c.radius
		for j := range 4 {
			d := (float64(j) + frac(c.travel*1.2)) / 4
			r := core + c.radius*(d*.60+e*(.11-.08*d))
			c.point(c.cx+s*r, c.cy+co*r, d, 14-12*d)
		}
		c.point(c.cx+s*core, c.cy+co*core, .14, 15)
		if i%3 == 0 {
			c.line(c.cx+s*core, c.cy+co*core, c.cx+s*(core+e*c.radius*.44), c.cy+co*(core+e*c.radius*.44), .32+.44*e, 8+6*e)
		}
	}
	for side := -1; side <= 1; side += 2 {
		for i := range c.w / 3 {
			z := frac(seed(i) + c.travel*.3)
			y := (seed(i+312) - .5) * c.cy * (.06 + z*.49)
			c.point(c.cx+float64(side)*(c.radius*.48+z*c.cx), c.cy+y, z, 4+9*c.band(z))
		}
	}
}

func (c canvas) hyperdrive() {
	x0, y0 := c.cx*(1+.16*math.Sin(c.t*.34)), c.cy*(1+.17*math.Cos(c.t*.47))
	for i := range c.w*c.h/45 + 24 {
		u := seed(i)
		e := c.band(u)
		s, co := math.Sincos(tau*u + c.t*.05)
		z := frac(seed(i+1093) + c.travel*(.23+.15*seed(i+201)))
		depth := .12 / (1.06 - z)
		dx, dy := co*c.cx*depth, s*c.cy*depth
		tail := 1 - z*(.05+.31*e+.21*c.pulse)
		c.line(x0+dx*tail, y0+dy*tail, x0+dx, y0+dy, seed(i+500), 2+z*8+5*e)
		c.point(x0+dx, y0+dy, .2, 4+12*z)
	}
}

// Project nested antiprisms with perspective. Each frequency controls
// one vertex's displacement, while the three bands drive separate axes.
func (c canvas) prism() {
	const sides = 8
	type vertex struct{ x, y, z, hue float64 }
	var shape [2][2 * sides]vertex
	sa, ca := math.Sincos(.65 + c.motion.phase[0]*.61)
	sb, cb := math.Sincos(.38 + c.motion.phase[1]*.4)
	for layer := range shape {
		for i := range shape[layer] {
			u := float64(i+layer*2*sides) / (4 * sides)
			a := tau*float64(i)/(2*sides) + c.motion.phase[2]*(.48-.97*float64(layer))
			s, co := math.Sincos(a)
			e := 0.
			for j := range 4 {
				e = max(e, c.band(u+float64(j)/128))
			}
			r := (.59 + .24*e + .07*c.pulse) * (1 - .46*float64(layer))
			x, y, z := co*r, s*r, float64(2*(i%2)-1)*.6*r
			y, z = y*ca-z*sa, y*sa+z*ca
			x, z = x*cb-z*sb, x*sb+z*cb
			scale := c.radius * 2.6 / (2.6 - z)
			shape[layer][i] = vertex{c.cx + x*scale, c.cy + y*scale, z, frac(u + .06*c.t)}
		}
	}
	for k, layer := range shape {
		for i, p := range layer {
			for j := 1; j <= 2; j++ {
				q := layer[(i+j)%len(layer)]
				c.line(p.x, p.y, q.x, q.y, p.hue, 8+4*(p.z+q.z))
			}
			if k == 0 {
				q := shape[1][i]
				c.line(p.x, p.y, q.x, q.y, q.hue, 3+4*c.mids)
			}
			c.point(p.x, p.y, p.hue, 15)
		}
	}
}

func (c canvas) liquid() {
	for j := range 12 {
		v := float64(j) / 11
		last := c.cy
		for x := range c.w {
			u := float64(x) / (2 * c.cx)
			e := c.band(u)
			a := tau * u
			f := .59*math.Sin(a*1.3+c.travel+v*4) + .21*math.Sin(3*a-c.t+5*v) + .14*math.Cos(5*a+c.t*.75+v)
			y := c.cy * (1 + f*(.23+.39*c.mids+.35*e+.12*c.pulse)*math.Sin(math.Pi*u))
			if x > 0 {
				c.line(float64(x-1), last, float64(x), y, .67*v+.32*u, 3+7*math.Pow(math.Abs(v*2-1), 4)+5*e)
			}
			last = y
		}
	}
}

func (c canvas) curtains() {
	c.stars(c.cy * 2)
	for j := range 3 {
		f := float64(j)
		for x := range c.w {
			u := float64(x) / (2 * c.cx)
			e := c.band(u)
			a := u*tau + c.t*.24 + f*.76
			pleat := math.Sin(a*3 + .5*c.travel + 1.7*math.Sin(a*2))
			base := c.cy * (.80 + .35*f + .31*math.Sin(a) + .17*pleat)
			hue := .24*f + .24*(1+math.Sin(2*a))
			height := c.cy * (.18 + .59*e + .17*c.pulse) * (.76 + .24*pleat)
			for y := 0.; y < height; y += 1 + float64(x%2) {
				d := y / height
				c.point(float64(x)+d*d*c.cx*.06, base-y, hue+.12*d, (1-d)*(6+6*e+2*pleat))
			}
			c.point(float64(x), base, hue, 8+5*e)
		}
	}
}

func (c canvas) vortex() {
	c.stars(c.cy * 2)
	r := c.radius * (.27 + .045*c.bass)
	// Tilt the disk, masking the far half where it passes behind the core.
	for i := range c.w * c.h / 9 {
		u := seed(i)
		e := c.band(u)
		d := .04 + u*u
		a := seed(i+1303)*tau + c.travel/(.42+d)
		s, co := math.Sincos(a)
		x := co * (r + d*c.cx)
		y := s*r*(.74+.85*d) + .10*r*math.Sin(a*4) + r*(seed(i+319)-.5)*(.22+e)
		if s < 0 && x*x+y*y < r*r {
			continue
		}
		c.point(c.cx+x, c.cy+y-x*.16, .99-u*.96, (1-u)*(8+8*e)+2)
	}
	for i := range int(r*10) + 1 {
		s, co := math.Sincos(float64(i) * tau / (r * 10))
		c.point(c.cx+r*s, c.cy+r*co, .83, 15)
		c.point(c.cx+r*1.18*s, c.cy+r*1.18*co, .54, 6+6*c.pulse)
	}
}

func (c canvas) scope(data *audio.SpectrumData) {
	if c.percussionOnly() {
		// Mirror musicGUI's drum envelope scope when in Rhythm or Beats mode.
		for ch := range 2 {
			base := float64(c.h)*(.25+.50*float64(ch)) - .5
			sign := -1.0
			if ch == 1 {
				sign = 1.0
			}
			var px, py float64
			for i := range drumTraceLen {
				x := 2 * c.cx * float64(i) / float64(drumTraceLen-1)
				y := base + sign*c.amplify(c.drums[ch][i])*float64(c.h)*0.22
				if i > 0 {
					c.line(px, py, x, y, float64(ch), 14)
				}
				px, py = x, y
			}
		}
		return
	}
	traces := &c.motion.traces
	if data.ScopeSize > 1 {
		// Sample persistence in seconds, independent of terminal refresh.
		if c.t-traces[0].at >= .024 || traces[0].n == 0 {
			copy(traces[1:], traces[:len(traces)-1])
			traces[0].at = c.t
		}
		traces[0].pcm = data.Scope
		traces[0].n = min(len(data.Scope), data.ScopeSize)
	} else if traces[0].n == 0 {
		// Older bridges have no PCM stream.
		c.mirror(c.w/2, c.h/4)
		return
	}
	for j := len(traces) - 1; j >= 0; j-- {
		trace := &traces[j]
		light := 14 * math.Exp(-29*(c.t-trace.at))
		if j == 0 && data.ScopeSize > 1 {
			light = 15
		}
		if trace.n < 2 || light < .5 {
			continue
		}
		for ch := range 2 {
			base := float64(c.h)*(.25+.50*float64(ch)) - .5
			var px, py float64
			// Connect all samples, even at low resolution, to retain spikes.
			for i, s := range trace.pcm[:trace.n] {
				x := 2 * c.cx * float64(i) / float64(trace.n-1)
				y := base - c.amplify(float64(s[ch])/32768)*float64(c.h)*.24
				if i > 0 {
					c.line(px, py, x, y, float64(ch), light)
				}
				px, py = x, y
			}
		}
	}
}

func (c canvas) rain() {
	for i := range c.w / 2 {
		u := seed(i)
		e := c.band(u)
		layer := i % 3
		v := seed(i + 208)
		head := frac(v + c.motion.phase[layer]*(.27+.46*seed(i+23)))
		length := (.08 + .23*u + .27*e) * float64(c.h)
		y := head*(float64(c.h)+length) - length*.35
		x := float64(i*2 + layer%2)
		hue := .17 + .27*float64(layer) + .21*u
		for k := 0.; k < length; k++ {
			if k > 2 && seed(i*131+int(y-k)) < .34 {
				continue
			}
			c.point(x, y-k, hue, (1-k/length)*(6+7*e))
		}
		c.point(x, y, hue, 12+4*e)
	}
}

// Precomputed contour envelope LUT (matches desktop/ui/visuals.js CONTOUR_N).
const contourN = 96

var (
	contourX   [contourN + 1]float64
	contourU   [contourN + 1]float64
	contourEnv [contourN + 1]float64
)

func init() {
	for i := 0; i <= contourN; i++ {
		x := float64(i) / contourN
		u := (x - 0.5) * 2
		contourX[i] = x
		contourU[i] = u
		c := math.Cos(u * math.Pi * 0.5)
		contourEnv[i] = c * c * c
	}
}

// drawContour renders the warm syllable contour overlay on top of any scene
// when a live vocal is present, matching musicGUI's contour() in visuals.js.
func (v *MiniVisualizer) drawContour(cells, rows int) {
	vocal := clamp01(v.amplify(v.voice))
	if vocal <= 0.02 {
		return
	}
	w := float64(cells * 2)
	h := float64(rows * 4)
	cy := h * 0.46
	reach := h * vocal * 0.29
	if v.response == ResponseFocus {
		reach = h * vocal * 0.36
	}
	// Keep the vocal trace in the plane of the foreground disk.
	slope := 0.
	if v.style == eventHorizon {
		cy = h * .56
		reach *= .32
		slope = -.158 * v.newCanvas(cells, rows).rowScale
	}
	folds := 2.5 + v.pitch*1.5
	pitchBias := -0.72*v.pitch - 0.28
	t3 := v.motion.time * 3
	ink := vocal * (1.65 - 0.65*vocal)
	maxX, maxY := cells*2, rows*4
	for j := -2; j <= 2; j++ {
		f := float64(j) / 2.0
		f85 := f * 0.85
		f26 := f * 0.26
		weight := 0.62
		if j == 0 {
			weight = 1.0
		}
		light := min(15, max(1, int(math.Round(15*ink*weight))))
		var px, py float64
		for i := 0; i <= contourN; i++ {
			u := contourU[i]
			arc := math.Cos(u*math.Pi*folds + f85)
			ripple := math.Sin(u*15 - t3 + f)
			x := w * contourX[i]
			y := cy + slope*(x-w/2) + reach*contourEnv[i]*(0.61*arc+f26+0.15*ripple+pitchBias)
			if i > 0 {
				dx, dy := x-px, y-py
				steps := max(1, int(math.Ceil(max(math.Abs(dx), math.Abs(dy)))))
				for s := 0; s <= steps; s++ {
					frac := float64(s) / float64(steps)
					ix := int(math.Floor(px + frac*dx + 0.5))
					iy := int(math.Floor(py + frac*dy + 0.5))
					if ix >= 0 && ix < maxX && iy >= 0 && iy < maxY {
						v.vocalDot(cells, ix, iy, light)
					}
				}
			}
			px, py = x, y
		}
	}
}

// Eclipse uses one projected orbit per spectral layer. The far half of
// each ring disappears behind the core, while the near half crosses it.
// Keep the cost proportional to the screen width, even in fullscreen.
func (c canvas) eclipse() {
	r := max(1., c.radius*(.5+.07*c.bass+.045*c.pulse))
	tilt := (-.15 + .05*math.Sin(.45*c.t)) * min(1., 3*c.cy/c.cx)
	// Occult the stars behind the disc. The brightest stars diffract into
	// tiny crosses on tall canvases without adding another animation clock.
	for i := range c.w * c.h / 110 {
		u := seed(i)
		x, y := c.cx*(2*u-1), c.cy*(2*seed(i+720)-1)
		if x*x+y*y < (r+2)*(r+2) {
			continue
		}
		hue := seed(i + 391)
		light := 3 + 2*math.Sin(c.t+float64(i)) + 8*c.band(u)
		c.point(c.cx+x, c.cy+y, hue, light)
		if i%23 == 0 && c.h > 54 {
			for _, d := range [...]float64{-1, 1} {
				c.point(c.cx+x+d, c.cy+y, hue, light*.7)
				c.point(c.cx+x, c.cy+y+d, hue, light*.7)
			}
		}
	}
	// An irregular corona. The treble band stretches the individual rays.
	for i := range int(tau*r*1.45) + 1 {
		u := float64(i) / (tau * r * 1.45)
		s, co := math.Sincos(tau * u)
		hue := .5 + .43*co
		e := c.band(frac(u + .5))
		wave := math.Sin(9*tau*u - 2*c.travel)
		l := 1.05 + (.045+.15*c.highs+.13*e)*(.6+.4*wave)*seed(i)
		c.point(c.cx+co*r*l, c.cy+s*r*l, hue, 5+6*e)
		c.point(c.cx+co*r, c.cy+s*r, hue, 13+2*wave)
		// Curved echoes peel away from the rim in the upper hemisphere.
		if s < 0 && r > 6 {
			arc := 1 - s*(.19+.06*c.mids) + .04*wave
			c.point(c.cx+co*r*arc, c.cy+s*r*arc, hue, 4+4*e+2*wave)
			c.point(c.cx+co*r*(arc+.09), c.cy+s*r*(arc+.09), hue, 2+3*wave+4*c.pulse)
		}
	}
	// Differential rotation and foreshortening produce a bright braided
	// plane. Project x directly to avoid undersampling the widest arcs.
	for layer := range 7 {
		v := float64(layer) / 6
		span := r*1.22 + v*(c.cx-r*1.22)*.98
		phase := c.travel*(2.6-1.65*v) + 8*v
		for i := range c.w {
			x := float64(i) - c.cx
			u := x / span
			if math.Abs(u) >= 1 {
				continue
			}
			depth := math.Sqrt(1 - u*u)
			band := c.band(float64(i) / float64(c.w))
			ripple := math.Sin(phase+u*7) * (.025 + .11*band)
			height := r * (.18 + .16*v + ripple) * depth
			mid := x * tilt
			hue := .5 + .42*x/c.cx + .075*math.Sin(phase+u*3)
			power := (1 - .48*v) * (10 + 4*band + 3*math.Cos(phase-6*u))
			if x*x+(mid-height)*(mid-height) > r*r {
				c.point(c.cx+x, c.cy+mid-height, hue, power*.64)
			}
			c.point(c.cx+x, c.cy+mid+height, hue, power)
		}
	}
	// The disc evaporates into two spectral wings towards the edges.
	for i := range c.w {
		x := float64(i) - c.cx
		d := math.Abs(x)
		if d < r {
			continue
		}
		u := (d - r) / max(1., c.cx-r)
		e := c.band(.5 + .5*x/c.cx)
		y := c.cy + x*tilt
		l := (1 - u) * (.18 + .48*e) * c.cy
		c.point(float64(i), y, .5+.47*x/c.cx, 14-7*u)
		for j := range int(l) {
			k := i*31 + j
			offset := l*(seed(k)-.5)*2 + math.Sin(seed(k+1)*tau+c.travel)*2
			c.point(float64(i), y+offset, .5+.47*x/c.cx, 3+7*seed(k+3)*e)
		}
	}
}
