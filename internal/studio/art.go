// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI station and podcast artwork
// ## Date Created: 2026-12-12
// ## Description: Resolve opaque artwork IDs to small, locally cached raster thumbnails.

package studio

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	"golang.org/x/net/html"
)

type artSource struct{ image, homepage string }

// Caller holds c.mu. Keep CDN query strings and private feed URLs out of
// both webviews. A client can only ask for an image issued by the catalog.
func (c *Catalog) present(r record) Item {
	item := r.Item
	item.Art = ""
	if validURL(r.Artwork) || validURL(r.Homepage) {
		item.Art = "/media-art/" + id(r.Artwork+"\x00"+r.Homepage)
		if len(c.images) >= 4096 {
			clear(c.images)
		}
		c.images[item.Art] = artSource{r.Artwork, r.Homepage}
	}
	return item
}

// ArtworkBytes resolves a catalog-issued /media-art/<id> path to cached PNG/JPEG bytes.
func (c *Catalog) ArtworkBytes(ctx context.Context, path string) ([]byte, error) {
	c.mu.Lock()
	source, ok := c.images[path]
	c.mu.Unlock()
	if !ok {
		return nil, errors.New("artwork not found")
	}
	ctx, cancel := context.WithTimeout(ctx, 18*time.Second)
	defer cancel()
	stop := context.AfterFunc(c.ctx, cancel)
	defer stop()
	select {
	case c.artSlots <- struct{}{}:
		defer func() { <-c.artSlots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	name := filepath.Join(c.dir, "thumbnails", filepath.Base(path))
	b, err := os.ReadFile(name)
	if err != nil || len(b) == 0 || len(b) > 1<<20 {
		b, err = c.loadArt(ctx, source)
		if err != nil {
			return nil, err
		}
		storeThumbnail(name, b)
	}
	return b, nil
}

// ArtworkImage decodes a catalog-issued /media-art/<id> thumbnail for terminal cover rendering.
func (c *Catalog) ArtworkImage(ctx context.Context, path string) (image.Image, error) {
	b, err := c.ArtworkBytes(ctx, path)
	if err != nil {
		return nil, err
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	return img, err
}

func (c *Catalog) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.NotFound(w, r)
		return
	}
	b, err := c.ArtworkBytes(r.Context(), r.URL.Path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", http.DetectContentType(b))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=86400")
	_, _ = w.Write(b)
}

func storeThumbnail(path string, b []byte) {
	dir := filepath.Dir(path)
	if os.MkdirAll(dir, 0700) != nil {
		return
	}
	f, err := os.CreateTemp(dir, ".art-*")
	if err != nil {
		return
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if f.Close() != nil || err != nil {
		return
	}
	if os.Rename(f.Name(), path) != nil {
		return
	}
	// Bound storage even after browsing many different directories.
	entries, _ := os.ReadDir(dir)
	if len(entries) <= 320 {
		return
	}
	var oldest string
	var when time.Time
	for _, e := range entries {
		if len(e.Name()) != 32 || !e.Type().IsRegular() {
			continue
		}
		if info, err := e.Info(); err == nil && (oldest == "" || info.ModTime().Before(when)) {
			oldest = e.Name()
			when = info.ModTime()
		}
	}
	if oldest != "" {
		_ = os.Remove(filepath.Join(dir, oldest))
	}
}

// Many station favicons contain multiple sizes. Accept embedded PNGs,
// never send the original container, scripts or SVG to the webview.
func iconPNG(b []byte) []byte {
	if len(b) < 6 || string(b[:4]) != "\x00\x00\x01\x00" {
		return b
	}
	count := int(binary.LittleEndian.Uint16(b[4:]))
	var best []byte
	for i := 0; i < count && 22+i*16 <= len(b); i++ {
		entry := b[6+i*16:]
		n := uint64(binary.LittleEndian.Uint32(entry[8:]))
		off := uint64(binary.LittleEndian.Uint32(entry[12:]))
		if n > uint64(len(best)) && off+n <= uint64(len(b)) && bytes.HasPrefix(b[off:off+n], []byte("\x89PNG\r\n\x1a\n")) {
			best = b[off : off+n]
		}
	}
	return best
}

func (c *Catalog) thumbnail(ctx context.Context, raw string) ([]byte, error) {
	resp, err := c.get(ctx, raw)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	const limit = 6 << 20
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(b) > limit {
		return nil, errors.New("artwork unavailable")
	}
	b = iconPNG(b)
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 || cfg.Width > 8192 || cfg.Height > 8192 || cfg.Width*cfg.Height > 16000000 {
		return nil, errors.New("unsupported image")
	}
	src, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	w, h := cfg.Width, cfg.Height
	if dim := max(w, h); dim > 384 {
		w = max(1, w*384/dim)
		h = max(1, h*384/dim)
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.ApproxBiLinear.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	var out bytes.Buffer
	if dst.Opaque() {
		err = jpeg.Encode(&out, dst, &jpeg.Options{Quality: 88})
	} else {
		err = png.Encode(&out, dst)
	}
	return out.Bytes(), err
}

// Many directory records only have an outdated favicon. Look for a
// publisher-provided touch icon or social preview before using initials.
func (c *Catalog) loadArt(ctx context.Context, source artSource) ([]byte, error) {
	if validURL(source.image) && !strings.HasSuffix(strings.ToLower(source.image), ".svg") {
		if b, err := c.thumbnail(ctx, source.image); err == nil {
			return b, nil
		}
	}
	if validURL(source.homepage) {
		_, alternates := c.stationPage(ctx, source.homepage)
		for _, raw := range alternates {
			if raw != "" && raw != source.image {
				if b, err := c.thumbnail(ctx, raw); err == nil {
					return b, nil
				}
			}
		}
	}
	return nil, errors.New("artwork unavailable")
}

func (c *Catalog) stationPage(ctx context.Context, raw string) (string, []string) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	resp, err := c.get(ctx, raw)
	if err != nil {
		return "", nil
	}
	defer resp.Body.Close()
	base := resp.Request.URL
	z := html.NewTokenizer(io.LimitReader(resp.Body, 384<<10))
	var description string
	icons := []string{"", "", "", base.ResolveReference(&url.URL{Path: "/favicon.ico"}).String()}
	for {
		kind := z.Next()
		if kind == html.ErrorToken {
			break
		}
		if kind != html.StartTagToken && kind != html.SelfClosingTagToken {
			continue
		}
		tag := z.Token()
		if tag.Data == "body" {
			break
		}
		if tag.Data != "link" && tag.Data != "meta" {
			continue
		}
		var rel, value string
		for _, attr := range tag.Attr {
			switch attr.Key {
			case "rel", "name", "property":
				rel = strings.ToLower(attr.Val)
			case "href", "content":
				value = strings.TrimSpace(attr.Val)
			}
		}
		if value == "" {
			continue
		}
		var index int
		switch rel {
		case "description", "og:description":
			if description == "" {
				description = plain(value, 1400)
			}
			continue
		case "apple-touch-icon", "apple-touch-icon-precomposed":
			index = 0
		case "og:image", "twitter:image":
			index = 1
		case "icon", "shortcut icon":
			index = 2
		default:
			continue
		}
		if u, err := base.Parse(value); err == nil && validURL(u.String()) && !strings.HasSuffix(strings.ToLower(u.Path), ".svg") {
			icons[index] = u.String()
		}
	}
	return description, icons
}
