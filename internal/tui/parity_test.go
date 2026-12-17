// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI desktop parity tests
// ## Date Created: 2026-12-13
// ## Description: Verify 1:1 musicGUI parity features, layout geometry, themes, visualizer modes, lyrics, EQ, telemetry, automix, studio views, and frame performance.

package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamteedoh/musicTUI/internal/audio"
	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/lyrics"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/mpris"
	"github.com/iamteedoh/musicTUI/internal/studio"
	"github.com/iamteedoh/musicTUI/internal/theme"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
	"github.com/muesli/termenv"
)

func TestParityThemePickerPreviewSaveAndCancel(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	app := NewApp(config.Default(), "", "test")
	app.onboard.Active = false
	app.width, app.height = 140, 42
	origTheme := app.config.Theme

	// Open theme picker with Ctrl+T
	m, _ := app.Update(tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl})
	app = m.(App)
	if !app.themePicker.Active {
		t.Fatal("Ctrl+T did not open theme picker")
	}
	// Move down and verify live preview updates theme immediately
	m, _ = app.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	app = m.(App)
	previewed := app.config.Theme
	if previewed == origTheme {
		t.Fatalf("scrolling theme picker should live-preview a different theme, still %q", previewed)
	}
	// Cancel with Esc restores original theme
	m, _ = app.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	app = m.(App)
	if app.themePicker.Active {
		t.Fatal("Esc did not close theme picker")
	}
	if app.config.Theme != origTheme {
		t.Fatalf("Esc should restore theme %q, got %q", origTheme, app.config.Theme)
	}

	// Re-open, select MidnightNeon, and persist on Enter
	m, _ = app.Update(tea.KeyPressMsg{Code: 't', Mod: tea.ModCtrl})
	app = m.(App)
	for range len(app.themePicker.Options) {
		if app.themePicker.CurrentKey() == "midnight_neon" {
			break
		}
		m, _ = app.Update(tea.KeyPressMsg{Code: tea.KeyDown})
		app = m.(App)
	}
	if app.themePicker.CurrentKey() != "midnight_neon" {
		t.Fatal("Midnight Neon theme missing from theme picker options")
	}
	m, _ = app.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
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
	m, _ = app.Update(tea.KeyPressMsg{Text: "K"})
	app = m.(App)
	if app.config.Equalizer[0] != 3 {
		t.Fatalf("band 0 = %d, want 3", app.config.Equalizer[0])
	}
	m, _ = app.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	app = m.(App)
	m, _ = app.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	app = m.(App)
	if app.config.Equalizer[1] != -1 {
		t.Fatalf("band 1 = %d, want -1", app.config.Equalizer[1])
	}
	m, _ = app.Update(tea.KeyPressMsg{Text: "b"})
	app = m.(App)
	if !app.config.Bypass {
		t.Fatal("b did not toggle EQ bypass on")
	}
	if got := ansi.Strip(app.eq.View(app.theme, app.config, 80, 16, true)); !strings.Contains(got, "BYPASSED") {
		t.Fatalf("EQ view missing BYPASSED badge:\n%s", got)
	}
	m, _ = app.Update(tea.KeyPressMsg{Text: "R"})
	app = m.(App)
	if app.config.Bypass || app.config.Equalizer != (config.Gains{}) {
		t.Fatalf("R did not reset EQ to Flat: bypass=%v eq=%v", app.config.Bypass, app.config.Equalizer)
	}
}

func TestEQPresetKeysAndRenderedLevels(t *testing.T) {
	for _, inline := range []bool{false, true} {
		a := queueFixture(t)
		if inline {
			a.navigate(model.ViewHome)
			a.playback.Track = &a.plex.all[0]
		}
		pressControls(&a, "E", "b")
		if a.eqFocused != inline || !a.config.Bypass {
			t.Fatalf("inline=%t: EQ did not take focus", inline)
		}
		for i := range config.Presets {
			pressControls(&a, "p")
			want := config.Presets[(i+1)%len(config.Presets)]
			if a.config.Bypass || a.config.ActiveEQ() != want.Gains || config.Load().ActiveEQ() != want.Gains {
				t.Fatalf("inline=%t: %s active=%v, want %v", inline, want.Name, a.config.ActiveEQ(), want.Gains)
			}
			// At 75 cols there is a 5-cell scale and ten 7-cell faders.
			// Read the actual glyphs, independently of the renderer's math.
			for _, h := range []int{6, 9, 18} {
				rows := strings.Split(ansi.Strip(a.equalizerView(75, h, true)), "\n")
				if len(rows) != h || !strings.Contains(rows[0], want.Name) {
					t.Fatalf("%s missing in %v", want.Name, rows)
				}
				db := strings.Fields(rows[1])
				if len(db) != 11 || db[0] != "dB" {
					t.Fatalf("missing level readout: %s", rows[1])
				}
				for band, gain := range want.Gains {
					label := fmt.Sprintf("%+d", gain)
					if gain == 0 {
						label = "0"
					}
					filled := 0
					for _, row := range rows[2 : h-1] {
						glyph := []rune(row)[8+band*7]
						filled += slices.Index([]rune("│▁▂▃▄▅▆▇█"), glyph)
					}
					if db[band+1] != label || filled*24 != (gain+12)*(h-3)*8 {
						t.Fatalf("%s band %d: readout %s, height %d/8 cells at h=%d, want %s dB", want.Name, band, db[band+1], filled, h, label)
					}
				}
			}
		}
		for i := len(config.Presets) - 1; i >= 0; i-- {
			pressControls(&a, "P")
			if a.config.ActiveEQ() != config.Presets[i].Gains || a.view == model.ViewPlex {
				t.Fatalf("inline=%t: P did not select %s", inline, config.Presets[i].Name)
			}
		}
	}
}

func TestVisibleEQShortcutsWithoutFaderFocus(t *testing.T) {
	for _, view := range []model.View{model.ViewHome, model.ViewEqualizer} {
		a := queueFixture(t)
		a.width, a.height = 164, 43
		a.navigate(view)
		a.config.ShowEQ = true // Restored from a previous launch.
		a.queue.SetQueue(a.plex.all, 1)
		a.stageSong(1, 12000)
		scene := a.viz.Style()
		for _, focus := range []model.FocusMode{model.FocusContent, model.FocusSidebar} {
			a.focus = focus
			pressControls(&a, "p")
			if a.config.Equalizer.Name() != "Bass Boost" || a.queue.Index != 1 {
				t.Fatal("p skipped a track instead of changing the displayed preset")
			}
			pressControls(&a, "P")
			if a.view != view || a.config.Equalizer.Name() != "Flat" {
				t.Fatal("P left the EQ or failed to select the previous preset")
			}
			pressControls(&a, "p", "b")
			if !a.config.Bypass || a.viz.Style() != scene {
				t.Fatal("b did not bypass the visible EQ")
			}
			pressControls(&a, "R")
			if a.config.Bypass || config.Load().Equalizer.Name() != "Flat" {
				t.Fatal("R did not reset and save Flat")
			}
		}
		a.focus = model.FocusContent
		pressControls(&a, "v", "b")
		if !a.immersive || a.config.Bypass || a.viz.Style() != "Mariposa" {
			t.Fatal("hidden EQ stole the fullscreen b shortcut")
		}
	}
}

func TestInlineEQFocusAndFooter(t *testing.T) {
	a := queueFixture(t)
	a.navigate(model.ViewHome)
	a.width, a.height = 140, 42
	a.playback.Track = &a.plex.all[0]
	pressControls(&a, "E")
	m, _ := a.Update(tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	a = m.(App)
	pressControls(&a, "down", "p")
	if a.eqFocused || a.focus != model.FocusSidebar || a.config.Equalizer.Name() != "Bass Boost" {
		t.Fatal("only the shortcut letters should remain active after leaving the faders")
	}
	pressControls(&a, "tab")
	lines := strings.Split(ansi.Strip(a.View().Content), "\n")
	footer := lines[len(lines)-1]
	i := strings.Index(footer, "b bypass")
	if i < 0 {
		t.Fatalf("missing footer shortcut: %s", footer)
	}
	m, _ = a.Update(tea.MouseClickMsg{X: lipgloss.Width(footer[:i]), Y: a.height - 1, Button: tea.MouseLeft})
	a = m.(App)
	if !a.config.Bypass {
		t.Fatal("footer click did not bypass the EQ")
	}
	pressControls(&a, "E", "E", "esc", "R")
	if a.eqFocused || !a.config.ShowEQ || a.config.Bypass || a.config.Equalizer.Name() != "Flat" {
		t.Fatal("Esc should release the arrow keys and leave R active while the panel is visible")
	}
}

func TestMediaKeysBypassEQAndTextInput(t *testing.T) {
	a := queueFixture(t)
	a.navigate(model.ViewHome)
	a.queue.SetQueue(a.plex.all, 1)
	a.stageSong(1, 12000)
	a.config.ShowEQ, a.eqFocused = true, true
	curve := config.Presets[1].Gains
	a.config.Equalizer = curve
	press := func(key rune, repeat bool) {
		m, _ := a.Update(tea.KeyPressMsg{Code: key, IsRepeat: repeat})
		a = m.(App)
	}
	press(tea.KeyMediaPrev, false)
	press(tea.KeyMediaNext, true)
	if a.queue.Index != 0 || a.config.Equalizer != curve || !a.eqFocused {
		t.Fatal("Previous, or a held Next, changed the EQ or skipped the wrong track")
	}
	press(tea.KeyMediaNext, false)
	press(tea.KeyMediaNext, false)
	if a.queue.Index != 2 {
		t.Fatal("two separate Next presses should advance twice")
	}

	a.navigate(model.ViewPlex)
	a.plex.filtering, a.plex.query = true, "song"
	a.stageSong(2, 12000)
	a.playback.Volume = 55
	press(tea.KeyMediaRewind, false)
	press(tea.KeyRaiseVol, true)
	if a.playback.Position != 2*time.Second || a.playback.Volume != 60 {
		t.Fatal("rewind or volume did not reach playback in a text field")
	}
	press(tea.KeyMediaFastForward, true)
	press(tea.KeyLowerVol, false)
	press(tea.KeyMute, false)
	press(tea.KeyMute, true)
	if a.playback.Position != 12*time.Second || a.playback.Volume != 0 || a.plex.query != "song" {
		t.Fatal("media keys changed the filter or repeated the mute toggle")
	}
	press(tea.KeyMute, false)
	a.playback.IsPlaying, a.resumePending = true, false
	if got := a.mediaState(); got.Status != "Playing" || got.CanNext || !got.CanPrevious || got.PositionUS != 12000000 {
		t.Fatalf("unexpected desktop status %+v", got)
	}
	press(tea.KeyMediaStop, false)
	if got := a.mediaState(); got.Status != "Stopped" || got.PositionUS != 0 || !got.CanPlay || a.queue.Index != 2 ||
		!a.resumePending || a.playback.Volume != 55 || got.Track.ID != a.queue.Current().ID {
		t.Fatalf("Stop should leave the same song ready to play from zero, got %+v", got)
	}
}

func TestMediaDeliveryAndDedicatedPlayPause(t *testing.T) {
	for _, directFirst := range []bool{false, true} {
		a := queueFixture(t)
		a.queue.SetQueue(a.plex.all, 0)
		for _, direct := range []bool{directFirst, !directFirst} {
			var msg tea.Msg = mprisCommandMsg{Command: mpris.Command{Cmd: mpris.CmdNext}}
			if direct {
				msg = tea.KeyPressMsg{Code: tea.KeyMediaNext}
			}
			m, _ := a.Update(msg)
			a = m.(App)
		}
		if a.queue.Index != 1 {
			t.Fatalf("one key delivered via two paths advanced to %d", a.queue.Index)
		}
	}
	for _, tc := range []struct {
		key              rune
		playing, loading bool
		want             mpris.MediaCommand
	}{
		{tea.KeyMediaPlay, true, false, ""},
		{tea.KeyMediaPlay, false, true, ""},
		{tea.KeyMediaPlay, false, false, mpris.CmdPlayPause},
		{tea.KeyMediaPause, false, false, ""},
		{tea.KeyMediaPause, true, false, mpris.CmdPlayPause},
		{tea.KeyMediaPlayPause, true, false, mpris.CmdPlayPause},
	} {
		var a App
		cmd := terminalMediaKey(tea.KeyPressMsg{Code: tc.key})
		got, _ := a.mediaButton(directButton(cmd), tc.playing, tc.loading)
		if got != tc.want {
			t.Errorf("key %v playing=%t loading=%t: got %q, want %q", tc.key, tc.playing, tc.loading, got, tc.want)
		}
	}
}

func TestMediaKeysProtectParkedQueue(t *testing.T) {
	a := queueFixture(t)
	a.queue.SetQueue(a.plex.all, 1)
	a.stageSong(1, 12000)
	a.studio.live = &tuiBroadcast{item: studio.Item{Kind: "radio", ID: "radio", Title: "Station", Live: true}, playing: true}
	for _, cmd := range []mpris.MediaCommand{mpris.CmdPrevious, mpris.CmdNext, mpris.CmdPlay, mpris.CmdSeek} {
		m, _ := a.Update(mprisCommandMsg{Command: mpris.Command{Cmd: cmd, Value: 1_000_000}})
		a = m.(App)
		if got := a.mediaState(); got.Track.Title != "Station" || got.CanNext || got.CanPrevious || got.Status != "Playing" {
			t.Fatalf("radio lost its place on %v: %+v", cmd, got)
		}
	}
	m, _ := a.Update(mprisCommandMsg{Command: mpris.Command{Cmd: mpris.CmdStop}})
	a = m.(App)
	if a.isStreaming() || a.queue.Index != 1 || a.mediaState().Status != "Paused" || a.playback.Position != 12*time.Second {
		t.Fatal("stopping a station should restore the paused queue")
	}
}

func TestDesktopSeeksFollowTheCurrentSong(t *testing.T) {
	a := queueFixture(t)
	a.queue.SetQueue(a.plex.all, 1)
	a.stageSong(1, 12000)
	send := func(c mpris.Command) {
		m, _ := a.Update(mprisCommandMsg{Command: c})
		a = m.(App)
	}
	send(mpris.Command{Cmd: mpris.CmdSeek, Value: -20_000_000})
	if a.playback.Position != 0 || !a.resumePending {
		t.Fatal("rewind must clamp without starting a paused song")
	}
	send(mpris.Command{Cmd: mpris.CmdSetPosition, Value: 5_000_000, TrackID: a.queue.Current().ID})
	send(mpris.Command{Cmd: mpris.CmdSeek, Value: 10_000_000})
	send(mpris.Command{Cmd: mpris.CmdSetPosition, Value: 0, TrackID: "previous-song"})
	send(mpris.Command{Cmd: mpris.CmdSetVolume, Value: 46})
	if state := a.mediaState(); state.PositionUS != 15_000_000 || state.Status != "Paused" || state.Volume != 46 {
		t.Fatalf("unexpected state after seek and stale controller event: %+v", state)
	}
	send(mpris.Command{Cmd: mpris.CmdSeek, Value: 60_000_000})
	if a.queue.Index != 2 {
		t.Fatal("seeking past the end did not advance to the next song")
	}
}

func TestClickEQShortcutLabels(t *testing.T) {
	for _, view := range []model.View{model.ViewHome, model.ViewEqualizer} {
		a := queueFixture(t)
		a.navigate(view)
		a.config.ShowEQ = true
		a.playback.Track = &a.plex.all[0]
		click := func(label string, offset int) {
			t.Helper()
			for y, line := range strings.Split(ansi.Strip(a.View().Content), "\n") {
				if i := strings.Index(line, label); i >= 0 && strings.Contains(line, "Equalizer") {
					x := lipgloss.Width(line[:i]) + offset
					m, _ := a.Update(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
					a = m.(App)
					return
				}
			}
			t.Fatalf("missing %q in EQ header", label)
		}
		for _, w := range []int{170, 108} {
			a.width, a.height = w, 42
			a.config.HideSidePanel = w < 112
			click("p/P preset", 0)
			if a.config.Equalizer.Name() != "Bass Boost" {
				t.Fatal("click on p did not advance")
			}
			click("p/P preset", 2)
			if a.config.Equalizer.Name() != "Flat" {
				t.Fatal("click on P did not go back")
			}
			click("b bypass", 5)
			if !a.config.Bypass {
				t.Fatal("click on bypass was ignored")
			}
			click("R flat", 0)
			if a.config.Bypass {
				t.Fatal("click on R did not reset")
			}
		}
	}
}

func TestEQFitAndFocus(t *testing.T) {
	a := queueFixture(t)
	a.navigate(model.ViewHome)
	pressControls(&a, "E")
	if a.view != model.ViewEqualizer || a.eqFocused {
		t.Fatal("no track should open the dedicated EQ")
	}
	a.navigate(model.ViewHome)
	a.playback.Track = &a.plex.all[0]
	a.height = 21
	pressControls(&a, "E")
	if a.view != model.ViewEqualizer {
		t.Fatal("short window captured keys for an invisible EQ")
	}
	a.config.Equalizer = config.Gains{-12, 12, -12, 12, 0, 10, 11, 12, -1, -10}
	a.config.Bypass = true
	a.eq.Selected = 9
	for _, w := range []int{16, 24, 32, 39, 40, 44, 45, 51, 68, 80, 112} {
		for _, h := range []int{3, 5, 6, 7, 9, 14, 21} {
			frame := a.equalizerView(w, h, true)
			if lipgloss.Width(frame) > w || lipgloss.Height(frame) > h || !strings.Contains(ansi.Strip(frame), "-10") {
				t.Fatalf("last gain lost or EQ larger than %dx%d:\n%s", w, h, frame)
			}
		}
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
	m, _ := app.Update(tea.KeyPressMsg{Text: "m"})
	app = m.(App)
	if app.playback.Volume != 0 {
		t.Fatalf("m did not mute volume: %d", app.playback.Volume)
	}
	m, _ = app.Update(tea.KeyPressMsg{Text: "m"})
	app = m.(App)
	if app.playback.Volume != 70 {
		t.Fatalf("second m did not restore volume 70: %d", app.playback.Volume)
	}

	// Seek forward 10s with > and back 10s with <
	m, _ = app.Update(tea.KeyPressMsg{Text: ">"})
	app = m.(App)
	if got := app.playback.Position; got < 59*time.Second || got > 61*time.Second {
		t.Fatalf("> seek position = %v, want ~60s", got)
	}
	m, _ = app.Update(tea.KeyPressMsg{Text: "<"})
	app = m.(App)
	if got := app.playback.Position; got < 49*time.Second || got > 51*time.Second {
		t.Fatalf("< seek position = %v, want ~50s", got)
	}

	// Mouse click on seek bar midpoint (~50% of 200s = ~100s)
	seekRow := app.height - 4 // height >= 28
	m, _ = app.Update(tea.MouseClickMsg{X: app.width / 2, Y: seekRow, Button: tea.MouseLeft})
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
	m, _ = app.Update(tea.MouseClickMsg{X: rightX + rightW*3/4, Y: tabRow, Button: tea.MouseLeft})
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
			out := app.View().Content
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
		out := ansi.Strip(app.View().Content)
		if !strings.Contains(out, "YouTube Music") {
			t.Fatalf("YouTube Import Guide mode %d missing header", mode)
		}
	}
	app.studio.ytGuide.active = false

	app.view = model.ViewPodcasts
	ep := app.studio.rows[0]
	app.studio.episodeView = &ep
	out := ansi.Strip(app.View().Content)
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
	sideFrame := ansi.Strip(app.View().Content)
	if !strings.Contains(sideFrame, "▸ MENU") || !strings.Contains(sideFrame, "SIDEBAR") {
		t.Fatalf("sidebar focus rail/badge missing:\n%s", sideFrame)
	}

	// Pressing Right from wide vertical sidebar enters Center (Now Playing)
	m, _ := app.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	app = m.(App)
	if app.focus != model.FocusContent || app.view != model.ViewHome {
		t.Fatalf("→ from wide sidebar should enter FocusContent(ViewHome), got focus=%v view=%v", app.focus, app.view)
	}
	centerFrame := ansi.Strip(app.View().Content)
	if !strings.Contains(centerFrame, "▸ NOW PLAYING") || !strings.Contains(centerFrame, "b/B") {
		t.Fatalf("center focus rail or scene hint missing:\n%s", centerFrame)
	}

	// Pressing F toggles Focus layout (hiding sidebar) and ← restores it cleanly
	m, _ = app.Update(tea.KeyPressMsg{Text: "F"})
	app = m.(App)
	if !app.config.HideSidebar {
		t.Fatal("F did not enable Focus layout (HideSidebar)")
	}
	focusFrame := ansi.Strip(app.View().Content)
	if strings.Contains(focusFrame, "MENU ──") {
		t.Fatalf("MENU header should be hidden in Focus layout:\n%s", focusFrame)
	}
	m, _ = app.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	app = m.(App)
	if app.config.HideSidebar || app.focus != model.FocusSidebar {
		t.Fatalf("← in Focus layout should restore and focus sidebar, got hide=%v focus=%v", app.config.HideSidebar, app.focus)
	}
	m, _ = app.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	app = m.(App)

	// Pressing b on Now Playing cycles visualizer scene immediately
	beforeScene := app.viz.Style()
	m, _ = app.Update(tea.KeyPressMsg{Text: "b"})
	app = m.(App)
	if app.viz.Style() == beforeScene {
		t.Fatalf("b on Now Playing did not cycle visualizer scene (still %q)", beforeScene)
	}

	// Pressing Right enters Queue (FocusRight), Left returns to Center, Left returns to Sidebar
	m, _ = app.Update(tea.KeyPressMsg{Code: tea.KeyRight})
	app = m.(App)
	if app.focus != model.FocusRight {
		t.Fatalf("→ from center should enter FocusRight, got %v", app.focus)
	}
	m, _ = app.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	app = m.(App)
	if app.focus != model.FocusContent {
		t.Fatalf("← from right should return to FocusContent, got %v", app.focus)
	}
	m, _ = app.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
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
	m, _ := app.handleRightKey(tea.KeyPressMsg{Text: "x"})
	app = m.(App)
	if app.queueCursor != 0 {
		t.Fatalf("stopBroadcast did not clamp queueCursor: got %d, want 0", app.queueCursor)
	}
	// Even if cursor is forced out of range, handleRightKey clamps without panicking
	app.queueCursor = 99
	m, _ = app.handleRightKey(tea.KeyPressMsg{Text: "d"})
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
	m, _ = app.handleStudioKey(tea.KeyPressMsg{Code: tea.KeyEsc})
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
	app.onboard.Active = false // Benchmark playback even on clean machines.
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
		_ = app.View().Content
	}
}

func TestTerminalInputAndWelcome(t *testing.T) {
	app := NewApp(config.Default(), "", "test")
	app.onboard.Start()
	for _, size := range [][2]int{{42, 14}, {54, 20}, {55, 21}, {80, 24}, {112, 34}, {160, 48}} {
		app.width, app.height = size[0], size[1]
		v := app.View()
		if !v.AltScreen || v.MouseMode != tea.MouseModeCellMotion {
			t.Fatal("terminal modes were lost")
		}
		if lipgloss.Height(v.Content) != app.height || lipgloss.Width(v.Content) > app.width || !strings.Contains(ansi.Strip(v.Content), "Explore the player") {
			t.Fatalf("welcome does not fit %v: %q", size, ansi.Strip(v.Content))
		}
	}
	next, _ := app.Update(tea.PasteMsg{Content: "P"})
	app = next.(App)
	if !app.onboard.Active {
		t.Fatal("pasting triggered Plex setup")
	}
	app.onboard.StartAtClientID("")
	next, _ = app.Update(tea.PasteMsg{Content: "ai\x00b\n23"})
	app = next.(App)
	if app.onboard.ClientID() != "aib23" {
		t.Fatal("paste lost characters or retained controls")
	}
	app.onboard.Close()
	app.view = model.ViewHome
	app.focus = model.FocusContent
	next, _ = app.Update(tea.KeyReleaseMsg{Code: 'v'})
	if next.(App).immersive {
		t.Fatal("key release triggered a shortcut")
	}
	if keyName(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}) != " " || keyName(tea.KeyPressMsg{Code: 'v', Mod: tea.ModShift, Text: "V"}) != "V" {
		t.Fatal("space or shifted hotkey mismatch")
	}
}

func TestPlayheadMovesWithinACell(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
	app := NewApp(config.Default(), "", "test")
	app.theme = theme.MidnightNeon()
	pb := model.PlaybackState{Track: &model.Track{Duration: 160 * time.Second}}
	bar := func(ms int) string {
		pb.Position = time.Duration(ms) * time.Millisecond
		return app.playbackBar(pb, 81) // two seconds per cell
	}
	head := lipgloss.NewStyle().Foreground(app.theme.Fg).Render("█")
	if !strings.HasPrefix(bar(-1), head) || !strings.HasSuffix(bar(160001), head) {
		t.Fatal("playhead does not reach both ends")
	}
	for _, tc := range []struct {
		px    int
		steps string
	}{{0, "█▏▎▍▌▋▊▉"}, {7, "█▏▎▍▋▊▉"}, {12, "█▏▎▍▌▋▊▉"}} {
		app.setCellSize(tc.px, 17)
		steps := []rune(tc.steps)
		for i, glyph := range steps {
			ms := 80000 + 2000*i/len(steps)
			out := bar(ms)
			want := strings.Repeat("█", 40) + string(glyph)
			if i > 0 {
				want += string(glyph)
			}
			want += strings.Repeat("█", 81-ansi.StringWidth(want))
			if got := ansi.Strip(out); got != want || bar(ms) != out {
				t.Fatalf("cell width %d at %d ms: %q, want %q", tc.px, ms, got, want)
			}
		}
	}
	if bar(80000) != bar(80080) {
		t.Fatal("solid text rail changed color between physical steps")
	}
	for _, profile := range []termenv.Profile{termenv.TrueColor, termenv.ANSI256, termenv.ANSI, termenv.Ascii} {
		lipgloss.SetColorProfile(profile)
		for _, w := range []int{0, 1, 2, 13, 140} {
			for _, tick := range []int{-10, 0, 50, 117, 129, w * components.PlayheadSteps} {
				got := components.PlaybackBar(app.theme, w, tick, 7)
				if ansi.StringWidth(got) != w || profile == termenv.Ascii && strings.Contains(got, "\x1b") {
					t.Fatalf("invalid %v bar at %d/%d: %q", profile, tick, w, got)
				}
			}
		}
	}
}

func TestSixelPlayheadMatchesVisibleRow(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
	t.Setenv(config.DirEnvVar, t.TempDir())
	app := NewApp(config.Default(), "", "test")
	app.onboard.Close()
	app.out, _ = tempWriter(t)
	app.theme = theme.MidnightNeon()
	app.artwork.SetStyle(components.StyleSixel)
	app.setCellSize(7, 17)
	app.playback.Track = &model.Track{Name: "Song", Duration: time.Minute}
	for _, size := range [][2]int{{42, 14}, {81, 23}, {114, 28}, {150, 36}} {
		app.width, app.height = size[0], size[1]
		for _, stage := range []bool{false, true} {
			app.immersive = stage
			for _, pos := range []time.Duration{0, 31 * time.Second, time.Minute} {
				app.playback.Position = pos
				screen := ansi.Strip(app.View().Content)
				before, _, ok := strings.Cut(screen, components.SliderBlank)
				if !ok || strings.Count(screen, components.SliderBlank) != 3 {
					t.Fatalf("%v stage=%v: missing or duplicate slider", size, stage)
				}
				row := strings.Count(before, "\n") + 1
				col := ansi.StringWidth(before[strings.LastIndexByte(before, '\n')+1:]) + 1
				want := fmt.Sprintf("\x1b7\x1b[%d;%dH\x1bP", row, col)
				if !strings.HasPrefix(app.out.slider, want) {
					t.Fatalf("%v stage=%v: placement %.18q, want %q", size, stage, app.out.slider, want)
				}
			}
		}
	}
	app.sceneOnly = true
	if strings.Contains(app.View().Content, components.SliderBlank) || app.out.slider != "" {
		t.Fatal("hidden slider left a pending graphic")
	}
}

func TestPlayheadKeepsRailConnected(t *testing.T) {
	old := lipgloss.ColorProfile()
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
	th := theme.MidnightNeon()
	// Two cells isolate the moving thumb. A partial block with just a
	// foreground (even in reverse video) erases the line on the other side.
	for _, profile := range []termenv.Profile{termenv.TrueColor, termenv.ANSI256} {
		lipgloss.SetColorProfile(profile)
		head := profile.Color(string(th.Fg))
		for tick := 0; tick <= components.PlayheadSteps; tick++ {
			bar := components.PlaybackBar(th, 2, tick, 7)
			if strings.Contains(bar, "█") {
				continue
			}
			parts := 0
			for _, span := range strings.Split(bar, "\x1b[0m") {
				if !strings.ContainsAny(span, "▏▎▍▌▋▊▉") {
					continue
				}
				if !strings.Contains(span, "38;") || !strings.Contains(span, "48;") ||
					!strings.Contains(span, head.Sequence(parts == 0)) {
					t.Fatalf("%v at tick %d left a gap in %q", profile, tick, span)
				}
				parts++
			}
			if parts != 2 {
				t.Fatalf("%v at tick %d split into %d cells: %q", profile, tick, parts, bar)
			}
		}
	}
	lipgloss.SetColorProfile(termenv.Ascii)
	if got := components.PlaybackBar(th, 5, 2*components.PlayheadSteps, 7); got != "━━●──" {
		t.Fatalf("monochrome playhead: %q", got)
	}
}

func TestPlayheadSmoothsUnevenAudioReports(t *testing.T) {
	// The decoder advances 43 ms per buffer. Simulate the delivery jitter
	// of the event loop without depending on the test host's scheduler.
	const buffer = 43 * time.Millisecond
	var correction time.Duration
	for _, delay := range []int{55, 30, 60, 25, 43, 47, 39} {
		elapsed := time.Duration(delay) * time.Millisecond
		before := displayAdvance(elapsed, correction)
		correction = playbackCorrection(elapsed, correction, buffer)
		after := buffer + displayAdvance(0, correction)
		if after != before {
			t.Fatalf("report at %v moved the display from %v to %v", elapsed, before, after)
		}
		if displayAdvance(16*time.Millisecond, correction) <= correction {
			t.Fatal("playhead stopped or reversed while correcting the time")
		}
		if displayAdvance(time.Second, correction) != maxPlaybackLead {
			t.Fatal("a stalled decoder retained a timing correction")
		}
	}
	for _, jump := range []time.Duration{-time.Second, 0, time.Second} {
		if playbackCorrection(buffer, correction, jump) != 0 {
			t.Fatalf("unexpected interpolation across %v jump", jump)
		}
	}
}

func TestPlayheadUsesPlaybackClock(t *testing.T) {
	app := NewApp(config.Default(), "", "test")
	app.playback = model.PlaybackState{Track: &model.Track{Duration: time.Minute}, Position: 10 * time.Second}
	app.positionAt = time.Now().Add(-time.Second)
	app.positionCorrection = 15 * time.Millisecond
	if pb := app.activePlayback(); pb.Position != app.playback.Position {
		t.Fatal("paused track advanced")
	}
	app.seekTo(30000)
	if pb := app.activePlayback(); pb.Position != 30*time.Second || app.positionCorrection != 0 ||
		app.playbackBar(pb, 11) != components.PlaybackBar(app.theme, 11, 5*components.PlayheadSteps, app.cellW) {
		t.Fatal("paused seek did not move immediately to the new position")
	}
	app.playback.IsPlaying = true
	app.positionAt = time.Now().Add(-time.Second)
	if p := app.activePlayback().Position; p != 30220*time.Millisecond || app.playback.Position != 30*time.Second {
		t.Fatalf("unexpected drift from a stalled decoder: %v", p)
	}
	app.soloistActive = true
	if p := app.activePlayback().Position; p < 31*time.Second {
		t.Fatalf("froze between remote player updates: %v", p)
	}
	app.playback.Position = 59999 * time.Millisecond
	if p := app.activePlayback().Position; p != time.Minute {
		t.Fatalf("advanced past end: %v", p)
	}
	app.studio.live = &tuiBroadcast{item: studio.Item{MS: 20000}, position: 5000, posAt: app.positionAt, playing: true}
	if pb := app.activePlayback(); pb.Position != 5220*time.Millisecond || pb.Track.Duration != 20*time.Second {
		t.Fatalf("stream did not use its own clock: %+v", pb)
	}
	app.studio.live.playing = false
	if pb := app.activePlayback(); pb.Position != 5*time.Second {
		t.Fatalf("paused stream advanced: %v", pb.Position)
	}
	app.studio.live.item.Live = true
	if s := ansi.Strip(app.playbackBar(app.activePlayback(), 11)); s != strings.Repeat("─", 11) {
		t.Fatalf("live broadcast showed a finite playhead: %q", s)
	}
}

func TestSeekAtVisibleBarEndpoints(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.Ascii)
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
	app := NewApp(config.Default(), "", "test")
	app.onboard.Close()
	app.playback.Track = &model.Track{Name: "Song", Duration: time.Minute}
	app.setCellSize(7, 17)
	click := func(x, y int) {
		m, _ := app.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: y})
		app = m.(App)
	}
	for _, size := range [][2]int{{42, 14}, {80, 24}, {110, 30}, {160, 48}} {
		app.width, app.height = size[0], size[1]
		for _, stage := range []bool{false, true} {
			app.immersive, app.sceneOnly = stage, false
			app.playback.Position = 30 * time.Second
			// Locate the rail in the actual rendered frame, independently
			// of the geometry used for hit testing.
			rows := strings.Split(ansi.Strip(app.View().Content), "\n")
			y := slices.IndexFunc(rows, func(row string) bool {
				return strings.Contains(row, "━━●──")
			})
			if y < 0 {
				t.Fatalf("no visible rail at %v, stage=%v", size, stage)
			}
			x0 := ansi.StringWidth(rows[y][:strings.Index(rows[y], "━━")])
			x1 := ansi.StringWidth(rows[y][:strings.LastIndex(rows[y], "─")])
			click(x0, y)
			if app.playback.Position != 0 {
				t.Fatalf("first column missed at %v stage=%v, (%d,%d) %q", size, stage, x0, y, rows[y])
			}
			if line := strings.Split(ansi.Strip(app.View().Content), "\n")[y]; !strings.Contains(line, "──") {
				t.Fatalf("seek notice replaced the playhead at %v, stage=%v: %q", size, stage, line)
			}
			click(x1, y)
			if got := app.playback.Position; got != time.Minute-time.Millisecond {
				t.Fatalf("last column missed at %v stage=%v, got %v", size, stage, got)
			}
			if stage {
				app.sceneOnly = true
				click(x0, y)
				if app.playback.Position == 0 {
					t.Fatal("hidden playhead accepted a seek")
				}
			}
		}
	}
}

func TestPlaybackFrameCacheAndResize(t *testing.T) {
	app := NewApp(config.Default(), "", "test")
	app.onboard.Close()
	app.artwork.SetStyle(components.StyleKitty)
	app.playback.Track = &model.Track{Name: "光の軌道", Duration: 4 * time.Minute}
	app.config.ShowEQ = true
	app.focus = model.FocusContent
	for _, size := range [][2]int{{42, 14}, {80, 24}, {111, 26}, {112, 32}, {152, 42}, {160, 48}, {80, 24}} {
		app.width, app.height = size[0], size[1]
		for _, resume := range []bool{true, false} {
			app.resumePending = resume
			frame := app.View().Content
			if lipgloss.Height(frame) != app.height || lipgloss.Width(frame) > app.width {
				t.Fatalf("frame overflowed %v resume=%v", size, resume)
			}
			if app.width >= 80 && !strings.ContainsRune(frame, '\U0010EEEE') {
				t.Fatal("missing Kitty placement after resize")
			}
		}
	}
	app.width, app.height = 160, 48
	before := ansi.Strip(app.View().Content)
	app.config.Bypass = true
	app.config.ToggleSource("radio")
	app.sidebar.SetHiddenSources(app.config.HiddenSourceList())
	after := ansi.Strip(app.View().Content)
	if !strings.Contains(before, "◈ Radio") || strings.Contains(after, "◈ Radio") || !strings.Contains(after, "BYPASSED") {
		t.Fatal("stale navigation or EQ after settings changed")
	}
}
