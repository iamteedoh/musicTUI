// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI listening tests
// ## Date Created: 2026-12-12
// ## Description: Test live RSS, discovery, download persistence and service addresses.

package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

const sampleRSS = `<rss xmlns:podcast="https://podcastindex.org/namespace/1.0" xmlns:itunes="urn:itunes"><channel><title>Radio &amp; Science</title>
 <item><title>First</title><pubDate>Fri, 04 Dec 2026 10:00:00 GMT</pubDate><enclosure url="https://shows.example/1.mp3"/></item>
 <item><title>Newest</title><pubDate>Fri, 11 Dec 2026 10:00:00 GMT</pubDate><itunes:duration>01:02:03</itunes:duration><guid>stable</guid><enclosure url="https://shows.example/2.mp3?token=private"/></item>
 <item><title>Broken</title><enclosure url="file:///secret"/></item>
 <podcast:liveItem status="ended"><title>Done</title><enclosure url="https://shows.example/old"/></podcast:liveItem>
 <podcast:liveItem status="live"><title>On air</title><podcast:alternateEnclosure><podcast:source uri="https://shows.example/live"/></podcast:alternateEnclosure></podcast:liveItem>
</channel></rss>`

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }
func response(req *http.Request, b string) *http.Response {
	return &http.Response{Request: req, StatusCode: 200, Body: io.NopCloser(strings.NewReader(b)), Header: http.Header{}}
}

func TestPodcastLibrary(t *testing.T) {
	root := t.TempDir()
	done := make(chan struct{}, 1)
	c, err := New(root, func() {
		select {
		case done <- struct{}{}:
		default:
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.client.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/rss":
			return response(req, sampleRSS), nil
		case "/2.mp3":
			return response(req, "episode audio"), nil
		default:
			t.Errorf("unexpected fetch %q", req.URL.Path)
			return response(req, ""), nil
		}
	})
	res := c.Query("discover", "https://shows.example/rss")
	if res.Error != "" || len(res.Rows) != 3 || !res.Rows[0].Live || res.Rows[1].MS != 3723000 || res.Rows[1].Title != "Newest" {
		t.Fatalf("%+v", res)
	}
	b, _ := json.Marshal(res)
	if strings.Contains(string(b), "private") {
		t.Fatal("private URL in UI response")
	}
	if c.Query("download", res.Rows[0].ID).Error == "" {
		t.Fatal("saved live stream")
	}
	key := c.Query("library", "").Rows[0].ID
	if r := c.Query("auto", key); r.Error != "" {
		t.Fatal(r.Error)
	}
	timeout := time.After(2 * time.Second)
	for len(c.Query("files", "").Rows) == 0 {
		select {
		case <-done:
		case <-timeout:
			t.Fatal("automatic download did not finish")
		}
	}
	c.Close()
	fresh, err := New(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	files := fresh.Query("files", "").Rows
	if len(files) != 1 || !files[0].Saved || files[0].ID != res.Rows[1].ID {
		t.Fatalf("%+v", files)
	}
	file := fresh.file(files[0].ID)
	if b, err := os.ReadFile(file); err != nil || string(b) != "episode audio" {
		t.Fatal("bad offline file")
	}
	if fresh.Query("unfollow", key).Error != "" || len(fresh.Query("files", "").Rows) != 1 {
		t.Fatal("lost a download on unsubscribe")
	}
	if fresh.Query("delete", files[0].ID).Error != "" {
		t.Fatal("delete failed")
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("file not removed")
	}
}

func TestRadioLookupAndHLS(t *testing.T) {
	c, err := New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var names, tags bool
	c.client.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/json/stations/search":
			names = names || req.URL.Query().Get("name") == "Jazz"
			tags = tags || req.URL.Query().Get("tag") == "Jazz"
			return response(req, `[{"name":"Jazz FM","url_resolved":"https://radio.example/live.m3u8"},{"name":"bad","url_resolved":"file:///unsafe"}]`), nil
		case "/live.m3u8":
			return response(req, "#EXTM3U\n#EXT-X-TARGETDURATION:3\na.ts\nb.ts\n#EXT-X-ENDLIST"), nil
		case "/a.ts", "/b.ts":
			return response(req, req.URL.Path), nil
		}
		return nil, fmt.Errorf("unexpected request")
	})
	r := c.Query("radio", "Jazz")
	if !names || !tags || len(r.Rows) != 1 || !r.Rows[0].Live {
		t.Fatal(r)
	}
	reader, err := c.stream(context.Background(), "https://radio.example/live.m3u8", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	b, err := io.ReadAll(reader)
	if err != nil || string(b) != "/a.ts/b.ts" {
		t.Fatalf("%q %v", b, err)
	}
}
func TestPublicSources(t *testing.T) {
	for _, v := range []string{"127.0.0.1", "169.254.169.254", "192.168.1.1", "10.0.0.1", "::ffff:127.0.0.1", "::1", "fc00::1", "100.67.0.1"} {
		if publicIP(netip.MustParseAddr(v)) {
			t.Errorf("allowed %s", v)
		}
	}
	for _, v := range []string{"file:///home", "ftp://example.com", "http://user:pass@example.org", "https:///path"} {
		if validURL(v) {
			t.Errorf("allowed %s", v)
		}
	}
	for _, nativeService := range []string{"youtube", "iheart", "soundcloud"} {
		for _, op := range []string{"open", "library", "search", "playlist"} {
			if ServiceURL(nativeService, op, "PL1") != "" {
				t.Fatalf("%s opened a web player via %s", nativeService, op)
			}
		}
	}
	for svc, host := range hosts {
		for _, op := range []string{"open", "search"} {
			u, err := url.Parse(ServiceURL(svc, op, "? &/#/@a.example"))
			if err != nil || u.Hostname() != host || u.Scheme != "https" {
				t.Fatal("invalid player URL")
			}
		}
	}
}

func TestDiscoveryArtworkAndDetails(t *testing.T) {
	root := t.TempDir()
	c, err := New(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 768, 768))); err != nil {
		t.Fatal(err)
	}
	c.client.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		switch req.URL.Path {
		case "/search":
			return response(req, `{"results":[{"collectionName":"Night Shift","artistName":"Production House","feedUrl":"https://shows.example/rss?private","artworkUrl600":"https://cdn.example/show.png?private","trackCount":12,"genres":["Society","Podcasts"],"releaseDate":"2026-12-11T08:00:00Z"}]}`), nil
		case "/rss":
			return response(req, `<rss xmlns:itunes="urn:itunes"><channel><title>Night Shift</title><link>https://show.example/landing?private</link>
 <description><![CDATA[<p>A show &amp; a story.</p><script>private</script><p>Listen now</p>]]></description>
 <language>en</language><itunes:category text="News"/><item><title>One</title><itunes:summary>Show notes</itunes:summary><enclosure url="https://shows.example/audio?private"/></item>
 <item><title>Two</title><itunes:image href="/episode.jpg"/><enclosure url="https://shows.example/more"/></item></channel></rss>`), nil
		case "/show.png":
			return response(req, img.String()), nil
		case "/json/stations/search":
			return response(req, `[{"name":"Example Radio","url_resolved":"https://radio.example/live?private","homepage":"https://radio.example/home","favicon":"https://radio.example/old.svg","language":"English","tags":"rock,folk","country":"Canada","codec":"AAC","bitrate":96,"votes":17}]`), nil
		case "/home":
			return response(req, `<html><head><link rel="apple-touch-icon" href="/show.png"/><meta name="description" content="Example broadcast"/></head></html>`), nil
		default:
			t.Errorf("unexpected URL %s", req.URL.Path)
			return response(req, ""), nil
		}
	})
	lookup := func(op, key string) Item {
		t.Helper()
		result := c.Query(op, key)
		if result.Error != "" || len(result.Rows) == 0 {
			t.Fatal(op, result.Error)
		}
		b, _ := json.Marshal(result)
		if strings.Contains(string(b), "private") || strings.Contains(string(b), "https://") {
			t.Fatal("exposed publisher URL")
		}
		return result.Rows[0]
	}
	checkArt := func(c *Catalog, path string) {
		t.Helper()
		rr := httptest.NewRecorder()
		c.ServeHTTP(rr, httptest.NewRequest("GET", path, nil))
		cfg, _, err := image.DecodeConfig(rr.Body)
		if rr.Code != 200 || err != nil || cfg.Width != 384 || cfg.Height != 384 {
			t.Fatal(rr.Code, err, cfg)
		}
		img, err := c.ArtworkImage(context.Background(), path)
		if err != nil || img == nil || img.Bounds().Dx() != 384 || img.Bounds().Dy() != 384 {
			t.Fatalf("ArtworkImage(%q) = (%v, %v)", path, img, err)
		}
	}
	show := lookup("discover", "Night Shift")
	if show.Count != 12 || show.Published != "11 Dec 2026" || show.Publisher != "Production House" || show.Genres != "Society" || !strings.HasPrefix(show.Art, "/media-art/") {
		t.Fatal(show)
	}
	detail := lookup("preview", show.ID)
	if detail.About != "A show & a story.\n\nListen now" || detail.Site != "show.example" || detail.Language != "en" || detail.Genres != "News" || detail.Art != show.Art || len(c.Query("library", "").Rows) != 0 {
		t.Fatal(detail)
	}
	checkArt(c, show.Art)
	one := lookup("follow", show.ID)
	feed := lookup("library", "")
	episodes := c.Query("episodes", feed.ID)
	if one.Art != show.Art || one.About != "Show notes" || feed.Art != show.Art || episodes.Focus == nil || episodes.Focus.About != detail.About || episodes.Rows[1].Art == show.Art {
		t.Fatal("details lost")
	}
	station := lookup("radio", "Example")
	if station.Format != "AAC 96 kbps" || station.Location != "Canada" || station.Genres != "rock, folk" || station.Votes != 17 || lookup("preview", station.ID).About != "Example broadcast" {
		t.Fatal(station)
	}
	checkArt(c, station.Art)
	rr := httptest.NewRecorder()
	c.ServeHTTP(rr, httptest.NewRequest("GET", "/media-art/unknown", nil))
	if rr.Code != 404 {
		t.Fatal("unissued artwork path")
	}
	c.Close()
	fresh, err := New(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	fresh.client.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		t.Error("offline artwork used network")
		return nil, fmt.Errorf("offline")
	})
	saved := fresh.Query("library", "").Rows[0]
	if saved.Art != show.Art || saved.About != detail.About {
		t.Fatal(saved)
	}
	checkArt(fresh, saved.Art)
}

func TestRSSArtworkAndInvalidImages(t *testing.T) {
	for _, tag := range []string{`<image><url>https://example.org/art.png</url></image>`, `<itunes:image href="/art.png"/>`} {
		f, err := parseFeed([]byte(`<rss xmlns:itunes="urn:itunes"><channel><title>News</title>`+tag+`</channel></rss>`), "https://example.org/feed")
		if err != nil || f.Artwork != "https://example.org/art.png" {
			t.Fatal(err, f)
		}
	}
	c, err := New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.client.Transport = roundTrip(func(req *http.Request) (*http.Response, error) { return response(req, `<svg onload="alert(1)"/>`), nil })
	if _, err := c.thumbnail(context.Background(), "https://example.org/art.png"); err == nil {
		t.Fatal("served active content")
	}
}

func TestPlaylistShelf(t *testing.T) {
	for _, link := range []string{"https://youtube.com.example.org/?list=PL1", "file:///a?list=PL1", "https://example.com@youtube.com/?list=PL1", "https://music.youtube.com/?list=PL1%26a=2"} {
		if PlaylistID(link) != "" {
			t.Fatal(link)
		}
	}
	if YouTubePlaylistURL("bad&key=1") != "" || ServiceURL("unknown", "open", "") != "" {
		t.Fatal("invalid destination")
	}
	root := t.TempDir()
	c, err := New(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	pin := `{"Link":"https://music.youtube.com/playlist?list=PL_123-abc&si=private","Title":"My shelf"}`
	for range 2 {
		r := c.Query("pin", pin)
		if r.Error != "" || len(r.Rows) != 1 || r.Rows[0].ID != "PL_123-abc" || r.Rows[0].Title != "My shelf" {
			t.Fatal(r)
		}
	}
	c.Close()
	fresh, err := New(root, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer fresh.Close()
	pins := fresh.Query("pins", "")
	if len(pins.Rows) != 1 || YouTubePlaylistURL(pins.Rows[0].ID) != "https://www.youtube.com/playlist?list=PL_123-abc" {
		t.Fatal(pins)
	}
	if r := fresh.Query("unpin", pins.Rows[0].ID); r.Error != "" || len(r.Rows) != 0 {
		t.Fatal(r)
	}
}

func TestPodcastNotesFormattingAndContentEncoded(t *testing.T) {
	rawRSS := `<rss xmlns:content="http://purl.org/rss/1.0/modules/content/"><channel>
		<title>Deep Tech</title>
		<description><![CDATA[<p>Weekly engineering talks.</p><script>var secret = "private";</script><ul><li>Systems</li><li>Audio</li></ul>]]></description>
		<item>
			<title>Episode 42</title>
			<description>Short summary</description>
			<content:encoded><![CDATA[<p>Welcome back!</p><p>Chapters:<br/>00:00 Intro<br/>12:34 DSP Deep Dive</p><ul><li>Visit https://www.example.org/show?utm_source=feed</li><li>Second point</li></ul>]]></content:encoded>
			<enclosure url="https://shows.example/ep42.mp3" type="audio/mpeg"/>
		</item>
	</channel></rss>`
	f, err := parseFeed([]byte(rawRSS), "https://shows.example/rss")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(f.About, "private") || !strings.Contains(f.About, "• Systems") || !strings.Contains(f.About, "• Audio") {
		t.Fatalf("unexpected show notes: %q", f.About)
	}
	if len(f.Episodes) != 1 {
		t.Fatalf("expected 1 episode, got %d", len(f.Episodes))
	}
	epNotes := f.Episodes[0].About
	if !strings.Contains(epNotes, "Welcome back!\n\nChapters:\n00:00 Intro\n12:34 DSP Deep Dive") {
		t.Fatalf("episode paragraphs/line breaks lost: %q", epNotes)
	}
	if !strings.Contains(epNotes, "• Visit example.org/show") || strings.Contains(epNotes, "https://") || strings.Contains(epNotes, "utm_source") {
		t.Fatalf("episode bullets or link cleanup failed: %q", epNotes)
	}
}

func TestResumableStreamRecoversFromMidStreamDrop(t *testing.T) {
	c, err := New(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	payload := "0123456789abcdefghij"
	requests := 0
	c.client.Transport = roundTrip(func(req *http.Request) (*http.Response, error) {
		requests++
		hdr := http.Header{"Accept-Ranges": {"bytes"}}
		if rng := req.Header.Get("Range"); rng != "" {
			if rng != "bytes=10-" {
				t.Fatalf("unexpected Range header: %q", rng)
			}
			hdr.Set("Content-Range", fmt.Sprintf("bytes 10-%d/%d", len(payload)-1, len(payload)))
			return &http.Response{
				Request:       req,
				StatusCode:    http.StatusPartialContent,
				ContentLength: int64(len(payload) - 10),
				Header:        hdr,
				Body:          io.NopCloser(strings.NewReader(payload[10:])),
			}, nil
		}
		// Simulate a premature EOF halfway through the response body.
		return &http.Response{
			Request:       req,
			StatusCode:    http.StatusOK,
			ContentLength: int64(len(payload)),
			Header:        hdr,
			Body:          io.NopCloser(strings.NewReader(payload[:10])),
		}, nil
	})
	stream, err := c.stream(context.Background(), "https://shows.example/ep.mp3", 0)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Close()
	got, err := io.ReadAll(stream)
	if err != nil || string(got) != payload || requests != 2 {
		t.Fatalf("got=%q err=%v requests=%d", got, err, requests)
	}
}
