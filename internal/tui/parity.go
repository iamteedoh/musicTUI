// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI desktop parity workspace
// ## Date Created: 2026-12-13
// ## Description: Shared stage, equalizer, theme picker, telemetry, output watcher, seeking, and mouse handlers for 1:1 musicGUI parity.

package tui

import (
	"context"
	"fmt"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamteedoh/musicTUI/internal/audio"
	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/theme"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
)

func (a *App) syncVizTheme() {
	if a.viz == nil {
		return
	}
	if a.config.Theme == "" || a.config.Theme == theme.Auto || a.config.Theme == theme.Terminal {
		a.viz.SetThemePalette(theme.Auto, nil)
		return
	}
	pal := a.theme.VisualizerPalette()
	a.viz.SetThemePalette(a.config.Theme, &pal)
}

func (a *App) syncVizConfig() {
	if a.viz == nil {
		return
	}
	if a.config.VisualizerScene != "" {
		a.viz.SetStyleByName(a.config.VisualizerScene)
		a.sceneChosen = true
	}
	if a.config.VisualizerResponse != "" {
		a.viz.SetResponse(a.config.VisualizerResponse)
	}
	a.viz.SetVolumeReactive(a.config.VolumeReactiveEnabled())
	a.viz.SetVisualIntensity(a.config.VisualIntensityPct())
	a.syncVizVolume()
	a.syncVizTheme()
}

func (a *App) syncVizVolume() {
	if a.viz == nil {
		return
	}
	preMixer := true
	if a.studio != nil && a.studio.live != nil {
		preMixer = true
	} else if a.playback.Track != nil && a.playback.Track.PlexPart == "" {
		// Spotify librespot mixer scales samples before FFT tap.
		preMixer = false
	}
	a.viz.SetPlayerVolume(a.playback.Volume, preMixer)
	if a.studio != nil {
		a.viz.SetOutputVolume(a.studio.outputVol)
	}
}

func (a *App) syncOutputWatchTUI() tea.Cmd {
	if a.desktop || a.studio == nil || runtime.GOOS != "linux" {
		return nil
	}
	playing := a.playback.IsPlaying || (a.studio.live != nil && a.studio.live.playing)
	active := a.config.VolumeReactiveEnabled() && playing
	if active == (a.studio.stopWatch != nil) {
		return nil
	}
	if !active {
		a.studio.stopWatch()
		a.studio.stopWatch = nil
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.studio.stopWatch = cancel
	ch := a.studio.watchEvents
	go watchOutput(ctx, func(percent int) {
		select {
		case ch <- outputVolumeMsg{ctx: ctx, percent: percent}:
		default:
		}
	})
	return listenOutputVolumeCmd(ch)
}

func listenOutputVolumeCmd(ch <-chan outputVolumeMsg) tea.Cmd {
	return func() tea.Msg {
		msg, ok := <-ch
		if !ok {
			return nil
		}
		return msg
	}
}

func (a *App) Close() {
	a.closeSoloist()
	if a.studio != nil {
		a.studio.close()
	}
	if a.engine != nil {
		a.engine.Close()
	}
	if a.mprisServer != nil {
		a.mprisServer.Close()
	}
	if a.plex.cancel != nil {
		a.plex.cancel()
	}
	if a.authWaitCancel != nil {
		a.authWaitCancel()
	}
	if a.importEventsCancel != nil {
		a.importEventsCancel()
	}
}

func (a App) activeSpectrum() *audio.SharedSpectrum {
	if a.studio != nil && a.studio.live != nil && a.studio.live.engine != nil {
		return a.studio.live.engine.Spectrum
	}
	if a.soloistActive && a.soloistPCM != nil {
		return a.soloistPCM.Spectrum
	}
	if a.engine != nil {
		return a.engine.Spectrum
	}
	return nil
}

func (a App) isStreaming() bool {
	return a.studio != nil && a.studio.live != nil
}

func (a App) activePlaying() bool {
	if a.studio != nil && a.studio.live != nil {
		return a.studio.live.playing
	}
	return a.playback.IsPlaying
}

func (a App) activeTrackTitle() string {
	if a.studio != nil && a.studio.live != nil {
		return a.studio.live.item.Title
	}
	if a.playback.Track != nil {
		return a.playback.Track.Name
	}
	return ""
}

func (a *App) activeLyricsPtr() *components.Lyrics {
	if a.studio != nil && a.studio.live != nil {
		return &a.studio.live.lyrics
	}
	return &a.lyrics
}

func (a App) activeLyrics() components.Lyrics {
	if a.studio != nil && a.studio.live != nil {
		return a.studio.live.lyrics
	}
	return a.lyrics
}

func (a App) activeQueueRemainingMs() int64 {
	if a.studio != nil && a.studio.live != nil {
		b := a.studio.live
		if !b.list.music() {
			return 0
		}
		var rem int64
		for i := b.list.at; i < len(b.list.tracks); i++ {
			rem += b.list.tracks[i].MS
		}
		return max(0, rem-b.livePositionMs())
	}
	if a.queue.IsEmpty() || a.queue.Index < 0 {
		return 0
	}
	var rem int64
	for _, t := range a.queue.Tracks[a.queue.Index:] {
		rem += t.Duration.Milliseconds()
	}
	return max(0, rem-a.livePlayback().Position.Milliseconds())
}

// activePlayback returns a unified PlaybackState for transport, stage, and visualizer
// whether playing from Plex/Spotify or from the native streaming studio engine.
func (a App) activePlayback() model.PlaybackState {
	if a.studio != nil && a.studio.live != nil {
		b := a.studio.live
		r := b.item
		t := model.Track{
			ID:       r.ID,
			Name:     r.Title,
			Duration: time.Duration(r.MS) * time.Millisecond,
			Artists:  []model.Artist{{Name: r.Detail}},
		}
		if r.Album != "" {
			t.Album = &model.AlbumRef{Name: r.Album, ImageURL: r.Art}
		} else if r.Genres != "" {
			t.Album = &model.AlbumRef{Name: r.Genres, ImageURL: r.Art}
		} else if r.Art != "" {
			t.Album = &model.AlbumRef{ImageURL: r.Art}
		}
		return model.PlaybackState{
			Track:     &t,
			IsPlaying: b.playing,
			Position:  time.Duration(b.livePositionMs()) * time.Millisecond,
			Volume:    a.playback.Volume,
			Repeat:    b.list.repeat,
		}
	}
	return a.livePlayback()
}

// lyricDisplayLeadMs matches musicGUI's displayLead (240 ms) to compensate for
// bridge poll cadence, frame paint, LRC tap latency, and natural reading lead
// while keeping the user-visible timing offset centered cleanly at 0 ms.
const lyricDisplayLeadMs = 240

func (a App) activeLyricTimes() (posMs, motionMs int64) {
	pos := a.lyricPosition()
	if a.studio != nil && a.studio.live != nil {
		b := a.studio.live
		live := pos + (b.livePositionMs() - b.position)
		if b.playing {
			live += lyricDisplayLeadMs
		}
		return live, live
	}
	live := pos + (a.livePlayback().Position - a.playback.Position).Milliseconds()
	if a.playback.IsPlaying {
		live += lyricDisplayLeadMs
	}
	return live, live
}

func (a *App) reportSeek(ms int64) {
	if a.mprisServer != nil {
		a.mprisServer.Seeked(ms * 1000)
	}
}

func (a *App) seekTo(targetMs int64) tea.Cmd {
	if a.studio != nil && a.studio.live != nil {
		a.studio.live.lyrics.ResetManualScroll()
		return a.streamSeek(targetMs)
	}
	t := a.playback.Track
	if t == nil || t.Duration <= 0 {
		return nil
	}
	clamped := max(int64(0), min(targetMs, t.Duration.Milliseconds()-1, int64(^uint32(0))))
	ms := uint32(clamped)
	a.playback.Position = time.Duration(ms) * time.Millisecond
	a.positionAt, a.positionCorrection = time.Now(), 0
	a.edit.changed = true
	a.lyrics.ResetManualScroll()
	var err error
	switch {
	case a.resumePending:
		// A bookmarked song stays paused until Play.
	case a.soloistActive && a.soloist != nil:
		err = a.soloist.Seek(ms)
	case a.engine == nil:
	case t.PlexPart != "" && !a.playback.IsPlaying:
		_ = a.engine.Stop()
		a.resumePending = true
	case t.PlexPart != "":
		prevFade := a.nextFade
		a.nextFade = 0
		_, err = a.playPlex(*t, false, ms)
		a.nextFade = prevFade
	default:
		err = a.engine.Seek(ms)
	}
	if err != nil {
		a.notice("Seek failed")
	} else {
		a.reportSeek(clamped)
		if !a.desktop {
			sec := int(clamped / 1000)
			a.notice(fmt.Sprintf("Seek · %d:%02d / %s", sec/60, sec%60, t.FormatDuration()))
		}
	}
	return nil
}

func (a *App) seekBy(deltaMs int64) tea.Cmd {
	pb := a.activePlayback()
	if pb.Track == nil || pb.Track.Duration <= 0 {
		return nil
	}
	return a.seekTo(pb.Position.Milliseconds() + deltaMs)
}

func (a *App) setVolumeAll(vol int) {
	vol = min(100, max(0, vol))
	a.playback.Volume = vol
	if a.engine != nil {
		_ = a.engine.SetVolume(vol)
	}
	if a.soloistPCM != nil {
		_ = a.soloistPCM.SetVolume(vol)
	}
	if a.soloistActive && a.soloist != nil {
		_ = a.soloist.SetVolume(vol)
	}
	if a.studio != nil && a.studio.live != nil && a.studio.live.engine != nil {
		_ = a.studio.live.engine.SetVolume(vol)
	}
	a.syncVizVolume()
}

func (a *App) toggleMute() {
	if a.playback.Volume > 0 {
		a.lastVolume = a.playback.Volume
		a.setVolumeAll(0)
		a.notice("Muted")
	} else {
		restore := a.lastVolume
		if restore <= 0 {
			restore = 65
		}
		a.setVolumeAll(restore)
		a.notice(fmt.Sprintf("Volume %d%%", restore))
	}
}

func (a *App) applyEQAll() {
	a.applyEQ()
	if a.soloistPCM != nil {
		_ = a.soloistPCM.SetEQ(a.config.ActiveEQ())
	}
	if a.studio != nil && a.studio.live != nil && a.studio.live.engine != nil {
		_ = a.studio.live.engine.SetEQ(a.config.ActiveEQ())
	}
}

func (a App) handleThemePickerKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch keyName(msg) {
	case "ctrl+c":
		return a, tea.Quit
	case "j", "down":
		a.themePicker.Down()
		a.previewTheme(a.themePicker.CurrentKey())
	case "k", "up":
		a.themePicker.Up()
		a.previewTheme(a.themePicker.CurrentKey())
	case "enter":
		key := a.themePicker.CurrentKey()
		a.themePicker.Close()
		a.setTheme(key)
		a.syncVizTheme()
		a.notice("Theme · " + a.theme.Name)
	case "esc", "ctrl+t":
		orig := a.themePicker.Original
		a.themePicker.Close()
		a.previewTheme(orig)
	}
	return a, nil
}

func (a *App) previewTheme(key string) {
	a.config.Theme = key
	a.theme = theme.ForTerminal(key, a.termBg)
	a.syncVizTheme()
}

func (a App) canShowInlineEQ() bool {
	return a.view == model.ViewHome && a.focus != model.FocusRight && !a.immersive && a.actions == nil &&
		a.bodyHeight() >= 18 && (a.playback.Track != nil || a.isStreaming())
}

func (a App) eqVisible() bool {
	if a.desktop || a.immersive || a.actions != nil || a.focus == model.FocusRight {
		return false
	}
	return a.view == model.ViewEqualizer || (a.config.ShowEQ && a.canShowInlineEQ())
}

func (a App) inlineEQHeight(h int) int {
	if a.config.ShowEQ && h >= 18 {
		return min(9, max(6, h/3))
	}
	return 0
}

func (a App) equalizerView(w, h int, focused bool) string {
	key := fmt.Sprintf("%s/%d/%d/%t/%v/%t/%d", a.theme.Name, w, h, a.config.Bypass, a.config.Equalizer, focused, a.eq.Selected)
	return a.cache.equalizer.get(key, func() string {
		return a.eq.View(a.theme, a.config, w, h, focused)
	})
}

func (a App) toggleEQ() (tea.Model, tea.Cmd) {
	if !a.canShowInlineEQ() {
		return a.activateView(model.ViewEqualizer)
	}
	a.config.ShowEQ = !a.config.ShowEQ
	a.eqFocused = a.config.ShowEQ
	if a.eqFocused {
		a.focus = model.FocusContent
	}
	_ = config.Save(a.config)
	return a, nil
}

func (a App) handleEQKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := keyName(msg)
	switch key {
	case "left", "h":
		a.eq.Left()
	case "right", "l":
		a.eq.Right()
	case "up", "k":
		a.config.Equalizer[a.eq.Selected] = min(12, a.config.Equalizer[a.eq.Selected]+1)
		a.config.Bypass = false
		a.applyEQAll()
	case "down", "j":
		a.config.Equalizer[a.eq.Selected] = max(-12, a.config.Equalizer[a.eq.Selected]-1)
		a.config.Bypass = false
		a.applyEQAll()
	case "shift+up", "K":
		a.config.Equalizer[a.eq.Selected] = min(12, a.config.Equalizer[a.eq.Selected]+3)
		a.config.Bypass = false
		a.applyEQAll()
	case "shift+down", "J":
		a.config.Equalizer[a.eq.Selected] = max(-12, a.config.Equalizer[a.eq.Selected]-3)
		a.config.Bypass = false
		a.applyEQAll()
	case "0", "backspace":
		a.config.Equalizer[a.eq.Selected] = 0
		a.config.Bypass = false
		a.applyEQAll()
	case "p":
		a.config.CycleEQ(1)
		a.applyEQAll()
		a.notice("EQ · " + a.config.Equalizer.Name())
	case "P":
		a.config.CycleEQ(-1)
		a.applyEQAll()
		a.notice("EQ · " + a.config.Equalizer.Name())
	case "b":
		a.config.Bypass = !a.config.Bypass
		a.applyEQAll()
		if a.config.Bypass {
			a.notice("Equalizer bypassed")
		} else {
			a.notice("Equalizer active · " + a.config.Equalizer.Name())
		}
	case "R":
		a.config.Equalizer = config.Gains{}
		a.config.Bypass = false
		a.applyEQAll()
		a.notice("Equalizer reset to Flat")
	case "esc", "E":
		if a.eqFocused {
			if key == "E" {
				return a.toggleEQ()
			}
			a.eqFocused = false
		} else {
			a.focus = model.FocusSidebar
		}
	}
	return a, nil
}

// Keep the three title rows and the controls stationary as the song changes.
func (a App) nowPlayingRows(w, h, originRow int) []string {
	th := a.theme
	pb := a.activePlayback()
	if pb.Track == nil && !a.isStreaming() {
		a.home.Plex = a.plex.profile.Library.Title
		a.home.Version = a.version
		if a.home.AuthURL != "" || a.home.AppOwnerNotPremium {
			return fitRows(a.home.View(th, w, h), w, h)
		}
		key := fmt.Sprintf("%s/%d/%d/%q/%q/%s/%s", th.Name, w, h, a.home.Username, a.home.Plex, a.version, a.home.UpdateAvailable)
		return fitRows(a.cache.home.get(key, func() string { return a.home.View(th, w, h) }), w, h)
	}
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	bright := lipgloss.NewStyle().Foreground(th.Fg).Bold(true)
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	muted := lipgloss.NewStyle().Foreground(th.FgMuted)

	// Eyebrow label matching musicGUI's playbackLabel()
	eyebrow := "▶  PLAYING"
	if a.isStreaming() {
		b := a.studio.live
		if b.idle != "" {
			eyebrow = "◌  " + strings.ToUpper(b.idle)
		} else if b.buffering && b.retried {
			eyebrow = "◌  RECONNECTING…"
		} else if b.buffering {
			if b.item.Live {
				eyebrow = "◌  TUNING IN…"
			} else {
				eyebrow = "◌  LOADING AUDIO…"
			}
		} else if !b.playing {
			eyebrow = "Ⅱ  PAUSED"
		} else if b.item.Live {
			eyebrow = "●  ON AIR"
		}
	} else if a.resumePending {
		eyebrow = "Ⅱ  READY TO RESUME"
	} else if a.status == "Loading track..." {
		eyebrow = "◌  CONNECTING…"
	} else if !pb.IsPlaying {
		eyebrow = "Ⅱ  PAUSED"
	}

	// Quiet inline source / Mix / Stream metadata (no filled pill clutter)
	var chips []string
	if a.isStreaming() {
		b := a.studio.live
		chips = append(chips, lipgloss.NewStyle().Foreground(th.Accent).Bold(true).Render(strings.ToUpper(b.item.Kind)))
		if b.list.music() {
			chips = append(chips, muted.Render("x end stream"))
		} else {
			chips = append(chips, muted.Render("x return to music"))
		}
	} else if a.mixFade > 0 {
		chips = append(chips, lipgloss.NewStyle().Foreground(th.Success).Bold(true).Render(fmt.Sprintf("◎ DJ Automix · %ds", a.mixFade/1000)))
	} else if pb.Track != nil {
		src := "Spotify"
		if pb.Track.PlexPart != "" {
			src = "Plex Music"
		}
		chips = append(chips, muted.Render(src))
	}

	// In a single column, put the sleeve beside the three metadata lines.
	// Borrow extra rows only from a tall scene. Keep the EQ, meters and
	// their mouse targets in exactly the same positions.
	eqH, telH := a.inlineEQHeight(h), 0
	if a.config.TelemetryEnabled() && h-3-eqH >= 10 {
		telH = 2
	}
	textW := w
	var cover []string
	if a.width < 80 && !a.config.HideSidePanel && pb.Track != nil {
		rows := min(6, max(3, (h-eqH-telH)/4))
		cover, textW = a.compactSleeve(2, originRow, w, rows)
	}
	center := func(line string) string {
		return lipgloss.PlaceHorizontal(textW, lipgloss.Center, ansi.Truncate(line, textW-2, "…"))
	}
	status := accent.Render(eyebrow)
	if len(chips) > 0 {
		status += muted.Render("  ╱  ") + strings.Join(chips, muted.Render("  ·  "))
	}
	metaLines := []string{center(status)}
	if pb.Track != nil {
		name := bright.Render(marqueeText(pb.Track.Name, textW-2, a.marqueeTick))
		sub := dim.Render(pb.Track.ArtistNames())
		if pb.Track.Album != nil && pb.Track.Album.Name != "" {
			if sub != "" {
				sub += muted.Render("  ·  ")
			}
			sub += muted.Render(pb.Track.Album.Name)
		}
		metaLines = append(metaLines, center(name), center(sub))
	}

	if cover != nil {
		metaLines = besideCover(cover, metaLines, textW)
	}
	toolsH := 1
	used := len(metaLines) + toolsH
	if telH > 0 {
		used += telH + 1
	}
	if eqH > 0 {
		used += eqH + 1
	}
	vizH := max(3, h-used-1)

	blank := strings.Repeat(" ", w)
	out := make([]string, 0, h)
	out = append(out, metaLines...)
	out = append(out, blank)

	// The canvas always emits exactly w cells per row. Avoid a second
	// parse of every Braille dot and background escape on the way out.
	if vizH >= 8 && !a.isStreaming() && (a.resumePending || (!pb.IsPlaying && a.viz.Style() == "Eclipse")) {
		key := fmt.Sprintf("standby/%s/%d/%d", th.Name, w, vizH)
		still := a.cache.home.get(key, func() string {
			return lipgloss.Place(w, vizH, lipgloss.Center, lipgloss.Center, components.Overture(th, w, min(vizH, 24), a.viz.CellAspect))
		})
		out = append(out, strings.Split(still, "\n")...)
	} else {
		out = append(out, strings.Split(a.viz.View(th, w, vizH), "\n")...)
	}

	// Keep scene and response in separate, stable mouse targets.
	scene := accent.Render("◀ ") + bright.Render(a.viz.Style()) + accent.Render(" ▶")
	scene = lipgloss.PlaceHorizontal(22, lipgloss.Center, scene)
	left := scene + muted.Render("│ ") + accent.Render(a.viz.ResponseLabel())
	right := ""
	sceneKeys := "b/B"
	if eqH > 0 {
		sceneKeys = "B"
	}
	for _, label := range []string{sceneKeys + " scene   V mode   v full ", sceneKeys + " scene   v full ", "v full "} {
		if lipgloss.Width(left)+len(label)+2 <= w {
			right = dim.Render(label)
			break
		}
	}
	out = append(out, ansi.Truncate(components.StatusBar(left, right, w, th), w, ""))

	if telH > 0 {
		out = append(out, blank)
		tel := a.telemetry.View(th, w, a.activeQueueRemainingMs())
		out = append(out, fitRows(tel, w, telH)...)
	}
	if eqH > 0 {
		out = append(out, blank)
		out = append(out, fitRows(a.equalizerView(w, eqH, a.eqFocused), w, eqH)...)
	}
	return out[:h]
}

// streamQueueView renders the active streaming queue (matching musicGUI's queue() when StreamRows is active).
func (a App) streamQueueView(w, h int) string {
	th := a.theme
	b := a.studio.live
	if b == nil || !b.list.music() {
		return a.queueView(w, h)
	}
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	muted := lipgloss.NewStyle().Foreground(th.FgMuted)

	head := components.StatusBar(
		accent.Render(fmt.Sprintf(" Streaming queue · %d", len(b.list.tracks))),
		dim.Render("x Return to music "),
		w, th,
	)
	rows := []string{head}
	focused := a.focus == model.FocusRight || a.view == model.ViewQueue
	if focused {
		rows = append(rows, dim.Render(ansi.Truncate(" Enter Play   d Drop   s Shuffle   r Repeat   ()/<> Seek", w, "…")), "")
	}
	count := max(1, h-len(rows))
	cursor := b.list.at
	if focused {
		cursor = min(max(0, a.queueCursor), max(0, len(b.list.tracks)-1))
	}
	start := components.PageStart(cursor, count)
	for i := start; i < min(len(b.list.tracks), start+count); i++ {
		t := b.list.tracks[i]
		marker := "  "
		if i == b.list.at {
			if b.buffering {
				marker = "◌ "
			} else if b.playing {
				marker = "▶ "
			} else {
				marker = "Ⅱ "
			}
		}
		if focused && i == cursor {
			marker = "› "
		}
		dur := formatItemMS(t.MS, t.Live)
		avail := max(10, w-lipgloss.Width(dur)-6)
		title := ansi.Truncate(t.Title, avail, "…")
		pad := strings.Repeat(" ", max(1, avail-lipgloss.Width(title)+1))
		if focused && i == cursor {
			c := th.Controls()
			rows = append(rows, lipgloss.NewStyle().Foreground(c.RowFg).Background(c.RowBg).Bold(true).Width(w).Render(" "+marker+title+pad+dur+" "))
		} else if i == b.list.at {
			rows = append(rows, accent.Render(" "+marker+title+pad)+muted.Render(dur))
		} else {
			rows = append(rows, lipgloss.NewStyle().Foreground(th.Fg).Render(" "+marker+title+pad)+muted.Render(dur))
		}
	}
	return strings.Join(rows, "\n")
}

// Use the actual rendered labels so omitted shortcuts have no click targets.
func eqShortcutAt(line string, x int) string {
	line = ansi.Strip(line)
	for _, label := range []string{"p/P preset", "b bypass", "R flat"} {
		i := strings.Index(line, label)
		if i < 0 {
			continue
		}
		offset := x - lipgloss.Width(line[:i])
		if offset >= 0 && offset < len(label) {
			if label[0] == 'p' && offset == 2 {
				return "P"
			}
			return label[:1]
		}
	}
	return ""
}

func (a *App) seekOnBar(column, width int) tea.Cmd {
	pb := a.activePlayback()
	if column < 0 || column >= width || pb.Track == nil || pb.Track.Duration <= 0 || (a.isStreaming() && a.studio.live.item.Live) {
		return nil
	}
	fraction := float64(column) / float64(max(1, width-1))
	return a.seekTo(int64(fraction * float64(pb.Track.Duration.Milliseconds())))
}

func (a App) handleMouse(msg tea.Mouse) (tea.Model, tea.Cmd) {
	if a.onboard.Active || a.importsetup.Active {
		return a, nil
	}
	// Theme picker mouse wheel / click
	if a.themePicker.Active {
		if msg.Button == tea.MouseWheelUp {
			a.themePicker.Up()
			a.previewTheme(a.themePicker.CurrentKey())
		} else if msg.Button == tea.MouseWheelDown {
			a.themePicker.Down()
			a.previewTheme(a.themePicker.CurrentKey())
		}
		return a, nil
	}
	// Scroll wheel navigates the active list, queue, lyrics, episode notes, or settings
	if msg.Button == tea.MouseWheelUp || msg.Button == tea.MouseWheelDown {
		delta := 1
		if msg.Button == tea.MouseWheelUp {
			delta = -1
		}
		if a.focus == model.FocusRight || a.view == model.ViewQueue {
			if a.isStreaming() && a.studio.live.list.music() {
				a.queueCursor = min(len(a.studio.live.list.tracks)-1, max(0, a.queueCursor+delta))
			} else if !a.queue.IsEmpty() {
				a.queueCursor = min(a.queue.Len()-1, max(0, a.queueCursor+delta))
			}
			return a, nil
		}
		switch a.view {
		case model.ViewLyrics:
			pos, _ := a.activeLyricTimes()
			a.activeLyricsPtr().MoveCursor(delta, pos)
		case model.ViewPlex:
			if delta < 0 {
				a.plex.list.Up()
			} else {
				a.plex.list.Down()
			}
		case model.ViewLibrary:
			if delta < 0 {
				a.library.Up()
			} else {
				a.library.Down()
			}
		case model.ViewPlaylists:
			if delta < 0 {
				a.activeLists().Up()
			} else {
				a.activeLists().Down()
			}
		case model.ViewSearch:
			if delta < 0 {
				a.search.Up()
			} else {
				a.search.Down()
			}
		case model.ViewSettings:
			if delta < 0 {
				a.settings.Up()
			} else {
				a.settings.Down()
			}
		case model.ViewHelp:
			if delta < 0 {
				a.help.ScrollUp()
			} else {
				a.help.ScrollDown()
			}
		default:
			if isStudioView(a.view) {
				if a.studio.episodeView != nil {
					a.studio.notesScroll = max(0, a.studio.notesScroll+delta*2)
				} else {
					rows := a.studio.rows
					if a.view == model.ViewYouTube && !a.studio.ytShowingRes {
						rows = a.studio.ytShelfItems()
					}
					if len(rows) > 0 {
						a.studio.cursor = min(len(rows)-1, max(0, a.studio.cursor+delta))
					}
				}
			}
		}
		return a, nil
	}

	if msg.Button != tea.MouseLeft {
		return a, nil
	}
	if a.modal.Active || a.width < 42 || a.height < 14 {
		return a, nil
	}
	if a.immersive {
		l := a.sceneLayout()
		x, y := l.barOrigin()
		if !a.sceneOnly && msg.Y == y {
			cmd := a.seekOnBar(msg.X-x, l.bar)
			return a, cmd
		}
		return a, nil
	}

	// Click on the progress/seek bar row (near bottom of browserView)
	pad, _, sidebarW, centerW, _ := a.browserColumns()
	inner := a.width - 2*pad
	seekRow := a.browserSeekRow()
	if msg.Y == seekRow && msg.X >= pad && msg.X < pad+inner {
		cmd := a.seekOnBar(msg.X-pad, inner)
		return a, cmd
	}

	// Click on the transport row directly below the seek bar toggles play/pause
	if msg.Y == seekRow+1 && msg.X >= pad && msg.X < pad+inner {
		if a.isStreaming() {
			return a, a.streamTogglePlay()
		}
		if a.playback.Track != nil || a.resumePending {
			return a.handleKey(tea.KeyPressMsg{Text: " "})
		}
		return a, nil
	}

	// Click on the top header bar (Search, Theme, F / T / E / W toggles)
	top := 2
	if a.height >= 28 {
		top = 3
	}
	if a.width >= 112 && msg.Y == top-2 {
		// Right-side header toggles: "... ◆ Theme   F  T  E  W   " (3-space right margin)
		rx := a.width - 3
		switch {
		case msg.X >= rx-3 && msg.X < rx:
			a.config.HideSidePanel = !a.config.HideSidePanel
			_ = config.Save(a.config)
			return a, nil
		case msg.X >= rx-6 && msg.X < rx-3:
			return a.toggleEQ()
		case msg.X >= rx-9 && msg.X < rx-6:
			a.config.HideTelemetry = !a.config.HideTelemetry
			_ = config.Save(a.config)
			return a, nil
		case msg.X >= rx-12 && msg.X < rx-9:
			a.config.HideSidebar = !a.config.HideSidebar
			if a.config.HideSidebar && a.focus == model.FocusSidebar {
				a.focus = model.FocusContent
			}
			_ = config.Save(a.config)
			return a, nil
		case msg.X >= rx-32 && msg.X < rx-12:
			a.themePicker.Open(a.config.Theme)
			return a, nil
		case msg.X >= 20 && msg.X <= 62:
			if isStudioView(a.view) {
				a.focus = model.FocusContent
				a.studio.typing = true
				return a, nil
			}
			a.view = model.ViewSearch
			a.focus = model.FocusContent
			a.search.ResultsFocused = false
			a.sidebar.SelectView(model.ViewSearch)
			return a, nil
		}
	}

	centerX := pad
	if sidebarW > 0 {
		centerX += sidebarW + 4
	}
	if a.eqVisible() {
		eqY, eqH := top, a.bodyHeight()
		if a.view == model.ViewHome {
			eqH = a.inlineEQHeight(eqH)
			eqY += a.bodyHeight() - eqH
		}
		// Measure the displayed labels, including any that fit in a narrow footer.
		key := ""
		if msg.Y == a.height-1 && (a.height >= 22 || a.feedback(inner) == "") {
			key = eqShortcutAt(a.footer(inner, a.activePlayback(), false), msg.X-pad)
		} else if msg.X >= centerX && msg.X < centerX+centerW && msg.Y >= eqY && msg.Y < eqY+eqH {
			a.focus = model.FocusContent
			a.eqFocused = a.view == model.ViewHome
			if msg.Y == eqY {
				header, _, _ := strings.Cut(a.equalizerView(centerW, eqH, true), "\n")
				key = eqShortcutAt(header, msg.X-centerX)
			}
			if key == "" {
				return a, nil
			}
		}
		if key != "" {
			return a.handleEQKey(tea.KeyPressMsg{Text: key})
		}
		a.eqFocused = false
	}

	// Click on wide left sidebar item
	setup := a.view == model.ViewPlex && a.plex.stage != plexBrowse
	if a.sidebarVisible(setup) && msg.X >= pad && msg.X < pad+21 {
		bodyH := a.bodyHeight()
		relY := msg.Y - top
		if relY >= 0 && relY < bodyH {
			rows := a.sidebar.BuildRows(a.theme, a.view, a.focus == model.FocusSidebar, 21, bodyH)
			if relY < len(rows) && rows[relY].ItemIdx >= 0 {
				a.sidebar.Selected = rows[relY].ItemIdx
				return a.activateView(a.sidebar.CurrentView())
			}
			a.focus = model.FocusSidebar
			return a, nil
		}
	}

	// Click on right panel Queue / Lyrics tabs or body
	if a.width >= 80 && !a.config.HideSidePanel && a.view != model.ViewHelp {
		rightX, rightW := a.rightPanelBounds()
		tabRow := a.rightPanelTabRow(rightW)
		if rightW > 0 && msg.X >= rightX && msg.X < rightX+rightW {
			if tabRow >= 0 && msg.Y == tabRow {
				if msg.X < rightX+rightW/2 {
					a.rightTab = 0
				} else {
					a.rightTab = 1
				}
				return a, nil
			}
			if msg.Y >= top && msg.Y < top+a.bodyHeight() {
				a.focus = model.FocusRight
				return a, nil
			}
		}
	}

	// Click in center content area focuses Center (and handles Now Playing scene/mode toolbar clicks)
	if msg.Y >= top && msg.Y < top+a.bodyHeight() && msg.X >= centerX && msg.X < centerX+centerW {
		a.focus = model.FocusContent
		if a.view == model.ViewHome && a.activePlayback().Track != nil {
			// Scene toolbar row sits right above telemetry/EQ.
			eqH := a.inlineEQHeight(a.bodyHeight())
			telH := 0
			if a.config.TelemetryEnabled() && a.bodyHeight()-3-eqH >= 10 {
				telH = 2
			}
			toolsBottom := 0
			if telH > 0 {
				toolsBottom += telH + 1
			}
			if eqH > 0 {
				toolsBottom += eqH + 1
			}
			toolbarRow := top + a.bodyHeight() - 1 - toolsBottom
			if msg.Y == toolbarRow {
				relX := msg.X - centerX
				if relX >= 0 && relX <= 22 {
					a.viz.NextStyle()
					a.sceneChosen = true
					a.config.VisualizerScene = a.viz.Style()
					_ = config.Save(a.config)
					a.notice("Visualizer · " + a.viz.Style())
				} else if relX > 22 && relX <= 40 {
					label := a.viz.CycleResponse()
					a.config.VisualizerResponse = string(a.viz.Response())
					_ = config.Save(a.config)
					a.notice("Visualizer · " + label)
				}
			}
		}
		return a, nil
	}

	return a, nil
}

func (a App) bodyHeight() int {
	h := a.height
	top := 2
	if h >= 28 {
		top = 3
	}
	bodyH := h - top - 3
	if h >= 28 {
		bodyH--
	}
	if h >= 22 {
		bodyH--
	}
	return max(1, bodyH)
}

func (a App) rightPanelBounds() (x, w int) {
	pad, _, _, _, rightW := a.browserColumns()
	if rightW == 0 {
		return 0, 0
	}
	return a.width - pad - rightW, rightW
}

func (a App) rightPanelTabRow(rightW int) int {
	if rightW <= 0 {
		return -1
	}
	top := 2
	if a.height >= 28 {
		top = 3
	}
	h := a.bodyHeight()
	rows := a.sleeveHeight(rightW, h)
	if rows == 0 {
		if h < 9 {
			return -1
		}
		return top + 3 + 1 // three-row thumbnail beside the song credit
	}
	if rows > 0 && h > 16 {
		rows++
	}
	rows += 2
	if t := a.featuredTrack(); t != nil && t.Album != nil && h >= 17 {
		rows++
	}
	if h-rows < 6 {
		return -1
	}
	return top + rows + 1
}

func (a *App) navigate(view model.View) {
	a.view = view
	a.focus = model.FocusContent
	a.sidebar.SelectView(view)
}

func (a App) activateView(v model.View) (tea.Model, tea.Cmd) {
	if a.mix != nil && v != model.ViewMix {
		a.mix.confirmed = false
	}
	if a.studio != nil && isStudioView(a.view) && v != a.view {
		a.studio.serial++
		a.studio.loading = false
	}
	if v == model.ViewVisualizer {
		a.immersive = true
		if !a.sceneChosen {
			a.viz.Mariposa()
			a.sceneChosen = true
		}
		a.sceneOnly = false
		if a.artwork.UsesSixel() {
			return a, tea.ClearScreen
		}
		return a, nil
	}
	if v == model.ViewQueue {
		a.view = model.ViewQueue
		a.focus = model.FocusRight
		a.sidebar.SelectView(v)
		if a.isStreaming() && a.studio.live.list.music() {
			a.queueCursor = max(0, a.studio.live.list.at)
		} else {
			a.queueCursor = max(0, a.queue.Index)
		}
		return a, nil
	}
	if v == model.ViewHelp {
		a.prevView = a.view
		a.view = model.ViewHelp
		a.focus = model.FocusContent
		a.help.Reset()
		a.sidebar.SelectView(v)
		return a, nil
	}
	a.eqFocused = false
	a.view = v
	a.focus = model.FocusContent
	a.sidebar.SelectView(v)
	if v == model.ViewSearch {
		a.search.ResultsFocused = false
	}
	return a, a.onViewEnter()
}
