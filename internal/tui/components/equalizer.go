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

// View renders the interactive 10-band equalizer in either compact (inline workspace)
// or tall (dedicated view) height, matching musicGUI's #eq section.
func (e Equalizer) View(th theme.Theme, cfg config.Config, width, height int, focused bool) string {
	if width < 36 || height < 5 {
		return ""
	}
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	muted := lipgloss.NewStyle().Foreground(th.FgMuted)
	titleStyle := lipgloss.NewStyle().Foreground(th.Fg).Bold(true)

	stateBadge := lipgloss.NewStyle().Foreground(th.Success).Bold(true).Render("● ON")
	if cfg.Bypass {
		stateBadge = muted.Render("○ BYPASSED")
	}
	presetName := cfg.Equalizer.Name()
	presetChip := lipgloss.NewStyle().Foreground(th.Accent).Background(th.SurfaceBright).Bold(true).Render(" " + presetName + " ")

	headLeft := " " + accent.Render("⫴ ") + titleStyle.Render("Equalizer") + "  " + stateBadge
	headRight := presetChip + "  " + dim.Render("b Bypass  p Preset  R Flat")
	if width < 68 {
		headRight = presetChip
	}
	header := StatusBar(headLeft, headRight, width, th)

	// Determine vertical bar height (odd count >= 3 so 0 dB center line is clean)
	barH := min(9, max(3, height-4))
	if barH%2 == 0 && barH > 3 {
		barH--
	}
	midRow := barH / 2

	// Column width per band (with 5-col scale gutter on left)
	scaleW := 5
	colW := max(3, min(7, (width-scaleW-2)/10))
	leftPad := max(0, (width-scaleW-colW*10)/2)
	padStr := strings.Repeat(" ", leftPad)

	lines := []string{header}

	// dB value readout row above faders when height allows
	if height >= barH+4 {
		var dbRow strings.Builder
		dbRow.WriteString(padStr + strings.Repeat(" ", scaleW))
		for i, g := range cfg.Equalizer {
			label := fmt.Sprintf("%+d", g)
			if g == 0 {
				label = "0"
			}
			st := muted
			if focused && i == e.Selected {
				st = accent
			} else if !cfg.Bypass && g != 0 {
				st = lipgloss.NewStyle().Foreground(e.bandColor(th, i, false))
			}
			dbRow.WriteString(lipgloss.PlaceHorizontal(colW, lipgloss.Center, st.Render(label)))
		}
		lines = append(lines, dbRow.String())
	}

	// Render vertical fader rows (+12 at row 0, 0 dB at midRow, -12 at barH-1)
	for r := range barH {
		scale := "     "
		switch r {
		case 0:
			scale = " +12 "
		case midRow:
			scale = " 0dB "
		case barH - 1:
			scale = " -12 "
		}
		var row strings.Builder
		row.WriteString(padStr + muted.Render(scale))
		// Map row index to gain threshold in [-12, +12]
		rowGain := 12.0 - 24.0*float64(r)/float64(max(1, barH-1))
		stepHalf := 12.0 / float64(max(1, barH-1))

		for i, g := range cfg.Equalizer {
			gf := float64(g)
			col := e.bandColor(th, i, cfg.Bypass)
			isSel := focused && i == e.Selected
			glyph := "│"
			st := muted
			// Knob sits on the row closest to gf
			isKnob := gf >= rowGain-stepHalf && gf <= rowGain+stepHalf
			if isKnob {
				if isSel {
					glyph = "◉"
					st = lipgloss.NewStyle().Foreground(th.Fg).Background(col).Bold(true)
				} else {
					glyph = "●"
					st = lipgloss.NewStyle().Foreground(col).Bold(true)
				}
			} else if (gf > 0 && rowGain > 0 && rowGain < gf) || (gf < 0 && rowGain < 0 && rowGain > gf) {
				glyph = "┃"
				st = lipgloss.NewStyle().Foreground(col)
			} else if r == midRow {
				glyph = "┼"
				st = muted
			}
			cell := lipgloss.PlaceHorizontal(colW, lipgloss.Center, st.Render(glyph))
			row.WriteString(cell)
		}
		lines = append(lines, ansi.Truncate(row.String(), width, ""))
	}

	// Frequency labels row
	var freqRow strings.Builder
	freqRow.WriteString(padStr + strings.Repeat(" ", scaleW))
	for i, f := range eqFrequencies {
		st := dim
		if focused && i == e.Selected {
			st = lipgloss.NewStyle().Foreground(th.Bg).Background(th.Accent).Bold(true)
		}
		freqRow.WriteString(lipgloss.PlaceHorizontal(colW, lipgloss.Center, st.Render(f)))
	}
	lines = append(lines, freqRow.String())

	// Bottom hints if room
	if height > len(lines)+1 {
		hint := " ←/→ Band   ↑/↓ ±1 dB   Shift+↑/↓ ±3 dB   0 Zero band   p/P Preset   b Bypass   R Flat   Esc Back"
		lines = append(lines, "", dim.Render(ansi.Truncate(hint, width-1, "…")))
	}
	return strings.Join(lines, "\n")
}
