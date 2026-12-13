// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI local YouTube playlists
// ## Date Created: 2026-12-12
// ## Description: Build a local playlist from Takeout video IDs or pasted public track links.

package studio

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strings"
	"time"
)

// Persist just enough metadata to reopen the list. Never save the input
// file, link parameters, YouTube responses or expiring media URLs.
type playlistTrack struct {
	VideoID, Title, Artist string
	Seconds                int
}

func playlistVideos(input string) ([]string, error) {
	if len(input) > 512<<10 {
		return nil, errors.New("choose a playlist file under 512 KiB")
	}
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(input, "\ufeff")))
	r.FieldsPerRecord = -1
	r.TrimLeadingSpace = true
	var ids []string
	column := -1
	for {
		fields, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errors.New("could not read the playlist CSV")
		}
		if len(fields) == 1 && strings.TrimSpace(fields[0]) == "" {
			continue
		}
		var key string
		if column < 0 {
			for i, field := range fields {
				if strings.EqualFold(strings.TrimSpace(field), "Video ID") {
					column = i
					break
				}
			}
			// Older exports include playlist information above the video header.
			if column >= 0 || len(fields) > 1 {
				continue
			}
			link, err := sourceQuery("youtube", strings.TrimSpace(fields[0]))
			if err == nil && strings.HasPrefix(link, "https://www.youtube.com/watch?") {
				u, _ := url.Parse(link)
				key = u.Query().Get("v")
			}
		} else if column < len(fields) {
			key = strings.TrimSpace(fields[column])
		}
		if !videoKey.MatchString(key) {
			return nil, fmt.Errorf("check track %d. Use a Takeout CSV with a Video ID column or one YouTube track link per line", len(ids)+1)
		}
		ids = append(ids, key)
		if len(ids) > 250 {
			return nil, errors.New("import up to 250 tracks at a time")
		}
	}
	if len(ids) == 0 {
		return nil, errors.New("choose the playlist’s videos CSV with a Video ID column or paste individual track links")
	}
	return ids, nil
}

func (c *Catalog) importTracks(ctx context.Context, raw string) ([]record, error) {
	var input struct{ Title, Text string }
	if json.Unmarshal([]byte(raw), &input) != nil {
		return nil, errors.New("invalid playlist data")
	}
	title := strings.TrimSpace(input.Title)
	if title == "" || len([]rune(title)) > 160 {
		return nil, errors.New("enter a playlist name of up to 160 characters")
	}
	ids, err := playlistVideos(input.Text)
	if err != nil {
		return nil, err
	}
	select {
	case c.resolvers <- struct{}{}:
		defer func() { <-c.resolvers }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	data, err := musicLookup(ctx, "tracks", strings.Join(ids, "\n"), 2*time.Minute)
	if err != nil {
		return nil, err
	}
	pin, err := localCopy(title, ids, data)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	return c.updateShelf(pin.ID, pin)
}

func localCopy(title string, ids []string, data []byte) (record, error) {
	byID := map[string]playlistTrack{}
	for _, line := range bytes.Split(data, []byte("\n")) {
		var e sourceEntry
		if json.Unmarshal(line, &e) != nil || !videoKey.MatchString(e.ID) || e.Title == "" || e.Duration <= 0 || e.Duration > 86400 {
			continue
		}
		byID[e.ID] = playlistTrack{e.ID, e.Title, strings.TrimSuffix(e.Artist, " - Topic"), int(e.Duration)}
	}
	var tracks []playlistTrack
	for _, k := range ids {
		if t, ok := byID[k]; ok {
			tracks = append(tracks, t)
		}
	}
	if len(tracks) == 0 {
		return record{}, errors.New("no publicly available tracks found. Check the export and try again")
	}
	key := "copy_" + id(title+"\x00"+strings.Join(ids, "\n"))
	detail := "Local copy · 1 track"
	if len(tracks) != 1 {
		detail = fmt.Sprintf("Local copy · %d tracks", len(tracks))
	}
	if missed := len(ids) - len(tracks); missed > 0 {
		detail += fmt.Sprintf(" · %d unavailable", missed)
	}
	return record{Item: Item{ID: key, Title: title, Kind: "localPlaylist", Detail: detail}, Tracks: tracks}, nil
}

// AccountTrack carries track metadata fetched from the user's authenticated
// YouTube Data API v3 account so private playlists can be saved as local copies
// without making them public or unlisted.
type AccountTrack struct {
	VideoID string
	Title   string
	Artist  string
	Seconds int
}

const maxPlaylistTracks = 250

// YouTubeLocalPlaylistID returns the deterministic shelf ID used for a local
// copy of a private YouTube account playlist.
func YouTubeLocalPlaylistID(key string) string {
	if !playlistID.MatchString(key) {
		return ""
	}
	return "copy_yt_" + key
}

// YouTubeSourcePlaylistID extracts the underlying YouTube playlist ID from a
// shelf item ID (either a direct playlist ID or a "copy_yt_<id>" local copy).
func YouTubeSourcePlaylistID(key string) string {
	if strings.HasPrefix(key, "copy_yt_") {
		raw := strings.TrimPrefix(key, "copy_yt_")
		if playlistID.MatchString(raw) {
			return raw
		}
		return ""
	}
	if playlistID.MatchString(key) {
		return key
	}
	return ""
}

func clampPlaylistTitle(title, fallbackID string) string {
	label := strings.TrimSpace(title)
	if label == "" {
		label = "YouTube playlist · " + fallbackID
	}
	runes := []rune(label)
	return string(runes[:min(160, len(runes))])
}

func isUnavailableTrackTitle(title string) bool {
	switch strings.TrimSpace(title) {
	case "", "Deleted video", "Private video", "[Deleted video]", "[Private video]":
		return true
	}
	return false
}

// PinYouTubePlaylist saves a public or unlisted YouTube account playlist on the
// shelf as a live-refreshing pin, replacing any prior pin or local copy for the
// same playlist ID.
func (c *Catalog) PinYouTubePlaylist(key, title string, trackCount int) (Item, []Item, error) {
	if !playlistID.MatchString(key) {
		return Item{}, nil, errors.New("invalid YouTube playlist ID")
	}
	label := clampPlaylistTitle(title, key)
	detail := "Pinned"
	if trackCount == 1 {
		detail = "Pinned · 1 track"
	} else if trackCount > 1 {
		detail = fmt.Sprintf("Pinned · %d tracks", trackCount)
	}
	pin := record{Item: Item{ID: key, Title: label, Kind: "playlist", Detail: detail}}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx.Err() != nil {
		return Item{}, nil, errors.New("Library closed")
	}
	rows, err := c.updateShelfReplacing([]string{key, YouTubeLocalPlaylistID(key)}, pin)
	if err != nil {
		return Item{}, nil, err
	}
	items := make([]Item, 0, len(rows))
	for _, r := range rows {
		items = append(items, c.present(r))
	}
	return c.present(pin), items, nil
}

// SaveYouTubePrivatePlaylist stores tracks fetched via the user's YouTube Data
// API grant as a local playlist copy so private playlists remain private on
// YouTube. Re-importing the same playlist updates it in place.
func (c *Catalog) SaveYouTubePrivatePlaylist(key, title string, totalCount int, raw []AccountTrack) (Item, []Item, error) {
	localID := YouTubeLocalPlaylistID(key)
	if localID == "" {
		return Item{}, nil, errors.New("invalid YouTube playlist ID")
	}
	label := clampPlaylistTitle(title, key)
	seen := make(map[string]bool, min(len(raw), maxPlaylistTracks))
	tracks := make([]playlistTrack, 0, min(len(raw), maxPlaylistTracks))
	missed := 0
	truncated := totalCount > maxPlaylistTracks
	for _, t := range raw {
		if len(tracks) >= maxPlaylistTracks {
			truncated = true
			break
		}
		if !videoKey.MatchString(t.VideoID) {
			missed++
			continue
		}
		if seen[t.VideoID] {
			continue
		}
		seen[t.VideoID] = true
		if isUnavailableTrackTitle(t.Title) || t.Seconds <= 0 || t.Seconds > 86400 {
			missed++
			continue
		}
		tracks = append(tracks, playlistTrack{
			VideoID: t.VideoID,
			Title:   strings.TrimSpace(t.Title),
			Artist:  strings.TrimSuffix(strings.TrimSpace(t.Artist), " - Topic"),
			Seconds: t.Seconds,
		})
	}
	if len(tracks) == 0 {
		return Item{}, nil, errors.New("no playable tracks found in this private playlist")
	}
	detail := "Private copy · 1 track"
	if len(tracks) != 1 {
		detail = fmt.Sprintf("Private copy · %d tracks", len(tracks))
	}
	if missed > 0 {
		detail += fmt.Sprintf(" · %d unavailable", missed)
	}
	if truncated {
		detail += " · first 250"
	}
	pin := record{
		Item:   Item{ID: localID, Title: label, Kind: "localPlaylist", Detail: detail},
		Tracks: tracks,
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx.Err() != nil {
		return Item{}, nil, errors.New("Library closed")
	}
	rows, err := c.updateShelfReplacing([]string{localID, key}, pin)
	if err != nil {
		return Item{}, nil, err
	}
	items := make([]Item, 0, len(rows))
	for _, r := range rows {
		items = append(items, c.present(r))
	}
	return c.present(pin), items, nil
}

// Caller holds c.mu. Rebuild canonical watch links only from validated IDs.
func (c *Catalog) localPlaylist(key string) ([]record, error) {
	for _, pin := range c.lib.Pins {
		if pin.ID != key || pin.Kind != "localPlaylist" {
			continue
		}
		tracks := make([]record, 0, len(pin.Tracks))
		for _, t := range pin.Tracks {
			if !videoKey.MatchString(t.VideoID) {
				continue
			}
			link := "https://www.youtube.com/watch?v=" + t.VideoID
			tracks = append(tracks, record{Item: Item{ID: id(link), Kind: "youtube", Title: t.Title, Detail: t.Artist, MS: int64(t.Seconds) * 1000}, URL: link, Artwork: "https://i.ytimg.com/vi/" + t.VideoID + "/hqdefault.jpg"})
		}
		return tracks, nil
	}
	return nil, errors.New("this local playlist is no longer saved")
}
