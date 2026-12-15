// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI audio telemetry
// ## Date Created: 2026-12-13
// ## Description: Live stereo peak dBFS meters, energy sparkline, BPM, band meters, and session timers.

package components

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamteedoh/musicTUI/internal/audio"
	"github.com/iamteedoh/musicTUI/internal/theme"
)

const telemetryTraceLen = 36

// Telemetry mirrors musicGUI's Meters module (desktop/ui/meters.js) in native TUI glyphs.
type Telemetry struct {
	song       string
	playing    bool
	since      time.Time
	listened   time.Duration
	lastSample time.Time

	leftNorm, rightNorm float64
	leftDB, rightDB     string
	bass, mids, highs   float64
	energy              float64
	bpm                 int
	trace               [telemetryTraceLen]float64
}

func NewTelemetry() *Telemetry {
	return &Telemetry{
		leftDB:  "-∞",
		rightDB: "-∞",
	}
}

// SyncPlayback updates listening timer and resets energy trace on track change.
func (t *Telemetry) SyncPlayback(playing bool, songName string) {
	now := time.Now()
	if !t.since.IsZero() {
		t.listened += now.Sub(t.since)
	}
	if playing {
		t.since = now
	} else {
		t.since = time.Time{}
	}
	t.playing = playing
	if songName != t.song {
		t.song = songName
		clear(t.trace[:])
	}
	if !playing {
		t.Sample(nil)
	}
}

// Sample ingests a spectrum snapshot at up to ~17Hz (58ms cadence, matching meters.js).
func (t *Telemetry) Sample(data *audio.SpectrumData) {
	now := time.Now()
	if data != nil && !t.lastSample.IsZero() && now.Sub(t.lastSample) < 58*time.Millisecond {
		return
	}
	t.lastSample = now
	if data == nil {
		t.leftNorm, t.rightNorm = 0, 0
		t.leftDB, t.rightDB = "-∞", "-∞"
		t.bass, t.mids, t.highs = 0, 0, 0
		t.energy = 0
		t.bpm = 0
		return
	}
	var maxL, maxR float64
	n := min(len(data.Scope), data.ScopeSize)
	for i := range n {
		l := math.Abs(float64(data.Scope[i][0]))
		r := math.Abs(float64(data.Scope[i][1]))
		if l > maxL {
			maxL = l
		}
		if r > maxR {
			maxR = r
		}
	}
	peakDB := func(v float64) (float64, string) {
		if v <= 0 {
			return 0, "-∞"
		}
		db := 20 * math.Log10(v/32768.0)
		if db < -60 {
			return 0, "-∞"
		}
		return clamp01(1.0 + db/60.0), fmt.Sprintf("%+3.0f", db)
	}
	t.leftNorm, t.leftDB = peakDB(maxL)
	t.rightNorm, t.rightDB = peakDB(maxR)
	t.bass = clamp01(float64(data.Bands.Bass))
	t.mids = clamp01(float64(data.Bands.Mids))
	t.highs = clamp01(float64(data.Bands.Highs))
	t.energy = clamp01(float64(data.Energy))
	t.bpm = int(data.BPM + 0.5)

	copy(t.trace[:telemetryTraceLen-1], t.trace[1:])
	t.trace[telemetryTraceLen-1] = t.energy
}

func formatTelemetryDuration(ms int64) string {
	if ms < 0 {
		ms = 0
	}
	if ms < 3600000 {
		return fmt.Sprintf("%d:%02d", ms/60000, (ms/1000)%60)
	}
	return fmt.Sprintf("%dh %02dm", ms/3600000, (ms/60000)%60)
}

func (t *Telemetry) listenedTotal() time.Duration {
	total := t.listened
	if !t.since.IsZero() {
		total += time.Since(t.since)
	}
	return total
}

func renderMeterBar(th theme.Theme, fill float64, width int, color lipgloss.Color) string {
	if width <= 0 {
		return ""
	}
	lit := min(width, max(0, int(math.Round(clamp01(fill)*float64(width)))))
	on := lipgloss.NewStyle().Foreground(color).Render(strings.Repeat("▰", lit))
	off := lipgloss.NewStyle().Foreground(th.ProgressBg).Render(strings.Repeat("▱", width-lit))
	return on + off
}

func renderSparkline(th theme.Theme, trace []float64, width int) string {
	if width <= 0 {
		return ""
	}
	glyphs := []rune(" ▁▂▃▄▅▆▇█")
	var b strings.Builder
	accent := lipgloss.NewStyle().Foreground(th.BorderFocused)
	start := max(0, len(trace)-width)
	for i := 0; i < width; i++ {
		idx := start + i*max(1, len(trace)-start)/width
		if idx >= len(trace) {
			idx = len(trace) - 1
		}
		v := trace[idx]
		g := min(8, max(0, int(math.Round(v*8))))
		b.WriteRune(glyphs[g])
	}
	return accent.Render(b.String())
}

// View renders the 2-row sleek audio telemetry bar matching musicGUI's #meters.
func (t *Telemetry) View(th theme.Theme, width int, queueRemainingMs int64) string {
	if width < 32 {
		return ""
	}
	dim := lipgloss.NewStyle().Foreground(th.FgMuted)
	val := lipgloss.NewStyle().Foreground(th.Fg).Bold(true)
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)

	bpmStr := "—"
	if t.bpm > 0 {
		bpmStr = fmt.Sprintf("%d", t.bpm)
	}
	remStr := "0:00"
	if queueRemainingMs > 0 {
		remStr = formatTelemetryDuration(queueRemainingMs)
	}
	sesStr := formatTelemetryDuration(t.listenedTotal().Milliseconds())
	energyPct := fmt.Sprintf("%d%%", int(math.Round(t.energy*100)))

	// Compact 2-row layout for narrow widths
	if width < 68 {
		barW := max(4, min(8, (width-38)/2))
		r1 := fmt.Sprintf(" %s %s %s  %s %s %s  %s",
			dim.Render("L"), renderMeterBar(th, t.leftNorm, barW, th.Success), dim.Render(fmt.Sprintf("%3s", t.leftDB)),
			dim.Render("R"), renderMeterBar(th, t.rightNorm, barW, th.Accent), dim.Render(fmt.Sprintf("%3s", t.rightDB)),
			accent.Render(bpmStr)+dim.Render(" BPM"),
		)
		r2 := fmt.Sprintf(" %s %s  %s %s  %s %s",
			dim.Render("Energy"), val.Render(energyPct),
			dim.Render("Left"), val.Render(remStr),
			dim.Render("Time"), val.Render(sesStr),
		)
		return ansi.Truncate(r1, width, "…") + "\n" + ansi.Truncate(r2, width, "…")
	}

	// Stack the levels and clocks in fixed columns. A change in elapsed
	// time must not shift the meters, even on hour-long queues.
	meterW := min(18, 7+(width-68)/4)
	meter := func(ch string, level float64, db string, ink lipgloss.Color) string {
		return " " + dim.Render(ch) + " " + renderMeterBar(th, level, meterW, ink) + " " + val.Render(fmt.Sprintf("%3s", db))
	}
	bandChar := func(v float64, c lipgloss.Color) string {
		g := []rune(" ▁▂▃▄▅▆▇█")[min(8, max(0, int(math.Round(v*8))))]
		return lipgloss.NewStyle().Foreground(c).Render(string(g) + string(g))
	}
	bands := bandChar(t.bass, th.Success) + bandChar(t.mids, th.Accent) + bandChar(t.highs, th.BorderFocused)
	sep := lipgloss.NewStyle().Foreground(th.Border).Render("  │  ")
	energy := dim.Render("Energy ") + val.Render(fmt.Sprintf("%3s", energyPct))
	bpm := dim.Render("BPM ") + accent.Render(fmt.Sprintf("%3s", bpmStr))
	left := dim.Render("Left ") + val.Render(remStr)
	session := dim.Render("Listening ") + val.Render(sesStr)
	row1 := meter("L", t.leftNorm, t.leftDB, th.Success) + sep + energy + sep + bpm
	row2 := meter("R", t.rightNorm, t.rightDB, th.Accent) + sep + renderSparkline(th, t.trace[:], 10) + sep + dim.Render("L·M·H ") + bands
	return ansi.Truncate(StatusBar(row1, left+" ", width, th), width, "…") + "\n" + ansi.Truncate(StatusBar(row2, session+" ", width, th), width, "…")
}
