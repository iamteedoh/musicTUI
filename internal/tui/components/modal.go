package components

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/theme"
)

type ModalKind int

const (
	ModalConfirm ModalKind = iota
	ModalInput
	ModalPicker
)

type ModalAction int

const (
	ActionCreatePlaylist ModalAction = iota
	ActionEditPlaylist
	ActionDeletePlaylist
	ActionAddToPlaylist
	ActionRemoveTrack
	ActionMoveTrack
	ActionConsolidateDuplicates
	ActionDeleteEmptyPlaylists
	ActionRestorePlaylists
	ActionReplaceQueue
	ActionSavePlex
	ActionEditPlexTrack
)

type ModalField struct {
	Label  string
	Value  string
	Cursor int
}

type Modal struct {
	Active bool
	Kind   ModalKind
	Title  string
	Error  string
	// Confirm
	Message string
	// Input fields (2-field legacy API + N-field form API)
	Input1      string
	Input1Label string
	Input2      string
	Input2Label string
	CursorPos1  int
	CursorPos2  int
	FocusField  int // 0-based index into Fields (or 0/1 for Input1/Input2)
	Fields      []ModalField
	// Picker
	PickerItems    []model.Playlist
	PickerSelected int
	// Context
	Action   ModalAction
	TargetID string
	TrackURI string
}

func (m *Modal) ShowConfirm(title, message string, action ModalAction, targetID string) {
	m.Active = true
	m.Kind = ModalConfirm
	m.Title = title
	m.Error = ""
	m.Fields = nil
	m.Message = message
	m.Action = action
	m.TargetID = targetID
}

func (m *Modal) ShowInput(title, label1, val1, label2, val2 string, action ModalAction, targetID string) {
	m.Active = true
	m.Kind = ModalInput
	m.Title = title
	m.Error = ""
	m.Fields = nil
	m.Input1Label = label1
	m.Input1 = val1
	m.CursorPos1 = len(val1)
	m.Input2Label = label2
	m.Input2 = val2
	m.CursorPos2 = len(val2)
	m.FocusField = 0
	m.Action = action
	m.TargetID = targetID
}

func (m *Modal) ShowMultiInput(title string, fields []ModalField, action ModalAction, targetID string) {
	m.Active = true
	m.Kind = ModalInput
	m.Title = title
	m.Error = ""
	m.Message = ""
	m.Input1, m.Input1Label, m.Input2, m.Input2Label = "", "", "", ""
	m.Fields = make([]ModalField, len(fields))
	for i, f := range fields {
		f.Cursor = len(f.Value)
		m.Fields[i] = f
	}
	m.FocusField = 0
	m.Action = action
	m.TargetID = targetID
}

func (m *Modal) ShowPicker(title string, playlists []model.Playlist, trackURI string) {
	m.Active = true
	m.Kind = ModalPicker
	m.Title = title
	m.Error = ""
	m.Fields = nil
	m.PickerItems = playlists
	m.PickerSelected = 0
	m.TrackURI = trackURI
	m.Action = ActionAddToPlaylist
}

func (m *Modal) Close() {
	m.Active = false
	m.Error = ""
	m.Message = ""
	m.Input1 = ""
	m.Input2 = ""
	m.Fields = nil
	m.PickerItems = nil
}

func (m *Modal) activeFieldPtr() (*string, *int) {
	if len(m.Fields) > 0 {
		if m.FocusField < 0 || m.FocusField >= len(m.Fields) {
			m.FocusField = 0
		}
		return &m.Fields[m.FocusField].Value, &m.Fields[m.FocusField].Cursor
	}
	if m.FocusField == 0 {
		return &m.Input1, &m.CursorPos1
	}
	return &m.Input2, &m.CursorPos2
}

func (m *Modal) InputChar(r rune) {
	m.Error = ""
	val, pos := m.activeFieldPtr()
	if *pos > len(*val) {
		*pos = len(*val)
	}
	before := (*val)[:*pos]
	after := (*val)[*pos:]
	*val = before + string(r) + after
	*pos += len(string(r))
}

func (m *Modal) Backspace() {
	m.Error = ""
	val, pos := m.activeFieldPtr()
	if *pos > len(*val) {
		*pos = len(*val)
	}
	if *pos > 0 {
		runes := []rune(*val)
		runePos := len([]rune((*val)[:*pos]))
		if runePos > 0 {
			newRunes := append(runes[:runePos-1], runes[runePos:]...)
			*val = string(newRunes)
			*pos = len(string(newRunes[:runePos-1]))
		}
	}
}

func (m *Modal) ClearField() {
	m.Error = ""
	val, pos := m.activeFieldPtr()
	*val = ""
	*pos = 0
}

func (m *Modal) MoveCursor(delta int) {
	val, pos := m.activeFieldPtr()
	if *pos > len(*val) {
		*pos = len(*val)
	}
	runes := []rune(*val)
	runePos := len([]rune((*val)[:*pos])) + delta
	if runePos < 0 {
		runePos = 0
	}
	if runePos > len(runes) {
		runePos = len(runes)
	}
	*pos = len(string(runes[:runePos]))
}

func (m *Modal) TabField() {
	m.StepField(1)
}

func (m *Modal) StepField(delta int) {
	if len(m.Fields) > 0 {
		n := len(m.Fields)
		m.FocusField = (m.FocusField + delta%n + n) % n
		return
	}
	if m.Input2Label == "" {
		return
	}
	if m.FocusField == 0 {
		m.FocusField = 1
	} else {
		m.FocusField = 0
	}
}

func (m *Modal) Up() {
	if m.PickerSelected > 0 {
		m.PickerSelected--
	}
}

func (m *Modal) Down() {
	if m.PickerSelected < len(m.PickerItems)-1 {
		m.PickerSelected++
	}
}

// View renders the modal content inside a bordered box.
func (m Modal) View(th theme.Theme, width, height int) string {
	boxW := 56
	if boxW > width-4 {
		boxW = width - 4
	}
	innerW := boxW - 4 // account for border + padding

	var content string
	switch m.Kind {
	case ModalConfirm:
		content = m.viewConfirm(th, innerW)
	case ModalInput:
		content = m.viewInput(th, innerW, height)
	case ModalPicker:
		content = m.viewPicker(th, innerW, height/2)
	}

	box := lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(th.Accent).
		Background(th.Surface).
		Foreground(th.Fg).
		Padding(0, 1).
		Width(boxW).
		Render(content)

	return box
}

// Overlay places the modal box centered on top of the base screen output.
func Overlay(base, modal string, screenW, screenH int) string {
	baseLines := strings.Split(base, "\n")
	modalLines := strings.Split(modal, "\n")

	modalH := len(modalLines)
	modalW := lipgloss.Width(modal)

	startY := (screenH - modalH) / 2
	startX := (screenW - modalW) / 2
	if startY < 0 {
		startY = 0
	}
	if startX < 0 {
		startX = 0
	}

	// Pad base to fill screen height
	for len(baseLines) < screenH {
		baseLines = append(baseLines, "")
	}

	for i, mLine := range modalLines {
		y := startY + i
		if y >= len(baseLines) {
			break
		}
		baseRunes := []rune(stripAnsi(baseLines[y]))
		// Build: left padding from base + modal line + right padding from base
		left := ""
		if startX > 0 && startX <= len(baseRunes) {
			// Re-render the left portion from the original line
			left = padRight("", startX)
		} else {
			left = padRight("", startX)
		}
		baseLines[y] = left + mLine
	}
	return strings.Join(baseLines[:screenH], "\n")
}

// stripAnsi removes ANSI escape sequences for measuring rune length.
func stripAnsi(s string) string {
	var out []rune
	inEsc := false
	for _, r := range s {
		if r == '\033' {
			inEsc = true
			continue
		}
		if inEsc {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				inEsc = false
			}
			continue
		}
		out = append(out, r)
	}
	return string(out)
}

func padRight(s string, w int) string {
	n := len([]rune(s))
	if n >= w {
		return s
	}
	return s + strings.Repeat(" ", w-n)
}

func (m Modal) viewConfirm(th theme.Theme, width int) string {
	var b strings.Builder

	title := lipgloss.NewStyle().Foreground(th.Accent).Bold(true).Render(m.Title)
	b.WriteString(title + "\n")
	b.WriteString(lipgloss.NewStyle().Foreground(th.Border).Render(strings.Repeat("─", width)) + "\n")
	b.WriteString("\n")

	// Word-wrap each paragraph to the inner width so long sentences break on
	// spaces, not mid-word. Blank lines from the caller are kept as paragraph
	// separators. Background matches the box so wrap-padding has no seam.
	msgStyle := lipgloss.NewStyle().Foreground(th.Fg).Background(th.Surface).Width(width)
	for _, line := range strings.Split(m.Message, "\n") {
		if line == "" {
			b.WriteString("\n")
			continue
		}
		b.WriteString(msgStyle.Render(line) + "\n")
	}
	b.WriteString("\n")

	// Key hints, centered under the message. Same segment format used
	// elsewhere in the app.
	hint := lipgloss.NewStyle().Foreground(th.FgMuted).Italic(true)
	key := func(s string) string {
		return lipgloss.NewStyle().Foreground(th.Accent).Bold(true).Render(s)
	}
	legend := key("y") + hint.Render(": yes  ·  ") +
		key("n") + hint.Render(": no  ·  ") +
		key("Esc") + hint.Render(": cancel")
	b.WriteString(lipgloss.NewStyle().
		Background(th.Surface).
		Width(width).
		Align(lipgloss.Center).
		Render(legend))

	return b.String()
}

func (m Modal) viewInput(th theme.Theme, width, height int) string {
	var b strings.Builder

	title := lipgloss.NewStyle().Foreground(th.Accent).Bold(true).Render(truncate(m.Title, width))
	b.WriteString(title + "\n")
	b.WriteString(lipgloss.NewStyle().Foreground(th.Border).Render(strings.Repeat("─", width)) + "\n")
	if m.Error != "" {
		b.WriteString(lipgloss.NewStyle().Foreground(th.Error).Width(width).Render(m.Error) + "\n")
	}

	if len(m.Fields) > 0 {
		m.renderForm(&b, th, width, height)
		return b.String()
	}

	b.WriteString("\n")

	m.renderField(&b, th, m.Input1Label, m.Input1, m.CursorPos1, m.FocusField == 0, width)
	b.WriteString("\n")

	if m.Input2Label != "" {
		m.renderField(&b, th, m.Input2Label, m.Input2, m.CursorPos2, m.FocusField == 1, width)
		b.WriteString("\n")
	}

	hint := lipgloss.NewStyle().Foreground(th.FgMuted).Italic(true)
	if m.Input2Label == "" {
		b.WriteString(hint.Render("Enter  Save    Esc  Cancel"))
	} else {
		b.WriteString(hint.Render("Enter  Save   Tab  Switch   Esc  Cancel"))
	}

	return b.String()
}

// Keep the six track fields visible at 80x24. On shorter terminals scroll
// the fields around the cursor, leaving the save and cancel keys in place.
func (m Modal) renderForm(b *strings.Builder, th theme.Theme, width, height int) {
	available := height - strings.Count(b.String(), "\n") - 3 // border and key legend
	if m.Message != "" {
		available--
	}
	n := len(m.Fields)
	if available < n*2 {
		n = max(1, (available-2)/2) // reserve two scroll cues
	}
	start := min(max(0, m.FocusField-n/2), len(m.Fields)-n)
	muted := lipgloss.NewStyle().Foreground(th.FgMuted)
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	if start > 0 {
		b.WriteString(muted.Render("↑ More fields") + "\n")
	}
	for i := start; i < start+n; i++ {
		if available >= 3*n+1 {
			b.WriteByte('\n')
		}
		field := m.Fields[i]
		label := muted
		input := lipgloss.NewStyle().Foreground(th.Fg).Background(th.Bg).Width(width).Padding(0, 1)
		text := truncate(field.Value, width-2)
		if i == m.FocusField {
			label = accent
			input = input.Background(th.SurfaceBright)
			pos := min(max(0, field.Cursor), len(field.Value))
			before, after := field.Value[:pos], field.Value[pos:]
			if cells := lipgloss.Width(before); cells > width-4 {
				before = "…" + ansi.Cut(before, cells-width+5, cells)
			}
			text = before + accent.Render("▏") + truncate(after, width-lipgloss.Width(before)-3)
		} else if text == "" {
			text = muted.Render("—")
		}
		b.WriteString(label.Render(truncate(field.Label, width)) + "\n")
		b.WriteString(input.Render(text) + "\n")
	}
	if start+n < len(m.Fields) {
		b.WriteString(muted.Render("↓ More fields") + "\n")
	}
	if available > len(m.Fields)*2 {
		b.WriteByte('\n')
	}
	if m.Message != "" {
		b.WriteString(lipgloss.NewStyle().Foreground(th.FgDim).Render(truncate(m.Message, width)) + "\n")
	}
	keys := "Tab/↑↓ Move   Ctrl+U Clear   Enter Save   Esc Cancel"
	if lipgloss.Width(keys) > width {
		keys = "Tab Next  Enter Save  Esc Back"
	}
	b.WriteString(muted.Render(truncate(keys, width)))
}

func (m Modal) renderField(b *strings.Builder, th theme.Theme, label, value string, cursorPos int, focused bool, width int) {
	labelStyle := lipgloss.NewStyle().Foreground(th.FgMuted)
	b.WriteString(labelStyle.Render(label) + "\n")

	fieldW := width - 2
	if fieldW < 10 {
		fieldW = 10
	}

	var display string
	if focused {
		before := value[:cursorPos]
		after := value[cursorPos:]
		cursor := lipgloss.NewStyle().Background(th.Accent).Render(" ")
		display = before + cursor + after
	} else {
		if value == "" {
			display = lipgloss.NewStyle().Foreground(th.FgMuted).Italic(true).Render("(empty)")
		} else {
			display = value
		}
	}

	borderColor := th.Border
	if focused {
		borderColor = th.Accent
	}
	fieldStyle := lipgloss.NewStyle().
		Foreground(th.Fg).
		Border(lipgloss.RoundedBorder()).
		BorderForeground(borderColor).
		Width(fieldW).
		Padding(0, 1)
	b.WriteString(fieldStyle.Render(display) + "\n")
}

func (m Modal) viewPicker(th theme.Theme, width, maxRows int) string {
	var b strings.Builder

	title := lipgloss.NewStyle().Foreground(th.Accent).Bold(true).Render(m.Title)
	b.WriteString(title + "\n")
	b.WriteString(lipgloss.NewStyle().Foreground(th.Border).Render(strings.Repeat("─", width)) + "\n")

	if len(m.PickerItems) == 0 {
		b.WriteString("\n" + lipgloss.NewStyle().Foreground(th.FgMuted).Italic(true).Render("No playlists available") + "\n")
		return b.String()
	}

	visibleRows := maxRows
	if visibleRows < 3 {
		visibleRows = 3
	}
	if visibleRows > len(m.PickerItems) {
		visibleRows = len(m.PickerItems)
	}
	startIdx := PageStart(m.PickerSelected, visibleRows)
	endIdx := startIdx + visibleRows
	if endIdx > len(m.PickerItems) {
		endIdx = len(m.PickerItems)
	}

	for i := startIdx; i < endIdx; i++ {
		pl := m.PickerItems[i]
		name := truncate(pl.Name, width-4)
		if i == m.PickerSelected {
			indicator := lipgloss.NewStyle().Foreground(th.Accent).Render("▸ ")
			nameStr := lipgloss.NewStyle().Foreground(th.Accent).Bold(true).Render(name)
			b.WriteString(indicator + nameStr + "\n")
		} else {
			nameStr := lipgloss.NewStyle().Foreground(th.Fg).Render(name)
			b.WriteString("  " + nameStr + "\n")
		}
	}

	if len(m.PickerItems) > visibleRows {
		// Keep the centered picker in place on a short final page.
		b.WriteString(strings.Repeat("\n", visibleRows-(endIdx-startIdx)))
		pos := fmt.Sprintf("%d / %d", m.PickerSelected+1, len(m.PickerItems))
		b.WriteString(lipgloss.NewStyle().Foreground(th.FgMuted).Italic(true).Render(pos) + "\n")
	}

	b.WriteString(lipgloss.NewStyle().Foreground(th.FgMuted).Italic(true).Render("Enter:select  Esc:cancel"))

	return b.String()
}
