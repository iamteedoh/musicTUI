// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI DJ Automix
// ## Date Created: 2026-12-12
// ## Description: Build genre and era mixes with equal-power crossfades for both TUI and GUI.

package tui

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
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

// tuiMix holds interactive DJ Automix form state for the terminal UI.
type tuiMix struct {
	index         mixIndex
	loading       bool
	pendingClient *plex.Client
	pendingGen    int
	genres        []string // "" = All genres
	eras          []string // "" = All years, "2020s", ..., "2024", ...
	genreIdx      int
	eraIdx        int
	fadeSec       int  // 2..12, default 6
	field         int  // 0=genre, 1=era, 2=fade, 3=start/reset, 4=turn off fades
	confirmed     bool // confirm before replacing non-empty queue
}

func newTUIMix() *tuiMix {
	return &tuiMix{fadeSec: 6}
}

func (m *tuiMix) settle(idx mixIndex, b plexBrowser) {
	if idx.client == m.pendingClient && idx.generation == m.pendingGen {
		m.loading = false
		m.pendingClient = nil
		m.pendingGen = 0
	}
	if idx.matches(b) {
		m.populate(idx)
	}
}

func (m *tuiMix) populate(idx mixIndex) {
	m.index = idx
	m.loading = false
	genreSet := map[string]bool{}
	yearSet := map[int]bool{}
	for _, t := range idx.tracks {
		for _, g := range t.Genres {
			if g != "" {
				genreSet[g] = true
			}
		}
		if t.Year > 0 {
			yearSet[t.Year] = true
		}
	}
	genres := make([]string, 0, len(genreSet))
	for g := range genreSet {
		genres = append(genres, g)
	}
	sort.Slice(genres, func(i, j int) bool { return strings.ToLower(genres[i]) < strings.ToLower(genres[j]) })
	m.genres = append([]string{""}, genres...)

	years := make([]int, 0, len(yearSet))
	for y := range yearSet {
		years = append(years, y)
	}
	sort.Slice(years, func(i, j int) bool { return years[i] > years[j] })
	decSet := map[int]bool{}
	var decades []string
	for _, y := range years {
		d := (y / 10) * 10
		if !decSet[d] {
			decSet[d] = true
			decades = append(decades, fmt.Sprintf("%ds", d))
		}
	}
	eras := make([]string, 0, 1+len(decades)+len(years))
	eras = append(eras, "")
	eras = append(eras, decades...)
	for _, y := range years {
		eras = append(eras, strconv.Itoa(y))
	}
	m.eras = eras
	if m.genreIdx >= len(m.genres) {
		m.genreIdx = 0
	}
	if m.eraIdx >= len(m.eras) {
		m.eraIdx = 0
	}
}

func (m tuiMix) selectedGenre() string {
	if m.genreIdx > 0 && m.genreIdx < len(m.genres) {
		return m.genres[m.genreIdx]
	}
	return ""
}

func (m tuiMix) selectedEra() (string, int, bool) {
	if m.eraIdx <= 0 || m.eraIdx >= len(m.eras) {
		return "", 0, false
	}
	s := m.eras[m.eraIdx]
	if strings.HasSuffix(s, "s") {
		y, _ := strconv.Atoi(strings.TrimSuffix(s, "s"))
		return s, y, true
	}
	y, _ := strconv.Atoi(s)
	return s, y, false
}

func (m tuiMix) matchCount() int {
	genre := m.selectedGenre()
	_, year, decade := m.selectedEra()
	n := 0
	for _, t := range m.index.tracks {
		if genre != "" && !slices.Contains(t.Genres, genre) {
			continue
		}
		if year != 0 && !(t.Year == year || decade && t.Year >= year && t.Year < year+10) {
			continue
		}
		n++
	}
	return n
}

func (a *App) ensureMixIndex() tea.Cmd {
	if a.mix == nil {
		return nil
	}
	b := a.plex
	if b.client == nil || len(b.all) == 0 {
		return nil
	}
	if a.mix.index.matches(b) && !a.mix.index.partial {
		return nil
	}
	if a.mix.loading && a.mix.pendingClient == b.client && a.mix.pendingGen == b.generation {
		return nil
	}
	a.mix.loading = true
	a.mix.pendingClient = b.client
	a.mix.pendingGen = b.generation
	client, gen, lib, all := b.client, b.generation, b.profile.Library, b.all
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		tracks, err := client.MixLibrary(ctx, lib, all)
		return mixIndex{client, gen, tracks, err != nil}
	}
}

func (a App) handleMixKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	m := a.mix
	if m == nil {
		return a, nil
	}
	if a.plex.client == nil || len(a.plex.all) == 0 {
		switch key {
		case "enter":
			a.openPlex()
			return a, nil
		case "esc", "h":
			m.confirmed = false
			a.focus = model.FocusSidebar
		}
		return a, nil
	}
	maxField := 3
	if a.mixFade > 0 {
		maxField = 4
	}
	switch key {
	case "esc":
		m.confirmed = false
		a.focus = model.FocusSidebar
	case "j", "down":
		m.field = min(maxField, m.field+1)
	case "k", "up":
		m.field = max(0, m.field-1)
	case "left", "h":
		if m.field == 0 && len(m.genres) > 0 {
			m.genreIdx = (m.genreIdx - 1 + len(m.genres)) % len(m.genres)
			m.confirmed = false
		} else if m.field == 1 && len(m.eras) > 0 {
			m.eraIdx = (m.eraIdx - 1 + len(m.eras)) % len(m.eras)
			m.confirmed = false
		} else if m.field == 2 {
			m.fadeSec = max(2, m.fadeSec-1)
		} else if key == "h" {
			m.confirmed = false
			a.focus = model.FocusSidebar
		}
	case "right", "l":
		if m.field == 0 && len(m.genres) > 0 {
			m.genreIdx = (m.genreIdx + 1) % len(m.genres)
			m.confirmed = false
		} else if m.field == 1 && len(m.eras) > 0 {
			m.eraIdx = (m.eraIdx + 1) % len(m.eras)
			m.confirmed = false
		} else if m.field == 2 {
			m.fadeSec = min(12, m.fadeSec+1)
		}
	case "enter":
		if !m.index.matches(a.plex) {
			return a, a.ensureMixIndex()
		}
		if m.field == 4 && a.mixFade > 0 {
			a.mixFade = 0
			m.field = 3
			a.notice("DJ Automix crossfades turned off")
			return a, nil
		}
		if m.field == 0 || m.field == 1 {
			if m.field == 0 && len(m.genres) > 0 {
				m.genreIdx = (m.genreIdx + 1) % len(m.genres)
			} else if len(m.eras) > 0 {
				m.eraIdx = (m.eraIdx + 1) % len(m.eras)
			}
			m.confirmed = false
			return a, nil
		}
		count := m.matchCount()
		if count == 0 {
			m.genreIdx, m.eraIdx = 0, 0
			m.confirmed = false
			return a, nil
		}
		if a.queue.Len() > 0 && !m.confirmed {
			m.confirmed = true
			return a, nil
		}
		_, year, decade := m.selectedEra()
		tracks := selectMix(m.index.tracks, m.selectedGenre(), year, decade)
		if len(tracks) == 0 {
			a.notice("No matching tracks")
			return a, nil
		}
		if a.studio != nil {
			a.studio.stopBroadcast(&a)
		}
		m.confirmed = false
		next, cmd := a.replaceQueue(tracks, 0)
		app := next.(App)
		app.mixFade = uint32(max(2, min(m.fadeSec, 12)) * 1000)
		app.navigate(model.ViewHome)
		app.notice(fmt.Sprintf("DJ Automix started · %d tracks · %ds crossfade", len(tracks), m.fadeSec))
		return app, cmd
	case "x":
		m.genreIdx, m.eraIdx = 0, 0
		m.confirmed = false
	}
	return a, nil
}

func (a App) mixView(w, h int) string {
	th := a.theme
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	bright := lipgloss.NewStyle().Foreground(th.Fg).Bold(true)
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	muted := lipgloss.NewStyle().Foreground(th.FgMuted)

	var lines []string
	lines = append(lines, " "+accent.Render("◎  DJ Automix"))
	lines = append(lines, " "+muted.Render(strings.Repeat("─", max(10, w-2))), "")

	if a.plex.client == nil || len(a.plex.all) == 0 {
		lines = append(lines,
			" "+bright.Render("Choose your library"),
			" "+dim.Render("Connect a Plex music library to build a genre & era mix with equal-power crossfades."),
			"",
			" "+accent.Render("› Enter  Browse Plex Music"),
		)
		return strings.Join(lines, "\n")
	}
	if a.mix == nil || (a.mix.loading && a.mix.pendingClient == a.plex.client && a.mix.pendingGen == a.plex.generation) || !a.mix.index.matches(a.plex) {
		lines = append(lines, " "+accent.Render("◌  Reading genres and release years…"))
		return strings.Join(lines, "\n")
	}

	genre := a.mix.selectedGenre()
	if genre == "" {
		genre = "All genres"
	}
	era, _, _ := a.mix.selectedEra()
	if era == "" {
		era = "All years"
	}
	match := a.mix.matchCount()

	lines = append(lines,
		" "+muted.Render(strings.ToUpper(a.plex.profile.Library.Title+" · PLEX")),
		" "+bright.Render(genre)+"  "+accent.Render(era),
		" "+dim.Render(fmt.Sprintf("%d matching tracks · %d in the mix", match, min(50, match))),
		"",
	)

	renderRow := func(idx int, label, value string) string {
		marker := "  "
		lbl := dim.Render(fmt.Sprintf("%-14s", label))
		val := bright.Render(value)
		if a.mix.field == idx && a.focus == model.FocusContent {
			marker = "› "
			c := th.Controls()
			return lipgloss.NewStyle().Foreground(c.RowFg).Background(c.RowBg).Bold(true).Width(min(w-2, 58)).
				Render(marker + fmt.Sprintf("%-14s", label) + value)
		}
		return " " + marker + lbl + val
	}

	// Crossfade bar (2..12s)
	fadePct := a.mix.fadeSec - 2
	fadeBar := lipgloss.NewStyle().Foreground(th.Accent).Render(strings.Repeat("━", fadePct)) +
		lipgloss.NewStyle().Foreground(th.ProgressBg).Render(strings.Repeat("─", 10-fadePct))

	lines = append(lines,
		renderRow(0, "Genre", fmt.Sprintf("◀  %s  ▶", ansi.Truncate(genre, 30, "…"))),
		renderRow(1, "Release era", fmt.Sprintf("◀  %s  ▶", era)),
		renderRow(2, "Crossfade", fmt.Sprintf("%s  %d s", fadeBar, a.mix.fadeSec)),
		"",
	)

	cta := "Start mix"
	if match == 0 {
		cta = "Reset filters"
	} else if a.mix.confirmed {
		cta = "Replace queue & play"
	}
	if a.mix.field == 3 && a.focus == model.FocusContent {
		lines = append(lines, "  "+lipgloss.NewStyle().Foreground(th.Bg).Background(th.Accent).Bold(true).Render(" ▶  "+cta+" "))
	} else {
		lines = append(lines, "  "+accent.Render(" ▶  "+cta))
	}
	if a.mixFade > 0 {
		offLabel := fmt.Sprintf("Turn off fades (active: %ds)", a.mixFade/1000)
		if a.mix.field == 4 && a.focus == model.FocusContent {
			lines = append(lines, "  "+lipgloss.NewStyle().Foreground(th.Bg).Background(th.Warning).Bold(true).Render(" ○  "+offLabel+" "))
		} else {
			lines = append(lines, "  "+dim.Render(" ○  "+offLabel))
		}
	}
	lines = append(lines, "")
	if a.mix.confirmed {
		lines = append(lines, " "+lipgloss.NewStyle().Foreground(th.Warning).Render("Press Enter again to replace the shared music queue."))
	} else {
		lines = append(lines, " "+dim.Render("Random order · equal-power crossfades · ←/→ adjust · x reset filters"))
	}
	if a.mix.index.partial {
		lines = append(lines, " "+muted.Render("Some albums were unavailable. Using the tags found so far."))
	}
	return strings.Join(lines, "\n")
}
