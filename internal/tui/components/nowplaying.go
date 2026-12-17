// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI transport
// ## Date Created: 2026-12-12
// ## Description: Render an adaptive track header and keyboard strip.

package components

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/iamteedoh/musicTUI/internal/theme"
	"github.com/muesli/termenv"
)

// PlayheadSteps is the number of distinct positions within one column.
const PlayheadSteps = 256

// Monochrome controls use shape and text to show selection without color.
func Monochrome() bool { return lipgloss.ColorProfile() == termenv.Ascii }

// PlaybackBar is the text-only slider. A fractional block at each end of
// the thumb meets a solid rail of the same color on that side. No reverse
// video, background gaps or changing shades as the track advances.
func PlaybackBar(th theme.Theme, width, position, cellWidth int) string {
	if width <= 0 {
		return ""
	}
	position = min(max(0, position), (width-1)*PlayheadSteps)
	steps := 8
	if cellWidth > 0 {
		steps = min(steps, cellWidth)
	}
	tick := (position*steps + PlayheadSteps/2) / PlayheadSteps
	col, part := tick/steps, tick%steps
	if Monochrome() {
		col = (position + PlayheadSteps/2) / PlayheadSteps
		return strings.Repeat("━", col) + "●" + strings.Repeat("─", width-col-1)
	}
	thumb := th.Fg
	if thumb == "" {
		thumb = "7" // terminal-native default foreground has no background code
	}
	played := lipgloss.NewStyle().Foreground(th.ProgressBar)
	// Some themes use the same accent for borders and played audio.
	rest := lipgloss.NewStyle().Foreground(th.FgMuted)
	head := lipgloss.NewStyle().Foreground(thumb)
	var bar strings.Builder
	if col > 0 {
		bar.WriteString(played.Render(strings.Repeat("█", col)))
	}
	next := col + 1
	if part == 0 {
		bar.WriteString(head.Render("█"))
	} else {
		blocks := [...]string{"", "▏", "▎", "▍", "▌", "▋", "▊", "▉"}
		glyph := blocks[(part*8+steps/2)/steps]
		bar.WriteString(played.Background(thumb).Render(glyph))
		bar.WriteString(head.Background(th.FgMuted).Render(glyph))
		next++
	}
	if next < width {
		bar.WriteString(rest.Render(strings.Repeat("█", width-next)))
	}
	return bar.String()
}

// ShortcutStrip drops whole key/label pairs on small terminals. A clipped
// shortcut can suggest the wrong operation, especially for shifted keys.
// Keep the terminal background visible between and underneath the keys.
func ShortcutStrip(th theme.Theme, width int, hints []Hint) string {
	colors := th.Controls()
	k := lipgloss.NewStyle().Foreground(colors.KeyFg).Bold(true)
	label := lipgloss.NewStyle().Foreground(colors.Label)
	pairs := make([]string, 0, len(hints))
	used := 0
	for _, hint := range hints {
		n := lipgloss.Width(hint.Key) + 1 + lipgloss.Width(hint.Desc)
		if used+n+2*len(pairs) > width {
			break
		}
		pairs = append(pairs, k.Render(hint.Key)+" "+label.Render(hint.Desc))
		used += n
	}
	// Spend spare cells cleanly between actions without stretching too wide.
	gap := min(3, max(2, (width-used)/max(1, len(pairs)-1)))
	return strings.Join(pairs, strings.Repeat(" ", gap))
}

func TrackHints(th theme.Theme, width int) string {
	return ShortcutStrip(th, width-2, []Hint{{"Enter", "play"}, {"Z", "shuffle"}, {"a", "queue"}, {"N", "next"}, {"S", "save"}, {"A", "queue list"}, {"L", "play list"}})
}

func PlexTrackHints(th theme.Theme, width int) string {
	return ShortcutStrip(th, width-2, []Hint{{"Enter", "play"}, {"Z", "shuffle"}, {"e", "edit"}, {"a", "queue"}, {"N", "next"}, {"S", "save"}, {"A", "queue list"}, {"L", "play list"}})
}
