package components

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/iamteedoh/musicTUI/internal/termcap"
	"golang.org/x/image/draw"
)

// Kitty graphics protocol: Unicode placeholder rendering.
//
// The terminal stores the image (transmitted once as PNG over an APC escape),
// and a "virtual placement" (U=1) binds it to a rectangle of rows×cols cells.
// The TUI then simply prints placeholder characters (U+10EEEE) whose
// foreground color encodes the image ID and whose combining diacritics encode
// the cell's row/column. Because the image rides on ordinary text cells, the
// Bubble Tea renderer can repaint, scroll, and diff freely; no cursor games.
//
// Used by kitty and Ghostty. Other terminals can use a cursor-positioned
// image or a drawing. See https://sw.kovidgoyal.net/kitty/graphics-protocol/

// placeholderRune is U+10EEEE, the dedicated image-placeholder codepoint.
const placeholderRune = '\U0010EEEE'

// rowColDiacritics is the ordered diacritic table from kitty's
// rowcolumn-diacritics.txt: the Nth entry marks row/column N. The grid is
// capped at len(rowColDiacritics) cells per axis (40; far above the artwork
// panel's size).
var rowColDiacritics = []rune{
	0x0305, 0x030D, 0x030E, 0x0310, 0x0312, 0x033D, 0x033E, 0x033F,
	0x0346, 0x034A, 0x034B, 0x034C, 0x0350, 0x0351, 0x0352, 0x0357,
	0x035B, 0x0363, 0x0364, 0x0365, 0x0366, 0x0367, 0x0368, 0x0369,
	0x036A, 0x036B, 0x036C, 0x036D, 0x036E, 0x036F, 0x0483, 0x0484,
	0x0485, 0x0486, 0x0487, 0x0592, 0x0593, 0x0594, 0x0595, 0x0597,
}

// maxKittyGridDim is the largest placeholder grid we can address per axis.
func maxKittyGridDim() int { return len(rowColDiacritics) }

// MaxSleeveRows is the largest cover shown beside the player.
const MaxSleeveRows = 18

// A cell's actual aspect ratio depends on the font and line spacing. Fit
// to the pixel rectangle, rounding the shorter dimension up to a whole
// cell so a fractional column never costs a row of image detail.
func kittyGrid(srcW, srcH, cols, rows, cellW, cellH int) (int, int) {
	if cellW <= 0 || cellH <= 0 {
		return kittyGridSize(srcW, srcH, cols, rows)
	}
	cols = min(maxKittyGridDim(), max(1, cols))
	rows = min(maxKittyGridDim(), max(1, rows))
	ratio := float64(srcW) * float64(cellH) / (float64(srcH) * float64(cellW))
	return min(cols, int(math.Ceil(float64(rows)*ratio))), min(rows, int(math.Ceil(float64(cols)/ratio)))
}

// A terminal sampling isolated pixels from a large original loses thin
// strokes and creates moiré. Keep 1.5 samples per pixel of the largest
// sleeve so a second, fractional resize in the terminal stays crisp.
// Use the same transmission across resizes and fullscreen transitions.
func kittyCover(img image.Image, cellW, cellH int) image.Image {
	if cellW <= 0 || cellH <= 0 || img.Bounds().Empty() {
		return img
	}
	b := img.Bounds()
	scale := 1.5 * min(float64(maxKittyGridDim()*cellW)/float64(b.Dx()), float64(MaxSleeveRows*cellH)/float64(b.Dy()))
	return reduceCover(img, scale)
}

// Filter large source images once in the loader. A resize should only need
// to sample a small preview when drawing a cover in terminal cells.
func reduceCover(img image.Image, scale float64) image.Image {
	if scale >= 1 {
		return img
	}
	b := img.Bounds()
	w := max(1, int(math.Round(float64(b.Dx())*scale)))
	h := max(1, int(math.Round(float64(b.Dy())*scale)))
	// Halve large originals in stages so the bilinear samples cover
	// neighboring pixels without a full-size floating-point buffer.
	for {
		nw, nh := max(w, (b.Dx()+1)/2), max(h, (b.Dy()+1)/2)
		out := image.NewRGBA(image.Rect(0, 0, nw, nh))
		draw.ApproxBiLinear.Scale(out, out.Bounds(), img, b, draw.Src, nil)
		if nw == w && nh == h {
			return out
		}
		img, b = out, out.Bounds()
	}
}

func encodeKittyCover(img image.Image, url string, cellW, cellH int) string {
	cover := kittyCover(img, cellW, cellH)
	id := kittyImageID(url)
	tx, stats, err := kittyTransmit(id, cover, 2)
	if err != nil {
		artworkDebugf("kitty: png encode FAILED for %s; falling back to block art: %v", url, err)
		return ""
	}
	artworkDebugf("kitty: encoded id=%d src=%dx%d pixels=%dx%d png=%dB b64=%d chunks=%d url=%s",
		id, img.Bounds().Dx(), img.Bounds().Dy(), cover.Bounds().Dx(), cover.Bounds().Dy(), stats.PNGBytes, stats.B64Chars, stats.Chunks, url)
	return tx
}

// kittyGridSize fits a srcW×srcH image into a charW×charH box of character
// cells when pixel dimensions are unknown, assuming a 1:2 cell aspect and
// capping the grid at the size of the diacritic table.
// Shared by renderPlaceholders and the artwork probe, so the probe asks the
// terminal for exactly the grid the app would.
func kittyGridSize(srcW, srcH, charW, charH int) (cols, rows int) {
	scale := float64(srcW) / float64(charW)
	if s := float64(srcH) / float64(charH*2); s > scale {
		scale = s
	}
	cols = int(float64(srcW) / scale)
	rows = int(float64(srcH) / scale / 2)
	if cols < 1 {
		cols = 1
	}
	if rows < 1 {
		rows = 1
	}
	if max := maxKittyGridDim(); cols > max {
		cols = max
	}
	if max := maxKittyGridDim(); rows > max {
		rows = max
	}
	return cols, rows
}

// ArtworkStyle selects how the artwork panel renders the cover.
type ArtworkStyle int

const (
	// StyleBlocks draws with quadrants, fractional blocks and shades.
	StyleBlocks ArtworkStyle = iota
	// StyleBraille: colored braille over painted backgrounds; higher
	// spatial detail, visible dot texture. Opt-in for those who prefer it.
	StyleBraille
	// StyleKitty: the actual image via kitty-graphics Unicode placeholders.
	StyleKitty
	// StyleSixel: the actual image via a sixel DCS payload. Real pixels for
	// terminals that don't implement kitty graphics; Windows Terminal,
	// WezTerm, xterm, mintty, foot, Konsole (MUS-29).
	StyleSixel
	// StyleITerm2: the actual image via iTerm2's native OSC 1337 File=
	// protocol, sized in cells. iTerm2 answers the kitty probe but renders
	// no placeholders, and reports no usable cell size for sixel (MUS-30).
	StyleITerm2
	// StyleMosaic fits a mix of solid shapes and fine dot patterns to the
	// cover. This is the default on terminals without an image protocol.
	StyleMosaic
)

// String names the style the way MUSICTUI_ARTWORK spells it.
func (s ArtworkStyle) String() string {
	switch s {
	case StyleMosaic:
		return "mosaic"
	case StyleBraille:
		return "braille"
	case StyleKitty:
		return "kitty"
	case StyleSixel:
		return "sixel"
	case StyleITerm2:
		return "iterm2"
	}
	return "blocks"
}

// DetectArtworkStyle picks the artwork renderer. MUSICTUI_ARTWORK overrides
// detection: "kitty", "sixel" and "iterm2" force the respective pixel
// protocols, "mosaic", "blocks" and "braille" force character art.
//
// A negative graphics reply and a probe that never ran are different.
// Only the latter should consult a fallback terminal name.
func DetectArtworkStyle(caps termcap.Caps) ArtworkStyle {
	style, reason := detectArtworkStyle(caps)
	artworkDebugf("style: %s (%s; probe kitty=%t sixel=%t; lipgloss profile=%s)",
		style, reason, caps.Kitty, caps.Sixel, ColorProfileName())
	return style
}

// detectArtworkStyle is DetectArtworkStyle's decision tree, with the reason
// each branch was taken: that reason is exactly what an artwork bug report
// needs first, so the debug log records it.
func detectArtworkStyle(caps termcap.Caps) (ArtworkStyle, string) {
	switch strings.ToLower(os.Getenv("MUSICTUI_ARTWORK")) {
	case "mosaic":
		return StyleMosaic, "MUSICTUI_ARTWORK override"
	case "blocks":
		return StyleBlocks, "MUSICTUI_ARTWORK override"
	case "braille":
		return StyleBraille, "MUSICTUI_ARTWORK override"
	case "kitty", "hires":
		return StyleKitty, "MUSICTUI_ARTWORK override"
	case "sixel":
		if caps.CellW <= 0 || caps.CellH <= 0 {
			return StyleMosaic, "sixel requested without a measured cell size"
		}
		return StyleSixel, "MUSICTUI_ARTWORK override"
	case "iterm2", "iterm":
		return StyleITerm2, "MUSICTUI_ARTWORK override"
	}
	if termcap.Multiplexed() {
		return StyleMosaic, "tmux/screen (no graphics passthrough)"
	}
	// iTerm2 must be identified before the kitty probe is consulted: it
	// answers a=q with ";OK" (≥ 3.6) but renders no Unicode placeholders, so
	// trusting the probe leaves a blank panel (MUS-30). Its native inline
	// protocol is sized in cells, so it needs no probe result at all. Locally
	// iTerm2 always sets TERM_PROGRAM; over ssh it forwards LC_TERMINAL when
	// the server accepts LC_* (a stripped environment falls through to the
	// probe and, like Konsole over ssh, cannot be told apart from kitty).
	// A measured sixel-only reply (e.g. foot) is stronger evidence than
	// LC_TERMINAL or TERM_PROGRAM inherited from a parent shell.
	canSixel := caps.Sixel && caps.CellW > 0 && caps.CellH > 0
	if isITerm2() && (caps.Kitty || !canSixel) {
		return StyleITerm2, "iTerm2 named itself"
	}
	// Authoritative: the terminal told us it supports kitty graphics; but only
	// our renderer's dialect of it counts (see kittyPlaceholders).
	if caps.Kitty && kittyPlaceholders() {
		return StyleKitty, "terminal answered the kitty graphics query"
	}
	// Next best real-pixel path. Preferred over kitty's env heuristic below
	// because it, too, came from the terminal itself rather than a guess.
	if canSixel {
		return StyleSixel, "terminal advertised sixel (DA1 attribute 4)"
	}
	// A terminal launched from Ghostty or kitty can inherit its parent's
	// TERM_PROGRAM, GHOSTTY_RESOURCES_DIR or KITTY_WINDOW_ID.
	if caps.Raw == "" && kittyPlaceholders() {
		switch os.Getenv("TERM") {
		case "xterm-kitty", "xterm-ghostty":
			return StyleKitty, "no probe reply; dedicated TERM"
		}
	}
	return StyleMosaic, "no usable native graphics"
}

// Alacritty draws the 2×3 block characters itself. Elsewhere a missing
// font glyph would punch a rectangle into the cover. A multiplexer can
// keep the environment of a different terminal long after it detaches.
func hasSextants() bool {
	return !termcap.Multiplexed() && (os.Getenv("ALACRITTY_WINDOW_ID") != "" ||
		os.Getenv("TERM") == "alacritty" || strings.EqualFold(os.Getenv("TERM_PROGRAM"), "alacritty"))
}

// Alacritty provides sextants itself, but 2×4 blocks (octants) need a
// font. Check local fallback fonts only when they belong to the display.
// A missing or slow Fontconfig must never prevent the player from opening.
var hasOctantFont = sync.OnceValue(func() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	return exec.CommandContext(ctx, "fc-list", "--quiet", ":charset=1cd00-1cde5:spacing=100").Run() == nil
})

type coverDetail uint8

const (
	basicBlocks coverDetail = iota
	portableMosaic
	sextantMosaic
	octantMosaic
)

func mosaicDetail(checkFont func() bool) coverDetail {
	if !hasSextants() {
		return portableMosaic
	}
	if runtime.GOOS == "linux" && os.Getenv("ALACRITTY_WINDOW_ID") != "" &&
		os.Getenv("SSH_TTY") == "" && os.Getenv("SSH_CONNECTION") == "" &&
		os.Getenv("SSH_CLIENT") == "" && checkFont() {
		return octantMosaic
	}
	return sextantMosaic
}

// kittyPlaceholders reports whether the terminal can be expected to implement
// the Unicode-placeholder half of the kitty graphics protocol (U=1 virtual
// placements bound to U+10EEEE cells), which renderPlaceholders requires.
//
// The a=q support query does NOT answer this. Konsole (≥ 25) implements kitty
// image transmission and answers a=q with ";OK", but has no placeholder
// support: it gives the image an ordinary placement at the cursor. The result
// is a crisp cover painted in the wrong place, orphaned there because nothing
// owns those cells: and duplicated on every re-placement and resize (MUS-29).
//
// There is no capability query for placeholders, so the only signal is the
// terminal naming itself. Konsole exports KONSOLE_VERSION; iTerm2 sets
// TERM_PROGRAM (and is caught earlier by DetectArtworkStyle anyway; listed
// here too so no future reordering can hand it placeholders). This is a
// denylist rather than an allowlist on purpose: env sniffing misses Ghostty
// on Linux, which is what made MUS-20 fall back to block art in the first
// place.
func kittyPlaceholders() bool {
	if os.Getenv("KONSOLE_VERSION") != "" || os.Getenv("KONSOLE_DBUS_SESSION") != "" {
		return false
	}
	if isITerm2() {
		return false
	}
	return true
}

// isITerm2 reports whether we are (or are sshed out of) iTerm2, which names
// itself in TERM_PROGRAM locally and forwards LC_TERMINAL over ssh.
//
// TERM_PROGRAM wins whenever it is set, and the two signals must NOT simply be
// OR'd: LC_TERMINAL is an LC_* variable, so it is built to survive into child
// processes: launch Ghostty from an iTerm2 shell and Ghostty inherits
// LC_TERMINAL=iTerm2 forever. It sets TERM_PROGRAM=ghostty for its own shell
// but cannot unset what it inherited, so an OR would hand Ghostty the iTerm2
// protocol and blank its artwork panel. Whatever set TERM_PROGRAM is the
// terminal actually on the other end of this tty; only when nothing did (ssh
// forwards LC_* but not TERM_PROGRAM) is the inherited hint worth trusting.
func isITerm2() bool {
	if prog := os.Getenv("TERM_PROGRAM"); prog != "" {
		return strings.EqualFold(prog, "iTerm.app")
	}
	return strings.EqualFold(os.Getenv("LC_TERMINAL"), "iTerm2")
}

// kittyImageID derives the kitty image id for a cover URL. Masked to 24 bits
// because the id rides in the placeholder cells' foreground color, which
// carries exactly 24; 0 is the protocol's "no id", so it maps to 1.
func kittyImageID(url string) uint32 {
	id := crc32.ChecksumIEEE([]byte(url)) & 0xFFFFFF
	if id == 0 {
		id = 1
	}
	return id
}

// kittyTxStats describes a transmit's actual size on the wire; for the
// artwork debug log and the probe, because a per-cover size or quota limit in
// the terminal presents as "some albums render, some don't" (MUS-34).
type kittyTxStats struct {
	PNGBytes int
	B64Chars int
	Chunks   int
}

// kittyTransmit encodes img as PNG and returns the chunked APC escape
// sequence that stores it in the terminal under the given image id.
//
// quiet is the protocol's q key. The app renders with q=2 (suppress the OK
// and any ERROR response alike, because a reply would land in Bubble Tea's
// input stream and be parsed as keystrokes), which means a terminal that
// rejects a cover rejects it silently (MUS-34). The artwork probe replays the
// same transmit with quiet=0 (the key is omitted; verbose is the default)
// outside Bubble Tea, precisely to hear that rejection.
func kittyTransmit(id uint32, img image.Image, quiet int) (string, kittyTxStats, error) {
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, img); err != nil {
		return "", kittyTxStats{}, err
	}
	stats := kittyTxStats{PNGBytes: pngBuf.Len(), B64Chars: base64.StdEncoding.EncodedLen(pngBuf.Len())}

	quietKey := ""
	if quiet != 0 {
		quietKey = fmt.Sprintf("q=%d,", quiet)
	}

	// Each complete 3072-byte group becomes exactly 4096 base64 characters.
	// Encode into the final buffer without a second image-sized string.
	const chunkSize = 3072
	var encoded [4096]byte
	var b strings.Builder
	b.Grow(stats.B64Chars + 64 + (stats.PNGBytes/chunkSize)*16)
	for pngBuf.Len() > 0 {
		chunk := pngBuf.Next(chunkSize)
		base64.StdEncoding.Encode(encoded[:], chunk)
		more := 0
		if pngBuf.Len() > 0 {
			more = 1
		}
		if stats.Chunks == 0 {
			fmt.Fprintf(&b, "\x1b_Ga=t,%sf=100,i=%d,m=%d;", quietKey, id, more)
		} else {
			fmt.Fprintf(&b, "\x1b_G%sm=%d;", quietKey, more)
		}
		b.Write(encoded[:base64.StdEncoding.EncodedLen(len(chunk))])
		b.WriteString("\x1b\\")
		stats.Chunks++
	}
	return b.String(), stats, nil
}

// kittyPlacement creates (or replaces) the virtual placement binding image
// id to a cols×rows cell rectangle for Unicode-placeholder rendering.
// quiet as in kittyTransmit: the app passes 2, the probe 0.
func kittyPlacement(id uint32, cols, rows int, quiet int) string {
	quietKey := ""
	if quiet != 0 {
		quietKey = fmt.Sprintf("q=%d,", quiet)
	}
	// A nonzero placement ID replaces the old grid on resize. Without p,
	// each put adds another candidate and Ghostty can crop to an older one.
	return fmt.Sprintf("\x1b_Ga=p,%sU=1,i=%d,p=1,c=%d,r=%d\x1b\\", quietKey, id, cols, rows)
}

// kittyDelete frees the image data and any placements for id.
func kittyDelete(id uint32) string {
	return fmt.Sprintf("\x1b_Ga=d,q=2,d=I,i=%d\x1b\\", id)
}

// kittyPlaceholderRow builds one row of the placeholder grid: `cols` cells of
// U+10EEEE, each tagged with its row/column diacritics, colored with the
// 24-bit image id so the terminal knows which image to draw.
//
// The foreground color carries the image id: 24 bits packed as R, G, B.
// We emit the SGR escape directly rather than routing through lipgloss →
// termenv → go-colorful, which converts hex → float64 via (1.0/255.0) →
// uint8 via (*255). Because 1/255 is not exactly representable in binary64,
// 24 of 256 byte values round-trip to b-1, corrupting the id emitted to the
// terminal and causing it to look up an image it never received (MUS-34).
func kittyPlaceholderRow(id uint32, row, cols int) string {
	return kittyPlaceholderSpan(id, row, 0, cols)
}

func kittyPlaceholderSpan(id uint32, row, first, cols int) string {
	r := (id >> 16) & 0xff
	g := (id >> 8) & 0xff
	b := id & 0xff
	var sb strings.Builder
	fmt.Fprintf(&sb, "\x1b[38;2;%d;%d;%dm", r, g, b)
	for col := first; col < first+cols; col++ {
		sb.WriteRune(placeholderRune)
		sb.WriteRune(rowColDiacritics[row])
		sb.WriteRune(rowColDiacritics[col])
	}
	sb.WriteString("\x1b[0m")
	return sb.String()
}

// A translucent vinyl pressing for empty sleeves. Concentric grooves catch
// two opposing reflections. The paper label has a sunset over dark ridges.
// Both virtual placements and character art use the same illustration.
var vinyl = sync.OnceValue(func() image.Image {
	const size = 320
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	channel := func(x float64) uint8 { return uint8(max(0., min(255., x))) }
	for j := range size {
		y := (float64(j)+.5)*2/size - 1
		for i := range size {
			x := (float64(i)+.5)*2/size - 1
			r := math.Hypot(x, y)
			if r > 1 || r < .026 {
				continue
			}
			s := (x*.64 + y*.768) / r
			flare := math.Exp(-12 * s * s)
			groove := 1 + .19*math.Sin(321*r) + .08*math.Cos(55*r)
			if r > .95 || r < .4 || math.Mod(r, .126) < .008 {
				groove *= .45
			}
			edge := math.Exp(-200*math.Abs(r-.984)) + math.Exp(-260*math.Abs(r-.358))
			light := (12+99*flare+18*math.Abs(s))*groove + 130*edge
			red, green, blue := light*(.46+.42*x), light*(.67-.48*x), light
			if r < .346 {
				// Warm sky, sun, and the reflection on the water.
				d := math.Abs(y - .035)
				glow := math.Exp(-9 * d)
				red, green, blue = 108+187*glow, 42+106*glow, 161-51*glow
				if (x+.08)*(x+.08)+(y+.05)*(y+.05) < .013 {
					red, green, blue = 255, 225, 146
				}
				if y > .035 {
					shine := math.Exp(-68*(x+.08)*(x+.08)) * (1 + math.Sin(y*287))
					red, green, blue = 60+155*shine, 51+65*shine, 123+12*shine
				}
				for k := range 3 {
					f := float64(k)
					ridge := .07 + .074*f - .45*math.Abs(x) + .021*math.Cos(x*44+f*3) + .009*math.Sin(113*x)
					if y > ridge && (y < .035 || math.Abs(x+.05) > .055+.048*f+.28*y+.011*math.Sin(y*131)) {
						red, green, blue = 72-29*f, 40-13*f, 112-33*f
					}
				}
			}
			img.SetNRGBA(i, j, color.NRGBA{R: channel(red), G: channel(green), B: channel(blue), A: channel((1 - r) * size * 128)})
		}
	}
	return img
})
