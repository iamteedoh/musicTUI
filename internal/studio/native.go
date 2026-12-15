// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI native streaming sources
// ## Date Created: 2026-12-12
// ## Description: Find public tracks and resolve temporary media URLs only when a track plays.

package studio

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var videoKey = regexp.MustCompile("^[A-Za-z0-9_-]{11}$")
var soundPath = regexp.MustCompile("^/[A-Za-z0-9_-]+/(sets/)?[A-Za-z0-9_-]+/?$")

// Reconstruct known media links. Never hand an arbitrary URL, cookie, or
// local configuration to yt-dlp. Its output and diagnostics stay private.
func sourceQuery(service, key string) (string, error) {
	if key == "" || len(key) > 2048 || strings.ContainsRune(key, 0) {
		return "", errors.New("enter a track, artist or public link")
	}
	if !strings.Contains(key, "://") {
		if service == "youtube" {
			return "ytsearch20:" + key, nil
		}
		return "scsearch12:" + key, nil
	}
	u, err := url.Parse(key)
	if err != nil || u.Scheme != "https" && u.Scheme != "http" || u.User != nil || u.Port() != "" {
		return "", errors.New("invalid media link")
	}
	host := strings.ToLower(u.Hostname())
	if service == "soundcloud" {
		if (host == "soundcloud.com" || host == "www.soundcloud.com" || host == "m.soundcloud.com") && soundPath.MatchString(u.Path) {
			return "https://soundcloud.com" + strings.TrimSuffix(u.Path, "/"), nil
		}
		return "", errors.New("use a public soundcloud.com track or set link")
	}
	var video string
	switch host {
	case "music.youtube.com", "youtube.com", "www.youtube.com", "m.youtube.com":
		if u.Path == "/watch" {
			video = u.Query().Get("v")
		}
		if u.Path == "/playlist" || u.Path == "/watch" && video == "" {
			if link := YouTubePlaylistURL(u.Query().Get("list")); link != "" {
				return link, nil
			}
		}
		if strings.HasPrefix(u.Path, "/shorts/") {
			video = strings.TrimPrefix(u.Path, "/shorts/")
		}
	case "youtu.be":
		video = strings.TrimPrefix(u.Path, "/")
	}
	if !videoKey.MatchString(video) {
		return "", errors.New("use a YouTube or YouTube Music track or playlist link")
	}
	return "https://www.youtube.com/watch?v=" + video, nil
}

type sourceEntry struct {
	ID                                                               string
	Title, Artist, Album, Channel, Uploader, Thumbnail, Availability string
	Duration                                                         float64
	Webpage                                                          string `json:"webpage_url"`
	PlaylistTitle                                                    string `json:"playlist_title"`
	Status                                                           string `json:"live_status"`
	Thumbnails                                                       []struct{ URL string }
}

// Keep untrusted directory metadata bounded.
type limitedOutput struct{ buf bytes.Buffer }

func (w *limitedOutput) Write(p []byte) (int, error) {
	if w.buf.Len()+len(p) > 8<<20 {
		return 0, errors.New("result too large")
	}
	return w.buf.Write(p)
}

func sourceCommand(ctx context.Context, target string, args ...string) *exec.Cmd {
	return sourceCommandWithCookies(ctx, "", target, args...)
}

func sourceCommandWithCookies(ctx context.Context, cookiesFrom, target string, args ...string) *exec.Cmd {
	opts := []string{"--ignore-config", "--no-plugin-dirs", "--no-cache-dir"}
	if browser := strings.TrimSpace(cookiesFrom); browser != "" && !strings.HasPrefix(browser, "-") {
		opts = append(opts, "--cookies-from-browser", browser)
	} else {
		opts = append(opts, "--no-cookies")
	}
	opts = append(opts, "--no-remote-components", "--no-progress", "--no-warnings", "--quiet", "--socket-timeout", "10", "--retries", "3", "--fragment-retries", "3", "--extractor-retries", "2")
	if _, err := exec.LookPath("node"); err == nil {
		opts = append(opts, "--js-runtimes", "node")
	}
	opts = append(opts, args...)
	cmd := exec.CommandContext(ctx, "yt-dlp", append(opts, "--", target)...)
	cmd.WaitDelay = time.Second
	return cmd
}

func isCookieAccessError(diagnostics string) bool {
	low := strings.ToLower(diagnostics)
	for _, marker := range []string{
		"could not copy",
		"cookie database",
		"failed to decrypt",
		"secretstorage",
		"keyring",
		"could not find chrome",
		"could not find firefox",
		"could not find cookies",
		"dpapi",
	} {
		if strings.Contains(low, marker) {
			return true
		}
	}
	return false
}

// Keep the source and media requests in the same session. Compressed
// media goes through stdout. No temporary CDN links are persisted or logged.
func audioCommand(ctx context.Context, r record) *exec.Cmd {
	return audioCommandWithCookies(ctx, "", r)
}

func audioCommandWithCookies(ctx context.Context, cookiesFrom string, r record) *exec.Cmd {
	// Prefer audio-only HTTPS (Opus first for fast start and quality), then HLS
	// audio before ever falling back to muxed video streams.
	format := "bestaudio[acodec=opus][protocol=https]/bestaudio[protocol=https]/bestaudio[protocol^=m3u8]/bestaudio/best[protocol=https]"
	if r.Kind == "soundcloud" {
		format = "bestaudio[protocol=https]/bestaudio[protocol=m3u8_native]/bestaudio"
	}
	return sourceCommandWithCookies(ctx, cookiesFrom, r.URL,
		"--no-playlist",
		"--downloader", "native",
		"--concurrent-fragments", "4",
		"--buffer-size", "16K",
		"--http-chunk-size", "10M",
		"--no-part",
		"--no-continue",
		"-f", format,
		"-o", "-",
	)
}

//go:embed song_search.py
var songSearch string

// Only the request data goes to the helper's stdin. Never pass Google
// grants, browser credentials or user-selected filesystem paths.
func musicLookup(ctx context.Context, mode, query string, timeout time.Duration) ([]byte, error) {
	python := "python3"
	if home, err := os.UserHomeDir(); err == nil {
		local := filepath.Join(home, ".local", "lib", "musicGUI", "ytmusic", "bin", "python3")
		if _, err := exec.LookPath(local); err == nil {
			python = local
		}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, "-I", "-c", songSearch, mode)
	cmd.Stdin = strings.NewReader(query)
	var out limitedOutput
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return nil, errors.New("YouTube Music timed out. Try again or import fewer tracks")
		}
		var exit *exec.ExitError
		if errors.Is(err, exec.ErrNotFound) || errors.As(err, &exit) && exit.ExitCode() == 3 {
			return nil, errors.New("install ytmusicapi or run make install-ytmusic to import tracks")
		}
		return nil, errors.New("could not load track details from YouTube Music. Try again")
	}
	return out.buf.Bytes(), nil
}

var errPlaylistAccess = errors.New("YouTube didn’t share the track list. The playlist may be private, removed or linked incorrectly.")

// Only convert recognized provider responses into an access message. Never
// show raw extractor diagnostics, which may contain links and identifiers.
func playlistFailure(diagnostics string) error {
	detail := strings.ToLower(diagnostics)
	for _, hint := range []string{"playlist does not exist", "playlist is private", "private playlist", "playlist not found", "sign in to view this playlist"} {
		if strings.Contains(detail, hint) {
			return errPlaylistAccess
		}
	}
	return errors.New("could not load the playlist from YouTube. Check your connection and try again")
}

func (c *Catalog) lookupTracks(ctx context.Context, service, key string) ([]record, error) {
	target, err := sourceQuery(service, key)
	if err != nil {
		return nil, err
	}
	if _, err := exec.LookPath("yt-dlp"); err != nil {
		return nil, errors.New("install yt-dlp and a supported JavaScript runtime to stream public tracks")
	}
	select {
	case c.resolvers <- struct{}{}:
		defer func() { <-c.resolvers }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if strings.HasPrefix(target, "ytsearch20:") {
		if data, err := musicLookup(ctx, "search", key, 6*time.Second); err == nil {
			if songs, err := sourceRows(service, data); err == nil {
				return songs, nil
			}
		}
	}
	playlist := PlaylistID(target)
	cookiesFrom := c.CookiesFrom()
	if service == "youtube" && playlist != "" && cookiesFrom == "" {
		// Prefer YouTube Music's playlist view so replaced or Music Premium-only
		// Art Track IDs resolve to their playable official audio counterparts.
		if data, lookupErr := musicLookup(ctx, "playlist", playlist, 12*time.Second); lookupErr == nil {
			if tracks, parseErr := sourceRows(service, data); parseErr == nil {
				return tracks, nil
			}
		}
	}
	cmd := sourceCommandWithCookies(ctx, cookiesFrom, target, "--flat-playlist", "--playlist-end", "250", "--print", "%(.{id,title,channel,uploader,duration,artist,thumbnail,thumbnails,webpage_url,live_status,availability,playlist_title})j")
	var diagnostic limitedOutput
	if playlist != "" || cookiesFrom != "" {
		cmd.Stderr = &diagnostic
	}
	var out limitedOutput
	cmd.Stdout = &out
	err = cmd.Run()
	if ctx.Err() != nil {
		return nil, errors.New("stream lookup timed out")
	}
	if cookiesFrom != "" && err != nil && isCookieAccessError(diagnostic.buf.String()) {
		return nil, errors.New("could not read browser cookies from " + cookiesFrom + " (close the browser, install python-secretstorage on Linux, or turn off browser cookies in Settings)")
	}
	if playlist != "" {
		if tracks, parseErr := sourceRowsWithAuth(service, out.buf.Bytes(), cookiesFrom != ""); parseErr == nil {
			return tracks, nil
		}
		if err != nil {
			return nil, playlistFailure(diagnostic.buf.String())
		}
		return nil, errors.New("this playlist has no playable public tracks")
	}
	if err != nil && out.buf.Len() == 0 {
		return nil, errors.New("no accessible stream found. Check the link, region and yt-dlp version")
	}
	return sourceRowsWithAuth(service, out.buf.Bytes(), cookiesFrom != "")
}

func sourceRows(service string, b []byte) ([]record, error) {
	return sourceRowsWithAuth(service, b, false)
}

func sourceRowsWithAuth(service string, b []byte, allowAuthenticated bool) ([]record, error) {
	rows := []record{}
	for _, line := range bytes.Split(b, []byte("\n")) {
		var e sourceEntry
		if json.Unmarshal(line, &e) != nil || e.Title == "" || e.Title == "[Private video]" || e.Title == "[Deleted video]" || e.Status == "is_upcoming" || e.Status == "is_live" || e.Status == "post_live" || e.Duration < 0 || e.Duration > 86400 {
			continue
		}
		if !allowAuthenticated && e.Availability != "" && e.Availability != "public" && e.Availability != "unlisted" {
			continue
		}
		artist := e.Artist
		if artist == "" {
			artist = e.Channel
		}
		if artist == "" {
			artist = e.Uploader
		}
		artist = strings.TrimSuffix(artist, " - Topic")
		var raw, art string
		switch service {
		case "youtube":
			if !videoKey.MatchString(e.ID) {
				continue
			}
			raw = "https://www.youtube.com/watch?v=" + e.ID
			art = e.Thumbnail
			if !validURL(art) {
				art = "https://i.ytimg.com/vi/" + e.ID + "/hqdefault.jpg"
			}
		case "soundcloud":
			if !strings.HasPrefix(e.Webpage, "https://soundcloud.com/") {
				continue
			}
			link, err := sourceQuery(service, e.Webpage)
			if err != nil || strings.Contains(link, "/sets/") {
				continue
			}
			raw = link
			art = e.Thumbnail
			if art == "" && len(e.Thumbnails) > 0 {
				art = e.Thumbnails[len(e.Thumbnails)-1].URL
			}
		default:
			continue
		}
		rows = append(rows, record{Item: Item{ID: id(raw), Title: e.Title, Detail: artist, Album: e.Album, Kind: service, MS: int64(e.Duration * 1000)}, URL: raw, Artwork: art, playlistTitle: e.PlaylistTitle})
		if len(rows) == 250 {
			break
		}
	}
	if len(rows) == 0 {
		return nil, errors.New("no public tracks found. Try another artist or a public track link")
	}
	return rows, nil
}

const heartAPI = "https://us.api.iheart.com/api/"

func (c *Catalog) heart(ctx context.Context, key string) ([]record, error) {
	if key == "" {
		key = "music"
	}
	b, err := c.fetch(ctx, heartAPI+"v3/search/all?maxRows=24&station=true&bundle=false&artist=false&track=false&playlist=false&podcast=false&keywords="+url.QueryEscape(key))
	if err != nil {
		return nil, err
	}
	var reply struct {
		Results struct {
			Stations []struct {
				ID                                 int
				Name, Genre, Description, ImageURL string
			}
		}
	}
	if json.Unmarshal(b, &reply) != nil {
		return nil, errors.New("station directory unavailable")
	}
	var rows []record
	for _, s := range reply.Results.Stations {
		if s.ID <= 0 || s.Name == "" {
			continue
		}
		raw := heartAPI + "v2/content/liveStations/" + strconv.Itoa(s.ID)
		rows = append(rows, record{Item: Item{ID: id(raw), Title: s.Name, Detail: s.Description, Genres: s.Genre, Live: true, Kind: "iheart"}, URL: raw, Artwork: s.ImageURL})
	}
	return rows, nil
}

func (c *Catalog) resolveStation(ctx context.Context, r record) (string, error) {
	var reply struct {
		Hits []struct{ Streams map[string]string }
	}
	b, err := c.fetch(ctx, r.URL)
	if err == nil && json.Unmarshal(b, &reply) == nil && len(reply.Hits) > 0 {
		for _, kind := range []string{"secure_shoutcast_stream", "secure_hls_stream", "shoutcast_stream", "hls_stream"} {
			if raw := reply.Hits[0].Streams[kind]; validURL(raw) {
				return raw, nil
			}
		}
	}
	return "", errors.New("this station is unavailable here")
}

func native(kind string) bool { return kind == "youtube" || kind == "soundcloud" || kind == "iheart" }
