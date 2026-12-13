package components

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamteedoh/musicTUI/internal/theme"
)

// Help is the full-screen keyboard reference, reachable with `?` from
// anywhere in the app. Scrollable with j/k when the content exceeds
// the panel height; closed with Esc.
type Help struct {
	ScrollPos int
}

func NewHelp() Help {
	return Help{}
}

func (h *Help) ScrollUp() {
	if h.ScrollPos > 0 {
		h.ScrollPos--
	}
}

func (h *Help) ScrollDown() {
	h.ScrollPos++
}

func (h *Help) Reset() {
	h.ScrollPos = 0
}

type helpGroup struct {
	title string
	hints []Hint
}

// The focused action menu handles dispatch. Help also covers global
// and less common commands, including the typing-mode exceptions.
var helpGroups = []helpGroup{
	{"Start here", []Hint{
		{".", "Actions for this selection"}, {"F3 / Shift+Q", "Queue · press again to go back"}, {"F2", "Playlists"}, {"P", "Plex Music"}, {"? / F1", "Toggle help"}, {"Esc", "Back or cancel"}, {"Shift", "Hold for uppercase shortcuts"}, {"q", "Quit outside text fields"}, {"Ctrl+C", "Quit"},
	}},
	{"On a song", []Hint{
		{"Enter", "Play now and keep upcoming songs"}, {"a", "Add to the end of the queue"}, {"N", "Play next"}, {"A", "Append all loaded songs"}, {"L", "Play list from here, replacing the queue"}, {"S", "Save to a playlist on the same service"},
	}},
	{"Queue", []Hint{
		{"↑ / ↓", "Select without skipping"}, {"Enter", "Play selected entry"}, {"J / K", "Move down / up"}, {"d / Delete", "Remove selected entry"}, {"u", "Undo last removal"}, {"c", "Clear · y stops all, k keeps this song"}, {"Home / End", "First / last entry"}, {"PgUp / PgDn", "Jump ten entries"}, {"Esc / ←", "Return to browsing"},
	}},
	{"Playlists", []Hint{
		{"t", "Switch Plex / Spotify"}, {"Enter", "Open playlist"}, {"Esc", "Return to playlists"}, {"f", "Refresh Plex lists or songs"}, {"S", "Save a song or create a Plex list"}, {"c / e", "Create / edit Spotify playlist"}, {"d", "Remove Spotify playlist or track"}, {"m", "Move Spotify song to another playlist"}, {"R", "Restore Spotify playlist backup"},
	}},
	{"Navigate", []Hint{
		{"←", "Focus tabs from a list"}, {"← / →", "Choose tab, then Enter to open"}, {"→", "Open queue from a list"}, {"↑↓ / j k", "Move selection"}, {"Tab", "Next focus, or search input / results"}, {"Shift+Tab", "Previous focus"}, {"/", "Filter Plex or search Spotify"}, {"Ctrl+U", "Clear text in search or Plex"}, {"b / c", "Plex library / server"}, {"← / →", "Adjust a focused setting"},
	}},
	{"Playback", []Hint{
		{"Space", "Start queue, pause or resume"}, {"n / p", "Next / previous song"}, {"+ / -", "Volume up / down"}, {"s", "Shuffle upcoming songs once"}, {"r", "Repeat all → repeat one → off. Choosing a song ends repeat one."}, {"v", "Toggle listening view"}, {"l", "Show / hide inline lyrics"}, {"Ctrl+R", "Retry missing or untimed lyrics"}, {"[ / ]", "Lyrics later / earlier by 100 ms"}, {"{ / }", "Lyrics later / earlier by one line"}, {"\\", "Reset lyric timing"},
	}},
	{"Listening view", []Hint{
		{"m / M", "Next / previous scene"}, {"1–9 / 0", "Choose a scene"}, {"b", "Mariposa"}, {"f", "Toggle scene only"}, {"Esc", "Return to browser"},
	}},
	{"Connections", []Hint{
		{"Ctrl+L", "Connect Spotify"}, {"Ctrl+O", "Change Spotify client ID"}, {"Ctrl+U", "Install an available app update outside text fields"},
	}},
	{"Dialogs", []Hint{{"y / n", "Confirm / decline"}, {"Enter", "Submit input or choose item"}, {"Tab", "Next input field"}, {"Esc", "Cancel"}}},
}

// View renders the help screen. width is the content area width; height
// is the usable rows before the status bar.
func (h Help) View(th theme.Theme, width, height int) string {
	title := lipgloss.NewStyle().Foreground(th.Accent).Bold(true).
		Render("Keyboard Reference")
	hint := lipgloss.NewStyle().Foreground(th.FgMuted).Italic(true).
		Render("↑↓ Scroll   Esc Close")

	groupTitle := lipgloss.NewStyle().Foreground(th.Accent).Bold(true).Underline(true)
	keyStyle := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	descStyle := lipgloss.NewStyle().Foreground(th.Fg)

	// Render every group into a list of lines first so we can scroll.
	var lines []string
	for gi, g := range helpGroups {
		if gi > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, " "+groupTitle.Render(g.title))
		for _, kv := range g.hints {
			key := keyStyle.Width(14).Render(kv.Key)
			for j, part := range strings.Split(ansi.Wrap(kv.Desc, width-20, ""), "\n") {
				if j > 0 {
					key = strings.Repeat(" ", 14)
				}
				lines = append(lines, "   "+key+"  "+descStyle.Render(part))
			}
		}
	}

	// Reserve 3 rows at the top for title + blank + scroll hint line
	reserved := 3
	viewH := height - reserved
	if viewH < 3 {
		viewH = 3
	}

	start := h.ScrollPos
	if start > len(lines)-viewH {
		start = len(lines) - viewH
	}
	if start < 0 {
		start = 0
	}
	end := start + viewH
	if end > len(lines) {
		end = len(lines)
	}

	var b strings.Builder
	b.WriteString(" " + title + "   " + hint + "\n")
	b.WriteString(" " + lipgloss.NewStyle().Foreground(th.Border).
		Render(strings.Repeat("─", width-2)) + "\n")
	b.WriteString(strings.Join(lines[start:end], "\n"))

	return b.String()
}
