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
		"ERROR: [youtube] abc12345678: Private video",
		"ERROR: [youtube] abc12345678: The uploader has not made this video available in your country",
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
