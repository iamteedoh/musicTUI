// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI podcasts
// ## Date Created: 2026-12-12
// ## Description: Parse published and live RSS episodes and manage opt-in offline downloads.

package studio

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/mail"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

type episode struct {
	published   time.Time
	Images      []feedImage `xml:"image"`
	Encoded     string      `xml:"http://purl.org/rss/1.0/modules/content/ encoded"`
	Description string      `xml:"description"`
	Summary     string      `xml:"summary"`
	GUID        string      `xml:"guid"`
	Title       string      `xml:"title"`
	Duration    string      `xml:"duration"`
	Date        string      `xml:"pubDate"`
	Status      string      `xml:"status,attr"`
	Enclosures  []struct {
		URL  string `xml:"url,attr"`
		Type string `xml:"type,attr"`
	} `xml:"enclosure"`
	Alternatives []struct {
		Sources []struct {
			URI string `xml:"uri,attr"`
		} `xml:"source"`
	} `xml:"alternateEnclosure"`
}

func duration(raw string) int64 {
	var n int64
	for _, part := range strings.Split(strings.TrimSpace(raw), ":") {
		v, err := strconv.ParseInt(part, 10, 32)
		if err != nil || v < 0 || v > 604800 {
			return 0
		}
		n = n*60 + v
		if n > 604800 {
			return 0
		}
	}
	return n * 1000
}

func parseFeed(b []byte, raw string) (feed, error) {
	var rss struct {
		Channel struct {
			Title       string      `xml:"title"`
			Images      []feedImage `xml:"image"`
			Author      string      `xml:"author"`
			Description string      `xml:"description"`
			Summary     string      `xml:"summary"`
			Language    string      `xml:"language"`
			Link        string      `xml:"link"`
			Explicit    string      `xml:"explicit"`
			Categories  []struct {
				Text  string `xml:"text,attr"`
				Value string `xml:",chardata"`
			} `xml:"category"`
			Items []episode `xml:"item"`
			Live  []episode `xml:"liveItem"`
		} `xml:"channel"`
	}
	if xml.Unmarshal(b, &rss) != nil || rss.Channel.Title == "" {
		return feed{}, errors.New("expected a podcast RSS feed")
	}
	ch := rss.Channel
	var genres []string
	for _, g := range ch.Categories {
		genres = append(genres, g.Text, g.Value)
	}
	if ch.Description == "" {
		ch.Description = ch.Summary
	}
	f := feed{record: record{Item: Item{ID: id(raw), Title: strings.TrimSpace(ch.Title), Kind: "feed", Publisher: plain(ch.Author, 240), Language: strings.TrimSpace(ch.Language), Genres: labels(genres), About: formatNotes(ch.Description, 6000), Site: siteName(ch.Link)}, URL: raw, Artwork: artwork(ch.Images, raw)}}
	switch strings.ToLower(ch.Explicit) {
	case "true", "yes", "explicit":
		f.Rating = "Explicit"
	case "false", "no", "clean":
		f.Rating = "Clean"
	}
	for i := range ch.Items {
		ch.Items[i].published, _ = mail.ParseDate(ch.Items[i].Date)
	}
	slices.SortStableFunc(ch.Items, func(a, b episode) int { return b.published.Compare(a.published) })
	seen := map[string]bool{}
	add := func(e episode, live bool) {
		var media string
		for _, enc := range e.Enclosures {
			if validURL(enc.URL) && !strings.HasPrefix(enc.Type, "image/") {
				media = enc.URL
				break
			}
		}
		if media == "" {
			for _, alt := range e.Alternatives {
				for _, src := range alt.Sources {
					if validURL(src.URI) {
						media = src.URI
						break
					}
				}
				if media != "" {
					break
				}
			}
		}
		if media == "" || seen[media] || len(f.Episodes) >= 250 {
			return
		}
		seen[media] = true
		detail := ch.Title
		if !e.published.IsZero() {
			detail += " · " + e.published.Format("2 Jan 2006")
		}
		identity := media
		if e.GUID != "" {
			identity = raw + "\x00" + e.GUID
		}
		ms := duration(e.Duration)
		if live {
			ms = 0
		}
		// Format candidates before selecting so markup-only content:encoded (e.g. an
		// iframe) falls back cleanly to a readable description or summary.
		descNotes := formatNotes(e.Description, 6000)
		encodedNotes := formatNotes(e.Encoded, 6000)
		notes := descNotes
		if len(encodedNotes) > len(notes) {
			notes = encodedNotes
		}
		if notes == "" {
			notes = formatNotes(e.Summary, 6000)
		}
		date := displayDate(e.published)
		if f.Published == "" && !live {
			f.Published = date
		}
		f.Episodes = append(f.Episodes, record{Item: Item{ID: id(identity), Title: e.Title, Detail: detail, Kind: "episode", MS: ms, Live: live, Published: date, About: notes}, URL: media, Artwork: artwork(e.Images, raw)})
	}
	for _, e := range ch.Live {
		if e.Status == "live" {
			add(e, true)
		}
	}
	for _, e := range ch.Items {
		add(e, false)
	}
	f.Count = max(len(ch.Items), len(f.Episodes))
	f.Detail = fmt.Sprintf("%d episodes", len(f.Episodes))
	if f.Count > len(f.Episodes) {
		f.Detail = fmt.Sprintf("%d of %d episodes", len(f.Episodes), f.Count)
	}
	if len(f.Episodes) > 0 && f.Episodes[0].Live {
		f.Detail = "Live now · " + f.Detail
	}
	return f, nil
}

func (c *Catalog) subscribe(ctx context.Context, raw string) ([]record, error) {
	return c.readFeed(ctx, raw, false)
}
func (c *Catalog) refresh(ctx context.Context, key string) ([]record, error) {
	c.mu.Lock()
	f, ok := c.lib.Feeds[key]
	c.mu.Unlock()
	if !ok {
		return nil, errors.New("subscription missing")
	}
	return c.readFeed(ctx, f.URL, true)
}
func (c *Catalog) readFeed(ctx context.Context, raw string, refresh bool) ([]record, error) {
	b, err := c.fetch(ctx, raw)
	if err != nil {
		return nil, err
	}
	f, err := parseFeed(b, raw)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	old, exists := c.lib.Feeds[f.ID]
	if refresh && !exists {
		return nil, errors.New("subscription removed")
	}
	if exists {
		f.mergeListing(old.record)
	} else {
		f.mergeListing(c.results[f.ID])
	}
	f.Auto, f.Last = old.Auto, old.Last
	c.lib.Feeds[f.ID] = f
	if c.save() != nil {
		if exists {
			c.lib.Feeds[f.ID] = old
		} else {
			delete(c.lib.Feeds, f.ID)
		}
		return nil, errors.New("cannot save podcast library")
	}
	if f.Auto {
		c.workers.Go(func() { c.latest(f.ID) })
	}
	return f.Episodes, nil
}

func (c *Catalog) refreshLoop() {
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-timer.C:
			c.mu.Lock()
			var keys []string
			for k := range c.lib.Feeds {
				keys = append(keys, k)
			}
			c.mu.Unlock()
			for _, k := range keys {
				if c.ctx.Err() != nil {
					return
				}
				_, _ = c.refresh(c.ctx, k)
			}
			if len(keys) > 0 && c.changed != nil {
				c.changed()
			}
			timer.Reset(30 * time.Minute)
		}
	}
}

func (c *Catalog) latest(key string) {
	c.mu.Lock()
	f := c.lib.Feeds[key]
	var episode string
	if f.Auto {
		for _, e := range f.Episodes {
			if !e.Live {
				episode = e.ID
				break
			}
		}
	}
	if episode == "" || episode == f.Last || c.active[episode] {
		c.mu.Unlock()
		return
	}
	c.autoStatus[key] = "Saving latest…"
	c.mu.Unlock()
	if c.changed != nil {
		c.changed()
	}
	err := c.download(c.ctx, episode)
	c.mu.Lock()
	delete(c.autoStatus, key)
	if updated, ok := c.lib.Feeds[key]; ok && updated.Auto {
		if err != nil {
			c.autoStatus[key] = "Download failed · will retry"
		} else {
			updated.Last = episode
			c.lib.Feeds[key] = updated
			_ = c.save()
		}
	}
	c.mu.Unlock()
	if c.changed != nil {
		c.changed()
	}
}

func (c *Catalog) file(key string) string { return filepath.Join(c.dir, id(key)+".audio") }
func (c *Catalog) download(ctx context.Context, key string) error {
	c.mu.Lock()
	r, ok := c.find(key)
	_, saved := c.lib.Files[key]
	active := c.active[key]
	if !ok || r.Kind != "episode" || r.Live || active {
		c.mu.Unlock()
		return errors.New("episode unavailable or already downloading")
	}
	if saved {
		c.mu.Unlock()
		return nil
	}
	c.active[key] = true
	c.mu.Unlock()
	defer func() { c.mu.Lock(); delete(c.active, key); c.mu.Unlock() }()
	select {
	case c.downloads <- struct{}{}:
		defer func() { <-c.downloads }()
	case <-ctx.Done():
		return ctx.Err()
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Minute)
	defer cancel()
	resp, err := c.get(ctx, r.URL)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	const maxSize = 512 << 20
	typ := strings.ToLower(resp.Header.Get("Content-Type"))
	if resp.ContentLength > maxSize || strings.Contains(typ, "mpegurl") || strings.Contains(typ, "text/html") {
		return errors.New("expected an audio file up to 512 MB")
	}
	if err := os.MkdirAll(c.dir, 0700); err != nil {
		return errors.New("cannot create download folder")
	}
	tmp, err := os.CreateTemp(c.dir, ".episode-*")
	if err != nil {
		return errors.New("cannot write downloads")
	}
	defer os.Remove(tmp.Name())
	n, err := io.Copy(tmp, io.LimitReader(resp.Body, maxSize+1))
	if closeErr := tmp.Close(); err != nil || closeErr != nil || n < 1 || n > maxSize {
		return errors.New("incomplete or oversized download")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if os.Rename(tmp.Name(), c.file(key)) != nil {
		return errors.New("cannot save episode")
	}
	c.lib.Files[key] = r
	if c.save() != nil {
		delete(c.lib.Files, key)
		os.Remove(c.file(key))
		return errors.New("cannot update downloads")
	}
	return nil
}
