// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI public YouTube fallback resolver
// ## Date Created: 2026-12-13
// ## Description: Find publicly playable YouTube equivalents when a playlist references a Music Premium-only or unavailable video ID.

package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode"
)

// isRestrictedYouTubeError reports whether yt-dlp stderr indicates that the
// specific video ID is permanently restricted/unavailable without sign-in
// (e.g. Music Premium-only Art Tracks inside YouTube Music playlists).
func isRestrictedYouTubeError(stderr string) bool {
	low := strings.ToLower(stderr)
	for _, marker := range []string{
		"music premium",
		"members-only",
		"members only",
		"join this channel",
		"video unavailable",
		"private video",
		"not available in your country",
		"has not made this video available",
		"sign in to confirm your age",
		"account associated with this video has been terminated",
		"copyright claim",
	} {
		if strings.Contains(low, marker) {
			return true
		}
	}
	return false
}

func youtubeVideoID(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return ""
	}
	if v := u.Query().Get("v"); videoKey.MatchString(v) {
		return v
	}
	seg := strings.Trim(u.Path, "/")
	if videoKey.MatchString(seg) {
		return seg
	}
	return ""
}

func normalizeTokens(s string) []string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteByte(' ')
		}
	}
	fields := strings.Fields(b.String())
	stop := map[string]bool{
		"the": true, "a": true, "an": true, "and": true, "or": true, "of": true,
		"feat": true, "ft": true, "official": true, "audio": true, "video": true,
		"music": true, "hd": true, "hq": true, "topic": true, "ost": true,
	}
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		if len(f) <= 1 || stop[f] {
			continue
		}
		out = append(out, f)
	}
	if len(out) == 0 {
		return fields
	}
	return out
}

// unwantedVariants are common modified re-uploads we should avoid unless the
// original playlist track title explicitly requests them.
var unwantedVariants = []string{
	"slowed", "reverb", "nightcore", "sped up", "speed up", "8d",
	"karaoke", "instrumental", "vocal version", "acapella", "a cappella",
	"1 hour", "10 hour", "full album", "full ost", "all soundtracks",
	"piano cover", "guitar cover", "cover", "live", "remix", "mashup",
}

type scoredCandidate struct {
	url   string
	score float64
}

// rankYouTubeFallbacks scores flat-playlist yt-dlp JSON lines against the
// original track's title, artist, and duration, returning up to 2 best public
// watch URLs (excluding the original failed video ID).
func rankYouTubeFallbacks(orig record, rawJSON []byte) []string {
	origID := youtubeVideoID(orig.URL)
	origTitleLow := strings.ToLower(orig.Title)
	titleTokens := normalizeTokens(orig.Title)
	if len(titleTokens) == 0 {
		return nil
	}
	artistTokens := normalizeTokens(orig.Detail)
	origSec := float64(orig.MS) / 1000.0

	var cands []scoredCandidate
	seen := map[string]bool{origID: true}

	for _, line := range bytes.Split(rawJSON, []byte("\n")) {
		line = bytes.TrimSpace(line)
		if len(line) == 0 {
			continue
		}
		var e sourceEntry
		if json.Unmarshal(line, &e) != nil || e.Title == "" || !videoKey.MatchString(e.ID) || seen[e.ID] {
			continue
		}
		if e.Status == "is_live" || e.Status == "is_upcoming" || e.Status == "post_live" {
			continue
		}
		if e.Availability != "" && e.Availability != "public" && e.Availability != "unlisted" {
			continue
		}
		seen[e.ID] = true

		// Reject obviously wrong durations (compilations, 1-hour loops, tiny clips)
		if origSec > 0 && e.Duration > 0 {
			maxDiff := math.Max(20.0, origSec*0.22)
			if math.Abs(e.Duration-origSec) > maxDiff {
				continue
			}
		} else if e.Duration > 900 && origSec <= 0 {
			continue
		}

		candTitleLow := strings.ToLower(e.Title)
		candCombined := candTitleLow + " " + strings.ToLower(e.Artist+" "+e.Channel+" "+e.Uploader)
		candTokens := map[string]bool{}
		for _, tok := range normalizeTokens(candTitleLow) {
			candTokens[tok] = true
		}
		matchedTitle := 0
		for _, tok := range titleTokens {
			if candTokens[tok] || strings.Contains(candTitleLow, tok) {
				matchedTitle++
			}
		}
		titleRatio := float64(matchedTitle) / float64(len(titleTokens))
		if titleRatio < 0.65 {
			continue
		}

		score := titleRatio * 50.0
		if strings.Contains(candTitleLow, origTitleLow) {
			score += 15.0
		}

		// Artist match bonus
		if len(artistTokens) > 0 {
			matchedArtist := 0
			for _, tok := range artistTokens {
				if strings.Contains(candCombined, tok) {
					matchedArtist++
				}
			}
			score += 20.0 * (float64(matchedArtist) / float64(len(artistTokens)))
		}

		// Closest duration bonus (up to +25 pts)
		if origSec > 0 && e.Duration > 0 {
			diff := math.Abs(e.Duration - origSec)
			score += math.Max(0, 25.0-diff*1.2)
		}

		// Penalize unwanted remix/variant uploads unless requested in original title
		for _, variant := range unwantedVariants {
			if strings.Contains(candTitleLow, variant) && !strings.Contains(origTitleLow, variant) {
				score -= 30.0
			}
		}

		if score >= 35.0 {
			cands = append(cands, scoredCandidate{
				url:   "https://www.youtube.com/watch?v=" + e.ID,
				score: score,
			})
		}
	}

	sort.Slice(cands, func(i, j int) bool { return cands[i].score > cands[j].score })
	n := min(2, len(cands))
	out := make([]string, n)
	for i := range n {
		out[i] = cands[i].url
	}
	return out
}

func (c *Catalog) cachedFallback(trackID string) string {
	if trackID == "" {
		return ""
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.fallbacks[trackID]
}

func (c *Catalog) setFallback(trackID, rawURL string) {
	if trackID == "" || rawURL == "" {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.fallbacks == nil {
		c.fallbacks = map[string]string{}
	}
	if len(c.fallbacks) >= 512 {
		clear(c.fallbacks)
	}
	c.fallbacks[trackID] = rawURL
}

func (c *Catalog) findPublicYouTubeFallbacks(ctx context.Context, orig record) []string {
	query := strings.TrimSpace(orig.Title)
	if artist := strings.TrimSpace(orig.Detail); artist != "" && !strings.Contains(strings.ToLower(query), strings.ToLower(artist)) {
		query = artist + " " + query
	}
	if query == "" {
		return nil
	}
	searchCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := sourceCommand(searchCtx, "ytsearch8:"+query, "--flat-playlist", "--dump-json")
	var out limitedOutput
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil && len(out.buf.Bytes()) == 0 {
		return nil
	}
	return rankYouTubeFallbacks(orig, out.buf.Bytes())
}
