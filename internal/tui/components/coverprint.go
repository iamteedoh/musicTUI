// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: Tito Valentin
// ## Name of Program: musicTUI cover lettering
// ## Date Created: 2026-12-16
// ## Description: Preserve isolated printed words when drawing small covers in terminal cells.

package components

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"math/bits"
	"strings"
	"sync"

	"github.com/charmbracelet/lipgloss"
	"golang.org/x/image/draw"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// A normalized silhouette lets us compare printed letters of different
// sizes. Keep the projection small enough to tolerate font and JPEG noise.
type letterShape [12]byte

func silhouette(b image.Rectangle, ink func(int, int) bool) letterShape {
	var s letterShape
	for y := range s {
		for x := range 8 {
			if ink(b.Min.X+(2*x+1)*b.Dx()/16, b.Min.Y+(2*y+1)*b.Dy()/24) {
				s[y] |= 1 << x
			}
		}
	}
	return s
}

// Cache only immutable glyph masks. The font faces themselves are stateful.
var printFaces = sync.OnceValue(func() *[128][2]letterShape {
	var shapes [128][2]letterShape
	for weight, data := range [][]byte{goregular.TTF, gobold.TTF} {
		f, err := opentype.Parse(data)
		if err != nil {
			continue
		}
		face, err := opentype.NewFace(f, &opentype.FaceOptions{Size: 40, DPI: 72})
		if err != nil {
			continue
		}
		for _, ch := range "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789" {
			r, m, p, _, ok := face.Glyph(fixed.Point26_6{}, ch)
			if !ok {
				continue
			}
			pixels := func(x, y int) bool { _, _, _, a := m.At(p.X+x, p.Y+y).RGBA(); return a >= 0x8000 }
			b := inkBounds(r.Sub(r.Min), pixels)
			if !b.Empty() {
				shapes[ch][weight] = silhouette(b, pixels)
			}
		}
		face.Close()
	}
	return &shapes
})

func (s letterShape) difference(ch byte) int {
	if ch >= 128 {
		return 96
	}
	best := 96
	for _, reference := range printFaces()[ch] {
		n := 0
		for i, v := range s {
			n += bits.OnesCount8(v ^ reference[i])
		}
		best = min(best, n)
	}
	return best
}

type printLetter struct {
	box    image.Rectangle
	shape  letterShape
	fg, bg rgbColor
}
type printStrip struct {
	box     image.Rectangle
	letters []printLetter
}
type coverPrint struct {
	paper  rgbColor
	strips []printStrip
}

func inkBounds(b image.Rectangle, ink func(int, int) bool) image.Rectangle {
	out := image.Rectangle{Min: b.Max, Max: b.Min}
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			if ink(x, y) {
				out.Min.X = min(out.Min.X, x)
				out.Min.Y = min(out.Min.Y, y)
				out.Max.X = max(out.Max.X, x+1)
				out.Max.Y = max(out.Max.Y, y+1)
			}
		}
	}
	return out
}

func printPixel(src image.RGBA64Image, x, y int) rgbColor {
	p := src.RGBA64At(x, y)
	return rgbColor{uint8(p.R >> 8), uint8(p.G >> 8), uint8(p.B >> 8)}
}

// Separate rows of print at blank scan lines, then individual letters
// at blank columns. A busy texture is not a useful source of text.
func inkRuns(b image.Rectangle, rows bool, ink func(int, int) bool, limit int) []image.Rectangle {
	var runs []image.Rectangle
	var block image.Rectangle
	n := b.Dx()
	if rows {
		n = b.Dy()
	}
	for i := 0; i <= n; i++ {
		var part image.Rectangle
		if i < n {
			line := b
			if rows {
				line.Min.Y += i
				line.Max.Y = line.Min.Y + 1
			} else {
				line.Min.X += i
				line.Max.X = line.Min.X + 1
			}
			part = inkBounds(line, ink)
		}
		if !part.Empty() {
			block = block.Union(part)
			continue
		}
		if !block.Empty() {
			if len(runs) == limit {
				return nil
			}
			runs = append(runs, block)
			block = image.Rectangle{}
		}
	}
	return runs
}

// Look for isolated lines on a common opaque paper color. Keep the
// analysis on the bounded preview, off the animation and playback loop.
func scanPrint(img image.Image) *coverPrint {
	src, ok := img.(image.RGBA64Image)
	b := img.Bounds()
	if !ok || min(b.Dx(), b.Dy()) < 160 || max(b.Dx(), b.Dy()) > 512 || max(b.Dx(), b.Dy())*9 > min(b.Dx(), b.Dy())*10 {
		return nil
	}
	paper := printPixel(src, b.Min.X, b.Min.Y)
	for _, p := range []image.Point{b.Min, {b.Max.X - 1, b.Min.Y}, {b.Min.X, b.Max.Y - 1}, b.Max.Sub(image.Pt(1, 1))} {
		if printPixel(src, p.X, p.Y).distance(paper) > 3*12*12 {
			return nil
		}
	}
	if opaque, ok := img.(interface{ Opaque() bool }); !ok || !opaque.Opaque() {
		return nil
	}

	result := &coverPrint{paper: paper}
	ink := func(x, y int) bool { return printPixel(src, x, y).distance(paper) > 80*80 }
	possible := false
	for _, block := range inkRuns(b, true, ink, 10) {
		strip := printStrip{box: block}
		if block.Dy() >= 6 && block.Dy() <= b.Dy()/7 && block.Dx() > 3*block.Dy() &&
			(block.Max.Y <= b.Min.Y+b.Dy()/3 || block.Min.Y >= b.Max.Y-b.Dy()/3) {
			strip.letters = readLetters(src, block, paper, true)
			possible = possible || len(strip.letters) >= 3
		}
		result.strips = append(result.strips, strip)
	}
	if !possible && len(result.strips) == 1 {
		result.strips = nil
		for _, top := range []bool{true, false} {
			if strip := edgeWord(src, paper, top); len(strip.letters) >= 3 {
				result.strips = append(result.strips, strip)
			}
		}
		possible = len(result.strips) > 0
	}
	if !possible {
		return nil
	}
	printFaces() // Initialize during preparation, outside the render loop.
	return result
}

// A tall emblem beside a wordmark may connect the header to the
// photograph when measuring whole rows. Separate it at blank columns.
// Exclude anything that runs into the main image at the cut.
func edgeWord(src image.RGBA64Image, paper rgbColor, top bool) printStrip {
	zone := src.Bounds()
	if top {
		zone.Max.Y = zone.Min.Y + zone.Dy()/5
	} else {
		zone.Min.Y = zone.Max.Y - zone.Dy()/5
	}
	ink := func(x, y int) bool { return printPixel(src, x, y).distance(paper) > 80*80 }
	var group, widest image.Rectangle
	for _, part := range inkRuns(zone, false, ink, 64) {
		if part.Min.Y <= zone.Min.Y || part.Max.Y >= zone.Max.Y {
			group = image.Rectangle{}
			continue
		}
		group = group.Union(part)
		if group.Dx() > widest.Dx() {
			widest = group
		}
	}
	if widest.Dy() < 6 || widest.Dx() < 4*widest.Dy() {
		return printStrip{}
	}
	return printStrip{widest, readLetters(src, widest, paper, true)}
}

func readLetters(src image.RGBA64Image, b image.Rectangle, paper rgbColor, allowBox bool) []printLetter {
	// Thin ink inside a contrasting panel can have less contrast than the panel itself.
	threshold := 80
	if !allowBox {
		threshold = 35
	}
	ink := func(x, y int) bool { return printPixel(src, x, y).distance(paper) > threshold*threshold }
	var letters []printLetter
	for _, box := range inkRuns(b, false, ink, 64) {
		if box.Dy() < 4 || len(letters) > 64 {
			return nil
		}
		// A contrasting label can contain several letters of its own.
		if allowBox && box.Dx() > box.Dy()*5/2 && box.Dy() >= 10 {
			inset := max(2, box.Dy()/10)
			inner := box.Inset(inset)
			bg := printPixel(src, inner.Min.X, inner.Min.Y)
			if bg.distance(paper) < 100*100 {
				return nil
			}
			sub := readLetters(src, inner, bg, false)
			if len(sub) < 2 {
				return nil
			}
			letters = append(letters, sub...)
		} else {
			var fg rgbColor
			best := 0
			for y := box.Min.Y; y < box.Max.Y; y++ {
				for xx := box.Min.X; xx < box.Max.X; xx++ {
					c := printPixel(src, xx, y)
					if d := c.distance(paper); d > best {
						best, fg = d, c
					}
				}
			}
			// Ignore the faint fringe from resizing when comparing shapes.
			strong := func(i, j int) bool { return printPixel(src, i, j).distance(paper) > max(best/10, threshold*threshold) }
			box = inkBounds(box, strong)
			letters = append(letters, printLetter{box, silhouette(box, strong), fg, paper})
		}
	}
	return letters
}

// Only use artist and album text supported by the printed shapes.
// Metadata is never written into the terminal as an escape sequence.
func printNames(album, artist string) []string {
	var names []string
	add := func(s string) {
		if len(s) > 128 {
			return
		}
		var out strings.Builder
		for _, r := range s {
			switch {
			case r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == ' ':
				out.WriteRune(r)
			case r == '.' || r == '\'':
			default:
				return
			}
		}
		if text := strings.Join(strings.Fields(out.String()), " "); len(text) >= 3 {
			names = append(names, text)
		}
	}
	if len(artist) <= 256 {
		for _, sep := range []string{" feat. ", " ft. ", " featuring ", ", "} {
			if i := strings.Index(artist, sep); i > 0 {
				add(artist[:i])
			}
		}
		add(artist)
	}
	if len(album) <= 256 {
		add(album)
		for _, sep := range []string{" - ", " (", " ["} {
			if title, edition, ok := strings.Cut(album, sep); ok {
				add(title)
				edition = strings.TrimRight(edition, ")]")
				add(edition)
				edition = strings.TrimLeft(edition, "0123456789 ")
				if edition != "" {
					add(edition)
					add("The " + edition)
				}
			}
		}
	}
	return names
}

func (s printStrip) match(names []string) string {
	n := len(s.letters)
	if n < 3 || n > 64 {
		return ""
	}
	// Allow about a quarter of the 96 samples to differ on average.
	// Cap the cost of an individual stylized letter, but reject strings
	// with multiple poor matches.
	best := n * 25
	var name string
	for _, candidate := range names {
		if len(strings.ReplaceAll(candidate, " ", "")) != n {
			continue
		}
		for _, text := range []string{strings.ToLower(candidate), strings.ToUpper(candidate), candidate} {
			chosen := []byte(text)
			score, i, poor := 0, 0, 0
			for k := range len(text) {
				if text[k] == ' ' {
					continue
				}
				// Keep capitals in an inset badge, even on a lowercase line.
				if s.letters[i].bg != s.letters[0].bg && candidate[k] >= 'A' && candidate[k] <= 'Z' {
					chosen[k] = candidate[k]
				}
				d := s.letters[i].shape.difference(chosen[k])
				if d >= 36 {
					poor++
				}
				score += min(40, d)
				i++
			}
			if score < best && poor <= n/5 {
				name, best = string(chosen), score
			}
		}
	}
	return name
}

func (s printStrip) render(text string, paper rgbColor, cols int) string {
	if text == "" {
		return ""
	}
	var totalWidth int
	for _, l := range s.letters {
		totalWidth += l.box.Dx()
	}
	// Track widely spaced lettering and reversed labels, while keeping
	// complete words together when the panel becomes narrow.
	spaced := s.box.Dx()*4 > totalWidth*7
	singleWord := len(text) == len(s.letters)
	wideWord := singleWord && len(text)*3 < cols
	type run struct {
		fg, bg rgbColor
		text   string
	}
	build := func(track bool) ([]run, int) {
		var runs []run
		width := 0
		put := func(t string, fg, bg rgbColor) {
			width += len(t)
			if i := len(runs) - 1; i >= 0 && runs[i].fg == fg && runs[i].bg == bg {
				runs[i].text += t
			} else {
				runs = append(runs, run{fg, bg, t})
			}
		}
		i := 0
		for j := range len(text) {
			if text[j] == ' ' {
				gap := " "
				if spaced && track {
					gap = "   "
				}
				put(gap, paper, paper)
				continue
			}
			l := s.letters[i]
			reversed := l.bg != paper
			if reversed && (i == 0 || s.letters[i-1].bg != l.bg) {
				put(" ", l.fg, l.bg)
			}
			sameRun := j > 0 && text[j-1] != ' ' && s.letters[i-1].bg == l.bg
			if track && sameRun && (spaced || reversed || wideWord) {
				gap := 1
				if !reversed && singleWord {
					gap = max(1, min(4, (cols-len(text)-2)/(len(text)-1)))
				}
				put(strings.Repeat(" ", gap), l.fg, l.bg)
			}
			put(text[j:j+1], l.fg, l.bg)
			if reversed && (i+1 == len(s.letters) || s.letters[i+1].bg != l.bg) {
				put(" ", l.fg, l.bg)
			}
			i++
		}
		return runs, width
	}
	runs, width := build(true)
	if width > cols-2 {
		runs, width = build(false)
	}
	if width > cols {
		return ""
	}
	paint := func(c rgbColor) lipgloss.Color { return lipgloss.Color(fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B)) }
	pad := func(n int) string { return lipgloss.NewStyle().Background(paint(paper)).Render(strings.Repeat(" ", n)) }
	var out strings.Builder
	left := (cols - width) / 2
	out.WriteString(pad(left))
	for _, r := range runs {
		out.WriteString(lipgloss.NewStyle().Bold(true).Foreground(paint(r.fg)).Background(paint(r.bg)).Render(r.text))
	}
	out.WriteString(pad(cols - width - left))
	return out.String()
}

type printRow struct {
	x, width int
	text     string
}

// When a design extends alongside the lettering, replace just the word.
// The area occupied by the new terminal cells must be blank outside the
// original ink. Otherwise leave this part of the mosaic alone.
func (p *coverPrint) inPlace(samples *image.RGBA, src image.RGBA64Image, cols, rows int, words []string) map[int]printRow {
	b := src.Bounds()
	sx := samples.Rect.Dx() / cols
	var labels map[int]printRow
	for idx, s := range p.strips {
		text := words[idx]
		if text == "" {
			continue
		}
		box := s.box.Sub(b.Min)
		y := s.row(b, rows)
		x := box.Min.X * cols / b.Dx()
		end := (box.Max.X*cols + b.Dx() - 1) / b.Dx()
		line := s.render(text, p.paper, end-x)
		if line == "" {
			continue
		}
		if _, ok := labels[y]; ok {
			continue
		}
		// Include the resampling fringe above and below the original
		// word in the clearance check, as well as its new terminal row.
		h := samples.Rect.Dy()
		y0 := box.Min.Y*h/b.Dy() - 1
		y1 := (box.Max.Y*h+b.Dy()-1)/b.Dy() + 1
		target := image.Rect(
			x*b.Dx()/cols, min(y*b.Dy()/rows, y0*b.Dy()/h),
			(end*b.Dx()+cols-1)/cols, max(((y+1)*b.Dy()+rows-1)/rows, (y1*b.Dy()+h-1)/h),
		).Inset(-1).Intersect(b.Sub(b.Min))
		other := inkBounds(target, func(i, j int) bool {
			return !image.Pt(i, j).In(box) && printPixel(src, b.Min.X+i, b.Min.Y+j).distance(p.paper) > 80*80
		})
		if !other.Empty() {
			continue
		}
		if labels == nil {
			labels = make(map[int]printRow)
			draw.CatmullRom.Scale(samples, samples.Rect, src, b, draw.Src, nil)
		}
		draw.Draw(samples, image.Rect(x*sx, y0, end*sx, y1), p.background(), image.Point{}, draw.Src)
		labels[y] = printRow{x, end - x, line}
	}
	return labels
}

func (p *coverPrint) background() *image.Uniform {
	return image.NewUniform(color.RGBA{p.paper.R, p.paper.G, p.paper.B, 255})
}

// A small, centered illustration between two groups of verified titles
// can use some of the blank space around it. Leave asymmetric designs in
// place, and never recompose a cover containing an unidentified region.
func (p *coverPrint) centered(samples *image.RGBA, src image.Image, cols, rows int, words []string) map[int]printRow {
	b := src.Bounds()
	center := -1
	for i, strip := range p.strips {
		box := strip.box
		dx := box.Min.X + box.Max.X - b.Min.X - b.Max.X
		if dx < -b.Dx()/4 || dx > b.Dx()/4 {
			return nil
		}
		if words[i] == "" {
			if center >= 0 {
				return nil
			}
			center = i
		}
	}
	if center <= 0 || center == len(p.strips)-1 {
		return nil
	}
	body := p.strips[center].box
	midY := b.Min.Y + b.Dy()/2
	if body.Dy() < b.Dy()/6 || body.Dy()*3 > b.Dy()*2 || !body.In(b.Inset(2)) ||
		body.Min.Y >= midY || body.Max.Y <= midY {
		return nil
	}

	labels := make(map[int]printRow)
	place := func(i, y int) bool {
		line := p.strips[i].render(words[i], p.paper, cols)
		if line == "" {
			return false
		}
		labels[y] = printRow{0, cols, line}
		return true
	}
	// Work from each edge inward so close lines never share a row.
	top, bottom := 1, rows-2
	for i := 0; i < center; i++ {
		y := max(top, p.strips[i].row(b, rows))
		if !place(i, y) {
			return nil
		}
		top = y + 1
	}
	for i := len(p.strips) - 1; i > center; i-- {
		y := min(bottom, p.strips[i].row(b, rows))
		if !place(i, y) {
			return nil
		}
		bottom = y - 1
	}
	if bottom-top < 3 {
		return nil
	}

	w, h := samples.Rect.Dx(), samples.Rect.Dy()
	rowH := h / rows
	space := image.Rect(0, top*rowH, w, (bottom+1)*rowH)
	crop := body.Inset(-min(4, b.Dy()/64)).Intersect(b)
	naturalW := float64(crop.Dx()*w) / float64(b.Dx())
	naturalH := float64(crop.Dy()*h) / float64(b.Dy())
	scale := min(1.65, float64(w-w/cols)/naturalW, float64(space.Dy()-rowH)/naturalH)
	dw := max(1, int(math.Round(naturalW*scale)))
	dh := max(1, int(math.Round(naturalH*scale)))
	pos := image.Pt((w-dw)/2, space.Min.Y+(space.Dy()-dh)/2)
	draw.Draw(samples, samples.Rect, p.background(), image.Point{}, draw.Src)
	draw.CatmullRom.Scale(samples, image.Rectangle{Min: pos, Max: pos.Add(image.Pt(dw, dh))}, src, crop, draw.Src, nil)
	return labels
}

func (s printStrip) row(b image.Rectangle, rows int) int {
	return (s.box.Min.Y + s.box.Max.Y - 2*b.Min.Y) * rows / (2 * b.Dy())
}

// If no labels fit, leave sampling to the ordinary mosaic renderer.
func (p *coverPrint) draw(samples *image.RGBA, img image.Image, cols, rows int, album, artist string) map[int]printRow {
	src, ok := img.(image.RGBA64Image)
	if !ok || p == nil || cols < 12 || rows < 8 {
		return nil
	}
	names := printNames(album, artist)
	if len(names) == 0 {
		return nil
	}
	words := make([]string, len(p.strips))
	matched := false
	for i, strip := range p.strips {
		words[i] = strip.match(names)
		matched = matched || words[i] != ""
	}
	if !matched {
		return nil
	}
	if labels := p.centered(samples, src, cols, rows, words); labels != nil {
		return labels
	}
	return p.inPlace(samples, src, cols, rows, words)
}
