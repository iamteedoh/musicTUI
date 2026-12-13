// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: YouTube account service and TUI picker tests
// ## Date Created: 2026-12-13
// ## Description: Verify Google OAuth config handling, playlist annotation, smart import, and TUI checklist controls.

package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/importcore/services/youtube"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/studio"
	"github.com/iamteedoh/musicTUI/internal/theme"
)

func TestSaveGoogleCredentialsAndStatusNeverLeaksSecret(t *testing.T) {
	dir := t.TempDir()
	config.SetDir(dir)
	defer config.SetDir("")

	cfg := config.Default()
	if err := saveGoogleCredentials(&cfg, "", "sec"); err == nil {
		t.Fatal("expected error for missing Client ID")
	}
	if err := saveGoogleCredentials(&cfg, "client-123.apps.googleusercontent.com", ""); err == nil {
		t.Fatal("expected error for missing Client Secret on first save")
	}
	if err := saveGoogleCredentials(&cfg, " client-123.apps.googleusercontent.com ", " super-secret-val "); err != nil {
		t.Fatalf("saveGoogleCredentials: %v", err)
	}
	// Updating Client ID with blank secret preserves existing secret.
	if err := saveGoogleCredentials(&cfg, "client-456.apps.googleusercontent.com", ""); err != nil {
		t.Fatalf("saveGoogleCredentials keep secret: %v", err)
	}
	if cfg.Import.GoogleClientSecret != "super-secret-val" {
		t.Fatalf("expected secret to be preserved, got %q", cfg.Import.GoogleClientSecret)
	}

	reloaded := config.Load()
	if reloaded.Import.GoogleClientID != "client-456.apps.googleusercontent.com" || reloaded.Import.GoogleClientSecret != "super-secret-val" {
		t.Fatalf("reloaded config mismatch: %+v", reloaded.Import)
	}

	st := youtubeAccountStatus(reloaded.Import)
	if !st.Configured || st.Connected || !st.HasSecret || st.ClientID != "client-456.apps.googleusercontent.com" {
		t.Fatalf("unexpected account status: %+v", st)
	}
}

func TestAnnotateAccountPlaylistsAndErrorFormatting(t *testing.T) {
	lists := []youtube.Playlist{
		{ID: "PLpub1", Name: "Public Mix", TrackCount: 15, Privacy: "public"},
		{ID: "PLpriv2", Name: "Secret Mix", TrackCount: 8, Privacy: "private"},
		{ID: "PLnew3", Name: "Fresh Mix", TrackCount: 5, Privacy: "unlisted"},
		{ID: "bad id", Name: "Ignored", TrackCount: 1, Privacy: "public"},
	}
	pins := []studio.Item{
		{ID: "PLpub1", Title: "Public Mix", Kind: "playlist", Detail: "Pinned"},
		{ID: "copy_yt_PLpriv2", Title: "Secret Mix", Kind: "localPlaylist", Detail: "Private copy · 8 tracks"},
	}
	got := annotateAccountPlaylists(lists, pins, map[string]bool{"PLpub1": true, "PLpriv2": true, "PLnew3": false})
	if len(got) != 3 {
		t.Fatalf("expected 3 annotated playlists, got %d: %+v", len(got), got)
	}
	if !got[0].Imported || got[0].LocalCopy || !got[0].IsMusic {
		t.Fatalf("expected PLpub1 imported music non-local: %+v", got[0])
	}
	if !got[1].Imported || !got[1].LocalCopy || got[1].Privacy != "private" || !got[1].IsMusic {
		t.Fatalf("expected PLpriv2 imported music local copy: %+v", got[1])
	}
	if got[2].Imported || got[2].Privacy != "unlisted" || got[2].IsMusic {
		t.Fatalf("expected PLnew3 not imported non-music: %+v", got[2])
	}

	msg, reauth := formatYouTubeAccountError(errors.New("google refresh: 400: invalid_grant"))
	if !reauth || !strings.Contains(msg, "expired") {
		t.Fatalf("expected reauth error, got msg=%q reauth=%v", msg, reauth)
	}
	msg, reauth = formatYouTubeAccountError(errors.New("redirect_uri_mismatch"))
	if reauth || !strings.Contains(msg, "127.0.0.1:8889/callback") {
		t.Fatalf("expected redirect URI hint, got %q", msg)
	}
}

func TestImportYouTubeAccountPublicPlaylists(t *testing.T) {
	cat, err := studio.New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer cat.Close()

	var progressCalls int
	res := importYouTubeAccountPlaylists(
		context.Background(),
		config.ImportConfig{},
		cat,
		[]YTAccountPlaylist{
			{ID: "PLone123", Title: "Morning Chill", TrackCount: 10, Privacy: "public"},
			{ID: "PLtwo456", Title: "Late Drive", TrackCount: 22, Privacy: "unlisted"},
		},
		func(done, total int, title string) {
			progressCalls++
		},
	)
	if res.Error != "" || res.Imported != 2 || len(res.Shelf) != 2 || progressCalls != 2 {
		t.Fatalf("unexpected import result: %+v progress=%d", res, progressCalls)
	}
}

func TestTUIYouTubeAccountChecklistControls(t *testing.T) {
	app := App{
		view:   model.ViewYouTube,
		focus:  model.FocusContent,
		theme:  theme.Nord(),
		studio: newTUIStudio(),
	}
	app.studio.ytGuide = ytImportGuide{
		active:              true,
		mode:                0,
		acctLoaded:          true,
		acctConfigured:      true,
		acctConnected:       true,
		acctMusicClassified: true,
		acctMusicOnly:       true,
		acctSelected:        map[string]bool{},
		acctPlaylists: []YTAccountPlaylist{
			{ID: "PL1", Title: "Gym Hits", TrackCount: 14, Privacy: "public", IsMusic: true, Imported: true},
			{ID: "PL2", Title: "Night Jazz", TrackCount: 9, Privacy: "private", IsMusic: true},
			{ID: "PL3", Title: "Road Trip", TrackCount: 21, Privacy: "unlisted", IsMusic: true},
			{ID: "PL4", Title: "Cooking Videos", TrackCount: 18, Privacy: "private", IsMusic: false},
		},
	}

	// Music-only default hides Cooking Videos
	if got := app.studio.ytGuide.filteredAccountPlaylists(); len(got) != 3 {
		t.Fatalf("expected 3 music playlists by default, got %d", len(got))
	}

	// 'm' toggles to All playlists and reveals Cooking Videos
	m, _ := app.handleYTGuideKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("m")})
	app = m.(App)
	if got := app.studio.ytGuide.filteredAccountPlaylists(); len(got) != 4 {
		t.Fatalf("expected 4 playlists after toggling All, got %d", len(got))
	}
	// Toggle back to Music only
	m, _ = app.handleYTGuideKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("m")})
	app = m.(App)

	// Space toggles first item
	m, _ = app.handleYTGuideKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(" ")})
	app = m.(App)
	if !app.studio.ytGuide.acctSelected["PL1"] {
		t.Fatal("expected PL1 selected after space")
	}

	// 'n' selects only unimported playlists
	m, _ = app.handleYTGuideKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	app = m.(App)
	if app.studio.ytGuide.acctSelected["PL1"] || !app.studio.ytGuide.acctSelected["PL2"] || !app.studio.ytGuide.acctSelected["PL3"] {
		t.Fatalf("unexpected selection after 'n': %+v", app.studio.ytGuide.acctSelected)
	}

	// '/' filters by title
	m, _ = app.handleYTGuideKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/")})
	app = m.(App)
	for _, ch := range "jazz" {
		m, _ = app.handleYTGuideKey(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{ch}})
		app = m.(App)
	}
	m, _ = app.handleYTGuideKey(tea.KeyMsg{Type: tea.KeyEnter})
	app = m.(App)
	filtered := app.studio.ytGuide.filteredAccountPlaylists()
	if len(filtered) != 1 || filtered[0].ID != "PL2" {
		t.Fatalf("expected filtered list [PL2], got %+v", filtered)
	}

	// View renders cleanly with privacy & imported badges
	view := app.ytGuideView(100, 30)
	if !strings.Contains(view, "Night Jazz") || !strings.Contains(view, "Private · local copy") {
		t.Fatalf("expected playlist details in view:\n%s", view)
	}
}
