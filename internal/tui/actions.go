// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI action menu
// ## Date Created: 2026-12-12
// ## Description: Offer only actions available at the current cursor, with their keyboard equivalents.

package tui

import (
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
)

func (a App) contextActions() []components.Hint {
	var actions []components.Hint
	add := func(key, desc string) { actions = append(actions, components.Hint{Key: key, Desc: desc}) }
	if a.focus == model.FocusRight {
		if !a.queue.IsEmpty() {
			add("Enter", "Play this song")
			if a.queueCursor > 0 {
				add("K", "Move up")
			}
			if a.queueCursor+1 < a.queue.Len() {
				add("J", "Move down")
			}
			add("d", "Remove from queue")
			add("S", "Save to playlist")
			if _, ok := a.editablePlexTrack(); ok {
				add("e", "Edit Plex track info")
			}
			add("c", "Clear queue…")
		}
		if a.edit.undo != nil {
			add("u", "Undo removal")
		}
		add("Q", "Back to browser")
		return actions
	}
	if ts, i := a.selection(); i >= 0 && i < len(ts) {
		add("Enter", "Play now")
		add("a", "Add to end of queue")
		add("N", "Play next")
		add("S", "Save to playlist")
		if ts[i].PlexPart != "" && a.plex.client != nil {
			add("e", "Edit Plex track info")
		}
		if a.view != model.ViewPlaylists || !a.activeLists().TracksLoading {
			add("Z", fmt.Sprintf("Shuffle play · %d songs", len(ts)))
			add("A", fmt.Sprintf("Queue all %d loaded songs", len(ts)))
			add("L", fmt.Sprintf("Play list from here · %d songs", len(ts)-i))
		}
		if a.view == model.ViewPlaylists && !a.pls.selected {
			add("m", "Move to Spotify playlist")
			add("d", "Remove from Spotify playlist…")
		}
	}
	if a.focus == model.FocusContent {
		switch a.view {
		case model.ViewHome:
			if _, ok := a.editablePlexTrack(); ok {
				add("e", "Edit Plex track info")
			}
		case model.ViewPlex:
			add("/", "Filter Plex music")
			add("b", "Choose library or folder")
			add("c", "Change Plex server")
		case model.ViewPlaylists:
			p := a.activeLists()
			if p.Mode == components.PlaylistModeList {
				if len(p.Items) > 0 {
					add("Enter", "Open playlist")
					add("Z", "Shuffle play playlist")
				}
				if !a.pls.selected && a.client != nil {
					add("c", "New Spotify playlist")
					if len(p.Items) > 0 {
						add("e", "Edit playlist")
						add("d", "Remove playlist…")
					}
				}
			}
			if a.pls.selected && a.plex.client != nil {
				add("f", "Refresh from Plex")
			}
			add("t", "Switch playlist source")
		}
	}
	add("Q", "Open queue")
	if a.view != model.ViewPlaylists {
		add("F2", "Playlists")
	}
	if a.playback.Track != nil {
		add("v", "Listening view")
	}
	add("?", "Keyboard shortcuts")
	return actions
}

// Enter dispatches through the same handler as the displayed shortcut.
func (a App) actionKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := keyName(msg)
	switch key {
	case "up", "k":
		a.actionIndex = max(0, a.actionIndex-1)
	case "down", "j":
		a.actionIndex = min(len(a.actions)-1, a.actionIndex+1)
	case "esc", ".":
		a.actions = nil
	default:
		for i, item := range a.actions {
			if (key == "enter" && a.actionIndex == i) || (key != "enter" && (key == item.Key || key == "f2" && item.Key == "F2")) {
				a.actions = nil
				k := tea.KeyPressMsg{Text: item.Key}
				switch item.Key {
				case "Enter":
					k = tea.KeyPressMsg{Code: tea.KeyEnter}
				case "F2":
					k = tea.KeyPressMsg{Code: tea.KeyF2}
				}
				return a.handleKey(k)
			}
		}
	}
	return a, nil
}

func (a App) actionView(w, h int) string {
	th := a.theme
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	caption := "Actions"
	if a.focus == model.FocusRight && a.queueCursor < a.queue.Len() {
		caption += "   ·   " + a.queue.Tracks[a.queueCursor].Name
	} else if ts, i := a.selection(); i >= 0 && i < len(ts) {
		caption += "   ·   " + ts[i].Name
	}
	page := max(1, h-3)
	start := max(0, min(a.actionIndex-page/2, len(a.actions)-page))
	lines := []string{accent.Render(" " + ansi.Truncate(caption, w-2, "…")), ""}
	for i := start; i < min(len(a.actions), start+page); i++ {
		action := a.actions[i]
		mark, style := "  ", lipgloss.NewStyle().Foreground(th.Fg)
		if i == a.actionIndex {
			mark = "› "
			colors := th.Controls()
			style = accent.Foreground(colors.RowFg).Background(colors.RowBg)
		}
		lines = append(lines, style.Width(w).Render(mark+fmt.Sprintf("%-7s", action.Key)+ansi.Truncate(action.Desc, w-10, "…")))
	}
	return strings.Join(lines, "\n")
}

func (a App) focusBadgeLabel() string {
	if a.actions != nil {
		return "ACTIONS"
	}
	if a.edit.clear {
		return "CLEAR QUEUE"
	}
	if a.focus == model.FocusSidebar {
		return "SIDEBAR"
	}
	if a.focus == model.FocusRight {
		if a.isStreaming() && a.studio.live.list.music() {
			return "STREAM QUEUE"
		}
		return "QUEUE"
	}
	if a.eqFocused {
		return "EQUALIZER"
	}
	switch a.view {
	case model.ViewHome:
		return "NOW PLAYING"
	case model.ViewPlex:
		return "PLEX"
	case model.ViewLibrary:
		return "LIKED"
	case model.ViewPlaylists:
		return "PLAYLISTS"
	case model.ViewSearch:
		return "SEARCH"
	case model.ViewLyrics:
		return "LYRICS"
	case model.ViewQueue:
		return "QUEUE"
	case model.ViewMix:
		return "DJ AUTOMIX"
	case model.ViewEqualizer:
		return "EQUALIZER"
	case model.ViewRadio:
		return "RADIO"
	case model.ViewPodcasts:
		return "PODCASTS"
	case model.ViewYouTube:
		return "YOUTUBE"
	case model.ViewSoundCloud:
		return "SOUNDCLOUD"
	case model.ViewIHeart:
		return "IHEART"
	case model.ViewPandora:
		return "PANDORA"
	case model.ViewTidal:
		return "TIDAL"
	case model.ViewImport:
		return "IMPORT"
	case model.ViewSettings:
		return "SETTINGS"
	case model.ViewHelp:
		return "SHORTCUTS"
	default:
		return "MUSIC"
	}
}

func (a App) footer(w int, pb model.PlaybackState, setup bool) string {
	th := a.theme
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	var hints []components.Hint
	add := func(key, desc string) { hints = append(hints, components.Hint{Key: key, Desc: desc}) }
	addPlay := func() {
		if pb.IsPlaying {
			add("Space", "pause")
		} else if pb.Track != nil {
			add("Space", "resume")
		} else if !a.queue.IsEmpty() {
			add("Space", "start")
		}
	}

	switch {
	case a.modal.Active:
		return ""
	case a.actions != nil:
		add("↑↓", "choose")
		add("Enter", "run")
		add("Esc", "back")
	case a.edit.clear:
		add("y", "stop & clear")
		if pb.Track != nil {
			add("k", "keep song")
		}
		add("Esc", "cancel")
	case a.view == model.ViewHelp:
		add("↑↓", "scroll")
		add("Esc", "close")
	case a.focus == model.FocusRight:
		add("←/Esc", "back")
		add("Enter", "play")
		add("J/K", "move")
		if _, ok := a.editablePlexTrack(); ok {
			add("e", "edit")
		}
		add("s", "shuffle")
		if pb.Track != nil && pb.Track.Duration > 0 {
			add("()/<>", "seek")
		}
		add("d", "remove")
		add("c", "clear")
		if a.edit.undo != nil {
			add("u", "undo")
		}
		addPlay()
	case a.isSearchInputFocused():
		add("Enter", "search")
		add("Esc", "done")
		if a.view == model.ViewSearch {
			add("Ctrl+U", "clear")
			if a.search.Results != nil {
				add("Tab", "results")
			}
		}
	case a.focus == model.FocusSidebar:
		if a.width >= 112 {
			add("↑↓", "browse menu")
			add("Enter/→", "open")
		} else {
			add("←→", "tabs")
			add("Enter/↓", "open")
		}
		add("Tab", "next pane")
		addPlay()
		add("Ctrl+T", "themes")
		add("?", "all keys")
	case setup || (a.view == model.ViewPlex && a.plex.filtering):
		add("Esc", "back")
		if a.plex.stage == plexManual || a.plex.filtering {
			add("Ctrl+U", "clear")
		}
		if a.plex.stage == plexPicker || a.plex.stage == plexServers {
			add("c", "change account")
		}
	case a.eqFocused || a.view == model.ViewEqualizer:
		add("←→", "band")
		add("↑↓", "±1 dB")
		add("p/P", "preset")
		add("b", "bypass")
		add("R", "flat")
		if a.eqFocused {
			add("Esc", "back")
		} else {
			add("Esc", "sidebar")
		}
		addPlay()
	case a.view == model.ViewHome:
		if pb.Track != nil {
			if a.eqVisible() {
				add("B", "scene")
				add("p/P", "preset")
				add("b", "bypass")
				add("R", "flat")
			} else {
				add("b/B", "scene")
			}
			if pb.Track.Duration > 0 {
				add("()/<>", "seek")
			}
			add("s", "shuffle")
			if _, ok := a.editablePlexTrack(); ok {
				add("e", "edit")
			}
			add("V", "mode")
			add("v", "full")
			add("E", "EQ")
			add("l", "lyrics")
			addPlay()
		} else {
			add("/", "search")
			add("F", "focus")
		}
		add("←/→", "panes")
		add("Ctrl+T", "themes")
		add("?", "help")
	case a.view == model.ViewSettings:
		add("↑↓", "option")
		add("←→/Enter", "change")
		add("Esc", "sidebar")
		add("Tab", "pane")
		add("?", "help")
	case a.view == model.ViewMix:
		add("↑↓", "field")
		add("←→", "change")
		add("Enter", "start mix")
		add("Esc", "sidebar")
		addPlay()
	case a.view == model.ViewLyrics:
		add("↑↓", "browse")
		add("Enter", "seek line")
		add("()/<>", "seek")
		add("[ ]", "±100ms")
		add("Ctrl+R", "reload")
		add("←", "sidebar")
		add("→", "queue")
		addPlay()
	case a.view == model.ViewPodcasts:
		if a.studio != nil && a.studio.episodeView != nil {
			add("Enter", "play")
			add("d", "download")
			add("↑↓", "scroll notes")
			add("Esc", "episodes")
		} else {
			add("1/2/3", "tabs")
			add("/", "search")
			add("Enter", "open")
			if a.studio != nil && (a.studio.podMode == "episodes" || a.studio.podMode == "files") {
				add("Z", "shuffle")
			}
			add("d", "download")
			if pb.Track != nil && pb.Track.Duration > 0 {
				add("()/<>", "seek 1s/10s")
			}
			add("←", "sidebar")
			addPlay()
		}
	case a.view == model.ViewYouTube:
		if a.studio != nil && a.studio.ytGuide.active {
			add("1/2/3", "mode")
			add("Enter", "import")
			add("Esc", "close")
		} else {
			add("/", "search")
			add("Enter", "play")
			add("Z", "shuffle")
			add("i", "import")
			if pb.Track != nil && pb.Track.Duration > 0 {
				add("()/<>", "seek 1s/10s")
			}
			add("←", "sidebar")
			add("→", "queue")
			addPlay()
		}
	case isStudioView(a.view):
		add("/", "search")
		add("Enter", "play/open")
		if a.view == model.ViewSoundCloud {
			add("Z", "shuffle")
		}
		if pb.Track != nil && pb.Track.Duration > 0 {
			add("()/<>", "seek")
		}
		add("←", "sidebar")
		add("→", "queue")
		addPlay()
		add("?", "help")
	default:
		add("Enter", "play")
		add("Z", "shuffle")
		if a.view == model.ViewPlex || (a.view == model.ViewPlaylists && a.pls.selected && a.activeLists().Mode == components.PlaylistModeTracks) {
			add("e", "edit")
		}
		add("a", "queue")
		add(".", "actions")
		if a.view == model.ViewPlex {
			add("/", "filter")
		}
		if pb.Track != nil && pb.Track.Duration > 0 {
			add("()/<>", "seek")
		}
		add("←", "sidebar")
		add("→", "queue")
		addPlay()
		add("Ctrl+T", "themes")
		add("?", "help")
	}

	badge := lipgloss.NewStyle().Foreground(th.Accent).Bold(true).Render("▸ " + a.focusBadgeLabel())
	right := ""
	if w >= 70 {
		volText := fmt.Sprintf("Vol %d%% ", pb.Volume)
		if pb.Volume == 0 {
			volText = "Muted "
		}
		right = dim.Render(volText)
		if w >= 106 {
			n := min(10, max(0, (pb.Volume+5)/10))
			right = lipgloss.NewStyle().Foreground(th.Accent).Render(strings.Repeat("▰", n)) +
				lipgloss.NewStyle().Foreground(th.Border).Render(strings.Repeat("▱", 10-n)) + "  " + right
		}
	}
	avail := max(10, w-lipgloss.Width(badge)-lipgloss.Width(right)-4)
	line := " " + badge + "   " + components.ShortcutStrip(th, avail, hints)
	return components.StatusBar(line, right, w, th)
}

func (a App) feedback(w int) string {
	s := a.status
	if a.noticeText != "" && time.Now().Before(a.noticeUntil) {
		s = a.noticeText
	}
	if s == "" || s == "Loading track..." || a.modal.Active || a.actions != nil || a.edit.clear {
		return ""
	}
	return " " + lipgloss.NewStyle().Foreground(a.theme.Accent).Render(ansi.Truncate(strings.Join(strings.Fields(s), " "), w-2, "…"))
}
