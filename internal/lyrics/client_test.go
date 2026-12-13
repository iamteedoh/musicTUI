package lyrics

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// pointFetchAt routes Fetch at a local handler with the retry backoff zeroed,
// restoring both after the test. Returns a counter of requests received so
// tests can assert on retry behavior.
func pointFetchAt(t *testing.T, handler http.HandlerFunc) *int {
	t.Helper()
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		handler(w, r)
	}))
	t.Cleanup(srv.Close)
	oldURL, oldBackoff := baseURL, retryBackoff
	baseURL, retryBackoff = srv.URL, 0
	t.Cleanup(func() { baseURL, retryBackoff = oldURL, oldBackoff })
	return &requests
}

// Every failure path must classify into a FetchError kind the UI can map to
// a plain-language message. The raw lrclib detail (URL, status, transport
// error) stays wrapped inside — it must never be the user-facing text
// (MUS-33).
func TestFetchClassifiesFailures(t *testing.T) {
	cases := []struct {
		name     string
		handler  http.HandlerFunc
		wantKind ErrKind
		// transient kinds get one silent retry, so the server sees 2 requests
		wantRequests int
	}{
		{
			name:         "rate limited",
			handler:      func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(429) },
			wantKind:     ErrServiceBusy,
			wantRequests: 2,
		},
		{
			name:         "server error",
			handler:      func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) },
			wantKind:     ErrServiceBusy,
			wantRequests: 2,
		},
		{
			name:         "unexpected client status",
			handler:      func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(403) },
			wantKind:     ErrBadResponse,
			wantRequests: 1,
		},
		{
			name: "unparseable body",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte("<html>not json</html>"))
			},
			wantKind:     ErrBadResponse,
			wantRequests: 1,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			requests := pointFetchAt(t, tc.handler)
			_, err := Fetch("Song", "Artist", 200)
			var fe *FetchError
			if !errors.As(err, &fe) {
				t.Fatalf("Fetch error = %v (%T), want *FetchError", err, err)
			}
			if fe.Kind != tc.wantKind {
				t.Fatalf("Kind = %v, want %v", fe.Kind, tc.wantKind)
			}
			if *requests != tc.wantRequests {
				t.Fatalf("server saw %d requests, want %d", *requests, tc.wantRequests)
			}
		})
	}
}

// A dead network (connection refused) is ErrNetwork — and transient, so it
// is attempted twice.
func TestFetchNetworkFailureIsErrNetwork(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	deadURL := srv.URL
	srv.Close()
	oldURL, oldBackoff := baseURL, retryBackoff
	baseURL, retryBackoff = deadURL, 0
	t.Cleanup(func() { baseURL, retryBackoff = oldURL, oldBackoff })

	_, err := Fetch("Song", "Artist", 200)
	var fe *FetchError
	if !errors.As(err, &fe) {
		t.Fatalf("Fetch error = %v (%T), want *FetchError", err, err)
	}
	if fe.Kind != ErrNetwork {
		t.Fatalf("Kind = %v, want ErrNetwork", fe.Kind)
	}
}

// A transient failure that clears on the silent retry must surface as
// success — the user never sees the blip.
func TestFetchRetriesTransientFailureSilently(t *testing.T) {
	failed := false
	requests := pointFetchAt(t, func(w http.ResponseWriter, r *http.Request) {
		if !failed {
			failed = true
			w.WriteHeader(429)
			return
		}
		w.Write([]byte(`{"syncedLyrics": "", "plainLyrics": "la la la"}`))
	})

	result, err := Fetch("Song", "Artist", 200)
	if err != nil {
		t.Fatalf("Fetch after transient blip = %v, want success", err)
	}
	if result.Plain != "la la la" {
		t.Fatalf("Plain = %q, want the retried body", result.Plain)
	}
	if *requests != 2 {
		t.Fatalf("server saw %d requests, want 2 (fail, then silent retry)", *requests)
	}
}

// 404 means "no lyrics for this track" — an empty result and a silent panel,
// never an error banner.
func TestFetch404MeansNoLyricsNotAnError(t *testing.T) {
	pointFetchAt(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) })
	result, err := Fetch("Song", "Artist", 200)
	if err != nil {
		t.Fatalf("404 produced error %v, want nil", err)
	}
	if result == nil || result.Synced || result.Plain != "" {
		t.Fatalf("404 result = %+v, want empty Result", result)
	}
}

// The user-facing strings must be plain language: no endpoint, no query
// string, no wrapped Go error text.
func TestUserMessageIsCleanPlainLanguage(t *testing.T) {
	cases := []struct {
		err  error
		want string
	}{
		{&FetchError{Kind: ErrNetwork, Err: errors.New(`Get "https://lrclib.net/api/get?artist_name=X": dial tcp: timeout`)}, "Couldn't reach the lyrics service"},
		{&FetchError{Kind: ErrServiceBusy, Err: errors.New("lrclib returned status 429")}, "The lyrics service is busy, try again shortly"},
		{&FetchError{Kind: ErrBadResponse, Err: errors.New("lrclib parse error: invalid character '<'")}, "Couldn't load lyrics for this track"},
		{errors.New("some unwrapped error"), "Couldn't load lyrics for this track"},
	}
	for _, tc := range cases {
		got := UserMessage(tc.err)
		if got != tc.want {
			t.Errorf("UserMessage(%v) = %q, want %q", tc.err, got, tc.want)
		}
		for _, leak := range []string{"lrclib", "http", "%", "api"} {
			if strings.Contains(strings.ToLower(got), leak) {
				t.Errorf("UserMessage(%v) = %q leaks %q", tc.err, got, leak)
			}
		}
	}
}

func TestEnhancedTimingAndRepeatedCues(t *testing.T) {
	r := Parse("\ufeff[offset:+100]\r\n[00:08.050]last\n[00:01.2][00:04.20]<00:01.20>水 <00:01.700>falls\n[bad]no\n[00:60.00]bad\n[00:07]")
	if !r.Synced || len(r.Lines) != 4 {
		t.Fatal(r)
	}
	for i, want := range []int64{1100, 4100, 6900, 7950} {
		if r.Lines[i].TimeMs != want {
			t.Fatal(r.Lines)
		}
	}
	for _, l := range r.Lines[:2] {
		if l.Text != "水 falls" || len(l.Words) != 2 || l.Words[1].TimeMs != 500 || l.Text[l.Words[1].Start:] != "falls" {
			t.Fatal(l)
		}
	}
	if got := Parse("hello\x1b\nplain"); got.Synced || got.Plain != "hello\nplain" {
		t.Fatal("plain lyrics unsafe")
	}
}

func TestAlbumFallbackMatchesRecording(t *testing.T) {
	requests := pointFetchAt(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/get":
			w.Write([]byte(`{"plainLyrics":"fallback"}`))
		case "/api/search":
			if r.URL.Query().Has("album_name") || r.URL.Query().Get("artist_name") != "Artist" {
				t.Error("expected artist and title search across releases")
			}
			w.Write([]byte(`[
				{"trackName":"Song","artistName":"Other","duration":200,"syncedLyrics":"[00:00]wrong artist"},
				{"trackName":"Song live","artistName":"Artist","duration":200,"syncedLyrics":"[00:00]live"},
				{"trackName":"Song","artistName":"Artist","duration":201,"syncedLyrics":"[00:00]near"},
				{"trackName":"SONG","artistName":"Artist","duration":200,"syncedLyrics":"[00:00]closest"}
			]`))
		}
	})
	r, err := FetchAlbum("Song", "Artist", "Album", 200)
	if err != nil || !r.Synced || r.Lines[0].Text != "closest" || *requests != 2 {
		t.Fatalf("expected closest timed recording, got %+v, %v", r, err)
	}
	r, err = FetchAlbum("Song", "Artist", "Album", 240)
	if err != nil || r.Synced || r.Plain != "fallback" {
		t.Fatal("wrong duration displaced plain lyrics")
	}
}

func TestTimedAlbumDoesNotNeedSearch(t *testing.T) {
	req := pointFetchAt(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"syncedLyrics":"[00:00]ready"}`))
	})
	r, err := FetchAlbum("Song", "Artist", "Album", 200)
	if err != nil || !r.Synced || *req != 1 {
		t.Fatal("unnecessary search")
	}
}

func TestStreamMetadataAndCancellation(t *testing.T) {
	n := pointFetchAt(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("track_name") != "The Song (Live)" || q.Get("artist_name") != "Artist" || q.Get("duration") != "211" || q.Get("album_name") != "Album" {
			t.Errorf("incorrect stream metadata %v", q)
		}
		w.Write([]byte(`{"syncedLyrics":"[00:01.00]Test line"}`))
	})
	got, err := FetchStream(t.Context(), "Artist – The Song (Live) [Official Music Video]", "Artist - Topic", "Album", 211)
	if err != nil || !got.Synced || *n != 1 {
		t.Fatal(got, err)
	}
	got, err = FetchStream(t.Context(), "Unknown", "", "", 0)
	if err != nil || got.Synced || *n != 1 {
		t.Fatal("missing artist led to ambiguous match")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := FetchStream(ctx, "The Song", "Artist", "", 211); err == nil || *n != 1 {
		t.Fatal("stale stream request was not cancelled")
	}
}

func TestStreamNormalizedFallbackAndCaching(t *testing.T) {
	n := pointFetchAt(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/get":
			w.WriteHeader(404)
		case "/api/search":
			if strings.Contains(r.URL.Query().Get("track_name"), "feat.") {
				w.Write([]byte(`[]`))
				return
			}
			w.Write([]byte(`[
				{"trackName":"Midnight City (Live)","artistName":"M83","duration":243,"syncedLyrics":"[00:01]wrong live"},
				{"trackName":"Midnight City","artistName":"M83","duration":243,"syncedLyrics":"[00:01.00]Waiting in a car"}
			]`))
		}
	})
	got, err := FetchStream(t.Context(), "Midnight City (feat. Guest) [Official Audio]", "M83, Guest", "", 246)
	if err != nil || !got.Synced || got.Lines[0].Text != "Waiting in a car" {
		t.Fatalf("expected normalized synced match, got %+v, %v", got, err)
	}
	if *n != 3 {
		t.Fatalf("expected 3 requests (get + raw search + normalized search), got %d", *n)
	}
	// Second lookup for the same track should be served from the in-memory cache.
	cached, err := FetchStream(t.Context(), "Midnight City (feat. Guest) [Official Audio]", "M83, Guest", "", 246)
	if err != nil || !cached.Synced || *n != 3 {
		t.Fatalf("expected cache hit without network calls, requests=%d", *n)
	}
}
