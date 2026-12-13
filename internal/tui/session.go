// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI listening history
// ## Date Created: 2026-12-12
// ## Description: Restore the browser cursor and paused queue from a private per-profile bookmark.

package tui

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/plex"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
)

// Never serialize the live model. Plex paths and credentials stay in the
// authenticated client. Rebuild the queue from fresh library entries by ID.
type bookmark struct {
	PlexList, PlexListSong                     string
	PlexListOpen, PlexListsSelected            bool
	Order                                      []string `json:",omitempty"`
	View                                       model.View
	PlexKey, Filter, Selected                  string
	SpotifyKey, Playlist, PlaylistTrack, Liked string
	OpenPlaylist                               bool
	Song                                       string
	PositionMS                                 int64
	QueueIndex                                 int
	PlexIDs                                    []string
	Spotify                                    []songSummary
}
type songSummary struct {
	ID, Name, Artist, Album string
	Duration                time.Duration
}

func sessionProfile() string {
	dir, err := config.ConfigDir()
	if err != nil || dir == "" {
		return ""
	}
	path, err := filepath.Abs(dir)
	if err != nil {
		return ""
	}
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(path)))
}

func libraryKey(p plex.Profile) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(p.Server+"\x00"+p.Library.Key+"\x00"+p.Library.Folder)))
}
func (a App) spotifyKey() string {
	if a.client == nil {
		return ""
	}
	id := a.client.UserID()
	if id == "" {
		id = a.home.Username
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(a.config.Spotify.ClientID+"\x00"+id)))
}

func (a *App) restoreBrowser() {
	dir, err := config.ConfigDir()
	if err != nil {
		return
	}
	raw, err := os.ReadFile(filepath.Join(dir, "session.json"))
	var b bookmark
	if err != nil || json.Unmarshal(raw, &b) != nil {
		return
	}
	a.saved = b
	switch b.View {
	case model.ViewPlex:
		if a.plex.server == "" || libraryKey(a.plex.profile) != b.PlexKey {
			return
		}
	case model.ViewLibrary, model.ViewPlaylists:
		if b.View == model.ViewPlaylists && b.PlexListsSelected && a.plex.server != "" {
			a.pls.selected = true
		} else if a.config.Spotify.ClientID == "" {
			return
		}
	default:
		return
	}
	a.onboard.Close()
	a.view = b.View
	a.focus = model.FocusContent
	for i, it := range a.sidebar.Items {
		if it.View == b.View {
			a.sidebar.Selected = i
		}
	}
}

// SaveSession runs on exit and when a second player requests a handoff.
// Leave an unresolved bookmark intact on early quit.
func (a App) SaveSession() error {
	b := a.saved
	switch a.view {
	case model.ViewPlex, model.ViewLibrary, model.ViewPlaylists:
		b.View = a.view
	default:
		if a.playback.Track != nil && a.playback.Track.PlexPart != "" {
			b.View = model.ViewPlex
		}
	}
	if a.plex.stage == plexBrowse && a.plex.client != nil {
		if b.PlexKey != libraryKey(a.plex.profile) {
			b.PlexIDs = nil
			b.PlexList, b.PlexListSong, b.PlexListOpen = "", "", false
		}
		b.PlexKey = libraryKey(a.plex.profile)
		b.PlexListsSelected = a.pls.selected
		p := a.pls.lists
		if p.Selected >= 0 && p.Selected < len(p.Items) && !p.Loading && !a.pls.restore {
			b.PlexList = p.Items[p.Selected].ID
			b.PlexListOpen = p.Mode == components.PlaylistModeTracks
			if t := p.SelectedTrack(); t != nil {
				b.PlexListSong = t.ID
			} else if !p.TracksLoading {
				b.PlexListSong = ""
			}
		}
		b.Filter = a.plex.query
		b.Selected = ""
		if t := a.plex.list.SelectedTrack(); t != nil {
			b.Selected = t.ID
		}
	}
	if a.client != nil {
		if b.SpotifyKey != a.spotifyKey() {
			b.Spotify = nil
			b.Playlist, b.Liked, b.PlaylistTrack = "", "", ""
			b.OpenPlaylist = false
		}
		b.SpotifyKey = a.spotifyKey()
		if t := a.library.SelectedTrack(); t != nil && a.pendingLiked == "" {
			b.Liked = t.ID
		}
		p := a.playlist
		if p.Selected >= 0 && p.Selected < len(p.Items) && !p.Loading {
			b.Playlist = p.Items[p.Selected].ID
			b.OpenPlaylist = p.Mode == components.PlaylistModeTracks
			if b.OpenPlaylist {
				b.Playlist = p.CurrentID
			}
			if !p.TracksLoading && a.pendingSong == "" {
				b.PlaylistTrack = ""
				if t := p.SelectedTrack(); t != nil {
					b.PlaylistTrack = t.ID
				}
			}
		}
	}
	// If only half of a mixed queue has reconnected, an immediate quit
	// must not silently discard the other service's entries.
	if a.edit.changed || (!a.queue.IsEmpty() && (len(b.Order) == 0 || len(b.Order) == a.queue.Len())) {
		b.Song, b.PositionMS, b.QueueIndex = "", 0, a.queue.Index
		if t := a.playback.Track; t != nil {
			b.Song = t.ID
			b.PositionMS = a.playback.Position.Milliseconds()
		}
		b.PlexIDs, b.Spotify, b.Order = nil, nil, nil
		for _, song := range a.queue.Tracks {
			if song.PlexPart != "" {
				if a.queuePlex != a.plex.client || a.plex.client == nil {
					continue
				}
				b.PlexIDs = append(b.PlexIDs, song.ID)
			} else {
				if a.client == nil {
					continue
				}
				s := songSummary{ID: song.ID, Name: song.Name, Artist: song.ArtistNames(), Duration: song.Duration}
				if song.Album != nil {
					s.Album = song.Album.Name
				}
				b.Spotify = append(b.Spotify, s)
			}
			b.Order = append(b.Order, song.ID)
		}
		if len(b.PlexIDs) == 0 || len(b.Spotify) == 0 {
			b.Order = nil
		}
	}
	if b.PlexKey == "" && b.SpotifyKey == "" {
		return nil
	}
	dir, err := config.ConfigDir()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	path := filepath.Join(dir, "session.json")
	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	f, err := os.CreateTemp(dir, ".session-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(raw); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	// After handing off, the other player can save a new queue before
	// this window quits. An older window must not restore its stale copy.
	if a.checkpoint != nil && *a.checkpoint != ([32]byte{}) {
		current, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if sha256.Sum256(current) != *a.checkpoint {
			return nil
		}
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return err
	}
	if a.checkpoint != nil {
		*a.checkpoint = sha256.Sum256(raw)
	}
	return nil
}

func trackIndex(tracks []model.Track, id string) int {
	if id != "" {
		for i, t := range tracks {
			if t.ID == id {
				return i
			}
		}
	}
	return -1
}

func (a *App) stageSong(i int, ms int64) {
	a.queue.Index = i
	a.queueCursor = i
	// Do not alias queue storage. Insert, remove and move shift that array.
	t := *a.queue.Current()
	a.playback.Track = &t
	a.playback.Position = time.Duration(min(max(ms, 0), int64(^uint32(0)))) * time.Millisecond
	if t.Duration > 0 && a.playback.Position >= t.Duration {
		a.playback.Position = 0
	}
	a.library.PlayingTrackID = t.ID
	a.playlist.PlayingTrackID = t.ID
	a.resumePending = true
}

// Either provider may connect first. Reconcile an untouched queue when the
// other becomes available, without overriding a user edit or live playback.
func (a *App) restoreQueue() {
	b := a.saved
	if a.edit.changed || (a.playback.Track != nil && !a.resumePending) {
		return
	}
	ids := b.Order
	items := map[string]*model.Track{}
	if len(b.PlexIDs) > 0 && a.plex.client != nil && b.PlexKey == libraryKey(a.plex.profile) {
		for i := range a.plex.all {
			song := &a.plex.all[i]
			items[song.ID] = song
		}
		if len(ids) == 0 {
			ids = b.PlexIDs
		}
		a.queuePlex = a.plex.client
	}
	if a.client != nil && b.SpotifyKey == a.spotifyKey() {
		for _, s := range b.Spotify {
			if strings.HasPrefix(s.ID, "plex:") {
				continue
			}
			items[s.ID] = &model.Track{ID: s.ID, URI: "spotify:track:" + s.ID, Name: cleanLabel(s.Name), Duration: s.Duration, Artists: []model.Artist{{Name: cleanLabel(s.Artist)}}, Album: &model.AlbumRef{Name: cleanLabel(s.Album)}}
			if len(b.Order) == 0 && len(b.PlexIDs) == 0 {
				ids = append(ids, s.ID)
			}
		}
	}
	var tracks []model.Track
	idx := -1
	for j, id := range ids {
		if t := items[id]; t != nil {
			if id == b.Song && (idx < 0 || j == b.QueueIndex) {
				idx = len(tracks)
			}
			tracks = append(tracks, *t)
		}
	}
	if len(tracks) == 0 {
		return
	}
	a.queue.SetQueue(tracks, idx)
	if idx >= 0 {
		a.stageSong(idx, b.PositionMS)
	}
}

func (a *App) restorePlex() {
	b := a.saved
	if a.plexRestored || b.PlexKey != libraryKey(a.plex.profile) {
		return
	}
	a.plexRestored = true
	a.plex.query = cleanLabel(b.Filter)
	a.plex.filter()
	a.plex.list.Selected = max(0, trackIndex(a.plex.list.Tracks, b.Selected))
	a.restoreQueue()
}

func (a *App) restoreSpotify() tea.Cmd {
	if a.spotifyRestored {
		return nil
	}
	a.spotifyRestored = true
	b := a.saved
	if b.SpotifyKey == a.spotifyKey() {
		a.pendingLiked = b.Liked
		a.pendingPlaylist = b.Playlist
		a.restoreQueue()
	}
	if a.view == model.ViewLibrary {
		return a.onViewEnter()
	}
	return nil
}

func (a *App) restorePlaylist() tea.Cmd {
	if a.pendingPlaylist == "" {
		return nil
	}
	id := a.pendingPlaylist
	a.pendingPlaylist = ""
	for i, item := range a.playlist.Items {
		if item.ID != id {
			continue
		}
		a.playlist.Selected = i
		if a.saved.OpenPlaylist && a.view == model.ViewPlaylists && !a.pls.selected {
			a.playlist.Select()
			a.pendingSong = a.saved.PlaylistTrack
			return FetchPlaylistTracksCmd(a.client, id, 0)
		}
		break
	}
	return nil
}

func (a *App) attachMetadata(tracks []model.Track) {
	if !a.resumePending || a.playback.Track == nil || strings.HasPrefix(a.playback.Track.ID, "plex:") {
		return
	}
	if i := trackIndex(tracks, a.playback.Track.ID); i >= 0 {
		*a.playback.Track = tracks[i]
	}
}

func (a App) resumePlayback() (tea.Model, tea.Cmd) {
	return a.Update(PlayTrackMsg{Track: *a.playback.Track})
}

// Keep following automatic skips only while the cursor is on the
// playing track. Browsing elsewhere is independent of the playhead.
func (a *App) followPlayingTrack(next model.Track) {
	if a.actions != nil || a.modal.Active {
		return
	}
	old := a.playback.Track
	if old == nil || old.ID == next.ID {
		return
	}
	follow := func(tracks []model.Track, selected *int) {
		if *selected < 0 || *selected >= len(tracks) || tracks[*selected].ID != old.ID {
			return
		}
		if i := trackIndex(tracks, next.ID); i >= 0 {
			*selected = i
		}
	}
	if next.PlexPart != "" && a.queuePlex == a.plex.client {
		follow(a.plex.list.Tracks, &a.plex.list.Selected)
		follow(a.pls.lists.Tracks, &a.pls.lists.TrackSelected)
	} else if next.PlexPart == "" {
		follow(a.library.Tracks, &a.library.Selected)
		follow(a.playlist.Tracks, &a.playlist.TrackSelected)
	}
}

func cleanLabel(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}
