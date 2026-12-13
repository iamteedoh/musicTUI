// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: YouTube account playlist tests
// ## Date Created: 2026-12-13
// ## Description: Verify smart pinning, private local copies, deduplication, and privacy transitions.

package studio

import (
	"fmt"
	"strings"
	"testing"
)

func TestYouTubeAccountSmartSaveAndTransitions(t *testing.T) {
	c, err := New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	// Pin a public playlist
	item, shelf, err := c.PinYouTubePlaylist("PLpub12345", "Road Trip", 12)
	if err != nil {
		t.Fatalf("PinYouTubePlaylist: %v", err)
	}
	if item.ID != "PLpub12345" || item.Kind != "playlist" || item.Detail != "Pinned · 12 tracks" {
		t.Fatalf("unexpected pinned item: %+v", item)
	}
	if len(shelf) != 1 {
		t.Fatalf("expected 1 shelf item, got %d", len(shelf))
	}

	// Transition same playlist ID to private local copy -> replaces pin without duplicate
	priv, shelf, err := c.SaveYouTubePrivatePlaylist("PLpub12345", "Road Trip", 4, []AccountTrack{
		{VideoID: "abcdefghijk", Title: "Song One", Artist: "Artist A - Topic", Seconds: 210},
		{VideoID: "abcdefghijk", Title: "Song One", Artist: "Artist A", Seconds: 210}, // duplicate
		{VideoID: "1234567890a", Title: "Deleted video", Artist: "", Seconds: 0},      // unavailable
		{VideoID: "bad", Title: "Bad ID", Artist: "X", Seconds: 100},                  // invalid ID
		{VideoID: "zyxwvutsrq9", Title: "Song Two", Artist: "Artist B", Seconds: 185},
	})
	if err != nil {
		t.Fatalf("SaveYouTubePrivatePlaylist: %v", err)
	}
	if priv.ID != "copy_yt_PLpub12345" || priv.Kind != "localPlaylist" {
		t.Fatalf("unexpected private item: %+v", priv)
	}
	if !strings.Contains(priv.Detail, "Private copy · 2 tracks") || !strings.Contains(priv.Detail, "2 unavailable") {
		t.Fatalf("unexpected detail: %q", priv.Detail)
	}
	if len(shelf) != 1 {
		t.Fatalf("expected pin to be replaced without duplicate, got %d items: %+v", len(shelf), shelf)
	}

	// Verify localPlaylist returns playable canonical tracks
	loaded := c.Query("localPlaylist", priv.ID)
	if loaded.Error != "" || len(loaded.Rows) != 2 {
		t.Fatalf("localPlaylist failed: %+v", loaded)
	}
	if loaded.Rows[0].Title != "Song One" || loaded.Rows[0].Detail != "Artist A" || loaded.Rows[0].MS != 210000 {
		t.Fatalf("unexpected first track: %+v", loaded.Rows[0])
	}

	// Transition back to public pin -> replaces local copy without duplicate
	rePinned, shelf, err := c.PinYouTubePlaylist("PLpub12345", "Road Trip", 1)
	if err != nil {
		t.Fatalf("re-pin failed: %v", err)
	}
	if rePinned.ID != "PLpub12345" || rePinned.Detail != "Pinned · 1 track" || len(shelf) != 1 {
		t.Fatalf("unexpected re-pin result: item=%+v shelf=%+v", rePinned, shelf)
	}
}

func TestSaveYouTubePrivatePlaylistCapAndValidation(t *testing.T) {
	c, err := New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()

	if _, _, err := c.SaveYouTubePrivatePlaylist("bad id", "Test", 1, nil); err == nil {
		t.Fatal("expected invalid playlist ID error")
	}
	if _, _, err := c.SaveYouTubePrivatePlaylist("PLempty123", "Empty", 2, []AccountTrack{
		{VideoID: "abcdefghijk", Title: "Private video", Seconds: 0},
	}); err == nil {
		t.Fatal("expected error when no playable tracks exist")
	}

	many := make([]AccountTrack, 260)
	for i := range many {
		many[i] = AccountTrack{
			VideoID: fmt.Sprintf("vid%08d", i),
			Title:   fmt.Sprintf("Track %d", i),
			Artist:  "Band",
			Seconds: 180,
		}
	}
	item, _, err := c.SaveYouTubePrivatePlaylist("PLbig12345", "Huge Mix", 260, many)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(item.Detail, "250 tracks") || !strings.Contains(item.Detail, "first 250") {
		t.Fatalf("expected 250 track cap in detail, got %q", item.Detail)
	}
	loaded := c.Query("localPlaylist", item.ID)
	if len(loaded.Rows) != 250 {
		t.Fatalf("expected 250 tracks, got %d", len(loaded.Rows))
	}

	if got := YouTubeSourcePlaylistID(item.ID); got != "PLbig12345" {
		t.Fatalf("YouTubeSourcePlaylistID(%q) = %q, want PLbig12345", item.ID, got)
	}
}
