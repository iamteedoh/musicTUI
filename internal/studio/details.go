// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI publisher metadata
// ## Date Created: 2026-12-12
// ## Description: Format directory and RSS details as bounded plain text.

package studio

import (
	"net/url"
	"regexp"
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

var noteURL = regexp.MustCompile(`https?://[^\s<>()]+`)

// Shorten bare links inside show notes into readable host/path labels without
// exposing raw http(s) schemes or tracking query strings into the UI payload.
func cleanNoteLinks(line string) string {
	return noteURL.ReplaceAllStringFunc(line, func(raw string) string {
		trimmed := strings.TrimRight(raw, ".,;:!?)")
		suffix := raw[len(trimmed):]
		u, err := url.Parse(trimmed)
		if err != nil || u.Hostname() == "" {
			return raw
		}
		host := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
		path := strings.TrimSuffix(u.Path, "/")
		if len(path) > 36 {
			path = path[:36] + "…"
		}
		return host + path + suffix
	})
}

// formatNotes turns publisher HTML/RSS descriptions into clean, structured
// plain text preserving paragraphs (\n\n), single line breaks (\n), and bullet
// items (• ), while never inserting raw HTML or publisher URLs into the app.
func formatNotes(raw string, limit int) string {
	z := html.NewTokenizer(strings.NewReader(raw))
	var b strings.Builder
	skipDepth := 0
	for b.Len() < limit*4 {
		token := z.Next()
		if token == html.ErrorToken {
			break
		}
		switch token {
		case html.StartTagToken:
			tag, _ := z.TagName()
			name := string(tag)
			if name == "script" || name == "style" {
				skipDepth++
				continue
			}
			if skipDepth > 0 {
				continue
			}
			switch name {
			case "br":
				b.WriteByte('\n')
			case "li":
				b.WriteString("\n• ")
			case "p", "div", "section", "article", "blockquote", "h1", "h2", "h3", "h4", "h5", "h6", "hr", "ul", "ol", "tr":
				b.WriteString("\n\n")
			}
		case html.SelfClosingTagToken:
			if skipDepth > 0 {
				continue
			}
			tag, _ := z.TagName()
			switch string(tag) {
			case "br":
				b.WriteByte('\n')
			case "hr":
				b.WriteString("\n\n")
			}
		case html.EndTagToken:
			tag, _ := z.TagName()
			name := string(tag)
			if name == "script" || name == "style" {
				if skipDepth > 0 {
					skipDepth--
				}
				continue
			}
			if skipDepth > 0 {
				continue
			}
			switch name {
			case "li":
				b.WriteByte('\n')
			case "p", "div", "section", "article", "blockquote", "h1", "h2", "h3", "h4", "h5", "h6", "ul", "ol", "tr":
				b.WriteString("\n\n")
			}
		case html.TextToken:
			if skipDepth > 0 {
				continue
			}
			b.Write(z.Text())
		}
	}
	rawLines := strings.Split(strings.ReplaceAll(b.String(), "\r\n", "\n"), "\n")
	var out []string
	blank := false
	for _, line := range rawLines {
		line = strings.Join(strings.Fields(strings.ReplaceAll(line, "\u00a0", " ")), " ")
		if line == "" {
			if len(out) > 0 && !blank {
				out = append(out, "")
				blank = true
			}
			continue
		}
		line = cleanNoteLinks(line)
		// Normalize standalone bullet symbols followed by text.
		if line == "•" {
			continue
		}
		out = append(out, line)
		blank = false
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	text := strings.Join(out, "\n")
	r := []rune(text)
	if len(r) > limit {
		cut := limit
		for cut > limit-40 && cut > 0 && r[cut] != ' ' && r[cut] != '\n' {
			cut--
		}
		if cut <= limit-40 {
			cut = limit
		}
		return strings.TrimSpace(string(r[:cut])) + "…"
	}
	return text
}

// RSS descriptions often contain escaped or CDATA-wrapped markup.
// Never insert publisher markup into the application.
func plain(raw string, limit int) string {
	z := html.NewTokenizer(strings.NewReader(raw))
	var b strings.Builder
	skipDepth := 0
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
				skipDepth++
			case "p", "br", "div", "li":
				if skipDepth == 0 {
					b.WriteByte(' ')
				}
			}
		case html.EndTagToken:
			tag, _ := z.TagName()
			if (string(tag) == "style" || string(tag) == "script") && skipDepth > 0 {
				skipDepth--
			}
		case html.TextToken:
			if skipDepth == 0 {
				b.Write(z.Text())
			}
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
