// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI theme picker
// ## Date Created: 2026-12-13
// ## Description: Live-preview theme picker with color swatches matching musicGUI's theme menu.

package components

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamteedoh/musicTUI/internal/theme"
)

// ThemePicker is a live-preview modal overlay for choosing any theme (Ctrl+T).
type ThemePicker struct {
	Active   bool
	Selected int
	Original string // restored on Esc
	Options  []string
}

func NewThemePicker() ThemePicker { return ThemePicker{} }

func (p *ThemePicker) Open(current string) {
	p.Options = theme.Options()
	p.Original = current
	if p.Original == "" {
		p.Original = theme.Auto
	}
	p.Selected = 0
	for i, opt := range p.Options {
		if opt == p.Original {
			p.Selected = i
			break
		}
	}
	p.Active = true
}

func (p *ThemePicker) Close() { p.Active = false }

func (p *ThemePicker) Up() {
	if len(p.Options) == 0 {
		return
	}
	p.Selected = (p.Selected - 1 + len(p.Options)) % len(p.Options)
}

func (p *ThemePicker) Down() {
	if len(p.Options) == 0 {
		return
	}
	p.Selected = (p.Selected + 1) % len(p.Options)
}

func (p ThemePicker) CurrentKey() string {
	if p.Selected >= 0 && p.Selected < len(p.Options) {
		return p.Options[p.Selected]
	}
	return theme.Auto
}

func renderThemeSwatches(key string) string {
	var cols [5]string
	switch key {
	case theme.Auto:
		cols = [5]string{"#28FFD5", "#20DFFF", "#4E94FF", "#9164FF", "#F06CFB"}
	case theme.Terminal:
		cols = [5]string{"2", "6", "4", "5", "1"}
	default:
		cols = theme.FromName(key).VisualizerPalette()
	}
	var b strings.Builder
	for _, hex := range cols {
		b.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(hex)).Render("██"))
	}
	return b.String()
}

func (p ThemePicker) View(th theme.Theme, termBg string, width, height int) string {
	modalW := min(54, max(36, width-6))
	maxRows := max(5, min(len(p.Options), height-8))
	start := PageStart(p.Selected, maxRows)

	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	muted := lipgloss.NewStyle().Foreground(th.FgMuted)

	var lines []string
	lines = append(lines, accent.Render("◆  Choose Theme")+"   "+dim.Render(fmt.Sprintf("%d / %d", p.Selected+1, len(p.Options))))
	lines = append(lines, muted.Render(strings.Repeat("─", modalW-4)))

	innerW := modalW - 4
	for i := start; i < min(len(p.Options), start+maxRows); i++ {
		key := p.Options[i]
		name := "Auto (" + theme.Resolve(theme.Auto, termBg).Name + ")"
		tier := "auto"
		switch key {
		case theme.Auto:
		case theme.Terminal:
			name = "Terminal (Omarchy / ANSI)"
			tier = "native"
		default:
			t := theme.FromName(key)
			name = t.Name
			tier = string(t.Tier)
		}
		swatches := renderThemeSwatches(key)
		marker := "  "
		if i == p.Selected {
			marker = "› "
		}
		labelW := max(10, innerW-19)
		left := marker + ansi.Truncate(name, labelW, "…")
		leftPad := strings.Repeat(" ", max(1, labelW+2-lipgloss.Width(left)))
		tierTag := fmt.Sprintf("%-6s", tier)
		if i == p.Selected {
			c := th.Controls()
			row := lipgloss.NewStyle().Foreground(c.RowFg).Background(c.RowBg).Bold(true).Render(left+leftPad) +
				swatches + " " +
				lipgloss.NewStyle().Foreground(c.RowDetail).Background(c.RowBg).Render(tierTag)
			lines = append(lines, row)
		} else {
			row := lipgloss.NewStyle().Foreground(th.Fg).Render(left+leftPad) +
				swatches + " " + muted.Render(tierTag)
			lines = append(lines, row)
		}
	}
	lines = append(lines, "", dim.Render("↑↓ Preview live   Enter Save   Esc Cancel"))

	box := lipgloss.NewStyle().
		Width(modalW).
		Padding(1, 2).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(th.BorderFocused).
		Background(th.Surface).
		Render(strings.Join(lines, "\n"))
	return box
}
