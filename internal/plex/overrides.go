// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI Plex per-track metadata overrides
// ## Date Created: 2026-12-15
// ## Description: Persist per-track album/year edits locally when a track belongs to a shared Plex album container that Plex cannot split via HTTP API.

package plex

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/model"
)

// TrackOverride holds per-track metadata and a reference to a cached cover.
type TrackOverride struct {
	Album    string         `json:"album,omitempty"`
	AlbumSet bool           `json:"album_set,omitempty"`
	Year     int            `json:"year,omitempty"`
	YearSet  bool           `json:"year_set,omitempty"`
	Cover    *coverOverride `json:"cover,omitempty"`
}

var overrideMu sync.Mutex

func overrideKey(server, trackID string) string {
	return strings.TrimRight(strings.TrimSpace(server), "/") + "|" + strings.TrimSpace(trackID)
}

func loadOverrideMap(dir string) (map[string]TrackOverride, error) {
	b, err := os.ReadFile(filepath.Join(dir, "plex_overrides.json"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]TrackOverride{}, nil
		}
		return nil, err
	}
	var m map[string]TrackOverride
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	if m == nil {
		m = map[string]TrackOverride{}
	}
	return m, nil
}

func writeOverrideMap(dir string, m map[string]TrackOverride) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".plex-overrides-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	if err = enc.Encode(m); err != nil {
		f.Close()
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, "plex_overrides.json"))
}

func mutateOverrides(fn func(m map[string]TrackOverride) bool) error {
	dir, err := config.ConfigDir()
	if err != nil {
		return err
	}
	overrideMu.Lock()
	defer overrideMu.Unlock()
	unlock, err := lockOverridesFile(dir)
	if err != nil {
		return err
	}
	defer unlock()
	m, err := loadOverrideMap(dir)
	if err != nil {
		return err
	}
	if !fn(m) {
		return nil
	}
	return writeOverrideMap(dir, m)
}

// SaveTrackOverride merges and persists a per-track album/year override.
func SaveTrackOverride(server, trackID string, ov TrackOverride) error {
	if strings.TrimSpace(server) == "" || strings.TrimSpace(trackID) == "" {
		return nil
	}
	return mutateOverrides(func(m map[string]TrackOverride) bool {
		k := overrideKey(server, trackID)
		cur := m[k]
		if ov.AlbumSet {
			cur.Cover = nil
			cur.Album = clean(ov.Album)
			cur.AlbumSet = true
		}
		if ov.YearSet {
			cur.Year = ov.Year
			cur.YearSet = true
		}
		if !cur.AlbumSet && !cur.YearSet && cur.Cover == nil {
			delete(m, k)
		} else {
			m[k] = cur
		}
		return true
	})
}

// ClearTrackOverrideFields clears only the specified local override fields
// after they have been written directly to Plex, removing the entry once empty.
func ClearTrackOverrideFields(server, trackID string, clearAlbum, clearYear bool) error {
	if strings.TrimSpace(server) == "" || strings.TrimSpace(trackID) == "" || (!clearAlbum && !clearYear) {
		return nil
	}
	return mutateOverrides(func(m map[string]TrackOverride) bool {
		k := overrideKey(server, trackID)
		cur, ok := m[k]
		if !ok {
			return false
		}
		if clearAlbum {
			cur.Cover = nil
			cur.Album = ""
			cur.AlbumSet = false
		}
		if clearYear {
			cur.Year = 0
			cur.YearSet = false
		}
		if !cur.AlbumSet && !cur.YearSet && cur.Cover == nil {
			delete(m, k)
		} else {
			m[k] = cur
		}
		return true
	})
}

// DeleteTrackOverride removes any stored local override for a track.
func DeleteTrackOverride(server, trackID string) error {
	return ClearTrackOverrideFields(server, trackID, true, true)
}

// SetTrackAlbum applies the same rules on edit and on library reload. Keep
// the real parent for poster validation and for edits back to its old name.
// A different album's thumbnail must never stand in for a missing cover.
func SetTrackAlbum(t *model.Track, id, name string, local bool) {
	parent := t.Album
	if t.PlexParent != nil {
		parent = t.PlexParent
	}
	t.PlexParent, t.PlexCover = nil, ""
	album := model.AlbumRef{ID: id}
	if parent != nil {
		album = *parent
		if local && normMeta(parent.Name) != normMeta(name) {
			t.PlexParent = parent
		}
	}
	album.Name = name
	t.Album = &album
}

// ApplyTrackOverrides overlays saved per-track album, year and artwork onto
// tracks loaded from Plex while preserving each track's original Plex album ID.
// It reports whether at least one track was modified.
func ApplyTrackOverrides(server string, tracks []model.Track) bool {
	if strings.TrimSpace(server) == "" || len(tracks) == 0 {
		return false
	}
	dir, err := config.ConfigDir()
	if err != nil {
		return false
	}
	overrideMu.Lock()
	m, err := loadOverrideMap(dir)
	overrideMu.Unlock()
	if err != nil || len(m) == 0 {
		return false
	}
	changed := false
	for i := range tracks {
		ov, ok := m[overrideKey(server, tracks[i].ID)]
		if !ok {
			continue
		}
		if ov.AlbumSet {
			SetTrackAlbum(&tracks[i], "", ov.Album, true)
			changed = true
		}
		if ov.YearSet {
			tracks[i].Year = ov.Year
			changed = true
		}
		if ov.Cover != nil && ov.Cover.matches(dir, tracks[i]) {
			tracks[i].PlexCover = ov.Cover.Ref
			changed = true
		}
	}
	return changed
}
