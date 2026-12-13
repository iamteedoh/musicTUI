// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI Plex playlists
// ## Date Created: 2026-12-12
// ## Description: Read audio playlists and save individual tracks on the authenticated server.

package plex

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/iamteedoh/musicTUI/internal/model"
)

func numericID(s string) bool { _, err := strconv.ParseUint(s, 10, 64); return err == nil && s != "" }

// Plex supplies the order (including duplicates and smart playlist order).
// Never match by artist/title or allow a playlist to escape the chosen folder.
func (c *Client) playlistPages(ctx context.Context, path string, visit func(item)) error {
	sep := "?"
	if strings.Contains(path, "?") {
		sep = "&"
	}
	for offset := 0; ; {
		page, err := c.list(ctx, fmt.Sprintf("%s%sX-Plex-Container-Start=%d&X-Plex-Container-Size=200", path, sep, offset))
		if err != nil {
			return err
		}
		if page.Offset != offset || (len(page.Metadata) == 0 && offset < page.TotalSize) {
			return errors.New("Incomplete Plex playlist. Refresh and try again.")
		}
		for _, entry := range page.Metadata {
			visit(entry)
		}
		offset += len(page.Metadata)
		if offset >= page.TotalSize {
			return nil
		}
	}
}
func (c *Client) Playlists(ctx context.Context) ([]model.Playlist, error) {
	var result []model.Playlist
	err := c.playlistPages(ctx, "/playlists?playlistType=audio", func(t item) {
		if t.PlaylistType != "audio" || !numericID(t.RatingKey) {
			return
		}
		owner := "Plex"
		if t.Smart {
			owner = "Smart · Plex"
		}
		result = append(result, model.Playlist{ID: t.RatingKey, Name: clean(t.Title), TrackCount: t.LeafCount, Owner: owner, Smart: t.Smart})
	})
	return result, err
}

func (c *Client) PlaylistTracks(ctx context.Context, id string, library []model.Track) ([]model.Track, int, error) {
	if !numericID(id) {
		return nil, 0, errors.New("Invalid Plex playlist")
	}
	byID := make(map[string]int, len(library))
	for i, t := range library {
		byID[t.ID] = i
	}
	var tracks []model.Track
	skipped := 0
	err := c.playlistPages(ctx, "/playlists/"+id+"/items", func(t item) {
		i, ok := byID["plex:"+t.RatingKey]
		if !ok || (t.Type != "" && t.Type != "track") {
			skipped++
			return
		}
		tracks = append(tracks, library[i])
	})
	return tracks, skipped, err
}

// SaveTrack adds to a static playlist. A new playlist is seeded with the
// selected track in the same request. Never retry an ambiguous write.
func (c *Client) SaveTrack(ctx context.Context, id, title, track string) error {
	key, ok := strings.CutPrefix(track, "plex:")
	if !ok || !numericID(key) || (id != "" && !numericID(id)) || (id == "" && strings.TrimSpace(title) == "") {
		return errors.New("Choose a Plex song and playlist")
	}
	server, err := c.list(ctx, "/identity")
	if err != nil {
		return err
	}
	machine := server.MachineIdentifier
	if machine == "" || strings.ContainsAny(machine, "/:?#& ") {
		return errors.New("Missing Plex server identity")
	}
	args := url.Values{"uri": {"server://" + machine + "/com.plexapp.plugins.library/library/metadata/" + key}}
	method, path := http.MethodPut, "/playlists/"+id+"/items"
	if id == "" {
		method, path = http.MethodPost, "/playlists"
		args.Set("type", "audio")
		args.Set("smart", "0")
		args.Set("title", title)
	}
	body, err := c.request(ctx, method, path+"?"+args.Encode())
	if err != nil {
		return fmt.Errorf("%w Check the playlist before retrying.", err)
	}
	body.Close()
	return nil
}
