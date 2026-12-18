// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI listening tests
// ## Date Created: 2026-12-12
// ## Description: Exercise Plex-only onboarding, input focus, responsive views and lyric timing.

package tui

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/lipgloss"

	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/lyrics"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/plex"
)

func TestPlexInputOwnsPlaybackKeys(t *testing.T) {
	t.Setenv(config.DirEnvVar, t.TempDir())
	a := NewApp(config.Default(), "", "test")
	a.width, a.height = 80, 24
	press := func(msg tea.KeyPressMsg) { m, _ := a.Update(msg); a = m.(App) }
	typeIn := func(s string) { press(tea.KeyPressMsg{Text: s}) }
	typeIn("p")
	if a.onboard.Active || a.view != model.ViewPlex || a.auth != nil {
		t.Fatal("Plex should work without Spotify")
	}
	typeIn("m")
	typeIn("https://example.org")
	press(tea.KeyPressMsg{Code: tea.KeyEnter})
	for _, r := range "qvrnsp/l" {
		typeIn(string(r))
	}
	if strings.Contains(a.View().Content, "qvrnsp/l") || a.plex.token != "qvrnsp/l" || a.immersive || a.queue.Shuffle {
		t.Fatal("token leaked or playback shortcut consumed input")
	}
	press(tea.KeyPressMsg{Code: tea.KeyEsc})
	a.openPlex()
	a.plex.stage = plexBrowse
	a.plex.all = []model.Track{{Name: "Sky", Album: &model.AlbumRef{Name: "One"}}, {Name: "Earth", Album: &model.AlbumRef{Name: "Seven"}}}
	typeIn("/")
	typeIn("seven")
	press(tea.KeyPressMsg{Code: tea.KeyEnter})
	if len(a.plex.list.Tracks) != 1 || a.plex.list.Tracks[0].Name != "Earth" {
		t.Fatal("filter missed album")
	}
}

func TestResponsivePlayerAndTiming(t *testing.T) {
	t.Setenv(config.DirEnvVar, t.TempDir())
	a := NewApp(config.Default(), "", "test")
	a.openPlex()
	a.plex.stage = plexBrowse
	track := model.Track{ID: "plex:3", PlexPart: "/library/parts/3/song", Name: strings.Repeat("日本語", 40), Album: &model.AlbumRef{Name: "Album"}, Duration: time.Minute}
	a.plex.all = []model.Track{track}
	a.plex.filter()
	a.playback.Track = &track
	a.lyrics.SetLyrics(lyrics.Parse("[00:01.100]hello\n[00:02]world"), track.ID)
	a.playback.Position = time.Second
	for _, size := range [][2]int{{42, 14}, {60, 19}, {80, 24}, {124, 42}, {180, 52}} {
		a.width, a.height = size[0], size[1]
		for _, mode := range []model.FocusMode{model.FocusSidebar, model.FocusContent, model.FocusRight} {
			a.focus = mode
			for _, a.immersive = range []bool{true, false} {
				frame := a.View().Content
				if lipgloss.Width(frame) > a.width || lipgloss.Height(frame) != a.height {
					t.Fatalf("layout %v focus %d spectrum %v got %dx%d\n%s", size, mode, a.immersive, lipgloss.Width(frame), lipgloss.Height(frame), frame)
				}
			}
		}
	}
	if strings.Contains(stripANSI(a.View().Content), "› hello") {
		t.Fatal("early highlight during intro")
	}
	m, _ := a.Update(tea.KeyPressMsg{Text: "]"})
	a = m.(App)
	if !strings.Contains(stripANSI(a.View().Content), "› hello") {
		t.Fatal("100 ms offset had no effect")
	}
	a.positionAt = time.Now().Add(-time.Second)
	if a.livePlayback().Position != time.Second {
		t.Fatal("clock moved on pause")
	}
}

func TestBrowsingQueueDoesNotSkipTracks(t *testing.T) {
	a := App{focus: model.FocusRight}
	a.queue.SetQueue([]model.Track{{ID: "a"}, {ID: "b"}, {ID: "c"}}, 0)
	m, _ := a.handleRightKey(tea.KeyPressMsg{Code: tea.KeyDown})
	a = m.(App)
	if a.queueCursor != 1 || a.queue.Current().ID != "a" || a.queue.Next().ID != "b" {
		t.Fatal("browsing changed the playback index")
	}
}

func TestWizardNavigationAndStaleSignIn(t *testing.T) {
	t.Setenv(config.DirEnvVar, t.TempDir())
	a := NewApp(config.Default(), "", "test")
	a.width, a.height = 42, 14
	press := func(k tea.KeyPressMsg) tea.Cmd { m, cmd := a.Update(k); a = m.(App); return cmd }
	a.openPlex()
	if !strings.Contains(stripANSI(a.View().Content), "Open Plex sign-in") || strings.Contains(a.View().Content, "Token") {
		t.Fatal("setup should offer browser sign-in first")
	}
	if cmd := press(tea.KeyPressMsg{Code: tea.KeyEnter}); cmd == nil || a.plex.cancel == nil {
		t.Fatal("no PIN request")
	}
	stale := a.plex.generation
	a.plex.pin = plex.PIN{ID: 123, Code: "AZ89"}
	frame := stripANSI(a.View().Content)
	if !strings.Contains(frame, "A  Z  8  9") || !strings.Contains(frame, "plex.tv/link") || lipgloss.Height(frame) != a.height {
		t.Fatalf("small PIN screen:\n%s", frame)
	}
	press(tea.KeyPressMsg{Code: tea.KeyEsc})
	m, cmd := a.Update(plexResult{generation: stale, servers: []plex.Server{{Name: "Old"}}})
	a = m.(App)
	if a.plex.stage != plexSetup || len(a.plex.servers) != 0 || a.plex.cancel != nil || cmd != nil {
		t.Fatal("late result reopened wizard")
	}
	press(tea.KeyPressMsg{Code: tea.KeyEnter})
	m, _ = a.Update(plexResult{generation: a.plex.generation, servers: []plex.Server{{Name: "Studio", Owned: true}, {Name: "Home"}}})
	a = m.(App)
	if !strings.Contains(stripANSI(a.View().Content), "2 / 3") {
		t.Fatal("server step missing")
	}
	press(tea.KeyPressMsg{Code: tea.KeyDown})
	press(tea.KeyPressMsg{Code: tea.KeyEnter})
	p := plex.Profile{Server: "https://selected", Token: "hidden"}
	m, _ = a.Update(plexResult{generation: a.plex.generation, profile: p, choices: []plex.Library{{Key: "1", Title: "Albums"}}})
	a = m.(App)
	if a.plex.stage != plexPicker || !strings.Contains(stripANSI(a.View().Content), "Albums") || plex.Load().Server != "" {
		t.Fatal("library step should not save yet")
	}
	press(tea.KeyPressMsg{Code: tea.KeyEsc})
	if a.plex.stage != plexServers || a.plex.selected != 1 {
		t.Fatal("forgot server selection")
	}
}

func TestLineSyncAcrossViewsAndRestarts(t *testing.T) {
	t.Setenv(config.DirEnvVar, t.TempDir())
	a := NewApp(config.Default(), "", "test")
	a.width, a.height = 120, 40
	a.onboard.Close()
	a.playback.Track = &model.Track{ID: "test", Duration: time.Minute, Name: "Song"}
	a.playback.IsPlaying = true
	a.playback.Position = 3500 * time.Millisecond
	a.positionAt = time.Now().Add(-time.Second)
	a.lyrics.SetLyrics(lyrics.Parse("[00:00]Zero\n[00:02]One\n[00:04]Two\n[00:04]Translation\n[00:28]Three\n[00:30]Four"), "test")
	if a.lyricPosition() != 3500 || a.lyrics.LineInterval != 2000 {
		t.Fatal("early playhead or invalid line interval")
	}
	press := func(r rune) { m, _ := a.Update(tea.KeyPressMsg{Text: string(r)}); a = m.(App) }
	press('{')
	for _, view := range []model.View{model.ViewHome, model.ViewLyrics, model.ViewPlex} {
		a.view = view
		a.plex.stage = plexBrowse
		for _, a.immersive = range []bool{true, false} {
			if !strings.Contains(stripANSI(a.View().Content), "› Zero ‹") {
				t.Fatalf("incorrect cue in %v immersive=%v", view, a.immersive)
			}
		}
	}
	press(']')
	cfg := config.Load()
	if a.lyricPosition() != 1600 || cfg.LyricOffset != 100 || cfg.LyricLines != -1 {
		t.Fatal("adjustment not saved")
	}
	a.lyrics.SetLyrics(lyrics.Parse("[00:00]New\n[00:03]song"), "next")
	if a.lyricPosition() != 600 {
		t.Fatal("line correction did not adapt to song")
	}
	press('\\')
	cfg = config.Load()
	if cfg.LyricOffset != 0 || cfg.LyricLines != 0 || a.lyricPosition() != 3500 {
		t.Fatal("reset failed")
	}
}

// Reproduce the measured cue spacing without storing audio or lyric text.
// Replacing a coarse delay with a fine one must not also apply a line's gap.
func TestFineLyricDelayAfterLineReset(t *testing.T) {
	t.Setenv(config.DirEnvVar, t.TempDir())
	cfg := config.Default()
	cfg.LyricLines = -1
	a := NewApp(cfg, "", "test")
	a.onboard.Close()
	a.width, a.height = 110, 36
	a.view = model.ViewLyrics
	a.playback.Track = &model.Track{ID: "timing", Name: "Timing", Duration: 125 * time.Second}
	a.lyrics.SetLyrics(lyrics.Parse("[00:05.07]A\n[00:08.15]B\n[00:13.04]C\n[00:16.86]D\n[00:22.16]\n[00:22.16]E\n[00:25.31]F\n[00:30.24]G\n[00:34.20]H\n[00:39.46]I"), "timing")
	if a.lyrics.LineInterval != 3960 {
		t.Fatal("unexpected cue spacing")
	}
	for _, key := range "\\[[[[[" {
		m, _ := a.Update(tea.KeyPressMsg{Text: string(key)})
		a = m.(App)
	}
	a.config = config.Load()
	for _, cue := range []struct {
		ms   int64
		want string
	}{{5569, ""}, {5570, "A"}, {8649, "A"}, {8650, "B"}, {13539, "B"}, {13540, "C"}, {22660, "E"}, {25810, "F"}} {
		a.playback.Position = time.Duration(cue.ms) * time.Millisecond
		for _, a.immersive = range []bool{false, true} {
			rendered := stripANSI(a.View().Content)
			if (cue.want == "" && strings.Contains(rendered, "› A ‹")) || (cue.want != "" && !strings.Contains(rendered, "› "+cue.want+" ‹")) {
				t.Fatalf("position %d ms, expanded %v: expected %q", cue.ms, a.immersive, cue.want)
			}
		}
	}
}

func TestEnterKeepsTheBrowserAnchored(t *testing.T) {
	t.Setenv(config.DirEnvVar, t.TempDir())
	a := NewApp(config.Default(), "", "test")
	a.openPlex()
	a.plex.stage = plexBrowse
	a.plex.all = []model.Track{{Name: "Anchor song", ID: "id"}, {Name: "Following track", ID: "id2"}}
	a.plex.filter()
	for _, h := range []int{19, 24, 38} {
		a.width, a.height = 108, h
		a.playback.Track = nil
		a.status = ""
		index := func() int {
			f := stripANSI(a.View().Content)
			for i, s := range strings.Split(f, "\n") {
				if strings.Contains(s, "Following track") {
					return i
				}
			}
			t.Fatal("track not visible")
			return -1
		}
		start := index()
		a.playback.Track = &a.plex.all[0]
		for _, status := range []string{"Loading track...", "", strings.Repeat("a very long error\n", 20)} {
			a.status = status
			a.lyrics.Loading = status != ""
			if got := index(); got != start || lipgloss.Height(a.View().Content) != h {
				t.Fatalf("height %d: row %d moved to %d", h, start, got)
			}
		}
		a.status = ""
		a.lyrics.SetLyrics(lyrics.Parse("[00:01]one\n[00:04]two"), "id")
		if index() != start {
			t.Fatal("lyrics arriving moved browser")
		}
	}
}

func TestListeningSceneKeysAndGeometry(t *testing.T) {
	t.Setenv(config.DirEnvVar, t.TempDir())
	a := NewApp(config.Default(), "", "test")
	a.onboard.Close()
	a.playback.Track = &model.Track{ID: "a", Name: "Song", Duration: 2 * time.Minute}
	a.lyrics.SetLyrics(lyrics.Parse("[00:00]one\n[00:03]two"), "a")
	press := func(k rune) { m, _ := a.Update(tea.KeyPressMsg{Text: string(k)}); a = m.(App) }
	press('v')
	if !a.immersive || a.viz.Style() != "Mariposa" {
		t.Fatal("missing opening scene")
	}
	for i, key := range "1234567890" {
		press(key)
		want := []string{"Nebula", "Loom", "Pulsar", "Hyperdrive", "Prism", "Liquid", "Northern Lights", "Singularity", "Oscilloscope", "Digital Rain"}[i]
		if a.viz.Style() != want {
			t.Fatalf("%c got %s", key, a.viz.Style())
		}
		for _, dim := range [][2]int{{42, 14}, {65, 20}, {108, 38}} {
			a.width, a.height = dim[0], dim[1]
			for j := range 2 {
				f := a.View().Content
				if lipgloss.Width(f) > a.width || lipgloss.Height(f) != a.height || strings.Contains(stripANSI(f), "› one ‹") != (j == 0) {
					t.Fatalf("layout or lyrics %v %s %d", dim, want, j)
				}
				press('f')
			}
		}
	}
	press('z')
	if a.viz.Style() != "Eclipse" || config.Load().VisualizerScene != "Eclipse" {
		t.Fatal("Eclipse scene not selected or saved")
	}
	press('h')
	if a.viz.Style() != "Event Horizon" || config.Load().VisualizerScene != "Event Horizon" {
		t.Fatal("Event Horizon scene not selected or saved")
	}
	press('m')
	if a.viz.Style() != "Aurora" {
		t.Fatal("Event Horizon did not wrap to Aurora")
	}
	press('b')
	press('M')
	press('m')
	if a.viz.Style() != "Mariposa" {
		t.Fatal("previous / next mismatch")
	}
	press('v')
	if a.immersive {
		t.Fatal("didn't return to browser")
	}
}

func TestRecentLyricsReuseIsLimitedToTheSameSource(t *testing.T) {
	t.Setenv(config.DirEnvVar, t.TempDir())
	a := NewApp(config.Default(), "", "test")
	track := model.Track{ID: "plex:42"}
	a.queuePlex = &plex.Client{}
	if a.prepareLyrics(track) == nil {
		t.Fatal("first visit should load")
	}
	msg := LyricsLoadedMsg{source: a.queuePlex, TrackID: track.ID, Result: lyrics.Parse("[00:02]Verse")}
	m, _ := a.Update(msg)
	a = m.(App)
	a.prepareLyrics(model.Track{ID: "plex:43"})
	if a.prepareLyrics(track) != nil || a.lyrics.Loading || !a.lyrics.Synced {
		t.Fatal("replay requested the same lyrics again")
	}
	a.queuePlex = &plex.Client{}
	if a.prepareLyrics(track) == nil {
		t.Fatal("another server reused a matching number")
	}
	m, _ = a.Update(msg)
	if m.(App).lyrics.Synced {
		t.Fatal("stale server lyrics were displayed")
	}
}

func TestPlainPlexLyricsUpgradeOnlyForMatchingTrack(t *testing.T) {
	a := queueFixture(t)
	track := a.plex.all[0]
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/library/metadata/1":
			io.WriteString(w, `{"MediaContainer":{"Metadata":[{"Media":[{"Part":[{"Stream":[{"streamType":4,"key":"/library/streams/1","format":"lrc"},{"streamType":4,"key":"/library/streams/2","format":"txt"}]}]}]}]}}`)
		case "/library/streams/2":
			io.WriteString(w, "local words")
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	c, err := plex.New(plex.Profile{Server: server.URL, Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	a.queuePlex = c
	a.prepareLyrics(track)
	calls := 0
	fetch := func(string, string, string, int) (*lyrics.Result, error) {
		calls++
		return lyrics.Parse("[00:01]matched"), nil
	}
	t.Setenv("MUSICTUI_PLEX_LYRICS", "local")
	m, cmd := a.Update(lookupLyrics(track, c, fetch)())
	if cmd != nil || calls != 0 || m.(App).lyrics.PlainText != "local words" {
		t.Fatal("local-only mode leaked metadata or lost the fallback")
	}
	t.Setenv("MUSICTUI_PLEX_LYRICS", "")
	m, cmd = a.Update(lookupLyrics(track, c, fetch)())
	a = m.(App)
	if cmd == nil || calls != 0 || a.lyrics.PlainText != "local words" {
		t.Fatal("plain lyrics should be visible before the timed lookup")
	}
	upgrade := cmd()
	m, _ = a.Update(upgrade)
	if !m.(App).lyrics.Synced || calls != 1 {
		t.Fatal("missing upgrade")
	}
	a.prepareLyrics(a.plex.all[1])
	m, _ = a.Update(upgrade)
	if m.(App).lyrics.Synced {
		t.Fatal("late upgrade replaced a different song")
	}
}

func TestRetryPlainLyricsAndIgnoreLateFailure(t *testing.T) {
	a := queueFixture(t)
	track := a.plex.all[0]
	a.playback.Track = &track
	a.queuePlex = a.plex.client
	a.lyrics.SetLyrics(lyrics.Parse("plain"), track.ID)
	m, cmd := a.Update(tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl})
	a = m.(App)
	if cmd == nil || !a.lyrics.Loading {
		t.Fatal("could not retry untimed lyrics")
	}
	m, _ = a.Update(LyricsLoadedMsg{TrackID: track.ID, source: a.queuePlex, Result: lyrics.Parse("[00:02]matched")})
	m, _ = m.(App).Update(LyricsErrorMsg{TrackID: track.ID, source: a.queuePlex, Message: "late"})
	if !m.(App).lyrics.Synced || m.(App).lyrics.Error != "" {
		t.Fatal("late failure covered timed lyrics")
	}
}
