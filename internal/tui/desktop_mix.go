// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI DJ Automix
// ## Date Created: 2026-12-12
// ## Description: Build genre and era selections and advance the queue during a crossfade.

//go:build musicgui

package tui

import (
	"context"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/plex"
)

type mixIndex struct {
	client     *plex.Client
	generation int
	tracks     []model.Track
	partial    bool
}

func (m mixIndex) matches(b plexBrowser) bool {
	return m.client != nil && m.client == b.client && m.generation == b.generation
}
func selectMix(tracks []model.Track, genre string, year int, decade bool) []model.Track {
	var pool []model.Track
	for _, t := range tracks {
		if genre != "" && !slices.Contains(t.Genres, genre) {
			continue
		}
		if year != 0 && !(t.Year == year || decade && t.Year >= year && t.Year < year+10) {
			continue
		}
		pool = append(pool, t)
	}
	rand.Shuffle(len(pool), func(i, j int) { pool[i], pool[j] = pool[j], pool[i] })
	return pool[:min(50, len(pool))]
}

func (d *Desktop) handleMix(msg tea.Msg) (bool, tea.Cmd) {
	b := d.a.plex
	if result, ok := msg.(mixIndex); ok {
		if !result.matches(b) {
			return true, nil
		}
		d.mix = result
		// Send counts by release year and tag set, never the whole library.
		type entry struct {
			Year, Count int
			Genres      []string
		}
		type group struct {
			year int
			tags string
		}
		var rows []entry
		seen := map[group]int{}
		for _, t := range result.tracks {
			key := group{t.Year, strings.Join(t.Genres, "\x00")}
			i, ok := seen[key]
			if !ok {
				i = len(rows)
				seen[key] = i
				rows = append(rows, entry{Year: t.Year, Genres: t.Genres})
			}
			rows[i].Count++
		}
		d.emit("mixIndex", data{"Rows": rows, "Partial": result.partial})
		return true, nil
	}
	x, ok := msg.(Action)
	if !ok || x.Op != "mix" {
		return false, nil
	}
	switch x.Key {
	case "index":
		if b.client == nil || len(b.all) == 0 {
			return true, nil
		}
		if d.mix.matches(b) && !d.mix.partial {
			return d.handleMix(d.mix)
		}
		return true, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
			defer cancel()
			tracks, err := b.client.MixLibrary(ctx, b.profile.Library, b.all)
			return mixIndex{b.client, b.generation, tracks, err != nil}
		}
	case "off":
		d.a.mixFade = 0
		d.emit("state", d.snapshot())
		return true, nil
	case "start":
		if !d.mix.matches(b) {
			d.emit("notice", "Open DJ Automix again after your library loads")
			return true, nil
		}
		tracks := selectMix(d.mix.tracks, x.Text, x.Index, x.Extra == "decade")
		if len(tracks) == 0 {
			d.emit("notice", "No matching tracks")
			return true, nil
		}
		d.stopBroadcast()
		m, cmd := d.a.replaceQueue(tracks, 0)
		d.a = m.(App)
		d.a.mixFade = uint32(max(2, min(x.Value, 12)) * 1000)
		d.queuePage = 0
		if d.a.engine != nil {
			d.spectrum.Store(d.a.engine.Spectrum)
		}
		d.emit("state", d.snapshot())
		return true, cmd
	}
	return true, nil
}

// Only automatic advances overlap. A manual skip, repeat-one or a queue edit
// keeps the normal transport semantics. Short interludes get a shorter fade.
func (a App) transition() uint32 {
	if a.mixFade == 0 || !a.playback.IsPlaying || a.playback.Track == nil || a.playback.Track.PlexPart == "" || a.queue.Repeat == model.RepeatTrack {
		return 0
	}
	q := a.queue
	next := q.Next()
	if next == nil || next.PlexPart == "" || q.Index == a.queue.Index {
		return 0
	}
	remaining := (a.playback.Track.Duration - a.playback.Position).Milliseconds()
	limit := min(int64(a.mixFade), a.playback.Track.Duration.Milliseconds()/3, next.Duration.Milliseconds()/3)
	if remaining < 300 || remaining > limit {
		return 0
	}
	return uint32(remaining)
}
