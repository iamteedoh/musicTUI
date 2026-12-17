// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI Plex enrichment tests
// ## Date Created: 2026-12-15
// ## Description: Verify automatic web metadata lookup via iTunes Search and MusicBrainz fallback.

package plex

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestPlexArtistCredits(t *testing.T) {
	for _, credit := range []string{"Texas feat. Method Man", "Texas Featuring Method Man", "Texas (ft. Method Man)", "Texas [FEAT Method Man]"} {
		main, guest := SplitArtistCredit(credit)
		if main != "Texas" || guest != "Method Man" || ArtistCredit(main, guest) != "Texas feat. Method Man" {
			t.Errorf("split %q into %q, %q", credit, main, guest)
		}
	}
	for _, name := range []string{"Earth, Wind & Fire", "Texas", "Simon & Garfunkel", "Daft Punk", "Little Feat"} {
		if main, guest := SplitArtistCredit(name); main != name || guest != "" {
			t.Errorf("group %q split into %q, %q", name, main, guest)
		}
	}
	if got := ArtistCredit("Texas feat. Method Man", "feat. Method Man"); got != "Texas feat. Method Man" {
		t.Fatalf("duplicate credit %q", got)
	}
}

func TestGuestRequiredOnMatchingTrack(t *testing.T) {
	q := TrackLookup{Title: "Say What You Want", Artist: "Texas", FeaturedArtist: "Method Man"}
	for _, tc := range []struct {
		title, artist string
		want          bool
	}{
		{"Say What You Want", "Texas", false},
		{"Say What You Want", "Texas feat. Someone Else", false},
		{"Say What You Want", "Texas feat. Method Mannequin", false},
		{"Say What You Want", "Texas Lightning feat. Method Man", false},
		{"Say What You Want (live at the Brits)", "Texas, Method Man", false},
		{"Say What You Want (All Day Every Day)", "Texas, Method Man, The RZA", true},
		{"Say What You Want (feat. Method Man)", "Texas", true},
		{"Say What You Want (feat. Method Man) [2011 Remaster]", "Texas", true},
		{"Say What You Want (All Day Every Day) [ft. Method Man & The RZA]", "Texas", true},
		{"Say What You Want", "Texas & Method Man", true},
	} {
		if got := scoreCandidate(q, tc.title, tc.artist, "The Greatest Hits", 2000, 280000) >= 0; got != tc.want {
			t.Errorf("%q by %q matched = %v, want %v", tc.title, tc.artist, got, tc.want)
		}
	}
	q.FeaturedArtist = "Method Man & The RZA"
	if guestMatch(q, q.Title, "Texas feat. Method Man") || !guestMatch(q, q.Title, "Texas, Method Man, RZA") {
		t.Error("all named guests should be required")
	}
}

func TestGuestLookupPrefersCreditedRecordingOverSoloAndLive(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/itunes":
			if term := r.URL.Query().Get("term"); term != "Texas Say What You Want Method Man" {
				t.Errorf("iTunes search %q", term)
			}
			fmt.Fprint(w, `{"results":[{"trackName":"Say What You Want","artistName":"Texas","collectionName":"White on Blonde","releaseDate":"1997-01-01","trackNumber":1}]}`)
		case "/mb":
			query := r.URL.Query().Get("query")
			for _, term := range []string{`artist:"Texas"`, `artist:"Method Man"`, `recording:"Say What You Want"`} {
				if !strings.Contains(query, term) {
					t.Errorf("missing %q in MusicBrainz search %q", term, query)
				}
			}
			fmt.Fprint(w, `{"recordings":[
				{"title":"Say What You Want (All Day Every Day) (live at the Brits)","artist-credit":[{"name":"Texas"},{"name":"Method Man"}],"length":279000,"releases":[{"title":"When We Are Together","status":"Official","date":"1999-11-01"}]},
				{"title":"Say What You Want (All Day Every Day)","artist-credit":[{"name":"Texas"},{"name":"Method Man"},{"name":"The RZA"}],"length":280000,"releases":[
					{"title":"Now Yearbook 1998","status":"Official","date":"2025","release-group":{"primary-type":"Album","secondary-types":["Compilation"]}},
					{"title":"The Greatest Hits","id":"97864e54-ea8d-4c41-bad9-cb6f0ac955d5","status":"Official","date":"2000-10-23","release-group":{"id":"c72b8b75-62a6-3790-995a-23a89a9cffe1","primary-type":"Album","secondary-types":["Compilation"]},"media":[{"track":[{"number":"16"}]}]}
				]}
			]}`)
		}
	}))
	defer srv.Close()
	oldIT, oldMB := itunesSearchBase, musicBrainzBase
	itunesSearchBase, musicBrainzBase = srv.URL+"/itunes", srv.URL+"/mb"
	defer func() { itunesSearchBase, musicBrainzBase = oldIT, oldMB }()
	got, ok := EnrichTrack(t.Context(), TrackLookup{Title: "Say What You Want", Artist: "Texas feat. Method Man", DurationMS: 280000})
	if !ok || got.Album != "The Greatest Hits" || got.Year != 2000 || got.TrackNumber != 16 ||
		got.ReleaseID != "97864e54-ea8d-4c41-bad9-cb6f0ac955d5" || got.ReleaseGroupID != "c72b8b75-62a6-3790-995a-23a89a9cffe1" {
		t.Fatalf("wrong release for Method Man collaboration: %+v", got)
	}
}

func TestEnrichTrackUsesITunesAndMatchesDuration(t *testing.T) {
	itunes := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"results":[
			{"trackName":"Bohemian Rhapsody (Live Aid)","artistName":"Queen","collectionName":"Live Aid","releaseDate":"1985-07-13T07:00:00Z","trackNumber":1,"trackTimeMillis":140000},
			{"trackName":"Bohemian Rhapsody","artistName":"Queen","collectionName":"A Night at the Opera","releaseDate":"1975-11-21T08:00:00Z","trackNumber":11,"trackTimeMillis":354947,"primaryGenreName":"Rock"}
		]}`)
	}))
	defer itunes.Close()
	mb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("MusicBrainz fallback should not run when iTunes succeeds")
	}))
	defer mb.Close()

	oldIT, oldMB := itunesSearchBase, musicBrainzBase
	itunesSearchBase, musicBrainzBase = itunes.URL, mb.URL
	defer func() { itunesSearchBase, musicBrainzBase = oldIT, oldMB }()

	got, ok := EnrichTrack(context.Background(), TrackLookup{
		Title:      "Bohemian Rhapsody",
		Artist:     "Queen",
		DurationMS: 355000,
	})
	if !ok {
		t.Fatal("expected confident iTunes match")
	}
	if got.Album != "A Night at the Opera" || got.Year != 1975 || got.TrackNumber != 11 || got.Source != "iTunes" {
		t.Fatalf("unexpected enriched metadata: %+v", got)
	}
}

func TestEnrichTrackFallsBackToMusicBrainzAndRejectsWrongMatches(t *testing.T) {
	itunes := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"results":[{"trackName":"Completely Different","artistName":"Other","collectionName":"Wrong","releaseDate":"2020-01-01"}]}`)
	}))
	defer itunes.Close()
	mb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"recordings":[{
			"title":"Midnight City",
			"length":243000,
			"artist-credit":[{"name":"M83"}],
			"releases":[{
				"title":"Hurry Up, We're Dreaming",
				"date":"2011-10-18",
				"status":"Official",
				"release-group":{"primary-type":"Album"},
				"media":[{"track-offset":1,"track":[{"number":"2"}]}]
			}]
		}]}`)
	}))
	defer mb.Close()

	oldIT, oldMB := itunesSearchBase, musicBrainzBase
	itunesSearchBase, musicBrainzBase = itunes.URL, mb.URL
	defer func() { itunesSearchBase, musicBrainzBase = oldIT, oldMB }()

	got, ok := EnrichTrack(context.Background(), TrackLookup{
		Title:      "Midnight City",
		Artist:     "M83",
		DurationMS: 244000,
	})
	if !ok {
		t.Fatal("expected MusicBrainz fallback match")
	}
	if got.Album != "Hurry Up, We're Dreaming" || got.Year != 2011 || got.TrackNumber != 2 || got.Source != "MusicBrainz" {
		t.Fatalf("unexpected fallback metadata: %+v", got)
	}

	// Generic artist should never trigger a bogus match.
	if _, ok := EnrichTrack(context.Background(), TrackLookup{Title: "Midnight City", Artist: "Unknown Artist"}); ok {
		t.Fatal("should not enrich with generic artist")
	}
	if !IsGenericAlbum("[Unknown Album]") || IsGenericAlbum("A Night at the Opera") {
		t.Fatal("IsGenericAlbum classification failed")
	}
}

func TestEnrichTrackPrefersStudioAlbumOverCompilations(t *testing.T) {
	itunes := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"results":[
			{"trackName":"Hungry Like the Wolf","artistName":"Duran Duran","collectionName":"Awesome 80's Hits","collectionArtistName":"Various Artists","releaseDate":"1982-05-04T12:00:00Z","trackNumber":13,"trackTimeMillis":206293},
			{"trackName":"Hungry Like the Wolf","artistName":"Duran Duran","collectionName":"The Singles 81-85","releaseDate":"1982-05-04T12:00:00Z","trackNumber":13,"trackTimeMillis":211133},
			{"trackName":"Hungry Like the Wolf","artistName":"Duran Duran","collectionName":"Rio (Collectors Edition)","releaseDate":"1982-05-10T07:00:00Z","trackNumber":4,"trackTimeMillis":220627},
			{"trackName":"Hungry Like the Wolf","artistName":"Duran Duran","collectionName":"Rio (Remastered)","releaseDate":"1982-05-10T07:00:00Z","trackNumber":4,"trackTimeMillis":221733}
		]}`)
	}))
	defer itunes.Close()
	oldIT := itunesSearchBase
	itunesSearchBase = itunes.URL
	defer func() { itunesSearchBase = oldIT }()

	got, ok := EnrichTrack(context.Background(), TrackLookup{
		Title:      "Hungry Like the Wolf",
		Artist:     "Duran Duran",
		DurationMS: 206000,
	})
	if !ok {
		t.Fatal("expected confident iTunes match")
	}
	if got.Album != "Rio (Remastered)" || got.Year != 1982 || got.ReleaseDate != "1982-05-10" || got.TrackNumber != 4 {
		t.Fatalf("expected studio album Rio #4 instead of compilation #13, got: %+v", got)
	}

	// Reject substring-only title containment ("Home" must not match "Homecoming").
	if score := matchTitleScore("Home", "Homecoming"); score >= 0 {
		t.Fatalf("expected Home vs Homecoming rejected, got score %d", score)
	}
	if score := matchTitleScore("Home", "Home (2011 Remaster)"); score < 0 {
		t.Fatalf("expected recognized edition suffix to match, got %d", score)
	}
	if score := matchTitleScore("Home", "Home - Radio Edit"); score < 0 {
		t.Fatalf("expected dash edition suffix to match, got %d", score)
	}
}
