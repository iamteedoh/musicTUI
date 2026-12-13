// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: YouTube account playlist picker service
// ## Date Created: 2026-12-13
// ## Description: Shared Google OAuth connection, playlist listing, and smart import for musicGUI and musicTUI.

package tui

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/importbackend"
	"github.com/iamteedoh/musicTUI/internal/importcore/oauth"
	"github.com/iamteedoh/musicTUI/internal/importcore/services/youtube"
	"github.com/iamteedoh/musicTUI/internal/studio"
)

// YTAccountPlaylist describes one playlist owned by the signed-in YouTube user.
type YTAccountPlaylist struct {
	ID         string
	Title      string
	TrackCount int
	Privacy    string // "public", "unlisted", or "private"
	IsMusic    bool
	Imported   bool
	LocalCopy  bool
}

// YTAccountResult is returned by YouTube account operations for both musicGUI
// and musicTUI. Client secrets are never included in this struct.
type YTAccountResult struct {
	Configured      bool
	Connected       bool
	MusicClassified bool                `json:",omitempty"`
	ClientID        string              `json:",omitempty"`
	HasSecret       bool                `json:",omitempty"`
	Playlists       []YTAccountPlaylist `json:",omitempty"`
	Shelf           []studio.Item       `json:",omitempty"`
	Imported        int                 `json:",omitempty"`
	ImportedIDs     []string            `json:",omitempty"`
	Skipped         []string            `json:",omitempty"`
	LastSaved       *studio.Item        `json:",omitempty"`
	LastTracks      []studio.Item       `json:",omitempty"`
	Error           string              `json:",omitempty"`
	NeedsReauth     bool                `json:",omitempty"`
}

func googleOnlyClient(cfg config.ImportConfig) (*importbackend.Client, error) {
	if cfg.GoogleClientID == "" || cfg.GoogleClientSecret == "" {
		return nil, errors.New("Google OAuth credentials are not configured yet")
	}
	dir, err := config.ConfigDir()
	if err != nil || dir == "" {
		return nil, errors.New("could not determine config directory")
	}
	return importbackend.NewClient(
		filepath.Join(dir, "import"),
		oauth.GoogleConfig{
			ClientID:     cfg.GoogleClientID,
			ClientSecret: cfg.GoogleClientSecret,
		},
		oauth.SpotifyConfig{},
	)
}

func youtubeAccountStatus(cfg config.ImportConfig) YTAccountResult {
	res := YTAccountResult{
		Configured: cfg.GoogleClientID != "" && cfg.GoogleClientSecret != "",
		ClientID:   cfg.GoogleClientID,
		HasSecret:  cfg.GoogleClientSecret != "",
	}
	if !res.Configured {
		return res
	}
	client, err := googleOnlyClient(cfg)
	if err != nil {
		return res
	}
	if ok, err := client.HasYouTubeToken(); err == nil {
		res.Connected = ok
	}
	return res
}

func saveGoogleCredentials(cfg *config.Config, clientID, clientSecret string) error {
	id := strings.TrimSpace(clientID)
	secret := strings.TrimSpace(clientSecret)
	if id == "" {
		return errors.New("enter your Google OAuth Client ID")
	}
	if secret == "" {
		secret = cfg.Import.GoogleClientSecret
	}
	if secret == "" {
		return errors.New("enter your Google OAuth Client Secret")
	}
	next := *cfg
	next.Import.GoogleClientID = id
	next.Import.GoogleClientSecret = secret
	if err := config.Save(next); err != nil {
		return err
	}
	*cfg = next
	return nil
}

func isGoogleReauthError(err error) bool {
	if err == nil {
		return false
	}
	low := strings.ToLower(err.Error())
	for _, marker := range []string{
		"invalid_grant",
		"no youtube token",
		"re-auth required",
		"token has been expired or revoked",
		"-> 401:",
		"unauthorized",
	} {
		if strings.Contains(low, marker) {
			return true
		}
	}
	return false
}

func formatYouTubeAccountError(err error) (string, bool) {
	if err == nil {
		return "", false
	}
	if errors.Is(err, context.Canceled) {
		return "Sign-in cancelled.", false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "Google sign-in timed out. Try again.", false
	}
	low := strings.ToLower(err.Error())
	if isGoogleReauthError(err) {
		return "Your Google sign-in expired or was revoked. Sign in with Google again.", true
	}
	if strings.Contains(low, "accessnotconfigured") || strings.Contains(low, "youtube data api v3 has not been used") {
		return "YouTube Data API v3 is not enabled on this Google Cloud project yet. Enable it and try again.", false
	}
	if strings.Contains(low, "redirect_uri_mismatch") {
		return "Google rejected the redirect URI. Add http://127.0.0.1:8889/callback to your OAuth client and try again.", false
	}
	if strings.Contains(low, "invalid_client") {
		return "Google rejected the Client ID or Client Secret. Check your credentials and try again.", false
	}
	if strings.Contains(low, "bind loopback") {
		return "Port 8889 is already in use on this machine. Close the other sign-in flow and try again.", false
	}
	if strings.Contains(low, "quotaexceeded") {
		return "Your Google Cloud project hit its daily YouTube API quota. Try again after the quota resets.", false
	}
	if strings.Contains(low, "access_denied") {
		return "Google sign-in was denied. Make sure your Google account is listed under Test users in Google Cloud.", false
	}
	return "Could not reach your YouTube account: " + err.Error(), false
}

func annotateAccountPlaylists(lists []youtube.Playlist, pins []studio.Item, musicMap map[string]bool) []YTAccountPlaylist {
	pinned := make(map[string]studio.Item, len(pins))
	for _, p := range pins {
		pinned[p.ID] = p
		if src := studio.YouTubeSourcePlaylistID(p.ID); src != "" && src != p.ID {
			if _, exists := pinned[src]; !exists {
				pinned[src] = p
			}
		}
	}
	out := make([]YTAccountPlaylist, 0, len(lists))
	for _, pl := range lists {
		if studio.YouTubePlaylistURL(pl.ID) == "" {
			continue
		}
		privacy := strings.ToLower(strings.TrimSpace(pl.Privacy))
		if privacy == "" {
			privacy = "public"
		}
		existing, imported := pinned[pl.ID]
		out = append(out, YTAccountPlaylist{
			ID:         pl.ID,
			Title:      pl.Name,
			TrackCount: pl.TrackCount,
			Privacy:    privacy,
			IsMusic:    musicMap[pl.ID],
			Imported:   imported,
			LocalCopy:  imported && existing.Kind == "localPlaylist",
		})
	}
	return out
}

func listYouTubeAccountPlaylists(ctx context.Context, cfg config.ImportConfig, pins []studio.Item) YTAccountResult {
	res := youtubeAccountStatus(cfg)
	if !res.Configured {
		return res
	}
	if !res.Connected {
		return res
	}
	client, err := googleOnlyClient(cfg)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	lists, err := client.YouTubePlaylists(ctx)
	if err != nil {
		msg, reauth := formatYouTubeAccountError(err)
		res.Error = msg
		res.NeedsReauth = reauth
		if reauth {
			res.Connected = false
		}
		return res
	}
	// Classify which playlists contain Music-category ("10") tracks so the picker
	// can hide non-music YouTube video playlists by default. Classification errors
	// fall back gracefully to showing all playlists.
	var musicMap map[string]bool
	if len(lists) > 0 {
		if classified, cerr := client.ClassifyYouTubeMusicPlaylists(ctx, lists, 5); cerr == nil {
			musicMap = classified
			res.MusicClassified = true
		}
	}
	res.Playlists = annotateAccountPlaylists(lists, pins, musicMap)
	return res
}

func importYouTubeAccountPlaylists(
	ctx context.Context,
	cfg config.ImportConfig,
	cat *studio.Catalog,
	selected []YTAccountPlaylist,
	progress func(done, total int, title string),
) YTAccountResult {
	res := youtubeAccountStatus(cfg)
	if cat == nil {
		res.Error = "Listening library unavailable"
		return res
	}
	if len(selected) == 0 {
		res.Error = "Select at least one playlist to import"
		return res
	}
	var client *importbackend.Client
	needPrivateAPI := false
	for _, pl := range selected {
		if strings.EqualFold(pl.Privacy, "private") {
			needPrivateAPI = true
			break
		}
	}
	if needPrivateAPI {
		var err error
		client, err = googleOnlyClient(cfg)
		if err != nil {
			res.Error = err.Error()
			return res
		}
	}

	var lastSaved studio.Item
	var shelf []studio.Item
	for i, pl := range selected {
		if ctx.Err() != nil {
			res.Error = "Import cancelled"
			break
		}
		if progress != nil {
			progress(i+1, len(selected), pl.Title)
		}
		if strings.EqualFold(pl.Privacy, "private") {
			rawTracks, err := client.YouTubePlaylistTracks(ctx, pl.ID, 250)
			if err != nil {
				msg, reauth := formatYouTubeAccountError(err)
				if reauth {
					res.Error = msg
					res.NeedsReauth = true
					res.Connected = false
					break
				}
				res.Skipped = append(res.Skipped, fmt.Sprintf("%s (%s)", pl.Title, msg))
				continue
			}
			tracks := make([]studio.AccountTrack, 0, len(rawTracks))
			for _, t := range rawTracks {
				artist := ""
				if len(t.Artists) > 0 {
					artist = strings.Join(t.Artists, ", ")
				}
				tracks = append(tracks, studio.AccountTrack{
					VideoID: t.ID,
					Title:   t.Title,
					Artist:  artist,
					Seconds: t.Duration,
				})
			}
			saved, updated, err := cat.SaveYouTubePrivatePlaylist(pl.ID, pl.Title, pl.TrackCount, tracks)
			if err != nil {
				res.Skipped = append(res.Skipped, fmt.Sprintf("%s (%s)", pl.Title, err.Error()))
				continue
			}
			lastSaved = saved
			shelf = updated
			res.Imported++
			res.ImportedIDs = append(res.ImportedIDs, pl.ID)
		} else {
			saved, updated, err := cat.PinYouTubePlaylist(pl.ID, pl.Title, pl.TrackCount)
			if err != nil {
				res.Skipped = append(res.Skipped, fmt.Sprintf("%s (%s)", pl.Title, err.Error()))
				continue
			}
			lastSaved = saved
			shelf = updated
			res.Imported++
			res.ImportedIDs = append(res.ImportedIDs, pl.ID)
		}
	}

	if shelf == nil {
		shelf = cat.Query("pins", "").Rows
	}
	res.Shelf = shelf
	if res.Imported > 0 {
		saved := lastSaved
		res.LastSaved = &saved
		if len(selected) == 1 && saved.Kind == "localPlaylist" {
			res.LastTracks = cat.Query("localPlaylist", saved.ID).Rows
		}
	} else if res.Error == "" && len(res.Skipped) > 0 {
		res.Error = "Could not import selected playlists: " + strings.Join(res.Skipped, "; ")
	}
	return res
}
