// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI Plex track metadata enrichment
// ## Date Created: 2026-12-15
// ## Description: Automatically look up missing album, release year, and track number from public catalogs (iTunes Search with MusicBrainz fallback).

package plex

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
)

func foldAccent(r rune) rune {
	switch r {
	case 'á', 'à', 'â', 'ä', 'ã', 'å', 'ā':
		return 'a'
	case 'é', 'è', 'ê', 'ë', 'ē':
		return 'e'
	case 'í', 'ì', 'î', 'ï', 'ī':
		return 'i'
	case 'ó', 'ò', 'ô', 'ö', 'õ', 'ø', 'ō':
		return 'o'
	case 'ú', 'ù', 'û', 'ü', 'ū':
		return 'u'
	case 'ñ':
		return 'n'
	case 'ç':
		return 'c'
	case 'ý', 'ÿ':
		return 'y'
	case 'ž':
		return 'z'
	case 'š':
		return 's'
	case 'č':
		return 'c'
	}
	return r
}

// TrackLookup describes the user-supplied track identity used to find missing
// album, release year, and track number metadata.
type TrackLookup struct {
	Title          string
	Artist         string
	FeaturedArtist string
	Album          string // optional non-generic album hint
	DurationMS     int64  // optional duration in milliseconds for disambiguation
}

// EnrichedMetadata holds additional fields discovered from public music catalogs.
type EnrichedMetadata struct {
	Album          string
	Year           int
	ReleaseDate    string // YYYY-MM-DD when available
	TrackNumber    int
	Genre          string
	Source         string
	ReleaseID      string // MusicBrainz identifiers for this particular match
	ReleaseGroupID string
}

var (
	enrichHTTP        = &http.Client{Timeout: 8 * time.Second}
	itunesSearchBase  = "https://itunes.apple.com/search"
	musicBrainzBase   = "https://musicbrainz.org/ws/2/recording/"
	musicBrainzGroups = "https://musicbrainz.org/ws/2/release-group/"
	enrichUserAgent   = "musicTUI/1.0 (https://github.com/iamteedoh/musicTUI)"
)

// IsGenericAlbum reports whether an album label is empty or a common placeholder
// that should be replaced when automatic enrichment finds a confident match.
func IsGenericAlbum(name string) bool {
	s := strings.ToLower(strings.TrimSpace(clean(name)))
	s = strings.Trim(s, "[]() ")
	switch s {
	case "", "unknown", "unknown album", "untitled", "untitled album",
		"misc", "miscellaneous", "various", "various artists",
		"singles", "single", "downloads", "download", "music", "my music",
		"mp3", "mp3s", "audio", "tracks", "new folder", "unsorted",
		"no album", "none", "n/a":
		return true
	}
	return false
}

// IsGenericArtist reports whether an artist label is empty or a placeholder.
func IsGenericArtist(name string) bool {
	s := strings.ToLower(strings.TrimSpace(clean(name)))
	s = strings.Trim(s, "[]() ")
	switch s {
	case "", "unknown", "unknown artist", "various", "various artists", "artist", "none", "n/a":
		return true
	}
	return false
}

// EnrichTrack queries public music catalogs (iTunes Search first, MusicBrainz
// fallback) using Title and Artist and returns the highest-scoring confident
// match. Never returns an error for missing matches; returns (zero, false).
func EnrichTrack(ctx context.Context, q TrackLookup) (EnrichedMetadata, bool) {
	q.Title = strings.TrimSpace(clean(q.Title))
	q.Artist, q.FeaturedArtist = SplitArtistCredit(ArtistCredit(clean(q.Artist), clean(q.FeaturedArtist)))
	if title, guest := SplitArtistCredit(q.Title); title != "" && guest != "" {
		q.Title = title
		if q.FeaturedArtist == "" {
			q.FeaturedArtist = guest
		}
	}
	q.Album = strings.TrimSpace(clean(q.Album))
	if ctx.Err() != nil || q.Title == "" || IsGenericArtist(q.Artist) {
		return EnrichedMetadata{}, false
	}
	if meta, ok := lookupITunes(ctx, q); ok {
		return meta, true
	}
	if meta, ok := lookupMusicBrainz(ctx, q); ok {
		return meta, true
	}
	return EnrichedMetadata{}, false
}

func stripParens(s string) string {
	var b strings.Builder
	depth := 0
	for _, r := range s {
		switch r {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		default:
			if depth == 0 {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

func normMeta(s string) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToLower(clean(s)) {
		r = foldAccent(r)
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteRune(r)
			space = false
		} else {
			space = true
		}
	}
	return strings.TrimSpace(b.String())
}

func primaryArtist(s string) string {
	low := strings.ToLower(s)
	for _, sep := range []string{" feat.", " feat ", " ft.", " ft ", " featuring ", " & ", ", ", " x "} {
		if i := strings.Index(low, sep); i > 0 {
			s = s[:i]
			low = low[:i]
		}
	}
	return normMeta(s)
}

func stripTitleSuffix(s string) string {
	s = strings.TrimSpace(stripParens(s))
	low := strings.ToLower(s)
	// Strip trailing edition / remaster / featured suffixes separated by " - " or " / ".
	for _, sep := range []string{" - ", " – ", " — ", " / "} {
		if i := strings.Index(low, sep); i > 0 {
			tail := strings.TrimSpace(low[i+len(sep):])
			for _, kw := range []string{
				"remaster", "mono", "stereo", "single", "radio", "edit", "version",
				"mix", "remix", "live", "acoustic", "demo", "bonus", "deluxe",
				"explicit", "clean", "album", "original", "anniversary", "feat", "ft.",
			} {
				if strings.Contains(tail, kw) {
					s = strings.TrimSpace(s[:i])
					low = strings.ToLower(s)
					break
				}
			}
		}
	}
	for _, sep := range []string{" feat.", " feat ", " ft.", " ft ", " featuring "} {
		if i := strings.Index(low, sep); i > 0 {
			s = strings.TrimSpace(s[:i])
			low = strings.ToLower(s)
		}
	}
	return s
}

func matchTitleScore(want, got string) int {
	wFull, gFull := normMeta(want), normMeta(got)
	if wFull == "" || gFull == "" {
		return -1
	}
	if wFull == gFull {
		return 50
	}
	wCore, gCore := normMeta(stripTitleSuffix(want)), normMeta(stripTitleSuffix(got))
	if wCore != "" && wCore == gCore {
		return 42
	}
	return -1
}

func matchTextScore(want, got string, minSubLen int) int {
	wFull, gFull := normMeta(want), normMeta(got)
	if wFull == "" || gFull == "" {
		return -1
	}
	if wFull == gFull {
		return 50
	}
	wCore, gCore := normMeta(stripParens(want)), normMeta(stripParens(got))
	if wCore != "" && wCore == gCore {
		return 42
	}
	if len(wCore) >= minSubLen && len(gCore) >= minSubLen {
		if strings.Contains(gCore, wCore) || strings.Contains(wCore, gCore) {
			return 28
		}
	}
	return -1
}

func scoreCandidate(q TrackLookup, candTitle, candArtist, candAlbum string, candYear int, candDurationMS int64) int {
	if q.FeaturedArtist != "" {
		if !guestMatch(q, candTitle, candArtist) {
			return -1
		}
		candTitle, _ = SplitArtistCredit(candTitle)
		candArtist = q.Artist // primary and guest have both been verified
		// Parenthetical text is normally ignored for title matching. A live
		// performance can have the very same guests and length as the studio cut.
		want, got := " "+normMeta(q.Title)+" ", " "+normMeta(candTitle)+" "
		for _, kind := range []string{" live ", " instrumental ", " karaoke ", " acoustic "} {
			if strings.Contains(got, kind) != strings.Contains(want, kind) {
				return -1
			}
		}
	}
	tScore := matchTitleScore(q.Title, candTitle)
	if tScore < 0 {
		return -1
	}
	aScore := matchTextScore(q.Artist, candArtist, 3)
	if aScore < 0 {
		aScore = matchTextScore(primaryArtist(q.Artist), primaryArtist(candArtist), 3)
	}
	if aScore < 0 {
		return -1
	}
	score := tScore + aScore
	if q.DurationMS > 0 && candDurationMS > 0 {
		diff := q.DurationMS - candDurationMS
		if diff < 0 {
			diff = -diff
		}
		switch {
		case diff <= 5000:
			score += 15
		case diff <= 20000:
			score += 10
		case diff > 45000:
			score -= 10
		}
	}
	if candAlbum != "" && !IsGenericAlbum(candAlbum) {
		score += 5
		if q.Album != "" && !IsGenericAlbum(q.Album) && matchTextScore(q.Album, candAlbum, 4) > 0 {
			score += 15
		}
	}
	if candYear >= 1000 && candYear <= 9999 {
		score += 5
	}
	return score
}

func isCompilationAlbum(album string) bool {
	s := " " + normMeta(album) + " "
	for _, kw := range []string{
		" greatest ", " best of ", " the singles ", " singles ", " hits ",
		" anthology ", " essential ", " collection ", " now that ", " ultimate ",
		" classics ", " decade ", " soundtrack ", " karaoke ", " tribute ",
		" compilation ", " 80s ", " 80 s ", " 90s ", " 90 s ", " 70s ", " 70 s ",
		" 2000s ", " top 100 ", " top 40 ", " various artists ",
	} {
		if strings.Contains(s, kw) {
			return true
		}
	}
	return false
}

func isSpecialEditionAlbum(album string) bool {
	s := " " + normMeta(album) + " "
	for _, kw := range []string{" deluxe ", " collector ", " collectors ", " expanded ", " anniversary ", " super deluxe "} {
		if strings.Contains(s, kw) {
			return true
		}
	}
	return false
}

func parseReleaseDate(raw string) (string, int) {
	raw = strings.TrimSpace(raw)
	y := parseYearPrefix(raw)
	if y == 0 {
		return "", 0
	}
	if len(raw) >= 10 && raw[4] == '-' && raw[7] == '-' {
		if _, err := time.Parse("2006-01-02", raw[:10]); err == nil {
			return raw[:10], y
		}
	}
	if len(raw) >= 7 && raw[4] == '-' {
		if _, err := time.Parse("2006-01", raw[:7]); err == nil {
			return raw[:7] + "-01", y
		}
	}
	return fmt.Sprintf("%04d-01-01", y), y
}

func parseYearPrefix(raw string) int {
	raw = strings.TrimSpace(raw)
	if len(raw) < 4 {
		return 0
	}
	y, err := strconv.Atoi(raw[:4])
	if err != nil || y < 1000 || y > 9999 {
		return 0
	}
	return y
}

func lookupITunes(ctx context.Context, q TrackLookup) (EnrichedMetadata, bool) {
	params := url.Values{
		"term":   {strings.TrimSpace(q.Artist + " " + q.Title + " " + q.FeaturedArtist)},
		"media":  {"music"},
		"entity": {"song"},
		"limit":  {"10"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, itunesSearchBase+"?"+params.Encode(), nil)
	if err != nil {
		return EnrichedMetadata{}, false
	}
	req.Header.Set("User-Agent", enrichUserAgent)
	resp, err := enrichHTTP.Do(req)
	if err != nil {
		return EnrichedMetadata{}, false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return EnrichedMetadata{}, false
	}
	var payload struct {
		Results []struct {
			TrackName            string `json:"trackName"`
			ArtistName           string `json:"artistName"`
			CollectionName       string `json:"collectionName"`
			CollectionArtistName string `json:"collectionArtistName"`
			ReleaseDate          string `json:"releaseDate"`
			TrackNumber          int    `json:"trackNumber"`
			TrackTimeMillis      int64  `json:"trackTimeMillis"`
			PrimaryGenreName     string `json:"primaryGenreName"`
		} `json:"results"`
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload) != nil {
		return EnrichedMetadata{}, false
	}

	bestScore := 69 // require >= 70
	var best EnrichedMetadata
	for _, r := range payload.Results {
		album := strings.TrimSpace(clean(r.CollectionName))
		relDate, year := parseReleaseDate(r.ReleaseDate)
		score := scoreCandidate(q, r.TrackName, r.ArtistName, album, year, r.TrackTimeMillis)
		if score < 0 {
			continue
		}
		userMatchedAlbum := q.Album != "" && !IsGenericAlbum(q.Album) && matchTextScore(q.Album, album, 4) > 0
		if !userMatchedAlbum {
			colArtist := strings.TrimSpace(clean(r.CollectionArtistName))
			if colArtist != "" && (IsGenericArtist(colArtist) || matchTextScore(primaryArtist(q.Artist), primaryArtist(colArtist), 3) < 0) {
				score -= 25
			}
			if isCompilationAlbum(album) {
				score -= 18
			}
			if isSpecialEditionAlbum(album) {
				score -= 2
			}
		}
		if score > bestScore && (album != "" || year > 0 || r.TrackNumber > 0) {
			bestScore = score
			best = EnrichedMetadata{
				Album:       album,
				Year:        year,
				ReleaseDate: relDate,
				TrackNumber: max(0, r.TrackNumber),
				Genre:       strings.TrimSpace(clean(r.PrimaryGenreName)),
				Source:      "iTunes",
			}
		}
	}
	return best, bestScore >= 70
}

func escapeMB(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	return strings.ReplaceAll(s, `"`, `\"`)
}

// Recording and cover searches share the MusicBrainz one-request-per-second
// limit. A superseded edit must be able to stop while waiting its turn.
var mbRequests struct {
	sync.Mutex
	next time.Time
}

func waitForMusicBrainz(ctx context.Context) bool {
	for {
		if ctx.Err() != nil {
			return false
		}
		mbRequests.Lock()
		wait := time.Until(mbRequests.next)
		if wait <= 0 {
			mbRequests.next = time.Now().Add(time.Second)
		}
		mbRequests.Unlock()
		if wait <= 0 {
			return true
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(wait):
		}
	}
}

func searchMusicBrainz(ctx context.Context, endpoint, query string, result any) bool {
	params := url.Values{
		"query": {query},
		"fmt":   {"json"},
		"limit": {"10"},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+params.Encode(), nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", enrichUserAgent)
	req.Header.Set("Accept", "application/json")
	for attempt := 0; attempt < 3 && waitForMusicBrainz(ctx); attempt++ {
		resp, err := enrichHTTP.Do(req)
		if err != nil {
			return false
		}
		if resp.StatusCode == http.StatusOK {
			defer resp.Body.Close()
			return json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(result) == nil
		}
		resp.Body.Close()
		// Busy search servers issue brief Retry-After responses. Only retry
		// these read-only requests, within this edit's original deadline.
		if resp.StatusCode != http.StatusServiceUnavailable && resp.StatusCode != http.StatusTooManyRequests {
			return false
		}
		delay, err := strconv.Atoi(resp.Header.Get("Retry-After"))
		if err != nil || delay < 1 || delay > 5 {
			return false
		}
		until := time.Now().Add(time.Duration(delay) * time.Second)
		mbRequests.Lock()
		if until.After(mbRequests.next) {
			mbRequests.next = until
		}
		mbRequests.Unlock()
	}
	return false
}

type artistCredit struct {
	Name string `json:"name"`
}

func lookupMusicBrainz(ctx context.Context, q TrackLookup) (EnrichedMetadata, bool) {
	query := fmt.Sprintf(`recording:"%s" AND artist:"%s"`, escapeMB(q.Title), escapeMB(q.Artist))
	if q.FeaturedArtist != "" {
		guest := escapeMB(creditJoiner.Split(q.FeaturedArtist, 2)[0])
		query += fmt.Sprintf(` AND (artist:"%s" OR recording:"%s")`, guest, guest)
	}
	var payload struct {
		Recordings []struct {
			Title        string         `json:"title"`
			Length       int64          `json:"length"`
			ArtistCredit []artistCredit `json:"artist-credit"`
			Releases     []struct {
				ID           string `json:"id"`
				Title        string `json:"title"`
				Date         string `json:"date"`
				Status       string `json:"status"`
				ReleaseGroup struct {
					ID             string   `json:"id"`
					PrimaryType    string   `json:"primary-type"`
					SecondaryTypes []string `json:"secondary-types"`
				} `json:"release-group"`
				Media []struct {
					TrackOffset int `json:"track-offset"`
					Track       []struct {
						Number string `json:"number"`
					} `json:"track"`
				} `json:"media"`
			} `json:"releases"`
		} `json:"recordings"`
	}
	if !searchMusicBrainz(ctx, musicBrainzBase, query, &payload) {
		return EnrichedMetadata{}, false
	}

	bestScore := 69
	var best EnrichedMetadata
	for _, rec := range payload.Recordings {
		artist := ""
		if len(rec.ArtistCredit) > 0 {
			artist = rec.ArtistCredit[0].Name
			for _, credit := range rec.ArtistCredit[1:] {
				artist += ", " + credit.Name
			}
		}
		for _, rel := range rec.Releases {
			if strings.EqualFold(rel.Status, "Bootleg") {
				continue
			}
			album := strings.TrimSpace(clean(rel.Title))
			relDate, year := parseReleaseDate(rel.Date)
			trackNum := 0
			if len(rel.Media) > 0 {
				if len(rel.Media[0].Track) > 0 {
					if n, err := strconv.Atoi(strings.TrimSpace(rel.Media[0].Track[0].Number)); err == nil && n > 0 {
						trackNum = n
					}
				}
				if trackNum == 0 && rel.Media[0].TrackOffset >= 0 && len(rel.Media[0].Track) > 0 {
					trackNum = rel.Media[0].TrackOffset + 1
				}
			}
			score := scoreCandidate(q, rec.Title, artist, album, year, rec.Length)
			if score < 0 {
				continue
			}
			if strings.EqualFold(rel.Status, "Official") {
				score += 4
			}
			if strings.EqualFold(rel.ReleaseGroup.PrimaryType, "Album") {
				score += 4
			}
			userMatchedAlbum := q.Album != "" && !IsGenericAlbum(q.Album) && matchTextScore(q.Album, album, 4) > 0
			if !userMatchedAlbum {
				isSecComp := false
				for _, st := range rel.ReleaseGroup.SecondaryTypes {
					if strings.EqualFold(st, "Compilation") || strings.EqualFold(st, "Live") || strings.EqualFold(st, "Soundtrack") || strings.EqualFold(st, "Remix") {
						isSecComp = true
						break
					}
				}
				if isSecComp || isCompilationAlbum(album) {
					score -= 18
				}
			}
			// A release can appear on much later compilations or reissues.
			// Break equal scores with the earlier dated release.
			earlier := score == bestScore && best.Year > 0 && year > 0 && year < best.Year
			if (score > bestScore || earlier) && (album != "" || year > 0 || trackNum > 0) {
				bestScore = score
				best = EnrichedMetadata{
					Album:          album,
					Year:           year,
					ReleaseDate:    relDate,
					TrackNumber:    trackNum,
					Source:         "MusicBrainz",
					ReleaseID:      rel.ID,
					ReleaseGroupID: rel.ReleaseGroup.ID,
				}
			}
		}
	}
	return best, bestScore >= 70
}
