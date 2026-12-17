// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI Plex artist credits
// ## Date Created: 2026-12-16
// ## Description: Edit and match featured artists while preserving the primary artist and album artist.

package plex

import (
	"regexp"
	"strings"
)

var (
	featureMarker = regexp.MustCompile(`(?i)(?:^|\s+)[([]?(?:featuring|feat|ft)(?:\.\s*|\s+)`)
	creditJoiner  = regexp.MustCompile(`(?i)\s+(?:&|and|x)\s+|,\s+`)
)

// SplitArtistCredit recognizes explicit guest markers only. Names such as
// "Earth, Wind & Fire" and "Florence + The Machine" stay in the artist field.
func SplitArtistCredit(credit string) (artist, featured string) {
	credit = strings.TrimSpace(credit)
	loc := featureMarker.FindStringIndex(credit)
	if loc == nil {
		return credit, ""
	}
	main := strings.TrimSpace(credit[:loc[0]])
	marker := strings.TrimSpace(credit[loc[0]:loc[1]])
	guest := strings.TrimSpace(credit[loc[1]:])
	// Keep any edition following an inline credit in the song title.
	if strings.HasPrefix(marker, "(") || strings.HasPrefix(marker, "[") {
		end := ")"
		if marker[0] == '[' {
			end = "]"
		}
		if name, suffix, ok := strings.Cut(guest, end); ok {
			guest = name
			main = strings.TrimSpace(main + " " + strings.TrimSpace(suffix))
		}
	}
	return main, strings.TrimSpace(guest)
}

// ArtistCredit returns Plex's single track artist string. An explicitly
// supplied guest replaces a pasted inline credit instead of appending twice.
func ArtistCredit(artist, featured string) string {
	main, inline := SplitArtistCredit(artist)
	guest := strings.TrimSpace(featured)
	if guest == "" {
		guest = inline
	} else if prefix, name := SplitArtistCredit(guest); prefix == "" || (name != "" && strings.EqualFold(prefix, main)) {
		guest = name
	}
	if guest == "" {
		return main
	}
	return main + " feat. " + guest
}

// Catalogs can put guests in the track title, the track artist or individual
// artist credits. Match whole names, never a substring of another artist.
func guestMatch(q TrackLookup, title, artist string) bool {
	main, guests := SplitArtistCredit(artist)
	_, titleGuests := SplitArtistCredit(title)
	if normMeta(main) != normMeta(q.Artist) {
		// Some catalogs join co-performers with a comma or ampersand.
		found := false
		for _, sep := range creditJoiner.FindAllStringIndex(main, -1) {
			if normMeta(main[:sep[0]]) == normMeta(q.Artist) {
				guests += ", " + main[sep[1]:]
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	credited := make(map[string]bool)
	for _, name := range creditJoiner.Split(guests+", "+titleGuests, -1) {
		if n := strings.TrimPrefix(normMeta(name), "the "); n != "" {
			credited[n] = true
		}
	}
	for _, name := range creditJoiner.Split(q.FeaturedArtist, -1) {
		if !credited[strings.TrimPrefix(normMeta(name), "the ")] {
			return false
		}
	}
	return true
}
