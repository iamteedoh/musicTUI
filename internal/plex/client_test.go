// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI Plex tests
// ## Date Created: 2026-12-12
// ## Description: Check authentication, library filtering, pagination, lyrics and profile privacy.

package plex

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/model"
)

func TestMusicFoldersAndPagination(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Plex-Token") != "fixture" || strings.Contains(r.URL.String(), "fixture") {
			t.Error("token must travel by header only")
		}
		switch r.URL.Path {
		case "/library/sections":
			fmt.Fprint(w, `{"MediaContainer":{"Directory":[{"key":"1","type":"movie"},{"key":"7","title":"音楽","type":"artist","Location":[{"path":"/Albums"}]}]}}`)
		case "/library/sections/7/all":
			if r.URL.Query().Get("type") != "10" {
				t.Error("expected track query")
			}
			switch r.URL.Query().Get("X-Plex-Container-Start") {
			case "0":
				fmt.Fprint(w, `{"MediaContainer":{"totalSize":2,"Metadata":[{"ratingKey":"23","Media":[{"Part":[{"key":"/library/parts/23/song.mp3","file":"/Albums-extra/song.mp3"}]}]}]}}`)
			case "1":
				fmt.Fprint(w, `{"MediaContainer":{"offset":1,"totalSize":2,"Metadata":[{"ratingKey":"24","title":"夜空\u001b","parentTitle":"Moon","grandparentTitle":"Echo","duration":42000,"Media":[{"Part":[{"key":"/library/parts/24/song.flac","file":"/Albums/Live/song.flac"}]}]}]}}`)
			default:
				t.Error("bad offset")
				w.WriteHeader(400)
			}
		case "/library/metadata/24":
			fmt.Fprint(w, `{"MediaContainer":{"Metadata":[{"Media":[{"Part":[{"Stream":[{"streamType":4,"key":"/library/streams/3","format":"lrc"}]}]}]}]}}`)
		case "/library/streams/3":
			fmt.Fprint(w, "[00:01.2]hello")
		default:
			t.Errorf("unexpected path %q", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	c, err := New(Profile{Server: server.URL + "/", Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	libs, err := c.Libraries(ctx)
	if err != nil || len(libs) != 2 || libs[1].Folder != "/Albums" {
		t.Fatalf("libraries %v %v", libs, err)
	}
	tracks, err := c.Tracks(ctx, libs[1])
	if err != nil || len(tracks) != 1 {
		t.Fatalf("tracks %v %v", tracks, err)
	}
	track := tracks[0]
	if track.Name != "夜空" || track.ArtistNames() != "Echo" || track.Duration != 42*time.Second {
		t.Fatal(track)
	}
	url, token, err := c.Stream(track.PlexPart)
	if err != nil || url != server.URL+"/library/parts/24/song.flac" || token != "fixture" {
		t.Error("invalid media URL or header")
	}
	if got := c.Lyrics(ctx, track.ID); got != "[00:01.2]hello" {
		t.Fatal(got)
	}
}

func TestDenyRedirectsAndForeignParts(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("followed redirect") }))
	defer target.Close()
	server := httptest.NewServer(http.RedirectHandler(target.URL, 302))
	defer server.Close()
	c, _ := New(Profile{Server: server.URL, Token: "fixture"})
	if _, err := c.Libraries(context.Background()); err == nil || strings.Contains(err.Error(), "fixture") {
		t.Fatal("unsafe redirect handling")
	}
	for _, path := range []string{target.URL, "//elsewhere", "/library/parts/../../", "/library/parts/file?X-Plex-Token=other"} {
		if _, _, err := c.Stream(path); err == nil {
			t.Error("accepted foreign or unsafe part")
		}
	}
}

func TestPrivateProfile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv(config.DirEnvVar, dir)
	t.Setenv("MUSICTUI_PLEX_TOKEN", "fixture")
	p := Profile{Server: "https://example.org", Library: Library{Key: "4"}}
	if _, err := New(p); err != nil {
		t.Fatal(err)
	}
	if err := p.Save(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "plex.json")
	if got := Load(); got != p {
		t.Fatal("environment token persisted or profile did not round trip")
	}
	info, err := os.Stat(path)
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0) {
		t.Fatal("insecure profile permissions")
	}
}

func TestAudioPlaylistPagesAndWrites(t *testing.T) {
	var writes []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Plex-Token") != "fixture" || r.Header.Get("Accept") != "application/json" || strings.Contains(r.RequestURI, "fixture") {
			t.Error("expected authenticated JSON without token in URL")
		}
		q := r.URL.Query()
		if r.Method != http.MethodGet {
			if q.Get("uri") != "server://machine/com.plexapp.plugins.library/library/metadata/5" {
				t.Error("wrong item URI")
			}
			if r.Method == "POST" && (q.Get("type") != "audio" || q.Get("title") != "Night & Day" || q.Get("smart") != "0") {
				t.Error("wrong playlist parameters")
			}
			writes = append(writes, r.Method+" "+r.URL.Path)
			w.WriteHeader(http.StatusCreated)
			return
		}
		switch r.URL.Path {
		case "/identity":
			fmt.Fprint(w, `{"MediaContainer":{"machineIdentifier":"machine"}}`)
		case "/playlists":
			if q.Get("playlistType") != "audio" {
				t.Error("playlist filter")
			}
			if q.Get("X-Plex-Container-Start") == "0" {
				fmt.Fprint(w, `{"MediaContainer":{"totalSize":3,"Metadata":[{"ratingKey":"12","title":"Mix","playlistType":"audio","leafCount":4},{"ratingKey":"13","playlistType":"video"}]}}`)
			} else {
				fmt.Fprint(w, `{"MediaContainer":{"totalSize":3,"offset":2,"Metadata":[{"ratingKey":"14","playlistType":"audio","smart":true}]}}`)
			}
		case "/playlists/12/items":
			if q.Get("X-Plex-Container-Start") == "0" {
				fmt.Fprint(w, `{"MediaContainer":{"totalSize":4,"Metadata":[{"ratingKey":"5"},{"ratingKey":"7"}]}}`)
			} else {
				fmt.Fprint(w, `{"MediaContainer":{"totalSize":4,"offset":2,"Metadata":[{"ratingKey":"3"},{"ratingKey":"5"}]}}`)
			}
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	c, err := New(Profile{Server: server.URL, Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	lists, err := c.Playlists(t.Context())
	if err != nil || len(lists) != 2 || lists[0].ID != "12" || !lists[1].Smart {
		t.Fatalf("lists: %#v %v", lists, err)
	}
	library := []model.Track{{ID: "plex:3"}, {ID: "plex:5"}}
	tracks, skipped, err := c.PlaylistTracks(t.Context(), "12", library)
	if err != nil || skipped != 1 || len(tracks) != 3 || tracks[0].ID != "plex:5" || tracks[1].ID != "plex:3" || tracks[2].ID != "plex:5" {
		t.Fatalf("lost order or duplicates: %#v %v", tracks, err)
	}
	if err = c.SaveTrack(t.Context(), "", "Night & Day", "plex:5"); err != nil {
		t.Fatal(err)
	}
	if err = c.SaveTrack(t.Context(), "12", "", "plex:5"); err != nil {
		t.Fatal(err)
	}
	if c.SaveTrack(t.Context(), "12", "", "spotify:5") == nil || c.SaveTrack(t.Context(), "../12", "", "plex:5") == nil {
		t.Fatal("accepted invalid input")
	}
	if strings.Join(writes, ",") != "POST /playlists,PUT /playlists/12/items" {
		t.Fatalf("wrong writes %v", writes)
	}
}

func TestMixFallsBackToAlbumTags(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("type") != "9" {
			t.Error("expected albums")
		}
		fmt.Fprint(w, `{"MediaContainer":{"totalSize":1,"Metadata":[{"ratingKey":"42","Genre":[{"tag":"Hip Hop"}],"year":1998}]}}`)
	}))
	defer srv.Close()
	client, err := New(Profile{Server: srv.URL, Token: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	album := &model.AlbumRef{ID: "42"}
	source := []model.Track{{Album: album}, {Album: album, Genres: []string{"Rap"}, Year: 1997}}
	got, err := client.MixLibrary(context.Background(), Library{Key: "1"}, source)
	if err != nil || len(got[0].Genres) != 1 || got[0].Genres[0] != "Hip-Hop" || got[0].Year != 1998 || got[1].Year != 1997 || got[1].Genres[0] != "Rap" || source[0].Year != 0 {
		t.Fatalf("%v %+v", err, got)
	}
}

func TestUpdateTrackWritesBackToPlex(t *testing.T) {
	type putCall struct {
		path  string
		query map[string]string
	}
	var puts []putCall
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Plex-Token") != "secret-token" || strings.Contains(r.URL.String(), "secret-token") {
			t.Error("token must travel by header only")
		}
		if r.Method == http.MethodGet && r.URL.Path == "/library/metadata/99" {
			fmt.Fprint(w, `{"MediaContainer":{"librarySectionID":7,"Metadata":[{"ratingKey":"99","parentRatingKey":"55","grandparentRatingKey":"12"}]}}`)
			return
		}
		if r.Method == http.MethodPut {
			q := map[string]string{}
			for k := range r.URL.Query() {
				q[k] = r.URL.Query().Get(k)
			}
			puts = append(puts, putCall{path: r.URL.Path, query: q})
			w.WriteHeader(http.StatusOK)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()

	c, err := New(Profile{Server: srv.URL, Token: "secret-token"})
	if err != nil {
		t.Fatal(err)
	}

	// Track-only edit: only sends type=10, never touches parent album.
	err = c.UpdateTrack(context.Background(), TrackEdit{
		TrackID:     "plex:42",
		SectionKey:  "3",
		Title:       "Midnight Rain\x1b",
		Artist:      "Echo Band",
		TrackNumber: 4,
		TrackNumSet: true,
	})
	if err != nil {
		t.Fatalf("track-only edit failed: %v", err)
	}
	if len(puts) != 1 || puts[0].path != "/library/sections/3/all" ||
		puts[0].query["type"] != "10" || puts[0].query["id"] != "42" ||
		puts[0].query["title.value"] != "Midnight Rain" || puts[0].query["title.locked"] != "1" ||
		puts[0].query["titleSort.value"] != "Midnight Rain" || puts[0].query["titleSort.locked"] != "1" ||
		puts[0].query["originalTitle.value"] != "Echo Band" || puts[0].query["originalTitle.locked"] != "1" ||
		puts[0].query["index.value"] != "4" || puts[0].query["index.locked"] != "1" {
		t.Fatalf("unexpected track-only PUT: %#v", puts)
	}

	// Track + album + year edit with metadata fallback for section, album, and artist IDs.
	puts = nil
	err = c.UpdateTrack(context.Background(), TrackEdit{
		TrackID:     "plex:99",
		Title:       "The New Title",
		Artist:      "",
		Album:       "A Corrected Album",
		AlbumSet:    true,
		Year:        2021,
		ReleaseDate: "2021-05-14",
		YearSet:     true,
	})
	if err != nil {
		t.Fatalf("track+album edit failed: %v", err)
	}
	if len(puts) != 2 {
		t.Fatalf("expected 2 PUTs (track + album), got %d: %#v", len(puts), puts)
	}
	if puts[0].path != "/library/sections/7/all" || puts[0].query["type"] != "10" || puts[0].query["originalTitle.locked"] != "0" ||
		puts[0].query["titleSort.value"] != "New Title" || puts[0].query["titleSort.locked"] != "1" {
		t.Fatalf("unexpected track PUT: %#v", puts[0])
	}
	if puts[1].path != "/library/sections/7/all" || puts[1].query["type"] != "9" || puts[1].query["id"] != "55" ||
		puts[1].query["artist.id.value"] != "12" ||
		puts[1].query["title.value"] != "A Corrected Album" || puts[1].query["title.locked"] != "1" ||
		puts[1].query["titleSort.value"] != "Corrected Album" || puts[1].query["titleSort.locked"] != "1" ||
		puts[1].query["originallyAvailableAt.value"] != "2021-05-14" || puts[1].query["originallyAvailableAt.locked"] != "1" ||
		puts[1].query["year.value"] != "" {
		t.Fatalf("unexpected album PUT: %#v", puts[1])
	}

	// Year-only fallback without ReleaseDate formats as YYYY-01-01.
	puts = nil
	err = c.UpdateTrack(context.Background(), TrackEdit{
		TrackID:    "plex:42",
		SectionKey: "3",
		AlbumID:    "55",
		Title:      "Midnight Rain",
		Artist:     "Echo Band",
		Year:       1982,
		YearSet:    true,
	})
	if err != nil {
		t.Fatalf("year-only edit failed: %v", err)
	}
	if len(puts) != 2 || puts[1].query["originallyAvailableAt.value"] != "1982-01-01" || puts[1].query["originallyAvailableAt.locked"] != "1" {
		t.Fatalf("unexpected year-only album PUT: %#v", puts)
	}

	// Validation rejects bad IDs, empty title, invalid year.
	for _, bad := range []TrackEdit{
		{TrackID: "spotify:123", SectionKey: "3", Title: "Song"},
		{TrackID: "plex:42", SectionKey: "3", Title: "   "},
		{TrackID: "plex:42", SectionKey: "3", Title: "Song", AlbumID: "5", AlbumSet: true, Album: " "},
		{TrackID: "plex:42", SectionKey: "3", Title: "Song", AlbumID: "5", YearSet: true, Year: 99},
	} {
		if c.UpdateTrack(context.Background(), bad) == nil {
			t.Fatalf("accepted invalid edit: %+v", bad)
		}
	}
}

func TestUpdateTrackForbiddenDoesNotLeakToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()
	c, _ := New(Profile{Server: srv.URL, Token: "top-secret-token"})
	err := c.UpdateTrack(context.Background(), TrackEdit{TrackID: "plex:1", SectionKey: "2", Title: "Fix"})
	if err == nil || !strings.Contains(err.Error(), "admin") || strings.Contains(err.Error(), "top-secret-token") {
		t.Fatalf("unexpected forbidden error: %v", err)
	}
}
