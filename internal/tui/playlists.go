// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI playlist sources
// ## Date Created: 2026-12-12
// ## Description: Keep the Plex and Spotify browsers and write destinations separate.

package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/plex"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
)

type pendingShuffleIntent struct {
	active     bool
	plex       bool
	playlistID string
}

func (p pendingShuffleIntent) matches(plex bool, playlistID string) bool {
	return p.active && p.plex == plex && p.playlistID == playlistID
}

type plexPlaylists struct {
	dirty        bool
	cancel       context.CancelFunc
	lists        components.Playlists
	selected     bool
	request      int
	skipped      int
	saving       bool
	pickerSource *plex.Client
	restore      bool
}

type plexListsResult struct {
	client   *plex.Client
	request  int
	items    []model.Playlist
	playlist string
	tracks   []model.Track
	skipped  int
	err      error
}

type plexSaved struct {
	client *plex.Client
	err    error
}

func (a *App) activeLists() *components.Playlists {
	if a.pls.selected {
		return &a.pls.lists
	}
	return &a.playlist
}

func (a *App) loadPlexLists(id string) tea.Cmd {
	c := a.plex.client
	if c == nil {
		return nil
	}
	p := &a.pls.lists
	if a.pls.cancel != nil {
		a.pls.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.pls.cancel = cancel
	a.pls.request++
	result := plexListsResult{client: c, request: a.pls.request, playlist: id}
	p.Error = ""
	a.pls.skipped = 0
	if id == "" {
		p.Loading = true
	} else {
		p.TracksLoading = true
	}
	library := slices.Clone(a.plex.all)
	return func() tea.Msg {
		defer cancel()
		if id == "" {
			result.items, result.err = c.Playlists(ctx)
		} else {
			result.tracks, result.skipped, result.err = c.PlaylistTracks(ctx, id, library)
		}
		return result
	}
}
func (a App) receivedPlexLists(r plexListsResult) (tea.Model, tea.Cmd) {
	p := &a.pls.lists
	if r.client != a.plex.client || r.request != a.pls.request {
		return a, nil
	}
	a.pls.cancel = nil
	p.Loading = false
	p.TracksLoading = false
	if r.err != nil {
		p.Error = r.err.Error()
		return a, nil
	}
	if r.playlist != "" {
		if p.Mode != components.PlaylistModeTracks || p.CurrentID != r.playlist {
			return a, nil
		}
		id := ""
		if t := p.SelectedTrack(); t != nil {
			id = t.ID
		}
		if a.pls.restore {
			id = a.saved.PlexListSong
		}
		a.pls.restore = false
		// Reconcile playlist rows against the latest Plex library metadata so
		// edits completed while the playlist was fetching appear immediately.
		byID := make(map[string]model.Track, len(a.plex.all))
		for _, t := range a.plex.all {
			byID[t.ID] = t
		}
		tracks := slices.Clone(r.tracks)
		for i, t := range tracks {
			if latest, ok := byID[t.ID]; ok {
				tracks[i] = latest
			}
		}
		p.Tracks, p.TracksTotal = tracks, uint32(len(tracks))
		p.TrackSelected = max(0, trackIndex(p.Tracks, id))
		a.pls.skipped = r.skipped
		if a.pendingShuffle.matches(true, r.playlist) {
			a.pendingShuffle = pendingShuffleIntent{}
			if len(p.Tracks) > 0 {
				return a.shufflePlay(p.Tracks)
			}
			a.notice("Playlist has no playable tracks to shuffle")
		}
		return a, nil
	}
	id := ""
	if p.Selected >= 0 && p.Selected < len(p.Items) {
		id = p.Items[p.Selected].ID
	}
	if a.pls.restore {
		id = a.saved.PlexList
	}
	p.Items, p.Total, p.Selected = r.items, uint32(len(r.items)), 0
	for i, pl := range p.Items {
		if pl.ID != id {
			continue
		}
		p.Selected = i
		if a.pls.restore && a.saved.PlexListOpen {
			p.Select()
			cmd := a.loadPlexLists(id)
			return a, cmd
		}
		break
	}
	a.pls.restore = false
	return a, nil
}

func (a App) playlistsView(w, h int) string {
	th := a.theme
	active := lipgloss.NewStyle().Foreground(th.Accent).Background(th.SurfaceBright).Bold(true)
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	plexLabel, spotifyLabel := dim.Render(" Plex "), dim.Render(" Spotify ")
	if a.pls.selected {
		plexLabel = active.Render(" Plex ")
	} else {
		spotifyLabel = active.Render(" Spotify ")
	}
	head := " " + plexLabel + "  " + spotifyLabel + "   " + dim.Render("t Switch")
	p := a.activeLists()
	body := ""
	switch {
	case a.pls.selected && a.plex.client == nil:
		body = dim.Render(" P  Connect Plex Music")
	case !a.pls.selected && a.client == nil:
		body = dim.Render(" Ctrl+L  Connect Spotify")
	case !a.pls.selected:
		body = p.View(th, w, h-2)
	case p.Loading || p.TracksLoading:
		body = dim.Render(" Loading Plex playlists…")
	case p.Error != "":
		body = lipgloss.NewStyle().Foreground(th.Error).Render(" "+ansi.Truncate(p.Error, w-2, "…")) + "\n " + dim.Render("f Refresh   Esc Back")
	case p.Mode == components.PlaylistModeList:
		if len(p.Items) == 0 {
			body = dim.Render(" No Plex audio playlists yet.\n\n Select a song in Plex Music and\n press S to create one.")
		} else {
			p.Plex = true
			body = p.View(th, w, h-2)
		}
	default:
		title := p.CurrentName
		if a.pls.skipped > 0 {
			title = fmt.Sprintf("%d unavailable here · %s", a.pls.skipped, title)
		}
		if len(p.Tracks) == 0 {
			body = " " + dim.Render(ansi.Truncate(title, w-2, "…")) + "\n\n " + dim.Render("No playable songs in this library.") + "\n " + dim.Render("Esc  Playlists   P  Plex Music")
		} else {
			l := components.Library{Tracks: p.Tracks, Total: p.TracksTotal, Selected: p.TrackSelected, PlayingTrackID: a.library.PlayingTrackID}
			body = l.TrackTable(th, w, h-2, title, components.PlexTrackHints(th, w))
		}
	}
	return head + "\n\n" + body
}

func (a App) plexPlaylistKey(key string) (tea.Model, tea.Cmd) {
	p := &a.pls.lists
	switch key {
	case "up", "k":
		p.Up()
	case "down", "j":
		p.Down()
	case "enter":
		if a.pendingShuffle.plex {
			a.pendingShuffle = pendingShuffleIntent{}
		}
		if !p.Loading && p.Mode == components.PlaylistModeList {
			if id, ok := p.Select(); ok {
				cmd := a.loadPlexLists(id)
				return a, cmd
			}
		}
	case "Z":
		if !p.Loading && p.Mode == components.PlaylistModeList {
			if id, ok := p.Select(); ok {
				a.pendingShuffle = pendingShuffleIntent{active: true, plex: true, playlistID: id}
				cmd := a.loadPlexLists(id)
				return a, cmd
			}
		}
	case "f":
		id := ""
		if p.Mode == components.PlaylistModeTracks {
			id = p.CurrentID
		}
		cmd := a.loadPlexLists(id)
		return a, cmd
	case "esc", "h":
		if a.pendingShuffle.plex {
			a.pendingShuffle = pendingShuffleIntent{}
		}
		if !p.Back() {
			a.focus = model.FocusSidebar
		} else {
			if a.pls.cancel != nil {
				a.pls.cancel()
				a.pls.cancel = nil
			}
			a.pls.request++
			p.Error = ""
			p.TracksLoading = false
			a.pls.restore = false
			if a.pls.dirty {
				a.pls.dirty = false
				cmd := a.loadPlexLists("")
				return a, cmd
			}
		}
	}
	return a, nil
}

func (a App) saveToPlaylist(t model.Track) (tea.Model, tea.Cmd) {
	if t.PlexPart == "" {
		if a.client == nil || t.URI == "" {
			a.notice("Open the song in Spotify to save it")
			return a, nil
		}
		if len(a.playlist.Items) == 0 {
			a.notice("Create a Spotify playlist in F2 · Playlists first")
			return a, nil
		}
		a.modal.ShowPicker("Save to Spotify playlist", a.playlist.Items, t.URI)
		return a, nil
	}
	if a.plex.client == nil || (a.focus == model.FocusRight && a.queuePlex != a.plex.client) {
		a.notice("Reconnect to this song’s Plex server first")
		return a, nil
	}
	if a.pls.saving || a.pls.lists.Loading {
		a.notice("Waiting for Plex…")
		return a, nil
	}
	items := []model.Playlist{{Name: "＋  New Plex playlist"}}
	for _, pl := range a.pls.lists.Items {
		if !pl.Smart {
			items = append(items, pl)
		}
	}
	a.modal.ShowPicker("Save to Plex playlist", items, t.ID)
	a.modal.Action = components.ActionSavePlex
	a.pls.pickerSource = a.plex.client
	return a, nil
}

func (a App) submitPlexSave() (tea.Model, tea.Cmd) {
	m := &a.modal
	if a.pls.pickerSource != a.plex.client || a.plex.client == nil {
		m.Close()
		a.notice("Plex connection changed. Select the song again.")
		return a, nil
	}
	id, title, track := "", "", m.TrackURI
	if m.Kind == components.ModalPicker {
		id = m.PickerItems[m.PickerSelected].ID
		if id == "" {
			m.ShowInput("Create Plex playlist", "Playlist name", "", "", "", components.ActionSavePlex, "")
			return a, nil
		}
	} else {
		title = strings.TrimSpace(m.Input1)
		if title == "" {
			return a, nil
		}
	}
	m.Close()
	a.pls.saving = true
	c := a.plex.client
	return a, func() tea.Msg { return plexSaved{c, c.SaveTrack(context.Background(), id, title, track)} }
}

func (a *App) openPlaylists() {
	a.focus = model.FocusContent
	a.view = model.ViewPlaylists
	for i, it := range a.sidebar.Items {
		if it.View == a.view {
			a.sidebar.Selected = i
		}
	}
}
