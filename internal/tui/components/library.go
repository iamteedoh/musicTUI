package components

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/theme"
)

type Library struct {
	Tracks   []model.Track
	Total    uint32
	Selected int
	Loading  bool
	Offset   int
	Error    string

	// Set by app to indicate which track is currently playing
	PlayingTrackID string
}

func NewLibrary() Library {
	return Library{}
}

func (l *Library) Up() {
	if l.Selected > 0 {
		l.Selected--
	}
}

func (l *Library) Down() {
	if l.Selected < len(l.Tracks)-1 {
		l.Selected++
	}
}

func (l *Library) NeedsFetch() bool {
	return len(l.Tracks) == 0 && !l.Loading
}

func (l *Library) NeedsMore() bool {
	return l.Selected >= len(l.Tracks)-3 && uint32(len(l.Tracks)) < l.Total && !l.Loading
}

func (l *Library) NextOffset() int {
	return len(l.Tracks)
}

func (l *Library) AppendTracks(tracks []model.Track, total uint32, offset uint32) {
	l.Tracks = append(l.Tracks, tracks...)
	l.Total = total
	l.Loading = false
	l.Error = ""
}

func (l *Library) SelectedTrack() *model.Track {
	if l.Selected >= 0 && l.Selected < len(l.Tracks) {
		return &l.Tracks[l.Selected]
	}
	return nil
}

func (l Library) View(th theme.Theme, width, height int) string {
	if l.Loading && len(l.Tracks) == 0 {
		spinner := lipgloss.NewStyle().Foreground(th.Accent).Render("◌ ")
		return "  " + spinner + lipgloss.NewStyle().Foreground(th.FgDim).Italic(true).Render("Loading library...")
	}
	if l.Error != "" {
		return "  " + lipgloss.NewStyle().Foreground(th.Error).Render("✗ "+l.Error)
	}
	if len(l.Tracks) == 0 {
		empty := lipgloss.NewStyle().Foreground(th.FgMuted).Italic(true).Render("  Your library is empty")
		return lipgloss.NewStyle().
			Width(width).Height(height).
			Align(lipgloss.Center, lipgloss.Center).
			Render(empty)
	}

	return l.TrackTable(th, width, height, "Liked Songs", TrackHints(th, width))
}

// TrackCell reserves a trailing space so even a truncated title stays
// separate from the next column. Measure in terminal cells, not bytes.
func TrackCell(s string, width int) string {
	if width <= 0 {
		return ""
	}
	v := truncate(s, width-1)
	return v + strings.Repeat(" ", max(0, width-lipgloss.Width(v)))
}

// TrackTimeWidth includes the right margin.
const TrackTimeWidth = 7

// TrackTime aligns the clock and its heading against the right margin.
func TrackTime(s string) string {
	s = truncate(s, TrackTimeWidth-1)
	return strings.Repeat(" ", TrackTimeWidth-1-lipgloss.Width(s)) + s + " "
}

func (l Library) TrackTable(th theme.Theme, w, h int, title, hint string) string {
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	count := fmt.Sprintf("%d / %d ", l.Selected+1, l.Total)
	if l.Loading {
		count = "◌ " + count
	}
	head := " " + accent.Render(truncate(title, w-len(count)-3))
	lines := []string{StatusBar(head, dim.Render(count), w, th)}
	if h >= 11 {
		lines = append(lines, "")
	}
	artistW, albumW := 0, 0
	if w >= 34 {
		artistW = w * 30 / 100
	}
	if w >= 65 {
		albumW = w * 23 / 100
	}
	numberW := 3
	if w >= 54 {
		numberW = max(6, len(fmt.Sprint(l.Total))+3)
	}
	nameW := w - numberW - TrackTimeWidth - artistW - albumW
	if h >= 5 {
		header := TrackCell(" #", numberW) + TrackCell("TITLE", nameW) + TrackCell("ARTIST", artistW) + TrackCell("ALBUM", albumW) + TrackTime("TIME")
		lines = append(lines, lipgloss.NewStyle().Foreground(th.FgMuted).Bold(true).Render(header))
	}
	// Reserve a clear line between the final song and the shortcuts,
	// including when the selected row fills the very last slot.
	rows := max(1, h-len(lines)-2)
	start := PageStart(l.Selected, rows)
	for i := start; i < min(len(l.Tracks), start+rows); i++ {
		t := l.Tracks[i]
		album := ""
		if t.Album != nil {
			album = t.Album.Name
		}
		marker := " "
		if numberW > 3 {
			marker = fmt.Sprintf("%02d", i+1)
		}
		playing := l.PlayingTrackID != "" && t.ID == l.PlayingTrackID
		label := lipgloss.NewStyle().Foreground(th.Fg)
		detail := dim
		index := lipgloss.NewStyle().Foreground(th.FgMuted)
		if playing {
			marker = "▶"
			label = accent
			index = accent
		}
		if i == l.Selected {
			colors := th.Controls()
			label = label.Foreground(colors.RowFg)
			if !playing {
				marker = "›"
			} else {
				label = label.Foreground(colors.RowMark)
			}
			label = label.Bold(true).Background(colors.RowBg)
			detail = dim.Foreground(colors.RowDetail).Background(colors.RowBg)
			index = accent.Foreground(colors.RowMark).Background(colors.RowBg)
		}
		info := TrackCell(t.ArtistNames(), artistW) + TrackCell(album, albumW) + TrackTime(t.FormatDuration())
		lines = append(lines, index.Render(TrackCell(" "+marker, numberW))+label.Render(TrackCell(t.Name, nameW))+detail.Render(info))
	}
	for len(lines) < h-1 {
		lines = append(lines, "")
	}
	lines = append(lines, " "+truncate(hint, w-2))
	return strings.Join(lines, "\n")
}
