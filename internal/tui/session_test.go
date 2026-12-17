// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI resume tests
// ## Date Created: 2026-12-12
// ## Description: Check private session bookmarks and restore after library changes.

package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/plex"
	sp "github.com/iamteedoh/musicTUI/internal/spotify"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
)

func TestResumeReturnsToPlayingPage(t *testing.T) {
	t.Setenv(config.DirEnvVar, t.TempDir())
	profile := plex.Profile{Server: "https://example.invalid", Library: plex.Library{Key: "1"}}
	if err := profile.Save(); err != nil {
		t.Fatal(err)
	}
	var tracks []model.Track
	for i := range 350 {
		tracks = append(tracks, model.Track{ID: fmt.Sprintf("plex:%d", i), Name: fmt.Sprintf("Song%03d", i),
			PlexPart: "/part", Duration: time.Minute})
	}
	load := func() App {
		a := NewApp(config.Default(), "", "test")
		a.width, a.height = 150, 36
		m, _ := a.Update(plexResult{profile: profile, client: &plex.Client{}, tracks: tracks})
		return m.(App)
	}
	row := func(a App) int {
		for y, line := range strings.Split(ansi.Strip(a.View().Content), "\n") {
			if strings.Contains(line, "▶") && strings.Contains(line, "Song263") {
				return y
			}
		}
		return -1
	}
	a := load()
	// The queue can be shuffled. Its position is unrelated to the
	// physical row in the Plex library.
	a.queue.SetQueue([]model.Track{tracks[195], tracks[263], tracks[17]}, 1)
	a.queuePlex = a.plex.client
	a.playback = model.PlaybackState{Track: a.queue.Current(), Position: 12 * time.Second, IsPlaying: true}
	a.library.PlayingTrackID = a.playback.Track.ID
	a.plex.list.Selected = 263
	want := row(a)
	a.plex.list.Selected = 5
	if err := a.SaveSession(); err != nil {
		t.Fatal(err)
	}
	b := load()
	if b.plex.list.Selected != 5 || !b.resumePending {
		t.Fatal("opening the browser lost the separate browsing cursor")
	}
	m, _ := b.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
	b = m.(App)
	if b.plex.list.Selected != 263 || b.focus != model.FocusContent || b.view != model.ViewPlex ||
		b.queueCursor != 1 || b.playback.Position != 12*time.Second || want < 0 || row(b) != want {
		t.Fatalf("resume selected %d on screen row %d, want 263 on row %d", b.plex.list.Selected, row(b), want)
	}
	m, _ = b.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	b = m.(App)
	if got := b.plex.list.Selected; got != 264 {
		t.Fatalf("down after resume selected %d", got)
	}
	// Pausing, seeking and resuming again must not pull the cursor back.
	b.resumePending = true
	m, _ = b.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	if got := m.(App).plex.list.Selected; got != 264 {
		t.Fatalf("ordinary resume moved the cursor to %d", got)
	}

	// On narrow screens, the lyrics panel takes rows out of the track list.
	// Reopening it would change which page the highlighted track falls on.
	a.width, a.height, a.showLyrics = 74, 24, false
	a.plex.list.Selected = 263
	want = row(a)
	if err := a.SaveSession(); err != nil {
		t.Fatal(err)
	}
	b = load()
	b.width, b.height = a.width, a.height
	m, _ = b.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	if got := row(m.(App)); got != want || want < 0 {
		t.Fatalf("narrow resume moved the playing row from %d to %d", want, got)
	}
}

func TestResumePlexFilterAndQueue(t *testing.T) {
	for _, tc := range []struct{ filter, want string }{{"Band", "Band"}, {"Elsewhere", ""}, {"queue", "queue"}} {
		t.Run(tc.filter, func(t *testing.T) {
			a := queueFixture(t)
			a.plex.all[0].Name = "Band"
			a.plex.all[0].Artists = []model.Artist{{Name: "Elsewhere"}}
			a.plex.all[1].Artists = []model.Artist{{Name: "Band"}}
			a.plex.all[2].Artists = []model.Artist{{Name: "Band"}}
			a.plex.query, a.plex.filterField = tc.filter, plexFilterArtist
			a.plex.filter()
			a.queue.SetQueue(a.plex.all, 2)
			a.queuePlex, a.playback.Track = a.plex.client, a.queue.Current()
			if tc.filter == "queue" {
				a.toggleQueue()
				a.queueCursor = 0
			}
			if err := a.SaveSession(); err != nil {
				t.Fatal(err)
			}
			b := NewApp(config.Default(), "", "test")
			m, _ := b.Update(plexResult{profile: a.plex.profile, client: &plex.Client{}, tracks: a.plex.all})
			b = m.(App)
			m, _ = b.Update(tea.KeyPressMsg{Code: tea.KeySpace})
			b = m.(App)
			if tc.filter == "queue" {
				if b.focus != model.FocusRight || b.queueCursor != 2 {
					t.Fatalf("queue focus=%v, cursor=%d", b.focus, b.queueCursor)
				}
			} else if sel := b.plex.list.SelectedTrack(); sel == nil || sel.ID != "plex:3" || b.plex.query != tc.want ||
				tc.want != "" && (b.plex.filterField != plexFilterArtist || b.plex.list.Selected != 1) {
				t.Fatalf("resumed the wrong row in %q (%s), selected %d", b.plex.query, b.plex.filterField, b.plex.list.Selected)
			}
		})
	}
}

func TestResumeBeforePlexPlaylistArrives(t *testing.T) {
	a := queueFixture(t)
	a.navigate(model.ViewPlaylists)
	a.pls.selected = true
	p := &a.pls.lists
	p.Items = []model.Playlist{{ID: "mix"}}
	p.Select()
	p.Tracks = append([]model.Track{a.plex.all[2]}, a.plex.all...)
	p.TracksLoading = false
	for _, tc := range []struct {
		queue         []model.Track
		index, cursor int
	}{
		{p.Tracks, 3, 1},     // Play the whole list, then browse elsewhere.
		{p.Tracks[3:], 0, 3}, // Play only the second copy of the same song.
	} {
		p.TrackSelected = tc.cursor
		a.queue.SetQueue(tc.queue, tc.index)
		a.queuePlex, a.playback.Track = a.plex.client, a.queue.Current()
		if err := a.SaveSession(); err != nil {
			t.Fatal(err)
		}
		b := NewApp(config.Default(), "", "test")
		step := func(msg any) { m, _ := b.Update(msg); b = m.(App) }
		step(plexResult{profile: a.plex.profile, client: &plex.Client{}, tracks: a.plex.all})
		step(tea.KeyPressMsg{Code: tea.KeySpace})
		step(plexListsResult{client: b.plex.client, request: b.pls.request, items: p.Items})
		step(plexListsResult{client: b.plex.client, request: b.pls.request, playlist: "mix", tracks: p.Tracks})
		if b.view != model.ViewPlaylists || b.focus != model.FocusContent || !b.pls.selected ||
			b.pls.lists.TrackSelected != 3 || b.queue.Index != tc.index {
			t.Fatalf("lost playing occurrence: view %d, row %d, queue %d", b.view, b.pls.lists.TrackSelected, b.queue.Index)
		}
	}
}

func TestResumeWhileSpotifyIsLoading(t *testing.T) {
	for _, view := range []model.View{model.ViewLibrary, model.ViewPlaylists} {
		t.Setenv(config.DirEnvVar, t.TempDir())
		cfg := config.Default()
		cfg.Spotify.ClientID = "fixture"
		a := NewApp(cfg, "", "test")
		a.view, a.client, a.home.Username = view, &sp.Client{}, "listener"
		a.playlist.Items = []model.Playlist{{ID: "mix"}}
		a.playlist.Select()
		tracks := []model.Track{{ID: "a"}, {ID: "b"}, {ID: "c"}}
		a.playlist.Tracks, a.playlist.TracksLoading = tracks, false
		a.library.Tracks = tracks
		a.queue.SetQueue(tracks, 2)
		a.playback.Track = a.queue.Current()
		if err := a.SaveSession(); err != nil {
			t.Fatal(err)
		}
		b := NewApp(cfg, "", "test")
		step := func(msg any) tea.Cmd { m, cmd := b.Update(msg); b = m.(App); return cmd }
		step(AuthSuccessMsg{Username: "listener", Client: &sp.Client{}})
		step(tea.KeyPressMsg{Code: tea.KeySpace})
		var selected int
		if view == model.ViewLibrary {
			if step(LibraryLoadedMsg{Tracks: tracks[:2], Total: 3}) == nil {
				t.Fatal("stopped loading before the resumed song")
			}
			step(LibraryLoadedMsg{Tracks: tracks[2:], Total: 3, Offset: 2})
			selected = b.library.Selected
		} else {
			step(PlaylistsLoadedMsg{Playlists: a.playlist.Items, Total: 1})
			step(PlaylistTracksLoadedMsg{PlaylistID: "mix", Tracks: tracks[:2], Total: 3})
			step(PlaylistTracksLoadedMsg{PlaylistID: "mix", Tracks: tracks[2:], Total: 3, Offset: 2})
			selected = b.playlist.TrackSelected
		}
		if b.view != view || b.focus != model.FocusContent || selected != 2 || b.revealSong != "" {
			t.Fatalf("view %d resumed on view %d, focus %d, row %d", view, b.view, b.focus, selected)
		}
	}
}

func TestResumeRespectsBrowsingDuringPagination(t *testing.T) {
	for _, view := range []model.View{model.ViewLibrary, model.ViewPlaylists} {
		t.Setenv(config.DirEnvVar, t.TempDir())
		a := NewApp(config.Default(), "", "test")
		a.onboard.Close()
		a.navigate(view)
		a.client = &sp.Client{}
		tracks := []model.Track{{ID: "a"}, {ID: "b"}, {ID: "c"}}
		a.queue.SetQueue(tracks, 2)
		a.stageSong(2, 1234)
		a.bookmarked = true
		a.library.Tracks, a.library.Total = tracks[:2], 3
		a.playlist.Items = []model.Playlist{{ID: "mix"}}
		a.playlist.Select()
		a.playlist.Tracks = tracks[:2]
		a.pendingSong, a.pendingLiked = "a", "a"
		step := func(msg any) { m, _ := a.Update(msg); a = m.(App) }
		step(tea.KeyPressMsg{Code: tea.KeySpace})
		if a.revealSong != "c" {
			t.Fatal("resume did not wait for the next page")
		}
		step(tea.KeyPressMsg{Code: tea.KeyDown})
		if view == model.ViewLibrary {
			step(LibraryLoadedMsg{Tracks: tracks[2:], Total: 3, Offset: 2})
			if a.library.Selected != 1 || a.pendingSong != "a" {
				t.Fatal("a late page moved the cursor or lost the playlist bookmark")
			}
		} else {
			step(PlaylistTracksLoadedMsg{PlaylistID: "mix", Tracks: tracks[2:], Total: 3, Offset: 2})
			if a.playlist.TrackSelected != 1 || a.pendingLiked != "a" {
				t.Fatal("a late page moved the cursor or lost the Liked Songs bookmark")
			}
		}
		if a.revealSong != "" || a.view != view || a.focus != model.FocusContent {
			t.Fatalf("resume still waiting or moved focus in view %d", view)
		}
	}
}

func TestResumeRemovedPlaylistSongUsesQueue(t *testing.T) {
	t.Setenv(config.DirEnvVar, t.TempDir())
	a := NewApp(config.Default(), "", "test")
	a.onboard.Close()
	a.navigate(model.ViewPlaylists)
	a.queue.SetQueue([]model.Track{{ID: "a"}, {ID: "b"}}, 1)
	a.stageSong(1, 1234)
	a.bookmarked = true
	a.playlist.Items = []model.Playlist{{ID: "mix"}}
	a.playlist.Select()
	m, _ := a.Update(tea.KeyPressMsg{Code: tea.KeySpace})
	m, _ = m.(App).Update(PlaylistTracksLoadedMsg{PlaylistID: "mix", Tracks: []model.Track{{ID: "a"}}, Total: 1})
	a = m.(App)
	if a.focus != model.FocusRight || a.queueCursor != 1 || a.revealSong != "" {
		t.Fatalf("missing item did not reveal queue track: focus=%d, row=%d", a.focus, a.queueCursor)
	}
}

func TestPlexBookmarkRestoresSelectionAndPausedAudioIndependently(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(config.DirEnvVar, dir)
	profile := plex.Profile{Server: "https://example.invalid", Token: "private-token", Library: plex.Library{Key: "1", Folder: "/server/path"}}
	if err := profile.Save(); err != nil {
		t.Fatal(err)
	}
	tracks := []model.Track{
		{ID: "plex:0", Name: "On air", PlexPart: "/private/old", Duration: time.Minute},
		{ID: "plex:1", Name: "Skip me", PlexPart: "/private/hidden"},
		{ID: "plex:2", Name: "On hold", PlexPart: "/private/other"},
	}
	load := func(items []model.Track) App {
		a := NewApp(config.Default(), "", "test")
		m, _ := a.Update(plexResult{profile: a.plex.profile, client: &plex.Client{}, tracks: items})
		return m.(App)
	}
	a := load(tracks)
	a.plex.query = "On "
	a.plex.filter()
	a.queue.SetQueue(a.plex.list.Tracks, 0)
	a.queuePlex = a.plex.client
	a.playback.Track = a.queue.Current()
	a.playback.Position = 12345 * time.Millisecond
	a.playback.IsPlaying = true
	a.plex.list.Selected = 1
	if err := a.SaveSession(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "session.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"example.invalid", "private-token", "/server/path", "/private/", "Skip me"} {
		if strings.Contains(string(data), s) {
			t.Fatalf("unexpected saved field %q", s)
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// Windows synthesizes mode bits from the read-only attribute, not the file ACL.
	if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
		t.Fatalf("expected private bookmark, got permissions %04o", info.Mode().Perm())
	}
	// Quitting while the saved server is still connecting must not lose the bookmark.
	if err := NewApp(config.Default(), "", "test").SaveSession(); err != nil {
		t.Fatal(err)
	}
	tracks[0].PlexPart = "/private/new"
	b := load([]model.Track{tracks[2], tracks[1], tracks[0]})
	if b.plex.query != "On " || b.plex.list.Selected != 0 || b.plex.list.SelectedTrack().ID != "plex:2" {
		t.Fatal("lost filter or browsing position")
	}
	if !b.resumePending || b.playback.IsPlaying || b.playback.Position != a.playback.Position || b.playback.Track.PlexPart != "/private/new" || b.queue.Len() != 2 || b.queue.Next().ID != "plex:2" {
		t.Fatal("wrong paused track, offset or queue after refresh")
	}
	if missing := load(tracks[1:]); missing.resumePending || missing.playback.Track != nil {
		t.Fatal("selected an unrelated song when the saved one disappeared")
	}
	profile.Library.Key = "2"
	if err := profile.Save(); err != nil {
		t.Fatal(err)
	}
	if other := load(tracks); other.resumePending || other.plex.query != "" {
		t.Fatal("bookmark crossed libraries")
	}
}

func TestSpotifyBookmarkAfterSortingAndPagination(t *testing.T) {
	t.Setenv(config.DirEnvVar, t.TempDir())
	cfg := config.Default()
	cfg.Spotify.ClientID = "fixture"
	a := NewApp(cfg, "", "test")
	a.view = model.ViewPlaylists
	a.home.Username = "listener"
	a.client = &sp.Client{}
	lists := []model.Playlist{{ID: "m", Name: "Mix"}, {ID: "a", Name: "Ambient"}}
	tracks := []model.Track{{ID: "a", Name: "First"}, {ID: "b", Name: "Second", Duration: time.Minute}}
	a.playlist.Items = lists
	a.playlist.Select()
	a.playlist.Tracks = tracks
	a.playlist.TracksLoading = false
	a.playlist.TrackSelected = 1
	a.library.Tracks = tracks
	a.library.Selected = 1
	a.queue.SetQueue(tracks, 1)
	a.playback.Track = a.queue.Current()
	a.playback.Position = 21 * time.Second
	if err := a.SaveSession(); err != nil {
		t.Fatal(err)
	}
	b := NewApp(cfg, "", "test")
	if b.view != model.ViewPlaylists || b.focus != model.FocusContent {
		t.Fatal("did not reopen playlists")
	}
	step := func(msg any) bool { m, cmd := b.Update(msg); b = m.(App); return cmd != nil }
	step(AuthSuccessMsg{Username: "listener", Client: &sp.Client{}})
	if !b.resumePending || b.playback.Position != 21*time.Second || b.playback.Track.ID != "b" {
		t.Fatal("missing paused song")
	}
	if !step(PlaylistsLoadedMsg{Playlists: lists, Total: 2}) || b.playlist.Selected != 1 || b.playlist.CurrentID != "m" {
		t.Fatal("wrong playlist after sorting")
	}
	if !step(PlaylistTracksLoadedMsg{PlaylistID: "m", Tracks: tracks[:1], Total: 2}) {
		t.Fatal("stopped before saved song")
	}
	step(PlaylistTracksLoadedMsg{PlaylistID: "m", Tracks: tracks[1:], Total: 2})
	if b.playlist.Mode != components.PlaylistModeTracks || b.playlist.TrackSelected != 1 {
		t.Fatal("lost track on second page")
	}
	if !step(LibraryLoadedMsg{Tracks: tracks[:1], Total: 2}) {
		t.Fatal("did not fetch through liked song")
	}
	step(LibraryLoadedMsg{Tracks: tracks[1:], Total: 2, Offset: 1})
	if b.library.Selected != 1 {
		t.Fatal("lost liked song")
	}
	b = NewApp(cfg, "", "test")
	step(AuthSuccessMsg{Username: "other", Client: &sp.Client{}})
	if b.playback.Track != nil || b.pendingPlaylist != "" {
		t.Fatal("bookmark crossed accounts")
	}
}
