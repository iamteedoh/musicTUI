package components

import (
	"fmt"
	"image"
	"image/color"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/iamteedoh/musicTUI/internal/theme"
	"github.com/lucasb-eyer/go-colorful"
	"github.com/muesli/termenv"
	"golang.org/x/image/draw"
)

type Artwork struct {
	mu         sync.RWMutex
	revision   uint64
	imageURL   string
	img        image.Image
	preview    image.Image
	print      *coverPrint
	background color.RGBA
	light      bool
	loading    bool
	err        string
	albumName  string
	artist     string

	// Kitty-graphics state: in StyleKitty the panel renders a Unicode-
	// placeholder grid and queues the protocol escapes (transmit /
	// placement / delete) in oob; the app layer flushes that queue straight
	// to the terminal between frames (it must bypass Bubble Tea's diffing).
	style          ArtworkStyle
	detail         coverDetail
	kittyID        uint32
	kittyReady     string // encoded off the UI loop, consumed on first placement
	transmittedURL string // image URL already transmitted under kittyID
	placedCols     int
	placedRows     int
	oob            strings.Builder

	// Cursor-positioned image state, shared by the sixel and iTerm2 tiers.
	// Unlike kitty, both paint the image at the cursor with nothing binding
	// it to the frame, so they need the panel's absolute screen position;
	// and sixel additionally the terminal's pixel-per-cell size (iTerm2's
	// protocol is sized in cells and skips that requirement, MUS-30). Zero
	// values mean "we weren't told", and the renderer uses the dot preview
	// until the geometry is known. The field names say "sixel" because that tier came
	// first; the plumbing is protocol-agnostic.
	cellW, cellH         int
	originCol, originRow int // 1-based origin of the artwork content area
	wanted, encoded      inlineKey
	sixelPayload         string

	// The cursor-positioned payload and the screen rows it covers.
	drawSeq  string
	drawRow  int
	drawRows int
}

type rgbColor struct{ R, G, B uint8 }
type ArtworkResult struct {
	Img        image.Image
	preview    image.Image
	print      *coverPrint
	kittyReady string
	URL        string
	Err        string
}

func NewArtwork() Artwork { return Artwork{style: StyleBraille} }

// Invalidate both the cached drawing and any work for the previous
// source or pixel geometry. An old request may finish after a round trip
// to the same URL, so the URL alone cannot identify the current cover.
func (a *Artwork) invalidate() {
	a.revision++
	a.clearSixelDraw()
	a.wanted, a.encoded, a.sixelPayload = inlineKey{}, inlineKey{}, ""
}

// LoadURL returns whether a download is needed for this cover.
func (a *Artwork) LoadURL(url string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if url == a.imageURL && (a.img != nil || a.loading) {
		return false
	}
	a.imageURL = url
	a.loading = url != ""
	a.err = ""
	a.img = nil
	a.preview = nil
	a.print = nil
	a.kittyReady = ""
	a.invalidate()
	return a.loading
}

// Sleeve keeps the same footprint during loading, playback and track changes.
// A cover can always be drawn in cells, even in the small listening header.
func (a *Artwork) Sleeve(th theme.Theme, width, height int, compact bool) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.sleeve(th, width, height, compact)
}

func (a *Artwork) sleeve(th theme.Theme, width, height int, compact bool) string {
	a.clearSixelDraw()
	a.wanted = inlineKey{}
	if width <= 0 || height <= 0 {
		return ""
	}
	a.light = th.Tier == theme.TierLight
	if a.img != nil && !a.img.Bounds().Empty() {
		switch a.style {
		case StyleKitty:
			return a.renderPlaceholders(width, height)
		case StyleSixel, StyleITerm2:
			return a.renderInline(width, height)
		}
		return a.renderDrawing(width, height)
	}
	if a.style == StyleKitty && !compact && !a.loading && height >= 6 {
		// One stable ID across resizes and track changes. Never assign
		// the illustration to a.img, which belongs to the cover loader.
		if grid := a.placeKitty(vinyl(), "musictui:vinyl", width, height); grid != "" {
			return grid
		}
	}
	return a.drawCover(vinyl(), width, height)
}

func (a *Artwork) SetError(url, err string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.imageURL != url {
		return
	}
	a.err = err
	a.loading = false
	a.invalidate()
}

func (a *Artwork) SetFullImage(img image.Image, url string) {
	a.SetResult(ArtworkResult{Img: img, URL: url})
}

// Prepare runs in the cover loader. Copy the sizing information under
// the lock, then release it before filtering and encoding the PNG.
func (a *Artwork) Prepare(r ArtworkResult) ArtworkResult {
	if r.Img == nil || r.Err != "" {
		return r
	}
	a.mu.RLock()
	style, current := a.style, a.imageURL == r.URL
	prepare := style == StyleKitty && current && a.transmittedURL != r.URL
	w, h := a.cellW, a.cellH
	a.mu.RUnlock()
	if prepare {
		r.kittyReady = encodeKittyCover(r.Img, r.URL, w, h)
	} else if current && style != StyleKitty && !r.Img.Bounds().Empty() {
		b := r.Img.Bounds()
		limit := 288.
		detailed := style == StyleMosaic || style == StyleBraille
		if detailed {
			// Leave room for the frame trim and a full cell's worth of
			// samples. Avoid blurring a typical 500px cover twice.
			limit = 512
		}
		r.preview = reduceCover(r.Img, limit/float64(max(b.Dx(), b.Dy())))
		if detailed {
			r.preview = trimCoverFrame(r.preview)
			r.print = scanPrint(r.preview)
		}
	}
	return r
}

// SetResult publishes the original and its prepared transmission together.
// A slow response must never overwrite the next track's cover.
func (a *Artwork) SetResult(r ArtworkResult) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if r.URL != a.imageURL {
		return false
	}
	a.img = r.Img
	a.preview = r.preview
	a.print = r.print
	a.kittyReady = r.kittyReady
	a.loading = false
	a.err = ""
	a.invalidate()
	return true
}

func (a *Artwork) SetAlbumInfo(album, artist string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.print != nil && (a.albumName != album || a.artist != artist) {
		a.revision++
	}
	a.albumName = album
	a.artist = artist
}

func currentMosaicDetail() coverDetail {
	return mosaicDetail(func() bool {
		// Monochrome needs a complementary pattern for dark strokes.
		// Not every octant has one in the font range we check.
		return lipgloss.ColorProfile() != termenv.Ascii && hasOctantFont()
	})
}

// SetStyle selects the artwork renderer. Call once at startup after
// terminal detection (see DetectArtworkStyle).
func (a *Artwork) SetStyle(s ArtworkStyle) {
	detail := basicBlocks
	if s == StyleMosaic {
		detail = currentMosaicDetail()
		artworkDebugf("mosaic: sextants=%t octants=%t", detail >= sextantMosaic, detail >= octantMosaic)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.style, a.detail = s, detail
	a.invalidate()
}

// SetCellSize records the terminal's pixel-per-cell size, as reported by the
// probe. Required by the sixel renderer to scale the cover onto whole cells.
func (a *Artwork) SetCellSize(w, h int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if w != a.cellW || h != a.cellH {
		a.cellW, a.cellH = w, h
		a.invalidate()
	}
}

// SetBackground supplies the matte for translucent artwork. Fully transparent
// cells stay unpainted so the terminal can show its own background through.
func (a *Artwork) SetBackground(hex string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if c, err := colorful.Hex(hex); err == nil {
		a.background = color.RGBAModel.Convert(c).(color.RGBA)
		a.invalidate()
	}
}

func (a *Artwork) matte() color.RGBA {
	if a.background.A != 0 {
		return a.background
	}
	if a.light {
		return color.RGBA{255, 255, 255, 255}
	}
	return color.RGBA{A: 255}
}

// SetOrigin records where the artwork content area starts on screen, as a
// 1-based (column, row). The sixel payload is cursor-positioned there. Call
// from the layout, which is the only place that knows.
//
// No invalidation is needed on a move: the payload is re-queued on every
// panel render, always against the current origin.
func (a *Artwork) SetOrigin(col, row int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.originCol, a.originRow = col, row
}

// Origin returns the 1-based (column, row) last given to SetOrigin, so the
// layout's hand-derived coordinates can be checked against a rendered frame.
func (a *Artwork) Origin() (col, row int) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.originCol, a.originRow
}

// SleeveWidth reserves a square cover and a one-column margin on each side.
func (a *Artwork) SleeveWidth(rows int) int {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return int(math.Ceil(float64(rows)*CellAspect(a.cellW, a.cellH))) + 2
}

func (a *Artwork) Style() ArtworkStyle {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.style
}

func (a *Artwork) UsesKitty() bool { return a.Style() == StyleKitty }

// UsesSixel reports whether the cover is painted as a sixel image, whose pixels
// live outside the character grid and so need special care when the layout moves
// (a full screen erase: some terminals never erase sixel pixels under text).
// Deliberately false for StyleITerm2: iTerm2 binds image slices to the cells
// they cover, so overwriting the cells erases them and no erase is needed.
func (a *Artwork) UsesSixel() bool { return a.Style() == StyleSixel }

// SixelWork is a cover that needs encoding for the panel's current geometry.
// Style selects the wire format: a sixel DCS sized in pixels (PxW/PxH), or an
// iTerm2 OSC 1337 File= sized in cells (Cols/Rows, PxW/PxH unused).
type SixelWork struct {
	Img image.Image
	inlineKey
}

type inlineKey struct {
	revision   uint64
	background color.RGBA
	URL        string
	Style      ArtworkStyle
	PxW, PxH   int
	Cols, Rows int
}

// PendingSixel reports the encode the panel is waiting on, if any.
//
// Encoding costs tens of milliseconds; far too long for View, which runs on
// the event loop. The app performs it in a command and returns the payload via
// SetSixelPayload. Until then the panel shows a drawn preview. A resize that
// supersedes the request simply changes what's pending (MUS-29).
func (a *Artwork) PendingSixel() (SixelWork, bool) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	if a.wanted.URL == "" || a.wanted == a.encoded {
		return SixelWork{}, false
	}
	return SixelWork{Img: a.img, inlineKey: a.wanted}, true
}

// SetSixelPayload installs an encoded cover. A payload whose geometry no longer
// matches what the panel wants (the window was resized while it encoded) is
// dropped, and the next frame asks again. An empty payload records a failed
// encode for this geometry. Keep the drawing instead of retrying on each tick.
func (a *Artwork) SetSixelPayload(w SixelWork, payload string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if w.URL == "" || w.inlineKey != a.wanted {
		return false
	}
	if payload == "" {
		artworkDebugf("%s: encoding failed at %dx%d, keeping the drawn cover", a.style, w.Cols, w.Rows)
	}
	a.encoded, a.sixelPayload = w.inlineKey, payload
	return true
}

// EncodeSixel renders w to its wire format; a sixel DCS, or an iTerm2 OSC
// 1337 File= when w.Style says so. Safe to call off the event loop: it
// touches nothing on the Artwork.
func EncodeSixel(w SixelWork) (string, error) {
	if w.Style == StyleITerm2 {
		// JPEG cannot carry the transparent parts of a station logo.
		if img, ok := w.Img.(interface{ Opaque() bool }); !ok || !img.Opaque() {
			b := w.Img.Bounds()
			w.Img = scaleToRGBA(w.Img, b.Dx(), b.Dy(), w.background)
		}
		return iterm2Encode(w.Img, w.Cols, w.Rows)
	}
	return sixelEncode(w.Img, w.PxW, w.PxH, w.background)
}

// SixelDraw returns the cursor-positioned payload for the current cover and the
// 1-based screen rows it covers. Empty when no inline image is visible.
func (a *Artwork) SixelDraw() (seq string, row, rows int) {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.drawSeq, a.drawRow, a.drawRows
}

// clearSixelDraw forgets the placed image. Caller must hold a.mu.
func (a *Artwork) clearSixelDraw() {
	a.drawSeq, a.drawRow, a.drawRows = "", 0, 0
}

// TakeOOB drains the queued Kitty commands. The app writes them directly to the
// terminal (out of band of Bubble Tea's renderer): they carry image data, not
// visible text, so they must not be diffed, cached, or truncated like view
// content.
func (a *Artwork) TakeOOB() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.oob.String()
	a.oob.Reset()
	if s != "" {
		artworkDebugf("kitty: flushing %d bytes of graphics escapes to the terminal", len(s))
	}
	return s
}

func FetchArtwork(url string) ArtworkResult {
	client := &http.Client{Timeout: 15 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		return ArtworkResult{URL: url, Err: fmt.Sprintf("fetch: %v", err)}
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return ArtworkResult{URL: url, Err: fmt.Sprintf("HTTP %d", resp.StatusCode)}
	}
	img, _, err := image.Decode(resp.Body)
	if err != nil {
		return ArtworkResult{URL: url, Err: fmt.Sprintf("decode: %v", err)}
	}
	return ArtworkResult{Img: img, URL: url}
}

// Revision identifies the current sleeve without copying URLs or metadata
// into a cache key every animation frame.
func (a *Artwork) Revision() uint64 {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.revision
}

func (a *Artwork) View(th theme.Theme, width, height int) string {
	// Full lock: the hi-res path queues protocol escapes as a side effect.
	a.mu.Lock()
	defer a.mu.Unlock()

	// No cover on screen: drop any placed image so the app stops repainting it
	// over the placeholder.
	if a.loading || a.err != "" || a.img == nil {
		a.clearSixelDraw()
	}
	if a.loading {
		return cText(lipgloss.NewStyle().Foreground(th.FgMuted).Italic(true).Render("Loading..."), width, height)
	}
	if a.err != "" {
		return cText(lipgloss.NewStyle().Foreground(th.Error).Render(a.err), width, height)
	}
	if a.img == nil || height < 6 {
		return a.sleeve(th, width, height, false)
	}

	// Reserve bottom 3 lines for album info
	imgStr := a.sleeve(th, width, height-3, false)

	// Album info text
	maxW := width - 2
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	dim := lipgloss.NewStyle().Foreground(th.FgDim)

	album := truncate(a.albumName, maxW)
	artist := truncate(a.artist, maxW)

	info := centerLn(accent.Render(album), width) + "\n" + centerLn(dim.Render(artist), width)

	return imgStr + "\n" + info
}

// renderPlaceholders draws the artwork as a kitty-graphics Unicode
// placeholder grid: real pixels, rendered by the terminal itself. Queues the
// transmit/placement escapes in a.oob when the image or grid size changes
// (flushed out-of-band by the app layer). Falls back to a dot drawing if
// PNG encoding fails. Caller must hold a.mu.
func (a *Artwork) renderPlaceholders(width, height int) string {
	if grid := a.placeKitty(a.img, a.imageURL, width, height); grid != "" {
		return grid
	}
	return a.renderDrawing(width, height)
}

func (a *Artwork) placeKitty(img image.Image, url string, width, height int) string {
	bounds := img.Bounds()
	srcW := bounds.Dx()
	srcH := bounds.Dy()
	if srcW == 0 || srcH == 0 {
		return ""
	}

	cellsW, cellsH := kittyGrid(srcW, srcH, width-2, height, a.cellW, a.cellH)

	id := kittyImageID(url)

	// Reconcile terminal-side state: transmit on a new image, re-place on a
	// grid-size change. Cache hits in the app's view cache skip this whole
	// function, so escapes are only queued when something actually changed.
	if a.transmittedURL != url {
		tx := a.kittyReady
		if tx == "" || url != a.imageURL {
			// The built-in sleeve and directly supplied images have no loader.
			tx = encodeKittyCover(img, url, a.cellW, a.cellH)
		}
		if tx == "" {
			return ""
		}
		a.kittyReady = ""
		if a.kittyID != 0 && a.kittyID != id {
			artworkDebugf("kitty: delete id=%d (cover changed)", a.kittyID)
			a.oob.WriteString(kittyDelete(a.kittyID))
		}
		artworkDebugf("kitty: transmit id=%d grid=%dx%d", id, cellsW, cellsH)
		a.oob.WriteString(tx)
		a.oob.WriteString(kittyPlacement(id, cellsW, cellsH, 2))
		a.kittyID = id
		a.transmittedURL = url
		a.placedCols, a.placedRows = cellsW, cellsH
	} else if a.placedCols != cellsW || a.placedRows != cellsH {
		artworkDebugf("kitty: re-place id=%d grid=%dx%d (was %dx%d)", id, cellsW, cellsH, a.placedCols, a.placedRows)
		a.oob.WriteString(kittyPlacement(id, cellsW, cellsH, 2))
		a.placedCols, a.placedRows = cellsW, cellsH
	}

	leftPad := (width - cellsW) / 2
	if leftPad < 0 {
		leftPad = 0
	}
	topPad := (height - cellsH) / 2
	if topPad < 0 {
		topPad = 0
	}
	padStr := strings.Repeat(" ", leftPad)

	var rows []string
	for i := 0; i < topPad; i++ {
		rows = append(rows, "")
	}
	for r := 0; r < cellsH; r++ {
		rows = append(rows, padStr+kittyPlaceholderRow(id, r, cellsW))
	}
	return strings.Join(rows, "\n")
}

// CellAspect is the number of columns that occupy the height of one row.
// Assume the usual 1:2 cell when the terminal doesn't report pixel sizes.
func CellAspect(w, h int) float64 {
	if w <= 0 || h <= 0 {
		return 2
	}
	return float64(h) / float64(w)
}

// Fit to the terminal's physical rectangle. Round the shorter side to the
// nearest cell so a small square doesn't lose a full row to a fraction.
func (a *Artwork) grid(img image.Image, width, height int) (cols, rows, left, top int) {
	b := img.Bounds()
	ratio := CellAspect(a.cellW, a.cellH) * float64(b.Dx()) / float64(b.Dy())
	limit := max(1, width-2)
	cols = max(1, min(limit, int(math.Round(float64(height)*ratio))))
	rows = max(1, min(height, int(math.Round(float64(limit)/ratio))))
	return cols, rows, (width - cols) / 2, (height - rows) / 2
}

// InlineBlank is a one-column, non-breaking space. A distinct blank keeps
// the diff from erasing through a cover with a clear-to-end-of-line. When
// these cells are rewritten TermWriter can recognize them in the frame.
const InlineBlank = "\u00a0"

// Sixel and iTerm2 are painted at the cursor. Draw the same cover in cells
// until the asynchronous encoder has an image for this exact size. Only then
// reserve blank cells to receive the pixels from TermWriter.
func (a *Artwork) renderInline(width, height int) string {
	if a.originCol <= 0 || a.originRow <= 0 ||
		(a.style == StyleSixel && (a.cellW <= 0 || a.cellH <= 0)) {
		return a.renderDrawing(width, height)
	}

	cols, rows, left, top := a.grid(a.img, width, height)
	a.wanted = inlineKey{revision: a.revision, background: a.matte(), URL: a.imageURL, Style: a.style, Cols: cols, Rows: rows}
	if a.style == StyleSixel {
		a.wanted.PxW, a.wanted.PxH = cols*a.cellW, rows*a.cellH
	}
	if a.sixelPayload == "" || a.wanted != a.encoded {
		return a.renderDrawing(width, height)
	}
	a.drawRow, a.drawRows = a.originRow+top, rows
	a.drawSeq = sixelAt(a.drawRow, a.originCol+left, a.sixelPayload)
	blank := strings.Repeat(" ", left) + strings.Repeat(InlineBlank, cols)
	return strings.Repeat("\n", top) + strings.Repeat(blank+"\n", rows-1) + blank
}

func (a *Artwork) renderDrawing(width, height int) string {
	img := a.preview
	if img == nil {
		img = a.img
	}
	return a.drawCover(img, width, height)
}

// A wide, plain frame can consume several rows of a small drawing. Give
// some of that space back to the subject, retaining at least a quarter of
// the frame. Inspect every pixel in each ring, including near the corners.
// The original cover, transparent edges and wide logos stay intact.
func trimCoverFrame(img image.Image) image.Image {
	src, ok := img.(interface {
		image.RGBA64Image
		SubImage(image.Rectangle) image.Image
	})
	b := img.Bounds()
	side := min(b.Dx(), b.Dy())
	if !ok || side < 48 || max(b.Dx(), b.Dy())-side > side/20 {
		return img
	}
	base := src.RGBA64At(b.Min.X, b.Min.Y)
	if base.A != 0xffff {
		return img
	}
	// RGBA64At avoids allocating a color interface for each sample.
	plain := func(x, y int) bool {
		p := src.RGBA64At(x, y)
		// Allow for small variations in JPEG backgrounds.
		const tolerance = 8 * 257
		return p.A == base.A && max(base.R, p.R)-min(base.R, p.R) <= tolerance &&
			max(base.G, p.G)-min(base.G, p.G) <= tolerance && max(base.B, p.B)-min(base.B, p.B) <= tolerance
	}
	margin := 0
edges:
	for ; margin < side/8; margin++ {
		edge := b.Inset(margin)
		for x := edge.Min.X; x < edge.Max.X; x++ {
			if !plain(x, edge.Min.Y) || !plain(x, edge.Max.Y-1) {
				break edges
			}
		}
		for y := edge.Min.Y + 1; y < edge.Max.Y-1; y++ {
			if !plain(edge.Min.X, y) || !plain(edge.Max.X-1, y) {
				break edges
			}
		}
	}
	if margin < side/18 || margin == side/8 {
		return img
	}
	return src.SubImage(b.Inset(min(side/14, margin*3/4)))
}

// Resample the entire image together so edges cross cells cleanly.
func (a *Artwork) drawCover(img image.Image, width, height int) string {
	if width <= 0 || height <= 0 || img == nil || img.Bounds().Empty() {
		return ""
	}
	cols, rows, left, top := a.grid(img, width, height)
	sx, sy := a.sampleSize()
	samples := image.NewRGBA(image.Rect(0, 0, cols*sx, rows*sy))
	filter := draw.BiLinear
	if a.style != StyleBlocks {
		filter = draw.CatmullRom
	}
	var labels map[int]printRow
	if (a.style == StyleMosaic || a.style == StyleBraille) && a.img != nil {
		labels = a.print.draw(samples, img, cols, rows, a.albumName, a.artist)
	}
	if labels == nil {
		filter.Scale(samples, samples.Bounds(), img, img.Bounds(), draw.Src, nil)
	}
	if a.style != StyleBlocks {
		samples = sharpenCover(samples, max(1, sy/5))
	}
	profile := lipgloss.ColorProfile()
	bg := a.matte()
	var dots *dotGrid
	if a.style != StyleBlocks && a.style != StyleMosaic {
		dots = newDotGrid(samples, bg, profile)
	}
	tile := make([]rgbColor, sx*sy)
	var out strings.Builder
	pad := strings.Repeat(" ", left)
	out.WriteString(strings.Repeat("\n", top))
	for y := range rows {
		if y > 0 {
			out.WriteByte('\n')
		}
		out.WriteString(pad)
		line := labels[y]
		var prev coverCell
		for x := range cols {
			if x >= line.x && x < line.x+line.width {
				if x == line.x {
					if prev.glyph != 0 {
						out.WriteString("\x1b[0m")
						prev = coverCell{}
					}
					out.WriteString(line.text)
				}
				continue
			}
			var cell coverCell
			if dots != nil {
				cell = dots.cell(x, y)
			} else {
				visible := false
				for j := range sy {
					for i := range sx {
						p := samples.RGBAAt(x*sx+i, y*sy+j)
						visible = visible || p.A != 0
						tile[j*sx+i] = flattenPixel(p, bg)
					}
				}
				if visible {
					cell = fitCell(tile, sx, sy, a.detail)
				}
			}
			if cell.glyph == 0 {
				if prev.glyph != 0 {
					out.WriteString("\x1b[0m")
					prev = coverCell{}
				}
				out.WriteByte(' ')
				continue
			}
			switch profile {
			case termenv.Ascii:
				if dots != nil {
					out.WriteRune(cell.glyph)
				} else {
					out.WriteRune(cell.mono(a.light, tile))
				}
			case termenv.TrueColor:
				// Change both colors in a single SGR. Reset at the boundary
				// of a run, never let a painted cell tint the rest of a row.
				if prev.glyph == 0 || cell.fg != prev.fg || cell.bg != prev.bg {
					fmt.Fprintf(&out, "\x1b[38;2;%d;%d;%d;48;2;%d;%d;%dm",
						cell.fg.R, cell.fg.G, cell.fg.B, cell.bg.R, cell.bg.G, cell.bg.B)
				}
				out.WriteRune(cell.glyph)
				prev = cell
			default:
				var glyph rune
				var fg, bg lipgloss.Color
				if dots != nil {
					glyph, fg, bg = dots.indexed(cell, profile)
				} else {
					glyph, fg, bg = cell.indexed(profile, tile)
				}
				out.WriteString(lipgloss.NewStyle().Foreground(fg).Background(bg).Render(string(glyph)))
			}
		}
		if prev.glyph != 0 {
			out.WriteString("\x1b[0m")
		}
	}
	return out.String()
}

type coverCell struct {
	glyph  rune
	fg, bg rgbColor
}

func (c rgbColor) luma() int {
	return (54*int(c.R) + 183*int(c.G) + 19*int(c.B)) >> 8
}

// Without color, two equally bright regions collapse into the same ink.
// Use density for tone and keep the actual contours at high-contrast edges.
func (c coverCell) mono(light bool, pixels []rgbColor) rune {
	f, b := c.fg.luma(), c.bg.luma()
	if light {
		f, b = 255-f, 255-b
	}
	if f-b > 112 {
		return c.glyph
	}
	if b-f > 112 {
		if c.glyph >= 0x2800 && c.glyph <= 0x28ff {
			return c.glyph ^ 0xff
		}
		if c.glyph >= 0x1fb00 && c.glyph <= 0x1fb3b {
			return 0x1fb00 + (0x1fb3b - c.glyph)
		}
		switch c.glyph {
		case '▀':
			return '▄'
		case '▌':
			return '▐'
		case '▐':
			return '▌'
		case '▘':
			return '▟'
		case '▚':
			return '▞'
		case '▛':
			return '▗'
		case '▙':
			return '▝'
		case '▜':
			return '▖'
		}
	}
	l := meanColor(pixels).luma()
	if light {
		l = 255 - l
	}
	return [...]rune{'⠂', '░', '▒', '▓', '█'}[min(4, (l+36)/58)]
}

func meanColor(pixels []rgbColor) rgbColor {
	var total colorSum
	for _, p := range pixels {
		total = total.plus(colorSum{int(p.R), int(p.G), int(p.B)})
	}
	return total.mean(len(pixels))
}

// A 16-color terminal can remap every hue in its palette. Use the regular
// colors for midtones and shade toward black and white for recognizable
// shadows and highlights even on terminals with a single-hue theme.
func (c rgbColor) ansiHue() int {
	lo, hi := min(c.R, c.G, c.B), max(c.R, c.G, c.B)
	if hi-lo < 18 {
		return 8
	}
	mid := lo + (hi-lo)/2
	index := 0
	for i, v := range [...]uint8{c.R, c.G, c.B} {
		if v > mid {
			index |= 1 << i
		}
	}
	return index
}

func (c coverCell) indexed(profile termenv.Profile, pixels []rgbColor) (rune, lipgloss.Color, lipgloss.Color) {
	color := func(index int) lipgloss.Color { return lipgloss.Color(fmt.Sprint(index)) }
	if profile == termenv.ANSI {
		avg := meanColor(pixels)
		ink := color(avg.ansiHue())
		s := min(8, (avg.luma()+16)/32)
		if d := c.fg.luma() - c.bg.luma(); d > 100 {
			return c.glyph, "15", "0"
		} else if d < -100 {
			return c.glyph, "0", "15"
		}
		switch {
		case s == 0:
			return '█', "0", "0"
		case s <= 4:
			return [...]rune{'░', '▒', '▓', '█'}[s-1], ink, "0"
		default:
			return [...]rune{'░', '▒', '▓', '█'}[s-5], "15", ink
		}
	}
	f, _ := c.fg.index256()
	b, _ := c.bg.index256()
	if f != b && c.fg.distance(c.bg) > 3*24*24 {
		return c.glyph, color(f), color(b)
	}
	// Where a region is nearly flat, use a shade to interpolate between
	// palette entries. This keeps dark gradients from breaking into bands.
	avg := meanColor(pixels)
	bg, base := avg.index256()
	best := avg.distance(base)
	fg, glyph := bg, '█'
	for _, n := range []int{2, 4} {
		target := func(want, have uint8) uint8 {
			return uint8(min(255, max(0, int(have)+n*(int(want)-int(have)))))
		}
		other := rgbColor{target(avg.R, base.R), target(avg.G, base.G), target(avg.B, base.B)}
		index, alt := other.index256()
		blend := func(a, b uint8) uint8 { return uint8((int(a)*(n-1) + int(b) + n/2) / n) }
		mixed := rgbColor{blend(base.R, alt.R), blend(base.G, alt.G), blend(base.B, alt.B)}
		if err := avg.distance(mixed); err < best {
			best, fg, glyph = err, index, '▒'
			if n == 4 {
				glyph = '░'
			}
		}
	}
	return glyph, color(fg), color(bg)
}

func (c rgbColor) distance(o rgbColor) int {
	r, g, b := int(c.R)-int(o.R), int(c.G)-int(o.G), int(c.B)-int(o.B)
	return r*r + g*g + b*b
}

// Compare the closest point on the fixed xterm color cube with the gray
// ramp. Dark photographs in particular need the shades between 0 and 95.
func (c rgbColor) index256() (int, rgbColor) {
	cube := [...]int{0, 95, 135, 175, 215, 255}
	level := func(v uint8) int {
		if v < 48 {
			return 0
		}
		return max(1, (int(v)-35)/40)
	}
	r, g, b := level(c.R), level(c.G), level(c.B)
	closest := rgbColor{uint8(cube[r]), uint8(cube[g]), uint8(cube[b])}
	gray := min(23, max(0, ((int(c.R)+int(c.G)+int(c.B))/3-3)/10))
	v := uint8(8 + 10*gray)
	grayRGB := rgbColor{v, v, v}
	if c.distance(grayRGB) < c.distance(closest) {
		return 232 + gray, grayRGB
	}
	return 16 + 36*r + 6*g + b, closest
}

type colorSum struct{ r, g, b int }

func (s colorSum) plus(t colorSum) colorSum {
	return colorSum{s.r + t.r, s.g + t.g, s.b + t.b}
}

func (s colorSum) minus(t colorSum) colorSum {
	return colorSum{s.r - t.r, s.g - t.g, s.b - t.b}
}

func (s colorSum) mean(n int) rgbColor {
	return rgbColor{uint8((s.r + n/2) / n), uint8((s.g + n/2) / n), uint8((s.b + n/2) / n)}
}

func solidCell(c rgbColor) coverCell { return coverCell{'█', c, c} }

// Only part of a Braille dot's pixel box receives ink. Increase contrast
// and solve for the background that preserves the local average color,
// even when the ink hits pure black or white.
func dotColors(c coverCell, avg rgbColor, dots int) coverCell {
	// Put the smaller region in the foreground, including dark lines on
	// light paper. The rest of the cell stays painted between the dots.
	if dots > 4 {
		c.glyph ^= 0xff
		c.fg, c.bg = c.bg, c.fg
		dots = 8 - dots
	}
	pair := func(f, b, m uint8) (uint8, uint8) {
		fg := min(255, max(0, int(f)+(int(f)-int(b))/2))
		bg := (int(m)*24 - fg*dots) / (24 - dots)
		return uint8(fg), uint8(min(255, max(0, bg)))
	}
	c.fg.R, c.bg.R = pair(c.fg.R, c.bg.R, avg.R)
	c.fg.G, c.bg.G = pair(c.fg.G, c.bg.G, avg.G)
	c.fg.B, c.bg.B = pair(c.fg.B, c.bg.B, avg.B)
	return c
}
