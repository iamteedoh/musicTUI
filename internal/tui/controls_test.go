// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI controls tests
// ## Date Created: 2026-12-12
// ## Description: Exercise visible shortcuts, playlist boundaries and queue edits through Bubble Tea.

package tui

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/lipgloss"
	"github.com/iamteedoh/musicTUI/internal/audio"
	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/plex"
	sp "github.com/iamteedoh/musicTUI/internal/spotify"
	"github.com/iamteedoh/musicTUI/internal/theme"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
	"github.com/muesli/termenv"
)

func pressControls(a *App, keys ...string) {
	for _, s := range keys {
		key := tea.KeyPressMsg{Text: s}
		specials := map[string]rune{"enter": tea.KeyEnter, "up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight, "esc": tea.KeyEsc, "F2": tea.KeyF2, "F3": tea.KeyF3, "tab": tea.KeyTab}
		if k, ok := specials[s]; ok {
			key = tea.KeyPressMsg{Code: k}
		}
		m, _ := a.Update(key)
		*a = m.(App)
	}
}

func queueFixture(t *testing.T) App {
	t.Helper()
	t.Setenv(config.DirEnvVar, t.TempDir())
	profile := plex.Profile{Server: "https://example.invalid", Library: plex.Library{Key: "7"}}
	if err := profile.Save(); err != nil {
		t.Fatal(err)
	}
	a := NewApp(config.Default(), "", "test")
	a.width, a.height = 110, 32
	a.plex.stage = plexBrowse
	a.plex.client = &plex.Client{}
	for _, id := range []string{"1", "2", "3"} {
		a.plex.all = append(a.plex.all, model.Track{ID: "plex:" + id, PlexPart: "/library/parts/" + id, Name: "Song " + id, Duration: time.Minute})
	}
	a.plex.filter()
	return a
}

func TestQueueControlsAndPersistentClear(t *testing.T) {
	a := queueFixture(t)
	pressControls(&a, "a", "down", "a", "down", "N")
	if a.queue.Len() != 3 || a.queue.Tracks[0].ID != "plex:3" || a.queue.Index != -1 {
		t.Fatal("wrong play-next order")
	}
	if err := a.SaveSession(); err != nil {
		t.Fatal(err)
	}
	b := NewApp(config.Default(), "", "test")
	b.plex.client = a.plex.client
	b.plex.all = a.plex.all
	b.plex.stage = plexBrowse
	b.restorePlex()
	if b.queue.Len() != 3 || b.queue.Index != -1 || b.playback.Track != nil {
		t.Fatal("unplayed queue lost or started")
	}
	b.stageSong(0, 5000)
	pressControls(&b, "Q", "J", "K", "down", "d", "u", "K")
	if b.queue.Index != 1 || b.playback.Track.ID != "plex:3" || b.queue.Len() != 3 || b.playback.Position != 5*time.Second {
		t.Fatal("queue edit interrupted paused song")
	}
	pressControls(&b, "c", "esc")
	if b.queue.Len() != 3 {
		t.Fatal("cancelled clear changed queue")
	}
	pressControls(&b, "c", "k")
	if b.queue.Len() != 1 || b.queue.Current().ID != "plex:3" || !b.resumePending {
		t.Fatal("keep current discarded song")
	}
	pressControls(&b, "c", "y", "esc")
	if b.playback.Track != nil || b.resumePending || b.focus != model.FocusContent || !b.queue.IsEmpty() {
		t.Fatal("clear did not reset player")
	}
	if err := b.SaveSession(); err != nil {
		t.Fatal(err)
	}
	if saved := NewApp(config.Default(), "", "test").saved; saved.Song != "" || len(saved.PlexIDs) > 0 {
		t.Fatal("cleared queue revived on restart")
	}
}

func TestEnterAndListControls(t *testing.T) {
	a := queueFixture(t)
	pressControls(&a, "enter")
	if a.queue.Len() != 1 {
		t.Fatal("Enter queued entire library")
	}
	pressControls(&a, "down", "a", "down", "enter")
	if a.queue.Len() != 3 || a.queue.Current().ID != "plex:3" || a.queue.Next().ID != "plex:2" {
		t.Fatal("play now discarded upcoming song")
	}
	pressControls(&a, "L", "n")
	if a.modal.Active || a.queue.Index != 2 {
		t.Fatal("declining list replacement changed queue")
	}
	pressControls(&a, "L", "y")
	if a.queue.Current().ID != "plex:3" || a.queue.Len() != 3 {
		t.Fatal("confirmed list did not play from selection")
	}
	pressControls(&a, ".", "down", "enter")
	if a.queue.Len() != 4 || a.actions != nil {
		t.Fatal("action menu did not run advertised command")
	}
	pressControls(&a, "/", "a", "Q", "N", ".", "S", "esc")
	if a.queue.Len() != 4 || a.focus != model.FocusContent || a.modal.Active {
		t.Fatal("filter text triggered commands")
	}
}

func TestPlexPlaylistControlsAreScoped(t *testing.T) {
	a := queueFixture(t)
	a.pls.selected = true
	a.pls.lists.Items = []model.Playlist{{ID: "32", Name: "From server", Smart: true}, {ID: "40", Name: "Regular"}}
	a.playlist.Items = []model.Playlist{{ID: "32", Name: "From Spotify"}}
	a.client = &sp.Client{}
	pressControls(&a, "F2", "enter")
	id := a.pls.request
	pressControls(&a, "esc")
	update := func(gen int) {
		m, _ := a.Update(plexListsResult{request: gen, client: a.plex.client, playlist: "32", tracks: a.plex.all})
		a = m.(App)
	}
	update(id)
	if len(a.pls.lists.Tracks) != 0 {
		t.Fatal("stale playlist opened after Back")
	}
	pressControls(&a, "enter")
	update(a.pls.request)
	pressControls(&a, "down", "A", "S")
	if len(a.modal.PickerItems) != 2 || a.modal.PickerItems[1].ID != "40" || a.modal.Action != components.ActionSavePlex {
		t.Fatal("offered smart or Spotify write target")
	}
	pressControls(&a, "enter")
	if a.modal.Kind != components.ModalInput || a.modal.TrackURI != "plex:2" {
		t.Fatal("new playlist lost song")
	}
	pressControls(&a, "esc", "d", "m", "R")
	if a.modal.Active || a.queue.Len() != 3 || a.queuePlex != a.plex.client {
		t.Fatal("Spotify management leaked into Plex playlist")
	}
	pressControls(&a, "t")
	if !strings.Contains(stripANSI(a.View().Content), "From Spotify") {
		t.Fatal("Spotify selection inaccessible")
	}
	pressControls(&a, "t")
	if a.activeLists().TrackSelected != 1 {
		t.Fatal("switch discarded playlist position")
	}
	if err := a.SaveSession(); err != nil {
		t.Fatal(err)
	}
	b := NewApp(config.Default(), "", "test")
	if b.view != model.ViewPlaylists || !b.pls.selected || b.saved.PlexList != "32" || b.saved.PlexListSong != "plex:2" {
		t.Fatal("Plex playlist bookmark missing")
	}
}

func TestControlLayoutsAndSearchTyping(t *testing.T) {
	a := queueFixture(t)
	pressControls(&a, "a")
	for _, key := range []string{".", "esc", "Q", "c", "esc", "esc", "?", "?", "F2", "t", "t", "P", "S", "esc"} {
		pressControls(&a, key)
		for _, size := range [][2]int{{42, 14}, {53, 18}, {80, 24}, {122, 42}} {
			a.width, a.height = size[0], size[1]
			if f := a.View().Content; lipgloss.Width(f) > a.width || lipgloss.Height(f) != a.height {
				t.Fatalf("bad layout after %s at %v", key, size)
			}
		}
	}
	a.view = model.ViewSearch
	a.focus = model.FocusContent
	pressControls(&a, "a", "Q", ".", "?", "N", "S", "q")
	if a.search.Query != "aQ.?NSq" || a.queue.Len() != 1 {
		t.Fatal("search typing leaked")
	}
}

func TestMixedQueueSurvivesEitherLoginOrder(t *testing.T) {
	a := queueFixture(t)
	a.client = &sp.Client{}
	a.home.Username = "fixture-user"
	a.queuePlex = a.plex.client
	a.queue.SetQueue([]model.Track{a.plex.all[0], {ID: "spotify-id", Name: "Other service", Duration: time.Minute}, a.plex.all[0]}, 2)
	a.stageSong(2, 15000)
	if err := a.SaveSession(); err != nil {
		t.Fatal(err)
	}
	for _, first := range []bool{true, false} {
		b := NewApp(config.Default(), "", "test")
		spotifyLogin := func() { b.client = a.client; b.home.Username = a.home.Username; b.restoreSpotify() }
		plexLogin := func() {
			b.plex.client = a.plex.client
			b.plex.all = a.plex.all
			b.plex.stage = plexBrowse
			b.restorePlex()
		}
		if first {
			spotifyLogin()
		} else {
			plexLogin()
		}
		if err := b.SaveSession(); err != nil {
			t.Fatal(err)
		}
		if len(NewApp(config.Default(), "", "test").saved.Order) != 3 {
			t.Fatal("lost offline service on early exit")
		}
		if first {
			plexLogin()
		} else {
			spotifyLogin()
		}
		if b.queue.Len() != 3 || b.queue.Index != 2 || b.queue.Tracks[1].ID != "spotify-id" || b.playback.Position != 15*time.Second || b.queuePlex == nil {
			t.Fatal("mixed queue lost position or service")
		}
	}
}

func TestMenuShortcutsDoNotOpenHiddenFilter(t *testing.T) {
	a := queueFixture(t)
	pressControls(&a, ".", "/")
	if !a.plex.filtering || a.actions != nil {
		t.Fatal("menu still covers filter")
	}
	pressControls(&a, "esc", "F3", "esc", "F2")
	if !a.pls.selected || a.view != model.ViewPlaylists {
		t.Fatal("Plex not selected")
	}
}

func TestHighlightMovesThroughStationaryPages(t *testing.T) {
	a := queueFixture(t)
	a.client = &sp.Client{}
	songName := regexp.MustCompile("Song[0-9]{2}")
	var tracks []model.Track
	for i := 1; i <= 80; i++ {
		tracks = append(tracks, model.Track{ID: fmt.Sprint(i), Name: fmt.Sprintf("Song%02d", i)})
	}
	a.plex.all = tracks
	a.plex.filter()
	a.queue.SetQueue(tracks, -1)
	a.search.SetResults(model.SearchResults{Tracks: tracks})
	a.library = a.plex.list
	a.pls.lists.Mode = components.PlaylistModeTracks
	a.pls.lists.Tracks = tracks
	a.pls.lists.TracksTotal = uint32(len(tracks))
	a.playlist = a.pls.lists
	for _, height := range []int{14, 24, 42} {
		a.width, a.height = 74, height
		for _, list := range []string{"plex", "liked", "search", "plex playlist", "spotify playlist", "queue"} {
			a.focus = model.FocusContent
			switch list {
			case "plex":
				a.view = model.ViewPlex
				a.plex.list.Selected = 0
			case "liked":
				a.view = model.ViewLibrary
				a.library.Selected = 0
			case "search":
				a.view = model.ViewSearch
				a.search.SelectedResult = 0
			case "plex playlist", "spotify playlist":
				a.view = model.ViewPlaylists
				a.pls.selected = list == "plex playlist"
				a.activeLists().TrackSelected = 0
			case "queue":
				a.focus = model.FocusRight
				a.queueCursor = 0
			}
			visible := func() ([]string, int) {
				var songs []string
				selected := -1
				for row, line := range strings.Split(stripANSI(a.View().Content), "\n") {
					if name := songName.FindString(line); name != "" {
						songs = append(songs, name)
						if strings.Contains(line, "›") {
							selected = row
						}
					}
				}
				return songs, selected
			}
			page, top := visible()
			if len(page) < 2 || top < 0 {
				t.Fatalf("%s height %d: no initial highlight in %v", list, height, page)
			}
			for range len(page) - 1 {
				pressControls(&a, "down")
			}
			last, bottom := visible()
			if !slices.Equal(page, last) || bottom <= top {
				t.Fatalf("%s height %d: page %v moved to %v or cursor stayed still", list, height, page, last)
			}
			if bottom-top != len(page)-1 {
				t.Fatalf("%s height %d: %d tracks occupy %d rows", list, height, len(page), bottom-top+1)
			}
			pressControls(&a, "down")
			next, first := visible()
			if first != top || len(next) == 0 || next[0] != tracks[len(page)].Name {
				t.Fatalf("%s height %d: skipped a row paging forward to %v", list, height, next)
			}
			pressControls(&a, "up")
			back, at := visible()
			if at != bottom || !slices.Equal(page, back) {
				t.Fatalf("%s height %d: failed to return to previous page", list, height)
			}
		}
	}
}

func TestQueueColumnsStayAligned(t *testing.T) {
	a := queueFixture(t)
	tracks := make([]model.Track, 100)
	tracks[98] = model.Track{Name: "One", Artists: []model.Artist{{Name: "First"}}, Duration: 4 * time.Minute, PlexPart: "/part"}
	tracks[99] = model.Track{Name: strings.Repeat("東京", 30), Artists: []model.Artist{{Name: "Second"}}, Duration: 12 * time.Minute}
	a.queue.SetQueue(tracks, 98)
	a.queueCursor = 98
	a.focus = model.FocusContent
	compact := strings.Split(stripANSI(a.queueView(29, 4)), "\n")
	if len(compact) != 3 || !strings.Contains(compact[1], "99  One") || !strings.Contains(compact[2], "100  東京") ||
		!strings.HasSuffix(compact[2], "12:00 ") || lipgloss.Width(compact[2]) != 29 {
		t.Fatalf("compact preview lost title, number or time: %q", compact)
	}
	column := func(s, value string) int {
		t.Helper()
		before, _, ok := strings.Cut(s, value)
		if !ok {
			t.Fatalf("missing %q in %q", value, s)
		}
		return lipgloss.Width(before)
	}
	for _, focus := range []model.FocusMode{model.FocusContent, model.FocusRight} {
		a.focus = focus
		for _, width := range []int{40, 45, 58, 64, 100} {
			// The full editor fits all 100 tracks so 99 and 100 share a page.
			height := 7
			if focus == model.FocusRight {
				height = 110
			}
			rows := strings.Split(stripANSI(a.queueView(width, height)), "\n")
			var header string
			for _, row := range rows {
				if strings.Contains(row, "TITLE") {
					header = row
				}
			}
			first, second := rows[len(rows)-2], rows[len(rows)-1]
			for _, row := range []string{header, first, second} {
				if lipgloss.Width(row) != width {
					t.Fatalf("expected %d cells in %q", width, row)
				}
			}
			if column(first, "One") != column(header, "TITLE") || column(second, "東京") != column(header, "TITLE") ||
				column(first, "First") != column(header, "ARTIST") || column(second, "Second") != column(header, "ARTIST") ||
				column(first, "4:00") != column(header, "TIME") || column(second, "12:00")+1 != column(header, "TIME") ||
				!strings.Contains(second, "…") {
				t.Fatalf("misaligned queue at %d:\n%s\n%s\n%s", width, header, first, second)
			}
			if focus == model.FocusRight && width >= 45 {
				if column(first, "Plex") != column(header, "SOURCE") || column(second, "Spotify") != column(header, "SOURCE") {
					t.Fatalf("source shifted at %d", width)
				}
			}
		}
	}
}

func TestQueueFollowsCompletionUnlessBrowsing(t *testing.T) {
	a := queueFixture(t)
	pressControls(&a, "A", "F3")
	a.stageSong(0, 0)
	a.resumePending = false
	end := func() {
		m, _ := a.Update(AudioEventMsg{Event: audio.Event{Kind: "end_of_track"}})
		a = m.(App)
	}
	pressControls(&a, "r", "r", "down", "enter")
	if a.queue.Repeat != model.RepeatOff || a.playback.Repeat != model.RepeatOff || a.queue.Index != 1 {
		t.Fatal("selecting a song left repeat one active")
	}
	end()
	if a.queue.Index != 2 || a.queueCursor != 2 {
		t.Fatal("selection did not follow automatic playback")
	}
	end()
	if a.queue.Index != 2 || a.playback.IsPlaying {
		t.Fatal("queue did not stop at its last entry")
	}
	pressControls(&a, "r", "up")
	end()
	if a.queue.Index != 0 || a.queueCursor != 1 || a.queue.Repeat != model.RepeatContext {
		t.Fatal("repeat all lost the browsing cursor or failed to wrap")
	}
	pressControls(&a, "r")
	end()
	if a.queue.Index != 0 || a.queueCursor != 1 || a.queue.Repeat != model.RepeatTrack {
		t.Fatal("intentional repeat one did not keep the song")
	}
	pressControls(&a, "n")
	if a.queue.Index != 1 || a.queue.Repeat != model.RepeatOff {
		t.Fatal("skip carried repeat one to the next song")
	}
}

func TestRepeatIndicatorAlwaysFits(t *testing.T) {
	a := queueFixture(t)
	pressControls(&a, "A", "F3")
	a.stageSong(0, 0)
	for _, mode := range []model.RepeatMode{model.RepeatTrack, model.RepeatContext} {
		a.setRepeat(mode)
		a.noticeText = ""
		for _, size := range [][2]int{{42, 14}, {100, 24}, {150, 48}} {
			a.width, a.height = size[0], size[1]
			for _, immersive := range []bool{false, true} {
				a.immersive = immersive
				frame := a.View().Content
				if !strings.Contains(stripANSI(frame), "r Repeat "+strings.ToLower(mode.String())) || lipgloss.Width(frame) > a.width || lipgloss.Height(frame) != a.height {
					t.Fatalf("mode %v clipped at %v, listening %t", mode, size, a.immersive)
				}
			}
		}
	}
}

func TestPlayNowAndNextReuseQueuedSong(t *testing.T) {
	a := queueFixture(t)
	pressControls(&a, "enter", "A")
	if a.queue.Len() != 3 || a.queue.Tracks[1].ID != "plex:2" {
		t.Fatal("queueing the list duplicated the opener")
	}
	pressControls(&a, "down", "down", "N", "N")
	if a.queue.Len() != 3 || a.queue.Tracks[1].ID != "plex:3" || a.queue.Tracks[2].ID != "plex:2" {
		t.Fatal("play next duplicated an upcoming entry")
	}
	pressControls(&a, "up", "enter")
	if a.queue.Len() != 3 || a.queue.Current().ID != "plex:2" || a.queue.Tracks[2].ID != "plex:3" {
		t.Fatal("play now left another copy in the queue")
	}
}

func TestShortcutLegendsKeepTerminalBackground(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
	a := queueFixture(t)
	a.width, a.height = 165, 40
	a.view, a.focus = model.ViewHome, model.FocusContent
	a.theme = theme.ForTerminal("midnight_neon", "#111b21")
	a.playback.Track = &a.plex.all[0]
	footer := a.footer(a.width, a.playback, false)
	keys := lipgloss.NewStyle().Foreground(a.theme.Controls().KeyFg).Bold(true)
	for _, key := range []string{"b/B", "Space", "Ctrl+T", "?"} {
		if !strings.Contains(footer, keys.Render(key)) {
			t.Errorf("missing unshaded, accent-colored %q in %q", key, footer)
		}
	}
	for _, line := range []string{footer, a.titleBar(), components.TrackHints(a.theme, a.width)} {
		if !strings.Contains(line, "38;2;") || strings.Contains(line, "48;2;") {
			t.Errorf("expected colored text on the terminal background, got %q", line)
		}
	}
}

func TestLegendsHaveBreathingRoom(t *testing.T) {
	a := queueFixture(t)
	for len(a.plex.all) < 100 {
		a.plex.all = append(a.plex.all, a.plex.all...)
	}
	a.plex.filter()
	a.playback.Track = &a.plex.all[0]
	for _, size := range [][2]int{{175, 63}, {110, 42}, {80, 24}, {74, 18}, {42, 14}} {
		a.width, a.height = size[0], size[1]
		frame := strings.Split(stripANSI(a.View().Content), "\n")
		if len(frame) != a.height {
			t.Fatalf("%v: wrong height", size)
		}
		if a.height >= 28 && strings.TrimSpace(frame[len(frame)-2]) != "" {
			t.Fatalf("%v: transport runs into footer", size)
		}
		legend := -1
		for i, line := range frame {
			if strings.Contains(line, "Enter") && strings.Contains(line, "play") {
				legend = i
				break
			}
		}
		above := strings.TrimSpace(strings.NewReplacer("│", "", "┃", "").Replace(frame[legend-1]))
		if legend < 1 || above != "" {
			t.Fatalf("%v: last song touches shortcut strip", size)
		}
	}
}
