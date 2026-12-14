// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI desktop parity tests
// ## Date Created: 2026-12-13
// ## Description: Verify 1:1 musicGUI parity features, layout geometry, themes, visualizer modes, lyrics, EQ, telemetry, automix, studio views, and frame performance.

package tui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamteedoh/musicTUI/internal/audio"
	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/lyrics"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/studio"
	"github.com/iamteedoh/musicTUI/internal/theme"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
)

func TestParityThemePickerPreviewSaveAndCancel(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	app := NewApp(config.Default(), "", "test")
	app.onboard.Active = false
	app.width, app.height = 140, 42
	origTheme := app.config.Theme

	// Open theme picker with Ctrl+T
	m, _ := app.Update(tea.KeyMsg{Type: tea.KeyCtrlT})
	app = m.(App)
	if !app.themePicker.Active {
		t.Fatal("Ctrl+T did not open theme picker")
	}
	// Move down and verify live preview updates theme immediately
	m, _ = app.Update(tea.KeyMsg{Type: tea.KeyDown})
	app = m.(App)
	previewed := app.config.Theme
	if previewed == origTheme {
		t.Fatalf("scrolling theme picker should live-preview a different theme, still %q", previewed)
	}
	// Cancel with Esc restores original theme
	m, _ = app.Update(tea.KeyMsg{Type: tea.KeyEsc})
	app = m.(App)
	if app.themePicker.Active {
		t.Fatal("Esc did not close theme picker")
	}
	if app.config.Theme != origTheme {
		t.Fatalf("Esc should restore theme %q, got %q", origTheme, app.config.Theme)
	}

	// Re-open, select MidnightNeon, and persist on Enter
	m, _ = app.Update(tea.KeyMsg{Type: tea.KeyCtrlT})
	app = m.(App)
	for range len(app.themePicker.Options) {
		if app.themePicker.CurrentKey() == "midnight_neon" {
			break
		}
		m, _ = app.Update(tea.KeyMsg{Type: tea.KeyDown})
		app = m.(App)
	}
	if app.themePicker.CurrentKey() != "midnight_neon" {
		t.Fatal("Midnight Neon theme missing from theme picker options")
	}
	m, _ = app.Update(tea.KeyMsg{Type: tea.KeyEnter})
	app = m.(App)
	if app.themePicker.Active || app.config.Theme != "midnight_neon" || app.theme.Name != "Midnight Neon" {
		t.Fatalf("Enter did not apply Midnight Neon theme: active=%v key=%q name=%q", app.themePicker.Active, app.config.Theme, app.theme.Name)
	}
	saved := config.Load()
	if saved.Theme != "midnight_neon" {
		t.Fatalf("saved theme = %q, want midnight_neon", saved.Theme)
	}
}

func TestParityVisualizerResponseModesIntensityAndThemeSync(t *testing.T) {
	viz := components.NewMiniVisualizer()
	sp := audio.NewSharedSpectrum()
	viz.SetSpectrum(sp)

	// Feed rich vocal + percussion + stereo scope frame
	var data audio.SpectrumData
	for i := range data.Magnitudes {
		data.Magnitudes[i] = 0.25 + 0.5*float32(i%5)/4.0
	}
	data.BeatIntensity = 0.72
	data.Bands = audio.BandEnergy{Bass: 0.8, Mids: 0.65, Highs: 0.55}
	data.Energy = 0.74
	data.Vocal = audio.Vocal{Level: 0.78, Pitch: 340}
	data.Percussion = audio.Percussion{Low: 0.9, Mid: 0.6, High: 0.5}
	data.ScopeSize = 64
	for i := range 64 {
		v := int16(16000)
		if i%2 == 0 {
			v = -16000
		}
		data.Scope[i] = [2]int16{v, -v}
	}
	sp.Write(data)

	th := theme.FromName("midnight")
	pal := th.VisualizerPalette()
	viz.SetThemePalette("midnight", &pal)
	viz.SetVolumeReactive(true)
	viz.SetPlayerVolume(75, true)
	viz.SetOutputVolume(80)
	viz.SetVisualIntensity(150)

	modes := []components.VisualizerResponse{
		components.ResponseBlend,
		components.ResponseFocus,
		components.ResponseRhythm,
		components.ResponseBeats,
		components.ResponseOff,
	}
	for _, mode := range modes {
		viz.SetResponse(string(mode))
		if viz.Response() != mode {
			t.Fatalf("SetResponse(%q) -> %q", mode, viz.Response())
		}
		for range 8 {
			viz.Update(true)
			out := viz.View(th, 80, 14)
			if strings.TrimSpace(ansi.Strip(out)) == "" {
				t.Fatalf("mode %q style %q rendered blank frame", mode, viz.Style())
			}
			viz.NextStyle()
		}
	}

	// Visual intensity 0% should calm visual output cleanly without panicking
	viz.SetVisualIntensity(0)
	viz.Update(true)
	_ = viz.View(th, 60, 10)
}

func TestParityEqualizerInteractiveControlsAndPersistence(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	app := NewApp(config.Default(), "", "test")
	app.onboard.Active = false
	app.width, app.height = 140, 42

	// Open dedicated Equalizer view
	m, _ := app.activateView(model.ViewEqualizer)
	app = m.(App)
	if app.view != model.ViewEqualizer {
		t.Fatalf("view = %v, want ViewEqualizer", app.view)
	}

	// Adjust band 0 up +3 dB with Shift+Up, move right to band 1, down -1 dB, toggle bypass, reset to Flat
	m, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'K'}})
	app = m.(App)
	if app.config.Equalizer[0] != 3 {
		t.Fatalf("band 0 = %d, want 3", app.config.Equalizer[0])
	}
	m, _ = app.Update(tea.KeyMsg{Type: tea.KeyRight})
	app = m.(App)
	m, _ = app.Update(tea.KeyMsg{Type: tea.KeyDown})
	app = m.(App)
	if app.config.Equalizer[1] != -1 {
		t.Fatalf("band 1 = %d, want -1", app.config.Equalizer[1])
	}
	m, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	app = m.(App)
	if !app.config.Bypass {
		t.Fatal("b did not toggle EQ bypass on")
	}
	if got := ansi.Strip(app.eq.View(app.theme, app.config, 80, 16, true)); !strings.Contains(got, "BYPASSED") {
		t.Fatalf("EQ view missing BYPASSED badge:\n%s", got)
	}
	m, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'R'}})
	app = m.(App)
	if app.config.Bypass || app.config.Equalizer != (config.Gains{}) {
		t.Fatalf("R did not reset EQ to Flat: bypass=%v eq=%v", app.config.Bypass, app.config.Equalizer)
	}
}

func TestParityTelemetrySamplingAndView(t *testing.T) {
	tel := components.NewTelemetry()
	tel.SyncPlayback(true, "Midnight City")

	var data audio.SpectrumData
	data.ScopeSize = 32
	for i := range 32 {
		data.Scope[i] = [2]int16{16384, 8192}
	}
	data.Bands = audio.BandEnergy{Bass: 0.7, Mids: 0.5, Highs: 0.4}
	data.Energy = 0.75
	data.BeatIntensity = 0.8
	data.BPM = 118
	tel.Sample(&data)

	out := ansi.Strip(tel.View(theme.MidnightNeon(), 96, 185000))
	for _, want := range []string{"L ", "R ", "BPM 118", "L·M·H", "Energy 75%", "Left 3:05", "Listening"} {
		if !strings.Contains(out, want) {
			t.Fatalf("telemetry missing %q in:\n%s", want, out)
		}
	}
}

func TestParitySidebarSourceVisibilityToggles(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	app := NewApp(config.Default(), "", "test")
	app.width, app.height = 140, 42
	app.view = model.ViewSettings
	app.focus = model.FocusContent

	// Toggle off Radio via config + sidebar hidden sync
	app.config.ToggleSource("radio")
	if !app.config.IsSourceHidden("radio") {
		t.Fatal("radio should be hidden")
	}
	app.sidebar.SetHiddenSources(app.config.HiddenSourceList())
	for _, it := range app.sidebar.Items {
		if it.View == model.ViewRadio {
			t.Fatal("hidden Radio source still present in sidebar items")
		}
	}

	// Show all sources restores Radio
	app.config.ShowAllSources()
	app.sidebar.SetHiddenSources(app.config.HiddenSourceList())
	found := false
	for _, it := range app.sidebar.Items {
		if it.View == model.ViewRadio {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("ShowAllSources did not restore Radio to sidebar")
	}
}

func TestParityLyricsSeekAndCaptionOverlay(t *testing.T) {
	l := components.NewLyrics()
	l.SetLyrics(lyrics.Parse("[00:05.00]First line\n[00:12.00]Second line\n[00:20.00]Third line"), "track-1")
	if !l.Synced {
		t.Fatal("expected synced lyrics")
	}

	// Move cursor down from active line 0 (at 6s) to line 1 (12s)
	l.MoveCursor(1, 6000)
	if ms, ok := l.SelectedLineTimeMs(); !ok || ms != 12000 {
		t.Fatalf("SelectedLineTimeMs = (%d, %v), want (12000, true)", ms, ok)
	}
	if time.Until(l.ManualUntil) <= 0 {
		t.Fatal("MoveCursor should activate 3s manual scroll hold")
	}
	l.ResetManualScroll()
	if !l.ManualUntil.IsZero() {
		t.Fatal("ResetManualScroll did not clear manual scroll hold")
	}

	// CaptionView shows active line + next line for immersive visualizer overlay
	cap := ansi.Strip(l.CaptionView(theme.MidnightNeon(), 60, 12500, 12500))
	if !strings.Contains(cap, "Second line") || !strings.Contains(cap, "Third line") {
		t.Fatalf("CaptionView missing active/next lines:\n%s", cap)
	}
}

func TestParityMuteSeekAndMouseInteractions(t *testing.T) {
	app := queueFixture(t)
	app.width, app.height = 140, 42
	app.playback.Volume = 70
	app.playback.Track = &app.plex.all[0]
	app.playback.Track.Duration = 200 * time.Second
	app.playback.Position = 50 * time.Second
	app.playback.IsPlaying = true
	app.resumePending = true // avoid invoking bridge process

	// Mute & unmute with m
	m, _ := app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'m'}})
	app = m.(App)
	if app.playback.Volume != 0 {
		t.Fatalf("m did not mute volume: %d", app.playback.Volume)
	}
	m, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'m'}})
	app = m.(App)
	if app.playback.Volume != 70 {
		t.Fatalf("second m did not restore volume 70: %d", app.playback.Volume)
	}

	// Seek forward 10s with > and back 10s with <
	m, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'>'}})
	app = m.(App)
	if got := app.playback.Position; got < 59*time.Second || got > 61*time.Second {
		t.Fatalf("> seek position = %v, want ~60s", got)
	}
	m, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'<'}})
	app = m.(App)
	if got := app.playback.Position; got < 49*time.Second || got > 51*time.Second {
		t.Fatalf("< seek position = %v, want ~50s", got)
	}

	// Mouse click on seek bar midpoint (~50% of 200s = ~100s)
	seekRow := app.height - 4 // height >= 28
	m, _ = app.Update(tea.MouseMsg{X: app.width / 2, Y: seekRow, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	app = m.(App)
	if got := app.playback.Position; got < 95*time.Second || got > 105*time.Second {
		t.Fatalf("mouse click on seek bar midpoint -> %v, want ~100s", got)
	}

	// Mouse click on Right Panel Lyrics tab switches rightTab to 1
	rightX, rightW := app.rightPanelBounds()
	tabRow := app.rightPanelTabRow(rightW)
	if tabRow < 0 {
		t.Fatalf("expected valid tabRow at 140x42, got %d", tabRow)
	}
	m, _ = app.Update(tea.MouseMsg{X: rightX + rightW*3/4, Y: tabRow, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	app = m.(App)
	if app.rightTab != 1 {
		t.Fatalf("clicking Lyrics tab did not switch rightTab to 1, got %d", app.rightTab)
	}
}

func TestParityStudioViewsAndMixRenderWithinBounds(t *testing.T) {
	app := queueFixture(t)
	app.playback.Track = &app.plex.all[0]
	app.playback.IsPlaying = true
	app.config.ShowEQ = true
	app.lyrics.SetLyrics(lyrics.Parse("[00:01]Hello world\n[00:05]Second line"), app.plex.all[0].ID)

	// Populate sample studio items and podcast episode notes
	app.studio.rows = []studio.Item{
		{ID: "ep1", Kind: "podcast", Title: "Deep Systems Episode", Detail: "Tech Show", MS: 1800000, Published: "2026-12-10", About: "<p>Welcome to <b>musicTUI</b>! Check https://example.com for notes.</p>", Saved: true},
	}

	views := []model.View{
		model.ViewHome,
		model.ViewQueue,
		model.ViewLyrics,
		model.ViewMix,
		model.ViewEqualizer,
		model.ViewRadio,
		model.ViewPodcasts,
		model.ViewYouTube,
		model.ViewSoundCloud,
		model.ViewIHeart,
		model.ViewPandora,
		model.ViewTidal,
		model.ViewSettings,
		model.ViewHelp,
	}
	sizes := [][2]int{{42, 14}, {80, 24}, {112, 36}, {160, 48}}
	for _, sz := range sizes {
		app.width, app.height = sz[0], sz[1]
		for _, v := range views {
			app.view = v
			app.focus = model.FocusContent
			app.sidebar.SelectView(v)
			out := app.View()
			lines := strings.Split(out, "\n")
			if len(lines) != sz[1] {
				t.Fatalf("view=%v size=%dx%d rendered %d rows, want %d", v, sz[0], sz[1], len(lines), sz[1])
			}
			for rowIdx, line := range lines {
				if w := lipgloss.Width(line); w > sz[0] {
					t.Fatalf("view=%v size=%dx%d row %d overflowed width: %d > %d", v, sz[0], sz[1], rowIdx, w, sz[0])
				}
			}
		}
	}

	// Verify YouTube Import Guide overlay & Podcast Episode Notes view render cleanly
	app.width, app.height = 140, 42
	app.view = model.ViewYouTube
	app.studio.ytGuide.active = true
	for mode := range 3 {
		app.studio.ytGuide.mode = mode
		out := ansi.Strip(app.View())
		if !strings.Contains(out, "YouTube Music") {
			t.Fatalf("YouTube Import Guide mode %d missing header", mode)
		}
	}
	app.studio.ytGuide.active = false

	app.view = model.ViewPodcasts
	ep := app.studio.rows[0]
	app.studio.episodeView = &ep
	out := ansi.Strip(app.View())
	if !strings.Contains(out, "Deep Systems Episode") || !strings.Contains(out, "Welcome to musicTUI") {
		t.Fatalf("Podcast formatted episode notes view missing content:\n%s", out)
	}
}

func TestParityStreamQueueAndDropoutBehavior(t *testing.T) {
	tracks := []studio.Selection{
		{Item: studio.Item{ID: "yt1", Kind: "youtube", Title: "Song One", Detail: "Artist A", MS: 180000}},
		{Item: studio.Item{ID: "yt2", Kind: "youtube", Title: "Song Two", Detail: "Artist B", MS: 210000}},
		{Item: studio.Item{ID: "yt3", Kind: "youtube", Title: "Song Three", Detail: "Artist C", MS: 240000}},
	}
	list := tuiStreamList{tracks: tracks, at: 0}
	if next, ok := list.next(1, true); !ok || next != 1 {
		t.Fatalf("next(1, true) = (%d, %v), want (1, true)", next, ok)
	}
	list.repeat = model.RepeatTrack
	if next, ok := list.next(1, true); !ok || next != 0 {
		t.Fatalf("RepeatTrack auto next = (%d, %v), want (0, true)", next, ok)
	}
	if next, ok := list.next(1, false); !ok || next != 1 {
		t.Fatalf("RepeatTrack manual next = (%d, %v), want (1, true)", next, ok)
	}
	list.repeat = model.RepeatContext
	list.at = 2
	if next, ok := list.next(1, true); !ok || next != 0 {
		t.Fatalf("RepeatContext wrap = (%d, %v), want (0, true)", next, ok)
	}
}

func TestParityLyricDisplayLeadMatchesGUI(t *testing.T) {
	// Verify activeLyricTimes applies live interpolation + 240ms displayLead while playing (matching musicGUI)
	app := NewApp(config.Default(), "", "test")
	app.studio.live = &tuiBroadcast{
		item:     studio.Item{ID: "yt1", Kind: "youtube", Title: "Song", MS: 180000, Art: "/media-art/sample"},
		position: 10000,
		posAt:    time.Now().Add(-100 * time.Millisecond),
		playing:  true,
	}
	if ft := app.featuredTrack(); ft == nil || ft.Album == nil || ft.Album.ImageURL != "/media-art/sample" {
		t.Fatalf("featuredTrack missing stream Art URL: %+v", ft)
	}
	posMs, motionMs := app.activeLyricTimes()
	if posMs < 10300 || posMs > 10500 || motionMs != posMs {
		t.Fatalf("playing stream activeLyricTimes = (%d, %d), want ~10340 (10000 + ~100ms live + 240ms displayLead)", posMs, motionMs)
	}
	app.studio.live.playing = false
	posMs, _ = app.activeLyricTimes()
	if posMs != 10000 {
		t.Fatalf("paused stream activeLyricTimes = %d, want exact 10000", posMs)
	}

	// Same displayLead + live interpolation for local Plex/Spotify playback
	app.studio.live = nil
	app.playback.Track = &model.Track{ID: "t1", Name: "Local", Duration: 3 * time.Minute}
	app.playback.Position = 20 * time.Second
	app.positionAt = time.Now().Add(-80 * time.Millisecond)
	app.playback.IsPlaying = true
	posMs, motionMs = app.activeLyricTimes()
	if posMs < 20280 || posMs > 20460 || motionMs != posMs {
		t.Fatalf("playing local activeLyricTimes = (%d, %d), want ~20320", posMs, motionMs)
	}
	app.playback.IsPlaying = false
	posMs, _ = app.activeLyricTimes()
	if posMs != 20000 {
		t.Fatalf("paused local activeLyricTimes = %d, want exact 20000", posMs)
	}
}

func TestParitySpatialNavigationGridAndSceneKeys(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	app := queueFixture(t)
	app.width, app.height = 140, 40
	app.view = model.ViewHome
	app.sidebar.SelectView(model.ViewHome)
	app.focus = model.FocusSidebar
	app.playback.Track = &app.plex.all[0]
	app.playback.IsPlaying = true

	// Sidebar focus shows active ▸ MENU hairline header and SIDEBAR badge (borderless gutters)
	sideFrame := ansi.Strip(app.View())
	if !strings.Contains(sideFrame, "▸ MENU") || !strings.Contains(sideFrame, "SIDEBAR") {
		t.Fatalf("sidebar focus rail/badge missing:\n%s", sideFrame)
	}

	// Pressing Right from wide vertical sidebar enters Center (Now Playing)
	m, _ := app.Update(tea.KeyMsg{Type: tea.KeyRight})
	app = m.(App)
	if app.focus != model.FocusContent || app.view != model.ViewHome {
		t.Fatalf("→ from wide sidebar should enter FocusContent(ViewHome), got focus=%v view=%v", app.focus, app.view)
	}
	centerFrame := ansi.Strip(app.View())
	if !strings.Contains(centerFrame, "▸ NOW PLAYING") || !strings.Contains(centerFrame, "b/B") {
		t.Fatalf("center focus rail or scene hint missing:\n%s", centerFrame)
	}

	// Pressing F toggles Focus layout (hiding sidebar) and ← restores it cleanly
	m, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'F'}})
	app = m.(App)
	if !app.config.HideSidebar {
		t.Fatal("F did not enable Focus layout (HideSidebar)")
	}
	focusFrame := ansi.Strip(app.View())
	if strings.Contains(focusFrame, "MENU ──") {
		t.Fatalf("MENU header should be hidden in Focus layout:\n%s", focusFrame)
	}
	m, _ = app.Update(tea.KeyMsg{Type: tea.KeyLeft})
	app = m.(App)
	if app.config.HideSidebar || app.focus != model.FocusSidebar {
		t.Fatalf("← in Focus layout should restore and focus sidebar, got hide=%v focus=%v", app.config.HideSidebar, app.focus)
	}
	m, _ = app.Update(tea.KeyMsg{Type: tea.KeyRight})
	app = m.(App)

	// Pressing b on Now Playing cycles visualizer scene immediately
	beforeScene := app.viz.Style()
	m, _ = app.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'b'}})
	app = m.(App)
	if app.viz.Style() == beforeScene {
		t.Fatalf("b on Now Playing did not cycle visualizer scene (still %q)", beforeScene)
	}

	// Pressing Right enters Queue (FocusRight), Left returns to Center, Left returns to Sidebar
	m, _ = app.Update(tea.KeyMsg{Type: tea.KeyRight})
	app = m.(App)
	if app.focus != model.FocusRight {
		t.Fatalf("→ from center should enter FocusRight, got %v", app.focus)
	}
	m, _ = app.Update(tea.KeyMsg{Type: tea.KeyLeft})
	app = m.(App)
	if app.focus != model.FocusContent {
		t.Fatalf("← from right should return to FocusContent, got %v", app.focus)
	}
	m, _ = app.Update(tea.KeyMsg{Type: tea.KeyLeft})
	app = m.(App)
	if app.focus != model.FocusSidebar {
		t.Fatalf("← from center should return to FocusSidebar, got %v", app.focus)
	}
}

func TestParityCodeRabbitRegressions(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	app := queueFixture(t)
	app.width, app.height = 140, 42

	// 1. Clamping queueCursor on stopBroadcast and handleRightKey prevents panic when saved queue is shorter than stream queue
	app.queue.SetQueue([]model.Track{app.plex.all[0]}, 0)
	app.studio.live = &tuiBroadcast{
		item: studio.Item{ID: "s1", Kind: "youtube", Title: "One", MS: 120000},
		list: tuiStreamList{tracks: []studio.Selection{
			{Item: studio.Item{ID: "s1", Kind: "youtube", Title: "One", MS: 120000}},
			{Item: studio.Item{ID: "s2", Kind: "youtube", Title: "Two", MS: 120000}},
			{Item: studio.Item{ID: "s3", Kind: "youtube", Title: "Three", MS: 120000}},
		}, at: 0},
	}
	app.focus = model.FocusRight
	app.queueCursor = 2
	m, _ := app.handleRightKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	app = m.(App)
	if app.queueCursor != 0 {
		t.Fatalf("stopBroadcast did not clamp queueCursor: got %d, want 0", app.queueCursor)
	}
	// Even if cursor is forced out of range, handleRightKey clamps without panicking
	app.queueCursor = 99
	m, _ = app.handleRightKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'d'}})
	app = m.(App)

	// 2. Automix confirmation resets when queue changes or leaving view
	app.mix.confirmed = true
	app.queueChanged()
	if app.mix.confirmed {
		t.Fatal("queueChanged did not clear mix.confirmed")
	}
	app.mix.confirmed = true
	m, _ = app.activateView(model.ViewHome)
	app = m.(App)
	if app.mix.confirmed {
		t.Fatal("leaving Mix view did not clear mix.confirmed")
	}

	// 3. Automix pending request settles and releases loading flag even after Plex library changes
	app.mix.loading = true
	app.mix.pendingClient = app.plex.client
	app.mix.pendingGen = app.plex.generation
	oldClient, oldGen := app.plex.client, app.plex.generation
	app.plex.generation++ // library changed while index was in flight
	app.mix.settle(mixIndex{client: oldClient, generation: oldGen}, app.plex)
	if app.mix.loading {
		t.Fatal("stale mixIndex did not release mix.loading")
	}

	// 4. Esc from YouTube results invalidates pending autoplay lookup
	app.view = model.ViewYouTube
	app.focus = model.FocusContent
	app.studio.ytShowingRes = true
	app.studio.loading = true
	pendingSerial := app.studio.serial
	m, _ = app.handleStudioKey(tea.KeyMsg{Type: tea.KeyEsc})
	app = m.(App)
	if app.studio.serial == pendingSerial || app.studio.loading {
		t.Fatal("Esc from YouTube results did not invalidate pending request")
	}
	// Late autoplay result with old serial is ignored
	m, _ = app.handleStudioResult(tuiStudioResultMsg{
		serial: pendingSerial,
		view:   model.ViewYouTube,
		auto:   true,
		result: studio.Result{Rows: []studio.Item{{ID: "late", Kind: "youtube", Title: "Late"}}},
	})
	app = m.(App)
	if app.view != model.ViewYouTube {
		t.Fatalf("stale autoplay hijacked view: %v", app.view)
	}

	// 5. Podcast action completing while on Radio does not replace Radio rows
	app.view = model.ViewRadio
	app.studio.rows = []studio.Item{{ID: "rad1", Kind: "radio", Title: "Jazz FM"}}
	radioSerial := app.studio.serial
	m, cmd := app.handleStudioActionResult(tuiStudioActionMsg{op: "follow", id: "show1"})
	app = m.(App)
	if cmd != nil || app.studio.serial != radioSerial || len(app.studio.rows) != 1 || app.studio.rows[0].ID != "rad1" {
		t.Fatal("podcast follow action while on Radio clobbered Radio state")
	}

	// 6. Dismissed YT import completion does not overwrite a newer open import guide
	app.studio.ytGuideSeq = 5
	app.studio.ytGuide = ytImportGuide{active: true, reqID: 5, input: "new-url"}
	m, _ = app.handleYTImportDone(tuiYTImportDoneMsg{
		reqID:  4, // stale request from dismissed guide
		saved:  studio.Item{ID: "old-pl", Title: "Old Playlist"},
		result: studio.Result{Rows: []studio.Item{{ID: "old-pl", Title: "Old Playlist"}}},
	})
	app = m.(App)
	if app.studio.ytGuide.saved != nil || app.studio.ytGuide.input != "new-url" {
		t.Fatal("stale YT import completion overwrote newer import guide")
	}
	if len(app.studio.ytPins) != 1 || app.studio.ytPins[0].ID != "old-pl" {
		t.Fatal("dismissed YT import should still refresh the shelf")
	}
}

func BenchmarkMiniVizFrameAllScenes(b *testing.B) {
	viz := components.NewMiniVisualizer()
	sp := audio.NewSharedSpectrum()
	viz.SetSpectrum(sp)
	var data audio.SpectrumData
	for i := range data.Magnitudes {
		data.Magnitudes[i] = 0.35 + 0.45*float32(i%7)/6.0
	}
	data.BeatIntensity = 0.68
	data.Bands = audio.BandEnergy{Bass: 0.72, Mids: 0.61, Highs: 0.49}
	data.Energy = 0.70
	data.Vocal = audio.Vocal{Level: 0.75, Pitch: 290}
	data.Percussion = audio.Percussion{Low: 0.85, Mid: 0.55, High: 0.4}
	data.ScopeSize = 64
	for i := range 64 {
		data.Scope[i] = [2]int16{14000, -14000}
	}
	sp.Write(data)
	th := theme.MidnightNeon()
	pal := th.VisualizerPalette()
	viz.SetThemePalette("midnight", &pal)
	viz.SetResponse(string(components.ResponseBlend))

	b.ReportAllocs()
	b.ResetTimer()
	for i := range b.N {
		viz.Update(true)
		_ = viz.View(th, 90, 22)
		if i%60 == 59 {
			viz.NextStyle()
		}
	}
}

func BenchmarkBrowserView3ColumnFrame(b *testing.B) {
	app := NewApp(config.Default(), "", "bench")
	app.width, app.height = 160, 48
	app.theme = theme.MidnightNeon()
	app.syncVizTheme()
	app.config.ShowEQ = true
	sp := audio.NewSharedSpectrum()
	app.viz.SetSpectrum(sp)
	var data audio.SpectrumData
	for i := range data.Magnitudes {
		data.Magnitudes[i] = 0.4
	}
	data.Bands = audio.BandEnergy{Bass: 0.65, Mids: 0.55, Highs: 0.45}
	data.Energy = 0.62
	data.Vocal = audio.Vocal{Level: 0.7, Pitch: 260}
	data.Percussion = audio.Percussion{Low: 0.8, Mid: 0.4, High: 0.3}
	data.ScopeSize = 64
	data.BPM = 124
	sp.Write(data)
	app.telemetry.SyncPlayback(true, "Benchmark Track")
	app.telemetry.Sample(&data)
	app.playback.Track = &model.Track{
		ID:       "bench-1",
		Name:     "Midnight Horizon",
		Duration: 215 * time.Second,
		Artists:  []model.Artist{{Name: "Teedoh Labs"}},
		Album:    &model.AlbumRef{Name: "Neon Sessions"},
	}
	app.playback.IsPlaying = true
	app.playback.Position = 42 * time.Second
	app.lyrics.SetLyrics(lyrics.Parse(fmt.Sprintf("[00:40]Line one glow\n[00:45]Line two flow\n[00:50]Line three")), "bench-1")
	app.view = model.ViewHome
	app.rightTab = 1

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		app.viz.Update(true)
		_ = app.View()
	}
}
