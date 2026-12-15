// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI Plex per-track metadata overrides
// ## Date Created: 2026-12-15
// ## Description: Persist per-track album/year edits locally when a track belongs to a shared Plex album container that Plex cannot split via HTTP API.

package plex

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/model"
)

// TrackOverride holds per-track album/year metadata saved locally when Plex
// shares a single album container across multiple unrelated tracks.
type TrackOverride struct {
	Album    string `json:"album,omitempty"`
	AlbumSet bool   `json:"album_set,omitempty"`
	Year     int    `json:"year,omitempty"`
	YearSet  bool   `json:"year_set,omitempty"`
}

var overrideMu sync.Mutex

func overrideKey(server, trackID string) string {
	return strings.TrimRight(strings.TrimSpace(server), "/") + "|" + strings.TrimSpace(trackID)
}

func loadOverrideMap() map[string]TrackOverride {
	dir, err := config.ConfigDir()
	if err != nil {
		return map[string]TrackOverride{}
	}
	b, err := os.ReadFile(filepath.Join(dir, "plex_overrides.json"))
	if err != nil {
		return map[string]TrackOverride{}
	}
	var m map[string]TrackOverride
	if json.Unmarshal(b, &m) != nil || m == nil {
		return map[string]TrackOverride{}
	}
	return m
}

func writeOverrideMap(m map[string]TrackOverride) error {
	dir, err := config.ConfigDir()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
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

// SaveTrackOverride merges and persists a per-track album/year override.
func SaveTrackOverride(server, trackID string, ov TrackOverride) error {
	if strings.TrimSpace(server) == "" || strings.TrimSpace(trackID) == "" {
		return nil
	}
	overrideMu.Lock()
	defer overrideMu.Unlock()
	m := loadOverrideMap()
	k := overrideKey(server, trackID)
	cur := m[k]
	if ov.AlbumSet {
		cur.Album = clean(ov.Album)
		cur.AlbumSet = true
	}
	if ov.YearSet {
		cur.Year = ov.Year
		cur.YearSet = true
	}
	if !cur.AlbumSet && !cur.YearSet {
		delete(m, k)
	} else {
		m[k] = cur
	}
	return writeOverrideMap(m)
}

// DeleteTrackOverride removes any stored local override for a track (e.g. after
// a successful direct write to a solo or single-artist Plex album).
func DeleteTrackOverride(server, trackID string) error {
	if strings.TrimSpace(server) == "" || strings.TrimSpace(trackID) == "" {
		return nil
	}
	overrideMu.Lock()
	defer overrideMu.Unlock()
	m := loadOverrideMap()
	k := overrideKey(server, trackID)
	if _, ok := m[k]; !ok {
		return nil
	}
	delete(m, k)
	return writeOverrideMap(m)
}

// ApplyTrackOverrides overlays any saved per-track album/year overrides onto
// tracks loaded from Plex while preserving each track's original Plex album ID.
// It reports whether at least one track was modified.
func ApplyTrackOverrides(server string, tracks []model.Track) bool {
	if strings.TrimSpace(server) == "" || len(tracks) == 0 {
		return false
	}
	overrideMu.Lock()
	m := loadOverrideMap()
	overrideMu.Unlock()
	if len(m) == 0 {
		return false
	}
	changed := false
	for i := range tracks {
		ov, ok := m[overrideKey(server, tracks[i].ID)]
		if !ok {
			continue
		}
		if ov.AlbumSet {
			if tracks[i].Album == nil {
				tracks[i].Album = &model.AlbumRef{Name: ov.Album}
			} else {
				cp := *tracks[i].Album
				cp.Name = ov.Album
				tracks[i].Album = &cp
			}
			changed = true
		}
		if ov.YearSet {
			tracks[i].Year = ov.Year
			changed = true
		}
	}
	return changed
}
