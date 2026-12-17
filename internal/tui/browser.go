// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI library browser
// ## Date Created: 2026-12-12
// ## Description: Draw the musicGUI-matched navigation sidebar, stage, library, sleeve, right Queue/Lyrics panel, and transport.

package tui

import (
	"fmt"
	"math"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/studio"
	"github.com/iamteedoh/musicTUI/internal/theme"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
)

func (a App) content(w, h int) string {
	th := a.theme
	var viewContent string
	switch a.view {
	case model.ViewPlex:
		viewContent = a.plexView(w, h)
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
		toolbar := a.activeLyrics().SyncToolbar(th, w, a.config.LyricOffset, a.config.LyricLines)
		if h >= 5 {
			viewContent = toolbar + "\n\n" + a.reading(w, h-2)
		} else {
			viewContent = a.reading(w, h)
		}
	case model.ViewQueue:
		if a.isStreaming() && a.studio.live.list.music() {
			viewContent = a.streamQueueView(w, h)
		} else {
			viewContent = a.queueView(w, h)
		}
	case model.ViewMix:
		viewContent = a.mixView(w, h)
	case model.ViewEqualizer:
		viewContent = a.equalizerView(w, h, a.focus == model.FocusContent)
	case model.ViewSettings:
		viewContent = a.settings.View(th, a.config, w, h)
	case model.ViewHelp:
		viewContent = a.help.View(th, w, h)
	case model.ViewImport:
		viewContent = a.importv.View(th, w, h)
	default:
		if isStudioView(a.view) {
			viewContent = a.studioView(w, h)
		} else {
			viewContent = lipgloss.NewStyle().
				Foreground(th.FgMuted).Italic(true).
				Render("  Coming soon...")
		}
	}

	return viewContent
}

func (a App) featuredTrack() *model.Track {
	if a.isStreaming() {
		return a.activePlayback().Track
	}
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
	default:
		if isStudioView(a.view) && a.studio != nil {
			var it *studio.Item
			if a.studio.episodeView != nil {
				it = a.studio.episodeView
			} else if a.studio.previewItem != nil {
				it = a.studio.previewItem
			} else {
				rows := a.studio.rows
				if a.view == model.ViewYouTube && !a.studio.ytShowingRes {
					rows = a.studio.ytShelfItems()
				}
				if a.studio.cursor >= 0 && a.studio.cursor < len(rows) {
					it = &rows[a.studio.cursor]
				}
			}
			if it != nil {
				t := model.Track{
					ID:       it.ID,
					Name:     it.Title,
					Duration: time.Duration(it.MS) * time.Millisecond,
					Artists:  []model.Artist{{Name: it.Detail}},
					Album:    &model.AlbumRef{Name: it.Album, ImageURL: it.Art},
				}
				return &t
			}
		}
	}
	return nil
}

// Debounce arrow-key repeats so scrolling doesn't fetch a cover per row.
func (a *App) previewCover() tea.Cmd {
	if a.isStreaming() {
		return nil
	}
	t := a.featuredTrack()
	if cmd := a.restoreEditedCover(t); cmd != nil {
		return cmd
	}
	if a.playback.Track != nil && !a.resumePending {
		return nil
	}
	url, album := "", ""
	if t != nil && t.Album != nil {
		url, album = t.CoverURL(), t.Album.Name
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
		if url == "" {
			a.viz.SetCover(a.artwork)
		}
		return nil
	}
	a.artwork.SetAlbumInfo(album, t.ArtistNames())
	if strings.HasPrefix(url, "/media-art/") && a.studio != nil {
		return studioCoverCmd(a.artwork, a.studio.ensureCatalog(), url)
	}
	if t.PlexPart != "" {
		return plexCoverCmd(a.artwork, c, url)
	}
	return FetchArtworkCmd(a.artwork, url)
}

func (a App) sleeve(col, row, w, h int, compact bool) string {
	a.cache.artVisible = true
	key := fmt.Sprintf("%s/%d,%d/%dx%d/%t/%d", a.theme.Name, col, row, w, h, compact, a.artwork.Revision())
	return a.cache.art.get(key, func() string {
		a.artwork.SetOrigin(col, row)
		sleeve := a.artwork.Sleeve(a.theme, w, h, compact)
		// Stage the upload with the first frame containing its cells.
		if a.out != nil {
			a.out.Queue(a.artwork.TakeOOB())
		}
		return sleeve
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
		return accent.Render(" Queue is empty") + "\n\n" + dim.Render(" Press Esc to browse music.\n On a song, press a to add it,\n A to add the list, or Z to shuffle.")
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
		qHint := " J/K Move   d Remove   s Shuffle   c Clear"
		if _, ok := a.editablePlexTrack(); ok {
			qHint = " J/K Move   e Edit   d Remove   s Shuffle   c Clear"
		}
		rows = append(rows, dim.Render(ansi.Truncate(qHint, w, "…")), "")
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
	if a.resumePending && !a.isStreaming() {
		return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, lipgloss.NewStyle().Foreground(a.theme.Accent).Bold(true).Render("Space   Resume listening"))
	}
	if a.isStreaming() {
		b := a.studio.live
		if b.item.Live || (b.item.Kind != "youtube" && b.item.Kind != "soundcloud") {
			return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, lipgloss.NewStyle().Foreground(a.theme.FgMuted).Italic(true).Render("Lyrics are unavailable for this source."))
		}
	}
	pos, motion := a.activeLyricTimes()
	return a.activeLyrics().ViewAt(a.theme, w, h, pos, motion)
}

// The mouse target for the Queue and Lyrics tabs moves with the cover.
func (a App) sleeveHeight(w, h int) int {
	if h < 15 {
		return 0 // beside the credit, instead of above it
	}
	aspect := components.CellAspect(a.cellW, a.cellH)
	rows := min(components.MaxSleeveRows, int(math.Round(float64(w-2)/aspect)), h/2)
	if a.showLyrics && a.view != model.ViewLyrics && h < 24 {
		rows = min(rows, max(0, h-11))
	}
	if rows < 4 {
		return 0
	}
	return rows
}

// Single-column players and short side panels share the same compact sleeve.
func (a App) compactSleeve(col, row, w, h int) ([]string, int) {
	cols := min(w/3, a.artwork.SleeveWidth(h))
	return fitRows(a.sleeve(col, row, cols, h, true), cols, h), w - cols
}

func besideCover(cover, text []string, textWidth int) []string {
	start := (len(cover) - len(text)) / 2
	for i := range cover {
		if j := i - start; j >= 0 && j < len(text) {
			cover[i] += text[j]
		} else {
			cover[i] += strings.Repeat(" ", textWidth)
		}
	}
	return cover
}

// Keep the song list at a constant size while the right listening panel updates.
// Mirrors musicGUI's <aside> with sleeve + track title + Queue | Lyrics tabs!
func (a App) listening(col, row, w, h int) string {
	th, t := a.theme, a.featuredTrack()
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	title := lipgloss.NewStyle().Foreground(th.Fg).Bold(true)
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	center := func(s string, width int) string {
		return lipgloss.PlaceHorizontal(width, lipgloss.Center, ansi.Truncate(s, max(4, width-2), "…"))
	}

	// Effective side tab: mirror musicGUI (when viewing Lyrics center, show Queue;
	// when viewing Queue center, show Lyrics; otherwise use rightTab / showLyrics).
	sideLyrics := a.rightTab == 1
	if a.view == model.ViewLyrics {
		sideLyrics = false
	} else if a.view == model.ViewQueue {
		sideLyrics = true
	}

	// Sleeve starts at top of right column (so row is exact for Kitty & Sixel!).
	artH := a.sleeveHeight(w, h)
	lines := []string{}
	textW := w
	var thumbnail []string
	if artH > 0 {
		lines = fitRows(a.sleeve(col, row, w, artH, false), w, artH)
		if h > 16 {
			lines = append(lines, "")
		}
	} else {
		thumbnail, textW = a.compactSleeve(col, row, w, 3)
	}
	if t == nil {
		lines = append(lines, center(accent.Render("musicTUI"), textW), center(dim.Render(a.version), textW))
	} else {
		lines = append(lines, center(title.Render(t.Name), textW), center(accent.Render(t.ArtistNames()), textW))
		if t.Album != nil && (h >= 17 || thumbnail != nil) {
			lines = append(lines, center(dim.Render(t.Album.Name), textW))
		}
	}
	if thumbnail != nil {
		lines = besideCover(thumbnail, lines, textW)
	}

	// Queue | Lyrics tab header: clean underlined bold-accent typography
	// without heavy pill boxes; subtle row tint only when right panel owns focus.
	if h-len(lines) >= 6 {
		activeTab := lipgloss.NewStyle().Foreground(th.Accent).Bold(true).Underline(true)
		if a.focus == model.FocusRight {
			c := th.Controls()
			activeTab = lipgloss.NewStyle().Foreground(th.Accent).Background(c.RowBg).Bold(true)
		}
		qLbl, lLbl := lipgloss.NewStyle().Foreground(th.FgMuted).Render("Queue"), lipgloss.NewStyle().Foreground(th.FgMuted).Render("Lyrics")
		active := func(label string) string {
			if a.focus == model.FocusRight {
				label = " ▸ " + label + " "
			} else if components.Monochrome() {
				label = "[" + label + "]"
			}
			return activeTab.Render(label)
		}
		if sideLyrics {
			lLbl = active("Lyrics")
		} else {
			qLbl = active("Queue")
		}
		tabs := qLbl + dim.Render("  ╱  ") + lLbl
		rule := lipgloss.NewStyle().Foreground(th.Border).Render(strings.Repeat("─", max(0, (w-lipgloss.Width(tabs)-6)/2)))
		lines = append(lines, "", lipgloss.PlaceHorizontal(w, lipgloss.Center, rule+"  "+tabs+"  "+rule))
	}

	if a.playback.Track == nil && !a.isStreaming() {
		if t == nil && h-len(lines) >= 4 {
			message := "Select a song to see its lyrics"
			if !sideLyrics {
				message = "Press a on a song to queue it"
			}
			lines = append(lines, "", center(dim.Render(message), w))
		}
		if t != nil && a.focus != model.FocusSidebar && a.actions == nil {
			lines = append(lines, "", center(dim.Render("Enter  Play selection"), w))
		}
		return strings.Join(lines, "\n")
	}

	left := h - len(lines)
	if left < 3 {
		return strings.Join(lines, "\n")
	}

	if sideLyrics {
		if a.showLyrics {
			if left >= 5 && a.activeLyrics().Synced {
				lines = append(lines, a.activeLyrics().SyncToolbar(th, w, a.config.LyricOffset, a.config.LyricLines))
				left--
			}
			lines = append(lines, fitRows(a.reading(w, left), w, left)...)
		} else {
			lines = append(lines, "", center(dim.Render("Lyrics hidden · l to show"), w))
		}
		return strings.Join(lines, "\n")
	}

	// Queue tab (with optional compact visualizer above when browsing non-Home views)
	if a.view != model.ViewHome && !a.resumePending && left >= 10 {
		vizH := min(6, left/3)
		if vizH >= 3 {
			lines = append(lines, fitRows(a.viz.View(th, w, vizH), w, vizH)...)
			left -= vizH
		}
	}
	if left >= 4 {
		lines = append(lines, "")
		if a.isStreaming() && a.studio.live.list.music() {
			lines = append(lines, a.streamQueueView(w, left-1))
		} else {
			lines = append(lines, a.queueView(w, left-1))
		}
	}
	return strings.Join(lines, "\n")
}

// The tab bar drops secondary details on small terminals. Keep repeat
// beside the playback time so it is visible at every supported width.
func (a App) shuffleIndicator() string {
	on := a.queue.Shuffle
	if a.isStreaming() && a.studio.live.list.music() {
		on = a.studio.live.list.shuffle
	}
	if !on {
		return ""
	}
	return lipgloss.NewStyle().Foreground(a.theme.Accent).Bold(true).Render("s Shuffle") + "  "
}

func (a App) repeatIndicator(compact bool) string {
	rep := a.queue.Repeat
	if a.isStreaming() && a.studio.live.list.music() {
		rep = a.studio.live.list.repeat
	}
	if rep == model.RepeatOff {
		return ""
	}
	prefix := "r Repeat "
	if compact {
		prefix = "r "
	}
	return lipgloss.NewStyle().Foreground(a.theme.Accent).Bold(true).
		Render(prefix+strings.ToLower(rep.String())) + "  "
}

func (a App) playbackBar(pb model.PlaybackState, width int) string {
	return a.playbackBarAt(pb, width, (a.width-width)/2, a.browserSeekRow())
}

// Both layouts use the same interpolated playback position as the elapsed
// time. Quantize only at the final drawing step, never to whole columns.
func (a App) playbackBarAt(pb model.PlaybackState, width, x, y int) string {
	if width <= 0 {
		return ""
	}
	if pb.Track == nil || pb.Track.Duration <= 0 || (a.isStreaming() && a.studio.live.item.Live) {
		return lipgloss.NewStyle().Foreground(a.theme.Border).Render(strings.Repeat("─", width))
	}
	fraction := float64(min(max(0, pb.Position), pb.Track.Duration)) / float64(pb.Track.Duration)
	position := int(math.Round(fraction * float64((width-1)*components.PlayheadSteps)))
	if a.out != nil && !a.modal.Active && !a.themePicker.Active {
		style := a.artwork.Style()
		bar, command := a.cache.slider.Pixels(a.theme, style, a.termBg, a.cellW, a.cellH, x+1, y+1, width, position)
		if style == components.StyleKitty {
			a.out.Queue(command)
		} else if style == components.StyleSixel {
			a.cache.inlineSlider = command
		}
		if bar != "" {
			return bar
		}
	}
	key := fmt.Sprintf("%s/%d/%d", a.theme.Name, width, position)
	return a.cache.progress.get(key, func() string {
		return components.PlaybackBar(a.theme, width, position, a.cellW)
	})
}

func (a App) browserSeekRow() int {
	if a.height >= 28 {
		return a.height - 4
	}
	return a.height - 3
}

func (a App) playbackTiming(stamp string, width int) string {
	shuffle, repeat := a.shuffleIndicator(), a.repeatIndicator(false)
	dim := lipgloss.NewStyle().Foreground(a.theme.FgDim)
	if lipgloss.Width(shuffle+repeat+stamp) > width {
		stamp, _, _ = strings.Cut(stamp, "  /  ")
	}
	if shuffle != "" && lipgloss.Width(shuffle+repeat+stamp) > width {
		shuffle = lipgloss.NewStyle().Foreground(a.theme.Accent).Bold(true).Render("s  ")
	}
	if lipgloss.Width(shuffle+repeat+stamp) > width {
		repeat = a.repeatIndicator(true)
	}
	return shuffle + repeat + dim.Render(stamp)
}

func (a App) transport(pb model.PlaybackState, w int) string {
	th := a.theme
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	if pb.Track == nil {
		if a.queue.Repeat != model.RepeatOff || a.queue.Shuffle {
			return components.StatusBar(dim.Render(" s  Shuffle    r  Repeat"), a.playbackTiming("", w-10), w, th)
		}
		if a.focus == model.FocusRight {
			return dim.Render(" Esc  Back to music")
		}
		if a.focus == model.FocusSidebar {
			return " " + accent.Render("↑ ↓") + "  " + dim.Render("Browse") + "     " + accent.Render("Enter") + "  " + dim.Render("Open")
		}
		return " " + dim.Render("←  Sidebar    →  Queue    Ctrl+T  Themes")
	}
	icon := "▶"
	if !pb.IsPlaying {
		icon = "Ⅱ"
	}
	if a.status == "Loading track..." || (a.isStreaming() && a.studio.live.buffering) {
		icon = "◌"
	}
	if a.resumePending && !a.isStreaming() {
		icon = "Space  Resume"
	}
	name := pb.Track.Name
	if artist := pb.Track.ArtistNames(); artist != "" {
		name += "  ·  " + artist
	}
	pos := int(pb.Position.Seconds())
	stamp := fmt.Sprintf("%d:%02d  /  %s", pos/60, pos%60, pb.Track.FormatDuration())
	if a.isStreaming() && a.studio.live.item.Live {
		stamp = "● LIVE"
	}
	right := a.playbackTiming(stamp, w-12) + " "
	if a.resumePending && !a.isStreaming() && w-lipgloss.Width(right) < 22 {
		icon = "Ⅱ"
	}
	maxTitleW := max(6, w-lipgloss.Width(right)-lipgloss.Width(icon)-5)
	shown := marqueeText(name, maxTitleW, a.marqueeTick)
	left := " " + accent.Render(icon) + "  " + lipgloss.NewStyle().Foreground(th.Fg).Bold(true).Render(shown)
	return components.StatusBar(left, right, w, th)
}

func paneRail(title string, w int, active bool, th theme.Theme) string {
	if w <= 0 {
		return ""
	}
	style := lipgloss.NewStyle().Foreground(th.Border)
	labelStyle := lipgloss.NewStyle().Foreground(th.FgMuted)
	prefix := ""
	if active {
		style = lipgloss.NewStyle().Foreground(th.Accent)
		labelStyle = lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
		prefix = "▸ "
	}
	lbl := ansi.Truncate(title, max(2, w-lipgloss.Width(prefix)-2), "…")
	head := style.Render(prefix) + labelStyle.Render(lbl) + " "
	rem := max(0, w-lipgloss.Width(head))
	if rem < 5 {
		return head + style.Render(strings.Repeat("─", rem))
	}
	end := lipgloss.NewStyle().Foreground(th.Border)
	if !active {
		return head + end.Render(strings.Repeat("─", rem-1)+"┈")
	}
	return head + style.Render("━━") + lipgloss.NewStyle().Foreground(th.AccentDim).Render("━━") +
		end.Render(strings.Repeat("─", rem-5)) + style.Render("◆")
}

func (a App) centerPaneTitle() string {
	if a.actions != nil {
		return "ACTIONS"
	}
	if a.edit.clear {
		return "CLEAR QUEUE"
	}
	if a.focus == model.FocusRight && a.view != model.ViewHelp {
		if a.isStreaming() && a.studio.live.list.music() {
			return "STREAM QUEUE"
		}
		return "QUEUE"
	}
	if a.eqFocused {
		return "NOW PLAYING · EQUALIZER"
	}
	switch a.view {
	case model.ViewHome:
		return "NOW PLAYING"
	case model.ViewPlex:
		return "PLEX MUSIC"
	case model.ViewLibrary:
		return "LIKED SONGS"
	case model.ViewPlaylists:
		return "PLAYLISTS"
	case model.ViewSearch:
		return "SEARCH"
	case model.ViewLyrics:
		return "LYRICS"
	case model.ViewQueue:
		return "QUEUE"
	case model.ViewMix:
		return "DJ AUTOMIX"
	case model.ViewEqualizer:
		return "EQUALIZER"
	case model.ViewRadio:
		return "RADIO"
	case model.ViewPodcasts:
		return "PODCASTS"
	case model.ViewYouTube:
		return "YOUTUBE MUSIC"
	case model.ViewSoundCloud:
		return "SOUNDCLOUD"
	case model.ViewIHeart:
		return "IHEART RADIO"
	case model.ViewPandora:
		return "PANDORA"
	case model.ViewTidal:
		return "TIDAL"
	case model.ViewImport:
		return "IMPORT"
	case model.ViewSettings:
		return "SETTINGS"
	case model.ViewHelp:
		return "SHORTCUTS"
	default:
		return "MUSIC"
	}
}

func (a App) sidebarVisible(setup bool) bool {
	return a.width >= 112 && !setup && a.view != model.ViewHelp && !a.config.HideSidebar
}

// Use the same column widths for drawing and mouse hit testing.
func (a App) browserColumns() (pad, gap, sidebarW, leftW, rightW int) {
	w := a.width
	pad, gap = 1, 3
	if w >= 110 {
		pad, gap = 3, 5
	} else if w >= 80 {
		pad, gap = 2, 4
	}
	inner := w - 2*pad
	setup := a.view == model.ViewPlex && a.plex.stage != plexBrowse

	// Wide layout (>= 112 cols): collapsible left sidebar (toggled with F for Focus mode)
	if a.sidebarVisible(setup) {
		sidebarW = 21
	}
	if w >= 80 && !setup && a.view != model.ViewHelp && !a.config.HideSidePanel {
		if sidebarW > 0 {
			rightW = min(44, inner*30/100)
		} else {
			rightW = min(48, inner*34/100)
		}
	}
	leftW = inner
	if sidebarW > 0 {
		leftW -= sidebarW + 4 // 21 + 4-col clean whitespace gutter
	}
	if rightW > 0 {
		leftW -= rightW + gap
	}
	if leftW < 24 && rightW > 0 {
		rightW = 0
		leftW = inner
		if sidebarW > 0 {
			leftW -= sidebarW + 4
		}
	}

	return
}

func (a App) browserView() string {
	w, h := a.width, a.height
	pb := a.activePlayback()
	pad, gap, sidebarW, leftW, rightW := a.browserColumns()
	inner := w - 2*pad
	top := 2
	if h >= 28 {
		top = 3
	}
	bodyH := a.bodyHeight()
	setup := a.view == model.ViewPlex && a.plex.stage != plexBrowse

	var center string
	var body []string
	if a.actions != nil {
		center = a.actionView(leftW, bodyH)
	} else if a.focus == model.FocusRight && a.view != model.ViewHelp {
		if a.isStreaming() && a.studio.live.list.music() {
			center = a.streamQueueView(leftW, bodyH)
		} else {
			center = a.queueView(leftW, bodyH)
		}
	} else if a.view == model.ViewHome {
		body = a.nowPlayingRows(leftW, bodyH, top+1)
	} else if rightW == 0 && !setup && a.view != model.ViewHelp && a.showLyrics && pb.Track != nil && a.view != model.ViewLyrics && bodyH >= 10 {
		lh := min(9, bodyH/3)
		center = strings.Join(fitRows(a.content(leftW, bodyH-lh-1), leftW, bodyH-lh-1), "\n") + "\n\n" + a.reading(leftW, lh)
	} else {
		center = a.content(leftW, bodyH)
	}

	if body == nil {
		body = fitRows(center, leftW, bodyH)
	}
	var navRows, right []string

	// Open whitespace gutters between columns (borderless framing, no harsh pipes).
	if sidebarW > 0 {
		key := fmt.Sprintf("%s/%d/%v/%v/%d/%s", a.theme.Name, bodyH, a.view, a.focus, a.sidebar.Selected, a.config.HiddenSources)
		nav := a.cache.nav.get(key, func() string {
			return strings.Join(fitRows(a.sidebar.View(a.theme, a.view, a.focus == model.FocusSidebar, sidebarW, bodyH), sidebarW, bodyH), "\n")
		})
		navRows = strings.Split(nav, "\n")
	}

	if rightW > 0 {
		x := pad + leftW + gap + 1
		if sidebarW > 0 {
			x += sidebarW + 4
		}
		right = fitRows(a.listening(x, top+1, rightW, bodyH), rightW, bodyH)
	}

	margin := strings.Repeat(" ", pad)
	lines := make([]string, top, h)
	lines[top-2] = a.titleBar()
	// Hairline section headers above each active column with open whitespace gutters.
	if top >= 2 && !setup && a.view != model.ViewHelp {
		title := a.centerPaneTitle()
		key := fmt.Sprintf("%s/%d/%d/%d/%s/%v/%d/%t", a.theme.Name, sidebarW, leftW, rightW, title, a.focus, a.rightTab, a.view == model.ViewQueue)
		lines[top-1] = a.cache.rail.get(key, func() string {
			rail := ""
			if sidebarW > 0 {
				rail += paneRail("MENU", sidebarW, a.focus == model.FocusSidebar, a.theme) + "    "
			}
			centerActive := a.focus == model.FocusContent || (a.focus == model.FocusRight && rightW == 0)
			rail += paneRail(title, leftW, centerActive, a.theme)
			if rightW > 0 {
				rightTitle := "QUEUE · LYRICS"
				if a.rightTab == 1 || a.view == model.ViewQueue {
					rightTitle = "LYRICS · QUEUE"
				}
				rail += strings.Repeat(" ", gap) + paneRail(rightTitle, rightW, a.focus == model.FocusRight, a.theme)
			}
			return margin + rail
		})
	}
	// Compose each row in one allocation. The visualizer can carry many
	// kilobytes of ANSI sequences, even on a modest terminal.
	rightGap := strings.Repeat(" ", gap)
	for i, l := range body {
		var nav, gutter, space, aside string
		if navRows != nil {
			nav, gutter = navRows[i], "    "
		}
		if right != nil {
			space, aside = rightGap, right[i]
		}
		lines = append(lines, margin+nav+gutter+l+space+aside)
	}
	if h >= 22 {
		lines = append(lines, "")
	}
	progress := a.playbackBar(pb, inner)
	footer := a.footer(inner, pb, setup)
	if note := a.feedback(inner); note != "" {
		if h >= 22 {
			lines[len(lines)-1] = margin + note
		} else {
			// Keep the playhead visible through a seek on short screens.
			footer = note
		}
	}
	lines = append(lines, margin+progress, margin+a.transport(pb, inner))
	if h >= 28 {
		lines = append(lines, "")
	}
	lines = append(lines, margin+footer)
	output := strings.Join(lines, "\n")
	if a.themePicker.Active {
		output = components.Overlay(output, a.themePicker.View(a.theme, a.termBg, w, h), w, h)
	} else if a.modal.Active {
		output = components.Overlay(output, a.modal.View(a.theme, w, h), w, h)
	}
	return output
}
