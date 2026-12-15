package components

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/theme"
)

type searchPage struct {
	results       model.SearchResults
	title         string
	selected      int
	total, offset uint32
}

type Search struct {
	Query          string
	CursorPos      int
	Results        *model.SearchResults
	SelectedResult int
	Loading        bool
	Error          string
	ResultsFocused bool

	// Navigation history for drill-down (artist → albums → tracks)
	history     []searchPage
	StatusTitle string // current breadcrumb title (e.g., "Albums by Queen")

	// Pagination
	Total  uint32 // total results available on server
	Offset uint32 // how many we've loaded so far
}

func NewSearch() Search {
	return Search{}
}

func (s *Search) InputChar(c rune) {
	before := s.Query[:s.CursorPos]
	after := s.Query[s.CursorPos:]
	s.Query = before + string(c) + after
	s.CursorPos += len(string(c))
}

func (s *Search) Backspace() {
	if s.CursorPos > 0 && len(s.Query) > 0 {
		runes := []rune(s.Query)
		runePos := len([]rune(s.Query[:s.CursorPos]))
		if runePos > 0 {
			newRunes := append(runes[:runePos-1], runes[runePos:]...)
			s.Query = string(newRunes)
			s.CursorPos = len(string(newRunes[:runePos-1]))
		}
	}
}

func (s *Search) Clear() {
	s.history = nil
	s.StatusTitle = ""
	s.Query = ""
	s.CursorPos = 0
	s.Results = nil
	s.SelectedResult = 0
	s.Loading = false
	s.Error = ""
	s.ResultsFocused = false
}

func (s *Search) Submit() bool {
	if strings.TrimSpace(s.Query) != "" {
		s.history = nil
		s.StatusTitle = ""
		s.Loading = true
		s.Error = ""
		s.SelectedResult = 0
		s.ResultsFocused = false
		return true
	}
	return false
}

func (s *Search) SetResults(results model.SearchResults) {
	s.Results = &results
	if results.NextOffset > 0 {
		s.Offset = uint32(results.NextOffset)
	} else {
		s.Offset = uint32(len(results.Tracks))
	}
	s.Loading = false
	s.Error = ""
	s.SelectedResult = 0
	s.ResultsFocused = true
}

// AppendResults adds more results from a pagination fetch.
func (s *Search) AppendResults(results model.SearchResults, total, offset uint32) {
	if s.Results == nil {
		s.SetResults(results)
	} else {
		s.Results.Tracks = append(s.Results.Tracks, results.Tracks...)
		s.Results.Albums = append(s.Results.Albums, results.Albums...)
		s.Results.Artists = append(s.Results.Artists, results.Artists...)
		s.Results.Playlists = append(s.Results.Playlists, results.Playlists...)
		if results.NextOffset > 0 {
			s.Results.NextOffset = results.NextOffset
		}
	}
	s.Total = total
	if results.NextOffset > 0 {
		s.Offset = uint32(results.NextOffset)
	} else {
		s.Offset = offset + uint32(len(results.Tracks))
	}
	s.Loading = false
}

// NeedsMore returns true if the user is near the bottom of results and more are available.
func (s *Search) NeedsMore() bool {
	if s.Loading || s.Results == nil {
		return false
	}
	total := s.TotalItems()
	return s.SelectedResult >= total-3 && s.Offset < s.Total
}

// NextOffset returns the upstream per-type cursor for the next page fetch.
func (s *Search) NextOffset() int {
	if s.Offset > 0 {
		return int(s.Offset)
	}
	if s.Results != nil {
		return len(s.Results.Tracks)
	}
	return 0
}

// PushResults saves current results to history stack before showing new results.
func (s *Search) PushResults(newResults model.SearchResults, title string) {
	if s.Results != nil {
		s.history = append(s.history, searchPage{*s.Results, s.StatusTitle, s.SelectedResult, s.Total, s.Offset})
	}
	s.StatusTitle = title
	s.SetResults(newResults)
	s.Total = uint32(s.TotalItems())
	s.Offset = s.Total
}

// PopResults restores the previous results from the history stack.
// Returns false if the stack is empty.
func (s *Search) PopResults() bool {
	if len(s.history) == 0 {
		return false
	}
	last := len(s.history) - 1
	page := s.history[last]
	s.Results = &page.results
	s.StatusTitle = page.title
	s.SelectedResult = page.selected
	s.Total, s.Offset = page.total, page.offset
	s.history = s.history[:last]
	s.ResultsFocused = true
	return true
}

func (s *Search) SetError(err string) {
	s.Loading = false
	s.Error = err
}

func (s *Search) TotalItems() int {
	if s.Results == nil {
		return 0
	}
	return len(s.Results.Tracks) + len(s.Results.Artists) + len(s.Results.Albums) + len(s.Results.Playlists)
}

func (s *Search) Up() {
	if s.SelectedResult > 0 {
		s.SelectedResult--
	}
}
func (s *Search) Down() {
	total := s.TotalItems()
	if total > 0 && s.SelectedResult < total-1 {
		s.SelectedResult++
	}
}

func (s *Search) SelectedItem() (kind string, item interface{}) {
	return s.itemAt(s.SelectedResult)
}

// TrackIndex converts the mixed result cursor to an index in the play queue.
func (s Search) TrackIndex() int {
	if s.Results != nil && (s.Results.PrimaryType == "artist" || s.Results.PrimaryType == "album") {
		return s.SelectedResult - len(s.Results.Artists) - len(s.Results.Albums)
	}
	return s.SelectedResult
}

func (s Search) itemAt(idx int) (string, any) {
	if s.Results == nil || idx < 0 {
		return "", nil
	}

	// Order: Primary → Others
	switch s.Results.PrimaryType {
	case "artist":
		if idx < len(s.Results.Artists) {
			return "artist", s.Results.Artists[idx]
		}
		idx -= len(s.Results.Artists)
		if idx < len(s.Results.Albums) {
			return "album", s.Results.Albums[idx]
		}
		idx -= len(s.Results.Albums)
		if idx < len(s.Results.Tracks) {
			return "track", s.Results.Tracks[idx]
		}
		idx -= len(s.Results.Tracks)
	case "album":
		if idx < len(s.Results.Albums) {
			return "album", s.Results.Albums[idx]
		}
		idx -= len(s.Results.Albums)
		if idx < len(s.Results.Artists) {
			return "artist", s.Results.Artists[idx]
		}
		idx -= len(s.Results.Artists)
		if idx < len(s.Results.Tracks) {
			return "track", s.Results.Tracks[idx]
		}
		idx -= len(s.Results.Tracks)
	default: // track
		if idx < len(s.Results.Tracks) {
			return "track", s.Results.Tracks[idx]
		}
		idx -= len(s.Results.Tracks)
		if idx < len(s.Results.Artists) {
			return "artist", s.Results.Artists[idx]
		}
		idx -= len(s.Results.Artists)
		if idx < len(s.Results.Albums) {
			return "album", s.Results.Albums[idx]
		}
		idx -= len(s.Results.Albums)
	}

	if idx < len(s.Results.Playlists) {
		return "playlist", s.Results.Playlists[idx]
	}
	return "", nil
}

func (s Search) View(th theme.Theme, width, height int) string {
	var sections []string

	// ── Search Input ──
	inputBorderColor := th.Border
	if !s.ResultsFocused {
		inputBorderColor = th.Accent
	}

	var inputContent string
	searchIcon := lipgloss.NewStyle().Foreground(th.FgMuted).Render("  ")

	if s.Query == "" && !s.ResultsFocused {
		inputContent = searchIcon + lipgloss.NewStyle().Foreground(th.FgMuted).Italic(true).Render("Search tracks, artists, albums…")
	} else if s.ResultsFocused {
		inputContent = searchIcon + lipgloss.NewStyle().Foreground(th.FgMuted).Render(s.Query)
	} else {
		before := s.Query[:s.CursorPos]
		after := s.Query[s.CursorPos:]
		cursorChar := " "
		remaining := after
		if len(after) > 0 {
			runes := []rune(after)
			cursorChar = string(runes[0])
			remaining = string(runes[1:])
		}
		ms := time.Now().UnixMilli()
		cursorStyle := lipgloss.NewStyle().Foreground(th.Fg)
		if (ms/530)%2 == 0 {
			cursorStyle = lipgloss.NewStyle().Foreground(th.Bg).Background(th.Fg)
		}
		inputContent = searchIcon +
			lipgloss.NewStyle().Foreground(th.Fg).Render(before) +
			cursorStyle.Render(cursorChar) +
			lipgloss.NewStyle().Foreground(th.Fg).Render(remaining)
	}

	inputBox := "\n " + lipgloss.NewStyle().Foreground(inputBorderColor).Bold(true).Render("› ") + ansi.Truncate(inputContent, width-4, "…") + "\n"
	sections = append(sections, inputBox)

	// Reserve one breadcrumb row and render only the visible results.
	// The same cursor drives both the label here and the action on Enter.
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	n := s.TotalItems()
	label := "Results"
	if s.StatusTitle != "" {
		label = "← " + s.StatusTitle
	}
	if s.Loading {
		label = "Searching…"
	}
	if s.Error != "" {
		label = s.Error
		n = 0
	}
	if n == 0 {
		if !s.Loading && s.Error == "" {
			label = "Type a query and press Enter"
			if s.Results != nil {
				label = "No matches"
			}
		}
		return inputBox + "\n " + dim.Render(ansi.Truncate(label, width-2, "…"))
	}
	count := fmt.Sprintf("%d / %d ", s.SelectedResult+1, n)
	sections = append(sections, StatusBar(" "+accent.Render(ansi.Truncate(label, width-len(count)-3, "…")), dim.Render(count), width, th))
	hints := height >= 8
	rows := height - 4
	if hints {
		rows -= 2 // gap and shortcuts
	}
	rows = max(1, rows)
	start := PageStart(s.SelectedResult, rows)
	for i := start; i < min(n, start+rows); i++ {
		kind, item := s.itemAt(i)
		var name, detail string
		switch t := item.(type) {
		case model.Track:
			name, detail = t.Name, t.ArtistNames()+"  ·  "+t.FormatDuration()
		case model.Artist:
			name = t.Name
		case model.Album:
			name = t.Name
			var names []string
			for _, artist := range t.Artists {
				names = append(names, artist.Name)
			}
			detail = strings.Join(names, ", ")
			if len(t.ReleaseDate) >= 4 {
				detail += "  ·  " + t.ReleaseDate[:4]
			}
		case model.Playlist:
			name, detail = t.Name, fmt.Sprintf("%s  ·  %d tracks", t.Owner, t.TrackCount)
		}
		prefix := "   "
		style := lipgloss.NewStyle().Foreground(th.Fg)
		if i == s.SelectedResult && s.ResultsFocused {
			prefix = " › "
			colors := th.Controls()
			style = accent.Foreground(colors.RowFg).Background(colors.RowBg)
		}
		kindW := 9
		if width < 28 {
			kindW = 3
			kind = kind[:1]
		}
		detailW := 0
		if width >= 44 && detail != "" {
			detailW = width * 39 / 100
		}
		nameW := width - kindW - 4 - detailW
		row := prefix + fmt.Sprintf("%-*s", kindW, kind) + lipgloss.PlaceHorizontal(nameW, lipgloss.Left, ansi.Truncate(name, nameW-1, "…"))
		if detailW > 0 {
			row += lipgloss.PlaceHorizontal(detailW, lipgloss.Right, ansi.Truncate(detail, detailW, "…"))
		}
		sections = append(sections, style.Render(row+" "))
	}
	if hints {
		for len(sections) < height-3 {
			sections = append(sections, "")
		}
		var hint string
		if !s.ResultsFocused {
			hint = ShortcutStrip(th, width-2, []Hint{{"Enter", "search"}, {"Tab", "results"}})
		} else if kind, _ := s.SelectedItem(); kind == "track" {
			hint = TrackHints(th, width)
		} else {
			hint = ShortcutStrip(th, width-2, []Hint{{"Enter", "open"}, {"Tab", "search"}, {"Esc", "back"}})
		}
		sections = append(sections, " "+hint)
	}
	return strings.Join(sections, "\n")
}
