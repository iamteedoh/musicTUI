package lyrics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

// LyricLine represents a single timestamped lyric line.
type LyricLine struct {
	TimeMs      int64
	Text        string
	Words       []Word
	NativeWords bool // true only when provider supplied explicit <mm:ss.xx> word timestamps
}

type Word struct {
	TimeMs int64 // relative to the line
	Start  int   // UTF-8 byte boundary
}

// Result holds fetched lyrics data.
type Result struct {
	Lines        []LyricLine // synced lyrics (timestamped)
	Plain        string      // plain text fallback
	Synced       bool        // true if Lines is populated
	instrumental bool        // a confirmed instrumental must not borrow another release's lyrics
}

// lrcResponse is the JSON response from lrclib.net.
type lrcResponse struct {
	TrackName    string  `json:"trackName"`
	ArtistName   string  `json:"artistName"`
	Duration     float64 `json:"duration"`
	Instrumental bool    `json:"instrumental"`
	SyncedLyrics string  `json:"syncedLyrics"`
	PlainLyrics  string  `json:"plainLyrics"`
}

var httpClient = &http.Client{Timeout: 10 * time.Second}

// Bounded in-memory cache for synced lyrics keyed by service URL + track metadata,
// so replaying, repeating or switching back to a track restores lyrics in 0 ms.
var (
	lyricCacheMu sync.RWMutex
	lyricCache   = map[string]*Result{}
)

func cacheKey(track, artist, album string, durationSec int) string {
	return fmt.Sprintf("%s\x00%s\x00%s\x00%s\x00%d", baseURL, strings.ToLower(track), strings.ToLower(artist), strings.ToLower(album), durationSec)
}

func getCached(key string) *Result {
	lyricCacheMu.RLock()
	r := lyricCache[key]
	lyricCacheMu.RUnlock()
	return r
}

func putCached(key string, r *Result) {
	if r == nil || !r.Synced {
		return
	}
	lyricCacheMu.Lock()
	if len(lyricCache) >= 128 {
		clear(lyricCache)
	}
	lyricCache[key] = r
	lyricCacheMu.Unlock()
}

// baseURL is a package var so tests can point Fetch at a local server.
var baseURL = "https://lrclib.net"

// retryBackoff is the pause before Fetch's single silent retry of a
// transient failure. Package var so tests can zero it.
var retryBackoff = 2 * time.Second

// ErrKind classifies a lyrics fetch failure for user-facing display.
type ErrKind int

const (
	// ErrNetwork: the request never completed (DNS, refused, timeout).
	ErrNetwork ErrKind = iota
	// ErrServiceBusy: lrclib answered 429 or a 5xx; usually transient.
	ErrServiceBusy
	// ErrBadResponse: unexpected status or an unparseable body.
	ErrBadResponse
)

// FetchError wraps a lyrics fetch failure with a classification the UI can
// map to a short plain-language message. The wrapped error keeps the raw
// detail (URL, query string, transport error) available for debugging while
// keeping it out of the panel (MUS-33).
type FetchError struct {
	Kind ErrKind
	Err  error
}

func (e *FetchError) Error() string { return e.Err.Error() }
func (e *FetchError) Unwrap() error { return e.Err }

// UserMessage maps a Fetch failure to a short message safe to render in the
// TUI: no URLs, no query strings, no raw Go error chains (MUS-33).
func UserMessage(err error) string {
	var fe *FetchError
	if errors.As(err, &fe) {
		switch fe.Kind {
		case ErrNetwork:
			return "Couldn't reach the lyrics service"
		case ErrServiceBusy:
			return "The lyrics service is busy, try again shortly"
		}
	}
	return "Couldn't load lyrics for this track"
}

// Fetch retrieves lyrics from lrclib.net for the given track. Transient
// failures (network, rate limit, server error) are retried once after a
// short backoff before being reported; most of them clear on their own.
func Fetch(trackName, artistName string, durationSec int) (*Result, error) {
	return fetchExact(context.Background(), trackName, artistName, "", durationSec)
}

var (
	videoLabel     = regexp.MustCompile(`(?i)\s*[\[(](?:official (?:music )?(?:audio|video|visualizer|lyric video)|audio|lyrics?|lyric video|visualizer|video oficial|audio oficial|hd|4k|hq)[\])]\s*$`)
	featSuffix     = regexp.MustCompile(`(?i)\s*(?:[\[(](?:feat\.?|ft\.?|featuring|with)\s+[^\]\)]+[\])]|(?:feat\.?|ft\.?)\s+.+)$`)
	remasterSuffix = regexp.MustCompile(`(?i)\s*[\[(](?:\d{4}\s+)?remaster(?:ed)?(?:\s+\d{4})?[\])]\s*$`)
	qualifierWords = []string{"live", "acoustic", "remix", "cover", "karaoke", "instrumental", "slowed", "sped up", "nightcore", "unplugged", "demo", "clean", "explicit"}
)

func stripPresentationLabels(title string) string {
	title = strings.TrimSpace(title)
	for {
		next := strings.TrimSpace(videoLabel.ReplaceAllString(title, ""))
		if next == title {
			return title
		}
		title = next
	}
}

func normalizeKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.NewReplacer("’", "'", "‘", "'", "“", "\"", "”", "\"", "–", "-", "\u2014", "-").Replace(s)
	return strings.Join(strings.Fields(s), " ")
}

func coreTitle(s string) string {
	s = stripPresentationLabels(s)
	s = strings.TrimSpace(remasterSuffix.ReplaceAllString(s, ""))
	s = strings.TrimSpace(featSuffix.ReplaceAllString(s, ""))
	return normalizeKey(s)
}

func primaryArtist(s string) string {
	s = normalizeKey(strings.TrimSuffix(strings.TrimSpace(s), " - Topic"))
	for _, sep := range []string{", ", " & ", " feat. ", " ft. ", " featuring ", " x "} {
		if head, _, ok := strings.Cut(s, sep); ok && head != "" {
			return strings.TrimSpace(head)
		}
	}
	return s
}

func sameQualifiers(a, b string) bool {
	la, lb := normalizeKey(a), normalizeKey(b)
	for _, q := range qualifierWords {
		if strings.Contains(la, q) != strings.Contains(lb, q) {
			return false
		}
	}
	return true
}

// Public stream titles often contain a channel prefix or presentation label.
// Keep recording qualifiers such as "live", "cover" and "remix" intact.
func FetchStream(ctx context.Context, title, artist, album string, seconds int) (*Result, error) {
	title = stripPresentationLabels(title)
	artist = strings.TrimSpace(strings.TrimSuffix(artist, " - Topic"))
	for _, sep := range []string{" - ", " – ", " \u2014 "} {
		if prefix, song, ok := strings.Cut(title, sep); ok && strings.EqualFold(strings.TrimSpace(prefix), artist) {
			title = strings.TrimSpace(song)
			break
		}
	}
	if title == "" || artist == "" {
		return &Result{}, nil
	}
	return fetchAlbum(ctx, title, artist, album, seconds)
}

// An album lookup can return plain text even when the same recording on
// another release has timestamps. Never use the first search hit blindly.
func FetchAlbum(trackName, artistName, album string, durationSec int) (*Result, error) {
	return fetchAlbum(context.Background(), trackName, artistName, album, durationSec)
}

func fetchAlbum(ctx context.Context, trackName, artistName, album string, durationSec int) (*Result, error) {
	key := cacheKey(trackName, artistName, album, durationSec)
	if cached := getCached(key); cached != nil {
		return cached, nil
	}
	exact, err := fetchExact(ctx, trackName, artistName, album, durationSec)
	if err != nil {
		return exact, err
	}
	if exact.Synced {
		putCached(key, exact)
		return exact, nil
	}
	if exact.instrumental || durationSec <= 0 || trackName == "" || artistName == "" {
		return exact, nil
	}
	params := url.Values{"track_name": {trackName}, "artist_name": {artistName}}
	var matches []lrcResponse
	if err := requestLyrics(ctx, "search", params, &matches); err != nil {
		return exact, nil // optional search must never discard a usable result
	}
	wantCore := coreTitle(trackName)
	wantArtist := primaryArtist(artistName)
	pick := func(candidates []lrcResponse, strict bool, maxDelta float64) *Result {
		var best *Result
		distance := math.Inf(1)
		for _, match := range candidates {
			delta := math.Abs(match.Duration - float64(durationSec))
			if delta > maxDelta || delta >= distance || match.SyncedLyrics == "" || match.Instrumental {
				continue
			}
			if strict {
				if !strings.EqualFold(match.TrackName, trackName) || !strings.EqualFold(match.ArtistName, artistName) {
					continue
				}
			} else {
				if !sameQualifiers(trackName, match.TrackName) ||
					coreTitle(match.TrackName) != wantCore ||
					primaryArtist(match.ArtistName) != wantArtist {
					continue
				}
			}
			if candidate := match.result(); candidate.Synced {
				best, distance = candidate, delta
			}
		}
		return best
	}
	if best := pick(matches, true, 2); best != nil {
		putCached(key, best)
		return best, nil
	}
	if best := pick(matches, false, 4); best != nil {
		putCached(key, best)
		return best, nil
	}
	// If decorated names (e.g. "(feat. ...)" or "Artist A, Artist B") returned no
	// eligible hits, run a second search with normalized core title and primary artist.
	if wantCore != normalizeKey(trackName) || wantArtist != normalizeKey(artistName) {
		var fallback []lrcResponse
		if err := requestLyrics(ctx, "search", url.Values{"track_name": {wantCore}, "artist_name": {wantArtist}}, &fallback); err == nil {
			if best := pick(fallback, false, 4); best != nil {
				putCached(key, best)
				return best, nil
			}
		}
	}
	return exact, nil
}

func fetchExact(ctx context.Context, trackName, artistName, album string, durationSec int) (*Result, error) {
	result, err := fetchOnce(ctx, trackName, artistName, album, durationSec)
	if isTransient(err) {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(retryBackoff):
		}
		result, err = fetchOnce(ctx, trackName, artistName, album, durationSec)
	}
	return result, err
}

func isTransient(err error) bool {
	var fe *FetchError
	return errors.As(err, &fe) && (fe.Kind == ErrNetwork || fe.Kind == ErrServiceBusy)
}

func fetchOnce(ctx context.Context, trackName, artistName, album string, durationSec int) (*Result, error) {
	params := url.Values{
		"track_name":  {trackName},
		"artist_name": {artistName},
	}
	if album != "" {
		params.Set("album_name", album)
	}
	if durationSec > 0 {
		params.Set("duration", strconv.Itoa(durationSec))
	}

	var data lrcResponse
	if err := requestLyrics(ctx, "get", params, &data); err != nil {
		return nil, err
	}
	return data.result(), nil
}

func requestLyrics(ctx context.Context, endpoint string, params url.Values, target any) error {
	reqURL := baseURL + "/api/" + endpoint + "?" + params.Encode()
	req, err := http.NewRequestWithContext(ctx, "GET", reqURL, nil)
	if err != nil {
		return &FetchError{Kind: ErrBadResponse, Err: err}
	}
	req.Header.Set("User-Agent", "musicTUI/1.0 (https://github.com/iamteedoh/musicTUI)")

	resp, err := httpClient.Do(req)
	if err != nil {
		return &FetchError{Kind: ErrNetwork, Err: fmt.Errorf("lrclib request failed: %w", err)}
	}
	defer resp.Body.Close()

	if resp.StatusCode == 404 {
		return nil // leave target empty
	}
	if resp.StatusCode != 200 {
		kind := ErrBadResponse
		if resp.StatusCode == 429 || resp.StatusCode >= 500 {
			kind = ErrServiceBusy
		}
		return &FetchError{Kind: kind, Err: fmt.Errorf("lrclib returned status %d", resp.StatusCode)}
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(target); err != nil {
		return &FetchError{Kind: ErrBadResponse, Err: fmt.Errorf("lrclib parse error: %w", err)}
	}
	return nil
}

func (data lrcResponse) result() *Result {
	result := &Result{Plain: safeText(data.PlainLyrics), instrumental: data.Instrumental}

	if data.SyncedLyrics != "" {
		result.Lines = parseLRC(safeText(data.SyncedLyrics))
		result.Synced = len(result.Lines) > 0
	}

	return result
}

// Parse accepts ordinary text, line-synced LRC and enhanced LRC with
// explicit word timestamps. Untimed words never receive invented timings.
func Parse(raw string) *Result {
	raw = safeText(raw)
	lines := parseLRC(raw)
	if len(lines) == 0 {
		return &Result{Plain: raw}
	}
	return &Result{Lines: lines, Synced: true}
}

func safeText(s string) string {
	return strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.TrimPrefix(s, "\ufeff"))
}

func timestamp(tag string) (int64, bool) {
	m, rest, ok := strings.Cut(tag, ":")
	if !ok {
		return 0, false
	}
	s, frac, _ := strings.Cut(rest, ".")
	min, e1 := strconv.ParseUint(m, 10, 24)
	sec, e2 := strconv.ParseUint(s, 10, 8)
	ms, e3 := strconv.ParseUint((frac + "000")[:3], 10, 16)
	return int64(min*60000 + sec*1000 + ms), e1 == nil && e2 == nil && e3 == nil && sec < 60
}

func parseLRC(lrc string) []LyricLine {
	var lines []LyricLine
	var offset int64
	for _, raw := range strings.Split(lrc, "\n") {
		raw = strings.TrimSpace(raw)
		var times []int64
		for strings.HasPrefix(raw, "[") {
			tag, rest, ok := strings.Cut(raw[1:], "]")
			if !ok {
				break
			}
			if strings.HasPrefix(strings.ToLower(tag), "offset:") {
				if v, err := strconv.ParseInt(strings.TrimSpace(tag[7:]), 10, 32); err == nil {
					offset = v
				}
				break
			}
			t, ok := timestamp(tag)
			if !ok {
				break
			}
			times = append(times, t)
			raw = strings.TrimSpace(rest)
		}
		if len(times) == 0 {
			continue
		}
		var text strings.Builder
		var words []Word
		for len(raw) > 0 {
			prefix, after, found := strings.Cut(raw, "<")
			text.WriteString(prefix)
			if !found {
				break
			}
			tag, rest, end := strings.Cut(after, ">")
			if t, ok := timestamp(tag); end && ok {
				words = append(words, Word{TimeMs: t - times[0], Start: text.Len()})
				raw = rest
			} else {
				text.WriteByte('<')
				raw = after
			}
		}
		for _, t := range times {
			lines = append(lines, LyricLine{TimeMs: t, Text: text.String(), Words: words, NativeWords: len(words) > 0})
		}
	}
	for i := range lines {
		lines[i].TimeMs -= offset
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].TimeMs < lines[j].TimeMs })
	return lines
}
