// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI reading and navigation tests
// ## Date Created: 2026-12-12
// ## Description: Exercise lyric handoff, word wrapping and artist selection.

package components

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/iamteedoh/musicTUI/internal/lyrics"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/theme"
)

func TestCueHandoffKeepsThePreviewInPlace(t *testing.T) {
	l := NewLyrics()
	l.SetLyrics(lyrics.Parse("[00:00]First\n[00:02]\n[00:02]Second\n[00:04]Third"), "id")
	render := func(ms, motion int64) []string {
		f := ansi.Strip(l.ViewAt(theme.Nord(), 41, 7, ms, motion))
		if strings.Contains(f, "♪") {
			t.Fatal("zero-duration cue occupied a row")
		}
		return strings.Split(f, "\n")
	}
	before := render(1999, 2110)
	if !strings.Contains(before[0], "› First ‹") || !strings.Contains(before[1], "Second") {
		t.Fatal("animation advanced cue")
	}
	at := render(2000, 2000)
	if !strings.Contains(at[1], "› Second ‹") || strings.Index(at[1], "Second")-2 != strings.Index(before[1], "Second") {
		t.Fatal("highlight moved preview text")
	}
	if !strings.Contains(render(2000, 2180)[1], "› Second ‹") || !strings.Contains(render(2400, 2400)[1], "› Second ‹") {
		t.Fatal("page moved after the cue")
	}
	if !strings.Contains(render(1050, 1050)[0], "› First ‹") {
		t.Fatal("seek left stale focus")
	}
}

func TestWrappedLyricKeepsBreaksThroughTheCue(t *testing.T) {
	l := NewLyrics()
	l.SetLyrics(lyrics.Parse("[00:00]Intro\n[00:03]<00:03>Quiet <00:04>東京 <00:05>satellites\n[00:07]End"), "id")
	var before string
	for _, ms := range []int64{2999, 3000, 4000, 5000} {
		rows := strings.Split(ansi.Strip(l.View(theme.Nord(), 18, 11, ms)), "\n")
		var shape []string
		for _, row := range rows {
			if ansi.StringWidth(row) > 18 {
				t.Fatalf("line overflows %q", row)
			}
			if strings.Contains(row, "Quiet") || strings.Contains(row, "東京") || strings.Contains(row, "satellites") {
				shape = append(shape, strings.Trim(row, " ›‹"))
			}
		}
		if len(shape) < 2 {
			t.Fatal("missing wrapped lyric")
		}
		if ms == 2999 {
			before = strings.Join(shape, "/")
		} else if strings.Join(shape, "/") != before {
			t.Fatalf("changed wrap at %d", ms)
		}
	}
}

func TestSearchKeepsSelectionVisibleAndRestoresArtist(t *testing.T) {
	s := NewSearch()
	r := model.SearchResults{PrimaryType: "artist", Artists: make([]model.Artist, 30), Albums: []model.Album{{Name: "First album"}}, Tracks: []model.Track{{Name: "Right song"}}}
	r.Artists[24].Name = "Selected artist"
	s.SetResults(r)
	s.SelectedResult = 24
	s.Loading = true
	for _, h := range []int{6, 10, 22} {
		frame := ansi.Strip(s.View(theme.Nord(), 52, h))
		if len(strings.Split(frame, "\n")) > h || !strings.Contains(frame, "Selected artist") {
			t.Fatalf("selection clipped or cleared at %d rows", h)
		}
	}
	s.PushResults(model.SearchResults{Albums: r.Albums}, "Albums")
	if !s.PopResults() || s.SelectedResult != 24 {
		t.Fatal("lost artist on back")
	}
	s.SelectedResult = 31
	if kind, _ := s.SelectedItem(); kind != "track" || s.TrackIndex() != 0 {
		t.Fatal("queued the wrong track from mixed results")
	}
}

func TestLyricsHoldPageUntilNextCue(t *testing.T) {
	l := NewLyrics()
	l.SetLyrics(lyrics.Parse("[00:00]One\n[00:01]Two\n[00:02]Three\n[00:03]Four\n[00:04]Five\n[00:05]Six"), "song")
	for _, ms := range []int64{0, 1000, 2666, 2667, 2999, 3000, 4000, 4667, 4999, 5000, 5999, 2999, 0} {
		// Even if the animation clock has crossed the boundary, the page
		// stays put until playback itself reports the new line.
		lines := strings.Split(ansi.Strip(l.ViewAt(theme.Nord(), 28, 3, ms, ms+150)), "\n")
		start := 0
		if ms >= 3000 {
			start = 2
		}
		if ms >= 5000 {
			start = 4
		}
		for j, row := range lines {
			if start+j >= len(l.Lines) {
				if strings.TrimSpace(row) != "" {
					t.Fatal("extra cue")
				}
				continue
			}
			if !strings.Contains(row, l.Lines[start+j].Text) || strings.Contains(row, "›") != (int(ms/1000) == start+j) {
				t.Fatalf("unexpected page at %d: %v", ms, lines)
			}
		}
	}
}

func TestLyricsTurnNearMiddleAndKeepFinishedLines(t *testing.T) {
	l := NewLyrics()
	l.SetLyrics(lyrics.Parse("[00:00]One\n[00:02]Two\n[00:04]Three\n[00:06]Four\n[00:08]Five\n[00:10]Six\n[00:12]Seven\n[00:14]Eight\n[00:16]Nine"), "song")
	frame := func(ms int64) string {
		return ansi.Strip(l.ViewAt(theme.Nord(), 40, 11, ms, ms+150))
	}
	before := frame(10000)
	if !strings.Contains(strings.Split(before, "\n")[10], "› Six ‹") || frame(11350) != before || frame(11999) != before {
		t.Fatal("last line moved before its cue ended")
	}
	at := strings.Split(frame(12000), "\n")
	if !strings.Contains(at[4], "Six") || !strings.Contains(at[6], "› Seven ‹") || !strings.Contains(at[8], "Eight") {
		t.Fatalf("missing context around the new line: %v", at)
	}
	if frame(11999) != before {
		t.Fatal("seeking back did not restore the previous page")
	}
}

func TestWordTimingKeepsNativeOffsetsAndEstimatesOnlyUntimedWords(t *testing.T) {
	l := NewLyrics()
	l.SetLyrics(lyrics.Parse("[00:00]<00:00.00>First <00:01.64>second\n[00:02]Hello 東京 again\n[00:05]End"), "test")
	if len(l.Lines[0].Words) != 2 || l.Lines[0].Words[1].TimeMs != 1640 {
		t.Fatal("replaced native timestamp")
	}
	w := l.Lines[1].Words
	if len(w) != 3 || w[1].TimeMs <= 0 || w[1].TimeMs >= w[2].TimeMs || w[2].TimeMs >= 3000 || l.Lines[1].Text[w[1].Start:w[2].Start] != "東京 " {
		t.Fatal("invalid estimated offsets")
	}
	before := ansi.Strip(l.View(theme.Nord(), 40, 9, 4900))
	if !strings.Contains(before, "› Hello 東京 again ‹") || strings.Contains(before, "› End") {
		t.Fatal("word timing changed line timing")
	}
}

func TestPageTurnNeverDropsWrappedCurrentCue(t *testing.T) {
	l := NewLyrics()
	l.SetLyrics(lyrics.Parse("[00:00]Alpha\n[00:02]Beta\n[00:04]Longer words that will wrap\n[00:06]Delta\n[00:08]Echo\n[00:10]Foxtrot"), "test")
	for _, h := range []int{3, 4, 5, 6, 9} {
		var previous string
		for ms := int64(0); ms < 12000; ms += 100 {
			frame := ansi.Strip(l.View(theme.Nord(), 22, h, ms))
			if ms%2000 != 0 && frame != previous {
				t.Fatalf("wrapped page changed mid-line at %d, height %d", ms, h)
			}
			previous = frame
			first := strings.Fields(l.Lines[ms/2000].Text)[0]
			if !strings.Contains(frame, "› "+first) || strings.Count(frame, "›") != 1 || len(strings.Split(frame, "\n")) != h {
				t.Fatalf("missing cue at %d, height %d: %q", ms, h, frame)
			}
		}
	}
}
