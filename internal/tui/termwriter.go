package tui

import (
	"bytes"
	"os"
	"sync"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// TermWriter serializes every byte that reaches the terminal, and sequences
// graphics payloads with the frame that displays them.
//
// Bubble Tea flushes frames from its own goroutine under its own mutex. Kitty
// and sixel payloads are written out of band, because they carry image data
// that must not be diffed or truncated like view content. With two
// unsynchronized writers on one file descriptor, a sixel DCS payload could
// interleave with a frame (tearing), or land BEFORE the frame that blanks the
// cells it occupies: whereupon the frame promptly erased it. That is why the
// artwork flickered, showed torn bands, or vanished entirely (MUS-29).
//
// Sixel and iTerm2 paint after the frame blanks their cells. Kitty binds
// a virtual placement to the frame's placeholders. Keep each complete
// write under one lock so no other frame can interleave.
//
// It embeds *os.File because Bubble Tea type-asserts its output to term.File to
// read the terminal size: a plain io.Writer wrapper would silently disable
// resize handling.
type TermWriter struct {
	*os.File

	mu sync.Mutex
	// Startup queries can be written after View has queued a cover but
	// before the renderer switches to the screen that owns the image.
	awaitAltScreen bool
	// pending is the staged payload; atomic records that it must render
	// together with the frame rather than merely after it (see QueueAtomic).
	pending  []byte
	atomic   bool
	queuedAt time.Time
}

// Synchronized output: DEC private mode 2026, "BSU/ESU". Between these the
// terminal parses as usual but renders NOTHING, then applies the whole batch
// as one atomic update.
//
// This is what stops a CURSOR-POSITIONED cover (sixel, iTerm2) flickering.
// Painting one is inherently two steps: the frame blanks the cells (destroying
// the pixels on them), then the payload paints them back. A terminal refreshes
// on its own clock, so it is free to draw the screen in between; and it does:
// the artwork blinked out every time a lyric advanced, because the lyrics panel
// keeps the active line centered, so ALL of its lines change and Bubble Tea
// rewrites every line the cover sits on (MUS-30). Inside a synchronized update
// the blank state is never rendered, so there is nothing to see.
//
// It is deliberately NOT used for kitty payloads. Kitty placeholders are text
// cells the terminal redraws the image from itself, so no frame can blank them
// and there is no gap to hide; while an image transmit is ~1 MB, and holding a
// terminal's render back for a megabyte to arrive buys nothing and costs
// whatever that terminal does when a synchronized update overruns. Wrap only
// what needs wrapping; QueueAtomic is how a caller says so.
//
// Unsupported modes are ignored by definition, so terminals without it are no
// worse off than before. A terminal that does support it must also time the
// update out (the spec requires it), so a write that dies between BSU and ESU
// cannot wedge the screen.
const (
	beginSyncUpdate = "\x1b[?2026h"
	endSyncUpdate   = "\x1b[?2026l"
)

func NewTermWriter(f *os.File) *TermWriter { return &TermWriter{File: f} }

// Write emits p (a rendered frame), then any staged graphics, in one write.
//
// A payload staged by QueueAtomic additionally wraps the pair in a
// synchronized update: the frame's erase and the image's repaint have to reach
// the terminal as one indivisible unit, or the erase is visible on its own.
// Group multiline text redraws too, so a list and its selection are presented
// together. Keep single control writes and large kitty transfers unwrapped.
func (t *TermWriter) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.awaitAltScreen {
		if !bytes.Contains(p, []byte(ansi.SetModeAltScreenSaveCursor)) {
			return t.File.Write(p)
		}
		t.awaitAltScreen = false
	}
	syncFrame := t.atomic || (len(t.pending) == 0 && bytes.Contains(p, []byte("\r\n")))
	insert := len(p)
	if syncFrame {
		// Bubble Tea v2 already synchronizes frames on terminals that
		// advertise mode 2026. These sequences do not nest. Insert a
		// cursor-positioned repaint just before the existing end marker.
		// Kitty uploads stay outside the pair.
		if end := bytes.LastIndex(p, []byte(endSyncUpdate)); end >= 0 && bytes.Contains(p[:end], []byte(beginSyncUpdate)) {
			syncFrame = false
			insert = end
		}
	}
	if !syncFrame && len(t.pending) == 0 {
		return t.File.Write(p)
	}

	buf := make([]byte, 0, len(beginSyncUpdate)+len(p)+len(t.pending)+len(endSyncUpdate))
	if syncFrame {
		buf = append(buf, beginSyncUpdate...)
	}
	buf = append(buf, p[:insert]...)
	buf = append(buf, t.pending...)
	buf = append(buf, p[insert:]...)
	if syncFrame {
		buf = append(buf, endSyncUpdate...)
	}
	if _, err := t.File.Write(buf); err != nil {
		return 0, err
	}
	t.sentLocked()
	// Report only the frame bytes: the caller handed us p, not the wrapper.
	return len(p), nil
}

// Queue stages graphics escapes for the moment after the next frame.
func (t *TermWriter) Queue(seq string) { t.queue(seq, false) }

// QueueAtomic stages graphics escapes that must render TOGETHER with the next
// frame rather than merely after it: an image painted at the cursor lives on
// cells that frame is about to blank, so a terminal that refreshes between the
// two shows the cover blinking. See the synchronized-update constants above.
func (t *TermWriter) QueueAtomic(seq string) { t.queue(seq, true) }

func (t *TermWriter) queue(seq string, atomic bool) {
	if seq == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.pending = append(t.pending, seq...)
	// Mixed payloads are wrapped as a whole: the atomic one sets the terms,
	// and a kitty payload inside the wrapper would merely be redundant.
	t.atomic = t.atomic || atomic
	if t.queuedAt.IsZero() {
		t.queuedAt = time.Now()
	}
}

// FlushStale writes a payload that has been waiting longer than maxAge.
//
// Normally a payload rides out on the very next frame. But Bubble Tea skips the
// write entirely when a frame is byte-identical to the last one, so on a static
// screen a queued image could wait indefinitely. If nothing has been drawn for
// maxAge, the last frame on screen is by definition the one that blanked our
// cells: so it is safe, and necessary, to paint now.
//
// No synchronized update here: that frame was rendered long ago, so this is a
// lone repaint with no erase to hide behind it.
func (t *TermWriter) FlushStale(maxAge time.Duration) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.awaitAltScreen || t.queuedAt.IsZero() || time.Since(t.queuedAt) < maxAge {
		return
	}
	_, _ = t.File.Write(t.pending)
	t.sentLocked()
}

// On a static screen Kitty can finish decoding after it has scanned the
// placeholder cells. Reassert just the final placement on the next frame
// or idle flush. A placement-only write never schedules another one.
func (t *TermWriter) sentLocked() {
	if !t.atomic {
		if i := bytes.LastIndex(t.pending, []byte("\x1b_Ga=p,")); i > 0 && bytes.Contains(t.pending[:i], []byte("\x1b_Ga=t,")) {
			t.pending = bytes.Clone(t.pending[i:])
			t.queuedAt = time.Now()
			return
		}
	}
	t.pending, t.atomic = nil, false
	t.queuedAt = time.Time{}
}
