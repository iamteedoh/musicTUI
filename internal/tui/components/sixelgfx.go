package components

import (
	"bytes"
	"fmt"
	"image"
	"image/color"

	"github.com/mattn/go-sixel"
	"golang.org/x/image/draw"
)

// Sixel graphics: real pixels for terminals that don't speak kitty.
//
// Unlike the kitty protocol there are no Unicode placeholders: a sixel image
// is painted at the cursor and occupies screen cells directly, with no text
// binding it to the frame. So we:
//
//  1. print blanks in the view where the image goes, giving Bubble Tea a
//     stable, unchanging block of cells it will not repaint, and
//  2. write the DCS payload out of band, cursor-positioned at the panel's
//     absolute origin, then restore the cursor.
//
// TermWriter keeps the encoded image for any frame that rewrites the
// reserved cells. Moving the panel only changes the cursor position.
//
// Supported by Windows Terminal ≥ 1.22, WezTerm, xterm (-ti vt340), mintty,
// foot and Konsole. Detected via DA1 attribute 4 (see internal/termcap).

// sixelAt positions the cursor at a 1-based (row, col), writes the image, and
// restores the cursor so Bubble Tea's renderer resumes where it left off.
// DECSC/DECRC (ESC 7 / ESC 8) rather than CSI s/u: the former is what Windows
// Terminal and xterm both implement unconditionally.
func sixelAt(row, col int, payload string) string {
	return "\x1b7" + fmt.Sprintf("\x1b[%d;%dH", row, col) + payload + "\x1b8"
}

// sixelEncode scales img to exactly pxW×pxH and encodes it as a
// self-contained DCS sixel sequence.
func sixelEncode(img image.Image, pxW, pxH int, bg color.RGBA) (string, error) {
	// Dimensions come from the terminal. If a terminal reports its whole
	// window as a cell, keep the drawing instead of allocating a huge image.
	const maxPixels = 4096 * 4096
	if pxW <= 0 || pxH <= 0 || pxW > maxPixels/pxH {
		return "", fmt.Errorf("sixel: bad target size %dx%d", pxW, pxH)
	}
	var buf bytes.Buffer
	enc := sixel.NewEncoder(&buf)
	// Photographs quantized to 256 colors band visibly in gradients; dithering
	// costs little here because the image is encoded once per track, not per
	// frame.
	enc.Dither = true
	// Sixel paints in bands of six pixel rows. When the height isn't a multiple
	// of six the last band still covers all six, and with P2=0 the terminal
	// fills the leftover rows with the background color; a dark stripe along
	// the bottom edge of every cover (MUS-29). P2=1 leaves untouched pixels
	// alone instead. Every pixel of an opaque cover is still painted.
	enc.Transparent = true
	if err := enc.Encode(scaleToRGBA(img, pxW, pxH, bg)); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// Composite over the same terminal color as the drawn preview. Drawing over
// the matte in one pass keeps fine translucent edges free of black fringes.
func scaleToRGBA(img image.Image, w, h int, bg color.RGBA) *image.RGBA {
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.Draw(out, out.Bounds(), image.NewUniform(bg), image.Point{}, draw.Src)
	draw.BiLinear.Scale(out, out.Bounds(), img, img.Bounds(), draw.Over, nil)
	return out
}
