// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI publisher metadata
// ## Date Created: 2026-12-12
// ## Description: Format directory and RSS details as bounded plain text.

package studio

import (
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"
)

func siteName(raw string) string {
	if !validURL(raw) {
		return ""
	}
	u, _ := url.Parse(raw)
	return u.Hostname()
}

func joinInfo(fields ...string) string {
	var out []string
	for _, f := range fields {
		if f != "" {
			out = append(out, f)
		}
	}
	return strings.Join(out, " · ")
}
func labels(values []string) string {
	seen := map[string]bool{"": true, "podcasts": true}
	var out []string
	for _, v := range values {
		v = strings.TrimSpace(v)
		key := strings.ToLower(v)
		if !seen[key] {
			seen[key] = true
			out = append(out, v)
			if len(out) == 24 {
				break
			}
		}
	}
	return strings.Join(out, ", ")
}
func displayDate(date time.Time) string {
	if date.IsZero() {
		return ""
	}
	return date.Format("2 Jan 2006")
}

// RSS descriptions often contain escaped or CDATA-wrapped markup.
// Never insert publisher markup into the application.
func plain(raw string, limit int) string {
	z := html.NewTokenizer(strings.NewReader(raw))
	var b strings.Builder
	for b.Len() < limit*4 {
		token := z.Next()
		if token == html.ErrorToken {
			break
		}
		switch token {
		case html.StartTagToken:
			tag, _ := z.TagName()
			switch string(tag) {
			case "style", "script":
				z.Next()
			case "p", "br", "div", "li":
				b.WriteByte(' ')
			}
		case html.TextToken:
			b.Write(z.Text())
		}
	}
	words := strings.Join(strings.Fields(b.String()), " ")
	r := []rune(words)
	if len(r) > limit {
		return string(r[:limit]) + "…"
	}
	return words
}

type feedImage struct {
	Href string `xml:"href,attr"`
	URL  string `xml:"url"`
}

func artwork(images []feedImage, base string) string {
	root, _ := url.Parse(base)
	for _, img := range images {
		for _, raw := range []string{img.Href, img.URL} {
			if raw = strings.TrimSpace(raw); raw == "" {
				continue
			}
			if u, err := root.Parse(raw); err == nil && validURL(u.String()) {
				return u.String()
			}
		}
	}
	return ""
}

// A refresh may omit iTunes fields or the logo that was in the directory.
func (f *feed) mergeListing(old record) {
	if f.Publisher == "" {
		f.Publisher = old.Publisher
	}
	if f.Genres == "" {
		f.Genres = old.Genres
	}
	if f.Rating == "" {
		f.Rating = old.Rating
	}
	if f.About == "" {
		f.About = old.About
	}
	if f.Site == "" {
		f.Site = old.Site
	}
	if f.Language == "" {
		f.Language = old.Language
	}
	if f.Published == "" {
		f.Published = old.Published
	}
	if f.Artwork == "" {
		f.Artwork = old.Artwork
	}
	for i := range f.Episodes {
		if f.Episodes[i].Artwork == "" {
			f.Episodes[i].Artwork = f.Artwork
		}
	}
}
