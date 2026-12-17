// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI tests
// ## Date Created: 2026-12-12
// ## Description: Verify the desktop uses shared player state without exposing private playback data.

//go:build musicgui

package tui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/iamteedoh/musicTUI/internal/audio"
	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/lyrics"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/plex"
	sp "github.com/iamteedoh/musicTUI/internal/spotify"
	"github.com/iamteedoh/musicTUI/internal/studio"
	"github.com/iamteedoh/musicTUI/internal/theme"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
)

func TestDesktopOutputVolume(t *testing.T) {
	for input, want := range map[string]int{
		"Volume: front-left: 0 / 0% / -inf dB, front-right: 37356 / 57% / -14.65 dB": 57,
		"Volume: mono: 0 / 0% / -inf dB":                                             0,
		"Volume: mono: 72089 / 110% / 2.5 dB":                                        100,
		"no device":                                                                  100,
	} {
		if got := pulseVolume(input); got != want {
			t.Errorf("pulseVolume(%q) = %d, want %d", input, got, want)
		}
	}
	for input, want := range map[string]int{
		"Volume: 0.57":         57,
		"Volume: 0.57 [MUTED]": 0,
		"Volume: 0.00":         0,
		"Volume: 1.50":         100,
		"unavailable":          100,
	} {
		if got := wireVolume(input); got != want {
			t.Errorf("wireVolume(%q) = %d, want %d", input, got, want)
		}
	}
}

func TestDesktopOutputWatchFallbackAndCancellation(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var levels []int
	watchOutput(ctx, func(n int) { levels = append(levels, n) })
	if !slices.Equal(levels, []int{100}) {
		t.Fatalf("missing audio utilities should leave player volume in control, got %v", levels)
	}
	d := Desktop{volumeReactive: true, stopOutputWatch: cancel}
	d.a.playback.IsPlaying = true
	d.a.playback.Volume = 73
	d.emit = func(event string, value any) {
		t.Fatalf("disabled monitor emitted %s: %v", event, value)
	}
	d.Update(Action{Op: "volumeReactive", Value: 0})
	d.Update(outputVolumeMsg{ctx: ctx, percent: 0})
	if ctx.Err() == nil || d.stopOutputWatch != nil || d.volumeReactive || d.a.playback.Volume != 73 || !d.a.playback.IsPlaying {
		t.Fatal("turning off volume response must stop the watcher and preserve playback")
	}
}

func TestDesktopVocalAndPercussionSignalsAreIndependentOfBeat(t *testing.T) {
	a := queueFixture(t)
	a.createEngine("")
	if !a.engine.DesktopAnalysis {
		t.Fatal("terminal did not request vocal/percussion audio analysis")
	}
	a.desktop = true
	a.createEngine("")
	if !a.engine.DesktopAnalysis {
		t.Fatal("desktop did not request audio analysis")
	}
	d := Desktop{a: a}
	d.spectrum.Store(a.engine.Spectrum)
	voice := audio.Vocal{Level: 0.65, Pitch: 220}
	a.engine.Spectrum.Write(audio.SpectrumData{Vocal: voice})
	if s := d.Signal(); s.Beat != 0 || s.Vocal != voice {
		t.Fatal("voice lost between beats")
	}
	hit := audio.Percussion{Low: 1, Mid: 0.5, High: 0.75}
	a.engine.Spectrum.Write(audio.SpectrumData{Percussion: hit, Vocal: voice})
	if s := d.Signal(); s.Percussion != hit || s.Vocal != voice || s.Beat != 0 {
		t.Fatal("lost percussion under a voice between beat triggers")
	}
	a.engine.Spectrum.Write(audio.SpectrumData{BeatIntensity: 1})
	if s := d.Signal(); s.Beat != 1 || s.Vocal != (audio.Vocal{}) || s.Percussion != (audio.Percussion{}) {
		t.Fatal("stale vocal or percussion on a beat-only frame")
	}
}

func TestDesktopMediaButtons(t *testing.T) {
	d := Desktop{a: queueFixture(t), Covers: newCovers(), emit: func(string, any) {}}
	d.a.desktop = true
	d.a.queue.SetQueue(d.a.plex.all, 0)
	d.a.stageSong(0, 12000)
	d.a.modal.ShowConfirm("Replace queue?", "Keep this dialog open", components.ActionReplaceQueue, "")
	d.Update(Action{Op: "media", Key: "MediaTrackNext"})
	if d.a.queue.Index != 1 || !d.a.modal.Active {
		t.Fatal("the window's media button should work through an open dialog")
	}
	d.a.stageSong(1, 12000)
	d.live = &broadcast{
		item:    studio.Item{Kind: "radio", ID: "radio", Title: "Station", Live: true},
		playing: true, cancel: func() {},
	}
	for _, button := range []string{"MediaTrackNext", "MediaTrackPrevious", "MediaPlay", "MediaRewind"} {
		d.Update(Action{Op: "media", Key: button})
		if d.live == nil || !d.live.playing || d.a.queue.Index != 1 {
			t.Fatalf("%s interrupted live radio or moved the parked queue", button)
		}
	}
	d.Update(Action{Op: "media", Key: "MediaStop"})
	if d.live != nil || d.a.queue.Index != 1 || d.a.playback.Position != 12*time.Second {
		t.Fatal("Stop should only end the active station")
	}
}

func TestDesktopPlayUsesVisibleSelection(t *testing.T) {
	for _, action := range []Action{{Op: "transport", Key: " "}, {Op: "media", Key: "MediaPlay"}} {
		d := Desktop{a: queueFixture(t)}
		d.a.desktop = true
		d.a.navigate(model.ViewPlaylists)
		p := d.a.activeLists()
		p.Mode, p.Tracks, p.TrackSelected = components.PlaylistModeTracks, d.a.plex.all, 2
		d.Update(action)
		if song := d.a.queue.Current(); song == nil || song.ID != "plex:3" || d.a.view != model.ViewPlaylists {
			t.Fatalf("%s failed to play the highlighted playlist song: %v", action.Op, song)
		}
	}
}

func TestDesktopSessionHandoff(t *testing.T) {
	a := queueFixture(t)
	d := Desktop{a: a, Covers: newCovers()}
	d.Update(Action{Op: "row", Key: "A", Index: 1})
	if d.a.queue.Len() != 3 || d.a.playback.Track != nil {
		t.Fatal("appending a list should not start playback")
	}
	d.a.stageSong(1, 1234)
	d.Update(Action{Op: "seek", Value: 42100})
	d.Update(Action{Op: "queue", Key: "K", Index: 1})
	d.Update(Action{Op: "queue", Key: "d", Index: 2})
	d.Update(Action{Op: "queue", Key: "u"})
	d.Update(Action{Op: "transport", Key: "r"})
	if d.a.playback.Repeat != model.RepeatContext {
		t.Fatal("transport did not reach player")
	}
	if err := d.a.SaveSession(); err != nil {
		t.Fatal(err)
	}
	terminal := NewApp(config.Default(), "", "test")
	terminal.plex.client = a.plex.client
	terminal.plex.stage = plexBrowse
	terminal.plex.all = a.plex.all
	terminal.restorePlex()
	if terminal.queue.Len() != 3 || terminal.queue.Index != 0 || terminal.queue.Current().ID != "plex:2" || terminal.playback.Position != 42100*time.Millisecond || !terminal.resumePending {
		t.Fatal("desktop session did not round trip to terminal")
	}
}

func TestDesktopDataBoundary(t *testing.T) {
	a := queueFixture(t)
	a.accessToken = "token-fixture"
	a.plex.profile.Token = "token-fixture"
	a.plex.token = "token-fixture"
	a.config.Import.GoogleClientSecret = "secret-fixture"
	a.plex.all[0].Album = &model.AlbumRef{Name: "Title", ImageURL: "/library/metadata/1/thumb"}
	for len(a.plex.all) < 200 {
		a.plex.all = append(a.plex.all, a.plex.all...)
	}
	a.plex.filter()
	d := Desktop{a: a, Covers: newCovers()}
	d.Update(Action{Op: "page", Index: 48})
	snap := d.snapshot()
	rows := snap["Rows"].([]row)
	if len(rows) != pageSize || rows[0].Index != 48 || !strings.HasPrefix(rows[0].Art, "/cover/") {
		t.Fatal("missing artwork key or unbounded page")
	}
	raw, err := json.Marshal(snap)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"token-fixture", "secret-fixture", "/library/", "example.invalid"} {
		if strings.Contains(string(raw), private) {
			t.Fatalf("private value %s in desktop payload", private)
		}
	}
	w := httptest.NewRecorder()
	d.Covers.ServeHTTP(w, httptest.NewRequest("GET", "/library/parts/1", nil))
	if w.Code != 404 {
		t.Fatal("accepted arbitrary artwork path")
	}
	d.Update(Action{Op: "row", Key: "enter", Index: -1})
	d.Update(Action{Op: "row", Key: "enter", Index: 500})
	if !d.a.queue.IsEmpty() || d.a.plex.list.Selected != 0 {
		t.Fatal("stale row changed selection")
	}
}

func TestDesktopPresetParity(t *testing.T) {
	a := queueFixture(t)
	a.navigate(model.ViewEqualizer)
	d := Desktop{a: queueFixture(t), Covers: newCovers()}
	// Use the exact table supplied to musicGUI's preset menu.
	for i, p := range d.snapshot()["Presets"].([]config.Preset) {
		if i != 0 {
			pressControls(&a, "p")
		}
		d.Update(Action{Op: "eq", Gains: p.Gains})
		if a.config.Equalizer.Name() != p.Name || a.config.ActiveEQ() != d.a.config.ActiveEQ() || d.snapshot()["EQ"] != a.config.Equalizer {
			t.Fatalf("%s: GUI %v, terminal %v", p.Name, d.a.config.Equalizer, a.config.Equalizer)
		}
	}
}

func TestDesktopSettingsAndFirstRun(t *testing.T) {
	t.Setenv(config.DirEnvVar, t.TempDir())
	d := NewDesktop(config.Default(), "", "test")
	d.Start(func(string, any) {})
	d.Send(Action{Op: "ready"})
	d.Send(Action{Op: "view", Key: "plex"})
	d.Send(Action{Op: "plex", Key: "m"})
	d.Send(Action{Op: "plex", Key: "enter", Text: "https://example.invalid"})
	d.Send(Action{Op: "eq", Gains: config.Gains{80, -31, 5}, Bypass: true})
	d.Send(Action{Op: "setting", Key: "theme", Text: "gruvbox"})
	d.Send(Action{Op: "setting", Key: "theme", Text: "invalid"})
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	if !d.a.plex.password || d.a.plex.server != "https://example.invalid" {
		t.Fatal("manual URL step failed")
	}
	c := config.Load()
	if c.Theme != "gruvbox" {
		t.Fatal("theme not persisted")
	}
	if !c.Bypass || c.Equalizer != (config.Gains{12, -12, 5}) || c.ActiveEQ() != (config.Gains{}) {
		t.Fatal("invalid EQ on restart")
	}
}
func TestDesktopLyrics(t *testing.T) {
	l := components.Lyrics{Lines: []lyrics.LyricLine{{Text: "café noir", Words: []lyrics.Word{{Start: 0}, {Start: 6, TimeMs: 230}}}}}
	words := desktopLyrics(l)[0]["Words"].([]data)
	if words[0]["Text"] != "café " || words[1]["Text"] != "noir" || words[1]["At"] != int64(230) {
		t.Fatal("word split or offset changed")
	}
}

func TestDesktopLoadsTerminalPlaylistAndQueueBeforeReady(t *testing.T) {
	a := queueFixture(t)
	for i := 3; i < 100; i++ {
		a.plex.all = append(a.plex.all, model.Track{ID: fmt.Sprintf("plex:%d", i+1), PlexPart: "/private", Duration: time.Minute})
	}
	a.plex.filter()
	a.openPlaylists()
	a.pls.selected = true
	p := a.activeLists()
	p.Items = []model.Playlist{{ID: "favourites", Name: "Favourites"}}
	p.Select()
	p.Tracks, p.TracksLoading, p.TrackSelected = a.plex.all, false, 94
	a.queuePlex = a.plex.client
	a.queue.SetQueue(append(slices.Clone(a.plex.all), a.plex.all[0]), 100)
	a.stageSong(100, 14000)
	reply := make(chan bool, 1)
	m, _ := a.Update(sessionRequest{reply})
	if !<-reply {
		t.Fatal("could not checkpoint live session")
	}
	a = m.(App)
	d := NewDesktop(config.Default(), "", "test")
	defer func() {
		if d.a.mprisServer != nil {
			d.a.mprisServer.Close()
		}
	}()
	d.Update(plexResult{profile: a.plex.profile, client: a.plex.client, tracks: a.plex.all})
	d.Update(plexListsResult{client: a.plex.client, request: d.a.pls.request, items: p.Items})
	d.Update(plexListsResult{client: a.plex.client, request: d.a.pls.request, playlist: p.CurrentID, tracks: a.plex.all})
	var snap data
	d.emit = func(_ string, value any) { snap = value.(data) }
	d.Update(Action{Op: "ready"})
	if snap["View"] != "lists" || snap["Playlist"] != "Favourites" || snap["Selected"] != 94 || snap["Page"] != 48 {
		t.Fatal("lost open playlist, page or cursor")
	}
	if snap["At"] != 100 || snap["QueueTotal"] != 101 || snap["QueueStart"] != 99 || snap["Position"] != int64(14000) || snap["Playing"] != false {
		t.Fatal("lost playback position or duplicate occurrence before ready")
	}
	d.Update(Action{Op: "queue", Key: "d", Index: 24})
	if err := d.a.SaveSession(); err != nil {
		t.Fatal(err)
	}
	if err := a.SaveSession(); err != nil {
		t.Fatal(err)
	}
	var check App
	check.restoreBrowser()
	if len(check.saved.PlexIDs) != 100 || check.saved.QueueIndex != 99 {
		t.Fatal("stale terminal exit overwrote desktop queue")
	}
}

func TestDesktopRestoresSpotifyPlaylistAfterPagination(t *testing.T) {
	t.Setenv(config.DirEnvVar, t.TempDir())
	cfg := config.Default()
	cfg.Spotify.ClientID = "fixture"
	a := NewApp(cfg, "", "test")
	a.client = &sp.Client{}
	a.home.Username = "fixture"
	a.openPlaylists()
	a.playlist.Items = []model.Playlist{{ID: "mix", Name: "Mix"}}
	a.playlist.Select()
	for i := 0; i < 80; i++ {
		a.playlist.Tracks = append(a.playlist.Tracks, model.Track{ID: fmt.Sprint(i), Name: "Sample"})
	}
	a.playlist.TracksLoading = false
	a.playlist.TrackSelected = 79
	a.queue.SetQueue(a.playlist.Tracks, -1)
	if err := a.SaveSession(); err != nil {
		t.Fatal(err)
	}
	d := NewDesktop(cfg, "", "test")
	defer func() {
		if d.a.mprisServer != nil {
			d.a.mprisServer.Close()
		}
	}()
	d.Update(AuthSuccessMsg{Username: a.home.Username, Client: &sp.Client{}})
	d.Update(PlaylistsLoadedMsg{Playlists: a.playlist.Items, Total: 1})
	d.Update(PlaylistTracksLoadedMsg{PlaylistID: "mix", Tracks: a.playlist.Tracks[:40], Total: 80})
	d.Update(PlaylistTracksLoadedMsg{PlaylistID: "mix", Tracks: a.playlist.Tracks[40:], Total: 80})
	s := d.snapshot()
	if s["View"] != "lists" || s["Playlist"] != "Mix" || s["Page"] != 48 || s["Selected"] != 79 || s["QueueTotal"] != 80 || s["At"] != -1 {
		t.Fatal("lost Spotify playlist or unplayed queue")
	}
}

func TestDesktopMixFilters(t *testing.T) {
	tracks := []model.Track{
		{ID: "a", Genres: []string{"House", "Dance"}, Year: 1999},
		{ID: "b", Genres: []string{"House"}, Year: 2000},
		{ID: "c", Genres: []string{"Dance"}, Year: 1991},
		{ID: "d"},
	}
	for _, tc := range []struct {
		genre  string
		year   int
		decade bool
		want   string
	}{
		{"", 0, false, "abcd"}, {"House", 0, false, "ab"}, {"", 1990, true, "ac"}, {"", 1999, false, "a"}, {"Dance", 1999, false, "a"}, {"House", 1990, true, "a"}, {"House", 2001, false, ""},
	} {
		got := selectMix(tracks, tc.genre, tc.year, tc.decade)
		var ids []string
		for _, tr := range got {
			ids = append(ids, tr.ID)
		}
		slices.Sort(ids)
		if strings.Join(ids, "") != tc.want {
			t.Errorf("mix %+v got %v", tc, ids)
		}
	}
	if len(selectMix(make([]model.Track, 800), "", 0, false)) != 50 || tracks[0].ID != "a" {
		t.Fatal("mix length or source order")
	}
}

func TestDesktopCrossfadeWindow(t *testing.T) {
	a := App{mixFade: 6000}
	tracks := []model.Track{{PlexPart: "one", Duration: time.Minute}, {PlexPart: "two", Duration: time.Minute}}
	a.queue.SetQueue(tracks, 0)
	a.playback = model.PlaybackState{Track: &tracks[0], IsPlaying: true, Position: 54 * time.Second}
	if a.transition() != 6000 || a.queue.Index != 0 {
		t.Fatal("expected a six-second transition")
	}
	a.queue.Repeat = model.RepeatTrack
	if a.transition() != 0 {
		t.Fatal("overlapped repeat one")
	}
	a.queue.Repeat = model.RepeatOff
	a.queue.Tracks[1].Duration = 3 * time.Second
	if a.transition() != 0 {
		t.Fatal("long fade over a short track")
	}
	a.playback.Position = 59 * time.Second
	if a.transition() != 1000 {
		t.Fatal("did not shorten fade")
	}
	a.playback.IsPlaying = false
	if a.transition() != 0 {
		t.Fatal("advanced while paused")
	}
	a.queueChanged()
	if a.mixFade != 0 {
		t.Fatal("unrelated queue inherited DJ mode")
	}
}

func TestDesktopPalettes(t *testing.T) {
	choices := desktopThemes()
	keys := theme.Options()
	if len(keys) != len(choices) {
		t.Fatal("missing theme")
	}
	for i, p := range choices {
		if p.Key != keys[i] || p.Name == "" || len(p.Surface) != 7 {
			t.Fatal(p)
		}
		for _, color := range p.Colors {
			if len(color) != 7 || color[0] != '#' {
				t.Fatal(color)
			}
		}
	}
}

func TestDesktopStreamingQueue(t *testing.T) {
	a := queueFixture(t)
	a.queue.SetQueue(slices.Clone(a.plex.all), 1)
	a.stageSong(1, 42000)
	saved := a.queue.Current().ID
	tracks := []studio.Selection{
		{Item: studio.Item{ID: "track1", Kind: "youtube", Title: "First", MS: 4000}},
		{Item: studio.Item{ID: "track2", Kind: "soundcloud", Title: "Second", MS: 5000}},
		{Item: studio.Item{ID: "track3", Kind: "youtube", Title: "Third", MS: 6000}},
	}
	list := streamList{tracks: tracks, at: 1}
	if i, ok := list.next(1, true); !ok || i != 2 {
		t.Fatal("did not advance")
	}
	list.repeat = model.RepeatTrack
	if i, ok := list.next(1, true); !ok || i != 1 {
		t.Fatal("did not repeat current track")
	}
	if i, ok := list.next(1, false); !ok || i != 2 {
		t.Fatal("manual skip stuck on repeat")
	}
	list.repeat = model.RepeatOff
	d := Desktop{a: a, Covers: newCovers(), emit: func(string, any) {}, live: &broadcast{item: tracks[1].Item, list: list, playing: true}}
	d.handleStream(Action{Op: "stream", Key: "drop", Index: 0})
	s := d.snapshot()
	if s["StreamAt"] != 0 || s["StreamID"] != "track2" || len(s["StreamRows"].([]row)) != 2 || s["QueueMS"] != int64(11000) {
		t.Fatal("removing an earlier stream displaced the current selection")
	}
	d.handleStream(Action{Op: "stream", Key: "drop", Index: 1})
	if _, ok := d.live.list.next(1, true); ok {
		t.Fatal("unexpected wrap")
	}
	rd, wr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer wr.Close()
	defer rd.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d.live.next = &streamInput{pipe: rd, cancel: cancel}
	d.handleStream(Action{Op: "transport", Key: "r"})
	if d.live.list.repeat != model.RepeatContext || ctx.Err() == nil || d.live.next != nil {
		t.Fatal("repeat change kept a stale preloaded track")
	}
	if i, ok := d.live.list.next(-1, false); !ok || i != 0 {
		t.Fatal("context did not wrap")
	}
	d.live = nil
	if d.a.queue.Current().ID != saved || d.a.queue.Index != 1 || d.a.queue.Len() != 3 || d.a.playback.Position != 42*time.Second || d.a.queue.Repeat != model.RepeatOff {
		t.Fatal("stream edits changed the saved music session")
	}
	if _, ok := d.snapshot()["StreamRows"]; ok {
		t.Fatal("ended stream still visible")
	}
}

func TestStreamDrainsBeforeReportingDecoderFailure(t *testing.T) {
	in := streamInput{ctx: t.Context(), done: make(chan error, 1)}
	in.done <- errors.New("source disconnected")
	events := make(chan audio.Event, 3)
	events <- audio.Event{Kind: "position", PositionMs: 226300}
	events <- audio.Event{Kind: "end_of_track", PositionMs: 227628}
	events <- audio.Event{Kind: "stopped"}
	var got []audio.Event
	in.forward(events, func(e audio.Event) { got = append(got, e) })
	if len(got) != 2 || got[0].Kind != "position" || got[0].Error != "" ||
		got[1].Kind != "end_of_track" || got[1].PositionMs != 227628 || got[1].Error != "source disconnected" {
		t.Fatalf("expected one terminal event after all the audio, got %+v", got)
	}
	b := broadcast{item: studio.Item{MS: 228000}}
	if !b.complete(got[1]) {
		t.Fatal("a rounded duration and late error prevented advancing")
	}
	for _, e := range []audio.Event{
		{Kind: "end_of_track", PositionMs: 210000},
		{Kind: "end_of_track", PositionMs: 210000, Error: "disconnected"},
		{Kind: "error", Error: "no audio"},
		{Kind: "stopped"},
	} {
		if b.complete(e) {
			t.Errorf("treated an interruption as a complete song: %+v", e)
		}
	}
	b.item.MS = 0
	if !b.complete(audio.Event{Kind: "end_of_track", PositionMs: 9000}) || b.complete(got[1]) {
		t.Fatal("unknown duration must use the decoder result")
	}
}

func TestStreamRetainsQueueUntilExplicitStop(t *testing.T) {
	for _, tc := range []struct {
		name   string
		at     int
		event  audio.Event
		wantAt int
		wantMS int64
	}{
		{"retry exhausted", 0, audio.Event{Kind: "end_of_track", PositionMs: 19000, Error: "disconnected"}, 0, 19000},
		{"bridge stopped", 0, audio.Event{Kind: "stopped"}, 0, 18000},
		{"failed handoff", 0, audio.Event{Kind: "end_of_track", PositionMs: 29900, Error: "late exit"}, 1, 0},
		{"last song played", 1, audio.Event{Kind: "end_of_track", PositionMs: 29900}, 1, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := queueFixture(t)
			t.Setenv("PATH", t.TempDir()) // The next decoder cannot start.
			a.queue.SetQueue(slices.Clone(a.plex.all), 1)
			a.stageSong(1, 42000)
			tracks := []studio.Selection{
				{Item: studio.Item{ID: "one", Kind: "youtube", MS: 30000}},
				{Item: studio.Item{ID: "two", Kind: "youtube", MS: 30000}},
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			b := &broadcast{
				ctx: ctx, cancel: cancel, engine: audio.NewEngine("", ""),
				list: streamList{tracks: tracks, at: tc.at}, item: tracks[tc.at].Item,
				playing: true, position: 18000, retried: true,
			}
			d := Desktop{a: a, Covers: newCovers(), emit: func(string, any) {}, live: b}
			d.handleStream(streamEvent{b, tc.event})
			d.handleStream(streamEvent{b, audio.Event{Kind: "playing", PositionMs: 1}})
			s := d.snapshot()
			if d.live != b || b.engine != nil || ctx.Err() == nil || b.playing || b.buffering || b.idle == "" ||
				s["StreamAt"] != tc.wantAt || s["StreamID"] != tracks[tc.wantAt].ID ||
				len(s["StreamRows"].([]row)) != 2 || s["Position"] != tc.wantMS {
				t.Fatalf("lost the selection, retry point or queue at %d ms", tc.wantMS)
			}
			d.handleStream(Action{Op: "stream", Key: "stop"})
			if d.live != nil || d.a.queue.Len() != 3 || d.a.queue.Index != 1 || d.a.playback.Position != 42*time.Second {
				t.Fatal("End stream did not return to the parked queue")
			}
		})
	}
}

func TestStreamLyricsFollowActiveRecording(t *testing.T) {
	a := queueFixture(t)
	a.lyrics.SetLyrics(lyrics.Parse("[00:01]Parked"), "plex:1")
	track := studio.Item{ID: "two", Kind: "youtube", Title: "Now playing", Detail: "Artist"}
	b := &broadcast{item: track, lyrics: components.Lyrics{Loading: true}}
	d := Desktop{a: a, Covers: newCovers(), live: b, emit: func(string, any) {}}
	old := &broadcast{item: track}
	d.handleStream(streamLyrics{source: old, result: lyrics.Parse("[00:02]Previous request")})
	if !b.lyrics.Loading || b.lyrics.Synced {
		t.Fatal("stale response replaced the current stream")
	}
	d.handleStream(streamLyrics{source: b, result: lyrics.Parse("[00:01]First line\n[00:04]Next line")})
	d.handleStream(Action{Op: "transport", Key: "]"})
	d.handleStream(Action{Op: "transport", Key: "}"})
	s := d.snapshot()
	if s["Synced"] != true || s["Fetching"] != false || s["Delay"] != int64(3100) || len(s["Lines"].([]data)) != 2 {
		t.Fatal("wrong captions or timing")
	}
	d.handleStream(Action{Op: "transport", Key: "\\"})
	if d.snapshot()["Delay"] != int64(0) {
		t.Fatal("reset ignored")
	}
	d.live = &broadcast{item: studio.Item{Kind: "iheart", Live: true}}
	d.handleStream(streamLyrics{source: b, result: lyrics.Parse("[00:03]Stale")})
	if d.snapshot()["Synced"] != false {
		t.Fatal("captions leaked to live station")
	}
	d.live = nil
	if d.a.lyrics.TrackID != "plex:1" || d.snapshot()["Lines"].([]data)[0]["Text"] != "Parked" {
		t.Fatal("parked captions lost")
	}
}

func TestDesktopPlexEditSeekByAndShuffle(t *testing.T) {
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

	a := queueFixture(t)
	client, err := plex.New(plex.Profile{Server: srv.URL, Token: "tok", Library: plex.Library{Key: "2", Title: "Music"}})
	if err != nil {
		t.Fatal(err)
	}
	a.plex.client = client
	a.plex.profile.Library = plex.Library{Key: "2", Title: "Music"}
	a.plex.all[0].Artists = []model.Artist{{ID: "12", Name: "Orig Artist"}}
	a.plex.all[0].Album = &model.AlbumRef{ID: "88", Name: "Orig Album"}
	a.plex.all[0].Duration = 180 * time.Second
	a.plex.filter()
	a.queuePlex = client

	d := Desktop{a: a, Covers: newCovers(), emit: func(string, any) {}}
	d.a.desktop = true

	// Shuffle play entire Plex view via row Z action.
	d.Update(Action{Op: "row", Key: "Z", Index: 0})
	if !d.a.queue.Shuffle || d.a.queue.Len() != 3 {
		t.Fatalf("desktop row Z shuffle failed: shuffle=%v len=%d", d.a.queue.Shuffle, d.a.queue.Len())
	}
	if d.snapshot()["Shuffle"] != true {
		t.Fatal("snapshot did not expose Shuffle=true")
	}

	// Toggle shuffle off via transport s.
	d.Update(Action{Op: "transport", Key: "s"})
	if d.a.queue.Shuffle || d.snapshot()["Shuffle"] != false {
		t.Fatal("transport s did not toggle Shuffle off")
	}

	// Relative seekBy forward & backward.
	d.a.stageSong(0, 30000)
	d.a.playback.Track.Duration = 180 * time.Second
	d.Update(Action{Op: "seekBy", Value: 15000})
	if d.a.playback.Position != 45*time.Second {
		t.Fatalf("seekBy +15s = %v, want 45s", d.a.playback.Position)
	}
	d.Update(Action{Op: "seekBy", Value: -10000})
	if d.a.playback.Position != 35*time.Second {
		t.Fatalf("seekBy -10s = %v, want 35s", d.a.playback.Position)
	}

	// Edit Plex track via desktop plexEdit action.
	_, cmd := d.Update(Action{
		Op:   "plexEdit",
		Text: `{"ID":"plex:1","Title":"Renamed Track","Artist":"Fixed Artist","Album":"Renamed Album","Year":"2022","TrackNum":"3"}`,
	})
	if cmd == nil {
		t.Fatal("plexEdit returned nil cmd")
	}
	d.Update(cmd())
	if len(puts) != 2 {
		t.Fatalf("expected 2 Plex PUTs, got %d: %v", len(puts), puts)
	}
	if d.a.plex.all[0].Name != "Renamed Track" || d.a.plex.all[0].ArtistNames() != "Fixed Artist" || d.a.plex.all[0].Album.Name != "Renamed Album" {
		t.Fatalf("desktop plexEdit did not update track: %+v", d.a.plex.all[0])
	}
}

func TestDesktopPlexCreditAndCover(t *testing.T) {
	a, writes := plexCreditFixture(t)
	a.desktop = true
	d := Desktop{a: a, Covers: newCovers(), emit: func(string, any) {}}
	song := d.snapshot()["Song"].(row)
	if song.MainArtist != "Texas" || song.FeaturedArtist != "Method Man" || song.Artist != "Texas ft. Method Man" {
		t.Fatalf("incorrect fields on open %+v", song)
	}
	plexEnrich = func(_ context.Context, q plex.TrackLookup) (plex.EnrichedMetadata, bool) {
		if q.Artist != "Texas" || q.FeaturedArtist != "Method Man & The RZA" || q.Album != "" {
			t.Fatalf("guest not used in rematch %+v", q)
		}
		return plex.EnrichedMetadata{Album: "The Greatest Hits", Year: 2000, TrackNumber: 16, Source: "MusicBrainz"}, true
	}
	plexFindCover = func(context.Context, string, string, plex.EnrichedMetadata) image.Image {
		return image.NewRGBA(image.Rect(0, 0, 20, 20))
	}
	_, cmd := d.Update(Action{Op: "plexEdit", Text: `{"ID":"plex:1","Source":"song","Title":"Say What You Want","Artist":"Texas","FeaturedArtist":"Method Man & The RZA","Album":"White on Blonde","Year":"1997","TrackNum":"1","Rematch":true}`})
	for i := 0; i < 3; i++ {
		if cmd == nil {
			t.Fatalf("missing desktop command at step %d", i)
		}
		_, cmd = d.Update(cmd())
	}
	if cmd != nil || len(writes) != 2 || (<-writes).Get("originalTitle.value") != "Texas feat. Method Man & The RZA" {
		t.Fatal("wrong desktop edit or unexpected terminal render")
	}
	updated := d.snapshot()["Song"].(row)
	if updated.Artist != "Texas feat. Method Man & The RZA" || updated.Album != "The Greatest Hits" || updated.Art == song.Art ||
		!strings.HasPrefix(updated.Art, "/large/cover/") || strings.Contains(updated.Art, "plex-cover:") {
		t.Fatalf("wrong desktop snapshot %+v", updated)
	}
	w := httptest.NewRecorder()
	d.ServeHTTP(w, httptest.NewRequest(http.MethodGet, updated.Art, nil))
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/jpeg" {
		t.Fatal("desktop did not serve cached cover")
	}
}

func TestDesktopPlexSearchByArtistTitleAlbum(t *testing.T) {
	a := queueFixture(t)
	a.plex.all = []model.Track{
		{ID: "plex:1", Name: "Dancing Queen", PlexPart: "/library/parts/1/a", Artists: []model.Artist{{Name: "ABBA"}}, Album: &model.AlbumRef{Name: "Arrival"}},
		{ID: "plex:2", Name: "Bohemian Rhapsody", PlexPart: "/library/parts/2/a", Artists: []model.Artist{{Name: "Queen"}}, Album: &model.AlbumRef{Name: "A Night at the Opera"}},
		{ID: "plex:3", Name: "Another One Bites the Dust", PlexPart: "/library/parts/3/a", Artists: []model.Artist{{Name: "Queen"}}, Album: &model.AlbumRef{Name: "The Game"}},
	}
	a.plex.filter()
	d := Desktop{a: a, Covers: newCovers(), emit: func(string, any) {}}
	d.a.desktop = true

	// Search by artist "queen" -> 2 matches (excludes ABBA's "Dancing Queen").
	d.Update(Action{Op: "filter", Key: "artist", Text: "queen"})
	snap := d.snapshot()
	rows := snap["Rows"].([]row)
	if snap["FilterField"] != "artist" || snap["Filter"] != "queen" || len(rows) != 2 {
		t.Fatalf("artist filter failed: field=%v filter=%v len=%d", snap["FilterField"], snap["Filter"], len(rows))
	}

	// Switch to title scope -> only "Dancing Queen".
	d.Update(Action{Op: "filterField", Key: "title"})
	snap = d.snapshot()
	rows = snap["Rows"].([]row)
	if snap["FilterField"] != "title" || len(rows) != 1 || rows[0].ID != "plex:1" {
		t.Fatalf("title filter failed: field=%v rows=%+v", snap["FilterField"], rows)
	}

	// Search by album "game" -> only "Another One Bites the Dust".
	d.Update(Action{Op: "filter", Key: "album", Text: "game"})
	snap = d.snapshot()
	rows = snap["Rows"].([]row)
	if snap["FilterField"] != "album" || len(rows) != 1 || rows[0].ID != "plex:3" {
		t.Fatalf("album filter failed: field=%v rows=%+v", snap["FilterField"], rows)
	}

	// Clear resets query and field back to all.
	d.Update(Action{Op: "filter", Key: "clear"})
	snap = d.snapshot()
	rows = snap["Rows"].([]row)
	if snap["FilterField"] != "all" || snap["Filter"] != "" || len(rows) != 3 {
		t.Fatalf("clear filter failed: field=%v filter=%v len=%d", snap["FilterField"], snap["Filter"], len(rows))
	}
}
