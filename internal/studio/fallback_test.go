// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI public YouTube fallback tests
// ## Date Created: 2026-12-13
// ## Description: Verify restricted YouTube track detection and public copy ranking.

package studio

import "testing"

func TestRestrictedYouTubeErrorDetection(t *testing.T) {
	for _, sample := range []string{
		"ERROR: [youtube] _gtoxSc4Wbs: This video is only available to Music Premium members",
		"ERROR: [youtube] abc12345678: Video unavailable",
		"ERROR: [youtube] ffnvCRAc_Mo: This video is not available",
		"ERROR: [youtube] abc12345678: Private video",
		"ERROR: [youtube] abc12345678: The uploader has not made this video available in your country",
		"ERROR: [youtube] abc12345678: Requested format is not available",
	} {
		if !isRestrictedYouTubeError(sample) {
			t.Errorf("expected restricted error for %q", sample)
		}
	}
	for _, sample := range []string{
		"",
		"ERROR: unable to download webpage: timed out",
		"BrokenPipeError: [Errno 32] Broken pipe",
	} {
		if isRestrictedYouTubeError(sample) {
			t.Errorf("did not expect restricted error for %q", sample)
		}
	}
}

func TestRankYouTubeFallbacksPicksExactPublicCopy(t *testing.T) {
	orig := record{
		Item: Item{ID: "orig", Kind: "youtube", Title: "PinOut Theme", Detail: "Douglas Holmquist", MS: 131000},
		URL:  "https://www.youtube.com/watch?v=_gtoxSc4Wbs",
	}
	raw := []byte(
		`{"id":"_gtoxSc4Wbs","title":"PinOut Theme","artist":"Douglas Holmquist","duration":131}` + "\n" +
			`{"id":"PF1xgHb7d3Y","title":"PinOut [OST] all soundtracks (UPDATED) (by Douglas Holmquist)","uploader":"Gamer","duration":2980}` + "\n" +
			`{"id":"q0uNd0RQDDU","title":"PinOut Theme (Slowed + Reverb) Douglas Holmquist","uploader":"Den","duration":142}` + "\n" +
			`{"id":"QKRI1FrR4CE","title":"Douglas Holmquist - PinOut Theme (Vocal Version) [Pinout OST]","uploader":"Xero3g","duration":140}` + "\n" +
			`{"id":"JcDRDrwSrI8","title":"Douglas Holmquist - Source [Pinout OST]","uploader":"Xero3g","duration":131}` + "\n" +
			`{"id":"F2GwnEi1vck","title":"Douglas Holmquist - PinOut Theme [Pinout OST]","uploader":"Xero3g","duration":140}` + "\n" +
			`{"id":"7hRHZyOWNWE","title":"PinOut Theme - Douglas Holmquist & Susanna Lundgren (Menu Track)","uploader":"Den","duration":132}` + "\n",
	)
	got := rankYouTubeFallbacks(orig, raw)
	if len(got) != 2 {
		t.Fatalf("expected 2 ranked fallbacks, got %v", got)
	}
	if got[0] != "https://www.youtube.com/watch?v=7hRHZyOWNWE" {
		t.Fatalf("best fallback = %q, want 7hRHZyOWNWE (132s exact match)", got[0])
	}
	if got[1] != "https://www.youtube.com/watch?v=F2GwnEi1vck" {
		t.Fatalf("second fallback = %q, want F2GwnEi1vck (140s exact title)", got[1])
	}
}

func TestRankYouTubeFallbacksFoldsDiacriticsAndMergesSources(t *testing.T) {
	orig := record{
		Item: Item{ID: "orig", Kind: "youtube", Title: "Super Jon-Z (Residente Challenge)", Detail: "Jon Z", MS: 488000},
		URL:  "https://www.youtube.com/watch?v=ffnvCRAc_Mo",
	}
	musicRaw := []byte(
		`{"id":"W86ShJrShdM","title":"Super Jon-Z (Residente Challenge)","artist":"Jon Z, Duran The Coach","duration":487}` + "\n",
	)
	searchRaw := []byte(
		`{"id":"ffnvCRAc_Mo","title":"Super Jon-Z (Residente Challenge)","channel":"Jon Z","duration":488}` + "\n" +
			`{"id":"W86ShJrShdM","title":"Super Jon-Z (Residente Challenge)","channel":"Jon Z","duration":487}` + "\n" +
			`{"id":"J-WZG4xDO2g","title":"Súper Jon.Z (Residente Challenge) Prod by Duran The Coach","channel":"Jon Z","duration":487}` + "\n",
	)
	merged := mergeScoredFallbacks(scoreYouTubeFallbacks(orig, musicRaw, true), scoreYouTubeFallbacks(orig, searchRaw, false), 4)
	if len(merged) != 2 {
		t.Fatalf("expected 2 deduplicated fallbacks, got %v", merged)
	}
	if merged[0] != "https://www.youtube.com/watch?v=W86ShJrShdM" {
		t.Fatalf("expected official YouTube Music candidate first, got %q", merged[0])
	}
	if merged[1] != "https://www.youtube.com/watch?v=J-WZG4xDO2g" {
		t.Fatalf("expected accented secondary candidate second, got %q", merged[1])
	}
}

func TestMergeScoredFallbacksRequiresArtistMatchForMusicPriority(t *testing.T) {
	orig := record{
		Item: Item{ID: "orig", Kind: "youtube", Title: "Hello", Detail: "Adele", MS: 295000},
		URL:  "https://www.youtube.com/watch?v=orig1234567",
	}
	musicRaw := []byte(
		`{"id":"wrongArt123","title":"Hello","artist":"Someone Else","duration":295}` + "\n",
	)
	searchRaw := []byte(
		`{"id":"adeleExact1","title":"Adele - Hello","channel":"Adele","duration":295}` + "\n",
	)
	merged := mergeScoredFallbacks(scoreYouTubeFallbacks(orig, musicRaw, true), scoreYouTubeFallbacks(orig, searchRaw, false), 4)
	if len(merged) != 2 {
		t.Fatalf("expected 2 fallbacks, got %v", merged)
	}
	if merged[0] != "https://www.youtube.com/watch?v=adeleExact1" {
		t.Fatalf("expected artist-verified search match ahead of mismatched Music candidate, got %v", merged)
	}
}
