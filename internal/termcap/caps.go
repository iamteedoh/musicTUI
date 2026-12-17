// Package termcap detects terminal capabilities by querying the terminal
// directly rather than guessing from environment variables.
package termcap

import (
	"bytes"
	"os"
	"strconv"
	"strings"
)

// Multiplexed also handles remote shells where TERM survives SSH but TMUX
// doesn't. The panes can't consume unwrapped APC, DCS or inline images.
func Multiplexed() bool {
	term := os.Getenv("TERM")
	return os.Getenv("TMUX") != "" || strings.HasPrefix(term, "screen") || strings.HasPrefix(term, "tmux")
}

// queryID is the arbitrary image id used in the kitty graphics support query;
// the terminal echoes it back in its reply.
const queryID = 4211

// Caps is what a single probe round-trip learned about the terminal.
//
// Every field is "false"/zero unless the terminal positively said otherwise,
// so a failed or skipped probe can only ever downgrade us to character art;
// never break a working setup.
type Caps struct {
	// Kitty reports support for the kitty graphics protocol (kitty, Ghostty).
	Kitty bool
	// Sixel reports support for sixel graphics, advertised as attribute 4 in
	// the Primary Device Attributes reply (Windows Terminal ≥ 1.22, WezTerm,
	// xterm -ti vt340, mintty, foot, Konsole).
	Sixel bool
	// CellW and CellH are the character cell size in pixels, needed to size a
	// sixel image to a whole number of cells. Zero when the terminal didn't
	// tell us: in which case sixel must not be used, because an image scaled
	// against a guessed cell size overflows or under-fills its panel.
	CellW, CellH int

	// Bg is the terminal's background color as "#rrggbb" (OSC 11 reply),
	// empty when the terminal didn't answer. Auto-theming uses it to pick a
	// palette that stays legible on the user's actual background (MUS-32).
	Bg string

	// Raw is the terminal's unparsed reply, for `musicTUI --caps`. Terminals
	// disagree wildly about these queries, so when artwork misbehaves the reply
	// is the only ground truth.
	Raw string
}

// RawEscaped renders Raw with control bytes shown as ^[ etc., safe to print.
func (c Caps) RawEscaped() string { return EscapeControls(c.Raw) }

// EscapeControls renders s with control bytes shown as ^[ etc., safe to print.
// Terminal replies are control-sequence soup; this is how `--caps` and the
// artwork probe show them as ground truth without re-triggering the terminal.
func EscapeControls(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == 0x1b:
			b.WriteString("^[")
		case r < 0x20 || r == 0x7f:
			b.WriteString("^" + string(rune('@'+r)))
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// query is the full probe payload: a kitty graphics support request, three
// XTWINOPS size reports, a background color request, and a Primary Device
// Attributes request last.
//
// DA1 is the fence. Every terminal answers it, and it answers *after* the
// earlier queries, so seeing the DA1 reply means any kitty/size/background
// replies that were coming have already arrived. Terminals that don't
// implement a given query simply ignore it; none of these can hang.
//
//	\x1b_G…a=q…      kitty graphics support        → \x1b_G…;OK\x1b\
//	\x1b[16t         cell size in pixels           → \x1b[6;<h>;<w>t
//	\x1b[14t         text area size in pixels      → \x1b[4;<h>;<w>t
//	\x1b[18t         text area size in cells       → \x1b[8;<rows>;<cols>t
//	\x1b]11;?…       background color              → \x1b]11;rgb:<r>/<g>/<b>\x1b\ (or BEL)
//	\x1b[c           primary device attributes     → \x1b[?<a>;<b>;…c
const query = "\x1b_Gi=" + "4211" + ",a=q,t=d,f=32,s=1,v=1;AAAAAA==\x1b\\" +
	"\x1b[16t\x1b[14t\x1b[18t\x1b]11;?\x1b\\\x1b[c"

// parseKittyReply reports whether buf contains kitty's positive graphics-support
// reply: an APC "G" response carrying ";OK". Terminals that don't implement the
// kitty graphics protocol ignore the query entirely and never emit an APC-G, so
// this is an unambiguous yes/no; unlike sniffing $TERM / $TERM_PROGRAM, which
// misidentifies Ghostty on Linux (MUS-20).
func parseKittyReply(buf []byte) bool {
	// A reply for a different image, a partial APC or an unrelated ";OK"
	// elsewhere in the buffer must not enable placeholder characters.
	for _, part := range strings.Split(string(buf), "\x1b_G")[1:] {
		reply, _, complete := strings.Cut(part, "\x1b\\")
		keys, status, _ := strings.Cut(reply, ";")
		if complete && status == "OK" && strings.Contains(","+keys+",", ",i="+strconv.Itoa(queryID)+",") {
			return true
		}
	}
	return false
}

// parseSixelReply reports whether the DA1 reply advertises sixel graphics.
//
// DA1 looks like ESC [ ? 62 ; 4 ; 22 c; a semicolon-separated attribute list
// where the literal attribute "4" means sixel. Matching must be on whole
// parameters: "14" (or "4" inside "64") is not sixel support.
func parseSixelReply(buf []byte) bool {
	params, ok := da1Params(buf)
	if !ok {
		return false
	}
	for _, p := range params {
		if p == "4" {
			return true
		}
	}
	return false
}

// da1Params extracts the parameter list from a DA1 reply (ESC [ ? … c).
func da1Params(buf []byte) ([]string, bool) {
	s := string(buf)
	start := strings.Index(s, "\x1b[?")
	if start < 0 {
		return nil, false
	}
	end := strings.IndexByte(s[start:], 'c')
	if end < 0 {
		return nil, false
	}
	return strings.Split(s[start+3:start+end], ";"), true
}

// csiParams finds a CSI reply of the form ESC [ <lead> ; a ; b t and returns
// (a, b). Used for the XTWINOPS size reports, which all share that shape.
func csiParams(buf []byte, lead string) (int, int, bool) {
	s := string(buf)
	prefix := "\x1b[" + lead + ";"
	start := strings.Index(s, prefix)
	if start < 0 {
		return 0, 0, false
	}
	rest := s[start+len(prefix):]
	end := strings.IndexByte(rest, 't')
	if end < 0 {
		return 0, 0, false
	}
	parts := strings.Split(rest[:end], ";")
	if len(parts) != 2 {
		return 0, 0, false
	}
	a, err1 := strconv.Atoi(parts[0])
	b, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || a <= 0 || b <= 0 {
		return 0, 0, false
	}
	return a, b, true
}

// parseCellSize derives the pixel size of one character cell.
//
// Preferred source is XTWINOPS 16 (ESC[6;h;wt), which reports it directly.
// Terminals that don't implement 16 often implement 14 (text area in pixels)
// and 18 (text area in cells); dividing gives the same answer. Returns (0, 0)
// when neither is available, which disables sixel rather than guessing.
func parseCellSize(buf []byte) (w, h int) {
	if ch, cw, ok := csiParams(buf, "6"); ok {
		return cw, ch
	}
	pxH, pxW, okPx := csiParams(buf, "4")
	rows, cols, okCells := csiParams(buf, "8")
	if !okPx || !okCells {
		return 0, 0
	}
	return exactCellSize(pxW, pxH, cols, rows)
}

func exactCellSize(pxW, pxH, cols, rows int) (w, h int) {
	// The division is only meaningful when the pixel size is exactly the cell
	// grid. Some terminals answer CSI 14 t with the *window* size, padding and
	// all, which inflates every cell by a pixel or two; enough for the image
	// to overflow the cells reserved for it and spill across the panel. An
	// inexact division is a tell that we're dividing the wrong rectangle, so
	// treat the cell size as unknown and fall back to character art.
	if pxW <= 0 || pxH <= 0 || cols <= 0 || rows <= 0 || pxW%cols != 0 || pxH%rows != 0 {
		return 0, 0
	}
	return pxW / cols, pxH / rows
}

// parseBgReply extracts the background color from an OSC 11 reply.
//
// The reply is ESC ] 11 ; rgb:<r>/<g>/<b> terminated by BEL or ST (ESC \),
// where each channel is 1 to 4 hex digits scaled over its own width; kitty and
// most modern terminals answer 16-bit ("rgb:1e1e/1e1e/2626"). Some terminals
// answer rgba: with an alpha channel we ignore. Returns "#rrggbb", or "" when
// the reply is absent or malformed; auto-theming then falls back to dark,
// so a silent terminal can never make things worse than today.
func parseBgReply(buf []byte) string {
	s := string(buf)
	start := strings.Index(s, "\x1b]11;")
	if start < 0 {
		return ""
	}
	rest := s[start+len("\x1b]11;"):]
	end := strings.IndexAny(rest, "\x07\x1b")
	if end < 0 {
		return ""
	}
	spec := strings.ToLower(rest[:end])
	switch {
	case strings.HasPrefix(spec, "rgba:"):
		spec = spec[len("rgba:"):]
	case strings.HasPrefix(spec, "rgb:"):
		spec = spec[len("rgb:"):]
	default:
		return ""
	}
	parts := strings.Split(spec, "/")
	if len(parts) < 3 {
		return ""
	}
	var out [3]byte
	for i := 0; i < 3; i++ {
		p := parts[i]
		if len(p) < 1 || len(p) > 4 {
			return ""
		}
		v, err := strconv.ParseUint(p, 16, 32)
		if err != nil {
			return ""
		}
		// Scale an n-digit channel to 8 bits: ffff→ff, fff→ff, f→ff.
		max := uint64(1)<<(4*len(p)) - 1
		out[i] = byte((v*255 + max/2) / max)
	}
	return "#" + hexByte(out[0]) + hexByte(out[1]) + hexByte(out[2])
}

func hexByte(b byte) string {
	const digits = "0123456789abcdef"
	return string([]byte{digits[b>>4], digits[b&0xf]})
}

// parseCaps turns a raw probe reply into Caps.
func parseCaps(buf []byte) Caps {
	c := Caps{
		Kitty: parseKittyReply(buf),
		Sixel: parseSixelReply(buf),
		Bg:    parseBgReply(buf),
		Raw:   string(buf),
	}
	c.CellW, c.CellH = parseCellSize(buf)
	// A sixel image must be sized in whole pixels against a known cell; without
	// that we cannot place it correctly, so treat sixel as unsupported.
	if c.CellW <= 0 || c.CellH <= 0 {
		c.Sixel = false
	}
	return c
}

// indexDA1Terminator returns the index of the DA1 reply's terminating 'c'
// (after an ESC [ ? introducer), or -1 if not yet present.
func indexDA1Terminator(buf []byte) int {
	start := bytes.Index(buf, []byte("\x1b[?"))
	if start < 0 {
		return -1
	}
	for i := start + 3; i < len(buf); i++ {
		if buf[i] == 'c' {
			return i
		}
	}
	return -1
}

// SupportsKittyGraphics reports kitty-graphics support only. Retained as the
// narrow question MUS-20 introduced; callers wanting the full picture (sixel,
// cell size) should use Detect.
func SupportsKittyGraphics() bool { return Detect().Kitty }
