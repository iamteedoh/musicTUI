// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI Plex linking tests
// ## Date Created: 2026-12-12
// ## Description: Check PIN pairing, cancelation and secure server selection.

package plex

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

type fakeTransport func(*http.Request) (*http.Response, error)

func (f fakeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPlexLink(t *testing.T) {
	l := NewLink("")
	polls := 0
	l.interval = time.Millisecond
	l.http.Transport = fakeTransport(func(r *http.Request) (*http.Response, error) {
		if r.Header.Get("X-Plex-Client-Identifier") != l.clientID || l.clientID == "" || r.Header.Get("Accept") != "application/json" || r.URL.Scheme != "https" {
			t.Fatal("invalid client headers")
		}
		var body string
		token := r.Header.Get("X-Plex-Token")
		switch r.URL.Host + r.URL.Path {
		case "plex.tv/api/v2/pins":
			if r.Method != "POST" || token != "" || r.URL.Query().Get("strong") != "false" {
				t.Fatal("invalid PIN request")
			}
			body = `{"id":12,"code":"B7AV","expiresIn":900}`
		case "plex.tv/api/v2/pins/12":
			if token != "" || r.Method != "GET" {
				t.Fatal("invalid poll")
			}
			polls++
			body = `{"id":12,"code":"B7AV","authToken":null}`
			if polls == 2 {
				body = strings.Replace(body, "null", `"account"`, 1)
			}
		case "clients.plex.tv/api/v2/resources":
			if token != "account" || r.URL.Query().Get("includeHttps") != "1" {
				t.Fatal("expected authenticated lookup")
			}
			body = `[{"provides":"player","name":"TV","accessToken":"ignored"},
   {"name":"My server","provides":"server,player","owned":true,"accessToken":"selected",
   "connections":[{"uri":"http://insecure"},{"uri":"https://remote"},{"uri":"https://relay","relay":true},{"uri":"https://private?token=no"},{"uri":"https://local:32400/","local":true},{"uri":"https://local:32400","local":true}]}]`
		default:
			return nil, fmt.Errorf("unexpected request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	pin, err := l.Start(ctx)
	if err != nil || pin.URL() != "https://plex.tv/link/?pin=B7AV" {
		t.Fatalf("pin: %v", err)
	}
	servers, err := l.Wait(ctx, pin)
	if err != nil || len(servers) != 1 || servers[0].Name != "My server" || polls != 2 {
		t.Fatalf("link failed %v", err)
	}
	profiles := servers[0].profiles
	if len(profiles) != 2 || profiles[0].Server != "https://local:32400" || profiles[1].Server != "https://remote" {
		t.Fatal("wrong HTTPS priority or deduplication")
	}
	for _, p := range profiles {
		if p.Token != "selected" || p.ClientID != l.clientID {
			t.Fatal("must isolate server access from account token")
		}
	}
}

func TestPlexLinkCancellationAndExpiry(t *testing.T) {
	l := NewLink("saved")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if servers, err := l.Wait(ctx, PIN{ExpiresIn: 1}); err == nil || len(servers) > 0 {
		t.Fatal("ignored cancellation")
	}
	l.interval = time.Millisecond
	l.http.Transport = fakeTransport(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 404, Body: http.NoBody}, nil
	})
	if _, err := l.Wait(context.Background(), PIN{ExpiresIn: 1}); !errors.Is(err, errExpired) {
		t.Fatal("expired PIN should allow retry")
	}
	if _, _, err := (Server{}).Libraries(context.Background()); err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Fatal("missing HTTPS warning")
	}
}
