// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: Tito Valentin
// ## Name of Program: musicTUI playback slider
// ## Date Created: 2026-12-16
// ## Description: Draw a solid round playhead between terminal columns.

package components

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/iamteedoh/musicTUI/internal/theme"
	"github.com/lucasb-eyer/go-colorful"
	"github.com/mattn/go-sixel"
	"github.com/muesli/termenv"
)

// Reserve a different blank from the sleeve so moving the slider never
// asks the terminal to retransmit a full cover.
const SliderBlank = "\u2007"

const thumbCells = 3

type sliderKey struct {
	style            ArtworkStyle
	w, h             int
	bg, played, rest lipgloss.Color
}

// Slider caches only positions within a single character cell. The
// rest of the bar is ordinary text, independent of track duration.
type Slider struct {
	key              sliderKey
	bg, played, rest color.RGBA
	frames           [PlayheadSteps]string
	kittyID          uint32
	revision         uint8
}

// Pixels returns the visible row and its matching graphics command. A
// Kitty command uploads all positions once. A Sixel command paints just
// the three reserved cells at the supplied one-based terminal origin.
func (s *Slider) Pixels(th theme.Theme, style ArtworkStyle, bg string, cw, ch, col, row, width, position int) (bar, command string) {
	if width < thumbCells || col < 1 || row < 1 || cw < 3 || ch < 6 || cw > 32 || ch > 64 ||
		(style != StyleKitty && style != StyleSixel) || lipgloss.ColorProfile() != termenv.TrueColor {
		return "", ""
	}
	if bg == "" {
		bg = string(th.Bg)
	}
	key := sliderKey{style, cw, ch, lipgloss.Color(bg), th.ProgressBar, th.FgMuted}
	if key != s.key {
		back, err1 := colorful.Hex(bg)
		fill, err2 := colorful.Hex(string(key.played))
		rest, err3 := colorful.Hex(string(key.rest))
		if err1 != nil || err2 != nil || err3 != nil {
			return "", ""
		}
		if style == StyleKitty && s.kittyID != 0 {
			command = kittyDelete(s.kittyID)
		}
		*s = Slider{key: key, revision: s.revision + 1, bg: color.RGBAModel.Convert(back).(color.RGBA),
			played: color.RGBAModel.Convert(fill).(color.RGBA), rest: color.RGBAModel.Convert(rest).(color.RGBA)}
	}
	// Inset the center by one column at each end so the circle stays
	// whole, including at zero and during a seek to the last column.
	span := width - 2
	tick := min(span*PlayheadSteps-1, max(0, int(math.Round(float64(position)*float64(span)/float64(width-1)))))
	left, phase := tick/PlayheadSteps, tick%PlayheadSteps
	var thumb string
	switch style {
	case StyleKitty:
		if s.kittyID == 0 {
			command += s.upload()
			if s.kittyID == 0 {
				return "", command
			}
		}
		thumb = s.frames[phase]
	case StyleSixel:
		if s.frames[phase] == "" {
			img := image.NewRGBA(image.Rect(0, 0, cw*thumbCells, ch))
			s.draw(img, phase)
			var data bytes.Buffer
			encoder := sixel.NewEncoder(&data)
			encoder.Transparent = true
			if encoder.Encode(img) != nil {
				return "", ""
			}
			s.frames[phase] = data.String()
		}
		// A change in the invisible ink lets Bubble Tea diff these
		// cells for a fractional move, font change or new theme.
		thumb = fmt.Sprintf("\x1b[38;2;%d;%d;%dm%s\x1b[0m", (col+left)%256, phase, (row+int(s.revision))%256, strings.Repeat(SliderBlank, thumbCells))
		command = sixelAt(row, col+left, s.frames[phase])
	}
	before := lipgloss.NewStyle().Foreground(key.played).Render(strings.Repeat("━", left))
	after := lipgloss.NewStyle().Foreground(key.rest).Render(strings.Repeat("─", width-left-thumbCells))
	return before + thumb + after, command
}

// Clip the rail and the filled disk together. Only the outermost pixel
// of the disk blends with the surface underneath it for subpixel motion.
func (s *Slider) draw(img *image.RGBA, phase int) {
	w, h := s.key.w, s.key.h
	cx := float64(w) * (1 + float64(phase)/PlayheadSteps)
	// Match the terminal's box drawing strokes at the tile boundaries.
	// Foot draws the heavy line three strokes tall, Ghostty uses two.
	thin := max(1, (h+12)/24)
	thick := 3 * thin
	if s.key.style == StyleKitty {
		thin = max(1, (h+9)/18)
		thick = 2 * thin
	}
	left, right := (h-thick)/2, (h-thin)/2
	radius := min(.8*float64(w), .32*float64(h))
	for y := range h {
		for x := range w * thumbCells {
			dx, dy := float64(x)+.5-cx, float64(y)+.5-float64(h)/2
			c := s.bg
			if dx < 0 && y >= left && y < left+thick {
				c = s.played
			} else if dx >= 0 && y >= right && y < right+thin {
				c = s.rest
			}
			coverage := radius + .5 - math.Hypot(dx, dy)
			switch {
			case coverage >= 1:
				c = s.played
			case coverage > 0:
				mix := func(a, b uint8) uint8 {
					return uint8(math.Round(float64(a)*(1-coverage) + float64(b)*coverage))
				}
				c = color.RGBA{mix(c.R, s.played.R), mix(c.G, s.played.G), mix(c.B, s.played.B), 255}
			case c == s.bg:
				continue
			}
			img.SetRGBA(img.Rect.Min.X+x, img.Rect.Min.Y+y, c)
		}
	}
}

// Pack 256 three-cell strips into a 24 × 32 virtual placement. Changing
// the referenced strip costs three text cells and no new image uploads.
func (s *Slider) upload() string {
	const across, rows = 8, PlayheadSteps / 8
	w, h := thumbCells*s.key.w, s.key.h
	img := image.NewRGBA(image.Rect(0, 0, w*across, h*rows))
	id := kittyImageID(fmt.Sprintf("musicTUI:slider:%v", s.key))
	for phase := range s.frames {
		x, y := phase%across*w, phase/across*h
		s.draw(img.SubImage(image.Rect(x, y, x+w, y+h)).(*image.RGBA), phase)
		s.frames[phase] = kittyPlaceholderSpan(id, phase/across, phase%across*thumbCells, thumbCells)
	}
	tx, _, err := kittyTransmit(id, img, 2)
	if err != nil {
		return ""
	}
	s.kittyID = id
	return tx + kittyPlacement(id, thumbCells*across, rows, 2)
}
