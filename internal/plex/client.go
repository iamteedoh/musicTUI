// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI Plex client
// ## Date Created: 2026-12-12
// ## Description: Discover music libraries and load tracks and covers from one Plex server.

package plex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/model"
)

type Profile struct {
	ClientID string `json:",omitempty"`
	Server   string
	Token    string `json:",omitempty"`
	Library  Library
}

func Load() Profile {
	dir, err := config.ConfigDir()
	if err != nil {
		return Profile{}
	}
	b, err := os.ReadFile(filepath.Join(dir, "plex.json"))
	var p Profile
	if err != nil || json.Unmarshal(b, &p) != nil {
		return Profile{}
	}
	return p
}

// Save only after the server has verified access. Environment tokens never go to disk.
func (p Profile) Save() error {
	dir, err := config.ConfigDir()
	if err != nil {
		return err
	}
	if err = os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".plex-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(p)
	if closeErr := f.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(dir, "plex.json"))
}

type Library struct {
	Key, Title, Folder string
}

func (l Library) Label() string {
	if l.Folder != "" {
		return l.Title + " · " + l.Folder
	}
	return l.Title
}

type Client struct {
	server, token, clientID string
	http                    *http.Client
}

func ServerURL(raw string) (string, error) {
	u, err := url.Parse(strings.TrimRight(strings.TrimSpace(raw), "/"))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Contains(u.Host, "\\") {
		return "", errors.New("Enter a server URL such as https://plex.example.com")
	}
	return strings.TrimSuffix(u.String(), "/web"), nil
}

func New(p Profile) (*Client, error) {
	server, err := ServerURL(p.Server)
	if err != nil {
		return nil, err
	}
	token := strings.TrimSpace(p.Token)
	if token == "" {
		token = strings.TrimSpace(os.Getenv("MUSICTUI_PLEX_TOKEN"))
	}
	if token == "" {
		return nil, errors.New("Enter a Plex token")
	}
	id := p.ClientID
	if id == "" {
		id = "musicTUI"
	}
	return &Client{server: server, token: token, clientID: id, http: privateHTTP()}, nil
}

func privateHTTP() *http.Client {
	return &http.Client{
		Timeout:       20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func (c *Client) get(ctx context.Context, path string) (io.ReadCloser, error) {
	return c.request(ctx, http.MethodGet, path)
}

func (c *Client) request(ctx context.Context, method, path string) (io.ReadCloser, error) {
	return c.requestBody(ctx, method, path, nil, "")
}

func (c *Client) requestBody(ctx context.Context, method, path string, body io.Reader, contentType string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.server+path, body)
	if err != nil {
		return nil, errors.New("Invalid Plex request")
	}
	if path == "/identity" || strings.HasPrefix(path, "/playlists") || strings.HasPrefix(path, "/library/sections") || strings.HasPrefix(path, "/library/metadata/") && !strings.Contains(path, "/thumb") {
		req.Header.Set("Accept", "application/json")
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	req.Header.Set("X-Plex-Token", c.token)
	req.Header.Set("X-Plex-Product", "musicTUI")
	req.Header.Set("X-Plex-Client-Identifier", c.clientID)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, errors.New("Cannot reach Plex. Check the URL and TLS certificate.")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		resp.Body.Close()
		if resp.StatusCode == 401 || resp.StatusCode == 403 {
			return nil, errors.New("Plex denied access. Sign in again or check your token.")
		}
		return nil, fmt.Errorf("Plex returned HTTP %d", resp.StatusCode)
	}
	return resp.Body, nil
}

type item struct {
	Genre                           []struct{ Tag string }
	Year, ParentYear                int
	Index, ParentIndex              uint32
	LibrarySectionID                json.Number
	ParentRatingKey                 string
	GrandparentRatingKey            string
	PlaylistType, Type              string
	Smart                           bool
	LeafCount                       uint32
	RatingKey, Title                string
	GrandparentTitle, OriginalTitle string
	ParentTitle, ParentThumb, Thumb string
	Duration                        int64
	Media                           []struct {
		Part []struct {
			Key, File string
			Stream    []struct {
				StreamType  int
				Key, Format string
			}
		}
	}
}
type container struct {
	LibrarySectionID  json.Number
	MachineIdentifier string
	Directory         []struct {
		Type, Key, Title string
		Location         []struct{ Path string }
	}
	Metadata          []item
	TotalSize, Offset int
}

func (c *Client) list(ctx context.Context, path string) (*container, error) {
	body, err := c.get(ctx, path)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	var result struct{ MediaContainer *container }
	if json.NewDecoder(io.LimitReader(body, 16<<20)).Decode(&result) != nil || result.MediaContainer == nil {
		return nil, errors.New("Expected Plex library data. Check the server URL.")
	}
	return result.MediaContainer, nil
}

func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}

var errNoMusic = errors.New("No music libraries found. Add a Music library in Plex or ask its owner for access.")

func (c *Client) Libraries(ctx context.Context) ([]Library, error) {
	data, err := c.list(ctx, "/library/sections")
	if err != nil {
		return nil, err
	}
	var out []Library
	for _, d := range data.Directory {
		if d.Type != "artist" {
			continue
		}
		if _, err := strconv.ParseUint(d.Key, 10, 64); err != nil {
			continue
		}
		l := Library{Key: d.Key, Title: clean(d.Title)}
		out = append(out, l)
		for _, loc := range d.Location {
			if loc.Path != "" {
				l.Folder = clean(loc.Path)
				out = append(out, l)
			}
		}
	}
	if len(out) == 0 {
		return nil, errNoMusic
	}
	return out, nil
}

func under(file, folder string) bool {
	if folder == "" {
		return true
	}
	norm := func(p string) string { return strings.ReplaceAll(p, "\\", "/") }
	return strings.HasPrefix(norm(file), strings.TrimRight(norm(folder), "/")+"/")
}

func validPath(path, prefix string) bool {
	return strings.HasPrefix(path, prefix) && !strings.ContainsAny(path, "?#\\") && !strings.Contains(path, "..") && clean(path) == path
}

func (c *Client) Tracks(ctx context.Context, l Library) ([]model.Track, error) {
	if _, err := strconv.ParseUint(l.Key, 10, 64); err != nil {
		return nil, errors.New("Select a Plex library")
	}
	var tracks []model.Track
	for offset := 0; ; {
		path := fmt.Sprintf("/library/sections/%s/all?type=10&X-Plex-Container-Start=%d&X-Plex-Container-Size=300", l.Key, offset)
		page, err := c.list(ctx, path)
		if err != nil {
			return nil, err
		}
		if page.Offset != offset || (len(page.Metadata) == 0 && offset < page.TotalSize) {
			return nil, errors.New("Plex returned an incomplete library")
		}
		for _, t := range page.Metadata {
			if _, err := strconv.ParseUint(t.RatingKey, 10, 64); err != nil || len(t.Media) == 0 || len(t.Media[0].Part) == 0 {
				continue
			}
			part := t.Media[0].Part[0]
			if !validPath(part.Key, "/library/parts/") || !under(part.File, l.Folder) {
				continue
			}
			thumb := t.ParentThumb
			if thumb == "" {
				thumb = t.Thumb
			}
			if !validPath(thumb, "/library/metadata/") {
				thumb = ""
			}
			artist := t.OriginalTitle
			if artist == "" {
				artist = t.GrandparentTitle
			}
			tracks = append(tracks, model.Track{
				Year: t.releaseYear(), Genres: t.genres(), ID: "plex:" + clean(t.RatingKey), Name: clean(t.Title), PlexPart: part.Key,
				Artists:     []model.Artist{{ID: clean(t.GrandparentRatingKey), Name: clean(artist)}},
				Album:       &model.AlbumRef{ID: t.ParentRatingKey, Name: clean(t.ParentTitle), ImageURL: thumb},
				Duration:    time.Duration(t.Duration) * time.Millisecond,
				TrackNumber: t.Index,
				DiscNumber:  t.ParentIndex,
			})
		}
		offset += len(page.Metadata)
		if offset >= page.TotalSize {
			break
		}
	}
	if len(tracks) == 0 {
		return nil, errors.New("No playable tracks. Try the whole music library.")
	}
	return tracks, nil
}

// TrackEdit describes metadata corrections to write back to a Plex server.
// Album and Year edits are sent to the parent album only when AlbumSet or
// YearSet are true, so track-level title/artist fixes never disturb the album.
type TrackEdit struct {
	TrackID     string
	SectionKey  string
	AlbumID     string
	ArtistID    string
	Title       string
	Artist      string
	PatchOnly   bool // when true, skip writing title/artist and only patch TrackNumber/Album/Year
	Album       string
	AlbumSet    bool
	Year        int
	ReleaseDate string // optional YYYY-MM-DD; falls back to YYYY-01-01 when YearSet && Year > 0
	YearSet     bool
	TrackNumber int
	TrackNumSet bool
}

// AlbumUpdateError reports that track-level fields were saved to Plex,
// while the follow-up parent album update failed.
type AlbumUpdateError struct {
	Err error
}

func (e *AlbumUpdateError) Error() string { return e.Err.Error() }
func (e *AlbumUpdateError) Unwrap() error { return e.Err }

// SortTitle returns the Plex-style sort title by stripping a leading English
// article ("The ", "A ", "An ") when non-empty text follows it.
func SortTitle(s string) string {
	s = strings.TrimSpace(clean(s))
	if s == "" {
		return ""
	}
	lower := strings.ToLower(s)
	for _, prefix := range []string{"the ", "an ", "a "} {
		if strings.HasPrefix(lower, prefix) {
			if rest := strings.TrimSpace(s[len(prefix):]); rest != "" {
				return rest
			}
		}
	}
	return s
}

// SortKey returns the lowercase Plex-style sort key for local alphabetical ordering.
func SortKey(s string) string {
	return strings.ToLower(SortTitle(s))
}

func formatAlbumDate(dateStr string, year int) string {
	dateStr = strings.TrimSpace(dateStr)
	if len(dateStr) == 10 {
		if _, err := time.Parse("2006-01-02", dateStr); err == nil {
			return dateStr
		}
	}
	if year >= 1000 && year <= 9999 {
		return fmt.Sprintf("%04d-01-01", year)
	}
	return ""
}

// UpdateTrack writes edited metadata fields back to Plex and locks modified
// fields so automated library refreshes preserve the correction.
func (c *Client) UpdateTrack(ctx context.Context, edit TrackEdit) error {
	key, ok := strings.CutPrefix(edit.TrackID, "plex:")
	if !ok || !numericID(key) {
		return errors.New("Choose a Plex track to edit")
	}
	title := strings.TrimSpace(clean(edit.Title))
	if !edit.PatchOnly && title == "" {
		return errors.New("Track title cannot be empty")
	}
	artist := strings.TrimSpace(clean(edit.Artist))
	album := strings.TrimSpace(clean(edit.Album))
	if edit.AlbumSet && album == "" {
		return errors.New("Album name cannot be empty")
	}
	if edit.YearSet && edit.Year != 0 && (edit.Year < 1000 || edit.Year > 9999) {
		return errors.New("Enter a 4-digit release year or leave blank")
	}
	if edit.TrackNumSet && (edit.TrackNumber < 0 || edit.TrackNumber > 9999) {
		return errors.New("Enter a valid track number or leave blank")
	}

	section := strings.TrimSpace(edit.SectionKey)
	albumID := strings.TrimSpace(edit.AlbumID)
	artistID := strings.TrimSpace(edit.ArtistID)
	needAlbum := edit.AlbumSet || edit.YearSet
	if !numericID(section) || (needAlbum && !numericID(albumID)) || (edit.AlbumSet && !numericID(artistID)) {
		data, err := c.list(ctx, "/library/metadata/"+key)
		if err != nil {
			return err
		}
		if !numericID(section) {
			if s := strings.TrimSpace(data.LibrarySectionID.String()); numericID(s) {
				section = s
			} else if len(data.Metadata) > 0 {
				if s := strings.TrimSpace(data.Metadata[0].LibrarySectionID.String()); numericID(s) {
					section = s
				}
			}
		}
		if len(data.Metadata) > 0 {
			if needAlbum && !numericID(albumID) {
				if p := strings.TrimSpace(data.Metadata[0].ParentRatingKey); numericID(p) {
					albumID = p
				}
			}
			if edit.AlbumSet && !numericID(artistID) {
				if g := strings.TrimSpace(data.Metadata[0].GrandparentRatingKey); numericID(g) {
					artistID = g
				}
			}
		}
	}
	if edit.AlbumSet && !numericID(artistID) && numericID(albumID) {
		if albumData, err := c.list(ctx, "/library/metadata/"+albumID); err == nil && len(albumData.Metadata) > 0 {
			if p := strings.TrimSpace(albumData.Metadata[0].ParentRatingKey); numericID(p) {
				artistID = p
			}
		}
	}
	if !numericID(section) {
		return errors.New("Could not determine the Plex library for this track")
	}
	if needAlbum && !numericID(albumID) {
		return errors.New("Could not find the parent Plex album to update")
	}
	if edit.AlbumSet && !numericID(artistID) {
		return errors.New("Could not find the parent Plex artist for this album")
	}

	needTrackPut := !edit.PatchOnly || edit.TrackNumSet
	if needTrackPut {
		args := url.Values{
			"type":                 {"10"},
			"id":                   {key},
			"includeExternalMedia": {"1"},
		}
		if !edit.PatchOnly {
			args.Set("title.value", title)
			args.Set("title.locked", "1")
			args.Set("titleSort.value", SortTitle(title))
			args.Set("titleSort.locked", "1")
			if artist != "" {
				args.Set("originalTitle.value", artist)
				args.Set("originalTitle.locked", "1")
			} else {
				args.Set("originalTitle.value", "")
				args.Set("originalTitle.locked", "0")
			}
		}
		if edit.TrackNumSet {
			if edit.TrackNumber > 0 {
				args.Set("index.value", strconv.Itoa(edit.TrackNumber))
				args.Set("index.locked", "1")
			} else {
				args.Set("index.value", "")
				args.Set("index.locked", "0")
			}
		}
		body, err := c.request(ctx, http.MethodPut, "/library/sections/"+section+"/all?"+args.Encode())
		if err != nil {
			if strings.Contains(err.Error(), "denied access") {
				return errors.New("Plex denied editing this track. Only the server admin can update metadata.")
			}
			return err
		}
		body.Close()
	}

	if needAlbum {
		albumArgs := url.Values{
			"type":                 {"9"},
			"id":                   {albumID},
			"includeExternalMedia": {"1"},
		}
		if edit.AlbumSet {
			// Plex requires artist.id.value (the album's parent artist ratingKey)
			// when renaming an album via type=9, or it rejects the PUT with HTTP 400.
			albumArgs.Set("artist.id.value", artistID)
			albumArgs.Set("title.value", album)
			albumArgs.Set("title.locked", "1")
			albumArgs.Set("titleSort.value", SortTitle(album))
			albumArgs.Set("titleSort.locked", "1")
		}
		if edit.YearSet {
			// Plex albums store release year on originallyAvailableAt (YYYY-MM-DD),
			// not on a writable year field.
			if date := formatAlbumDate(edit.ReleaseDate, edit.Year); date != "" {
				albumArgs.Set("originallyAvailableAt.value", date)
				albumArgs.Set("originallyAvailableAt.locked", "1")
			} else {
				albumArgs.Set("originallyAvailableAt.value", "")
				albumArgs.Set("originallyAvailableAt.locked", "0")
			}
		}
		ab, err := c.request(ctx, http.MethodPut, "/library/sections/"+section+"/all?"+albumArgs.Encode())
		if err != nil {
			var albumErr error
			if strings.Contains(err.Error(), "denied access") {
				albumErr = errors.New("Track saved, but Plex denied editing the album.")
			} else {
				albumErr = fmt.Errorf("Track saved, but updating the album failed: %w", err)
			}
			if needTrackPut {
				return &AlbumUpdateError{Err: albumErr}
			}
			return albumErr
		}
		ab.Close()
	}
	return nil
}

func (c *Client) Stream(part string) (string, string, error) {
	if !validPath(part, "/library/parts/") {
		return "", "", errors.New("Invalid Plex media part")
	}
	return c.server + part, c.token, nil
}

func (c *Client) Cover(ctx context.Context, path string) (image.Image, error) {
	if strings.HasPrefix(path, localCoverPrefix) {
		return readLocalCover(path)
	}
	if !validPath(path, "/library/metadata/") {
		return nil, errors.New("No Plex artwork")
	}
	body, err := c.get(ctx, path)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	img, _, err := image.Decode(io.LimitReader(body, 12<<20))
	return img, err
}

// Lyrics looks for a timed stream first and uses a plain stream if available.
func (c *Client) Lyrics(ctx context.Context, id string) string {
	key := strings.TrimPrefix(id, "plex:")
	if _, err := strconv.ParseUint(key, 10, 64); err != nil {
		return ""
	}
	data, err := c.list(ctx, "/library/metadata/"+key)
	if err != nil || len(data.Metadata) == 0 {
		return ""
	}
	var timed, plain string
	for _, media := range data.Metadata[0].Media {
		for _, part := range media.Part {
			for _, s := range part.Stream {
				if s.StreamType != 4 || !validPath(s.Key, "/library/streams/") {
					continue
				}
				if strings.EqualFold(s.Format, "lrc") {
					timed = s.Key
				} else if plain == "" {
					plain = s.Key
				}
			}
		}
	}
	// Plex can still advertise an expired stream. Try the other format
	// before giving up, especially when remote lyrics are disabled.
	for _, path := range []string{timed, plain} {
		if path == "" {
			continue
		}
		body, err := c.get(ctx, path)
		if err != nil {
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(body, 512<<10))
		body.Close()
		if text := strings.TrimSpace(string(raw)); err == nil && text != "" {
			return text
		}
	}
	return ""
}

func (t item) releaseYear() int {
	if t.Year > 0 {
		return t.Year
	}
	return t.ParentYear
}
func (t item) genres() []string {
	var tags []string
	for _, g := range t.Genre {
		if v := clean(g.Tag); v != "" {
			switch strings.ToLower(v) {
			case "hip hop", "hiphop", "hip-hop":
				v = "Hip-Hop"
			case "all genres":
				continue
			}
			tags = append(tags, v)
		}
	}
	return tags
}

// MixLibrary enriches a private copy on demand. Loading the normal library
// never waits on album queries, and a partial index keeps track-level tags.
func (c *Client) MixLibrary(ctx context.Context, l Library, source []model.Track) ([]model.Track, error) {
	tracks := append([]model.Track(nil), source...)
	if _, err := strconv.ParseUint(l.Key, 10, 64); err != nil {
		return tracks, errors.New("Select a Plex library")
	}
	byAlbum := map[string][]int{}
	for i, t := range tracks {
		if t.Album != nil && t.Album.ID != "" {
			byAlbum[t.Album.ID] = append(byAlbum[t.Album.ID], i)
		}
	}
	for offset := 0; len(byAlbum) > 0; {
		page, err := c.list(ctx, fmt.Sprintf("/library/sections/%s/all?type=9&X-Plex-Container-Start=%d&X-Plex-Container-Size=300", l.Key, offset))
		if err != nil {
			return tracks, err
		}
		if page.Offset != offset || len(page.Metadata) == 0 {
			return tracks, errors.New("Incomplete Plex album list")
		}
		for _, album := range page.Metadata {
			tags := album.genres()
			for _, i := range byAlbum[album.RatingKey] {
				t := &tracks[i]
				if t.Year == 0 {
					t.Year = album.Year
				}
				if len(t.Genres) == 0 {
					t.Genres = tags
				}
			}
			delete(byAlbum, album.RatingKey)
		}
		offset += len(page.Metadata)
		if offset >= page.TotalSize {
			break
		}
	}
	return tracks, nil
}
