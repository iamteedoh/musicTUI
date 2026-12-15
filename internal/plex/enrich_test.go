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
	"testing"
)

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
