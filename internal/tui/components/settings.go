package components

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/theme"
)

type settingItem struct {
	Key     string
	Section string
	Label   string
	// Value renders the setting's current state. th is the active resolved
	// theme, so the Theme row can show what Auto actually picked.
	Value func(config.Config, theme.Theme) string
}

var settingItems = func() []settingItem {
	items := []settingItem{
		{"theme", "Appearance", "Theme", func(c config.Config, th theme.Theme) string {
			if c.Theme == "" || c.Theme == theme.Auto {
				// Auto shows its answer, so a user on a light terminal can see
				// the detection worked before deciding to override it.
				return "Auto (" + th.Name + ")"
			}
			if c.Theme == theme.Terminal {
				return "Terminal (Omarchy / ANSI)"
			}
			t := theme.FromName(c.Theme)
			return t.Name + " (" + string(t.Tier) + ")"
		}},
		{"check_duplicates", "Library", "Check for duplicate playlists on startup", func(c config.Config, _ theme.Theme) string {
			if c.CheckDuplicates {
				return "On"
			}
			return "Off"
		}},
		{"auto_enrich_plex", "Library", "Auto-pull missing Plex album, year & track # on edit", func(c config.Config, _ theme.Theme) string {
			if c.AutoEnrichPlexEnabled() {
				return "On"
			}
			return "Off"
		}},
		{"equalizer", "Audio", "Equalizer preset (Enter opens 10-band EQ)", func(c config.Config, _ theme.Theme) string {
			if c.Bypass {
				return "Bypassed"
			}
			return c.Equalizer.Name()
		}},
		{"equalizer_bypass", "Audio", "Equalizer active", func(c config.Config, _ theme.Theme) string {
			if c.Bypass {
				return "Off"
			}
			return "On"
		}},
		{"visualizer_scene", "Visualizer", "Default scene", func(c config.Config, _ theme.Theme) string {
			if c.VisualizerScene != "" {
				return c.VisualizerScene
			}
			return "Eclipse"
		}},
		{"visualizer_response", "Visualizer", "Response mode", func(c config.Config, _ theme.Theme) string {
			if lbl, ok := responseLabels[VisualizerResponse(c.VisualizerResponse)]; ok {
				return lbl
			}
			return "Blend"
		}},
		{"volume_reactive", "Visualizer", "Volume-reactive visualizers", func(c config.Config, _ theme.Theme) string {
			if c.VolumeReactiveEnabled() {
				return "On"
			}
			return "Off"
		}},
		{"visual_intensity", "Visualizer", "Visual intensity (0 to 200%)", func(c config.Config, _ theme.Theme) string {
			return fmt.Sprintf("%d%%", c.VisualIntensityPct())
		}},
		{"telemetry", "Workspace", "Audio telemetry meters", func(c config.Config, _ theme.Theme) string {
			if c.TelemetryEnabled() {
				return "On"
			}
			return "Off"
		}},
		{"side_panel", "Workspace", "Right side panel (Queue / Lyrics)", func(c config.Config, _ theme.Theme) string {
			if c.HideSidePanel {
				return "Hidden"
			}
			return "Visible"
		}},
		{"sidebar", "Workspace", "Left sidebar (F toggles Focus mode)", func(c config.Config, _ theme.Theme) string {
			if c.HideSidebar {
				return "Hidden"
			}
			return "Visible"
		}},
		{"lyrics_offset", "Lyrics", "Lyrics timing offset (←/→ ±100ms, Enter reset)", func(c config.Config, _ theme.Theme) string {
			if c.LyricOffset == 0 && c.LyricLines == 0 {
				return "0 ms"
			}
			s := fmt.Sprintf("%+d ms", c.LyricOffset)
			if c.LyricLines != 0 {
				s += fmt.Sprintf(" · %+d lines", c.LyricLines)
			}
			return s
		}},
		{"plex_connect", "Connections", "Plex Music server", func(_ config.Config, _ theme.Theme) string {
			return "Open setup"
		}},
		{"spotify_connect", "Connections", "Spotify account", func(c config.Config, _ theme.Theme) string {
			if c.Spotify.ClientID != "" {
				return "Sign in / Change Client ID"
			}
			return "Connect"
		}},
		{"spotify_backend", "Connections", "Spotify playback backend (←/→ switch)", func(c config.Config, _ theme.Theme) string {
			if strings.EqualFold(strings.TrimSpace(c.Spotify.Backend), "soloist") {
				return "Soloist (official lossless)"
			}
			return "librespot (built-in)"
		}},
		{"yt_dlp_cookies", "Connections", "YT Music / SoundCloud browser cookies (opt-in)", func(c config.Config, _ theme.Theme) string {
			if b := config.NormalizeCookiesBrowser(c.YTDLPCookiesFrom); b != "" {
				return b
			}
			return "Off (public only)"
		}},
	}
	for _, src := range model.SidebarSources {
		srcID, srcName := src.ID, src.Name
		items = append(items, settingItem{
			Key:     "source:" + srcID,
			Section: "Sidebar sources",
			Label:   "Show " + srcName,
			Value: func(c config.Config, _ theme.Theme) string {
				if c.IsSourceHidden(srcID) {
					return "Off"
				}
				return "On"
			},
		})
	}
	items = append(items, settingItem{
		Key:     "show_all_sources",
		Section: "Sidebar sources",
		Label:   "Show all sidebar sources",
		Value: func(c config.Config, _ theme.Theme) string {
			if c.HiddenSources == "" {
				return "All visible"
			}
			return "Restore all"
		},
	})
	return items
}()

type Settings struct {
	Selected int
}

func NewSettings() Settings {
	return Settings{}
}

func (s *Settings) Up() {
	if s.Selected > 0 {
		s.Selected--
	}
}

func (s *Settings) Down() {
	if s.Selected < len(settingItems)-1 {
		s.Selected++
	}
}

func (s Settings) SelectedKey() string {
	if s.Selected >= 0 && s.Selected < len(settingItems) {
		return settingItems[s.Selected].Key
	}
	return ""
}

func (s Settings) View(th theme.Theme, cfg config.Config, width, height int) string {
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	muted := lipgloss.NewStyle().Foreground(th.FgMuted)

	var head []string
	head = append(head, " "+accent.Render("✦  Settings")+"   "+dim.Render("Ctrl+T Theme picker   E Equalizer"))
	head = append(head, " "+lipgloss.NewStyle().Foreground(th.Border).Render(strings.Repeat("─", max(4, width-2))))

	type renderedLine struct {
		itemIdx int
		text    string
	}
	var rows []renderedLine
	lastSec := ""
	for i, item := range settingItems {
		if item.Section != lastSec {
			if lastSec != "" {
				rows = append(rows, renderedLine{-1, ""})
			}
			rows = append(rows, renderedLine{-1, " " + muted.Bold(true).Render(strings.ToUpper(item.Section))})
			lastSec = item.Section
		}
		label := item.Label
		value := item.Value(cfg, th)

		var valueStyle lipgloss.Style
		switch value {
		case "On", "Visible", "All visible":
			valueStyle = lipgloss.NewStyle().Foreground(th.Success).Bold(true)
		case "Off", "Hidden", "Bypassed":
			valueStyle = lipgloss.NewStyle().Foreground(th.FgMuted)
		default:
			valueStyle = lipgloss.NewStyle().Foreground(th.FgDim)
		}

		if i == s.Selected {
			indicator := lipgloss.NewStyle().Foreground(th.Accent).Render("▸ ")
			labelStr := lipgloss.NewStyle().Foreground(th.Accent).Bold(true).Render(label)
			valStr := valueStyle.Render(fmt.Sprintf(" [%s]", value))
			line := lipgloss.NewStyle().
				Width(width).
				Background(th.SurfaceBright).
				Render(ansi.Truncate(indicator+labelStr+valStr, width, "…"))
			rows = append(rows, renderedLine{i, line})
		} else {
			labelStr := lipgloss.NewStyle().Foreground(th.Fg).Render(label)
			valStr := valueStyle.Render(fmt.Sprintf(" [%s]", value))
			rows = append(rows, renderedLine{i, ansi.Truncate("  "+labelStr+valStr, width, "…")})
		}
	}

	selLine := 0
	for idx, r := range rows {
		if r.itemIdx == s.Selected {
			selLine = idx
			break
		}
	}
	avail := max(3, height-len(head)-2)
	start := 0
	if len(rows) > avail {
		start = max(0, min(selLine-avail/2, len(rows)-avail))
	}
	end := min(len(rows), start+avail)

	var out []string
	out = append(out, head...)
	for _, r := range rows[start:end] {
		out = append(out, r.text)
	}
	out = append(out, "", " "+muted.Italic(true).Render(ansi.Truncate("Enter:change/open  ←/→:cycle  Ctrl+T:themes  Esc:back", max(10, width-2), "…")))
	return strings.Join(out, "\n")
}
