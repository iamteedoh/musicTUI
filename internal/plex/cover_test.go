// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI album cover tests
// ## Date Created: 2026-12-16
// ## Description: Check cover matching, isolated downloads, cache persistence and safe Plex poster updates.

package plex

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/model"
)

const testRelease = "97864e54-ea8d-4c41-bad9-cb6f0ac955d5"
const testGroup = "c72b8b75-62a6-3790-995a-23a89a9cffe1"

func testArchive(t *testing.T, handle func(*http.Request, http.ResponseWriter)) {
	t.Helper()
	client := *coverHTTP
	client.Transport = fakeTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet || r.URL.Scheme != "https" || r.Header.Get("X-Plex-Token") != "" || r.Header.Get("Authorization") != "" {
			t.Fatalf("invalid public request %s", r.URL)
		}
		w := httptest.NewRecorder()
		handle(r, w)
		return w.Result(), nil
	})
	old := coverHTTP
	coverHTTP = &client
	t.Cleanup(func() { coverHTTP = old })
}

func TestAlbumCoverUsesMatchedReleaseThenGroup(t *testing.T) {
	var requests int
	testArchive(t, func(r *http.Request, w http.ResponseWriter) {
		requests++
		switch r.URL.Host + r.URL.Path {
		case "coverartarchive.org/release/" + testRelease + "/front-500":
			w.WriteHeader(http.StatusNotFound)
		case "coverartarchive.org/release-group/" + testGroup + "/front-500":
			http.Redirect(w, r, "https://archive.org/download/matched.jpg", http.StatusTemporaryRedirect)
		case "archive.org/download/matched.jpg":
			http.Redirect(w, r, "https://mirror.us.archive.org/cover.jpg", http.StatusFound)
		case "mirror.us.archive.org/cover.jpg":
			_ = jpeg.Encode(w, image.NewRGBA(image.Rect(0, 0, 13, 15)), nil)
		default:
			t.Fatalf("unexpected archive request %s", r.URL)
		}
	})
	meta := EnrichedMetadata{Album: "The Greatest Hits", ReleaseID: testRelease, ReleaseGroupID: testGroup}
	got := FindAlbumCover(t.Context(), "Texas feat. Method Man", meta.Album, meta)
	if got == nil || got.Bounds().Dx() != 13 || requests != 4 {
		t.Fatalf("no matched cover after %d requests", requests)
	}
}

func TestAlbumCoverResolvesExactAlbumAndPrimaryArtist(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("X-Plex-Token") != "" || r.URL.Query().Get("query") != `releasegroup:"The Greatest Hits" AND artist:"Texas"` {
			t.Errorf("invalid cover lookup %v", r.URL)
		}
		if calls == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		fmt.Fprintf(w, `{"release-groups":[
			{"id":"%s","title":"The Greatest Hits","artist-credit":[{"name":"Not Texas"}]},
			{"id":"%s","title":"The Greatest Hits Tour","artist-credit":[{"name":"Texas"}]},
			{"id":"../../bad","title":"The Greatest Hits","artist-credit":[{"name":"Texas"}]},
			{"id":"%s","title":"The Greatest Hits","primary-type":"Album","artist-credit":[{"name":"Texas"}]}
		]}`, testRelease, testRelease, testGroup)
	}))
	defer srv.Close()
	old := musicBrainzGroups
	musicBrainzGroups = srv.URL
	defer func() { musicBrainzGroups = old }()
	testArchive(t, func(r *http.Request, w http.ResponseWriter) {
		if r.URL.Path != "/release-group/"+testGroup+"/front-500" {
			t.Fatalf("wrong release group %s", r.URL)
		}
		_ = png.Encode(w, image.NewRGBA(image.Rect(0, 0, 7, 7)))
	})
	// A song match from a different album must never override a typed album.
	mismatch := EnrichedMetadata{Album: "White on Blonde", ReleaseID: testRelease}
	img := FindAlbumCover(t.Context(), "Texas feat. Method Man", "The Greatest Hits (Remastered)", mismatch)
	if img == nil || img.Bounds().Dx() != 7 || calls != 2 {
		t.Fatalf("failed to resolve entered album after %d calls", calls)
	}
}

func TestAlbumCoverRejectsInvalidDownloads(t *testing.T) {
	for _, dest := range []string{"http://archive.org/image", "https://other.invalid/", "https://archive.org.example.org/", "https://user@archive.org/", "https://archive.org:8888/"} {
		r, _ := http.NewRequest(http.MethodGet, dest, nil)
		if coverHTTP.CheckRedirect(r, nil) == nil {
			t.Errorf("unsafe archive redirect %q", dest)
		}
	}
	var raw bytes.Buffer
	_ = png.Encode(&raw, image.NewRGBA(image.Rect(0, 0, 2049, 1)))
	if decodeCover(&raw) != nil || decodeCover(strings.NewReader("not an image")) != nil {
		t.Fatal("accepted invalid image")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	testArchive(t, func(*http.Request, http.ResponseWriter) { t.Fatal("no archive request expected") })
	meta := EnrichedMetadata{Album: "Album", ReleaseID: testRelease}
	if FindAlbumCover(ctx, "Texas", meta.Album, meta) != nil || FindAlbumCover(t.Context(), "Unknown", meta.Album, meta) != nil {
		t.Fatal("lookup ran without valid track identity")
	}
}

func coverTrack() model.Track {
	return model.Track{ID: "plex:10", Name: "Song", PlexPart: "/library/parts/10/a.flac",
		Artists: []model.Artist{{Name: "Artist feat. Guest"}}, Album: &model.AlbumRef{ID: "77", Name: "Album"}}
}

func TestAlbumOverrideDoesNotBorrowAPlaceholder(t *testing.T) {
	t.Setenv(config.DirEnvVar, t.TempDir())
	const server = "https://example.invalid"
	track := coverTrack()
	track.Album.Name = "Unknown"
	track.Album.ImageURL = "/library/metadata/77/thumb/1"
	tracks := []model.Track{track, track}
	tracks[1].ID = "plex:11"
	if err := SaveTrackOverride(server, track.ID, TrackOverride{Album: "Texas 25", AlbumSet: true}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if !ApplyTrackOverrides(server, tracks) || tracks[0].Album.Name != "Texas 25" ||
			tracks[0].CoverURL() != "" || tracks[0].PlexParent != track.Album ||
			tracks[1].CoverURL() != track.Album.ImageURL || tracks[1].Album.Name != "Unknown" {
			t.Fatal("shared artwork leaked into an edited track or a sibling lost its poster")
		}
	}
	SetTrackAlbum(&tracks[0], "77", "Other", true)
	SetTrackAlbum(&tracks[0], "77", "UNKNOWN", true)
	if tracks[0].PlexParent != nil || tracks[0].CoverURL() != track.Album.ImageURL {
		t.Fatal("editing back to the parent album did not restore its artwork")
	}
	SetTrackAlbum(&tracks[0], "77", "Renamed", false)
	if tracks[0].PlexParent != nil || tracks[0].CoverURL() != track.Album.ImageURL {
		t.Fatal("renaming the actual Plex album lost its artwork")
	}
}

func TestPlexCoverCacheIsPerTrackAndHonorsNewPosters(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(config.DirEnvVar, dir)
	c := &Client{server: "https://example.invalid", http: privateHTTP()}
	c.http.Transport = fakeTransport(func(r *http.Request) (*http.Response, error) {
		t.Fatalf("local cover triggered Plex call %s", r.URL)
		return nil, nil
	})
	track := coverTrack()
	track.Album.ImageURL = "/library/metadata/77/thumb/1"
	img := image.NewRGBA(image.Rect(0, 0, 17, 18))
	if err := SaveTrackOverride(c.server, track.ID, TrackOverride{Album: "Album", AlbumSet: true}); err != nil {
		t.Fatal(err)
	}
	ref, uploaded, err := c.SaveAlbumCover(t.Context(), track, img, false)
	if err != nil || ref == "" || uploaded {
		t.Fatalf("cache = %q, %v, %v", ref, uploaded, err)
	}
	if err := SaveTrackOverride(c.server, track.ID, TrackOverride{Year: 2001, YearSet: true}); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(localCoverPath(dir, ref))
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0600) {
		t.Fatalf("expected private JPEG %v (%v)", info, err)
	}
	loaded := []model.Track{track, track}
	loaded[1].ID = "plex:11"
	loaded[0].Album = &model.AlbumRef{ID: "77", Name: "Unknown", ImageURL: track.Album.ImageURL}
	ApplyTrackOverrides(c.server, loaded)
	if loaded[0].CoverURL() != ref || loaded[0].Year != 2001 || loaded[1].CoverURL() != track.Album.ImageURL {
		t.Fatal("local album, year or cover lost or applied to a sibling")
	}
	loaded[0] = track
	loaded[0].Album = &model.AlbumRef{ID: "77", Name: "Unknown", ImageURL: "/library/metadata/77/thumb/2"}
	ApplyTrackOverrides(c.server, loaded)
	if loaded[0].CoverURL() != ref {
		t.Fatal("a change to the unrelated parent's thumbnail displaced the corrected cover")
	}
	got, err := c.Cover(t.Context(), loaded[0].CoverURL())
	if err != nil || got.Bounds() != img.Bounds() {
		t.Fatalf("reload cover: %v", err)
	}
	for _, bad := range []string{"plex-cover:../plex.json", "plex-cover:" + strings.Repeat("/", 64), "https://example.org/image"} {
		if _, err := c.Cover(t.Context(), bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
	fresh := []model.Track{track}
	ApplyTrackOverrides("https://other.invalid", fresh)
	if fresh[0].PlexCover != "" {
		t.Fatal("cover leaked across servers")
	}
	fresh[0].Album = &model.AlbumRef{ID: "77", Name: "Album", ImageURL: "/library/metadata/77/thumb/2"}
	ApplyTrackOverrides(c.server, fresh)
	if fresh[0].PlexCover != "" {
		t.Fatal("cached artwork hid a new Plex poster")
	}
	if err := os.Remove(localCoverPath(dir, ref)); err != nil {
		t.Fatal(err)
	}
	fresh[0] = track
	ApplyTrackOverrides(c.server, fresh)
	if fresh[0].PlexCover != "" {
		t.Fatal("missing file hid native cover")
	}
	if err := DeleteTrackOverride(c.server, track.ID); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "plex_overrides.json"))
	if err != nil || strings.Contains(string(raw), ref) {
		t.Fatalf("override still stored: %v", err)
	}
}

func TestPlexPosterRequiresVerifiedEmptySingleTrackAlbum(t *testing.T) {
	for _, tc := range []struct {
		name            string
		requests, posts int
		uploaded        bool
	}{
		{"empty", 3, 1, true}, {"shared", 0, 0, false}, {"known poster", 0, 0, false}, {"new poster", 1, 0, false},
		{"sibling", 2, 0, false}, {"moved", 2, 0, false}, {"denied", 3, 1, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv(config.DirEnvVar, t.TempDir())
			track := coverTrack()
			if tc.name == "known poster" {
				track.Album.ImageURL = "/library/metadata/77/thumb/5"
			}
			c := &Client{server: "https://plex.invalid", token: "fixture", http: privateHTTP()}
			requests, posts := 0, 0
			c.http.Transport = fakeTransport(func(r *http.Request) (*http.Response, error) {
				requests++
				if r.URL.Host != "plex.invalid" || r.Header.Get("X-Plex-Token") != "fixture" || r.URL.RawQuery != "" {
					t.Fatalf("unexpected Plex request %s", r.URL)
				}
				w := httptest.NewRecorder()
				switch r.Method + " " + r.URL.Path {
				case "GET /library/metadata/77":
					thumb := ""
					if tc.name == "new poster" {
						thumb = "/library/metadata/77/thumb/1"
					}
					fmt.Fprintf(w, `{"MediaContainer":{"Metadata":[{"type":"album","ratingKey":"77","title":"Album","thumb":%q}]}}`, thumb)
				case "GET /library/metadata/77/children":
					count, id := 1, "10"
					if tc.name == "sibling" {
						count = 2
					}
					if tc.name == "moved" {
						id = "999"
					}
					fmt.Fprintf(w, `{"MediaContainer":{"totalSize":%d,"Metadata":[{"type":"track","ratingKey":%q,"parentRatingKey":"77"}]}}`, count, id)
				case "POST /library/metadata/77/poster":
					posts++
					if img, err := jpeg.Decode(io.LimitReader(r.Body, 1<<20)); err != nil || img.Bounds().Dx() != 12 || r.Header.Get("Content-Type") != "image/jpeg" {
						t.Fatal("Plex did not receive a JPEG")
					}
					if tc.name == "denied" {
						w.WriteHeader(http.StatusForbidden)
					}
				default:
					t.Fatalf("unexpected request %s %s", r.Method, r.URL)
				}
				return w.Result(), nil
			})
			ref, uploaded, err := c.SaveAlbumCover(t.Context(), track, image.NewRGBA(image.Rect(0, 0, 12, 12)), tc.name != "shared")
			if err != nil || ref == "" || uploaded != tc.uploaded || requests != tc.requests || posts != tc.posts {
				t.Fatalf("ref=%q uploaded=%v requests=%d posts=%d err=%v", ref, uploaded, requests, posts, err)
			}
			if _, err := c.Cover(t.Context(), ref); err != nil {
				t.Fatalf("missing local fallback: %v", err)
			}
		})
	}
}
