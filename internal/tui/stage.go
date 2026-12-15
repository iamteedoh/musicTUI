// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI listening screen
// ## Date Created: 2026-12-12
// ## Description: Paint shared transport, live timing, header bar, and full-width spectrum.

package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/theme"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
)

func (a App) livePlayback() model.PlaybackState {
	pb := a.playback
	if pb.IsPlaying && !a.positionAt.IsZero() {
		pb.Position += min(time.Since(a.positionAt), 220*time.Millisecond)
		if pb.Track != nil && pb.Track.Duration > 0 {
			pb.Position = min(pb.Position, pb.Track.Duration)
		}
	}
	return pb
}

// Return confirmed playhead + configured timing offset (used by desktop snapshot
// and lyric timing calculations).
func (a App) lyricPosition() int64 {
	l := a.activeLyrics()
	if a.studio != nil && a.studio.live != nil {
		return a.studio.live.position + a.config.LyricLines*l.LineInterval + a.config.LyricOffset
	}
	return a.playback.Position.Milliseconds() + a.config.LyricLines*l.LineInterval + a.config.LyricOffset
}

func (a App) lyricTitle() string {
	l := a.activeLyrics()
	if l.Synced && (a.config.LyricLines != 0 || a.config.LyricOffset != 0) {
		title := "LYRICS"
		if n := a.config.LyricLines; n != 0 {
			title += fmt.Sprintf("  %+d line", n)
			if n > 1 || n < -1 {
				title += "s"
			}
		}
		if n := a.config.LyricOffset; n != 0 {
			title += fmt.Sprintf("  %+d ms", n)
		}
		return title
	}
	if l.Synced {
		return "LIVE LYRICS"
	}
	return "LYRICS"
}

func (a App) connectionBadge() (online bool, text string) {
	hasPlex := a.plex.client != nil
	hasSpotify := a.client != nil
	switch {
	case hasPlex && hasSpotify:
		return true, "Plex + Spotify"
	case hasPlex:
		if a.plex.profile.Library.Title != "" {
			return true, "Plex · " + a.plex.profile.Library.Title
		}
		return true, "Plex Music"
	case hasSpotify:
		if a.home.Username != "" {
			return true, "Spotify · " + a.home.Username
		}
		return true, "Spotify"
	default:
		return false, "Connect music"
	}
}

// marqueeText scrolls a title that exceeds maxWidth through a "   ·   " gap,
// holding at index 0 for marqueeHoldSteps so the beginning stays readable.
func marqueeText(s string, maxWidth int, tick int) string {
	if maxWidth <= 0 || lipgloss.Width(s) <= maxWidth {
		return s
	}
	const (
		gap            = "   ·   "
		ticksPerStep   = 6 // ~200ms per rune at 33ms tick rate
		marqueeHoldLen = 10
	)
	runes := []rune(s + gap)
	if len(runes) == 0 {
		return ""
	}
	step := tick / ticksPerStep
	cycle := marqueeHoldLen + len(runes)
	pos := step % cycle
	offset := 0
	if pos > marqueeHoldLen {
		offset = pos - marqueeHoldLen
	}
	var b strings.Builder
	w := 0
	for i := 0; i < len(runes); i++ {
		r := runes[(offset+i)%len(runes)]
		rw := lipgloss.Width(string(r))
		if w+rw > maxWidth {
			break
		}
		b.WriteRune(r)
		w += rw
	}
	return b.String()
}

func (a App) titleBar() string {
	th := a.theme
	online, connLabel := a.connectionBadge()
	themeLabel := "Auto"
	if a.config.Theme != "" && a.config.Theme != theme.Auto {
		themeLabel = th.Name
	}

	// Wide mode (>= 112 cols) uses a calm, pared-back header: brand, quiet
	// inline search trigger, connection dot, theme label, and plain F/T/E/W
	// indicators (bold accent when active, muted when off, with no pill clutter).
	if a.width >= 112 {
		key := fmt.Sprintf("wide/%s/%d/%t/%s/%s/%t/%t/%t/%t/%v", th.Name, a.width, online, connLabel, themeLabel, !a.config.HideSidebar, a.config.TelemetryEnabled(), a.config.ShowEQ, !a.config.HideSidePanel, a.view)
		return a.cache.title.get(key, func() string {
			accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
			dim := lipgloss.NewStyle().Foreground(th.FgDim)
			muted := lipgloss.NewStyle().Foreground(th.FgMuted)
			logo := "   " + lipgloss.NewStyle().Foreground(th.AccentDim).Render("▂▅") + accent.Render("▇▃") + lipgloss.NewStyle().Foreground(th.Success).Render("▆▂") +
				"  " + lipgloss.NewStyle().Foreground(th.Fg).Bold(true).Render("music") + accent.Render("TUI")

			searchPrompt := "Search tracks & artists"
			if isNativeStreamView(a.view) {
				searchPrompt = "Search " + studioViewTitle(a.view)
			} else if a.view == model.ViewSearch || (a.plex.client == nil && a.client != nil) {
				searchPrompt = "Search Spotify"
			}
			searchBox := accent.Render(" / ") + "  " + dim.Render(ansi.Truncate(searchPrompt, 25, "…"))

			dot := muted.Render("○ ")
			if online {
				dot = lipgloss.NewStyle().Foreground(th.Success).Render("● ")
			}
			toggle := func(lbl string, active bool) string {
				if active {
					return accent.Render(" " + lbl + " ")
				}
				return muted.Render(" " + lbl + " ")
			}
			right := dot + dim.Render(ansi.Truncate(connLabel, 24, "…")) + "   " +
				accent.Render("◆ ") + dim.Render(ansi.Truncate(themeLabel, 14, "…")) + "   " +
				toggle("F", !a.config.HideSidebar) +
				toggle("T", a.config.TelemetryEnabled()) +
				toggle("E", a.config.ShowEQ) +
				toggle("W", !a.config.HideSidePanel) + "   "

			left := logo + "     " + searchBox
			if a.width-lipgloss.Width(right+left) < 1 {
				left = logo + "     " + accent.Render("/ ") + dim.Render("Search")
			}
			return components.StatusBar(left, right, a.width, th)
		})
	}

	// Compact/Medium top tab bar (< 112 cols)
	label := "P  Plex    Ctrl+L  Spotify"
	if a.home.Username != "" {
		label = "Spotify  ·  " + a.home.Username
	}
	if a.plex.profile.Library.Title != "" && (a.view == model.ViewPlex || a.home.Username == "") {
		label = "Plex  ·  " + a.plex.profile.Library.Title
	}
	if a.isStreaming() {
		label = studioViewTitle(a.view)
		if label == "" {
			label = strings.ToUpper(a.studio.live.item.Kind)
		}
		if a.studio.live.buffering {
			label += "   ◌  Loading"
		} else if a.studio.live.playing {
			label += "   ▶  Live"
		} else {
			label += "   Ⅱ  Paused"
		}
	} else if a.playback.Track != nil {
		label = "Spotify"
		if a.playback.Track.PlexPart != "" {
			label = "Plex"
		}
		if a.status == "Loading track..." {
			label += "   ◌  Loading"
		} else if a.playback.IsPlaying {
			label += "   ▶  Playing"
		} else {
			label += "   Ⅱ  Paused"
		}
		if a.playback.Shuffle {
			label += "   Shuffle"
		}
	}
	if a.view == model.ViewPlex && a.focus == model.FocusContent && a.plex.stage != plexBrowse {
		label = "Plex setup"
	}
	key := fmt.Sprintf("%s/%d/%s/%d/%d/%d/%d", th.Name, a.width, label, a.sidebar.Selected, a.view, a.focus, len(a.sidebar.Items))
	return a.cache.title.get(key, func() string {
		accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
		dim := lipgloss.NewStyle().Foreground(th.FgDim)
		logo := " " + lipgloss.NewStyle().Foreground(th.AccentDim).Render("▂▅") + accent.Render("▇▃") + lipgloss.NewStyle().Foreground(th.Success).Render("▆▂")
		if a.width >= 58 {
			logo += "  " + lipgloss.NewStyle().Foreground(th.Fg).Bold(true).Render("musicTUI")
		}
		logo += "   "
		tabs := make([]string, len(a.sidebar.Items))
		selected := a.sidebar.Selected
		for i, it := range a.sidebar.Items {
			if it.View == a.view {
				selected = i
			}
			tabs[i] = dim.Render(" " + it.Name + " ")
		}
		if selected < 0 || selected >= len(tabs) {
			selected = 0
		}
		style := accent.Background(th.SurfaceBright)
		if a.focus == model.FocusSidebar {
			style = style.Foreground(th.Bg).Background(th.Accent)
		}
		tabs[selected] = style.Render(" " + a.sidebar.Items[selected].Name + " ")
		space := a.width - lipgloss.Width(logo) - 2
		lo, hi := 0, len(tabs)
		for hi-lo > 1 && lipgloss.Width(strings.Join(tabs[lo:hi], " ")) > space-4 {
			if selected-lo > hi-1-selected {
				lo++
			} else {
				hi--
			}
		}
		nav := strings.Join(tabs[lo:hi], " ")
		if lo > 0 {
			nav = dim.Render("‹ ") + nav
		}
		if hi < len(tabs) {
			nav += dim.Render(" ›")
		}
		left := logo + nav
		if a.width-lipgloss.Width(left) < lipgloss.Width(label)+6 {
			return left
		}
		return components.StatusBar(left, dim.Render(label+"   "), a.width, th)
	})
}

func (a App) sceneHeader(pb model.PlaybackState, rows int) string {
	w, th := a.width, a.theme
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	title := lipgloss.NewStyle().Foreground(th.Fg).Bold(true)
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	coverW := 0
	var cover []string
	if w >= 70 && rows >= 4 && !a.isStreaming() {
		width := rows*2 + 2
		if art := a.sleeve(2, 2, width, rows, true); art != "" {
			coverW = width
			cover = fitRows(art, width, rows)
		}
	}
	credit := pb.Track.ArtistNames()
	if pb.Track.Album != nil && pb.Track.Album.Name != "" {
		if credit != "" {
			credit += "  ·  "
		}
		credit += pb.Track.Album.Name
	}
	icon := "▶"
	if !pb.IsPlaying {
		icon = "Ⅱ"
	}
	if a.status == "Loading track..." || (a.isStreaming() && a.studio.live.buffering) {
		icon = "◌"
	}
	meter := "○"
	if a.viz.Pulse() > .5 && pb.IsPlaying {
		meter = "●"
	}
	name := a.viz.Style() + " · " + a.viz.ResponseLabel()
	if n := a.viz.LastBPM(); n > 0 && pb.IsPlaying && w >= 86 {
		name += fmt.Sprintf("   %3d BPM", n)
	}
	elapsed := int(pb.Position.Seconds())
	timing := fmt.Sprintf("%d:%02d  /  %s", elapsed/60, elapsed%60, pb.Track.FormatDuration())
	if a.isStreaming() && a.studio.live.item.Live {
		timing = "LIVE"
	}
	right := []string{accent.Render(meter + "  " + name), a.shuffleIndicator() + a.repeatIndicator() + dim.Render(timing)}
	left := []string{accent.Render(icon+"  ") + title.Render(pb.Track.Name), dim.Render(credit)}
	if rows >= 3 {
		width := min(36, w-coverW-34)
		fill := 0
		if pb.Track.Duration > 0 {
			fill = min(width, max(0, int(float64(width)*float64(pb.Position)/float64(pb.Track.Duration))))
		}
		left = append(left, th.GradientProgress(fill, width))
		hint := "m / M  Cycle"
		if w > 80 {
			hint += "    Shift+V  Mode    1 to 0  Scenes"
		}
		if w >= 112 && a.viz.Style() != "Mariposa" {
			hint += "    b  Mariposa"
		}
		if w >= 130 && a.viz.Style() != "Eclipse" {
			hint += "    z  Eclipse"
		}
		right = append(right, dim.Render(hint))
	}
	lines := make([]string, rows)
	for i := range rows {
		prefix := "  "
		if coverW > 0 {
			part := ""
			if i < len(cover) {
				part = cover[i]
			}
			prefix = " " + part + strings.Repeat(" ", max(0, coverW-lipgloss.Width(part))) + " "
		}
		j := i - (rows-len(left))/2
		if j < 0 || j >= len(left) {
			lines[i] = prefix
			continue
		}
		room := w - lipgloss.Width(prefix+right[j]) - 5
		lines[i] = components.StatusBar(prefix+ansi.Truncate(left[j], room, "…"), right[j]+"  ", w, th)
	}
	return strings.Join(lines, "\n")
}

func (a App) spectrumView() string {
	w, h, th := a.width, a.height, a.theme
	pb := a.activePlayback()
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	if pb.Track == nil {
		key := fmt.Sprintf("immersive/%s/%d/%d", th.Name, w, h)
		return a.cache.welcome.get(key, func() string {
			msg := components.Overture(th, w, min(h-6, 28)) + "\n\n" + lipgloss.PlaceHorizontal(min(w, 120), lipgloss.Center, dim.Render("Play a track to start listening")) + "\n\n" + lipgloss.PlaceHorizontal(min(w, 120), lipgloss.Center, dim.Render("Esc  Back     P  Plex"))
			return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, msg)
		})
	}
	if a.sceneOnly && (a.status == "" || a.status == "Loading track...") {
		return a.viz.View(th, w, h)
	}
	headerH, lyricsH := 3, 0
	if h < 20 {
		headerH = 2
	}
	if a.showLyrics {
		lyricsH = min(9, max(3, h/5))
	}
	padding := 0
	if h >= 25 {
		padding = 1
		if w >= 70 && a.artwork.NativeGraphics() && !a.isStreaming() {
			headerH = min(8, h/7+1)
		}
	}
	sceneH := max(3, h-headerH-lyricsH-1-padding*2)
	scene := a.viz.View(th, w, sceneH)
	lines := []string{strings.Repeat("\n", padding) + a.sceneHeader(pb, headerH), scene}
	if lyricsH > 0 {
		text := a.reading(min(90, w-4), lyricsH)
		block := lipgloss.NewStyle().MaxWidth(w - 2).MaxHeight(lyricsH).Render(text)
		lines = append(lines, lipgloss.Place(w, lyricsH, lipgloss.Center, lipgloss.Center, block))
	}
	hint := "Esc  Back    f  Scene only    l  Lyrics    Shift+V  Mode"
	if w >= 72 {
		hint += "    ( ) / ←→  Seek 1s/10s"
	}
	if w >= 98 {
		hint += "    s  Shuffle    [ ]  Sync"
	}
	if w >= 122 {
		hint += "    Space  Play / pause"
	}
	if a.activeLyrics().Synced && (a.config.LyricLines != 0 || a.config.LyricOffset != 0) && w >= 120 {
		hint += "    " + a.lyricTitle()
	}
	if headerH == 2 {
		hint = "Esc  Back    m  Cycle    f  Scene only"
	}
	if a.status != "" && a.status != "Loading track..." {
		hint = strings.Join(strings.Fields(a.status), " ")
	}
	lines = append(lines, lipgloss.PlaceHorizontal(w, lipgloss.Center, dim.Render(ansi.Truncate(hint, w-2, "…")))+strings.Repeat("\n", padding))
	out := strings.Join(lines, "\n")
	if headerH >= 4 {
		a.repaintSixelIfClobbered(out)
	}
	return out
}
