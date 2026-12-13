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

	tea "github.com/charmbracelet/bubbletea"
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
		if a.view != model.ViewPlaylists || !a.activeLists().TracksLoading {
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
		case model.ViewPlex:
			add("/", "Filter Plex music")
			add("b", "Choose library or folder")
			add("c", "Change Plex server")
		case model.ViewPlaylists:
			p := a.activeLists()
			if p.Mode == components.PlaylistModeList {
				if len(p.Items) > 0 {
					add("Enter", "Open playlist")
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
func (a App) actionKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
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
				k := tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(item.Key)}
				switch item.Key {
				case "Enter":
					k = tea.KeyMsg{Type: tea.KeyEnter}
				case "F2":
					k = tea.KeyMsg{Type: tea.KeyF2}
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

func (a App) footer(w int, pb model.PlaybackState, setup bool) string {
	th := a.theme
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	var hints []components.Hint
	add := func(key, desc string) { hints = append(hints, components.Hint{Key: key, Desc: desc}) }
	general := false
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
		add("Esc", "back")
		add(".", "actions")
		if a.edit.undo != nil {
			add("u", "undo")
		}
		if !a.queue.IsEmpty() {
			add("c", "clear")
			add("Enter", "play")
			add("Home/End", "jump")
			add("S", "save")
		}
	case a.isSearchInputFocused():
		add("Enter", "search")
		add("Esc", "back")
		add("Ctrl+U", "clear")
		if a.search.Results != nil {
			add("Tab", "results")
		}
	case a.focus == model.FocusSidebar:
		add("←→", "tabs")
		add("Enter", "open")
		add("F3", "queue")
		add("?", "help")
	case setup || (a.view == model.ViewPlex && a.plex.filtering):
		add("Esc", "back")
		if a.plex.stage == plexManual || a.plex.filtering {
			add("Ctrl+U", "clear")
		}
		if a.plex.stage == plexPicker || a.plex.stage == plexServers {
			add("c", "change account")
		}
	default:
		general = true
		add("F3", fmt.Sprintf("queue %d", a.queue.Len()))
		add(".", "actions")
		if a.view == model.ViewPlex {
			add("/", "filter")
		}
		if a.view == model.ViewPlaylists {
			add("Esc", "back")
		} else {
			add("F2", "playlists")
		}
		add("?", "help")
	}
	if general || (a.focus == model.FocusRight && !a.edit.clear && a.view != model.ViewHelp && a.actions == nil) {
		if pb.IsPlaying {
			add("Space", "pause")
		} else if pb.Track != nil {
			add("Space", "resume")
		} else if !a.queue.IsEmpty() {
			add("Space", "start")
		}
	}
	if general {
		if pb.Track != nil {
			add("v", "visualizer")
			if a.showLyrics {
				add("l", "hide lyrics")
			} else {
				add("l", "show lyrics")
			}
			add("n/p", "skip")
		}
		add("Tab", "focus")
		add("q", "quit")
	}
	right := ""
	if w >= 70 {
		right = dim.Render(fmt.Sprintf("Vol %d%% ", pb.Volume))
	}
	line := " " + components.ShortcutStrip(th, w-lipgloss.Width(right)-2, hints)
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
