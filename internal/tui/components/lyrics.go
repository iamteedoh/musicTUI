package components

import (
	"fmt"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamteedoh/musicTUI/internal/lyrics"
	"github.com/iamteedoh/musicTUI/internal/theme"
	"github.com/lucasb-eyer/go-colorful"
)

type lyricPages struct {
	width, height, gap int
	first, begin       []int
	parts              [][]string
}

var nextLyricRevision atomic.Uint64

type Lyrics struct {
	pages        *lyricPages
	Revision     uint64
	Lines        []lyrics.LyricLine
	PlainText    string
	TrackID      string // which track these lyrics are for
	Synced       bool
	Loading      bool
	Error        string
	LineInterval int64     // typical spacing in milliseconds, calculated once per song
	ScrollPos    int       // for manual scrolling of plain lyrics
	Cursor       int       // selected line index when manually browsing synced lyrics
	ManualUntil  time.Time // pause auto-centering while user scrolls (3s, matches musicGUI)
}

func NewLyrics() Lyrics {
	return Lyrics{}
}

func (l *Lyrics) SetLyrics(result *lyrics.Result, trackID string) {
	l.pages = &lyricPages{}
	l.Revision = nextLyricRevision.Add(1)
	l.TrackID = trackID
	l.Loading = false
	l.Error = ""
	l.ScrollPos = 0
	l.Cursor = 0
	l.ManualUntil = time.Time{}
	l.LineInterval = 0
	if result == nil || (!result.Synced && result.Plain == "") {
		l.Lines = nil
		l.PlainText = ""
		l.Synced = false
		return
	}
	// Some servers send a break and the next line at the same instant.
	// The zero-duration break should never take up a preview row.
	l.Lines = make([]lyrics.LyricLine, 0, len(result.Lines))
	for i, line := range result.Lines {
		if line.Text == "" && i+1 < len(result.Lines) && result.Lines[i+1].TimeMs == line.TimeMs {
			continue
		}
		l.Lines = append(l.Lines, line)
	}
	l.PlainText = result.Plain
	l.Synced = result.Synced
	// Keep the provider's exact word offsets. For line-only LRC, distribute
	// a bounded estimate across that cue without changing any line timestamp.
	for i, line := range l.Lines {
		if len(line.Words) == 0 && line.Text != "" {
			span := int64(0)
			if i+1 < len(l.Lines) {
				span = l.Lines[i+1].TimeMs - line.TimeMs
			}
			l.Lines[i].Words = estimatedWords(line.Text, span)
		}
	}
	// A line adjustment should move the entire track, including the final
	// cue, by a constant duration. Skip coincident translations, breaks
	// and very short fragments. A long instrumental must not set the pace.
	var gaps []int64
	for i := 1; i < len(result.Lines); i++ {
		prev, cur := result.Lines[i-1], result.Lines[i]
		ms := cur.TimeMs - prev.TimeMs
		if prev.Text != "" && cur.Text != "" && ms >= 600 && ms <= 6000 {
			gaps = append(gaps, ms)
		}
	}
	if len(gaps) > 0 {
		sort.Slice(gaps, func(i, j int) bool { return gaps[i] < gaps[j] })
		l.LineInterval = (gaps[(len(gaps)-1)/2] + gaps[len(gaps)/2]) / 2
	}
}

func (l *Lyrics) SetError(err string) {
	l.Loading = false
	l.Error = err
}

func (l *Lyrics) ScrollUp() {
	if l.ScrollPos > 0 {
		l.ScrollPos--
	}
}

func (l *Lyrics) ScrollDown() {
	if l.ScrollPos < strings.Count(l.PlainText, "\n") {
		l.ScrollPos++
	}
}

// ActiveLineIndex returns the index of the currently active synced lyric line,
// or -1 before the first cue.
func (l Lyrics) ActiveLineIndex(positionMs int64) int {
	if !l.Synced || len(l.Lines) == 0 {
		return -1
	}
	return sort.Search(len(l.Lines), func(i int) bool { return l.Lines[i].TimeMs > positionMs }) - 1
}

// MoveCursor browses synced lyric lines (holding auto-scroll for 3s, like musicGUI)
// or scrolls plain lyrics when unsynced.
func (l *Lyrics) MoveCursor(delta int, positionMs int64) {
	if !l.Synced || len(l.Lines) == 0 {
		if delta < 0 {
			l.ScrollUp()
		} else if delta > 0 {
			l.ScrollDown()
		}
		return
	}
	now := time.Now()
	if now.After(l.ManualUntil) {
		l.Cursor = max(0, l.ActiveLineIndex(positionMs))
	}
	l.Cursor = min(len(l.Lines)-1, max(0, l.Cursor+delta))
	l.ManualUntil = now.Add(3 * time.Second)
}

// SelectedLineTimeMs returns the timestamp of the currently focused lyric line
// when the user is browsing synced lyrics (for click/Enter-to-seek parity).
func (l Lyrics) SelectedLineTimeMs() (int64, bool) {
	if !l.Synced || len(l.Lines) == 0 || l.Cursor < 0 || l.Cursor >= len(l.Lines) {
		return 0, false
	}
	return l.Lines[l.Cursor].TimeMs, true
}

// ResetManualScroll immediately resumes auto-centering (e.g. after seeking).
func (l *Lyrics) ResetManualScroll() {
	l.ManualUntil = time.Time{}
}

// SyncToolbar renders musicGUI's compact timing strip above synced lyrics.
func (l Lyrics) SyncToolbar(th theme.Theme, width int, offsetMs, lineOffset int64) string {
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	if !l.Synced {
		label := "Ctrl+R Reload lyrics"
		if width < len(label) {
			label = "Ctrl+R Reload"
		}
		return lipgloss.PlaceHorizontal(width, lipgloss.Center, dim.Render(ansi.Truncate(label, width, "")))
	}
	shifted := offsetMs != 0 || lineOffset != 0
	label := fmt.Sprintf("%+d ms", offsetMs)
	if offsetMs == 0 {
		label = "0 ms"
	}
	if lineOffset != 0 {
		label += fmt.Sprintf(" · %+d lines", lineOffset)
	}
	mid := dim.Render(label)
	if shifted {
		mid = accent.Render(label)
		if lipgloss.Width(mid)+14 <= width {
			mid += accent.Render(" · \\ Reset")
		}
	}
	strip := dim.Render("[ -100ms  ") + mid + dim.Render("  +100ms ]   Ctrl+R Reload")
	if lipgloss.Width(strip) > width-2 {
		strip = dim.Render("[ ") + mid + dim.Render(" ]")
		for _, hint := range []string{"  Ctrl+R Reload", "  Ctrl+R"} {
			if lipgloss.Width(strip)+len(hint) <= width {
				strip += dim.Render(hint)
				break
			}
		}
	}
	return lipgloss.PlaceHorizontal(width, lipgloss.Center, ansi.Truncate(strip, width, "…"))
}

// CaptionView renders musicGUI's sleek two-line visualizer overlay: active lyric
// line with live word highlighting plus a dimmed preview of the upcoming line.
func (l Lyrics) CaptionView(th theme.Theme, width int, positionMs, motionMs int64) string {
	if width < 8 || !l.Synced || len(l.Lines) == 0 {
		return ""
	}
	i := l.ActiveLineIndex(positionMs)
	if i < 0 {
		return ""
	}
	cur := l.Lines[i]
	text := cur.Text
	if text == "" {
		text = "♪  ·  ♪"
	}
	maxW := max(8, width-4)
	main := ansi.Truncate(text, maxW, "…")
	var rendered string
	if len(cur.Words) > 0 && main == text {
		rendered = wordColors(th, cur, text, 0, positionMs, motionMs)
	} else {
		rendered = lipgloss.NewStyle().Foreground(th.Accent).Bold(true).Render(main)
	}
	out := lipgloss.PlaceHorizontal(width, lipgloss.Center, rendered)
	if i+1 < len(l.Lines) && l.Lines[i+1].Text != "" {
		next := lipgloss.NewStyle().Foreground(th.FgDim).Render(ansi.Truncate(l.Lines[i+1].Text, maxW, "…"))
		out += "\n" + lipgloss.PlaceHorizontal(width, lipgloss.Center, next)
	}
	return out
}

// View renders lyrics. For synced lyrics, highlights the current line
// on a fixed page selected by playback position.
func (l Lyrics) View(th theme.Theme, width, height int, positionMs int64) string {
	return l.ViewAt(th, width, height, positionMs, positionMs)
}

func (l Lyrics) ViewAt(th theme.Theme, width, height int, positionMs, motionMs int64) string {
	if width < 4 || height < 1 {
		return ""
	}
	if l.Loading {
		return lipgloss.NewStyle().Foreground(th.Accent).Render(" ◌ ") +
			lipgloss.NewStyle().Foreground(th.FgDim).Italic(true).Render("Loading lyrics...")
	}
	if l.Error != "" {
		// l.Error is already user-facing text (lyrics.UserMessage); never a
		// raw Go error. The hint row advertises the banner's two keys, in
		// the same style every other panel uses (MUS-33).
		return lipgloss.NewStyle().Foreground(th.Error).Render(" ✗ "+l.Error) + "\n " +
			RenderHints(th, []Hint{{Key: "ctrl+r", Desc: "retry"}, {Key: "esc", Desc: "dismiss"}})
	}
	if !l.Synced && l.PlainText == "" && len(l.Lines) == 0 {
		return lipgloss.NewStyle().Foreground(th.FgMuted).Italic(true).
			Render(truncate(" No lyrics  ·  Ctrl+R retry", width))
	}

	if l.Synced && len(l.Lines) > 0 {
		return l.viewSynced(th, width, height, positionMs, motionMs)
	}
	if height >= 3 {
		hint := lipgloss.NewStyle().Foreground(th.FgMuted).Render(truncate(" Plain lyrics  ·  Ctrl+R retry", width))
		return hint + "\n" + l.viewPlain(th, width, height-1)
	}
	return l.viewPlain(th, width, height)
}

// Tint changes are continuous, but a cue and its individual words always
// belong to the confirmed playhead. The animation clock cannot select text.
func blendTint(from, to lipgloss.Color, fraction float64) lipgloss.Color {
	if fraction <= 0 {
		return from
	}
	if fraction >= 1 {
		return to
	}
	a, errA := colorful.Hex(string(from))
	b, errB := colorful.Hex(string(to))
	if errA != nil || errB != nil {
		return from
	}
	return lipgloss.Color(a.BlendRgb(b, fraction*fraction*(3-2*fraction)).Hex())
}

func isVowel(r rune) bool {
	switch r {
	case 'a', 'e', 'i', 'o', 'u', 'y', 'A', 'E', 'I', 'O', 'U', 'Y',
		'á', 'é', 'í', 'ó', 'ú', 'à', 'è', 'ì', 'ò', 'ù', 'â', 'ê', 'î', 'ô', 'û', 'ä', 'ë', 'ï', 'ö', 'ü':
		return true
	}
	return false
}

// Estimate spoken/sung duration weight using syllable count (vowel groups + CJK/kana)
// and punctuation breath pauses so word highlights follow real singing cadence.
func wordWeight(field string) int64 {
	syllables := 0
	prevVowel := false
	runes := 0
	for _, r := range field {
		runes++
		if r >= 0x3040 && r <= 0x9FFF || r >= 0xAC00 && r <= 0xD7AF {
			syllables++
			prevVowel = false
			continue
		}
		v := isVowel(r)
		if v && !prevVowel {
			syllables++
		}
		prevVowel = v
	}
	if syllables == 0 {
		syllables = 1
	}
	// Trim silent trailing 'e' on multi-syllable English words (e.g., "love", "time").
	if syllables > 1 && len(field) > 2 && strings.HasSuffix(strings.ToLower(strings.TrimRight(field, ",.?!…;:\u2014-\"'")), "e") {
		syllables--
	}
	w := int64(2 + syllables*4 + min(4, runes/3))
	if strings.ContainsAny(field, ".?!…") {
		w += 5
	} else if strings.ContainsAny(field, ",;:\u2014") {
		w += 3
	}
	return w
}

func estimatedWords(text string, span int64) []lyrics.Word {
	fields := strings.Fields(text)
	if len(fields) < 2 {
		return nil
	}
	words := make([]lyrics.Word, 0, len(fields))
	at := 0
	var weight int64
	for _, field := range fields {
		at += strings.Index(text[at:], field)
		words = append(words, lyrics.Word{Start: at, TimeMs: weight})
		weight += wordWeight(field)
		at += len(field)
	}
	limit := min(int64(7500), int64(len(words))*560)
	if span <= 0 {
		span = int64(len(words)) * 340
	}
	// Leave natural phrasing/breath room at the end of a line so the final word
	// lands while it is still being sung rather than dragging into the next cue.
	usable := min(span, limit)
	if span > 600 && span <= limit {
		usable = span * 88 / 100
	}
	for i := range words {
		words[i].TimeMs = words[i].TimeMs * usable / weight
	}
	return words
}

// Draw a smooth wash across the current word, preserving UTF-8 byte
// boundaries even if the line wraps in the middle of a word.
func wordColors(th theme.Theme, line lyrics.LyricLine, part string, at int, position, motion int64) string {
	pen := lipgloss.NewStyle().Bold(true)
	active := sort.Search(len(line.Words), func(j int) bool { return line.TimeMs+line.Words[j].TimeMs > position }) - 1
	var out strings.Builder
	from := 0
	for j, word := range line.Words {
		if word.Start >= at+len(part) {
			break
		}
		end := len(part)
		if j+1 < len(line.Words) {
			end = min(end, line.Words[j+1].Start-at)
		}
		if end <= from {
			continue
		}
		color := th.FgDim
		if j < active {
			color = th.Accent
		}
		if j == active {
			elapsed := motion - line.TimeMs - word.TimeMs
			color = blendTint(th.Fg, th.Accent, float64(elapsed)/290)
		}
		out.WriteString(pen.Foreground(color).Render(part[from:end]))
		from = end
	}
	out.WriteString(pen.Foreground(th.FgDim).Render(part[from:]))
	return out.String()
}

// Break pages once for the current terminal geometry. A cue changes ink,
// never the position of another line on the same page.
func (l Lyrics) layout(width, height int) *lyricPages {
	p := l.pages
	if p == nil {
		p = &lyricPages{}
	}
	if p.width == width && p.height == height {
		return p
	}
	*p = lyricPages{width: width, height: height}
	if height >= 9 {
		p.gap = 1
	}
	used := 0
	for _, line := range l.Lines {
		text := line.Text
		if text == "" {
			text = "♪  ·  ♪"
		}
		parts := strings.Split(ansi.Wrap(text, width, ""), "\n")
		p.parts = append(p.parts, parts)
	}
	for i, parts := range p.parts {
		if i == 0 || used+len(parts) > height {
			p.first = append(p.first, i)
			start := i
			used = 0
			// Keep the new highlight near the middle instead of sending the
			// reader back to the top. Reserve space for two new cues whenever
			// possible, and only carry complete lines across the page turn.
			needed := len(parts)
			if i+1 < len(p.parts) {
				needed += p.gap + len(p.parts[i+1])
			}
			limit := min((height+p.gap)/2, height-needed)
			for start > 0 {
				carry := len(p.parts[start-1]) + p.gap
				if used+carry > limit {
					break
				}
				start--
				used += carry
			}
			p.begin = append(p.begin, start)
		}
		used += len(parts) + p.gap
	}
	p.first = append(p.first, len(l.Lines))
	return p
}

func (l Lyrics) viewSynced(th theme.Theme, width, height int, positionMs, motionMs int64) string {
	current := sort.Search(len(l.Lines), func(i int) bool { return l.Lines[i].TimeMs > positionMs }) - 1
	anchor := max(0, current)
	manualBrowse := !l.ManualUntil.IsZero() && time.Now().Before(l.ManualUntil)
	if manualBrowse && l.Cursor >= 0 && l.Cursor < len(l.Lines) {
		anchor = l.Cursor
	}
	age := motionMs - l.Lines[max(0, current)].TimeMs
	// The marker lives in a reserved gutter. A line has exactly the same
	// breaks and horizontal position before, during and after its cue.
	gutter := 2
	if width < 10 {
		gutter = 0
	}
	pages := l.layout(width-2*gutter-2, height)
	render := func(i int) []string {
		line := l.Lines[i]
		text := line.Text
		if text == "" {
			text = "♪  ·  ♪"
		}
		tint := th.FgDim
		if i < current {
			tint = th.FgMuted
		}

		switch i {
		case current:
			tint = blendTint(th.Fg, th.Accent, float64(age)/210)
		case current + 1:
			tint = blendTint(th.FgDim, th.Fg, 1-float64(line.TimeMs-motionMs)/650)
		case current - 1:
			tint = blendTint(th.Fg, th.FgMuted, float64(age)/420)
		}
		style := lipgloss.NewStyle().Foreground(tint).Bold(i == current)
		lines := make([]string, len(pages.parts[i]))
		at := 0
		for j, part := range pages.parts[i] {
			// LRC word offsets are bytes of the original UTF-8 string.
			if skip := strings.Index(text[at:], part); skip >= 0 {
				at += skip
			}
			body := style.Render(part)
			if i == current && len(line.Words) > 0 {
				body = wordColors(th, line, part, at, positionMs, motionMs)
			}
			if i == current && gutter != 0 {
				if j == 0 {
					body = style.Render("› ") + body
				} else {
					body = "  " + body
				}
				if j == len(lines)-1 {
					body += style.Render(" ‹")
				} else {
					body += "  "
				}
			} else if manualBrowse && i == l.Cursor && gutter != 0 {
				cursorStyle := lipgloss.NewStyle().Foreground(th.AccentDim).Bold(true)
				if j == 0 {
					body = cursorStyle.Render("▸ ") + body
				} else {
					body = "  " + body
				}
				if j == len(lines)-1 {
					body += cursorStyle.Render(" ↵")
				} else {
					body += "  "
				}
			}
			lines[j] = lipgloss.PlaceHorizontal(width, lipgloss.Center, body)
			at = min(len(text), at+len(part))
		}
		return lines
	}
	// Only the confirmed cue can turn the page. Word and color animations
	// may run ahead of the next playback update, but cannot move the text.
	page := sort.Search(len(pages.first), func(i int) bool { return pages.first[i] > anchor }) - 1
	start, end := pages.begin[page], pages.first[page+1]
	rows := make([]string, height)
	y := 0
	for i := start; i < end; i++ {
		y += copy(rows[y:], render(i))
		if i+1 < end {
			y += pages.gap
		}
	}
	return strings.Join(rows, "\n")
}

func (l Lyrics) viewPlain(th theme.Theme, width, height int) string {
	plainLines := strings.Split(l.PlainText, "\n")

	startIdx := l.ScrollPos
	if startIdx >= len(plainLines) {
		startIdx = len(plainLines) - 1
	}
	if startIdx < 0 {
		startIdx = 0
	}

	dimStyle := lipgloss.NewStyle().
		Foreground(th.FgDim).
		Width(width).
		Padding(0, 1)

	var out []string
	total := 0
	for i := startIdx; i < len(plainLines) && total < height; i++ {
		text := plainLines[i]
		rendered := dimStyle.Render(" " + text)
		out = append(out, rendered)
		total += lipgloss.Height(rendered)
	}

	return strings.Join(out, "\n")
}
