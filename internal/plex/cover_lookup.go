// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI album cover lookup
// ## Date Created: 2026-12-16
// ## Description: Resolve a matched album to a front cover from the Cover Art Archive.

package plex

import (
	"bytes"
	"context"
	"fmt"
	"image"
	_ "image/png"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

var (
	mbID        = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	albumSuffix = regexp.MustCompile(`(?i)\s+(?:[-–—]\s*(?:single|ep)|(?:[-–—]\s*|[([])(?:\d{4}\s+)?remaster(?:ed)?(?:\s+\d{4})?[\])]?)$`)
	coverHTTP   = &http.Client{
		Timeout: 10 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			// The archive serves its thumbnails via archive.org and its mirrors.
			host := strings.ToLower(req.URL.Hostname())
			if len(via) >= 5 || req.URL.Scheme != "https" || req.URL.User != nil || req.URL.Port() != "" ||
				(host != "coverartarchive.org" && host != "archive.org" && !strings.HasSuffix(host, ".archive.org")) {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
)

// FindAlbumCover prefers the exact MusicBrainz release. For an iTunes match
// or a hand-entered album, resolve a release group using the album artist,
// without requiring the individual track's guests to be album artists.
func FindAlbumCover(ctx context.Context, artist, album string, match EnrichedMetadata) image.Image {
	artist, _ = SplitArtistCredit(artist)
	if ctx.Err() != nil || IsGenericArtist(artist) || IsGenericAlbum(album) {
		return nil
	}
	group := ""
	if normMeta(match.Album) == normMeta(album) {
		if mbID.MatchString(match.ReleaseID) {
			if img := archiveFront(ctx, "release", match.ReleaseID); img != nil {
				return img
			}
		}
		group = match.ReleaseGroupID
	}
	if !mbID.MatchString(group) && ctx.Err() == nil {
		group = findReleaseGroup(ctx, artist, album)
	}
	if !mbID.MatchString(group) || ctx.Err() != nil {
		return nil
	}
	return archiveFront(ctx, "release-group", group)
}

func findReleaseGroup(ctx context.Context, artist, album string) string {
	name := albumSuffix.ReplaceAllString(strings.TrimSpace(album), "")
	if normMeta(name) == "" || normMeta(artist) == "" {
		return ""
	}
	query := fmt.Sprintf(`releasegroup:"%s" AND artist:"%s"`, escapeMB(name), escapeMB(artist))
	var payload struct {
		Groups []struct {
			ID, Title string
			Type      string         `json:"primary-type"`
			Artists   []artistCredit `json:"artist-credit"`
		} `json:"release-groups"`
	}
	if !searchMusicBrainz(ctx, musicBrainzGroups, query, &payload) {
		return ""
	}
	preferred := "Album"
	switch {
	case strings.HasSuffix(strings.ToLower(album), " - single"):
		preferred = "Single"
	case strings.HasSuffix(strings.ToLower(album), " - ep"):
		preferred = "EP"
	}
	var fallback string
	for _, group := range payload.Groups {
		if !mbID.MatchString(group.ID) || normMeta(group.Title) != normMeta(name) ||
			len(group.Artists) == 0 || normMeta(group.Artists[0].Name) != normMeta(artist) {
			continue
		}
		if strings.EqualFold(group.Type, preferred) {
			return group.ID
		}
		if fallback == "" && preferred == "Album" {
			fallback = group.ID
		}
	}
	return fallback
}

func archiveFront(ctx context.Context, kind, id string) image.Image {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://coverartarchive.org/"+kind+"/"+id+"/front-500", nil)
	if err != nil {
		return nil
	}
	req.Header.Set("User-Agent", enrichUserAgent)
	resp, err := coverHTTP.Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	return decodeCover(resp.Body)
}

// Check dimensions before allocating pixels, including on local cache reads.
func decodeCover(r io.Reader) image.Image {
	const maxBytes = 6 << 20
	raw, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil || len(raw) > maxBytes {
		return nil
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || (format != "jpeg" && format != "png") || cfg.Width < 1 || cfg.Height < 1 ||
		cfg.Width > 2048 || cfg.Height > 2048 {
		return nil
	}
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	return img
}
