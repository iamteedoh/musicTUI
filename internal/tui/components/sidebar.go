package components

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/theme"
)

type Sidebar struct {
	Items    []model.SidebarItem
	Selected int
}

func NewSidebar() Sidebar {
	return Sidebar{
		Items:    model.VisibleSidebarItems(nil),
		Selected: 0,
	}
}

// SetHiddenSources updates visible sidebar entries while preserving the active view.
func (s *Sidebar) SetHiddenSources(hidden []string) {
	cur := model.ViewHome
	if s.Selected >= 0 && s.Selected < len(s.Items) {
		cur = s.Items[s.Selected].View
	}
	s.Items = model.VisibleSidebarItems(hidden)
	s.SelectView(cur)
}

func (s *Sidebar) SelectView(v model.View) {
	for i, it := range s.Items {
		if it.View == v {
			s.Selected = i
			return
		}
	}
	if s.Selected >= len(s.Items) {
		s.Selected = max(0, len(s.Items)-1)
	}
}

func (s *Sidebar) Up() {
	if len(s.Items) == 0 {
		return
	}
	if s.Selected > 0 {
		s.Selected--
	} else {
		s.Selected = len(s.Items) - 1
	}
}

func (s *Sidebar) Down() {
	if len(s.Items) == 0 {
		return
	}
	if s.Selected < len(s.Items)-1 {
		s.Selected++
	} else {
		s.Selected = 0
	}
}

func (s *Sidebar) CurrentView() model.View {
	if s.Selected >= 0 && s.Selected < len(s.Items) {
		return s.Items[s.Selected].View
	}
	return model.ViewHome
}

// SidebarRow maps a rendered row index inside the sidebar panel to a SidebarItem index (-1 for headers/spacers).
type SidebarRow struct {
	ItemIdx int
	Text    string
}

// BuildRows lays out grouped musicGUI-style navigation rows for both rendering and mouse click hit-testing.
func (s Sidebar) BuildRows(th theme.Theme, activeView model.View, focused bool, width, height int) []SidebarRow {
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	muted := lipgloss.NewStyle().Foreground(th.FgMuted).Bold(true)
	ctrl := th.Controls()

	var mainRows []SidebarRow
	var bottomRows []SidebarRow
	lastSec := ""

	renderItem := func(idx int, it model.SidebarItem) string {
		isActive := it.View == activeView
		isSel := focused && idx == s.Selected
		label := ansi.Truncate(it.Icon+it.Name, max(4, width-4), "…")
		pad := strings.Repeat(" ", max(0, width-3-lipgloss.Width(label)))
		switch {
		case isSel:
			return accent.Render("▌") + lipgloss.NewStyle().Foreground(ctrl.RowFg).Background(ctrl.RowBg).Bold(true).Render(" "+label+pad+" ")
		case isActive:
			// Unfocused active view: sleek accent bar + bold text without a solid fill,
			// so focus state is unmistakable at a glance.
			bar := lipgloss.NewStyle().Foreground(th.Accent).Bold(true).Render("▌")
			txt := lipgloss.NewStyle().Foreground(th.Accent).Bold(true).Render(" " + label + pad + " ")
			return bar + txt
		default:
			icon := lipgloss.NewStyle().Foreground(th.AccentDim).Render(it.Icon)
			return "  " + icon + dim.Render(strings.TrimPrefix(label, it.Icon)+pad+" ")
		}
	}

	for i, it := range s.Items {
		if it.Section == "Bottom" {
			bottomRows = append(bottomRows, SidebarRow{ItemIdx: i, Text: renderItem(i, it)})
			continue
		}
		if it.Section != lastSec {
			if lastSec != "" && height >= 26 {
				mainRows = append(mainRows, SidebarRow{ItemIdx: -1, Text: ""})
			}
			secStyle := muted
			if focused {
				secStyle = accent
			}
			section := strings.ToUpper(it.Section)
			rule := lipgloss.NewStyle().Foreground(th.Border).Render(strings.Repeat("─", max(0, width-len(section)-4)))
			mainRows = append(mainRows, SidebarRow{ItemIdx: -1, Text: " " + secStyle.Render(section) + "  " + rule})
			lastSec = it.Section
		}
		mainRows = append(mainRows, SidebarRow{ItemIdx: i, Text: renderItem(i, it)})
	}

	// Place Bottom section (Settings, Shortcuts) cleanly below Streaming with a subtle divider.
	if len(bottomRows) > 0 {
		div := lipgloss.NewStyle().Foreground(th.Border).Render(strings.Repeat("─", max(2, width-2)))
		mainRows = append(mainRows, SidebarRow{ItemIdx: -1, Text: " " + div})
		mainRows = append(mainRows, bottomRows...)
	}

	// Scroll mainRows only when taller than available height so tall terminals keep clean breathing room below.
	selRow := 0
	for r, sr := range mainRows {
		if sr.ItemIdx == s.Selected {
			selRow = r
			break
		}
	}
	start := 0
	if len(mainRows) > height {
		start = max(0, min(selRow-height/2, len(mainRows)-height))
	}
	end := min(len(mainRows), start+height)

	out := make([]SidebarRow, 0, height)
	out = append(out, mainRows[start:end]...)
	for len(out) < height {
		out = append(out, SidebarRow{ItemIdx: -1, Text: ""})
	}
	return out
}

// View renders the full left sidebar column matching musicGUI's <nav>.
func (s Sidebar) View(th theme.Theme, activeView model.View, focused bool, width, height int) string {
	rows := s.BuildRows(th, activeView, focused, width, height)
	lines := make([]string, height)
	for i := range height {
		if i < len(rows) {
			lines[i] = rows[i].Text
		}
	}
	return strings.Join(lines, "\n")
}
