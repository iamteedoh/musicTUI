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

// The focused action menu handles dispatch. Help covers all musicGUI-parity
// and terminal shortcuts cleanly by category.
var helpGroups = []helpGroup{
	{"Start here", []Hint{
		{".", "Actions for this selection"},
		{"F3 / Shift+Q", "Queue · press again to go back"},
		{"F2", "Playlists"},
		{"P", "Plex Music"},
		{"Ctrl+T", "Live theme picker with swatches"},
		{"E", "Toggle / focus 10-band Equalizer"},
		{"T", "Toggle Audio Telemetry meters"},
		{"W", "Toggle right side panel (Queue / Lyrics)"},
		{"F", "Toggle Focus layout (collapse/expand left sidebar)"},
		{"? / F1", "Toggle shortcuts reference"},
		{"Esc", "Back or cancel"},
		{"q / Ctrl+C", "Quit"},
	}},
	{"Playback & Transport", []Hint{
		{"Space", "Play, pause, or resume"},
		{"Media keys", "Play, pause, stop, next or previous"},
		{"n / p", "Next / previous track"},
		{"( / ) · Alt+←/→", "Seek backward / forward 1 second"},
		{"< / > · Shift+←/→", "Seek backward / forward 10 seconds (Ctrl+←/→: ±30s)"},
		{"+ / -", "Volume up / down"},
		{"m", "Mute / unmute (outside visualizer)"},
		{"s", "Toggle shuffle on / off"},
		{"r", "Repeat all → repeat one → off"},
		{"S", "Save track to playlist"},
		{"e", "Edit Plex track info (writes back to Plex)"},
		{"x", "End active stream and return to saved queue"},
	}},
	{"Visualizer", []Hint{
		{"b / B", "Cycle scenes on Now Playing (B with EQ open)"},
		{"v", "Toggle full-screen visualizer"},
		{"Shift+V", "Cycle response: Blend / Vocal focus / Rhythm / Beats / Original"},
		{"m / M", "Next / previous scene (in visualizer)"},
		{"1 to 9 / 0", "Jump directly to a scene"},
		{"b", "Mariposa scene (in visualizer)"},
		{"z", "Eclipse scene (in visualizer)"},
		{"h", "Event Horizon scene (in visualizer)"},
		{"f", "Toggle scene-only fullscreen mode"},
		{"l", "Toggle synced lyrics caption overlay"},
		{"Esc", "Return to player"},
	}},
	{"Lyrics", []Hint{
		{"l", "Switch right panel to Lyrics / toggle inline lyrics"},
		{"↑↓ / j k", "Scroll lyrics & select cue line (in Lyrics view)"},
		{"Enter", "Seek directly to highlighted synced lyric line"},
		{"Ctrl+R", "Reload lyrics"},
		{"[ / ]", "Adjust lyrics timing −100 ms / +100 ms"},
		{"{ / }", "Adjust lyrics timing −1 line / +1 line"},
		{"\\", "Reset lyrics timing to 0 ms"},
	}},
	{"10-Band Equalizer", []Hint{
		{"E", "Toggle Equalizer panel / open Equalizer"},
		{"← / →", "Select frequency band (31 Hz to 16 kHz)"},
		{"↑ / ↓", "Adjust selected band ±1 dB (Shift: ±3 dB)"},
		{"0 / Backspace", "Zero selected band"},
		{"p / P", "Next / previous preset whenever EQ is visible"},
		{"b", "Bypass / enable equalizer"},
		{"R", "Reset all bands to Flat"},
	}},
	{"Streaming, Podcasts & DJ Automix", []Hint{
		{"/", "Search Radio, Podcasts, YouTube Music, SoundCloud, iHeart, Plex (Tab: All/Title/Artist/Album) or Spotify"},
		{"Enter", "Play track/station, open podcast episode notes, or open playlist"},
		{"p", "Play highlighted podcast episode or YouTube playlist immediately"},
		{"d", "Download / remove offline podcast episode, or unfollow/unpin"},
		{"a", "Add stream track to streaming queue, or toggle podcast auto-download"},
		{"A / Z", "Play all results / Shuffle play results or playlist"},
		{"i", "Open YouTube Music import guide (Playlist URL, Song links, Takeout CSV)"},
		{"1 / 2 / 3", "Podcasts: My shows / Discover / Downloads"},
	}},
	{"On a song & Queue", []Hint{
		{"Enter", "Play now and keep upcoming songs"},
		{"Z", "Shuffle play source / playlist in random order"},
		{"a / N", "Add to end of queue / Play next"},
		{"A / L", "Queue all loaded songs / Play list from here"},
		{"e", "Edit Plex title, artist, featured artist, album, year and track #"},
		{"J / K", "Move track down / up in Queue"},
		{"d / u / c", "Remove track / Undo removal / Clear queue"},
	}},
	{"Connections & Mouse", []Hint{
		{"Ctrl+L / Ctrl+O", "Connect Spotify / Change Spotify Client ID"},
		{"Ctrl+U", "Install an available app update"},
		{"Mouse", "Click sidebar, tabs, seek bar, and scroll wheel in lists/lyrics"},
	}},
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
			key := keyStyle.Width(16).Render(kv.Key)
			for j, part := range strings.Split(ansi.Wrap(kv.Desc, max(12, width-22), ""), "\n") {
				if j > 0 {
					key = strings.Repeat(" ", 16)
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
		Render(strings.Repeat("─", max(4, width-2))) + "\n")
	b.WriteString(strings.Join(lines[start:end], "\n"))

	return b.String()
}
