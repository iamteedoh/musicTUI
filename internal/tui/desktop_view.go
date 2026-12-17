// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI view data
// ## Date Created: 2026-12-12
// ## Description: Expose bounded pages and opaque artwork references to the desktop.

//go:build musicgui

package tui

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"image"
	"image/jpeg"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/plex"
	sp "github.com/iamteedoh/musicTUI/internal/spotify"
	"github.com/iamteedoh/musicTUI/internal/theme"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
	"github.com/lucasb-eyer/go-colorful"
	"golang.org/x/image/draw"
)

type cover struct {
	source *plex.Client
	path   string
	limit  int
}
type artIndex map[string]cover
type covers struct {
	mu    sync.RWMutex
	index artIndex
	cache map[string][]byte
	slots chan struct{}
}

func newCovers() *covers {
	return &covers{cache: make(map[string][]byte, 64), slots: make(chan struct{}, 4)}
}

func (d *Desktop) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/media-art/") && d.catalog != nil {
		d.catalog.ServeHTTP(w, r)
		return
	}
	d.Covers.ServeHTTP(w, r)
}

// Never accept a URL or a Plex path from the webview. Resolve only the
// artwork keys issued to the current window for the current pages.
func (c *covers) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.RLock()
	art, ok := c.index[r.URL.Path]
	cached := c.cache[r.URL.Path]
	c.mu.RUnlock()
	if !ok || r.Method != "GET" {
		http.NotFound(w, r)
		return
	}
	if len(cached) > 0 {
		w.Header().Set("Content-Type", "image/jpeg")
		w.Header().Set("Cache-Control", "private, max-age=900")
		_, _ = w.Write(cached)
		return
	}
	select {
	case c.slots <- struct{}{}:
		defer func() { <-c.slots }()
	case <-r.Context().Done():
		return
	}
	var img image.Image
	if art.source != nil {
		img, _ = art.source.Cover(r.Context(), art.path)
	} else if strings.HasPrefix(art.path, "https://") {
		img = components.FetchArtwork(art.path).Img
	}
	if img == nil {
		http.NotFound(w, r)
		return
	}
	bounds := img.Bounds()
	if side := max(bounds.Dx(), bounds.Dy()); side > art.limit {
		thumb := image.NewRGBA(image.Rect(0, 0, max(1, bounds.Dx()*art.limit/side), max(1, bounds.Dy()*art.limit/side)))
		draw.ApproxBiLinear.Scale(thumb, thumb.Bounds(), img, bounds, draw.Src, nil)
		img = thumb
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 88}); err != nil {
		http.NotFound(w, r)
		return
	}
	raw := buf.Bytes()
	c.mu.Lock()
	if c.cache == nil {
		c.cache = make(map[string][]byte, 64)
	}
	if len(c.cache) >= 64 {
		clear(c.cache)
	}
	c.cache[r.URL.Path] = raw
	c.mu.Unlock()
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=900")
	_, _ = w.Write(raw)
}

func (idx artIndex) register(c *plex.Client, path string) string {
	if path == "" {
		return ""
	}
	hash := sha256.Sum256([]byte(fmt.Sprintf("%p/%s", c, path)))
	id := fmt.Sprintf("/cover/%x.jpg", hash[:16])
	idx[id] = cover{c, path, 144}
	return id
}

type row struct {
	Index                              int
	ID, Kind, Name, Artist, Album, Art string
	MainArtist, FeaturedArtist         string `json:",omitempty"`
	MS                                 int64
	Year                               int
	TrackNum                           uint32
	Plex                               bool
	Editable                           bool
}

func (idx artIndex) track(t model.Track, c, activePlex *plex.Client, i int) row {
	r := row{
		ID:       t.ID,
		Kind:     "track",
		Index:    i,
		Name:     t.Name,
		Artist:   t.ArtistNames(),
		MS:       t.Duration.Milliseconds(),
		Year:     t.Year,
		TrackNum: t.TrackNumber,
		Plex:     t.PlexPart != "",
		Editable: t.PlexPart != "" && activePlex != nil && (c == nil || c == activePlex),
	}
	if !r.Plex {
		c = nil
	}
	if r.Editable {
		if main, guest := plex.SplitArtistCredit(r.Artist); guest != "" {
			r.MainArtist, r.FeaturedArtist = main, guest
		}
	}
	if t.Album != nil {
		r.Album = t.Album.Name
		r.Art = idx.register(c, t.CoverURL())
		if i == -1 && r.Art != "" {
			big := "/large" + r.Art
			idx[big] = cover{c, t.CoverURL(), 640}
			r.Art = big
		}
	}
	return r
}

var (
	lyricMemoMu  sync.RWMutex
	lyricMemoRev uint64
	lyricMemoVal []data
)

// Provider word positions use UTF-8 byte offsets. Split here so JavaScript
// never has to guess how many code units precede an accented word.
func desktopLyrics(l components.Lyrics) []data {
	if len(l.Lines) == 0 {
		return nil
	}
	if l.Revision != 0 {
		lyricMemoMu.RLock()
		if l.Revision == lyricMemoRev && lyricMemoVal != nil {
			cached := lyricMemoVal
			lyricMemoMu.RUnlock()
			return cached
		}
		lyricMemoMu.RUnlock()
	}
	lines := make([]data, 0, len(l.Lines))
	for _, line := range l.Lines {
		var words []data
		if len(line.Words) > 0 {
			words = make([]data, 0, len(line.Words))
			for i, w := range line.Words {
				end := len(line.Text)
				if i+1 < len(line.Words) {
					end = line.Words[i+1].Start
				}
				start := w.Start
				if i == 0 {
					start = 0
				}
				if start >= 0 && start < end && end <= len(line.Text) {
					words = append(words, data{"Text": line.Text[start:end], "At": w.TimeMs})
				}
			}
		}
		lines = append(lines, data{"TimeMs": line.TimeMs, "Text": line.Text, "Words": words, "ExactWords": line.NativeWords})
	}
	if l.Revision != 0 {
		lyricMemoMu.Lock()
		lyricMemoRev = l.Revision
		lyricMemoVal = lines
		lyricMemoMu.Unlock()
	}
	return lines
}

const pageSize = 48

type data = map[string]any

// Share the TUI theme registry. Keep enough contrast for traces on the dark canvas.
type desktopPalette struct {
	Key, Name, Surface string
	Colors             [5]string
}

func desktopThemes() []desktopPalette {
	choices := []desktopPalette{
		{theme.Auto, "Auto", "#111a2c", [5]string{"#28ffd5", "#20dfff", "#4e94ff", "#9164ff", "#f06cfb"}},
		{theme.Terminal, "Terminal", "#11151c", [5]string{"#5eead4", "#38bdf8", "#60a5fa", "#a78bfa", "#f472b6"}},
	}
	for _, key := range theme.AllThemes {
		t := theme.FromName(key)
		p := desktopPalette{Key: key, Name: t.Name, Surface: string(t.NowPlayingBg)}
		for i, hex := range []string{string(t.Success), string(t.Accent), string(t.AccentDim), string(t.BorderFocused), string(t.Error)} {
			color, _ := colorful.Hex(hex)
			h, s, l := color.Hsl()
			p.Colors[i] = colorful.Hsl(h, max(.48, s), max(.68, l)).Hex()
		}
		choices = append(choices, p)
	}
	return choices
}

var (
	soloistPipeWireOnce sync.Once
	soloistPipeWireOK   atomic.Bool
)

// cachedSoloistPipeWire returns the cached PipeWire capability without ever
// blocking snapshot(). The probe runs once asynchronously in the background.
func cachedSoloistPipeWire() bool {
	soloistPipeWireOnce.Do(func() {
		go func() {
			soloistPipeWireOK.Store(sp.CanPipeWireCapture())
		}()
	})
	return soloistPipeWireOK.Load()
}

func (d *Desktop) snapshot() data {
	a := d.a
	b := a.plex
	art := artIndex{}
	defer func() { d.Covers.mu.Lock(); d.Covers.index = art; d.Covers.mu.Unlock() }()
	var remaining int64
	for _, t := range a.queue.Tracks[max(0, a.queue.Index):] {
		remaining += t.Duration.Milliseconds()
	}
	spotifyBackend := "librespot"
	if strings.EqualFold(strings.TrimSpace(a.config.Spotify.Backend), "soloist") {
		spotifyBackend = "soloist"
	}
	s := data{
		"MixFade": a.mixFade,
		"Status":  a.noticeMessage(), "Playing": a.playback.IsPlaying, "Volume": a.playback.Volume, "Repeat": a.queue.Repeat, "Shuffle": a.queue.Shuffle,
		"Position": a.playback.Position.Milliseconds(), "Current": a.playback.Track != nil,
		"Plex": b.client != nil, "Library": b.profile.Library.Title, "PlexCount": len(b.all), "PlexStage": b.stage,
		"Busy": b.cancel != nil, "Pin": b.pin.Code, "PlexError": b.err, "Password": b.password, "Filter": b.query, "FilterField": b.normalizedFilterField(),
		"Spotify": a.client != nil, "User": a.home.Username, "Client": a.auth != nil, "Waiting": a.home.AuthURL != "",
		"SpotifyBackend": spotifyBackend, "SoloistPipeWire": cachedSoloistPipeWire(),
		"CookiesFrom": config.NormalizeCookiesBrowser(a.config.YTDLPCookiesFrom), "CookieChoices": config.CookiesBrowserChoices,
		"EQ": a.config.Equalizer, "Bypass": a.config.Bypass, "Presets": config.Presets, "Theme": a.config.Theme, "Check": a.config.CheckDuplicates, "AutoEnrichPlex": a.config.AutoEnrichPlexEnabled(),
		"Offset": a.config.LyricOffset, "LineOffset": a.config.LyricLines, "Delay": a.lyricPosition() - a.playback.Position.Milliseconds(),
		"Lines": desktopLyrics(a.lyrics), "Plain": a.lyrics.PlainText, "Synced": a.lyrics.Synced, "Fetching": a.lyrics.Loading, "LyricError": a.lyrics.Error,
		"QueueMS": remaining, "QueueTotal": a.queue.Len(), "At": a.queue.Index, "Undo": a.edit.undo != nil,
		"PlexLists": a.pls.selected,
		"Version":   a.version, "Step": a.importsetup.Step, "Setup": a.importsetup.Active, "SetupError": a.importsetup.Error,
		"Dedicated": a.importsetup.SpotifyUseDedicated, "SetupURL": a.importsetup.URLForStep() != "",
		"ImportStage": a.importv.Stage, "ImportStatus": a.importStatus(),
	}
	defer d.streamState(s)
	if t := a.preview(); t != nil {
		c := b.client
		if a.playback.Track != nil || !a.queue.IsEmpty() {
			c = a.queuePlex
		}
		s["Song"] = art.track(*t, c, b.client, -1)
	}
	var choices []string
	if b.stage == plexPicker {
		for _, v := range b.choices {
			choices = append(choices, v.Label())
		}
	}
	if b.stage == plexServers {
		for _, v := range b.servers {
			choices = append(choices, v.Name)
		}
	}
	s["Choices"] = choices
	if m := a.modal; m.Active {
		var labels []string
		for _, p := range m.PickerItems {
			labels = append(labels, p.Name)
		}
		s["Dialog"] = data{"Kind": m.Kind, "Title": m.Title, "Message": m.Message, "Items": labels, "Label": m.Input1Label, "Label2": m.Input2Label, "Name": m.Input1, "Description": m.Input2}
	}
	var q []row
	start := max(0, min(d.queuePage, a.queue.Len()-1))
	for i := start; i < min(a.queue.Len(), start+pageSize); i++ {
		q = append(q, art.track(a.queue.Tracks[i], a.queuePlex, b.client, i))
	}
	s["Queue"], s["QueueStart"] = q, start
	var tracks []model.Track
	var lists []model.Playlist
	var total int
	var selected int
	p := a.activeLists()
	switch a.view {
	case model.ViewPlaylists:
		s["View"] = "lists"
		s["Loading"], s["Error"] = p.Loading || p.TracksLoading, p.Error
		if p.Mode == components.PlaylistModeList {
			lists = p.Items
			selected = p.Selected
		} else {
			s["Playlist"] = p.CurrentName
			tracks = p.Tracks
			selected = p.TrackSelected
		}
	case model.ViewSearch:
		s["View"] = "spotify"
		s["Query"], s["Heading"] = a.search.Query, a.search.StatusTitle
		s["Loading"], s["Error"] = a.search.Loading, a.search.Error
		total = a.search.TotalItems()
		selected = a.search.SelectedResult
		s["More"] = int(a.search.Total) > total
	case model.ViewLibrary:
		s["View"] = "liked"
		tracks = a.library.Tracks
		selected = a.library.Selected
		s["Loading"], s["Error"] = a.library.Loading, a.library.Error
		s["More"] = len(tracks) < int(a.library.Total)
	case model.ViewPlex:
		s["View"] = "plex"
		if b.stage == plexBrowse {
			tracks = b.list.Tracks
			selected = b.list.Selected
		}
	}
	total += len(tracks) + len(lists)
	start = min(d.page, max(0, total-1)/pageSize*pageSize)
	var rows []row
	for i := start; i < min(total, start+pageSize); i++ {
		r := row{Index: i}
		if tracks != nil {
			r = art.track(tracks[i], b.client, b.client, i)
		} else if lists != nil {
			pl := lists[i]
			r.Kind, r.Name, r.Artist = "playlist", pl.Name, fmt.Sprintf("%d tracks", pl.TrackCount)
			if !a.pls.selected {
				r.Art = art.register(nil, pl.ImageURL)
			}
		} else {
			a.search.SelectedResult = i
			kind, item := a.search.SelectedItem()
			r.Kind = kind
			switch v := item.(type) {
			case model.Track:
				r = art.track(v, nil, b.client, i)
			case model.Album:
				r.Name, r.Art = v.Name, art.register(nil, v.ImageURL)
			case model.Artist:
				r.Name, r.Art = v.Name, art.register(nil, v.ImageURL)
			case model.Playlist:
				r.Name, r.Art = v.Name, art.register(nil, v.ImageURL)
			}
		}
		rows = append(rows, r)
	}
	s["Rows"], s["Page"], s["Total"], s["Selected"] = rows, start, total, selected
	// Give an empty queue a useful, clearly labelled selection of albums.
	if len(q) == 0 && len(b.list.Tracks) > 0 {
		var picks []row
		seen := map[string]bool{}
		for i, t := range b.list.Tracks {
			if t.Album == nil || seen[t.Album.Name] {
				continue
			}
			seen[t.Album.Name] = true
			picks = append(picks, art.track(t, b.client, b.client, i))
			if len(picks) == 12 {
				break
			}
		}
		s["Picks"] = picks
	}
	return s
}
