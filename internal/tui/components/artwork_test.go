package components

import (
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"
	"github.com/iamteedoh/musicTUI/internal/theme"
	"github.com/muesli/termenv"
)

// fillImage builds a solid cover with a known color.
func fillImage(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, c)
		}
	}
	return img
}

// The resampler must average all covered source pixels: a half-white/half-black
// source collapsed to a single pixel is mid-gray, not whichever pixel a
// nearest-neighbor sample would have hit.
func TestCoverScaleAverages(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{255, 255, 255, 255})
	img.Set(1, 0, color.RGBA{255, 255, 255, 255})
	img.Set(0, 1, color.RGBA{0, 0, 0, 255})
	img.Set(1, 1, color.RGBA{0, 0, 0, 255})

	got := scaleToRGBA(img, 1, 1, color.RGBA{A: 255}).RGBAAt(0, 0)
	if got.R < 127 || got.R > 128 || got.G != got.R || got.B != got.R {
		t.Fatalf("half white/black -> 1x1 = %+v, want mid-gray", got)
	}
}

// Every artwork cell must be painted; dark pixels included. The old braille
// renderer emitted a bare space for dark regions, which read as holes in the
// cover; the quadrant renderer paints every cell (a uniform cell renders as
// a full block in its own color) (MUS-15).
func TestArtworkRendersSolidCells(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
	th := theme.FromName("")
	var a Artwork
	a.LoadURL("http://example/x.jpg")
	// Pure black cover: worst case for the old renderer (all dots off).
	a.SetFullImage(fillImage(64, 64, color.RGBA{0, 0, 0, 255}), "http://example/x.jpg")
	a.SetAlbumInfo("Album", "Artist")

	out := a.View(th, 20, 14)
	plain := stripAnsi(out)
	blocks := strings.Count(plain, "█")
	if blocks < 50 {
		t.Fatalf("expected a solidly painted cover (>=50 full-block cells), got %d:\n%q", blocks, plain)
	}
}

// A cell whose left column is bright and right column dark must pick the
// left-column braille glyph ⡇ (dots 1,2,3,7 → mask 0x47) with the bright
// cluster as foreground.
func TestBrailleGlyphSelection(t *testing.T) {
	th := theme.FromName("")
	img := image.NewRGBA(image.Rect(0, 0, 2, 4))
	for y := 0; y < 4; y++ {
		img.Set(0, y, color.RGBA{255, 255, 255, 255})
		img.Set(1, y, color.RGBA{0, 0, 0, 255})
	}

	var a Artwork
	a.SetStyle(StyleBraille)
	a.LoadURL("u")
	a.SetFullImage(img, "u")
	a.SetAlbumInfo("A", "B")

	// A panel that maps the whole image into one cell (2×4 subpixels).
	out := a.View(th, 3, 4)
	if !strings.Contains(stripAnsi(out), "⡇") {
		t.Fatalf("left-bright/right-dark cell did not render ⡇:\n%q", stripAnsi(out))
	}
}

func TestBlockCellFineEdges(t *testing.T) {
	ink, paper := rgbColor{246, 153, 29}, rgbColor{12, 14, 52}
	for n, glyph := range []rune("▁▂▃▀▅▆▇▎▊▚") {
		var tile [32]rgbColor
		for i := range tile {
			x, y := i%4, i/4
			tile[i] = paper
			if n < 7 && y >= 7-n || n == 7 && x == 0 || n == 8 && x < 3 || n == 9 && (x < 2) == (y < 4) {
				tile[i] = ink
			}
		}
		want := coverCell{glyph, ink, paper}
		if glyph == '▀' {
			want.fg, want.bg = paper, ink
		}
		for _, detail := range []coverDetail{basicBlocks, portableMosaic, sextantMosaic, octantMosaic} {
			if got := fitCell(tile[:], 4, 8, detail); got != want {
				t.Errorf("edge %c rendered as %+v, want %+v", glyph, got, want)
			}
		}
	}
}

func TestMosaicUsesFineStrokesAndSolidBackgrounds(t *testing.T) {
	dark, light := rgbColor{16, 24, 32}, rgbColor{240, 232, 224}
	for _, reverse := range []bool{false, true} {
		ink, paper := dark, light
		if reverse {
			ink, paper = light, dark
		}
		var tile [32]rgbColor
		for i := range tile {
			tile[i] = paper
			// Two isolated dots, below the top left and above the bottom right.
			x, y := i%4, i/4
			if (x < 2 && y/2 == 1) || (x >= 2 && y/2 == 2) {
				tile[i] = ink
			}
		}
		for _, detail := range []coverDetail{portableMosaic, sextantMosaic} {
			cell := fitCell(tile[:], 4, 8, detail)
			if cell.glyph != '⠢' || (cell.fg.luma() > cell.bg.luma()) != reverse {
				t.Fatalf("lost the fine strokes on %v: %+v", paper, cell)
			}
			want := meanColor(tile[:]).luma()
			if got := (cell.fg.luma()*2 + cell.bg.luma()*22) / 24; got < want-2 || got > want+2 {
				t.Fatalf("dots changed the tile brightness to %d", got)
			}
		}
	}
	// One bright corner and the opposite lower two thirds make a bend
	// which no quadrant or fractional block can describe.
	var tile [32]rgbColor
	for i := range tile {
		tile[i] = dark
		if (i%4 < 2) == (i/4 < 3) {
			tile[i] = light
		}
	}
	if got := fitCell(tile[:], 4, 8, sextantMosaic); got != (coverCell{sextant(2 | 4 | 16), dark, light}) {
		t.Fatalf("lost a solid 2×3 contour: %+v", got)
	}
	if got := fitCell(tile[:], 4, 8, portableMosaic); got.glyph >= 0x1fb00 {
		t.Fatal("emitted an unsupported extended block")
	}
}

func TestSextantMaskCoverage(t *testing.T) {
	seen := make(map[rune]bool)
	for mask := 1; mask < 63; mask++ {
		g := sextant(mask)
		if seen[g] || lipgloss.Width(string(g)) != 1 {
			t.Fatalf("invalid single-cell glyph for mask %d: %c", mask, g)
		}
		seen[g] = true
		c := coverCell{glyph: g, fg: rgbColor{}, bg: rgbColor{255, 255, 255}}
		if got := c.mono(false, nil); got != sextant(63-mask) {
			t.Fatalf("inverting %c gave %c", g, got)
		}
	}
	if !seen['▌'] || !seen['▐'] || !seen[0x1fb00] || !seen[0x1fb3b] {
		t.Fatal("missing sextants or half-block substitutes")
	}
}

func TestOctantMasksAndFineStrokes(t *testing.T) {
	seen := make(map[rune]bool)
	for mask, g := range octants {
		if g == 0 {
			continue
		}
		if seen[g] || g < 0x1cd00 || g > 0x1cde5 || lipgloss.Width(string(g)) != 1 {
			t.Fatalf("invalid single-cell octant %U for mask %d", g, mask)
		}
		seen[g] = true
	}
	if len(seen) != 230 || octants[85] != 0 || octants[170] != 0 || octants[254] != 0x1cde5 {
		t.Fatal("wrong octant range or a half block was counted twice")
	}
	// These strokes have equal luminance. A brightness threshold would
	// erase them, and extending either side to a half block smears them.
	ink, paper := rgbColor{183, 0, 0}, rgbColor{0, 54, 0}
	for mask, glyph := range map[int]rune{4: 0x1cd00, 18: 0x1cd0b, 39: 0x1cd1f, 173: 0x1cd9a, 243: 0x1cddd, 251: 0x1cde3} {
		var tile [7 * 17]rgbColor
		for i := range tile {
			x, y := i%7, i/7
			tile[i] = paper
			if y > 0 && mask&(1<<(2*((y-1)/4)+x/4)) != 0 {
				tile[i] = ink
			}
		}
		if got := fitCell(tile[:], 7, 17, octantMosaic); got != (coverCell{glyph, ink, paper}) {
			t.Errorf("stroke %08b rendered as %U with colors %+v", mask, got.glyph, got)
		}
		for _, detail := range []coverDetail{portableMosaic, sextantMosaic} {
			if g := fitCell(tile[:], 7, 17, detail).glyph; seen[g] {
				t.Fatalf("octant %U leaked into detail level %d", g, detail)
			}
		}
	}
}

func TestMosaicSolidBase(t *testing.T) {
	// A bright upper corner blending into a dark field. An almost full
	// font glyph can leave a bright hairline across the bottom of the cell.
	var tile [7 * 17]rgbColor
	for i := range tile {
		if i < 7 || (i%7 < 4 && i/7 < 5) {
			tile[i] = rgbColor{240, 240, 240}
		}
	}
	if got := fitCell(tile[:], 7, 17, octantMosaic); got.glyph != sextant(1) {
		t.Errorf("expected the built-in upper corner, got %U", got.glyph)
	}
	// In even-height cells the same issue can occur on the upper edge.
	var even [8 * 20]rgbColor
	for i := range even {
		if i%8 < 4 && i/8 >= 15 {
			even[i] = rgbColor{240, 240, 240}
		}
	}
	if got := fitCell(even[:], 8, 20, octantMosaic); got.glyph != sextant(16) {
		t.Errorf("expected the built-in lower corner, got %U", got.glyph)
	}
}

func TestMosaicCellGeometry(t *testing.T) {
	a := Artwork{style: StyleMosaic}
	for _, tc := range []struct{ w, h, sx, sy int }{
		{0, 0, 8, 16}, {7, 17, 7, 17}, {9, 20, 9, 20},
		{1, 1, 4, 8}, {200, 400, maxSampleWidth, maxSampleHeight},
	} {
		a.SetCellSize(tc.w, tc.h)
		if x, y := a.sampleSize(); x != tc.sx || y != tc.sy {
			t.Errorf("sampled %dx%d cells at %dx%d", tc.w, tc.h, x, y)
		}
	}
	// Keep a one-pixel stroke at its original width in an odd-sized cell.
	var tile [7 * 17]rgbColor
	for y := range 17 {
		tile[y*7] = rgbColor{255, 255, 255}
	}
	for _, detail := range []coverDetail{portableMosaic, sextantMosaic, octantMosaic} {
		if got := fitCell(tile[:], 7, 17, detail); got != (coverCell{'▏', tile[0], tile[1]}) {
			t.Errorf("detail %d broadened a narrow stroke: %+v", detail, got)
		}
	}
}

func TestSharpenCoverAvoidsHalos(t *testing.T) {
	dark := color.RGBA{24, 66, 32, 255}
	light := color.RGBA{222, 108, 229, 255}
	src := fillImage(18, 12, dark)
	for y := range 12 {
		for x := 9; x < 18; x++ {
			src.SetRGBA(x, y, light)
		}
	}
	src.SetRGBA(8, 6, color.RGBA{16, 17, 18, 128})
	dst := sharpenCover(src, 3)
	for i := range src.Pix {
		if src.Pix[i] != dst.Pix[i] {
			t.Fatal("a flat area, hard edge or translucent pixel picked up a halo")
		}
	}
}

func TestMosaicTrimsOnlyBlankBordersInThePreview(t *testing.T) {
	white := color.RGBA{255, 255, 255, 255}
	ink := color.RGBA{24, 28, 32, 255}
	img := fillImage(310, 300, white).SubImage(image.Rect(6, 5, 286, 285)).(*image.RGBA)
	b := img.Bounds()
	img.SetRGBA(140, 35, ink)
	var a Artwork
	a.LoadURL("cover")
	for _, style := range []ArtworkStyle{StyleMosaic, StyleBlocks, StyleBraille, StyleSixel, StyleITerm2} {
		a.SetStyle(style)
		r := a.Prepare(ArtworkResult{Img: img, URL: "cover"})
		want := b
		if style == StyleBraille || style == StyleMosaic {
			want = b.Inset(20)
		}
		if r.Img != img || r.Img.Bounds() != b || r.preview.Bounds() != want {
			t.Errorf("%s changed the original or trimmed the wrong area: %v", style, r.preview.Bounds())
		}
	}
	for _, p := range []image.Point{{7, 8}, {285, 70}, {152, 284}, {9, 180}} {
		img.SetRGBA(p.X, p.Y, ink)
		if got := trimCoverFrame(img); got.Bounds() != b {
			t.Errorf("cropped artwork near %v", p)
		}
		img.SetRGBA(p.X, p.Y, white)
	}
	for _, logo := range []image.Image{fillImage(88, 88, color.RGBA{}), fillImage(180, 120, white)} {
		if trimCoverFrame(logo) != logo {
			t.Error("changed a transparent or wide logo")
		}
	}
}

func TestCompactCoverUsesImageAndCellAspect(t *testing.T) {
	old := lipgloss.ColorProfile()
	lipgloss.SetColorProfile(termenv.TrueColor)
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
	th := theme.FromName("")
	src := fillImage(820, 428, color.RGBA{173, 22, 71, 255}).SubImage(image.Rect(15, 5, 815, 405))
	for _, style := range []ArtworkStyle{StyleBlocks, StyleBraille, StyleMosaic} {
		var a Artwork
		a.SetStyle(style)
		a.LoadURL("previous")
		previous := a.Prepare(ArtworkResult{Img: src, URL: "previous"})
		a.LoadURL("album")
		if a.SetResult(previous) {
			t.Fatal("late image overwrote new cover")
		}
		loading := a.Sleeve(th, 34, 3, true)
		a.SetError("album", "download failed")
		if strings.TrimSpace(stripAnsi(loading)) == "" || a.Sleeve(th, 34, 3, true) != loading {
			t.Fatal("loading and missing covers should show the same drawing")
		}
		a.LoadURL("album")
		r := a.Prepare(ArtworkResult{Img: src, URL: "album"})
		size := image.Pt(288, 144)
		if style == StyleBraille || style == StyleMosaic {
			size = image.Pt(512, 256)
		}
		if r.Img != src || r.preview == nil || r.preview.Bounds().Size() != size || !a.SetResult(r) {
			t.Fatal("expected a reduced preview and the original image")
		}
		for _, size := range []struct{ w, h, cols int }{{7, 17, 15}, {10, 20, 12}, {0, 0, 12}, {10, 10, 6}} {
			a.SetCellSize(size.w, size.h)
			s := a.Sleeve(th, 34, 3, true)
			if style == StyleBraille {
				for _, line := range strings.Split(stripAnsi(s), "\n") {
					dots := []rune(strings.TrimLeft(line, " "))
					if len(dots) != size.cols || len([]rune(line)) != (34-size.cols)/2+size.cols {
						t.Fatal("dot count or centering changed")
					}
					for _, g := range dots {
						if g <= 0x2800 || g > 0x28ff {
							t.Errorf("expected a lit dot cell, got %U", g)
						}
					}
				}
				if lipgloss.Height(s) != 3 || !strings.Contains(s, "38;2;") || !strings.Contains(s, "48;2;") {
					t.Error("compact dot artwork lost its rows or color")
				}
				if got := a.Sleeve(th, 1, 1, true); lipgloss.Width(got) != 1 || a.TakeOOB() != "" {
					t.Fatal("wrong single dot cell")
				}
				continue
			}
			want := strings.Repeat(" ", (34-size.cols)/2) + strings.Repeat("█", size.cols)
			if stripAnsi(s) != want+"\n"+want+"\n"+want || !strings.Contains(s, "173;22;71") {
				t.Errorf("%s, %dx%d cells, wrong cover %q", style, size.w, size.h, s)
			}
			if got := stripAnsi(a.Sleeve(th, 1, 1, true)); got != "█" || a.TakeOOB() != "" {
				t.Fatalf("expected a single painted cell, got %q", got)
			}
		}
	}
}

func TestDrawnCoverPaletteAndTransparency(t *testing.T) {
	old := lipgloss.ColorProfile()
	t.Cleanup(func() { lipgloss.SetColorProfile(old) })
	for _, style := range []ArtworkStyle{StyleBlocks, StyleMosaic} {
		t.Run(style.String(), func(t *testing.T) {
			w, h := 4, 8
			if style == StyleMosaic {
				w, h = 7, 17
			}
			var a Artwork
			a.SetBackground("#14283c")
			a.SetCellSize(w, h)
			a.LoadURL("logo")
			img := fillImage(2*w, h, color.RGBA{128, 0, 0, 128})
			for y := range h {
				for x := w; x < 2*w; x++ {
					img.SetRGBA(x, y, color.RGBA{})
				}
			}
			a.SetFullImage(img, "logo")
			for _, profile := range []termenv.Profile{termenv.TrueColor, termenv.ANSI256, termenv.ANSI, termenv.Ascii} {
				lipgloss.SetColorProfile(profile)
				a.SetStyle(style)
				s := a.Sleeve(theme.FromName(""), 4, 1, true)
				if plain := []rune(stripAnsi(s)); len(plain) != 3 || plain[1] == ' ' || plain[2] != ' ' {
					t.Fatalf("transparent cell painted or logo lost on %v: %q", profile, s)
				}
				if strings.Contains(s, "38;2;137;19;29") != (profile == termenv.TrueColor) ||
					strings.Contains(s, "38;5;") != (profile == termenv.ANSI256) ||
					strings.Contains(s, "\x1b") != (profile != termenv.Ascii) {
					t.Errorf("incorrect matte or color depth on %v: %q", profile, s)
				}
			}
		})
	}
}

func TestInlinePreviewSurvivesFailureAndZoom(t *testing.T) {
	th := theme.FromName("")
	for _, style := range []ArtworkStyle{StyleSixel, StyleITerm2} {
		var a Artwork
		a.SetStyle(style)
		a.SetCellSize(8, 16)
		a.SetOrigin(2, 4)
		img := fillImage(32, 32, color.RGBA{240, 141, 9, 255})
		show := func() string { return a.Sleeve(th, 8, 3, true) }
		a.LoadURL("first")
		a.SetFullImage(img, "first")
		drawing := show()
		work, ok := a.PendingSixel()
		if !ok || strings.TrimSpace(stripAnsi(drawing)) == "" || !a.SetSixelPayload(work, "") {
			t.Fatal("expected visible preview while waiting for encoding")
		}
		if show() != drawing {
			t.Fatal("failed encoding erased the preview")
		}
		if _, ok := a.PendingSixel(); ok {
			t.Fatal("retrying failed encode on every frame")
		}
		a.LoadURL("second")
		a.SetFullImage(img, "second")
		show()
		next, ok := a.PendingSixel()
		if !ok || a.SetSixelPayload(work, "stale") {
			t.Fatal("incorrect encode after track change")
		}
		if style == StyleSixel {
			a.SetCellSize(10, 20)
			show()
			zoom, ok := a.PendingSixel()
			if !ok || next.Cols != zoom.Cols || next.PxW == zoom.PxW || a.SetSixelPayload(next, "stale") {
				t.Fatal("zoom must discard encodes for old pixel dimensions, even at the same cell count")
			}
			next = zoom
		}
		if !a.SetSixelPayload(next, "native") || strings.Count(show(), InlineBlank) != next.Cols*next.Rows {
			t.Fatal("exact native footprint missing")
		}
		if seq, _, _ := a.SixelDraw(); !strings.Contains(seq, "native") {
			t.Fatal("native payload missing after successful encode")
		}
		a.LoadURL("")
		a.LoadURL("second")
		a.SetFullImage(img, "second")
		show()
		if a.SetSixelPayload(next, "old") {
			t.Fatal("accepted a previous load of the same URL")
		}
	}
}

// The block renderer must pick the partition with least color error:
// a left-white/right-black cell is exactly the left-half glyph ▌ (mask 1010).
func TestBlocksGlyphSelection(t *testing.T) {
	th := theme.FromName("")
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{255, 255, 255, 255})
	img.Set(0, 1, color.RGBA{255, 255, 255, 255})
	img.Set(1, 0, color.RGBA{0, 0, 0, 255})
	img.Set(1, 1, color.RGBA{0, 0, 0, 255})

	var a Artwork
	a.LoadURL("u")
	a.SetFullImage(img, "u")
	a.SetAlbumInfo("A", "B")

	out := a.View(th, 3, 4)
	if !strings.Contains(stripAnsi(out), "▌") {
		t.Fatalf("left-bright/right-dark cell did not render ▌:\n%q", stripAnsi(out))
	}
}

// Regression for the resize crash: uniform (and near-uniform) covers used to
// hit an integer divide-by-zero in the braille renderer when floating-point
// rounding left the bright cluster empty. Render flat and noisy covers at
// many panel sizes in each character style; must not panic.
func TestArtworkNoPanicAcrossSizes(t *testing.T) {
	th := theme.FromName("")
	imgs := []image.Image{
		fillImage(64, 64, color.RGBA{37, 37, 37, 255}),
		fillImage(640, 640, color.RGBA{255, 255, 255, 255}),
		func() image.Image { // subtle 1-value noise: the ULP trap
			img := image.NewRGBA(image.Rect(0, 0, 64, 64))
			for y := 0; y < 64; y++ {
				for x := 0; x < 64; x++ {
					v := uint8(100 + (x+y)%2)
					img.Set(x, y, color.RGBA{v, v, v, 255})
				}
			}
			return img
		}(),
	}
	for _, style := range []ArtworkStyle{StyleBlocks, StyleBraille, StyleMosaic} {
		for _, im := range imgs {
			for _, dim := range [][2]int{{3, 4}, {20, 14}, {80, 50}, {200, 120}} {
				var a Artwork
				a.SetStyle(style)
				a.LoadURL("u")
				a.SetFullImage(im, "u")
				a.SetAlbumInfo("A", "B")
				_ = a.View(th, dim[0], dim[1]) // must not panic
			}
		}
	}
}

// Hi-res mode must render a placeholder grid and queue the kitty-graphics
// escapes exactly once per image/size; never on every frame (a re-queue per
// frame would retransmit the full PNG 60×/second).
func TestArtworkHiResQueuesOncePerImage(t *testing.T) {
	th := theme.FromName("")
	var a Artwork
	a.SetStyle(StyleKitty)
	a.LoadURL("u1")
	a.SetFullImage(fillImage(64, 64, color.RGBA{50, 90, 200, 255}), "u1")
	a.SetAlbumInfo("A", "B")

	out := a.View(th, 20, 14)
	if !strings.ContainsRune(out, placeholderRune) {
		t.Fatalf("hi-res render has no U+10EEEE placeholder cells")
	}

	oob := a.TakeOOB()
	if !strings.Contains(oob, "\x1b_Ga=t,") || !strings.Contains(oob, "a=p,") {
		t.Fatalf("first render did not queue transmit+placement: %q", oob[:min(len(oob), 120)])
	}

	// Same image, same size: nothing new to send.
	_ = a.View(th, 20, 14)
	if again := a.TakeOOB(); again != "" {
		t.Fatalf("unchanged render re-queued escapes (would retransmit every frame): %q", again[:min(len(again), 120)])
	}

	// Size change: only a (tiny) re-placement, not a retransmit.
	_ = a.View(th, 30, 20)
	rePlace := a.TakeOOB()
	if !strings.Contains(rePlace, "a=p,") {
		t.Fatalf("resize did not re-place the image")
	}
	if strings.Contains(rePlace, "a=t,") {
		t.Fatalf("resize retransmitted the whole image")
	}
}

// A square cover must stay square-ish: rendered rows ≈ cells wide / 2 ratio
// held by the 1×2 pixel-per-cell mapping, and it must fit the given box.
func TestArtworkFitsPanel(t *testing.T) {
	th := theme.FromName("")
	var a Artwork
	a.LoadURL("u")
	a.SetFullImage(fillImage(640, 640, color.RGBA{10, 200, 90, 255}), "u")
	a.SetAlbumInfo("A", "B")

	width, height := 30, 20
	out := a.View(th, width, height)
	for i, line := range strings.Split(out, "\n") {
		if w := len([]rune(stripAnsi(line))); w > width {
			t.Fatalf("line %d wider than panel: %d > %d", i, w, width)
		}
	}
}

func TestKittyVinylYieldsToRealArtwork(t *testing.T) {
	var a Artwork
	th := theme.MidnightNeon()
	a.SetStyle(StyleKitty)
	first := a.Sleeve(th, 40, 17, false)
	if !strings.ContainsRune(first, placeholderRune) || !strings.Contains(a.TakeOOB(), "a=t,") {
		t.Fatal("missing vinyl transmission")
	}
	a.Sleeve(th, 40, 17, false)
	if a.TakeOOB() != "" {
		t.Fatal("retransmitted an unchanged sleeve")
	}
	a.Sleeve(th, 32, 14, false)
	if tx := a.TakeOOB(); !strings.Contains(tx, "a=p,") || strings.Contains(tx, "a=t,") {
		t.Fatal("resize should only change the placement")
	}
	a.LoadURL("new-cover")
	a.SetFullImage(fillImage(64, 64, color.RGBA{50, 90, 200, 255}), "new-cover")
	cover := a.Sleeve(th, 40, 17, false)
	tx := a.TakeOOB()
	if first == cover || !strings.Contains(tx, "a=d,") || !strings.Contains(tx, "a=t,") || !strings.Contains(tx, "U=1") {
		t.Fatal("cover did not replace vinyl")
	}
	a.LoadURL("")
	a.SetStyle(StyleBlocks)
	if s := a.Sleeve(th, 40, 17, false); strings.ContainsRune(s, placeholderRune) || a.TakeOOB() != "" {
		t.Fatal("sent Kitty graphics on a block terminal")
	}
}

func TestKittyCoverSampling(t *testing.T) {
	// The rectangle has a nonzero origin and single-pixel stripes. A point
	// sample would alias to solid black or white instead of mid-gray.
	src := image.NewRGBA(image.Rect(17, 10, 737, 370))
	for y := src.Rect.Min.Y; y < src.Rect.Max.Y; y++ {
		for x := src.Rect.Min.X; x < src.Rect.Max.X; x++ {
			v := uint8(x % 2 * 255)
			src.SetRGBA(x, y, color.RGBA{v, v, v, 255})
		}
	}
	got := kittyCover(src, 6, 12)
	if got.Bounds().Size() != image.Pt(360, 180) {
		t.Fatalf("lost aspect ratio or pixel budget: %v", got.Bounds())
	}
	if v := color.RGBAModel.Convert(got.At(160, 80)).(color.RGBA); v.R < 125 || v.R > 130 || v.A != 255 {
		t.Fatalf("single-pixel pattern was not filtered: %v", v)
	}
	if kittyCover(src, 0, 0) != src || kittyCover(src, 18, 36) != src {
		t.Fatal("resampled a small image or guessed the terminal cell size")
	}
}

func TestPreparedKittyCoverSurvivesResize(t *testing.T) {
	var a Artwork
	a.SetStyle(StyleKitty)
	a.SetCellSize(9, 20)
	th := theme.MidnightNeon()
	src := ProbeTestImage()
	a.LoadURL("first")
	first := a.Prepare(ArtworkResult{Img: src, URL: "first"})
	if first.kittyReady == "" || a.TakeOOB() != "" {
		t.Fatal("loader should encode but never write to the terminal")
	}
	a.LoadURL("second")
	if a.SetResult(first) || a.Prepare(ArtworkResult{Img: src, URL: "first"}).kittyReady != "" {
		t.Fatal("accepted stale artwork")
	}
	second := a.Prepare(ArtworkResult{Img: src, URL: "second"})
	if !a.SetResult(second) || a.img != src {
		t.Fatal("lost original artwork")
	}
	a.Sleeve(th, 44, 17, false)
	if tx := a.TakeOOB(); !strings.HasPrefix(tx, second.kittyReady) || !strings.Contains(tx, ",p=1,c=38,r=17") || a.kittyReady != "" {
		t.Fatal("first placement must consume the prepared PNG exactly once")
	}
	for _, size := range [][2]int{{12, 5}, {38, 16}, {44, 17}} {
		a.Sleeve(th, size[0], size[1], false)
		tx := a.TakeOOB()
		if !strings.Contains(tx, ",p=1,") || strings.Contains(tx, "a=t,") || strings.Contains(tx, "a=d,") {
			t.Fatalf("resizing should replace the same virtual placement: %.120q", tx)
		}
	}
	a.SetStyle(StyleBlocks)
	a.LoadURL("third")
	if a.Prepare(ArtworkResult{Img: src, URL: "third"}).kittyReady != "" {
		t.Fatal("block mode encoded an unused PNG")
	}
}
