package components

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/theme"
)

type PlaylistMode int

const (
	PlaylistModeList PlaylistMode = iota
	PlaylistModeTracks
)

type Playlists struct {
	Plex          bool
	Items         []model.Playlist
	Total         uint32
	Selected      int
	Loading       bool
	Error         string
	Mode          PlaylistMode
	CurrentID     string
	CurrentName   string
	Tracks        []model.Track
	TracksTotal   uint32
	TrackSelected int
	TracksLoading bool

	// Set by app to indicate which track is currently playing
	PlayingTrackID string

	// RestoreAvailable is set by the app when at least one on-disk playlist
	// backup exists, so the list view can advertise the Shift+R restore key.
	RestoreAvailable bool
}

func NewPlaylists() Playlists {
	return Playlists{}
}

func (p *Playlists) NeedsFetch() bool {
	return len(p.Items) == 0 && !p.Loading
}

func (p *Playlists) Up() {
	if p.Mode == PlaylistModeList {
		if p.Selected > 0 {
			p.Selected--
		}
	} else {
		if p.TrackSelected > 0 {
			p.TrackSelected--
		}
	}
}

func (p *Playlists) Down() {
	if p.Mode == PlaylistModeList {
		if p.Selected < len(p.Items)-1 {
			p.Selected++
		}
	} else {
		if p.TrackSelected < len(p.Tracks)-1 {
			p.TrackSelected++
		}
	}
}

func (p *Playlists) Select() (playlistID string, ok bool) {
	if p.Mode == PlaylistModeList && p.Selected < len(p.Items) {
		pl := p.Items[p.Selected]
		p.Mode = PlaylistModeTracks
		p.CurrentID = pl.ID
		p.CurrentName = pl.Name
		p.Tracks = nil
		p.TrackSelected = 0
		p.TracksLoading = true
		p.Error = ""
		return pl.ID, true
	}
	return "", false
}

func (p *Playlists) Back() bool {
	if p.Mode == PlaylistModeTracks {
		p.Mode = PlaylistModeList
		p.Tracks = nil
		return true
	}
	return false
}

func (p *Playlists) SelectedTrack() *model.Track {
	if p.Mode == PlaylistModeTracks && p.TrackSelected < len(p.Tracks) {
		return &p.Tracks[p.TrackSelected]
	}
	return nil
}

// emptyStateHint renders the "no playlists" state. Spotify's /me/playlists
// endpoint can silently return 0 items even when the user clearly has
// playlists, almost always because their email isn't (yet) allowlisted
// in the Spotify Developer App's User Management screen. We surface a
// short troubleshooting recipe so the user doesn't have to go hunting
// through docs.
//
// We deliberately avoid nested Width-styled renders (they fight the
// outer Center alignment and produce a broken-looking border). Content
// is a single multi-line string; the enclosing box sets Width once.
func (p Playlists) emptyStateHint(th theme.Theme, width, height int) string {
	boxW := 64
	if boxW > width-4 {
		boxW = width - 4
	}

	title := lipgloss.NewStyle().Foreground(th.Warning).Bold(true).
		Render("No playlists returned")
	muted := lipgloss.NewStyle().Foreground(th.FgMuted).Italic(true)
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	step := lipgloss.NewStyle().Foreground(th.FgDim)
	body := lipgloss.NewStyle().Foreground(th.Fg)

	lines := []string{
		title,
		"",
		body.Render("If you have playlists on Spotify but see none here,"),
		body.Render("your Spotify Developer App's User Management most"),
		body.Render("likely needs a nudge:"),
		"",
		step.Render("  1. Open ") + accent.Render("developer.spotify.com/dashboard"),
		step.Render("  2. Your musicTUI app → User Management"),
		step.Render("  3. Remove your email, then re-add it"),
		step.Render("  4. Back here, press ") + accent.Render("Ctrl+L") + step.Render(" to re-auth"),
		"",
		body.Render("Saved songs and recent plays may still load;"),
		body.Render("those endpoints are less strict about the sync."),
		"",
		muted.Render("If you genuinely have no playlists yet, ignore this."),
	}

	box := lipgloss.NewStyle().
		Background(th.Surface).
		Padding(1, 2).
		Width(boxW).
		Render(strings.Join(lines, "\n"))

	return lipgloss.NewStyle().
		Width(width).Height(height).
		Align(lipgloss.Center, lipgloss.Center).
		Render(box)
}

func (p Playlists) View(th theme.Theme, width, height int) string {
	if p.Mode == PlaylistModeTracks {
		return p.viewTracks(th, width, height)
	}
	return p.viewList(th, width, height)
}

func (p Playlists) viewList(th theme.Theme, width, height int) string {
	if p.Loading && len(p.Items) == 0 {
		spinner := lipgloss.NewStyle().Foreground(th.Accent).Render("◌ ")
		return " " + spinner + lipgloss.NewStyle().Foreground(th.FgDim).Italic(true).Render("Loading playlists...")
	}
	if len(p.Items) == 0 {
		return p.emptyStateHint(th, width, height)
	}

	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	count := fmt.Sprintf("%d / %d ", p.Selected+1, len(p.Items))
	lines := []string{StatusBar(accent.Render(" Playlists"), dim.Render(count), width, th), ""}
	rows := max(1, height-4)
	if height >= 27 {
		rows = (rows + 1) / 2
	}
	start := PageStart(p.Selected, rows)
	for i := start; i < min(len(p.Items), start+rows); i++ {
		if height >= 27 && i > start {
			lines = append(lines, "")
		}
		pl := p.Items[i]
		marker := "   "
		text := lipgloss.NewStyle().Foreground(th.Fg)
		info := dim
		if i == p.Selected {
			marker = " › "
			colors := th.Controls()
			text = accent.Foreground(colors.RowFg).Background(colors.RowBg)
			info = dim.Foreground(colors.RowDetail).Background(colors.RowBg)
		}
		tracks := fmt.Sprintf("%d tracks ", pl.TrackCount)
		middle := ""
		if width >= 54 {
			middle = truncate(pl.Owner, width/4)
			middle += strings.Repeat(" ", width/4+2-lipgloss.Width(middle))
		}
		room := max(1, width-3-lipgloss.Width(middle)-len(tracks))
		name := truncate(pl.Name, room-1)
		lines = append(lines, text.Render(marker+name+strings.Repeat(" ", room-lipgloss.Width(name)))+info.Render(middle+tracks))
	}
	for len(lines) < height-1 {
		lines = append(lines, "")
	}
	hints := []Hint{{"Enter", "open"}, {"Z", "shuffle"}, {"c", "create"}, {"e", "edit"}, {"d", "remove"}}
	if p.Plex {
		hints = []Hint{{"Enter", "open"}, {"Z", "shuffle"}, {"f", "refresh"}, {"Esc", "back"}}
	}
	if p.RestoreAvailable {
		hints = append(hints, Hint{"Shift+R", "restore"})
	}
	return strings.Join(append(lines, " "+ShortcutStrip(th, width-2, hints)), "\n")
}

func (p Playlists) viewTracks(th theme.Theme, width, height int) string {
	var b strings.Builder

	// ── Back + playlist name header ──
	back := lipgloss.NewStyle().Foreground(th.FgMuted).Render("← ")
	name := lipgloss.NewStyle().Foreground(th.Accent).Bold(true).Render(p.CurrentName)
	count := lipgloss.NewStyle().Foreground(th.FgMuted).Render(fmt.Sprintf("  ·  %d tracks", p.TracksTotal))
	hint := lipgloss.NewStyle().Foreground(th.FgMuted).Italic(true).Render("  Esc to go back")
	b.WriteString(" " + back + name + count + hint + "\n")

	// ── Divider ──
	b.WriteString("\n")

	if p.Error != "" {
		errStyle := lipgloss.NewStyle().Foreground(th.FgMuted).Italic(true)
		b.WriteString(" " + errStyle.Render("Error: "+p.Error))
		return b.String()
	}
	if p.TracksLoading && len(p.Tracks) == 0 {
		spinner := lipgloss.NewStyle().Foreground(th.Accent).Render("◌ ")
		b.WriteString(" " + spinner + lipgloss.NewStyle().Foreground(th.FgDim).Italic(true).Render("Loading tracks..."))
		return b.String()
	}

	if len(p.Tracks) == 0 {
		return b.String() + " No tracks in this playlist"
	}
	l := Library{Tracks: p.Tracks, Total: p.TracksTotal, Selected: p.TrackSelected, Loading: p.TracksLoading, PlayingTrackID: p.PlayingTrackID}
	return l.TrackTable(th, width, height, p.CurrentName, TrackHints(th, width))
}
