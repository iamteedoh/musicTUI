// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI Plex sign-in
// ## Date Created: 2026-12-12
// ## Description: Link a Plex account and find secure music server connections.

package plex

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Link is scoped to one sign-in attempt. The account token is only used
// to list resources. Playback uses the selected server's access token.
type Link struct {
	clientID string
	http     *http.Client
	interval time.Duration
}

func NewLink(clientID string) *Link {
	if clientID == "" {
		clientID = rand.Text()
	}
	return &Link{clientID: clientID, http: privateHTTP(), interval: 2 * time.Second}
}

type PIN struct {
	ID        int64
	Code      string
	ExpiresIn int
	AuthToken string
}

func (p PIN) URL() string { return "https://plex.tv/link/?pin=" + url.QueryEscape(p.Code) }

var errExpired = errors.New("This code expired. Press Enter for a new one.")
var errNetwork = errors.New("Could not reach Plex. Check your internet connection and try again.")

func (l *Link) call(ctx context.Context, method, endpoint, token string, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, endpoint, nil)
	if err != nil {
		return errNetwork
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-Plex-Product", "musicTUI")
	req.Header.Set("X-Plex-Client-Identifier", l.clientID)
	if token != "" {
		req.Header.Set("X-Plex-Token", token)
	}
	resp, err := l.http.Do(req)
	if err != nil {
		return errNetwork
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case 200, 201:
	case 404, 410:
		return errExpired
	case 429:
		return errors.New("Too many requests. Wait a minute before trying again.")
	default:
		return fmt.Errorf("Plex sign-in failed (HTTP %d). Press Enter to retry.", resp.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(out) != nil {
		return errors.New("Unexpected answer from Plex. Press Enter to retry.")
	}
	return nil
}

func (l *Link) Start(ctx context.Context) (PIN, error) {
	var pin PIN
	if err := l.call(ctx, http.MethodPost, "https://plex.tv/api/v2/pins?strong=false", "", &pin); err != nil {
		return PIN{}, err
	}
	if pin.ID <= 0 || len(pin.Code) != 4 || pin.Code != clean(pin.Code) || pin.ExpiresIn <= 0 {
		return PIN{}, errors.New("No valid code from Plex. Press Enter to retry.")
	}
	return pin, nil
}

type Server struct {
	Name     string
	Owned    bool
	profiles []Profile
}

type resource struct {
	Name, Provides, AccessToken string
	Owned                       bool
	Connections                 []struct {
		URI          string
		Local, Relay bool
	}
}

// Wait polls only the PIN created by this instance. Closing the wizard
// cancels both the timer and any outstanding HTTP request.
func (l *Link) Wait(ctx context.Context, pin PIN) ([]Server, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Duration(min(pin.ExpiresIn, 900))*time.Second)
	defer cancel()
	tick := time.NewTicker(l.interval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil, errExpired
		case <-tick.C:
		}
		var result PIN
		err := l.call(ctx, http.MethodGet, fmt.Sprintf("https://plex.tv/api/v2/pins/%d", pin.ID), "", &result)
		if err != nil {
			return nil, err
		}
		if result.ID != pin.ID || (result.Code != "" && result.Code != pin.Code) {
			return nil, errExpired
		}
		if result.AuthToken == "" {
			continue
		}
		return l.servers(ctx, result.AuthToken)
	}
}

func (l *Link) servers(ctx context.Context, token string) ([]Server, error) {
	var resources []resource
	if err := l.call(ctx, http.MethodGet, "https://clients.plex.tv/api/v2/resources?includeHttps=1&includeRelay=0", token, &resources); err != nil {
		return nil, err
	}
	var servers []Server
	for _, r := range resources {
		if !slices.Contains(strings.Split(r.Provides, ","), "server") || r.AccessToken == "" {
			continue
		}
		s := Server{Name: clean(r.Name), Owned: r.Owned}
		// Prefer the LAN, then try direct remote connections. Never downgrade
		// an automatically discovered connection or follow a credential redirect.
		for _, local := range []bool{true, false} {
			for _, conn := range r.Connections {
				if conn.Relay || conn.Local != local {
					continue
				}
				server, err := ServerURL(conn.URI)
				if err != nil || !strings.HasPrefix(server, "https://") {
					continue
				}
				p := Profile{Server: server, Token: r.AccessToken, ClientID: l.clientID}
				if !slices.Contains(s.profiles, p) {
					s.profiles = append(s.profiles, p)
				}
			}
		}
		servers = append(servers, s)
	}
	if len(servers) == 0 {
		return nil, errors.New("No Plex servers found. Check your account and server sharing settings.")
	}
	return servers, nil
}

func (s Server) Libraries(ctx context.Context) (Profile, []Library, error) {
	if len(s.profiles) == 0 {
		return Profile{}, nil, errors.New("No direct HTTPS connection. Enable secure connections on this server or use manual setup.")
	}
	for _, p := range s.profiles {
		if ctx.Err() != nil {
			break
		}
		c, err := New(p)
		if err != nil {
			continue
		}
		attempt, cancel := context.WithTimeout(ctx, 4*time.Second)
		libraries, err := c.Libraries(attempt)
		cancel()
		if err == nil {
			return p, libraries, nil
		}
		if errors.Is(err, errNoMusic) {
			return Profile{}, nil, err
		}
	}
	return Profile{}, nil, errors.New("Could not open this server securely. Check that it is online and that you have access.")
}
