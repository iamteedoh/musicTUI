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
)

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
