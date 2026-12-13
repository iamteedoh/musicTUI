// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI resume tests
// ## Date Created: 2026-12-12
// ## Description: Check private session bookmarks and restore after library changes.

package tui

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/plex"
	sp "github.com/iamteedoh/musicTUI/internal/spotify"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
)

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
