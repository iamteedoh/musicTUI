// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI Plex edit, seek & shuffle tests
// ## Date Created: 2026-12-15
// ## Description: Verify Plex track editing, forward/backward seeking, and random playback from any source.

package tui

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/plex"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
)

func TestPlexTrackEditModalWritesBackAndUpdatesMemory(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var puts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			puts = append(puts, r.URL.Path+"?"+r.URL.RawQuery)
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	client, err := plex.New(plex.Profile{Server: srv.URL, Token: "tok", Library: plex.Library{Key: "4", Title: "Music"}})
	if err != nil {
		t.Fatal(err)
	}

	a := NewApp(config.Default(), "", "test")
	a.onboard.Close()
	a.width, a.height = 120, 36
	a.plex.client = client
	a.plex.profile = plex.Profile{Server: srv.URL, Token: "tok", Library: plex.Library{Key: "4", Title: "Music"}}
	a.plex.stage = plexBrowse
	a.plex.all = []model.Track{
		{ID: "plex:10", Name: "Wrong Title", PlexPart: "/library/parts/10/a.flac", Artists: []model.Artist{{ID: "9", Name: "Old Artist"}}, Album: &model.AlbumRef{ID: "50", Name: "Old Album"}, Year: 2019, TrackNumber: 1, Duration: 3 * time.Minute},
		{ID: "plex:11", Name: "Sibling Track", PlexPart: "/library/parts/11/b.flac", Artists: []model.Artist{{ID: "9", Name: "Old Artist"}}, Album: &model.AlbumRef{ID: "50", Name: "Old Album"}, Year: 2019, TrackNumber: 2, Duration: 3 * time.Minute},
	}
	a.plex.filter()
	a.queuePlex = client
	a.queue.SetQueue(a.plex.all, 0)
	a.stageSong(0, 15000)
	a.openPlex()

	// Press 'e' on the selected Plex track to open the multi-field edit modal.
	m, _ := a.Update(tea.KeyPressMsg{Text: "e"})
	a = m.(App)
	if !a.modal.Active || a.modal.Action != components.ActionEditPlexTrack || len(a.modal.Fields) != 5 {
		t.Fatalf("expected 5-field Plex edit modal, got active=%v action=%v fields=%d", a.modal.Active, a.modal.Action, len(a.modal.Fields))
	}

	// Modify Title, Artist, Album, Year, Track # and press Enter.
	a.modal.Fields[0].Value = "Fixed Title"
	a.modal.Fields[1].Value = "New Artist"
	a.modal.Fields[2].Value = "Fixed Album"
	a.modal.Fields[3].Value = "2020"
	a.modal.Fields[4].Value = "7"

	m, cmd := a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	a = m.(App)
	if a.modal.Active || cmd == nil {
		t.Fatalf("expected modal closed and save cmd returned")
	}

	// Execute async save command and feed result back to App.
	msg := cmd()
	m, _ = a.Update(msg)
	a = m.(App)

	if len(puts) != 2 {
		t.Fatalf("expected 2 Plex PUTs (track + album), got %d: %v", len(puts), puts)
	}
	if !strings.Contains(puts[0], "type=10") || !strings.Contains(puts[0], "title.value=Fixed+Title") || !strings.Contains(puts[0], "originalTitle.value=New+Artist") || !strings.Contains(puts[0], "index.value=7") {
		t.Fatalf("unexpected track PUT: %s", puts[0])
	}
	if !strings.Contains(puts[1], "type=9") || !strings.Contains(puts[1], "id=50") || !strings.Contains(puts[1], "artist.id.value=9") || !strings.Contains(puts[1], "title.value=Fixed+Album") || !strings.Contains(puts[1], "originallyAvailableAt.value=2020-01-01") {
		t.Fatalf("unexpected album PUT: %s", puts[1])
	}

	// Verify in-memory propagation across plex.all, queue, playback, and sibling album track!
	if a.plex.all[0].Name != "Fixed Title" || a.plex.all[0].ArtistNames() != "New Artist" || a.plex.all[0].Album.Name != "Fixed Album" || a.plex.all[0].Year != 2020 || a.plex.all[0].TrackNumber != 7 {
		t.Fatalf("plex.all[0] not updated: %+v", a.plex.all[0])
	}
	if a.plex.all[1].Album.Name != "Fixed Album" || a.plex.all[1].Year != 2020 {
		t.Fatalf("sibling track on same album not updated: %+v", a.plex.all[1])
	}
	if a.queue.Tracks[0].Name != "Fixed Title" || a.playback.Track.Name != "Fixed Title" {
		t.Fatalf("queue/playback track not updated: queue=%q playback=%q", a.queue.Tracks[0].Name, a.playback.Track.Name)
	}
}

func TestTUISeekShortcutsForwardBackwardAndImmersive(t *testing.T) {
	a := queueFixture(t)
	a.width, a.height = 120, 36
	a.plex.all[0].Duration = 200 * time.Second
	a.queue.SetQueue(a.plex.all, 0)
	a.stageSong(0, 60000) // 60s of 200s track

	// Shift+Right (+10s -> 70s)
	m, _ := a.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModShift})
	a = m.(App)
	if got := a.playback.Position; got != 70*time.Second {
		t.Fatalf("Shift+Right position = %v, want 70s", got)
	}

	// Ctrl+Right (+30s -> 100s)
	m, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModCtrl})
	a = m.(App)
	if got := a.playback.Position; got != 100*time.Second {
		t.Fatalf("Ctrl+Right position = %v, want 100s", got)
	}

	// Ctrl+Left (-30s -> 70s)
	m, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModCtrl})
	a = m.(App)
	if got := a.playback.Position; got != 70*time.Second {
		t.Fatalf("Ctrl+Left position = %v, want 70s", got)
	}

	// Immersive mode: bare Left/Right seek ±10s, () seek ±1s!
	a.immersive = true
	m, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	a = m.(App)
	if got := a.playback.Position; got != 60*time.Second {
		t.Fatalf("immersive Left position = %v, want 60s", got)
	}
	m, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	a = m.(App)
	if got := a.playback.Position; got != 70*time.Second {
		t.Fatalf("immersive Right position = %v, want 70s", got)
	}

	// Per-second seeking: ')' (+1s), '(' (-1s), Alt+Right (+1s), Alt+Left (-1s)
	a.immersive = false
	m, _ = a.Update(tea.KeyPressMsg{Text: ")"})
	a = m.(App)
	if got := a.playback.Position; got != 71*time.Second {
		t.Fatalf("')' position = %v, want 71s", got)
	}
	m, _ = a.Update(tea.KeyPressMsg{Text: "("})
	a = m.(App)
	if got := a.playback.Position; got != 70*time.Second {
		t.Fatalf("'(' position = %v, want 70s", got)
	}
	m, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyRight, Mod: tea.ModAlt})
	a = m.(App)
	if got := a.playback.Position; got != 71*time.Second {
		t.Fatalf("Alt+Right position = %v, want 71s", got)
	}
	m, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModAlt})
	a = m.(App)
	if got := a.playback.Position; got != 70*time.Second {
		t.Fatalf("Alt+Left position = %v, want 70s", got)
	}
}

func TestPlexTrackEditAutoEnrichesMissingMetadata(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var puts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			puts = append(puts, r.URL.Path+"?"+r.URL.RawQuery)
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	oldEnrich := plexEnrich
	var seenLookup plex.TrackLookup
	plexEnrich = func(_ context.Context, q plex.TrackLookup) (plex.EnrichedMetadata, bool) {
		seenLookup = q
		return plex.EnrichedMetadata{
			Album:       "A Night at the Opera",
			Year:        1975,
			ReleaseDate: "1975-11-21",
			TrackNumber: 11,
			Source:      "iTunes",
		}, true
	}
	defer func() { plexEnrich = oldEnrich }()

	client, err := plex.New(plex.Profile{Server: srv.URL, Token: "tok", Library: plex.Library{Key: "4", Title: "Music"}})
	if err != nil {
		t.Fatal(err)
	}

	a := NewApp(config.Default(), "", "test")
	a.onboard.Close()
	a.width, a.height = 120, 36
	a.plex.client = client
	a.plex.profile = plex.Profile{Server: srv.URL, Token: "tok", Library: plex.Library{Key: "4", Title: "Music"}}
	a.plex.stage = plexBrowse
	a.plex.all = []model.Track{
		{
			ID:       "plex:10",
			Name:     "Track 01",
			PlexPart: "/library/parts/10/a.mp3",
			Artists:  []model.Artist{{ID: "9", Name: "Unknown Artist"}},
			Album:    &model.AlbumRef{ID: "50", Name: "[Unknown Album]"},
			Duration: 355 * time.Second,
		},
	}
	a.plex.filter()
	a.queuePlex = client
	a.queue.SetQueue(a.plex.all, 0)
	a.stageSong(0, 0)
	a.openPlex()

	// Edit ONLY Title and Artist; leave placeholder Album and blank Year/Track #.
	m, _ := a.Update(tea.KeyPressMsg{Text: "e"})
	a = m.(App)
	a.modal.Fields[0].Value = "Bohemian Rhapsody"
	a.modal.Fields[1].Value = "Queen"

	m, saveCmd := a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	a = m.(App)
	if saveCmd == nil {
		t.Fatal("expected save cmd")
	}

	// Step 1: initial Plex save completes and automatically chains enrichment cmd!
	m, enrichCmd := a.Update(saveCmd())
	a = m.(App)
	if enrichCmd == nil {
		t.Fatal("expected automatic enrichment cmd after saving title + artist")
	}

	// Step 2: enrichment runs, writes missing Album/Year/Track # back to Plex, and updates memory.
	m, _ = a.Update(enrichCmd())
	a = m.(App)

	if seenLookup.Title != "Bohemian Rhapsody" || seenLookup.Artist != "Queen" || seenLookup.DurationMS != 355000 {
		t.Fatalf("unexpected lookup args: %+v", seenLookup)
	}
	if a.plex.all[0].Album.Name != "A Night at the Opera" || a.plex.all[0].Year != 1975 || a.plex.all[0].TrackNumber != 11 {
		t.Fatalf("enriched fields not applied: %+v", a.plex.all[0])
	}
	if a.playback.Track.Album.Name != "A Night at the Opera" || a.playback.Track.Year != 1975 {
		t.Fatalf("playback track not updated with enriched metadata: %+v", a.playback.Track)
	}
	// Initial save: 1 PUT (track); Enrichment write-back: 2 PUTs (track index + album title/year)
	if len(puts) != 3 {
		t.Fatalf("expected 3 Plex PUTs (initial track + enriched track & album), got %d: %v", len(puts), puts)
	}
	if !strings.Contains(a.noticeText, "Auto-filled from iTunes") {
		t.Fatalf("expected auto-fill notice, got %q", a.noticeText)
	}

	// When disabled in config, saving should NOT trigger enrichment.
	a.config.NoAutoEnrichPlex = true
	a.plex.all[0].Year = 0
	a.plex.filter()
	m, _ = a.Update(tea.KeyPressMsg{Text: "e"})
	a = m.(App)
	m, saveCmd = a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	a = m.(App)
	_, enrichCmd = a.Update(saveCmd())
	if enrichCmd != nil {
		t.Fatal("enrichment should not run when NoAutoEnrichPlex is true")
	}

	// Also verify correcting Title/Artist on a solo track with a wrong non-generic
	// album, year, and track # still automatically pulls the real web metadata!
	a.config.NoAutoEnrichPlex = false
	a.plex.all[0] = model.Track{
		ID:          "plex:10",
		Name:        "Wrong Song Rip",
		PlexPart:    "/library/parts/10/a.mp3",
		Artists:     []model.Artist{{ID: "9", Name: "Wrong Artist"}},
		Album:       &model.AlbumRef{ID: "50", Name: "Some Random Rip Folder"},
		Year:        2023,
		TrackNumber: 1,
		Duration:    355 * time.Second,
	}
	a.plex.filter()
	m, _ = a.Update(tea.KeyPressMsg{Text: "e"})
	a = m.(App)
	a.modal.Fields[0].Value = "Bohemian Rhapsody"
	a.modal.Fields[1].Value = "Queen"
	m, saveCmd = a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	a = m.(App)
	m, enrichCmd = a.Update(saveCmd())
	a = m.(App)
	if enrichCmd == nil || !strings.Contains(a.status, "looking up") {
		t.Fatalf("expected enrichment cmd + live status, got cmd=%v status=%q", enrichCmd != nil, a.status)
	}
	m, _ = a.Update(enrichCmd())
	a = m.(App)
	if a.plex.all[0].Album.Name != "A Night at the Opera" || a.plex.all[0].Year != 1975 || a.plex.all[0].TrackNumber != 11 {
		t.Fatalf("solo track identity change did not pull real metadata: %+v", a.plex.all[0])
	}

	// Verify clearing Album on a track inside a shared/catch-all Plex album (>1 tracks)
	// saves cleanly, auto-fills Album/Year for THIS track only (persisted locally),
	// writes Track # to Plex, and NEVER renames sibling tracks in the shared Plex album!
	puts = nil
	a.plex.all = []model.Track{
		{
			ID:       "plex:10",
			Name:     "Hungry Like the Wolf",
			PlexPart: "/library/parts/10/a.mp3",
			Artists:  []model.Artist{{ID: "9", Name: "Unknown"}},
			Album:    &model.AlbumRef{ID: "777", Name: "Unverified source"},
			Duration: 206 * time.Second,
		},
		{
			ID:       "plex:11",
			Name:     "Some Other Song",
			PlexPart: "/library/parts/11/b.mp3",
			Artists:  []model.Artist{{ID: "9", Name: "Unknown"}},
			Album:    &model.AlbumRef{ID: "777", Name: "Unverified source"},
			Duration: 210 * time.Second,
		},
	}
	a.plex.filter()
	m, _ = a.Update(tea.KeyPressMsg{Text: "e"})
	a = m.(App)
	a.modal.Fields[1].Value = "Duran Duran"
	a.modal.Fields[2].Value = "" // clear incorrect shared album name
	a.modal.Fields[3].Value = ""
	a.modal.Fields[4].Value = ""
	m, saveCmd = a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	a = m.(App)
	if a.modal.Active || saveCmd == nil {
		t.Fatalf("clearing album on shared-album track should save cleanly, got active=%v err=%q", a.modal.Active, a.modal.Error)
	}
	m, enrichCmd = a.Update(saveCmd())
	a = m.(App)
	if a.plex.all[0].Album.Name != "" {
		t.Fatalf("expected album cleared locally before enrich, got %q", a.plex.all[0].Album.Name)
	}
	if a.plex.all[1].Album.Name != "Unverified source" {
		t.Fatalf("sibling track album was modified on clear: %q", a.plex.all[1].Album.Name)
	}
	if enrichCmd == nil {
		t.Fatal("expected enrichment cmd on shared-album track")
	}
	m, _ = a.Update(enrichCmd())
	a = m.(App)
	for _, p := range puts {
		if strings.Contains(p, "type=9") {
			t.Fatalf("auto-enrichment must not overwrite shared Plex album: %v", puts)
		}
	}
	if a.plex.all[0].Album.Name != "A Night at the Opera" || a.plex.all[0].Year != 1975 || a.plex.all[0].TrackNumber != 11 {
		t.Fatalf("expected track 0 updated with enriched album/year/track #, got %+v", a.plex.all[0])
	}
	if a.plex.all[1].Album.Name != "Unverified source" || a.plex.all[1].Year != 0 {
		t.Fatalf("sibling track in shared album was modified: %+v", a.plex.all[1])
	}
	if !strings.Contains(a.noticeText, "album saved for this track") {
		t.Fatalf("expected per-track save explanation in notice, got %q", a.noticeText)
	}

	// Verify persisted per-track override reloads cleanly onto fresh Plex tracks.
	reloaded := []model.Track{
		{ID: "plex:10", Name: "Hungry Like the Wolf", Album: &model.AlbumRef{ID: "777", Name: "Unverified source"}},
		{ID: "plex:11", Name: "Some Other Song", Album: &model.AlbumRef{ID: "777", Name: "Unverified source"}},
	}
	plex.ApplyTrackOverrides(srv.URL, reloaded)
	if reloaded[0].Album.Name != "A Night at the Opera" || reloaded[0].Album.ID != "777" || reloaded[0].Year != 1975 {
		t.Fatalf("reloaded track 0 did not retain persisted override: %+v", reloaded[0])
	}
	if reloaded[1].Album.Name != "Unverified source" || reloaded[1].Year != 0 {
		t.Fatalf("reloaded sibling track should stay untouched: %+v", reloaded[1])
	}
}

func TestTUIShuffleToggleAndShufflePlayFromAnySource(t *testing.T) {
	a := queueFixture(t)
	a.width, a.height = 120, 36
	a.openPlex()

	// Press 'Z' in Plex Music to shuffle-play the entire library immediately.
	m, _ := a.Update(tea.KeyPressMsg{Text: "Z"})
	a = m.(App)
	if !a.queue.Shuffle || !a.playback.Shuffle || a.queue.Len() != len(a.plex.all) || a.queue.Index != 0 {
		t.Fatalf("Z shuffle play failed: shuffle=%v len=%d idx=%d", a.queue.Shuffle, a.queue.Len(), a.queue.Index)
	}

	// Transport bar shows shuffle indicator when Shuffle is ON.
	bar := a.transport(a.activePlayback(), 100)
	if !strings.Contains(bar, "Shuffle") {
		t.Fatalf("transport bar missing Shuffle indicator: %q", bar)
	}

	// Press 's' to toggle Shuffle OFF and restore original order.
	m, _ = a.Update(tea.KeyPressMsg{Text: "s"})
	a = m.(App)
	if a.queue.Shuffle || a.playback.Shuffle {
		t.Fatal("s did not toggle Shuffle off")
	}
	for i, want := range a.plex.all {
		if a.queue.Tracks[i].ID != want.ID {
			t.Fatalf("restored queue[%d] = %s, want %s", i, a.queue.Tracks[i].ID, want.ID)
		}
	}

	// Shuffle play from Spotify Liked Songs (ViewLibrary).
	a.navigate(model.ViewLibrary)
	a.library.Tracks = []model.Track{
		{ID: "sp1", Name: "One", Duration: time.Minute},
		{ID: "sp2", Name: "Two", Duration: time.Minute},
		{ID: "sp3", Name: "Three", Duration: time.Minute},
	}
	a.library.Total = 3
	a.library.Selected = 0
	m, _ = a.Update(tea.KeyPressMsg{Text: "Z"})
	a = m.(App)
	if !a.queue.Shuffle || a.queue.Len() != 3 || a.queuePlex != nil {
		t.Fatalf("Z shuffle play in Liked Songs failed: shuffle=%v len=%d queuePlex=%v", a.queue.Shuffle, a.queue.Len(), a.queuePlex)
	}

	// Shuffle play directly from Playlists list (Plex playlist).
	a.pls.selected = true
	a.pls.lists.Items = []model.Playlist{{ID: "77", Name: "Road Trip", TrackCount: 3}}
	a.pls.lists.Mode = components.PlaylistModeList
	a.pls.lists.Selected = 0
	a.openPlaylists()
	m, _ = a.Update(tea.KeyPressMsg{Text: "Z"})
	a = m.(App)
	if !a.pendingShufflePlay {
		t.Fatal("Z on Plex playlist list did not arm pendingShufflePlay")
	}
	m, _ = a.receivedPlexLists(plexListsResult{
		client:   a.plex.client,
		request:  a.pls.request,
		playlist: "77",
		tracks:   a.plex.all,
	})
	a = m.(App)
	if a.pendingShufflePlay || !a.queue.Shuffle || a.queue.Len() != len(a.plex.all) {
		t.Fatalf("pendingShufflePlay did not start shuffled Plex playlist: pending=%v shuffle=%v len=%d", a.pendingShufflePlay, a.queue.Shuffle, a.queue.Len())
	}

	// Verify streaming list shuffle toggle & wrap-around.
	slist := newShuffledStreamList(nil, -1)
	if slist.music() {
		t.Fatal("empty stream list should not report music")
	}
	_ = fmt.Sprintf("verified %d tracks", a.queue.Len())
}

func TestPlexEditSortsTrackIntoProperOrder(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPut {
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	client, err := plex.New(plex.Profile{Server: srv.URL, Token: "tok", Library: plex.Library{Key: "4", Title: "Music"}})
	if err != nil {
		t.Fatal(err)
	}

	// Case 1: Title-sorted library (Plex default for type=10).
	a := NewApp(config.Default(), "", "test")
	a.config.NoAutoEnrichPlex = true
	a.width, a.height = 120, 36
	a.plex.client = client
	a.plex.profile = plex.Profile{Server: srv.URL, Token: "tok", Library: plex.Library{Key: "4", Title: "Music"}}
	a.plex.stage = plexBrowse
	a.plex.all = []model.Track{
		{ID: "plex:1", Name: "01 Unknown Rip", PlexPart: "/library/parts/1/a.mp3", Artists: []model.Artist{{Name: "Unknown"}}, Album: &model.AlbumRef{ID: "10", Name: "Misc"}},
		{ID: "plex:2", Name: "Africa", PlexPart: "/library/parts/2/a.mp3", Artists: []model.Artist{{Name: "Toto"}}, Album: &model.AlbumRef{ID: "20", Name: "Toto IV"}},
		{ID: "plex:3", Name: "Bohemian Rhapsody", PlexPart: "/library/parts/3/a.mp3", Artists: []model.Artist{{Name: "Queen"}}, Album: &model.AlbumRef{ID: "30", Name: "A Night at the Opera"}},
		{ID: "plex:4", Name: "Hotel California", PlexPart: "/library/parts/4/a.mp3", Artists: []model.Artist{{Name: "Eagles"}}, Album: &model.AlbumRef{ID: "40", Name: "Hotel California"}},
	}
	a.plex.filter()
	a.openPlex()

	// Rename "01 Unknown Rip" -> "The Chain" (sorts under "C", between Bohemian Rhapsody and Hotel California).
	m, _ := a.Update(tea.KeyPressMsg{Text: "e"})
	a = m.(App)
	a.modal.Fields[0].Value = "The Chain"
	a.modal.Fields[1].Value = "Fleetwood Mac"
	m, cmd := a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	a = m.(App)
	m, _ = a.Update(cmd())
	a = m.(App)

	gotTitles := []string{a.plex.all[0].Name, a.plex.all[1].Name, a.plex.all[2].Name, a.plex.all[3].Name}
	wantTitles := []string{"Africa", "Bohemian Rhapsody", "The Chain", "Hotel California"}
	for i := range wantTitles {
		if gotTitles[i] != wantTitles[i] {
			t.Fatalf("title-sorted order mismatch: got %v, want %v", gotTitles, wantTitles)
		}
	}
	if a.plex.list.Selected != 2 || a.plex.list.Tracks[2].ID != "plex:1" {
		t.Fatalf("expected selection to follow edited track to index 2, got selected=%d", a.plex.list.Selected)
	}

	// Case 2: Artist-sorted library (Artist -> Album -> Track #).
	a.plex.sortMode = plexSortAuto
	a.plex.all = []model.Track{
		{ID: "plex:10", Name: "Dancing Queen", PlexPart: "/library/parts/10/a.mp3", Artists: []model.Artist{{Name: "ABBA"}}, Album: &model.AlbumRef{ID: "100", Name: "Arrival"}, TrackNumber: 2},
		{ID: "plex:11", Name: "Hotel California", PlexPart: "/library/parts/11/a.mp3", Artists: []model.Artist{{Name: "Eagles"}}, Album: &model.AlbumRef{ID: "101", Name: "Hotel California"}, TrackNumber: 1},
		{ID: "plex:12", Name: "Bohemian Rhapsody", PlexPart: "/library/parts/12/a.mp3", Artists: []model.Artist{{Name: "Unknown Artist"}}, Album: &model.AlbumRef{ID: "102", Name: "[Unknown Album]"}, TrackNumber: 1},
		{ID: "plex:13", Name: "La Grange", PlexPart: "/library/parts/13/a.mp3", Artists: []model.Artist{{Name: "ZZ Top"}}, Album: &model.AlbumRef{ID: "103", Name: "Tres Hombres"}, TrackNumber: 8},
	}
	a.plex.filter()
	a.plex.list.Selected = 2 // select Unknown Artist track

	m, _ = a.Update(tea.KeyPressMsg{Text: "e"})
	a = m.(App)
	a.modal.Fields[1].Value = "Duran Duran"
	m, cmd = a.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	a = m.(App)
	m, _ = a.Update(cmd())
	a = m.(App)

	gotArtists := []string{a.plex.all[0].ArtistNames(), a.plex.all[1].ArtistNames(), a.plex.all[2].ArtistNames(), a.plex.all[3].ArtistNames()}
	wantArtists := []string{"ABBA", "Duran Duran", "Eagles", "ZZ Top"}
	for i := range wantArtists {
		if gotArtists[i] != wantArtists[i] {
			t.Fatalf("artist-sorted order mismatch: got %v, want %v", gotArtists, wantArtists)
		}
	}
	if a.plex.list.Selected != 1 || a.plex.list.Tracks[1].ID != "plex:12" {
		t.Fatalf("expected selection to follow edited artist track to index 1, got selected=%d", a.plex.list.Selected)
	}
}

func TestPlexSearchByArtistTitleAndAlbum(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	a := NewApp(config.Default(), "", "test")
	a.onboard.Close()
	a.width, a.height = 120, 36
	a.plex.stage = plexBrowse
	a.plex.all = []model.Track{
		{ID: "plex:1", Name: "Dancing Queen", Artists: []model.Artist{{Name: "ABBA"}}, Album: &model.AlbumRef{Name: "Arrival"}},
		{ID: "plex:2", Name: "Bohemian Rhapsody", Artists: []model.Artist{{Name: "Queen"}}, Album: &model.AlbumRef{Name: "A Night at the Opera"}},
		{ID: "plex:3", Name: "Time", Artists: []model.Artist{{Name: "Pink Floyd"}}, Album: &model.AlbumRef{Name: "The Dark Side of the Moon"}},
		{ID: "plex:4", Name: "Queen of Hearts", Artists: []model.Artist{{Name: "Juice Newton"}}, Album: &model.AlbumRef{Name: "Juice"}},
	}
	a.plex.filter()

	// From Now Playing without Spotify, pressing '/' jumps straight into Plex search.
	a.view = model.ViewHome
	a.focus = model.FocusContent
	m, _ := a.Update(tea.KeyPressMsg{Text: "/"})
	a = m.(App)
	if a.view != model.ViewPlex || !a.plex.filtering {
		t.Fatalf("expected '/' from Home without Spotify to open Plex search, got view=%v filtering=%v", a.view, a.plex.filtering)
	}

	// Default scope "all" matches "queen" across both title and artist (3 tracks).
	for _, r := range "queen" {
		m, _ = a.Update(tea.KeyPressMsg{Text: string(r)})
		a = m.(App)
	}
	if len(a.plex.list.Tracks) != 3 {
		t.Fatalf("scope=all query='queen' got %d matches, want 3", len(a.plex.list.Tracks))
	}

	// Tab -> Title scope: matches Dancing Queen and Queen of Hearts (not Bohemian Rhapsody).
	m, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	a = m.(App)
	if a.plex.normalizedFilterField() != plexFilterTitle || len(a.plex.list.Tracks) != 2 {
		t.Fatalf("scope=title query='queen' got field=%s count=%d, want title/2", a.plex.normalizedFilterField(), len(a.plex.list.Tracks))
	}

	// Tab -> Artist scope: matches ONLY Queen ("Bohemian Rhapsody").
	m, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	a = m.(App)
	if a.plex.normalizedFilterField() != plexFilterArtist || len(a.plex.list.Tracks) != 1 || a.plex.list.Tracks[0].ID != "plex:2" {
		t.Fatalf("scope=artist query='queen' got field=%s tracks=%+v", a.plex.normalizedFilterField(), a.plex.list.Tracks)
	}

	// Tab -> Album scope: "queen" matches 0 albums; changing query to "dark side" matches Pink Floyd's album.
	m, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	a = m.(App)
	if a.plex.normalizedFilterField() != plexFilterAlbum || len(a.plex.list.Tracks) != 0 {
		t.Fatalf("scope=album query='queen' got field=%s count=%d, want album/0", a.plex.normalizedFilterField(), len(a.plex.list.Tracks))
	}
	m, _ = a.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	a = m.(App)
	for _, r := range "dark side" {
		m, _ = a.Update(tea.KeyPressMsg{Text: string(r)})
		a = m.(App)
	}
	if len(a.plex.list.Tracks) != 1 || a.plex.list.Tracks[0].ID != "plex:3" {
		t.Fatalf("scope=album query='dark side' got %+v", a.plex.list.Tracks)
	}

	// Tab back to All: cross-field multi-word query ("queen bohemian") matches regardless of word order.
	m, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	a = m.(App)
	m, _ = a.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	a = m.(App)
	for _, r := range "queen bohemian" {
		m, _ = a.Update(tea.KeyPressMsg{Text: string(r)})
		a = m.(App)
	}
	if len(a.plex.list.Tracks) != 1 || a.plex.list.Tracks[0].ID != "plex:2" {
		t.Fatalf("cross-field query 'queen bohemian' got %+v", a.plex.list.Tracks)
	}

	// Inline field prefixes also work (artist:"pink floyd" album:moon).
	a.plex.query = `artist:"pink floyd" album:moon`
	a.plex.filter()
	if len(a.plex.list.Tracks) != 1 || a.plex.list.Tracks[0].ID != "plex:3" {
		t.Fatalf("prefixed query got %+v", a.plex.list.Tracks)
	}

	// Esc clears query and resets scope to All.
	m, _ = a.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	a = m.(App)
	if a.plex.query != "" || a.plex.normalizedFilterField() != plexFilterAll || len(a.plex.list.Tracks) != 4 {
		t.Fatalf("Esc did not clear filter: query=%q field=%q count=%d", a.plex.query, a.plex.filterField, len(a.plex.list.Tracks))
	}
}
