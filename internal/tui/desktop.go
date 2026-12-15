// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI player adapter
// ## Date Created: 2026-12-12
// ## Description: Run the same message loop without a terminal renderer or idle animation timer.

//go:build musicgui

package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/iamteedoh/musicTUI/internal/audio"
	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/importbackend"
	"github.com/iamteedoh/musicTUI/internal/importcore/oauth"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/mpris"
	sp "github.com/iamteedoh/musicTUI/internal/spotify"
	"github.com/iamteedoh/musicTUI/internal/studio"
	"github.com/iamteedoh/musicTUI/internal/termcap"
	"github.com/iamteedoh/musicTUI/internal/theme"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
)

type Action struct {
	Op, Key, Text, Extra string
	Index, Value         int
	IDs                  []string
	Gains                config.Gains
	Bypass               bool
}
type Signal struct {
	Vocal             audio.Vocal
	Percussion        audio.Percussion
	Bands             audio.BandEnergy
	Bins              [audio.NumBins]float32
	Wave              [192][2]int16
	Beat, BPM, Energy float32
}
type Desktop struct {
	mix             mixIndex
	catalog         *studio.Catalog
	live            *broadcast
	a               App
	Covers          *covers
	program         *tea.Program
	done            chan error
	spectrum        atomic.Pointer[audio.SharedSpectrum]
	emit            func(string, any)
	page, queuePage int
	ready           bool
	volumeReactive  bool
	stopOutputWatch context.CancelFunc
	outputWatchers  sync.WaitGroup
	ytMu            sync.Mutex
	ytImportCfg     config.ImportConfig
	ytAuthCancel    context.CancelFunc
	ytAuthSeq       uint64
}

type ytGoogleCredsMsg struct {
	clientID     string
	clientSecret string
}

func NewDesktop(cfg config.Config, path, version string) *Desktop {
	a := newPlayer(cfg, path, version, termcap.Caps{})
	a.desktop = true
	a.startSession("musicGUI")
	a.onboard.Close()
	return &Desktop{a: a, Covers: newCovers(), done: make(chan error, 1), ytImportCfg: cfg.Import}
}
func (d *Desktop) Start(emit func(string, any)) {
	d.emit = emit
	dir, _ := config.ConfigDir()
	d.catalog, _ = studio.New(dir, func() { emit("subscriptions", true) })
	if d.catalog != nil {
		d.catalog.SetCookiesFrom(config.NormalizeCookiesBrowser(d.a.config.YTDLPCookiesFrom))
	}
	d.program = tea.NewProgram(d, tea.WithoutRenderer(), tea.WithInput(nil), tea.WithOutput(io.Discard), tea.WithoutSignalHandler())
	go func() {
		_, err := d.program.Run()
		d.stopBroadcast()
		if d.catalog != nil {
			d.catalog.Close()
		}
		if d.stopOutputWatch != nil {
			d.stopOutputWatch()
		}
		d.cancelYouTubeAuth()
		d.outputWatchers.Wait()
		a := d.a
		a.Close()
		if a.plex.cancel != nil {
			a.plex.cancel()
		}
		if a.authWaitCancel != nil {
			a.authWaitCancel()
		}
		if a.importEventsCancel != nil {
			a.importEventsCancel()
		}
		if err == nil {
			err = a.SaveSession()
		}
		d.done <- err
	}()
}
func (d *Desktop) Send(x Action)  { d.program.Send(x) }
func (d *Desktop) Close() error   { d.program.Quit(); return <-d.done }
func (d *Desktop) Init() tea.Cmd  { return d.a.initialize(false) }
func (d *Desktop) View() tea.View { return tea.View{} }

func (d *Desktop) Signal() Signal {
	var out Signal
	if s := d.spectrum.Load(); s != nil {
		f := s.Read()
		out.Bins = f.Magnitudes
		out.Bands = f.Bands
		out.Vocal = f.Vocal
		out.Percussion = f.Percussion
		out.Beat, out.BPM, out.Energy = f.BeatIntensity, f.BPM, f.Energy
		for i := range out.Wave {
			out.Wave[i] = f.Scope[i*f.ScopeSize/len(out.Wave)]
		}
	}
	return out
}

func (d *Desktop) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if d.a.mprisServer != nil {
		defer d.publishMedia()
	}
	if x, ok := msg.(Action); ok && x.Op == "media" {
		msg = directButton(mpris.MediaCommand(x.Key))
	}
	if level, ok := msg.(outputVolumeMsg); ok {
		if level.ctx.Err() == nil {
			d.emit("outputVolume", level.percent)
		}
		return d, nil
	}
	if creds, ok := msg.(ytGoogleCredsMsg); ok {
		d.a.config.Import.GoogleClientID = creds.clientID
		d.a.config.Import.GoogleClientSecret = creds.clientSecret
		d.syncYouTubeImportConfig(d.a.config.Import)
		spotifyID := d.a.config.SpotifyImportClientID()
		if creds.clientID != "" && creds.clientSecret != "" && spotifyID != "" && d.a.config.Import.SpotifyClientSecret != "" {
			if dir, err := config.ConfigDir(); err == nil && dir != "" {
				if c, err := importbackend.NewClient(
					filepath.Join(dir, "import"),
					oauth.GoogleConfig{ClientID: creds.clientID, ClientSecret: creds.clientSecret},
					oauth.SpotifyConfig{ClientID: spotifyID, ClientSecret: d.a.config.Import.SpotifyClientSecret},
				); err == nil {
					d.a.importClient = c
				}
			}
		}
		return d, nil
	}
	if ok, cmd := d.handleStream(msg); ok {
		d.syncOutputWatch()
		return d, cmd
	}
	if ok, cmd := d.handleMix(msg); ok {
		d.syncOutputWatch()
		return d, cmd
	}
	var m tea.Model
	var cmd tea.Cmd
	old := d.a
	if x, ok := msg.(Action); ok {
		switch x.Op {
		case "youtube":
			return d, d.youtubeShelf()
		case "ready":
			d.ready = true
			d.volumeReactive = x.Value != 0
		case "volumeReactive":
			d.volumeReactive = x.Value != 0
			d.syncOutputWatch()
			return d, nil
		case "page":
			d.page = max(0, x.Index)
		case "queuePage":
			d.queuePage = max(0, x.Index)
		case "view", "filter", "filterField", "search":
			d.page = 0
		}
		m, cmd = d.a.act(x)
	} else {
		m, cmd = d.a.Update(msg)
	}
	a := m.(App)
	if ev, ok := msg.(AudioEventMsg); ok && ev.Event.Kind == "position" {
		if fade := a.transition(); fade > 0 {
			a.nextFade = fade
			a.stepQueue(a.queue.Next)
			playing, more := a.playAt(a.queue.Index)
			a = playing.(App)
			cmd = tea.Batch(cmd, more)
			msg = nil // track changed, emit the new metadata as well
		}
	}
	d.a = a
	if a.config.Import != old.config.Import {
		d.syncYouTubeImportConfig(a.config.Import)
	}
	if !d.mix.matches(a.plex) {
		d.mix = mixIndex{}
	}
	if b := d.live; b != nil {
		if a.playback.IsPlaying || a.playback.Track != nil && !a.resumePending && (a.playback.Track != old.playback.Track || old.resumePending) {
			d.stopBroadcast()
		} else if b.engine != nil {
			if a.playback.Volume != old.playback.Volume {
				_ = b.engine.SetVolume(a.playback.Volume)
			}
			if a.config.ActiveEQ() != old.config.ActiveEQ() {
				_ = b.engine.SetEQ(a.config.ActiveEQ())
			}
		}
	}
	if d.catalog != nil && a.config.YTDLPCookiesFrom != old.config.YTDLPCookiesFrom {
		d.catalog.SetCookiesFrom(config.NormalizeCookiesBrowser(a.config.YTDLPCookiesFrom))
	}
	if d.live == nil {
		if sp := a.activeSpectrum(); sp != nil && sp != old.activeSpectrum() {
			d.spectrum.Store(sp)
		}
	}
	// Keep the user's current queue window stationary when they pick a track
	// that is already visible on this page. Only re-page if the active track
	// falls outside the visible page (e.g. session restore or crossing page bounds).
	if old.queue.Index != a.queue.Index || old.queue.Len() != a.queue.Len() {
		if a.queue.Len() == 0 {
			d.queuePage = 0
		} else if a.queue.Index >= 0 && (a.queue.Index < d.queuePage || a.queue.Index >= d.queuePage+pageSize) {
			d.queuePage = max(0, a.queue.Index-1)
		} else if d.queuePage >= a.queue.Len() {
			d.queuePage = max(0, a.queue.Len()-1)
		}
	}
	p, prior := a.activeLists(), old.activeLists()
	if old.view != a.view || prior.Mode != p.Mode || old.search.StatusTitle != a.search.StatusTitle {
		d.page = 0
	}
	if a.plexRestored && !old.plexRestored && a.view == model.ViewPlex {
		d.page = a.plex.list.Selected / pageSize * pageSize
	}
	if a.view == model.ViewPlaylists && (old.view != a.view || prior.Mode != p.Mode ||
		old.pls.selected != a.pls.selected || old.pls.restore && !a.pls.restore ||
		old.pendingPlaylist != a.pendingPlaylist || old.pendingSong != a.pendingSong) {
		selected := p.Selected
		if p.Mode == components.PlaylistModeTracks {
			selected = p.TrackSelected
		}
		d.page = max(0, selected) / pageSize * pageSize
	}
	if !d.ready {
		return d, cmd
	}
	d.syncOutputWatch()
	if x, ok := msg.(Action); ok && x.Op == "volume" {
		d.emit("volume", a.playback.Volume)
		return d, cmd
	}
	if ev, ok := msg.(AudioEventMsg); ok && ev.Event.Kind == "position" {
		if d.live == nil {
			d.emit("clock", a.playback.Position.Milliseconds())
		}
		return d, cmd
	}
	snapshot := d.snapshot()
	if x, ok := msg.(Action); ok && x.Op == "ready" {
		snapshot["Themes"] = desktopThemes()
	}
	d.emit("state", snapshot)
	return d, cmd
}

func keyMsg(key string) tea.KeyPressMsg {
	switch key {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEsc}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "ctrl+o":
		return tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl}
	}
	return tea.KeyPressMsg{Text: key}
}

func (a App) act(x Action) (tea.Model, tea.Cmd) {
	key := keyMsg(x.Key)
	i := x.Index
	if a.modal.Active {
		if x.Op != "modal" {
			return a, nil
		}
		if x.Key == "enter" {
			if a.modal.Kind == components.ModalPicker {
				if i < 0 || i >= len(a.modal.PickerItems) {
					return a, nil
				}
				a.modal.PickerSelected = i
			} else if a.modal.Kind == components.ModalInput {
				a.modal.Input1, a.modal.Input2 = x.Text, x.Extra
			}
		}
		return a.handleModalKey(key)
	}
	switch x.Op {
	case "view":
		a.onboard.Close()
		switch x.Key {
		case "plex":
			a.openPlex()
		case "liked":
			a.navigate(model.ViewLibrary)
		case "spotify":
			a.navigate(model.ViewSearch)
		case "lists", "plexLists":
			a.pls.selected = x.Key == "plexLists"
			a.openPlaylists()
		case "import":
			a.navigate(model.ViewImport)
		default:
			return a, nil
		}
		return a, a.onViewEnter()
	case "filter":
		if a.plex.stage == plexBrowse {
			a.openPlex()
			if x.Key == "clear" {
				a.plex.query = ""
				a.plex.filterField = plexFilterAll
			} else {
				a.plex.query = cleanLabel(x.Text)
				if x.Key != "" {
					a.plex.filterField = normalizePlexFilterField(x.Key)
				}
			}
			a.plex.filter()
		}
	case "filterField":
		if a.plex.stage == plexBrowse {
			a.openPlex()
			a.plex.filterField = normalizePlexFilterField(x.Key)
			a.plex.filter()
		}
	case "search":
		if a.search.Loading {
			return a, nil
		}
		a.navigate(model.ViewSearch)
		a.search.Clear()
		a.search.Query = x.Text
		a.search.CursorPos = len(x.Text)
		return a.handleSearchKey(keyMsg("enter"))
	case "more":
		if a.view == model.ViewLibrary && len(a.library.Tracks) > 0 {
			a.library.Selected = len(a.library.Tracks) - 1
			return a.handleLibraryKey(keyMsg("down"))
		}
		if a.view == model.ViewSearch && a.search.TotalItems() > 0 {
			a.search.SelectedResult = a.search.TotalItems() - 1
			return a.handleSearchKey(keyMsg("down"))
		}
	case "preview":
		if t := a.preview(); t != nil {
			return a.trackAction(x.Key, []model.Track{*t}, 0)
		}
	case "pick":
		if i >= 0 && i < len(a.plex.list.Tracks) {
			a.plex.list.Selected = i
			return a.trackAction(x.Key, a.plex.list.Tracks, i)
		}
	case "row":
		if i < 0 {
			return a, nil
		}
		a.focus = model.FocusContent
		p := a.activeLists()
		switch a.view {
		case model.ViewLibrary:
			if i >= len(a.library.Tracks) {
				return a, nil
			}
			a.library.Selected = i
		case model.ViewPlex:
			if i >= len(a.plex.list.Tracks) {
				return a, nil
			}
			a.plex.list.Selected = i
		case model.ViewSearch:
			if i < 0 || i >= a.search.TotalItems() {
				return a, nil
			}
			a.search.SelectedResult = i
			a.search.ResultsFocused = true
			if k, _ := a.search.SelectedItem(); k != "track" {
				return a.handleSearchKey(keyMsg("enter"))
			}
		case model.ViewPlaylists:
			if p.Mode == components.PlaylistModeList {
				if i < 0 || i >= len(p.Items) {
					return a, nil
				}
				p.Selected = i
				return a.handlePlaylistKey(key)
			}
			if i >= len(p.Tracks) {
				return a, nil
			}
			p.TrackSelected = i
			if x.Key == "d" || x.Key == "m" {
				return a.handlePlaylistKey(key)
			}
		default:
			return a, nil
		}
		if ts, j := a.selection(); j >= 0 && j < len(ts) {
			return a.trackAction(x.Key, ts, j)
		}
	case "list":
		if a.view == model.ViewPlaylists {
			return a.handlePlaylistKey(key)
		}
		if a.view == model.ViewSearch && x.Key == "esc" {
			return a.handleSearchKey(key)
		}
	case "queue":
		if x.Key == "clear" {
			a.clearQueue(false)
			return a, nil
		}
		if x.Key == "keep" {
			a.clearQueue(true)
			return a, nil
		}
		if x.Key == "u" {
			return a.handleRightKey(key)
		}
		if i < 0 || i >= a.queue.Len() {
			return a, nil
		}
		a.queueCursor = i
		if x.Key == "S" && a.queue.Tracks[i].PlexPart != "" && a.queuePlex != a.plex.client {
			a.notice("Reconnect to this Plex server first")
			return a, nil
		}
		return a.handleRightKey(key)
	case "transport":
		// Preserve the selected preview when starting playback with an empty queue.
		switch x.Key {
		case " ":
			return a.transportButton(mpris.CmdPlayPause)
		case "n":
			return a.transportButton(mpris.CmdNext)
		case "p":
			return a.transportButton(mpris.CmdPrevious)
		case "s", "r", "-", "+", "=", "[", "]", "{", "}", "\\":
		default:
			return a, nil
		}
		// These shortcuts must also work while a search field or provider wizard is open.
		view, focus, setup := a.view, a.focus, a.importsetup
		a.view, a.focus = model.ViewHome, model.FocusSidebar
		a.importsetup.Active = false
		result, cmd := a.handleKey(key)
		next := result.(App)
		next.view, next.focus, next.importsetup = view, focus, setup
		return next, cmd
	case "seek":
		cmd := a.seekTo(int64(x.Value))
		return a, cmd
	case "seekBy":
		cmd := a.seekBy(int64(x.Value))
		return a, cmd
	case "volume":
		a.setVolumeAll(x.Value)
	case "eq":
		for i, v := range x.Gains {
			a.config.Equalizer[i] = max(-12, min(12, v))
		}
		a.config.Bypass = x.Bypass
		a.applyEQAll()
	case "lyrics":
		if t := a.playback.Track; t != nil {
			cmd := a.prepareLyrics(*t)
			return a, cmd
		}
	case "setting":
		if x.Key == "theme" {
			if x.Text == "" {
				a.cycleTheme(1)
			} else if slices.Contains(theme.Options(), x.Text) {
				a.setTheme(x.Text)
			}
		} else if x.Key == "duplicates" {
			a.settings.Selected = 1
			a.changeSetting(1)
		} else if x.Key == "autoEnrichPlex" {
			a.config.NoAutoEnrichPlex = !a.config.NoAutoEnrichPlex
			saveErr := config.Save(a.config)
			stateLabel := "Off"
			if a.config.AutoEnrichPlexEnabled() {
				stateLabel = "On"
			}
			if saveErr != nil {
				a.notice("Auto-enrich edited Plex tracks · " + stateLabel + " (could not save config)")
			} else {
				a.notice("Auto-enrich edited Plex tracks · " + stateLabel)
			}
		} else if x.Key == "spotifyBackend" {
			if strings.EqualFold(strings.TrimSpace(x.Text), "soloist") || (x.Text == "" && !strings.EqualFold(strings.TrimSpace(a.config.Spotify.Backend), "soloist")) {
				a.config.Spotify.Backend = "soloist"
				a.notice("Spotify backend · Soloist (official lossless)")
			} else {
				a.config.Spotify.Backend = "librespot"
				a.notice("Spotify backend · librespot (built-in)")
			}
			_ = config.Save(a.config)
		} else if x.Key == "cookies" {
			next := config.NormalizeCookiesBrowser(x.Text)
			if x.Text == "__cycle__" {
				choices := config.CookiesBrowserChoices
				cur := config.NormalizeCookiesBrowser(a.config.YTDLPCookiesFrom)
				idx := 0
				for ci, c := range choices {
					if c == cur {
						idx = ci
						break
					}
				}
				next = choices[(idx+1)%len(choices)]
			}
			a.config.YTDLPCookiesFrom = next
			_ = config.Save(a.config)
			if next == "" {
				a.notice("Browser cookies disabled (anonymous public streams only)")
			} else {
				a.notice("Browser cookies · " + next + " (opt-in)")
			}
		}
	case "plex":
		a.openPlex()
		b := &a.plex
		if b.stage == plexManual && x.Key == "enter" {
			if b.password {
				b.token = x.Text
			} else {
				b.server = x.Text
			}
		}
		if i >= 0 && ((b.stage == plexPicker && i < len(b.choices)) || (b.stage == plexServers && i < len(b.servers))) {
			b.selected = i
		}
		return a.handlePlexKey(key)
	case "plexEdit":
		return a.submitDesktopPlexEdit(x.Text)
	case "login":
		if x.Key == "quick" {
			if a.authWaitCancel != nil {
				a.authWaitCancel()
				a.authWaitCancel = nil
			}
			a.config.Spotify.ClientID = sp.DefaultClientID
			_ = config.Save(a.config)
			a.auth = sp.NewAuth(sp.DefaultClientID)
			a.status = "Opening browser for quick Spotify sign-in (shared Client ID)..."
			return a, a.startInteractiveAuthCmd()
		}
		if x.Key == "enter" {
			if a.authWaitCancel != nil {
				a.authWaitCancel()
				a.authWaitCancel = nil
			}
			a.onboard.StartAtClientID(x.Text)
			m, cmd := a.handleOnboardKey(key)
			next := m.(App)
			if next.onboard.Active {
				next.status = next.onboard.Error
				next.onboard.Close()
			}
			return next, cmd
		}
		if x.Key == "o" {
			openBrowser("https://developer.spotify.com/dashboard")
			return a, nil
		}
		if a.auth != nil {
			if a.authWaitCancel != nil {
				a.authWaitCancel()
				a.authWaitCancel = nil
			}
			return a, a.startInteractiveAuthCmd()
		}
	case "import":
		a.navigate(model.ViewImport)
		if a.importsetup.Active {
			w := &a.importsetup
			if x.Key == "left" {
				w.Prev()
				return a, nil
			}
			if x.Key == "enter" {
				switch w.Step {
				case 5:
					w.GoogleClientID, w.GoogleClientSecret = x.Text, x.Extra
				case 6:
					w.SpotifyChoiceIdx = i
					w.SpotifyUseDedicated = i == 1
				case 8:
					w.SpotifyClientID, w.SpotifyClientSecret = x.Text, x.Extra
				}
			}
			return a.handleImportSetupKey(key)
		}
		return a.handleContentKey(key)
	}
	return a, nil
}

func (d *Desktop) publishMedia() {
	d.a.mprisServer.Update(d.mediaState())
}

func (d *Desktop) mediaState() mpris.State {
	if b := d.live; b != nil {
		return streamMediaState(b.item, b.list, b.playing, b.idle, b.position, d.a.playback.Volume)
	}
	return d.a.mediaState()
}

func (a App) noticeMessage() string {
	if time.Now().Before(a.noticeUntil) {
		return a.noticeText
	}
	if a.home.AppOwnerNotPremium {
		return "Spotify requires Premium on the developer app owner account."
	}
	return a.status
}

func (a App) importStatus() string {
	i := a.importv
	if i.Err != nil {
		return i.Err.Error()
	}
	if i.Stage == components.ImportStageImporting {
		return fmt.Sprintf("%s · %d / %d tracks", i.ProgressCurrentPlaylist, i.ProgressDone, i.ProgressTotal)
	}
	if i.Stage == components.ImportStageDone {
		return fmt.Sprintf("%d matched · %d unmatched · %d errors", i.Matched, i.Unmatched, i.Errors)
	}
	if i.Stage == components.ImportStageLibraryLoaded {
		return fmt.Sprintf("%d playlists available to import", len(i.Playlists))
	}
	return ""
}

func (d *Desktop) Discover(op, key string) studio.Result {
	if d.catalog == nil {
		return studio.Result{Error: "Cannot open the listening library"}
	}
	return d.catalog.Query(op, key)
}

func (d *Desktop) syncYouTubeImportConfig(cfg config.ImportConfig) {
	d.ytMu.Lock()
	d.ytImportCfg = cfg
	d.ytMu.Unlock()
}

func (d *Desktop) getYouTubeImportConfig() config.ImportConfig {
	d.ytMu.Lock()
	cfg := d.ytImportCfg
	d.ytMu.Unlock()
	return cfg
}

func (d *Desktop) cancelYouTubeAuth() {
	d.ytMu.Lock()
	cancel := d.ytAuthCancel
	d.ytAuthCancel = nil
	d.ytMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (d *Desktop) YouTubeAccount(op, payload string) YTAccountResult {
	cfg := d.getYouTubeImportConfig()
	pins := []studio.Item(nil)
	if d.catalog != nil {
		pins = d.catalog.Query("pins", "").Rows
	}
	switch op {
	case "status":
		return youtubeAccountStatus(cfg)
	case "saveCreds":
		var in struct {
			ClientID     string
			ClientSecret string
		}
		if json.Unmarshal([]byte(payload), &in) != nil {
			return YTAccountResult{Error: "Invalid Google credentials payload"}
		}
		fullCfg := config.Load()
		fullCfg.Import = cfg
		if err := saveGoogleCredentials(&fullCfg, in.ClientID, in.ClientSecret); err != nil {
			res := youtubeAccountStatus(cfg)
			res.Error = err.Error()
			return res
		}
		d.syncYouTubeImportConfig(fullCfg.Import)
		if d.program != nil {
			d.program.Send(ytGoogleCredsMsg{
				clientID:     fullCfg.Import.GoogleClientID,
				clientSecret: fullCfg.Import.GoogleClientSecret,
			})
		}
		return youtubeAccountStatus(fullCfg.Import)
	case "cancelAuth":
		d.cancelYouTubeAuth()
		return youtubeAccountStatus(cfg)
	case "disconnect":
		d.cancelYouTubeAuth()
		if client, err := googleOnlyClient(cfg); err == nil {
			if err := client.DeleteServiceToken("youtube"); err != nil {
				res := youtubeAccountStatus(cfg)
				res.Error = "Could not disconnect YouTube account: " + err.Error()
				return res
			}
		}
		return youtubeAccountStatus(cfg)
	case "auth":
		client, err := googleOnlyClient(cfg)
		if err != nil {
			res := youtubeAccountStatus(cfg)
			res.Error = err.Error()
			return res
		}
		d.cancelYouTubeAuth()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		d.ytMu.Lock()
		d.ytAuthSeq++
		seq := d.ytAuthSeq
		d.ytAuthCancel = cancel
		d.ytMu.Unlock()
		defer func() {
			cancel()
			d.ytMu.Lock()
			if d.ytAuthSeq == seq {
				d.ytAuthCancel = nil
			}
			d.ytMu.Unlock()
		}()
		if err := client.AuthYouTube(ctx); err != nil {
			msg, reauth := formatYouTubeAccountError(err)
			res := youtubeAccountStatus(cfg)
			res.Error = msg
			res.NeedsReauth = reauth
			return res
		}
		listCtx, listCancel := context.WithTimeout(ctx, 45*time.Second)
		defer listCancel()
		return listYouTubeAccountPlaylists(listCtx, cfg, pins)
	case "playlists":
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		return listYouTubeAccountPlaylists(ctx, cfg, pins)
	case "import":
		var selected []YTAccountPlaylist
		if json.Unmarshal([]byte(payload), &selected) != nil {
			res := youtubeAccountStatus(cfg)
			res.Error = "Invalid playlist selection"
			return res
		}
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		return importYouTubeAccountPlaylists(ctx, cfg, d.catalog, selected, func(done, total int, title string) {
			if d.emit != nil {
				d.emit("youtubeImportProgress", map[string]any{
					"Done":  done,
					"Total": total,
					"Title": title,
				})
			}
		})
	default:
		return YTAccountResult{Error: "Unknown YouTube account request"}
	}
}

func (d *Desktop) youtubeShelf() tea.Cmd {
	client := d.a.importClient
	cfg := d.a.config.Import
	return func() tea.Msg {
		// The playlist shelf needs only the user's existing read-only Google grant.
		// Do not require Spotify credentials or start a browser authorization flow.
		if client == nil && cfg.GoogleClientID != "" && cfg.GoogleClientSecret != "" {
			if dir, err := config.ConfigDir(); err == nil && dir != "" {
				client, _ = importbackend.NewClient(filepath.Join(dir, "import"), oauth.GoogleConfig{ClientID: cfg.GoogleClientID, ClientSecret: cfg.GoogleClientSecret}, oauth.SpotifyConfig{})
			}
		}
		if client == nil {
			d.emit("youtubePlaylists", []studio.Item{})
			return nil
		}
		ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		lists, err := client.YouTubePlaylists(ctx)
		if err != nil {
			d.emit("notice", "Could not refresh your YouTube playlists")
			return nil
		}
		var rows []studio.Item
		for _, p := range lists {
			if studio.YouTubePlaylistURL(p.ID) != "" {
				rows = append(rows, studio.Item{ID: p.ID, Title: p.Name, Detail: fmt.Sprintf("%d videos", p.TrackCount), Kind: "playlist"})
			}
		}
		d.emit("youtubePlaylists", rows)
		return nil
	}
}
