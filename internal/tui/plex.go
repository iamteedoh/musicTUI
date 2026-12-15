// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI Plex browser
// ## Date Created: 2026-12-12
// ## Description: Connect a server, select a music folder and filter its tracks.

package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/plex"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
)

type plexStage int

const (
	plexSetup plexStage = iota
	plexManual
	plexServers
	plexPicker
	plexBrowse
)

type plexBrowser struct {
	profile, pending     plex.Profile
	pin                  plex.PIN
	servers              []plex.Server
	serverIndex          int
	linking              bool
	client               *plex.Client
	stage                plexStage
	server, token, query string
	password, filtering  bool
	choices              []plex.Library
	selected             int
	all                  []model.Track
	list                 components.Library
	err                  string
	cancel               context.CancelFunc
	generation           int
}

type connectSavedPlex struct{}

type plexResult struct {
	link       *plex.Link
	pin        plex.PIN
	servers    []plex.Server
	generation int
	profile    plex.Profile
	client     *plex.Client
	choices    []plex.Library
	tracks     []model.Track
	err        error
}

func (a *App) openPlex() {
	a.onboard.Close()
	a.view = model.ViewPlex
	a.focus = model.FocusContent
	for i, item := range a.sidebar.Items {
		if item.View == a.view {
			a.sidebar.Selected = i
		}
	}
}

func (b *plexBrowser) begin() (context.Context, int) {
	if b.cancel != nil {
		b.cancel()
	}
	b.generation++
	gen := b.generation
	ctx, cancel := context.WithCancel(context.Background())
	b.cancel = cancel
	b.err = ""
	return ctx, gen
}

func (b *plexBrowser) request(p plex.Profile) tea.Cmd {
	ctx, gen := b.begin()
	return func() tea.Msg {
		c, err := plex.New(p)
		r := plexResult{generation: gen, profile: p, client: c, err: err}
		if err == nil {
			if p.Library.Key == "" {
				r.choices, r.err = c.Libraries(ctx)
			} else {
				r.tracks, r.err = c.Tracks(ctx, p.Library)
			}
		}
		return r
	}
}

func (a App) plexLoaded(r plexResult) (tea.Model, tea.Cmd) {
	b := &a.plex
	if r.generation != b.generation {
		return a, nil
	}
	if b.cancel != nil {
		b.cancel()
	}
	b.cancel = nil
	b.pin = plex.PIN{}
	b.linking = false
	if r.err != nil {
		b.err = r.err.Error()
		if b.stage == plexBrowse {
			a.status = b.err
		}
		return a, nil
	}
	if r.link != nil {
		b.pin = r.pin
		ctx, gen := b.begin()
		openBrowser(r.pin.URL())
		return a, func() tea.Msg {
			servers, err := r.link.Wait(ctx, r.pin)
			return plexResult{generation: gen, servers: servers, err: err}
		}
	}
	if len(r.servers) > 0 {
		b.servers = r.servers
		b.stage = plexServers
		b.selected = 0
		return a, nil
	}
	b.token = ""
	b.err = ""
	if r.choices != nil {
		b.pending = r.profile
		b.choices = r.choices
		b.stage = plexPicker
		b.selected = 0
	} else {
		changed := b.profile != r.profile
		b.profile, b.client = r.profile, r.client
		b.server = r.profile.Server
		b.pending = plex.Profile{}
		b.servers = nil
		b.stage = plexBrowse
		b.all = r.tracks
		b.query = ""
		b.list = components.Library{Tracks: b.all, Total: uint32(len(b.all))}
		selected := a.pls.selected || a.config.Spotify.ClientID == "" || a.view == model.ViewPlex
		if a.pls.cancel != nil {
			a.pls.cancel()
		}
		a.pls = plexPlaylists{selected: selected}
		if !changed {
			a.restorePlex()
			a.pls.restore = a.saved.PlexList != "" && a.saved.PlexKey == libraryKey(b.profile)
		}
		if changed {
			if err := b.profile.Save(); err != nil {
				a.status = "Connected, but could not save Plex profile"
			}
		}
		cmd := a.loadPlexLists("")
		return a, cmd
	}
	return a, nil
}

func (b *plexBrowser) filter() {
	q := strings.ToLower(strings.TrimSpace(b.query))
	matches := b.all
	if q != "" {
		matches = nil
		for _, t := range b.all {
			album := ""
			if t.Album != nil {
				album = t.Album.Name
			}
			if strings.Contains(strings.ToLower(t.Name+" "+t.ArtistNames()+" "+album), q) {
				matches = append(matches, t)
			}
		}
	}
	b.list = components.Library{Tracks: matches, Total: uint32(len(matches))}
}

func (b *plexBrowser) clearFilter() {
	selected := b.list.SelectedTrack()
	b.query = ""
	b.filtering = false
	b.filter()
	if selected != nil {
		b.list.Selected = max(0, trackIndex(b.list.Tracks, selected.ID))
	}
}

func editField(field *string, msg tea.KeyPressMsg) {
	switch keyName(msg) {
	case "backspace":
		_, n := utf8.DecodeLastRuneInString(*field)
		*field = (*field)[:len(*field)-n]
	case "ctrl+u":
		*field = ""
	case " ":
		*field += " "
	default:
		if msg.Text != "" && msg.Mod&tea.ModAlt == 0 && len(*field) < 2048 {
			*field += string(typedRunes(msg))
		}
	}
}

func (a App) handlePlexKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	b := &a.plex
	key := keyName(msg)
	if key == "ctrl+c" || (key == "q" && b.stage != plexManual && !b.filtering) {
		if b.cancel != nil {
			b.cancel()
		}
		return a, tea.Quit
	}
	if b.cancel != nil {
		if key == "esc" {
			b.cancel()
			b.cancel = nil
			b.generation++
			b.pin = plex.PIN{}
			b.err = ""
			b.linking = false
			b.token = ""
		} else if b.pin.ID != 0 && (key == "o" || key == "enter") {
			openBrowser(b.pin.URL())
		}
		return a, nil
	}
	if b.filtering {
		switch key {
		case "esc":
			b.clearFilter()
		case "enter":
			b.filtering = false
		default:
			editField(&b.query, msg)
			b.filter()
		}
		return a, nil
	}
	if b.stage == plexManual {
		switch key {
		case "esc":
			b.token = ""
			b.err = ""
			if b.password {
				b.password = false
			} else {
				b.stage = plexSetup
			}
		case "ctrl+o":
			if b.password {
				openBrowser("https://support.plex.tv/articles/204059436-finding-an-authentication-token-x-plex-token/")
			}
		case "enter", "tab", "shift+tab":
			b.err = ""
			if !b.password {
				server, err := plex.ServerURL(b.server)
				if err != nil {
					b.err = err.Error()
					return a, nil
				}
				b.server = server
				b.password = true
				return a, nil
			}
			if key != "enter" {
				b.token = ""
				b.password = false
				return a, nil
			}
			p := plex.Profile{Server: b.server, Token: strings.TrimSpace(b.token)}
			if p.Token == "" && p.Server == b.profile.Server {
				p.Token = b.profile.Token
				p.ClientID = b.profile.ClientID
			}
			cmd := b.request(p)
			return a, cmd
		default:
			b.err = ""
			if b.password {
				editField(&b.token, msg)
			} else {
				editField(&b.server, msg)
				if strings.Contains(strings.ToLower(b.server), "x-plex-token=") {
					b.server = ""
					b.err = "Paste only the base URL. The token goes on the next screen."
				}
			}
		}
		return a, nil
	}
	if b.stage == plexSetup {
		switch key {
		case "enter":
			ctx, gen := b.begin()
			b.linking = true
			link := plex.NewLink(b.profile.ClientID)
			return a, func() tea.Msg {
				pin, err := link.Start(ctx)
				return plexResult{generation: gen, link: link, pin: pin, err: err}
			}
		case "m":
			b.stage = plexManual
			b.err = ""
			b.server = b.profile.Server
			b.password = false
		case "esc", "h":
			if b.all != nil {
				b.stage = plexBrowse
			} else if a.auth == nil && b.profile.Server == "" {
				a.onboard.Start()
			} else {
				a.focus = model.FocusSidebar
			}
		}
		return a, nil
	}
	if key == "c" {
		b.stage = plexSetup
		b.servers = nil
		b.pending = plex.Profile{}
		b.token = ""
		b.err = ""
		return a, nil
	}
	if key == "b" && b.stage == plexBrowse {
		p := b.profile
		if b.stage == plexPicker {
			p = b.pending
		}
		p.Library = plex.Library{}
		cmd := b.request(p)
		return a, cmd
	}
	if b.stage == plexPicker || b.stage == plexServers {
		count := len(b.choices)
		if b.stage == plexServers {
			count = len(b.servers)
		}
		switch key {
		case "up", "k":
			b.selected = max(0, b.selected-1)
			b.err = ""
		case "down", "j":
			b.selected = max(0, min(count-1, b.selected+1))
			b.err = ""
		case "enter":
			if b.stage == plexServers && count > 0 {
				server := b.servers[b.selected]
				b.serverIndex = b.selected
				ctx, gen := b.begin()
				return a, func() tea.Msg {
					p, choices, err := server.Libraries(ctx)
					return plexResult{generation: gen, profile: p, choices: choices, err: err}
				}
			}
			if count > 0 {
				p := b.pending
				p.Library = b.choices[b.selected]
				cmd := b.request(p)
				return a, cmd
			}
		case "esc", "h":
			b.err = ""
			if b.stage == plexPicker && len(b.servers) > 0 {
				b.stage = plexServers
				b.selected = b.serverIndex
			} else if b.stage == plexPicker && b.all != nil {
				b.stage = plexBrowse
			} else {
				b.stage = plexSetup
				b.servers = nil
			}
		}
		return a, nil
	}
	switch key {
	case "/":
		b.filtering = true
	case "esc":
		if b.query == "" {
			a.focus = model.FocusSidebar
			return a, nil
		}
		b.clearFilter()
	case "h":
		a.focus = model.FocusSidebar
	case "down", "j":
		b.list.Down()
	case "up", "k":
		b.list.Up()
	case "pgdown":
		b.list.Selected = max(0, min(len(b.list.Tracks)-1, b.list.Selected+10))
	case "pgup":
		b.list.Selected = max(0, b.list.Selected-10)

	}
	return a, nil
}

func (a App) plexView(w, h int) string {
	b := a.plex
	th := a.theme
	bright := lipgloss.NewStyle().Foreground(th.Fg).Bold(true)
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	panelW := min(w-2, 60)
	wrap := dim.Width(panelW)

	var lines []string
	add := func(s string) { lines = append(lines, strings.Split(s, "\n")...) }
	header := func(step int, title string) {
		add(accent.Render(fmt.Sprintf("%d / 3", step)) + "   " + bright.Render(title))
		if h >= 14 {
			add("")
		}
	}
	hints := func(s string) {
		if h >= 15 {
			add("")
		}
		add(wrap.Render(s))
	}
	if b.cancel != nil {
		if b.pin.ID != 0 {
			header(1, "Approve musicTUI")
			add(wrap.Render("Approve the code in your browser or visit plex.tv/link on your phone."))
			add("")
			add(lipgloss.PlaceHorizontal(panelW, lipgloss.Center, accent.Render(strings.Join(strings.Split(b.pin.Code, ""), "  "))))
			add("")
			add(wrap.Render("Once you approve, your servers will appear here."))
			hints("o  Open again    Esc  Cancel")
		} else {
			label := "Loading music…"
			switch b.stage {
			case plexSetup:
				if b.profile.Server == "" || b.linking {
					label = "Getting a sign-in code…"
				}
			case plexManual, plexServers:
				label = "Finding music libraries…"
			}
			add(accent.Render("◌  " + label))
			hints("Esc  Cancel")
		}
	} else {
		if b.err != "" {
			add(wrap.Foreground(th.Error).Render(b.err))
		}
		switch b.stage {
		case plexSetup:
			if h >= 18 && panelW >= 36 && b.err == "" {
				add(lipgloss.PlaceHorizontal(panelW, lipgloss.Center, components.SpectrumMark(th)))
				add("")
			}
			header(1, "Sign in with Plex")
			add(wrap.Render("Approve a code in your browser. Then pick your server and a music library."))
			if h >= 12 {
				add("")
			}
			add(accent.Render("› Enter") + "  " + bright.Render("Open Plex sign-in"))
			hints("m  Manual setup    Esc  Back")
			if h >= 16 {
				add("")
				add(wrap.Render("musicTUI saves access to your chosen server on this device."))
			}
		case plexManual:
			if b.password {
				header(2, "Paste your X-Plex-Token")
				add(wrap.Render("Plex Web → song → ⋯ → Get Info → View XML. Copy the value after X-Plex-Token= in the address bar."))
				value := strings.Repeat("•", min(24, len(b.token)))
				if value == "" {
					if b.profile.Token != "" && b.profile.Server == b.server {
						value = "Enter to reuse saved token"
					} else if os.Getenv("MUSICTUI_PLEX_TOKEN") != "" {
						value = "Enter to use environment token"
					}
				}
				add(accent.Render("› ") + bright.Render(value) + "▏")
				hints("Enter  Connect   Ctrl+O  Token help")
				if h >= 14 {
					add(wrap.Render("A pasted token is saved locally in plain text."))
				}
			} else {
				header(1, "Enter the server URL")
				add(wrap.Render("Use the HTTPS address of your Plex server. Leave out /web and anything after it."))
				value := b.server
				if value == "" {
					value = "https://plex.example.com"
				}
				add(accent.Render("› ") + bright.Render(ansi.TruncateLeft(value, max(0, lipgloss.Width(value)-panelW+4), "")) + "▏")
				add(wrap.Render("HTTP exposes your token. Use it only on a trusted LAN."))
				hints("Enter  Continue    Ctrl+U  Clear")
			}
		case plexServers, plexPicker:
			servers := b.stage == plexServers
			count := len(b.choices)
			if servers {
				header(2, "Choose your server")
				count = len(b.servers)
				if h >= 12 {
					add(wrap.Render("musicTUI tries local HTTPS first."))
				}
			} else {
				header(3, "Choose your music")
				if h >= 12 {
					add(wrap.Render("Open a whole library or choose a folder below it."))
				}
			}
			add(dim.Render("↑ ↓  Choose    Enter  Open    Esc  Back"))
			rows := max(1, h-len(lines))
			start := max(0, b.selected-rows+1)
			for i := start; i < min(start+rows, count); i++ {
				var label string
				if servers {
					s := b.servers[i]
					label = s.Name
					if !s.Owned {
						label += "  ·  Shared"
					}
				} else {
					l := b.choices[i]
					label = l.Title
					if l.Folder != "" {
						label = "  ↳ " + l.Folder
					}
				}
				label = ansi.Truncate(label, panelW-3, "…")
				if i == b.selected {
					add(accent.Render("› " + label))
				} else {
					add(dim.Render("  " + label))
				}
			}
		case plexBrowse:
			title := b.profile.Library.Label()
			if b.filtering || b.query != "" {
				title = "/ " + b.query
				if b.filtering {
					title += "▏"
				}
			}
			b.list.PlayingTrackID = a.library.PlayingTrackID
			hint := components.TrackHints(th, w)
			if b.filtering {
				hint = "Enter  Done   Esc  Clear"
			}
			if len(b.list.Tracks) == 0 {
				return " " + accent.Render(ansi.Truncate(title, w-2, "…")) + "\n " + dim.Render("No matches · Esc to clear")
			}
			return b.list.TrackTable(th, w, h, title, hint)
		}
	}
	content := lipgloss.NewStyle().Width(panelW).MaxHeight(h).Render(strings.Join(lines, "\n"))
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, content)
}

func (a App) playPlex(t model.Track, fetchArt bool, start uint32) (tea.Cmd, error) {
	c := a.queuePlex
	if c == nil {
		return nil, errors.New("select a Plex library first")
	}
	url, token, err := c.Stream(t.PlexPart)
	if err != nil {
		return nil, err
	}
	var art tea.Cmd
	if fetchArt {
		art = plexCoverCmd(a.artwork, c, t.Album.ImageURL)
	}
	return art, a.engine.MixPlexAt(url, token, start, a.nextFade)
}

func plexCoverCmd(art *components.Artwork, c *plex.Client, path string) tea.Cmd {
	return func() tea.Msg {
		img, err := c.Cover(context.Background(), path)
		r := components.ArtworkResult{URL: path, Img: img}
		if err != nil {
			r.Err = "Cover unavailable"
		}
		return ArtworkLoadedMsg{Result: art.Prepare(r)}
	}
}
