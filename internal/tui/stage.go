// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI listening screen
// ## Date Created: 2026-12-12
// ## Description: Paint shared transport, live timing and full-width spectrum.

package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
)

func (a App) livePlayback() model.PlaybackState {
	pb := a.playback
	if pb.IsPlaying && !a.positionAt.IsZero() {
		pb.Position += min(time.Since(a.positionAt), 150*time.Millisecond)
		if pb.Track != nil && pb.Track.Duration > 0 {
			pb.Position = min(pb.Position, pb.Track.Duration)
		}
	}
	return pb
}

// Use the last confirmed playhead. Interpolating between callbacks can
// highlight the next cue while audio is stalled or just before a pause.
func (a App) lyricPosition() int64 {
	return a.playback.Position.Milliseconds() + a.config.LyricLines*a.lyrics.LineInterval + a.config.LyricOffset
}

func (a App) lyricTitle() string {
	if a.lyrics.Synced && (a.config.LyricLines != 0 || a.config.LyricOffset != 0) {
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
	if a.lyrics.Synced {
		return "LIVE LYRICS"
	}
	return "LYRICS"
}

func (a App) titleBar() string {
	th := a.theme
	label := "P  Plex    Ctrl+L  Spotify"
	if a.home.Username != "" {
		label = "Spotify  ·  " + a.home.Username
	}
	if a.plex.profile.Library.Title != "" && (a.view == model.ViewPlex || a.home.Username == "") {
		label = "Plex  ·  " + a.plex.profile.Library.Title
	}
	if a.playback.Track != nil {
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
	key := fmt.Sprintf("%s/%d/%s/%d/%d/%d", th.Name, a.width, label, a.sidebar.Selected, a.view, a.focus)
	return a.cache.title.get(key, func() string {
		accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
		dim := lipgloss.NewStyle().Foreground(th.FgDim)
		logo := " " + lipgloss.NewStyle().Foreground(th.AccentDim).Render("▂▅") + accent.Render("▇▃") + lipgloss.NewStyle().Foreground(th.Success).Render("▆▂")
		if a.width >= 58 {
			logo += "  " + lipgloss.NewStyle().Foreground(th.Fg).Bold(true).Render("musicTUI")
		}
		if a.width >= 110 {
			logo = "  " + logo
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
	if w >= 70 && rows >= 4 {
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
	if a.status == "Loading track..." {
		icon = "◌"
	}
	meter := "○"
	if a.viz.Pulse() > .5 && pb.IsPlaying {
		meter = "●"
	}
	name := a.viz.Style()
	if n := a.viz.LastBPM(); n > 0 && pb.IsPlaying && w >= 74 {
		name += fmt.Sprintf("   %3d BPM", n)
	}
	elapsed := int(pb.Position.Seconds())
	timing := fmt.Sprintf("%d:%02d  /  %s", elapsed/60, elapsed%60, pb.Track.FormatDuration())
	right := []string{accent.Render(meter + "  " + name), a.repeatIndicator() + dim.Render(timing)}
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
			hint += "    1–0  Scenes"
		}
		if w >= 100 && a.viz.Style() != "Mariposa" {
			hint += "    b  Mariposa"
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
	pb := a.livePlayback()
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	if pb.Track == nil {
		msg := components.SpectrumMark(th) + "\n\n" + dim.Render("Play a track to start listening") + "\n\n" + dim.Render("Esc  Back     P  Plex")
		return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, msg)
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
		if w >= 70 && a.artwork.NativeGraphics() {
			headerH = min(8, h/7+1)
		}
	}
	sceneH := h - headerH - lyricsH - 1 - padding*2
	scene := a.viz.View(th, w, sceneH)
	lines := []string{strings.Repeat("\n", padding) + a.sceneHeader(pb, headerH), scene}
	if lyricsH > 0 {
		text := a.reading(min(90, w-4), lyricsH)
		block := lipgloss.NewStyle().MaxWidth(w - 2).MaxHeight(lyricsH).Render(text)
		lines = append(lines, lipgloss.Place(w, lyricsH, lipgloss.Center, lipgloss.Center, block))
	}
	hint := "Esc  Back    f  Scene only    l  Lyrics"
	if w >= 60 {
		hint += "    [ ]  Sync"
	}
	if w >= 84 {
		hint += "    Space  Play / pause"
	}
	if a.lyrics.Synced && (a.config.LyricLines != 0 || a.config.LyricOffset != 0) && w >= 110 {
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
