// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: YouTube music playlist classifier tests
// ## Date Created: 2026-12-13
// ## Description: Verify Music-category playlist classification against mock YouTube Data API v3 responses.

package youtube

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestClassifyMusicPlaylists(t *testing.T) {
	itemsByPlaylist := map[string][]string{
		"PL_music": {"m1", "m2", "m3"},
		"PL_video": {"v1", "v2", "v3"},
		"PL_mixed": {"m1", "v1", "m2", "v2"}, // 2/4 = 50% -> music
		"PL_vlog":  {"m1", "v1", "v2", "v3"}, // 1/4 = 25% -> non-music
	}
	catByVideo := map[string]string{
		"m1": MusicCategoryID,
		"m2": MusicCategoryID,
		"m3": MusicCategoryID,
		"v1": "27", // Education
		"v2": "22", // People & Blogs
		"v3": "28", // Science & Tech
	}
	var emptyCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/playlistItems":
			plID := r.URL.Query().Get("playlistId")
			if plID == "PL_empty" {
				emptyCalls.Add(1)
			}
			var resp playlistItemsResp
			for _, vid := range itemsByPlaylist[plID] {
				var it playlistItemResource
				it.ContentDetails.VideoID = vid
				resp.Items = append(resp.Items, it)
			}
			_ = json.NewEncoder(w).Encode(resp)
		case "/videos":
			var resp videosListResp
			for _, vid := range strings.Split(r.URL.Query().Get("id"), ",") {
				if cat, ok := catByVideo[vid]; ok {
					var it videoItem
					it.ID = vid
					it.Snippet.CategoryID = cat
					resp.Items = append(resp.Items, it)
				}
			}
			_ = json.NewEncoder(w).Encode(resp)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	c := &Client{
		http:    srv.Client(),
		baseURL: srv.URL,
		token:   func(context.Context) (string, error) { return "test-token", nil },
	}
	playlists := []Playlist{
		{ID: "PL_music", Name: "Synthwave", TrackCount: 3},
		{ID: "PL_video", Name: "Go Talks", TrackCount: 3},
		{ID: "PL_mixed", Name: "Half Music", TrackCount: 4},
		{ID: "PL_vlog", Name: "Vlogs", TrackCount: 4},
		{ID: "PL_empty", Name: "Empty", TrackCount: 0},
	}
	got, err := c.ClassifyMusicPlaylists(context.Background(), playlists, 5)
	if err != nil {
		t.Fatalf("ClassifyMusicPlaylists: %v", err)
	}
	if emptyCalls.Load() != 0 {
		t.Fatalf("expected 0 /playlistItems calls for empty playlist, got %d", emptyCalls.Load())
	}
	if !got["PL_music"] || got["PL_video"] || !got["PL_mixed"] || got["PL_vlog"] || got["PL_empty"] {
		t.Fatalf("unexpected classification: %+v", got)
	}
}
