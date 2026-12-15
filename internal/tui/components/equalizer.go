// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI 10-band graphic equalizer
// ## Date Created: 2026-12-13
// ## Description: Interactive 10-band equalizer with presets, bypass switch, and live curve display.

package components

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/theme"
)

var eqFrequencies = [10]string{"31", "62", "125", "250", "500", "1k", "2k", "4k", "8k", "16k"}

// Equalizer manages interactive 10-band EQ navigation and rendering.
type Equalizer struct {
	Selected int // 0..9
}

func NewEqualizer() Equalizer { return Equalizer{} }

func (e *Equalizer) Left() {
	if e.Selected > 0 {
		e.Selected--
	} else {
		e.Selected = 9
	}
}

func (e *Equalizer) Right() {
	e.Selected = (e.Selected + 1) % 10
}

func (e Equalizer) bandColor(th theme.Theme, idx int, bypassed bool) lipgloss.Color {
	if bypassed {
		return th.FgMuted
	}
	switch {
	case idx <= 2:
		return th.Success
	case idx <= 6:
		return th.Accent
	default:
		return th.BorderFocused
	}
}

// Eight vertical steps per character give exactly 24 steps in three rows.
// Use a multiple of three at every size so even a 1 dB change is visible.
func eqLevel(gain, rows int) int {
	return (min(12, max(-12, gain)) + 12) * (rows / 3)
}

// The desktop graph joins adjacent bands with a horizontal tangent at
// each control. Sample that curve between the exact level markers.
func eqCurve(gains config.Gains, cols, rows int) []byte {
	width := len(gains) * cols
	dots := make([]byte, width*rows)
	start := cols / 2
	for i := 0; i < len(gains)-1; i++ {
		left := eqLevel(gains[i], rows)
		right := eqLevel(gains[i+1], rows)
		// Both Bézier control points sit halfway between the faders.
		// Oversample steep transitions to keep adjacent dots connected.
		steps := max(4*cols, left-right, right-left)
		for s := 1; s < steps; s++ {
			t := float64(s) / float64(steps)
			x := int(float64(cols) * (3*t*(1-t) + 2*t*t*t))
			level := float64(left) + float64(right-left)*t*t*(3-2*t)
			y := min(rows*4-1, int(float64(rows*4)-level/2))
			dots[(y/4)*width+start+i*cols+x/2] |= dotBit[x%2][y%4]
		}
	}
	return dots
}

func (e Equalizer) View(th theme.Theme, cfg config.Config, width, height int, focused bool) string {
	if width < 16 || height < 2 {
		return ""
	}
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	muted := lipgloss.NewStyle().Foreground(th.FgMuted)
	bright := lipgloss.NewStyle().Foreground(th.Fg).Bold(true)
	badge := lipgloss.NewStyle().Foreground(th.Success).Bold(true).Render("● ON")
	if cfg.Bypass {
		badge = dim.Render("○ BYPASSED")
	}
	preset := accent.Render(cfg.Equalizer.Name())
	left := " " + accent.Render("⫴ ") + bright.Render("Equalizer") + "  " + badge
	if lipgloss.Width(left+" "+preset) > width {
		left = badge
		if lipgloss.Width(left+" "+preset) > width {
			left = dim.Render("○ OFF")
		}
	}
	right := preset
	if width >= 68 {
		right += "   " + ShortcutStrip(th, width-lipgloss.Width(left+preset)-4,
			[]Hint{{"p/P", "preset"}, {"b", "bypass"}, {"R", "flat"}})
	}
	lines := []string{ansi.Truncate(StatusBar(left, right, width, th), width, "")}

	gains := cfg.Equalizer
	if width < 40 || height < 6 {
		// Pair the low and high bands on short screens. If even that
		// won't fit, keep the selected frequency and level in view.
		cols := min(2, width/16)
		count := len(gains) / cols
		n := min(count, height-1)
		start := min(max(0, e.Selected%count-n/2), count-n)
		for i := start; i < start+n; i++ {
			line := ""
			for col := range cols {
				j := i + col*count
				label := fmt.Sprintf("%4s Hz  %+3d dB", eqFrequencies[j], gains[j])
				if focused && j == e.Selected {
					line += accent.Render("›" + label)
				} else {
					line += dim.Render(" " + label)
				}
			}
			lines = append(lines, line)
		}
		return strings.Join(lines, "\n")
	}

	scaleW := 0
	if width >= 45 {
		scaleW = 5
	}
	colW := min(9, (width-scaleW)/len(gains))
	barH := min(15, (height-3)/3*3)
	plotW := len(gains) * colW
	pad := strings.Repeat(" ", (width-scaleW-plotW)/2)
	curve := eqCurve(gains, colW, barH)
	blocks := [...]string{"", "▁", "▂", "▃", "▄", "▅", "▆", "▇", "█"}
	rail := muted.Render("│")
	var levels, freqs strings.Builder
	levels.WriteString(pad)
	freqs.WriteString(pad)
	if scaleW > 0 {
		levels.WriteString(dim.Render("  dB "))
		freqs.WriteString(dim.Render("  Hz "))
	}
	var tones [len(gains)]lipgloss.Style
	for i, gain := range gains {
		tone := lipgloss.NewStyle().Foreground(e.bandColor(th, i, cfg.Bypass))
		tones[i] = tone
		label, freq := fmt.Sprintf("%+d", gain), eqFrequencies[i]
		if gain == 0 {
			label = "0"
		}
		if focused && i == e.Selected {
			tone = bright.Underline(true)
		}
		levels.WriteString(lipgloss.PlaceHorizontal(colW, lipgloss.Center, tone.Render(label)))
		freqs.WriteString(lipgloss.PlaceHorizontal(colW, lipgloss.Center, tone.Render(freq)))
	}
	lines = append(lines, levels.String())
	for r := range barH {
		var row strings.Builder
		row.WriteString(pad)
		if scaleW > 0 {
			scale := ""
			switch r {
			case 0:
				scale = "+12 "
			case barH / 2:
				scale = "0 "
			case barH - 1:
				scale = "-12 "
			}
			row.WriteString(muted.Render(lipgloss.PlaceHorizontal(scaleW, lipgloss.Right, scale)))
		}
		for i, gain := range gains {
			for x := range colW {
				dots := curve[r*plotW+i*colW+x]
				switch {
				case x == colW/2:
					step := min(8, max(0, eqLevel(gain, barH)-(barH-1-r)*8))
					if step == 0 {
						row.WriteString(rail)
					} else {
						row.WriteString(tones[i].Render(blocks[step]))
					}
				case dots != 0:
					row.WriteString(tones[i].Render(string(0x2800 + rune(dots))))
				default:
					row.WriteByte(' ')
				}
			}
		}
		lines = append(lines, row.String())
	}
	lines = append(lines, freqs.String())
	if height >= len(lines)+2 {
		lines = append(lines, "", " "+ShortcutStrip(th, width-1, []Hint{
			{"←/→", "band"}, {"↑/↓", "±1 dB"}, {"Shift+↑/↓", "±3 dB"}, {"0", "zero band"}, {"Esc", "back"},
		}))
	}
	return strings.Join(lines, "\n")
}
