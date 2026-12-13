// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI service destinations
// ## Date Created: 2026-12-12
// ## Description: Resolve trusted in-app player destinations and YouTube playlist links.

package studio

import (
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
)

var hosts = map[string]string{
	"pandora": "www.pandora.com",
	"tidal":   "listen.tidal.com",
}

var playlistID = regexp.MustCompile("^[A-Za-z0-9_-]{2,128}$")

func PlaylistID(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" {
		return ""
	}
	switch strings.ToLower(u.Hostname()) {
	case "music.youtube.com", "youtube.com", "www.youtube.com", "m.youtube.com", "youtu.be":
		if key := u.Query().Get("list"); playlistID.MatchString(key) {
			return key
		}
	}
	return ""
}

func YouTubePlaylistURL(key string) string {
	if !playlistID.MatchString(key) {
		return ""
	}
	return "https://www.youtube.com/playlist?list=" + key
}

// Only services which require a separate site player may open a web view.
func ServiceURL(service, op, query string) string {
	host := hosts[service]
	if host == "" {
		return ""
	}
	base := "https://" + host
	switch op {
	case "open":
		return base + "/"
	case "library":
		if service == "pandora" {
			return base + "/collection"
		}
		return base + "/my-collection"
	case "search":
		q := strings.TrimSpace(query)
		if q == "" || len(q) > 500 || q == ".." || q == "." {
			return ""
		}
		switch service {
		case "pandora":
			return base + "/search/" + url.PathEscape(q) + "/all"
		default:
			return base + "/search?q=" + url.QueryEscape(q)
		}
	}
	return ""
}

// The shelf stores playlist references only. Streaming uses public access.
func (c *Catalog) shelf(op, key string) ([]record, error) {
	if op == "pins" {
		return c.lib.Pins, nil
	}
	var pin record
	if op == "pin" {
		var arg struct{ Link, Title string }
		if json.Unmarshal([]byte(key), &arg) != nil {
			return nil, errors.New("enter a playlist link")
		}
		key = PlaylistID(arg.Link)
		if key == "" {
			return nil, errors.New("paste a YouTube playlist link containing list=")
		}
		label := strings.TrimSpace(arg.Title)
		if label == "" {
			label = "YouTube playlist · " + key
		}
		runes := []rune(label)
		label = string(runes[:min(160, len(runes))])
		pin = record{Item: Item{ID: key, Title: label, Kind: "playlist", Detail: "Pinned"}}
	}
	return c.updateShelf(key, pin)
}

// Caller holds c.mu. A zero-valued pin removes just the specified entry.
func (c *Catalog) updateShelf(key string, pin record) ([]record, error) {
	return c.updateShelfReplacing([]string{key}, pin)
}

// Caller holds c.mu. Removes any entries whose ID appears in removeIDs and
// prepends pin when pin.ID != "".
func (c *Catalog) updateShelfReplacing(removeIDs []string, pin record) ([]record, error) {
	previous := c.lib.Pins
	c.lib.Pins = nil
	if pin.ID != "" {
		c.lib.Pins = []record{pin}
	}
	drop := make(map[string]bool, len(removeIDs))
	for _, id := range removeIDs {
		if id != "" {
			drop[id] = true
		}
	}
	for _, row := range previous {
		if !drop[row.ID] {
			c.lib.Pins = append(c.lib.Pins, row)
		}
	}
	if c.save() != nil {
		c.lib.Pins = previous
		return nil, errors.New("could not save playlist shelf")
	}
	return c.lib.Pins, nil
}
