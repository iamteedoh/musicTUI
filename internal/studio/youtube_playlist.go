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
