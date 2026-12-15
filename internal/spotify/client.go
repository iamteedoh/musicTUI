package spotify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	spotifylib "github.com/zmb3/spotify/v2"

	"github.com/iamteedoh/musicTUI/internal/model"
)

const (
	maxPageSize      = 50
	maxSearchLimit   = 10 // Feb 2026 Development Mode caps /v1/search limit at 10 per type
	maxRateLimitWait = 60 * time.Second
	maxRateRetries   = 5
	spotifyBaseURL   = "https://api.spotify.com/v1"
)

// ErrRateLimited indicates Spotify returned HTTP 429 with a Retry-After window
// too long to wait interactively (or retries were exhausted).
var ErrRateLimited = errors.New("Spotify rate-limited this app; try again later or configure your own Spotify Developer App client_id")

// rateLimitTransport retries HTTP 429 Too Many Requests responses honoring
// Retry-After (up to maxRateLimitWait). Requests with bodies are buffered so
// retries resend cleanly.
type rateLimitTransport struct {
	base http.RoundTripper
}

func wrapRateLimitClient(hc *http.Client) *http.Client {
	if hc == nil {
		return &http.Client{Transport: &rateLimitTransport{base: http.DefaultTransport}}
	}
	if _, ok := hc.Transport.(*rateLimitTransport); ok {
		return hc
	}
	base := hc.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	cloned := *hc
	cloned.Transport = &rateLimitTransport{base: base}
	return &cloned
}

func (t *rateLimitTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	var bodyBytes []byte
	if req.Body != nil {
		var err error
		bodyBytes, err = io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, err
		}
	}
	for attempt := 0; attempt < maxRateRetries; attempt++ {
		clone := req.Clone(req.Context())
		if bodyBytes != nil {
			clone.Body = io.NopCloser(bytes.NewReader(bodyBytes))
			clone.ContentLength = int64(len(bodyBytes))
		}
		resp, err := t.base.RoundTrip(clone)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusTooManyRequests {
			return resp, nil
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()

		wait := time.Duration(1<<uint(attempt)) * time.Second
		if ra := strings.TrimSpace(resp.Header.Get("Retry-After")); ra != "" {
			if secs, parseErr := strconv.ParseInt(ra, 10, 64); parseErr == nil && secs > 0 {
				wait = time.Duration(secs) * time.Second
			}
		}
		if wait > maxRateLimitWait || attempt == maxRateRetries-1 {
			return nil, fmt.Errorf("%w (Retry-After %v)", ErrRateLimited, wait)
		}
		timer := time.NewTimer(wait)
		select {
		case <-req.Context().Done():
			timer.Stop()
			return nil, req.Context().Err()
		case <-timer.C:
		}
	}
	return nil, ErrRateLimited
}

// Client wraps the zmb3/spotify client with our domain models.
type Client struct {
	sp         *spotifylib.Client
	httpClient *http.Client // raw HTTP client for endpoints the library doesn't handle
	baseURL    string       // Spotify Web API base URL; overridable in tests
	username   string
	userID     string
	mu         sync.RWMutex
}

// NewClient creates an authenticated Spotify client with 429 Retry-After backoff.
func NewClient(sp *spotifylib.Client, httpClient *http.Client) *Client {
	wrapped := wrapRateLimitClient(httpClient)
	if sp == nil && wrapped != nil {
		sp = spotifylib.New(wrapped)
	}
	return &Client{sp: sp, httpClient: wrapped, baseURL: spotifyBaseURL}
}

// isHTTPSuccess reports whether code is any 2xx status. Spotify's write
// endpoints return a mix of 200, 201, and 204 (e.g. unfollow playlist returns
// 204 No Content), so any 2xx must be treated as success. Treating only
// 200/201 as success caused unfollows to report a spurious error even though
// they had already succeeded on Spotify's side.
func isHTTPSuccess(code int) bool {
	return code >= 200 && code < 300
}

// apiGet makes an authenticated GET request to the Spotify API.
func (c *Client) apiGet(ctx context.Context, url string, result any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("%s: %s", resp.Status, body)
	}
	return json.NewDecoder(resp.Body).Decode(result)
}

// apiPost makes an authenticated POST request with a JSON body.
func (c *Client) apiPost(ctx context.Context, url string, body any, result any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if !isHTTPSuccess(resp.StatusCode) {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("%s: %s", resp.Status, b)
	}
	if result != nil {
		return json.NewDecoder(resp.Body).Decode(result)
	}
	return nil
}

// apiPut makes an authenticated PUT request with a JSON body.
func (c *Client) apiPut(ctx context.Context, url string, body any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, url, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if !isHTTPSuccess(resp.StatusCode) {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("%s: %s", resp.Status, b)
	}
	return nil
}

// apiDeleteWithBody makes an authenticated DELETE request with an optional JSON body.
func (c *Client) apiDeleteWithBody(ctx context.Context, url string, body any) error {
	var reqBody io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reqBody = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodDelete, url, reqBody)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if !isHTTPSuccess(resp.StatusCode) {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("%s: %s", resp.Status, b)
	}
	return nil
}

// CreatePlaylist creates a new playlist for the current user.
//
// Uses POST /me/playlists: Spotify's February 2026 Development Mode
// migration removed the old POST /users/{user_id}/playlists endpoint (the
// whole /users/{id} family), which returned a bare 403 Forbidden. This app
// is permanently in Development Mode (Extended Quota Mode requires a
// registered org with ~250k MAU as of April 2025), so the /me/*-centric
// endpoint surface is the one to build against.
func (c *Client) CreatePlaylist(ctx context.Context, name, description string, public bool) (model.Playlist, error) {
	url := fmt.Sprintf("%s/me/playlists", c.baseURL)
	body := map[string]any{
		"name":        name,
		"description": description,
		"public":      public,
	}
	var raw rawPlaylist
	if err := c.apiPost(ctx, url, body, &raw); err != nil {
		return model.Playlist{}, err
	}
	return mapRawPlaylist(raw), nil
}

// UpdatePlaylistDetails updates a playlist's name and/or description.
func (c *Client) UpdatePlaylistDetails(ctx context.Context, playlistID, name, description string) error {
	url := fmt.Sprintf("%s/playlists/%s", c.baseURL, playlistID)
	body := map[string]string{
		"name":        name,
		"description": description,
	}
	return c.apiPut(ctx, url, body)
}

// DeletePlaylist unfollows (removes) a playlist from the user's library.
func (c *Client) DeletePlaylist(ctx context.Context, playlistID string) error {
	url := fmt.Sprintf("%s/playlists/%s/followers", c.baseURL, playlistID)
	return c.apiDeleteWithBody(ctx, url, nil)
}

// FollowPlaylist re-adds a playlist to the current user's library by ID.
// Because DeletePlaylist only unfollows (Spotify never hard-deletes a playlist
// object), re-following by the same ID fully restores a previously removed
// playlist with all of its tracks intact; this is the primary recovery path.
func (c *Client) FollowPlaylist(ctx context.Context, playlistID string) error {
	url := fmt.Sprintf("%s/playlists/%s/followers", c.baseURL, playlistID)
	return c.apiPut(ctx, url, map[string]any{"public": false})
}

// AddTracksToPlaylist adds tracks to a playlist by their URIs.
func (c *Client) AddTracksToPlaylist(ctx context.Context, playlistID string, trackURIs []string) error {
	url := fmt.Sprintf("%s/playlists/%s/items", c.baseURL, playlistID)
	body := map[string]any{"uris": trackURIs}
	return c.apiPost(ctx, url, body, nil)
}

// RemoveTracksFromPlaylist removes tracks from a playlist by their URIs.
func (c *Client) RemoveTracksFromPlaylist(ctx context.Context, playlistID string, trackURIs []string) error {
	url := fmt.Sprintf("%s/playlists/%s/items", c.baseURL, playlistID)
	tracks := make([]map[string]string, len(trackURIs))
	for i, uri := range trackURIs {
		tracks[i] = map[string]string{"uri": uri}
	}
	body := map[string]any{"items": tracks}
	return c.apiDeleteWithBody(ctx, url, body)
}

// ErrAppOwnerNotPremium indicates Spotify rejected the request because the
// Spotify Developer app behind the configured client_id is owned by an account
// without an active Premium subscription. Spotify gates the *entire* Web API
// (even GET /me) on the app *owner's* subscription tier (not the logged-in
// user's), so login succeeds but the first API call returns HTTP 403 with the
// body "Active premium subscription required for the owner of the app". The fix
// is to ensure the dashboard app's owner has Premium, or to delete and recreate
// the app under a Premium account and update client_id.
var ErrAppOwnerNotPremium = errors.New("the Spotify app owner needs an active Premium subscription")

// isAppOwnerNotPremium reports whether err is the app-owner Premium 403. The
// underlying zmb3 client can't decode Spotify's plain-text 403 body, so we
// match on the stable phrase rather than a status code.
func isAppOwnerNotPremium(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(strings.ToLower(err.Error()), "premium subscription required for the owner")
}

// FetchUsername fetches and caches the current user's display name.
func (c *Client) FetchUsername(ctx context.Context) (string, error) {
	user, err := c.sp.CurrentUser(ctx)
	if err != nil {
		if isAppOwnerNotPremium(err) {
			return "", ErrAppOwnerNotPremium
		}
		return "", err
	}
	name := user.DisplayName
	if name == "" {
		name = string(user.ID)
	}
	c.mu.Lock()
	c.username = name
	c.userID = string(user.ID)
	c.mu.Unlock()
	return name, nil
}

func (c *Client) Username() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.username
}

func (c *Client) UserID() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.userID
}

// GetSavedTracks returns the user's liked tracks.
func (c *Client) GetSavedTracks(ctx context.Context, offset, limit int) (model.Page[model.Track], error) {
	if limit > maxPageSize {
		limit = maxPageSize
	}
	opts := []spotifylib.RequestOption{
		spotifylib.Limit(limit),
		spotifylib.Offset(offset),
	}
	page, err := c.sp.CurrentUsersTracks(ctx, opts...)
	if err != nil {
		return model.Page[model.Track]{}, err
	}
	tracks := make([]model.Track, 0, len(page.Tracks))
	for _, st := range page.Tracks {
		tracks = append(tracks, mapTrack(st.FullTrack))
	}
	return model.Page[model.Track]{
		Items:  tracks,
		Total:  uint32(page.Total),
		Offset: uint32(page.Offset),
		Limit:  uint32(page.Limit),
	}, nil
}

// GetPlaylists returns the current user's playlists.
// Uses raw API call because the Spotify API renamed "tracks" to "items" in the response (Feb 2026).
func (c *Client) GetPlaylists(ctx context.Context, offset, limit int) (model.Page[model.Playlist], error) {
	if limit > maxPageSize {
		limit = maxPageSize
	}
	url := fmt.Sprintf("%s/me/playlists?limit=%d&offset=%d", c.baseURL, limit, offset)

	var raw rawPlaylistPage
	if err := c.apiGet(ctx, url, &raw); err != nil {
		return model.Page[model.Playlist]{}, err
	}

	playlists := make([]model.Playlist, 0, len(raw.Items))
	for _, p := range raw.Items {
		playlists = append(playlists, mapRawPlaylist(p))
	}
	return model.Page[model.Playlist]{
		Items:  playlists,
		Total:  uint32(raw.Total),
		Offset: uint32(raw.Offset),
		Limit:  uint32(raw.Limit),
	}, nil
}

// GetPlaylistTracks returns tracks in a specific playlist.
// Uses /playlists/{id}/items endpoint (the old /tracks endpoint was removed Feb 2026).
func (c *Client) GetPlaylistTracks(ctx context.Context, playlistID string, offset, limit int) (model.Page[model.Track], error) {
	if limit > maxPageSize {
		limit = maxPageSize
	}
	url := fmt.Sprintf("%s/playlists/%s/items?limit=%d&offset=%d", c.baseURL, playlistID, limit, offset)

	var raw rawPlaylistItemsPage
	if err := c.apiGet(ctx, url, &raw); err != nil {
		return model.Page[model.Track]{}, err
	}

	tracks := make([]model.Track, 0, len(raw.Items))
	for _, item := range raw.Items {
		if item.Item != nil && item.Item.ID != "" {
			tracks = append(tracks, mapRawTrack(*item.Item))
		}
	}
	return model.Page[model.Track]{
		Items:  tracks,
		Total:  uint32(raw.Total),
		Offset: uint32(raw.Offset),
		Limit:  uint32(raw.Limit),
	}, nil
}

// GetArtistAlbums returns albums by an artist.
func (c *Client) GetArtistAlbums(ctx context.Context, artistID string, offset, limit int) (model.Page[model.Album], error) {
	if limit > maxPageSize {
		limit = maxPageSize
	}
	page, err := c.sp.GetArtistAlbums(ctx, spotifylib.ID(artistID),
		[]spotifylib.AlbumType{spotifylib.AlbumTypeAlbum, spotifylib.AlbumTypeSingle, spotifylib.AlbumTypeCompilation},
		spotifylib.Limit(limit), spotifylib.Offset(offset),
	)
	if err != nil {
		return model.Page[model.Album]{}, err
	}
	albums := make([]model.Album, 0, len(page.Albums))
	for _, a := range page.Albums {
		albums = append(albums, mapAlbum(a))
	}

	// Sort: Newest album first
	sort.Slice(albums, func(i, j int) bool {
		return albums[i].ReleaseDate > albums[j].ReleaseDate
	})

	return model.Page[model.Album]{
		Items:  albums,
		Total:  uint32(page.Total),
		Offset: uint32(page.Offset),
		Limit:  uint32(page.Limit),
	}, nil
}

// GetAlbumTracks returns tracks in an album.
func (c *Client) GetAlbumTracks(ctx context.Context, albumID string, offset, limit int) (model.Page[model.Track], error) {
	if limit > maxPageSize {
		limit = maxPageSize
	}
	page, err := c.sp.GetAlbumTracks(ctx, spotifylib.ID(albumID),
		spotifylib.Limit(limit), spotifylib.Offset(offset),
	)
	if err != nil {
		return model.Page[model.Track]{}, err
	}
	tracks := make([]model.Track, 0, len(page.Tracks))
	for _, t := range page.Tracks {
		tracks = append(tracks, mapSimpleTrack(t))
	}
	return model.Page[model.Track]{
		Items:  tracks,
		Total:  uint32(page.Total),
		Offset: uint32(page.Offset),
		Limit:  uint32(page.Limit),
	}, nil
}

// Search searches Spotify across all types with automatic Development Mode
// pagination: Spotify's Feb 2026 limits cap /v1/search at 10 results per
// request, so Search fetches up to two pages of 10 (20 results) transparently.
func (c *Client) Search(ctx context.Context, query string, offset ...int) (model.SearchResults, uint32, error) {
	results := model.SearchResults{PrimaryType: "track"}
	off := 0
	if len(offset) > 0 {
		off = offset[0]
	}

	types := spotifylib.SearchTypeTrack | spotifylib.SearchTypeAlbum | spotifylib.SearchTypeArtist | spotifylib.SearchTypePlaylist
	sr, err := c.sp.Search(ctx, query, types, spotifylib.Limit(maxSearchLimit), spotifylib.Offset(off))
	if err != nil {
		return results, 0, err
	}

	// Fetch a second 10-item page to deliver up to 20 tracks/albums while
	// honoring the 10-per-request Dev Mode ceiling. Degrade gracefully on error.
	pagesFetched := 1
	var sr2 *spotifylib.SearchResult
	hasMoreTracks := sr.Tracks != nil && len(sr.Tracks.Tracks) == maxSearchLimit && int(sr.Tracks.Total) > off+maxSearchLimit
	hasMoreAlbums := sr.Albums != nil && len(sr.Albums.Albums) == maxSearchLimit && int(sr.Albums.Total) > off+maxSearchLimit
	if hasMoreTracks || hasMoreAlbums {
		if next, err2 := c.sp.Search(ctx, query, types, spotifylib.Limit(maxSearchLimit), spotifylib.Offset(off+maxSearchLimit)); err2 == nil {
			sr2 = next
			pagesFetched = 2
		}
	}
	results.NextOffset = off + pagesFetched*maxSearchLimit

	queryLower := strings.ToLower(strings.TrimSpace(query))
	queryWords := strings.Fields(queryLower)

	var total uint32
	seenTracks := map[string]bool{}
	appendTracks := func(page *spotifylib.FullTrackPage) {
		if page == nil {
			return
		}
		for _, t := range page.Tracks {
			mt := mapTrack(t)
			if seenTracks[mt.ID] {
				continue
			}
			seenTracks[mt.ID] = true
			results.Tracks = append(results.Tracks, mt)
		}
		if uint32(page.Total) > total {
			total = uint32(page.Total)
		}
	}
	appendTracks(sr.Tracks)
	if sr2 != nil {
		appendTracks(sr2.Tracks)
	}

	seenAlbums := map[string]bool{}
	appendAlbums := func(page *spotifylib.SimpleAlbumPage) {
		if page == nil {
			return
		}
		for _, a := range page.Albums {
			ma := mapAlbum(a)
			if seenAlbums[ma.ID] {
				continue
			}
			seenAlbums[ma.ID] = true
			results.Albums = append(results.Albums, ma)
		}
	}
	appendAlbums(sr.Albums)
	if sr2 != nil {
		appendAlbums(sr2.Albums)
	}
	if len(results.Albums) > 0 {
		// Sort search result albums: Newest first
		sort.Slice(results.Albums, func(i, j int) bool {
			return results.Albums[i].ReleaseDate > results.Albums[j].ReleaseDate
		})
	}

	if sr.Artists != nil || (sr2 != nil && sr2.Artists != nil) {
		// Separate exact matches from partial matches across all fetched pages.
		var exact, partial []model.Artist
		seenArtists := map[string]bool{}
		processArtists := func(page *spotifylib.FullArtistPage) {
			if page == nil {
				return
			}
			for _, a := range page.Artists {
				mapped := mapFullArtist(a)
				if seenArtists[mapped.ID] {
					continue
				}
				seenArtists[mapped.ID] = true
				nameLower := strings.ToLower(a.Name)
				if nameLower == queryLower {
					exact = append(exact, mapped)
					continue
				}
				match := false
				for _, word := range queryWords {
					if strings.Contains(nameLower, word) {
						match = true
						break
					}
				}
				if match {
					partial = append(partial, mapped)
				}
			}
		}
		processArtists(sr.Artists)
		if sr2 != nil {
			processArtists(sr2.Artists)
		}

		// If exact match exists, only show that. Otherwise show partial matches.
		if len(exact) > 0 {
			results.Artists = exact
			results.PrimaryType = "artist"
		} else {
			results.Artists = partial
		}
	}

	// Detect if query is likely an album search
	if results.PrimaryType == "track" && len(results.Albums) > 0 {
		for _, a := range results.Albums {
			if strings.ToLower(a.Name) == queryLower {
				results.PrimaryType = "album"
				break
			}
		}
	}

	seenPlaylists := map[string]bool{}
	appendPlaylists := func(page *spotifylib.SimplePlaylistPage) {
		if page == nil {
			return
		}
		for _, p := range page.Playlists {
			mp := mapPlaylist(p)
			if seenPlaylists[mp.ID] {
				continue
			}
			seenPlaylists[mp.ID] = true
			results.Playlists = append(results.Playlists, mp)
		}
	}
	appendPlaylists(sr.Playlists)
	if sr2 != nil {
		appendPlaylists(sr2.Playlists)
	}

	return results, total, nil
}
