// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI library browser
// ## Date Created: 2026-12-12
// ## Description: Draw the navigation, library, sleeve, queue and transport.

package tui

import (
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
)

func (a App) content(w, h int) string {
	th := a.theme
	var viewContent string
	switch a.view {
	case model.ViewPlex:
		viewContent = a.plexView(w, h)
	case model.ViewHome:
		a.home.Plex = a.plex.profile.Library.Title
		a.home.Version = a.version
		viewContent = a.home.View(th, w, h)
	case model.ViewLibrary:
		if a.client == nil && len(a.library.Tracks) == 0 {
			viewContent = " Ctrl+L  Connect Spotify for Liked Songs"
		} else {
			viewContent = a.library.View(th, w, h)
		}
	case model.ViewSearch:
		viewContent = a.search.View(th, w, h)
		if a.client == nil && a.search.Results == nil {
			viewContent += "\n\n Ctrl+L  Connect Spotify\n P then /  Search Plex Music"
		}
	case model.ViewPlaylists:
		viewContent = a.playlistsView(w, h)
	case model.ViewLyrics:
		viewContent = a.reading(w, h)
	case model.ViewSettings:
		viewContent = a.settings.View(th, a.config, w, h)
	case model.ViewHelp:
		viewContent = a.help.View(th, w, h)
	case model.ViewImport:
		viewContent = a.importv.View(th, w, h)
	default:
		viewContent = lipgloss.NewStyle().
			Foreground(th.FgMuted).Italic(true).
			Render("  Coming soon...")
	}

	return viewContent
}
func (a App) featuredTrack() *model.Track {
	if a.playback.Track != nil {
		return a.playback.Track
	}
	if a.focus == model.FocusRight && a.queueCursor >= 0 && a.queueCursor < a.queue.Len() {
		return &a.queue.Tracks[a.queueCursor]
	}
	switch a.view {
	case model.ViewPlex:
		if a.plex.stage == plexBrowse {
			return a.plex.list.SelectedTrack()
		}
	case model.ViewLibrary:
		return a.library.SelectedTrack()
	case model.ViewPlaylists:
		return a.activeLists().SelectedTrack()
	case model.ViewSearch:
		_, item := a.search.SelectedItem()
		if t, ok := item.(model.Track); ok {
			return &t
		}
	}
	return nil
}

// Debounce arrow-key repeats so scrolling doesn't fetch a cover per row.
func (a *App) previewCover() tea.Cmd {
	if a.playback.Track != nil && !a.resumePending {
		return nil
	}
	t := a.featuredTrack()
	url, album := "", ""
	if t != nil && t.Album != nil {
		url, album = t.Album.ImageURL, t.Album.Name
	}
	if url != a.previewTarget {
		a.previewTarget = url
		a.previewAt = time.Now()
		return nil
	}
	if url == a.previewURL || time.Since(a.previewAt) < 150*time.Millisecond {
		return nil
	}
	c := a.plex.client
	if a.resumePending || a.focus == model.FocusRight {
		c = a.queuePlex
	}
	if t != nil && t.PlexPart != "" && c == nil {
		return nil
	}
	a.previewURL = url
	if !a.artwork.LoadURL(url) {
		return nil
	}
	a.artwork.SetAlbumInfo(album, t.ArtistNames())
	if t.PlexPart != "" {
		return plexCoverCmd(c, url)
	}
	return FetchArtworkCmd(url)
}

func (a App) sleeve(col, row, w, h int, compact bool) string {
	key := fmt.Sprintf("%s/%d,%d/%dx%d/%t/%s", a.theme.Name, col, row, w, h, compact, a.artwork.Signature())
	return a.cache.art.get(key, func() string {
		a.artwork.SetOrigin(col, row)
		a.cache.artRows = ""
		return a.artwork.Sleeve(a.theme, w, h, compact)
	})
}

// Pad rows by terminal cells. Native artwork uses zero-width combining
// marks on its placeholder cells, so slicing bytes would corrupt images.
func fitRows(s string, w, h int) []string {
	rows := strings.SplitN(s, "\n", h+1)
	out := make([]string, h)
	for i := range out {
		line := ""
		if i < len(rows) {
			line = rows[i]
		}
		n := lipgloss.Width(line)
		if n > w {
			line = ansi.Truncate(line, w, "…")
			n = lipgloss.Width(line)
		}
		out[i] = line + strings.Repeat(" ", max(0, w-n))
	}
	return out
}

func (a App) queueView(w, h int) string {
	th := a.theme
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	if a.edit.clear {
		lines := []string{accent.Render(" Clear the queue?"), "", dim.Render(" This leaves saved playlists alone."), "", " y   Stop and clear all songs"}
		if a.playback.Track != nil {
			lines = append(lines, " k   Keep only the current song")
		}
		lines = append(lines, " Esc Cancel")
		return strings.Join(lines, "\n")
	}
	if a.queue.IsEmpty() {
		return accent.Render(" Queue is empty") + "\n\n" + dim.Render(" Press Esc to browse music.\n On a song, press a to add it\n or A to add the whole list.")
	}
	focused := a.focus == model.FocusRight
	cursor := max(0, a.queue.Index)
	heading := " Queue"
	hint := "Q Open"
	if focused {
		cursor = a.queueCursor
		hint = fmt.Sprintf("%d / %d ", cursor+1, a.queue.Len())
		heading = fmt.Sprintf(" Queue    %d upcoming", a.queue.Len()-a.queue.Index-1)
	}
	rows := []string{components.StatusBar(accent.Render(heading), dim.Render(hint), w, th)}
	if focused {
		rows = append(rows, dim.Render(" J/K Move   d Remove   c Clear"), "")
	}
	// Size the number for the entire queue so crossing 99 or 999 never
	// shifts the titles. Reserve the clock before dividing the text area.
	digits := max(2, len(fmt.Sprint(a.queue.Len())))
	sourceW := 0
	if focused && w >= 45 {
		sourceW = 9
	}
	textW := w - (digits + 6) - sourceW - components.TrackTimeWidth
	artistW := 0
	if textW >= 18 {
		artistW = textW * 42 / 100
	}
	titleW := textW - artistW
	details := func(artist, source, duration string) string {
		return components.TrackCell(artist, artistW) + components.TrackCell(source, sourceW) + components.TrackTime(duration)
	}
	if h-len(rows) >= 5 {
		header := fmt.Sprintf("    %*s  ", digits, "#") + components.TrackCell("TITLE", titleW) + details("ARTIST", "SOURCE", "TIME")
		rows = append(rows, lipgloss.NewStyle().Foreground(th.FgMuted).Bold(true).Render(header))
	}
	count := max(1, h-len(rows))
	// The compact preview shows what's next. In the editor only the
	// highlight moves until it crosses the page boundary.
	start := cursor
	if focused {
		start = components.PageStart(cursor, count)
	}
	for i := start; i < min(a.queue.Len(), start+count); i++ {
		t := a.queue.Tracks[i]
		marker := "  "
		style := lipgloss.NewStyle().Foreground(th.Fg)
		detail := dim
		if i < a.queue.Index {
			style = dim
		}
		if i == a.queue.Index {
			marker = "▶ "
			if !a.playback.IsPlaying {
				marker = "Ⅱ "
			}
			style = accent
			detail = accent
		}
		if focused && i == cursor {
			if i == a.queue.Index {
				marker = "›" + strings.TrimSpace(marker)
			} else {
				marker = "› "
			}
			colors := th.Controls()
			style = style.Foreground(colors.RowFg).Background(colors.RowBg).Bold(true)
			detail = dim.Foreground(colors.RowDetail).Background(colors.RowBg)
			if i == a.queue.Index {
				style = style.Foreground(colors.RowMark)
			}
		}
		prefix := fmt.Sprintf(" %s %*.2d  ", marker, digits, i+1)
		source := "Spotify"
		if t.PlexPart != "" {
			source = "Plex"
		}
		name := style.Render(prefix + components.TrackCell(t.Name, titleW))
		rows = append(rows, name+detail.Render(details(t.ArtistNames(), source, t.FormatDuration())))
	}
	return strings.Join(rows, "\n")
}

func (a App) reading(w, h int) string {
	if a.resumePending {
		return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, lipgloss.NewStyle().Foreground(a.theme.Accent).Bold(true).Render("Space   Resume listening"))
	}
	pos := a.lyricPosition()
	return a.lyrics.ViewAt(a.theme, w, h, pos, pos+(a.livePlayback().Position-a.playback.Position).Milliseconds())
}

// Keep the song list at a constant size while the listening area changes.
func (a App) listening(col, row, w, h int) string {
	th, t := a.theme, a.featuredTrack()
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	title := lipgloss.NewStyle().Foreground(th.Fg).Bold(true)
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	center := func(s string) string {
		return lipgloss.PlaceHorizontal(w, lipgloss.Center, ansi.Truncate(s, w-2, "…"))
	}
	artH := min(22, (w-2)/2, h/2)
	if a.showLyrics && a.view != model.ViewLyrics && h < 24 {
		artH = min(artH, max(0, h-11))
	}
	if artH < 4 {
		artH = 0
	}
	lines := []string{}
	if artH > 0 {
		lines = fitRows(a.sleeve(col, row, w, artH, false), w, artH)
		if h > 16 {
			lines = append(lines, "")
		}
	}

	if t == nil {
		lines = append(lines, center(accent.Render("musicTUI")), center(dim.Render(a.version)))
	} else {
		lines = append(lines, center(title.Render(t.Name)), center(accent.Render(t.ArtistNames())))
		if t.Album != nil && h >= 17 {
			lines = append(lines, center(dim.Render(t.Album.Name)))
		}
	}
	if a.playback.Track == nil {
		if t != nil && a.focus != model.FocusSidebar && a.actions == nil {
			lines = append(lines, "", center(dim.Render("Enter  Play selection")))
		}
		return strings.Join(lines, "\n")
	}
	left := h - len(lines)
	lyricH := 0
	if a.showLyrics && a.view != model.ViewLyrics && left >= 4 {
		lyricH = min(11, max(3, left*2/3))
		if left <= 8 {
			lyricH = left - 1
		}
	}
	vizH := min(9, left-lyricH-1)
	if vizH >= 3 && !a.resumePending {
		lines = append(lines, fitRows(a.viz.View(th, w, vizH), w, vizH)...)
	}
	if lyricH > 0 {
		lines = append(lines, "")
		lines = append(lines, fitRows(a.reading(w, lyricH), w, lyricH)...)
	}
	if n := h - len(lines) - 1; n >= 4 && !a.queue.IsEmpty() && a.focus != model.FocusRight {
		lines = append(lines, "", a.queueView(w, n))
	}
	return strings.Join(lines, "\n")
}

// The tab bar drops secondary details on small terminals. Keep repeat
// beside the playback time so it is visible at every supported width.
func (a App) repeatIndicator() string {
	if a.queue.Repeat == model.RepeatOff {
		return ""
	}
	return lipgloss.NewStyle().Foreground(a.theme.Accent).Bold(true).
		Render("r Repeat "+strings.ToLower(a.queue.Repeat.String())) + "  "
}

func (a App) transport(pb model.PlaybackState, w int) string {
	th := a.theme
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	if pb.Track == nil {
		if a.queue.Repeat != model.RepeatOff {
			return components.StatusBar(dim.Render(" r  Change repeat"), a.repeatIndicator(), w, th)
		}
		if a.focus == model.FocusRight {
			return dim.Render(" Esc  Back to music")
		}
		if a.focus == model.FocusSidebar {
			return " " + accent.Render("← →") + "  " + dim.Render("Browse") + "     " + accent.Render("Enter") + "  " + dim.Render("Open")
		}
		return " " + dim.Render("←  Navigation    →  Queue")
	}
	icon := "▶"
	if !pb.IsPlaying {
		icon = "Ⅱ"
	}
	if a.status == "Loading track..." {
		icon = "◌"
	}
	if a.resumePending {
		icon = "Space  Resume"
	}
	name := pb.Track.Name
	if artist := pb.Track.ArtistNames(); artist != "" {
		name += "  ·  " + artist
	}
	pos := int(pb.Position.Seconds())
	stamp := fmt.Sprintf("%d:%02d  /  %s", pos/60, pos%60, pb.Track.FormatDuration())
	right := a.repeatIndicator() + dim.Render(stamp+" ")
	if a.resumePending && w-lipgloss.Width(right) < 22 {
		icon = "Ⅱ"
	}
	left := " " + accent.Render(icon) + "  " + lipgloss.NewStyle().Foreground(th.Fg).Bold(true).Render(ansi.Truncate(name, w-lipgloss.Width(right)-lipgloss.Width(icon)-5, "…"))
	return components.StatusBar(left, right, w, th)
}

func (a App) browserView() string {
	w, h := a.width, a.height
	pb := a.livePlayback()
	pad, gap := 1, 3
	if w >= 110 {
		pad, gap = 3, 5
	}
	inner := w - 2*pad
	top := 2
	if h >= 28 {
		top = 3
	}
	bodyH := h - top - 3
	if h >= 28 {
		bodyH-- // separate the transport from the global shortcuts
	}
	if h >= 22 {
		bodyH--
	}
	setup := a.view == model.ViewPlex && a.plex.stage != plexBrowse
	rightW, leftW := 0, inner
	if w >= 80 && !setup && a.view != model.ViewHelp {
		rightW = min(70, inner*38/100)
		leftW = inner - rightW - gap
	}
	var left string
	if a.actions != nil {
		left = a.actionView(leftW, bodyH)
	} else if a.focus == model.FocusRight && a.view != model.ViewHelp {
		left = a.queueView(leftW, bodyH)
	} else if rightW == 0 && !setup && a.view != model.ViewHelp && a.showLyrics && pb.Track != nil && a.view != model.ViewLyrics && bodyH >= 10 {
		lh := min(9, bodyH/3)
		left = strings.Join(fitRows(a.content(leftW, bodyH-lh-1), leftW, bodyH-lh-1), "\n") + "\n\n" + a.reading(leftW, lh)
	} else {
		left = a.content(leftW, bodyH)
	}
	body := fitRows(left, leftW, bodyH)
	if rightW > 0 {
		x := pad + leftW + gap + 1
		right := fitRows(a.listening(x, top+1, rightW, bodyH), rightW, bodyH)
		for i := range body {
			body[i] += strings.Repeat(" ", gap) + right[i]
		}
	}
	margin := strings.Repeat(" ", pad)
	lines := make([]string, top)
	lines[top-2] = a.titleBar()
	for _, l := range body {
		lines = append(lines, margin+l)
	}
	if h >= 22 {
		lines = append(lines, "")
	}
	progress := ""
	if pb.Track != nil && pb.Track.Duration > 0 {
		progress = a.theme.GradientProgress(min(inner, max(0, int(float64(inner)*float64(pb.Position)/float64(pb.Track.Duration)))), inner)
	}
	if note := a.feedback(inner); note != "" {
		if h >= 22 {
			lines[len(lines)-1] = margin + note
		} else {
			progress = note
		}
	}
	lines = append(lines, margin+progress, margin+a.transport(pb, inner))
	if h >= 28 {
		lines = append(lines, "")
	}
	lines = append(lines, margin+a.footer(inner, pb, setup))
	output := strings.Join(lines, "\n")
	if a.modal.Active {
		output = components.Overlay(output, a.modal.View(a.theme, w, h), w, h)
	}
	if rightW > 0 {
		a.repaintSixelIfClobbered(output)
	}
	return output
}
