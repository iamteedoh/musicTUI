// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI listening library
// ## Date Created: 2026-12-12
// ## Description: Find public stations and podcast feeds and keep private playback URLs out of the webview.

package studio

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type Item struct {
	ID, Title, Detail, Kind string
	Art                     string `json:",omitempty"`
	Publisher               string `json:",omitempty"`
	Album                   string `json:",omitempty"`
	About                   string `json:",omitempty"`
	Genres                  string `json:",omitempty"`
	Site                    string `json:",omitempty"`
	Language                string `json:",omitempty"`
	Location                string `json:",omitempty"`
	Format                  string `json:",omitempty"`
	Published               string `json:",omitempty"`
	Rating                  string `json:",omitempty"`
	Count                   int    `json:",omitempty"`
	Votes                   int    `json:",omitempty"`
	MS                      int64
	Live, Saved, Auto       bool
}
type record struct {
	Item
	URL           string
	Homepage      string          `json:",omitempty"`
	Artwork       string          `json:",omitempty"`
	Tracks        []playlistTrack `json:",omitempty"`
	playlistTitle string
}
type Result struct {
	Rows           []Item
	Focus          *Item `json:",omitempty"`
	Error          string
	PlaylistAccess bool `json:",omitempty"`
}
type feed struct {
	record
	Episodes []record
	Last     string
}
type library struct {
	Pins  []record
	Feeds map[string]feed
	Files map[string]record
}
type Catalog struct {
	mu          sync.Mutex
	workers     sync.WaitGroup
	autoStatus  map[string]string
	dir         string
	lib         library
	results     map[string]record
	active      map[string]bool
	downloads   chan struct{}
	images      map[string]artSource
	fallbacks   map[string]string
	artSlots    chan struct{}
	resolvers   chan struct{}
	ctx         context.Context
	cancel      context.CancelFunc
	client      *http.Client
	changed     func()
	cookiesFrom string
}

// SetCookiesFrom configures an optional browser cookie source (e.g. "firefox",
// "chrome") for yt-dlp. Empty string restores strict anonymous --no-cookies mode.
func (c *Catalog) SetCookiesFrom(browser string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.cookiesFrom = strings.TrimSpace(browser)
	c.mu.Unlock()
}

// CookiesFrom returns the configured opt-in browser cookie source, or "".
func (c *Catalog) CookiesFrom() string {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cookiesFrom
}

func id(raw string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))[:32] }

func validURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil && len(raw) <= 8192
}

// Validate the destination on the actual dial, including every redirect and
// every playlist segment. A public feed must never request a private host.
func publicIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsGlobalUnicast() && !ip.IsPrivate() && !netip.MustParsePrefix("100.64.0.0/10").Contains(ip) && !netip.MustParsePrefix("198.18.0.0/15").Contains(ip) && !netip.MustParsePrefix("64:ff9b::/96").Contains(ip)
}
func publicClient() *http.Client {
	tr := &http.Transport{
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 12 * time.Second,
		IdleConnTimeout:       60 * time.Second,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   8,
	}
	tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, err
		}
		ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
		dial := net.Dialer{Timeout: 5 * time.Second}
		for _, ip := range ips {
			if !publicIP(ip) {
				continue
			}
			conn, err := dial.DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
			if err == nil {
				return conn, nil
			}
		}
		return nil, errors.New("public host unavailable")
	}
	return &http.Client{Transport: tr, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) > 8 || !validURL(req.URL.String()) {
			return errors.New("invalid redirect")
		}
		return nil
	}}
}

func New(dir string, changed func()) (*Catalog, error) {
	if dir == "" {
		return nil, errors.New("missing profile")
	}
	c := &Catalog{autoStatus: map[string]string{}, dir: filepath.Join(dir, "listening"), client: publicClient(), results: map[string]record{}, active: map[string]bool{}, downloads: make(chan struct{}, 2), changed: changed}
	c.images = make(map[string]artSource)
	c.artSlots = make(chan struct{}, 3)
	c.resolvers = make(chan struct{}, 2)
	c.lib = library{Feeds: map[string]feed{}, Files: map[string]record{}}
	b, err := os.ReadFile(filepath.Join(c.dir, "library.json"))
	if err == nil {
		if json.Unmarshal(b, &c.lib) != nil || c.lib.Feeds == nil || c.lib.Files == nil {
			return nil, errors.New("unreadable podcast library")
		}
	} else if !os.IsNotExist(err) {
		return nil, err
	}
	c.ctx, c.cancel = context.WithCancel(context.Background())
	c.workers.Go(c.refreshLoop)
	return c, nil
}

func (c *Catalog) Close() {
	c.mu.Lock()
	c.cancel()
	c.mu.Unlock()
	c.workers.Wait()
	c.client.CloseIdleConnections()
}

func (c *Catalog) save() error {
	if err := os.MkdirAll(c.dir, 0700); err != nil {
		return err
	}
	b, err := json.Marshal(c.lib)
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(c.dir, ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(c.dir, "library.json"))
}

func (c *Catalog) get(ctx context.Context, raw string) (*http.Response, error) {
	return c.getRange(ctx, raw, -1, "")
}

func (c *Catalog) getRange(ctx context.Context, raw string, offset int64, ifRange string) (*http.Response, error) {
	if !validURL(raw) {
		return nil, errors.New("enter a public HTTP or HTTPS address")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", raw, nil)
	if err != nil {
		return nil, errors.New("invalid address")
	}
	req.Header.Set("User-Agent", "musicGUI/1.0 (+https://github.com/iamteedoh/musicTUI)")
	if offset > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", offset))
		if ifRange != "" {
			req.Header.Set("If-Range", ifRange)
		}
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, errors.New("could not reach the publisher")
	}
	okStatus := resp.StatusCode == http.StatusOK || (offset > 0 && resp.StatusCode == http.StatusPartialContent)
	if !okStatus {
		resp.Body.Close()
		return nil, fmt.Errorf("publisher returned HTTP %d", resp.StatusCode)
	}
	return resp, nil
}
func (c *Catalog) fetch(ctx context.Context, raw string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()
	resp, err := c.get(ctx, raw)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	const limit = 12 << 20
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(b) > limit {
		return nil, errors.New("incomplete or oversized response")
	}
	return b, nil
}

func (c *Catalog) radio(ctx context.Context, query string) ([]record, error) {
	if validURL(query) {
		u, _ := url.Parse(query)
		return []record{{Item: Item{ID: id(query), Title: u.Hostname(), Detail: "Direct stream", Kind: "radio", Live: true}, URL: query}}, nil
	}
	if strings.Contains(query, "://") {
		return nil, errors.New("enter a public HTTP or HTTPS stream URL")
	}
	// Query name and genre independently. Radio Browser combines them with AND.
	var rows []record
	seen := map[string]bool{}
	filters := []string{"name", "tag"}
	if query == "" {
		filters = filters[:1]
	}
	for _, field := range filters {
		args := url.Values{"limit": {"40"}, "hidebroken": {"true"}, "order": {"clickcount"}, "reverse": {"true"}}
		if query != "" {
			args.Set(field, query)
		}
		var results []struct {
			Name, Country, State, Language, Codec, Tags, Homepage, Favicon string
			Votes                                                          int
			Bitrate                                                        int
			Stream                                                         string `json:"url_resolved"`
		}
		for _, host := range []string{"de1", "fi1", "at1"} {
			b, err := c.fetch(ctx, "https://"+host+".api.radio-browser.info/json/stations/search?"+args.Encode())
			if err == nil && json.Unmarshal(b, &results) == nil {
				break
			}
		}
		if results == nil && len(rows) == 0 {
			return nil, errors.New("Radio Browser unavailable. Try a direct stream URL.")
		}
		for _, r := range results {
			if !validURL(r.Stream) || seen[r.Stream] {
				continue
			}
			seen[r.Stream] = true
			genres := labels(strings.Split(r.Tags, ","))
			format := r.Codec
			if r.Bitrate > 0 {
				format = strings.TrimSpace(fmt.Sprintf("%s %d kbps", format, r.Bitrate))
			}
			location := labels([]string{r.State, r.Country})
			site := siteName(r.Homepage)
			rows = append(rows, record{Item: Item{ID: id(r.Stream), Title: strings.TrimSpace(r.Name), Detail: joinInfo(location, format), Kind: "radio", Live: true, Location: location, Language: labels(strings.Split(r.Language, ",")), Genres: genres, Format: format, Site: site, Votes: r.Votes}, URL: r.Stream, Artwork: r.Favicon, Homepage: r.Homepage})
		}
	}
	return rows, nil
}

func (c *Catalog) directory(ctx context.Context, q string) ([]record, error) {
	if q == "" {
		return nil, errors.New("enter a show name or RSS address")
	}
	if validURL(q) {
		return c.subscribe(ctx, q)
	}
	if strings.Contains(q, "://") {
		return nil, errors.New("enter a public HTTP or HTTPS feed URL")
	}
	b, err := c.fetch(ctx, "https://itunes.apple.com/search?media=podcast&entity=podcast&limit=30&term="+url.QueryEscape(q))
	if err != nil {
		return nil, err
	}
	var reply struct {
		Results []struct {
			CollectionName, ArtistName, FeedURL, ArtworkURL600, ArtworkURL100, PrimaryGenreName, ReleaseDate, ContentAdvisoryRating string
			Genres                                                                                                                  []string
			TrackCount                                                                                                              int
		}
	}
	if json.Unmarshal(b, &reply) != nil {
		return nil, errors.New("podcast directory unavailable")
	}
	var rows []record
	for _, r := range reply.Results {
		if validURL(r.FeedURL) {
			art := r.ArtworkURL600
			if !validURL(art) {
				art = r.ArtworkURL100
			}
			genres := labels(r.Genres)
			if genres == "" {
				genres = r.PrimaryGenreName
			}
			date, _ := time.Parse(time.RFC3339, r.ReleaseDate)
			rows = append(rows, record{Item: Item{ID: id(r.FeedURL), Title: r.CollectionName, Detail: r.ArtistName, Publisher: r.ArtistName, Kind: "show", Count: r.TrackCount, Genres: genres, Rating: r.ContentAdvisoryRating, Published: displayDate(date)}, URL: r.FeedURL, Artwork: art})
		}
	}
	return rows, nil
}
func (c *Catalog) find(key string) (record, bool) {
	if file, ok := c.lib.Files[key]; ok {
		return file, true
	}
	if f, ok := c.lib.Feeds[key]; ok {
		return f.record, true
	}
	if r, ok := c.results[key]; ok {
		return r, true
	}
	for _, f := range c.lib.Feeds {
		for _, e := range f.Episodes {
			if e.ID == key {
				return e, true
			}
		}
	}
	return record{}, false
}

// Register before releasing the lock so Close cannot finish between the
// closed check and starting a worker that owns temporary resources.
func (c *Catalog) beginWork() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.ctx.Err() != nil {
		return false
	}
	c.workers.Add(1)
	return true
}

func (c *Catalog) Query(op, key string) Result {
	if !c.beginWork() {
		return Result{Error: "Library closed"}
	}
	defer c.workers.Done()
	timeout := 35 * time.Second
	if op == "importTracks" {
		timeout = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(c.ctx, timeout)
	defer cancel()
	key = strings.TrimSpace(key)
	if op == "checkPlaylist" {
		key = YouTubePlaylistURL(PlaylistID(key))
		if key == "" {
			return Result{Error: "Paste the playlist’s Share link, including list=. For a single song, choose Songs."}
		}
	}
	rows, err := c.query(ctx, op, key)
	if err != nil {
		return Result{Error: err.Error(), PlaylistAccess: errors.Is(err, errPlaylistAccess)}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.results) > 2048 {
		clear(c.results)
	}
	var result Result
	if op == "checkPlaylist" && len(rows) > 0 {
		result.Focus = &Item{ID: PlaylistID(key), Title: rows[0].playlistTitle, Kind: "playlist", Count: len(rows)}
	}
	if op == "episodes" || op == "refresh" {
		if f, ok := c.lib.Feeds[key]; ok {
			item := c.present(f.record)
			result.Focus = &item
		}
	}
	for _, r := range rows {
		if native(r.Kind) || r.Kind == "show" || r.Kind == "radio" || op == "preview" {
			c.results[r.ID] = r
		}
		_, r.Saved = c.lib.Files[r.ID]
		if _, ok := c.lib.Feeds[r.ID]; ok {
			r.Saved = true
		}
		result.Rows = append(result.Rows, c.present(r))
	}
	return result
}
func (c *Catalog) query(ctx context.Context, op, key string) ([]record, error) {
	switch op {
	case "checkPlaylist":
		return c.lookupTracks(ctx, "youtube", key)
	case "youtube", "soundcloud":
		return c.lookupTracks(ctx, op, key)
	case "importTracks":
		return c.importTracks(ctx, key)
	case "iheart":
		return c.heart(ctx, key)
	case "radio":
		return c.radio(ctx, key)
	case "discover":
		return c.directory(ctx, key)
	case "download":
		return nil, c.download(c.ctx, key)
	case "refresh":
		return c.refresh(ctx, key)
	case "follow", "preview":
		c.mu.Lock()
		r, ok := c.results[key]
		c.mu.Unlock()
		if ok && op == "preview" && r.Kind == "radio" {
			if validURL(r.Homepage) {
				r.About, _ = c.stationPage(ctx, r.Homepage)
			}
			return []record{r}, nil
		}
		if !ok || r.Kind != "show" {
			return nil, errors.New("search for this show again")
		}
		if op == "preview" {
			b, err := c.fetch(ctx, r.URL)
			if err != nil {
				return nil, err
			}
			f, err := parseFeed(b, r.URL)
			if err != nil {
				return nil, err
			}
			f.mergeListing(r)
			f.Kind = "show"
			return append([]record{f.record}, f.Episodes[:min(len(f.Episodes), 4)]...), nil
		}
		return c.subscribe(ctx, r.URL)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var rows []record
	switch op {
	case "pin", "pins", "unpin":
		return c.shelf(op, key)
	case "localPlaylist":
		return c.localPlaylist(key)
	case "library", "files":
		if op == "library" {
			for _, f := range c.lib.Feeds {
				r := f.record
				if f.Auto && c.autoStatus[f.ID] != "" {
					r.Detail += " · " + c.autoStatus[f.ID]
				}
				rows = append(rows, r)
			}
		} else {
			for _, e := range c.lib.Files {
				rows = append(rows, e)
			}
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i].Title < rows[j].Title })
		return rows, nil
	case "delete":
		r, ok := c.lib.Files[key]
		if !ok {
			return nil, errors.New("download missing")
		}
		delete(c.lib.Files, key)
		if c.save() != nil {
			c.lib.Files[key] = r
			return nil, errors.New("could not update downloads")
		}
		if err := os.Remove(c.file(key)); err != nil && !os.IsNotExist(err) {
			return nil, errors.New("could not remove audio file")
		}
		return nil, nil
	case "episodes", "auto", "unfollow":
		f, ok := c.lib.Feeds[key]
		if !ok {
			return nil, errors.New("subscription missing")
		}
		if op == "episodes" {
			return f.Episodes, nil
		}
		old := f
		if op == "auto" {
			f.Auto = !f.Auto
			c.lib.Feeds[key] = f
		} else {
			delete(c.lib.Feeds, key)
		}
		if c.save() != nil {
			c.lib.Feeds[key] = old
			return nil, errors.New("could not save subscriptions")
		}
		if op == "auto" && f.Auto {
			c.workers.Go(func() { c.latest(key) })
		}
		return nil, nil
	}
	return nil, errors.New("unknown library request")
}
