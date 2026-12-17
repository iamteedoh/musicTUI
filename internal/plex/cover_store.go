// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI Plex album cover storage
// ## Date Created: 2026-12-16
// ## Description: Cache validated covers per track and fill empty single-track Plex album posters.

package plex

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/jpeg"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/model"
)

const localCoverPrefix = "plex-cover:"

// Bind a local cover to the original Plex thumbnail as well as the corrected
// album. A new poster chosen in Plex takes precedence after a refresh
// only when the track still belongs to that album.
type coverOverride struct {
	Ref     string `json:"ref"`
	Artist  string `json:"artist"`
	Album   string `json:"album"`
	AlbumID string `json:"album_id"`
	Thumb   string `json:"thumb,omitempty"`
}

func (o coverOverride) matches(dir string, track model.Track) bool {
	artist, _ := SplitArtistCredit(track.ArtistNames())
	if track.Album == nil || o.AlbumID != track.Album.ID || (track.PlexParent == nil && o.Thumb != track.Album.ImageURL) ||
		!strings.EqualFold(o.Artist, artist) || !strings.EqualFold(o.Album, track.Album.Name) {
		return false
	}
	path := localCoverPath(dir, o.Ref)
	info, err := os.Lstat(path)
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

func localCoverPath(dir, ref string) string {
	key, ok := strings.CutPrefix(ref, localCoverPrefix)
	if !ok || len(key) != sha256.Size*2 {
		return ""
	}
	if _, err := hex.DecodeString(key); err != nil {
		return ""
	}
	return filepath.Join(dir, "plex_covers", key+".jpg")
}

func readLocalCover(ref string) (image.Image, error) {
	dir, err := config.ConfigDir()
	if err != nil {
		return nil, err
	}
	path := localCoverPath(dir, ref)
	if path == "" {
		return nil, errors.New("Invalid cover reference")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img := decodeCover(f)
	if img == nil {
		return nil, errors.New("Invalid cached artwork")
	}
	return img, nil
}

// SaveAlbumCover stores only re-encoded image pixels. Both players can use
// the local copy immediately, including when a poster upload is unavailable.
func (c *Client) SaveAlbumCover(ctx context.Context, track model.Track, img image.Image, allowUpload bool) (ref string, uploaded bool, err error) {
	key, ok := strings.CutPrefix(track.ID, "plex:")
	if !ok || !numericID(key) || img == nil || track.Album == nil || IsGenericAlbum(track.Album.Name) {
		return "", false, errors.New("Missing track, album or cover")
	}
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 92}); err != nil {
		return "", false, err
	}
	dir, err := config.ConfigDir()
	if err != nil {
		return "", false, err
	}
	hash := sha256.Sum256(buf.Bytes())
	ref = localCoverPrefix + hex.EncodeToString(hash[:])
	path := localCoverPath(dir, ref)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return "", false, err
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".cover-*")
	if err != nil {
		return "", false, err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(buf.Bytes()); err != nil {
		f.Close()
		return "", false, err
	}
	if err = f.Close(); err != nil {
		return "", false, err
	}
	if err = os.Rename(f.Name(), path); err != nil {
		return "", false, err
	}
	artist, _ := SplitArtistCredit(track.ArtistNames())
	err = mutateOverrides(func(m map[string]TrackOverride) bool {
		if ctx.Err() != nil {
			return false
		}
		k := overrideKey(c.server, track.ID)
		ov := m[k]
		ov.Cover = &coverOverride{Ref: ref, Artist: artist, Album: track.Album.Name, AlbumID: track.Album.ID, Thumb: track.Album.ImageURL}
		m[k] = ov
		return true
	})
	if err != nil {
		return "", false, err
	}
	if err = ctx.Err(); err != nil {
		return "", false, err
	}
	if allowUpload && track.PlexParent == nil && track.Album.ImageURL == "" && numericID(track.Album.ID) {
		uploaded = c.fillEmptyPoster(ctx, key, track.Album, buf.Bytes())
	}
	return ref, uploaded, nil
}

// Even a full library may omit unplayable siblings. Verify the live album,
// its only child and the absence of existing artwork before writing to Plex.
func (c *Client) fillEmptyPoster(ctx context.Context, trackKey string, album *model.AlbumRef, jpegData []byte) bool {
	path := "/library/metadata/" + album.ID
	data, err := c.list(ctx, path)
	if err != nil || len(data.Metadata) != 1 {
		return false
	}
	parent := data.Metadata[0]
	if parent.Type != "album" || parent.RatingKey != album.ID || parent.Thumb != "" ||
		parent.LeafCount > 1 || !strings.EqualFold(parent.Title, album.Name) {
		return false
	}
	children, err := c.list(ctx, path+"/children")
	if err != nil || len(children.Metadata) != 1 || children.TotalSize > 1 || children.Offset != 0 ||
		(parent.LeafCount != 1 && children.TotalSize != 1) {
		return false
	}
	t := children.Metadata[0]
	if t.Type != "track" || t.RatingKey != trackKey || t.ParentRatingKey != album.ID || t.ParentThumb != "" || t.Thumb != "" {
		return false
	}
	body, err := c.requestBody(ctx, http.MethodPost, path+"/poster", bytes.NewReader(jpegData), "image/jpeg")
	if err != nil {
		return false
	}
	body.Close()
	return true
}
