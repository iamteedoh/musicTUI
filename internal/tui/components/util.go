package components

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// PageStart keeps rows stationary while the highlight travels through a
// screenful. Derive the page from the cursor so resizing and restoring a
// selection do not need a separate scroll position.
func PageStart(selected, rows int) int {
	rows = max(1, rows)
	return max(0, selected) / rows * rows
}

func truncate(s string, maxLen int) string {
	if maxLen <= 0 {
		return ""
	}
	return ansi.Truncate(s, maxLen, "…")
}

func centerLn(text string, width int) string {
	w := lipgloss.Width(text)
	pad := (width - w) / 2
	if pad < 0 {
		pad = 0
	}
	return strings.Repeat(" ", pad) + text
}

func cText(msg string, w, h int) string {
	mw := lipgloss.Width(msg)
	pad := (w - mw) / 2
	if pad < 0 {
		pad = 0
	}
	return strings.Repeat("\n", h/2) + strings.Repeat(" ", pad) + msg
}
