// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI native streaming tests
// ## Date Created: 2026-12-12
// ## Description: Check link boundaries and exercise opt-in public streams through the same PCM decoder as the app.

package studio

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPublicMediaQueries(t *testing.T) {
	for _, tt := range []struct{ source, input, want string }{
		{"youtube", "What is love?", "ytsearch20:What is love?"},
		{"youtube", "https://music.youtube.com/watch?v=sMcWOaJFuw0&list=PL_123&si=private", "https://www.youtube.com/watch?v=sMcWOaJFuw0"},
		{"youtube", "https://youtu.be/sMcWOaJFuw0?t=12", "https://www.youtube.com/watch?v=sMcWOaJFuw0"},
		{"youtube", "https://music.youtube.com/playlist?list=PL_123&si=private", "https://www.youtube.com/playlist?list=PL_123"},
		{"soundcloud", "https://soundcloud.com/artist/song?token=private", "https://soundcloud.com/artist/song"},
		{"soundcloud", "https://soundcloud.com/artist/sets/test", "https://soundcloud.com/artist/sets/test"},
	} {
		got, err := sourceQuery(tt.source, tt.input)
		if err != nil || got != tt.want {
			t.Fatal(got, err)
		}
	}
	for _, s := range []string{"https://youtube.com.example.org/watch?v=abcdefghijk", "http://127.0.0.1/a/b", "file:///tmp/test", "https://foo@soundcloud.com/a/b", "https://soundcloud.com/a/b/secret", "https://youtube.com/watch?v=../../", "https://youtube.com:8080/playlist?list=PL1"} {
		for _, kind := range []string{"youtube", "soundcloud"} {
			if _, err := sourceQuery(kind, s); err == nil {
				t.Fatalf("accepted %s", s)
			}
		}
	}
}
func TestSourceRows(t *testing.T) {
	entries := []byte(`{"id":"sMcWOaJFuw0","title":"Carefree","channel":"Kevin MacLeod - Topic","duration":206}
{"id":"sMcWOaJFuw1","title":"private","availability":"private"}
{"id":"sMcWOaJFuw3","title":"[Private video]"}
{"id":"sMcWOaJFuw4","title":"[Deleted video]"}
{"id":"sMcWOaJFuw2","title":"live","live_status":"is_live"}
{"id":"../track","title":"bad"}`)
	list, err := sourceRows("youtube", entries)
	if err != nil || len(list) != 1 || list[0].Detail != "Kevin MacLeod" || list[0].MS != 206000 || !strings.HasPrefix(list[0].Artwork, "https://i.ytimg.com/") {
		t.Fatal(list, err)
	}
	sc, err := sourceRows("soundcloud", []byte(`{"id":"123","title":"Song","artist":"Artist","webpage_url":"https://soundcloud.com/name/song","duration":10.5}`))
	if err != nil || len(sc) != 1 || sc[0].MS != 10500 {
		t.Fatal(sc, err)
	}
	// With opt-in browser cookies enabled, authenticated/private entries are permitted.
	authList, err := sourceRowsWithAuth("youtube", entries, true)
	if err != nil || len(authList) != 2 {
		t.Fatalf("expected 2 entries with allowAuthenticated=true, got %d (%v)", len(authList), err)
	}
}

func TestSourceCommandCookiesOptIn(t *testing.T) {
	anon := sourceCommandWithCookies(t.Context(), "", "https://www.youtube.com/watch?v=sMcWOaJFuw0")
	joinedAnon := strings.Join(anon.Args, " ")
	if !strings.Contains(joinedAnon, "--no-cookies") || strings.Contains(joinedAnon, "--cookies-from-browser") {
		t.Fatalf("anonymous command should enforce --no-cookies, got: %s", joinedAnon)
	}
	withCookies := sourceCommandWithCookies(t.Context(), "firefox", "https://www.youtube.com/watch?v=sMcWOaJFuw0")
	joinedCookies := strings.Join(withCookies.Args, " ")
	if strings.Contains(joinedCookies, "--no-cookies") || !strings.Contains(joinedCookies, "--cookies-from-browser firefox") {
		t.Fatalf("opt-in cookies command missing --cookies-from-browser firefox: %s", joinedCookies)
	}
}

func TestNativeSelectionRetainsOnlyPublicPresentation(t *testing.T) {
	c, err := New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	rows, err := sourceRows("youtube", []byte(`{"id":"qapK8Gx6ZTo","album":"Carefree","title":"Carefree","artist":"Kevin MacLeod","duration":206,"thumbnail":"https://example.org/private-art"}`))
	if err != nil {
		t.Fatal(err)
	}
	key := rows[0].ID
	c.results[key] = rows[0]
	if c.Select([]string{key, "invalid", key}) != nil {
		t.Fatal("missing track shifted the queue index")
	}
	selected := c.Select([]string{key, key})
	clear(c.results)
	if len(selected) != 2 || selected[1].source.URL != rows[0].URL || selected[1].Album != "Carefree" {
		t.Fatal("lost track during a new search")
	}
	data, err := json.Marshal(selected)
	if err != nil || strings.Contains(string(data), "https://") || strings.Contains(string(data), "qapK8Gx6ZTo") {
		t.Fatal("source data in desktop output")
	}
}

// No provider credentials, permanent audio files or audible output. Network
// tests are opt-in because catalogs, regional rights and formats can change.
func TestNativePublicStreams(t *testing.T) {
	if os.Getenv("MUSICGUI_TEST_STREAMS") != "1" {
		t.Skip("set MUSICGUI_TEST_STREAMS=1 for public playback checks")
	}
	for _, q := range []struct{ source, key string }{{"youtube", "https://youtu.be/sMcWOaJFuw0"}, {"soundcloud", "https://soundcloud.com/kevin-9-1/carefree"}, {"iheart", "kiis"}} {
		t.Run(q.source, func(t *testing.T) {
			work, scratch := t.TempDir(), t.TempDir()
			t.Chdir(work)
			t.Setenv("TMPDIR", scratch)
			c, err := New(t.TempDir(), nil)
			if err != nil {
				t.Fatal(err)
			}
			defer c.Close()
			result := c.Query(q.source, q.key)
			if len(result.Rows) == 0 {
				t.Fatal("search", result.Error)
			}
			selected := c.Select([]string{result.Rows[0].ID})
			if len(selected) != 1 {
				t.Fatal("selection missing")
			}
			ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
			defer cancel()
			rd, wr, err := os.Pipe()
			if err != nil {
				t.Fatal(err)
			}
			defer rd.Close()
			done := make(chan error, 1)
			go func() { done <- c.Decode(ctx, selected[0], 0, wr) }()
			buf := make([]byte, 44100*8*3)
			n, err := io.ReadFull(rd, buf)
			cancel()
			if decodeErr := <-done; err != nil {
				t.Fatalf("read %d bytes: %v (%v)", n, err, decodeErr)
			}
			for _, dir := range []string{work, scratch} {
				if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
					t.Fatalf("stream cleanup failed in %s: %v (%v)", dir, entries, err)
				}
			}
			for _, v := range buf {
				if v != 0 {
					return
				}
			}
			t.Fatal("empty audio")
		})
	}
}

func TestYouTubePlaylistFailure(t *testing.T) {
	for _, msg := range []string{"ERROR: [youtube:tab] PLexample: YouTube said: The playlist does not exist.", "This playlist is private.", "Private playlist. Sign in."} {
		if playlistFailure(msg) != errPlaylistAccess {
			t.Fatal("missed access failure")
		}
	}
	if err := playlistFailure("network unavailable https://example.org/private?id=abc"); err == errPlaylistAccess || strings.Contains(err.Error(), "abc") {
		t.Fatal(err)
	}
	c, err := New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	for _, link := range []string{"https://youtu.be/sMcWOaJFuw0", "https://music.youtube.com:1234/playlist?list=PLbad", "https://other.example/?list=PLbad"} {
		if r := c.Query("checkPlaylist", link); r.Error == "" || r.PlaylistAccess {
			t.Fatal(r)
		}
	}
	rows, err := sourceRows("youtube", []byte(`{"id":"qapK8Gx6ZTo","title":"Carefree","playlist_title":"My Mix"}`))
	if err != nil || rows[0].playlistTitle != "My Mix" {
		t.Fatal("missing playlist name")
	}
}

func TestTakeoutAndTrackLinks(t *testing.T) {
	for _, input := range []string{
		"\ufeffVideo ID,Playlist Video Creation Timestamp\r\nqapK8Gx6ZTo,2026-01-01\r\nsMcWOaJFuw0,2026-02-01\r\n",
		"Playlist ID,Title\nPLxyz,Example\n\nTime Added,Video ID\n2026,qapK8Gx6ZTo\n2026,sMcWOaJFuw0",
		"https://music.youtube.com/watch?v=qapK8Gx6ZTo&list=PL123\nhttps://youtu.be/sMcWOaJFuw0?si=private",
	} {
		ids, err := playlistVideos(input)
		if err != nil || strings.Join(ids, ",") != "qapK8Gx6ZTo,sMcWOaJFuw0" {
			t.Fatal(ids, err)
		}
	}
	for _, input := range []string{"", "Playlist ID,Title\nPL123,bad", "file:///tmp/test", "https://www.youtube.com/playlist?list=PL123", "https://notyoutube.com/watch?v=sMcWOaJFuw0", "Video ID\n../track", "Video ID\n" + strings.Repeat("qapK8Gx6ZTo\n", 251)} {
		if _, err := playlistVideos(input); err == nil {
			t.Fatal("accepted invalid input")
		}
	}
}

func TestLocalYouTubePlaylistPersistence(t *testing.T) {
	root := t.TempDir()
	c, err := New(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r := c.Query("pin", `{"Link":"https://music.youtube.com/playlist?list=PL123","Title":"Mix"}`); r.Error != "" {
		t.Fatal(r.Error)
	}
	pin, err := localCopy("Mix", []string{"sMcWOaJFuw0", "unavailable", "qapK8Gx6ZTo", "sMcWOaJFuw0"}, []byte(`{"id":"qapK8Gx6ZTo","artist":"Artist - Topic","title":"Song 1","duration":20}
{"id":"sMcWOaJFuw0","artist":"Artist","title":"Song 2","duration":18,"thumbnail":"https://example.com/temporary"}`))
	if err != nil || !strings.Contains(pin.Detail, "1 unavailable") {
		t.Fatal(err, pin.Detail)
	}
	c.mu.Lock()
	_, err = c.updateShelf(pin.ID, pin)
	c.mu.Unlock()
	c.Close()
	if err != nil {
		t.Fatal(err)
	}
	fresh, err := New(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	result := fresh.Query("localPlaylist", pin.ID)
	if len(result.Rows) != 3 || result.Rows[0].Title != "Song 2" || result.Rows[1].Detail != "Artist" || result.Rows[0].ID != result.Rows[2].ID || result.Rows[1].MS != 20000 {
		t.Fatal(result)
	}
	if got := fresh.Select([]string{result.Rows[0].ID}); len(got) != 1 || !got[0].Streaming() {
		t.Fatal("local copy could not queue tracks")
	}
	if b, _ := json.Marshal(fresh.Query("pins", "")); strings.Contains(string(b), "sMcWOaJFuw0") || strings.Contains(string(b), "temporary") {
		t.Fatal("metadata in shelf")
	}
	if pins := fresh.Query("unpin", pin.ID); len(pins.Rows) != 1 || pins.Rows[0].ID != "PL123" {
		t.Fatal("original link lost")
	}
	if r := fresh.Query("localPlaylist", pin.ID); r.Error == "" {
		t.Fatal("removed copy still present")
	}
}
