// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI streaming studio
// ## Date Created: 2026-12-13
// ## Description: Radio, Podcasts (with Episode Notes & offline downloads), YouTube Music (+ import guide), SoundCloud, iHeartRadio, Pandora, TIDAL, and native streaming transport.

package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"math/rand/v2"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
	"github.com/iamteedoh/musicTUI/internal/audio"
	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/importbackend"
	"github.com/iamteedoh/musicTUI/internal/importcore/oauth"
	"github.com/iamteedoh/musicTUI/internal/lyrics"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/studio"
	"github.com/iamteedoh/musicTUI/internal/theme"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
)

// tuiStreamList mirrors musicGUI's streamList so streaming playback never
// overwrites the saved Plex/Spotify queue.
type tuiStreamList struct {
	tracks []studio.Selection
	at     int
	repeat model.RepeatMode
}

func (q tuiStreamList) next(step int, automatic bool) (int, bool) {
	if len(q.tracks) == 0 {
		return 0, false
	}
	if automatic && q.repeat == model.RepeatTrack {
		return q.at, true
	}
	i := q.at + step
	if q.repeat == model.RepeatContext {
		i = (i + len(q.tracks)) % len(q.tracks)
	}
	return i, i >= 0 && i < len(q.tracks)
}

func (q tuiStreamList) music() bool {
	if len(q.tracks) == 0 || q.at < 0 || q.at >= len(q.tracks) {
		return false
	}
	return q.tracks[q.at].Streaming()
}

type tuiStreamInput struct {
	id     string
	pipe   *os.File
	ctx    context.Context
	cancel context.CancelFunc
	done   chan error
}

type tuiBroadcast struct {
	ctx       context.Context
	lyrics    components.Lyrics
	next      *tuiStreamInput
	list      tuiStreamList
	item      studio.Item
	engine    *audio.Engine
	cancel    context.CancelFunc
	events    chan audio.Event
	position  int64
	posAt     time.Time
	playing   bool
	buffering bool
	retried   bool
	idle      string
}

func (b *tuiBroadcast) discardNext() {
	if in := b.next; in != nil {
		in.cancel()
		in.pipe.Close()
		b.next = nil
	}
}

func (b *tuiBroadcast) close() {
	b.discardNext()
	if b.cancel != nil {
		b.cancel()
	}
	if b.engine != nil {
		b.engine.Close()
		b.engine = nil
	}
}

func (b *tuiBroadcast) complete(e audio.Event) bool {
	if e.Kind != "end_of_track" {
		return false
	}
	if b.item.MS == 0 {
		return e.Error == ""
	}
	return b.item.MS-e.PositionMs <= 1500
}

func (b *tuiBroadcast) livePositionMs() int64 {
	pos := b.position
	if b.playing && !b.posAt.IsZero() {
		delta := min(int64(220), time.Since(b.posAt).Milliseconds())
		if delta > 0 {
			pos += delta
		}
		if b.item.MS > 0 && pos > b.item.MS {
			pos = b.item.MS
		}
	}
	return pos
}

// Bubble Tea messages for studio & streaming
type tuiStreamEventMsg struct {
	source *tuiBroadcast
	event  audio.Event
}

type tuiStreamLyricsMsg struct {
	source *tuiBroadcast
	result *lyrics.Result
	err    error
}

type tuiStudioResultMsg struct {
	serial int
	view   model.View
	op     string
	key    string
	label  string
	auto   bool
	result studio.Result
}

type tuiStudioActionMsg struct {
	op     string
	id     string
	result studio.Result
}

type tuiYTShelfMsg struct {
	pins  []studio.Item
	lists []studio.Item
	err   string
}

type tuiYTImportDoneMsg struct {
	reqID  int
	result studio.Result
	tracks []studio.Item
	saved  studio.Item
	err    string
	access bool
}

// ytImportGuide implements musicGUI's 3-mode YouTube Music import guide in TUI.
type ytImportGuide struct {
	active  bool
	reqID   int
	mode    int // 0=Playlist URL, 1=Song links, 2=Takeout CSV path
	field   int // 0=input (URL/links/csv path), 1=title (optional for playlist)
	input   string
	title   string
	busy    bool
	status  string
	access  bool
	saved   *studio.Item
	samples []studio.Item
}

// tuiStudio holds all studio discovery views + active native streaming state.
// Stored as a pointer on App so state survives Bubble Tea value copies.
type tuiStudio struct {
	catalog *studio.Catalog
	live    *tuiBroadcast

	serial int
	// Per-view search queries
	queries map[model.View]string
	typing  bool

	// Current view listing state
	rows     []studio.Item
	cursor   int
	loading  bool
	err      string
	label    string
	access   bool
	lastOp   string
	lastKey  string
	lastAuto bool

	// Podcasts navigation stack
	podMode        string // "library", "discover", "files", "episodes"
	podFeed        *studio.Item
	previewItem    *studio.Item
	previewSamples []studio.Item
	previewBusy    bool
	previewErr     string
	episodeView    *studio.Item
	notesScroll    int
	pending        map[string]bool

	// YouTube Music shelf + import guide
	ytPins       []studio.Item
	ytLists      []studio.Item
	ytShowingRes bool
	ytPlaylistID string
	ytGuide      ytImportGuide
	ytGuideSeq   int

	// Output volume watcher (Linux pactl/wpctl)
	outputVol   int
	stopWatch   context.CancelFunc
	watchEvents chan outputVolumeMsg
}

func newTUIStudio() *tuiStudio {
	return &tuiStudio{
		queries:     map[model.View]string{},
		podMode:     "library",
		pending:     map[string]bool{},
		outputVol:   100,
		watchEvents: make(chan outputVolumeMsg, 8),
	}
}

func (s *tuiStudio) ensureCatalog() *studio.Catalog {
	if s.catalog != nil {
		return s.catalog
	}
	dir, err := config.ConfigDir()
	if err != nil || dir == "" {
		return nil
	}
	cat, err := studio.New(dir, nil)
	if err == nil {
		s.catalog = cat
	}
	return s.catalog
}

func (s *tuiStudio) close() {
	if s == nil {
		return
	}
	if s.live != nil {
		s.live.close()
		s.live = nil
	}
	if s.stopWatch != nil {
		s.stopWatch()
		s.stopWatch = nil
	}
	if s.catalog != nil {
		s.catalog.Close()
		s.catalog = nil
	}
}

func (s *tuiStudio) stopBroadcast(a *App) {
	if s == nil || s.live == nil {
		return
	}
	s.live.close()
	s.live = nil
	a.previewURL = ""
	a.previewTarget = ""
	if a.queue.IsEmpty() {
		a.queueCursor = 0
	} else {
		a.queueCursor = min(max(0, a.queue.Index), a.queue.Len()-1)
	}
	if a.engine != nil {
		a.viz.SetSpectrum(a.engine.Spectrum)
	} else {
		a.viz.SetSpectrum(nil)
	}
}

func studioCoverCmd(cat *studio.Catalog, path string) tea.Cmd {
	if cat == nil || path == "" {
		return nil
	}
	return func() tea.Msg {
		img, err := cat.ArtworkImage(context.Background(), path)
		r := components.ArtworkResult{URL: path, Img: img}
		if err != nil {
			r.Err = "Cover unavailable"
		}
		return ArtworkLoadedMsg{Result: r}
	}
}

func (s *tuiStudio) openStream(track studio.Selection, start int64) (*tuiStreamInput, error) {
	cat := s.ensureCatalog()
	if cat == nil {
		return nil, fmt.Errorf("listening library unavailable")
	}
	rd, wr, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	in := &tuiStreamInput{id: track.ID, pipe: rd, ctx: ctx, cancel: cancel, done: make(chan error, 1)}
	go func() { in.done <- cat.Decode(ctx, track, start, wr) }()
	return in, nil
}

func listenStreamEventsCmd(b *tuiBroadcast) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-b.events
		if !ok {
			return tuiStreamEventMsg{source: b, event: audio.Event{Kind: "stopped"}}
		}
		return tuiStreamEventMsg{source: b, event: ev}
	}
}

func fetchStreamLyricsCmd(b *tuiBroadcast) tea.Cmd {
	r := b.item
	if b.idle != "" || b.lyrics.Loading || r.Live || (r.Kind != "youtube" && r.Kind != "soundcloud") {
		return nil
	}
	b.lyrics.Loading = true
	b.lyrics.Error = ""
	b.lyrics.TrackID = r.ID
	ctx := b.ctx
	return func() tea.Msg {
		result, err := lyrics.FetchStream(ctx, r.Title, r.Detail, r.Album, int((r.MS+500)/1000))
		if ctx.Err() != nil {
			return nil
		}
		return tuiStreamLyricsMsg{source: b, result: result, err: err}
	}
}

func (s *tuiStudio) prepareNext(b *tuiBroadcast) {
	if b.next != nil || !b.playing || !b.list.music() || b.item.Live || b.item.MS <= 0 || b.item.MS-b.position > 25000 {
		return
	}
	i, ok := b.list.next(1, true)
	if ok && !b.list.tracks[i].Live {
		b.next, _ = s.openStream(b.list.tracks[i], 0)
	}
}

func (a *App) pauseLocalMusic() {
	if a.engine != nil && a.playback.Track != nil && !a.resumePending {
		_ = a.engine.Stop()
		a.playback.IsPlaying = false
		a.resumePending = true
		a.positionAt = time.Time{}
	}
}

func (a *App) tuneStream(list tuiStreamList, start int64) tea.Cmd {
	s := a.studio
	if list.at < 0 || list.at >= len(list.tracks) {
		a.notice("Search again to refresh this selection")
		return nil
	}
	track := list.tracks[list.at]
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		a.notice("Install FFmpeg to play streams")
		return nil
	}
	var in *tuiStreamInput
	if b := s.live; b != nil && b.next != nil && b.next.id == track.ID && start == 0 {
		select {
		case <-b.next.done:
			b.discardNext()
		default:
			in, b.next = b.next, nil
		}
	}
	if in == nil {
		var err error
		in, err = s.openStream(track, start)
		if err != nil {
			a.notice("Audio pipe unavailable")
			return nil
		}
	}
	defer in.pipe.Close()

	var captions components.Lyrics
	if b := s.live; b != nil && b.item.ID == track.ID && (b.lyrics.Synced || b.lyrics.PlainText != "") {
		captions = b.lyrics
		captions.Loading = false
	}
	engine := audio.NewEngine(a.bridgePath, "")
	engine.DesktopAnalysis = true
	_ = engine.SetVolume(a.playback.Volume)
	_ = engine.SetEQ(a.config.ActiveEQ())
	if err := engine.PlayPCM(in.pipe, uint32(start)); err != nil {
		in.cancel()
		engine.Close()
		a.notice("Cannot start the audio engine")
		return nil
	}
	s.stopBroadcast(a)
	a.pauseLocalMusic()

	evCh := make(chan audio.Event, 32)
	b := &tuiBroadcast{
		ctx:       in.ctx,
		lyrics:    captions,
		item:      track.Item,
		list:      list,
		cancel:    in.cancel,
		engine:    engine,
		events:    evCh,
		position:  start,
		buffering: true,
	}
	s.live = b
	a.viz.Reset()
	a.viz.SetTrack(track.ID)
	a.viz.SetSpectrum(engine.Spectrum)
	a.viz.Update(false)

	// Forward engine events + decoder exit errors identically to desktop_stream.go.
	go func() {
		defer close(evCh)
		for {
			select {
			case <-in.ctx.Done():
				return
			case e, ok := <-engine.Events():
				if !ok {
					return
				}
				switch e.Kind {
				case "end_of_track":
					if err := <-in.done; err != nil {
						e.Error = err.Error()
					}
					evCh <- e
					return
				case "error", "stopped":
					if e.Kind == "error" && e.Error == "No playable audio received" {
						timer := time.NewTimer(500 * time.Millisecond)
						select {
						case err := <-in.done:
							if err != nil {
								e.Error = err.Error()
							}
						case <-in.ctx.Done():
						case <-timer.C:
						}
						timer.Stop()
					} else {
						select {
						case err := <-in.done:
							if err != nil {
								e.Error = err.Error()
							}
						default:
						}
					}
					evCh <- e
					return
				default:
					evCh <- e
				}
			}
		}
	}()

	cmds := []tea.Cmd{listenStreamEventsCmd(b)}
	if track.Item.Art != "" {
		a.artwork.SetAlbumInfo(track.Item.Title, track.Item.Detail)
		if a.artwork.LoadURL(track.Item.Art) {
			if cmd := studioCoverCmd(s.ensureCatalog(), track.Item.Art); cmd != nil {
				cmds = append(cmds, cmd)
			}
		}
	} else {
		a.artwork.LoadURL("")
		a.artwork.SetAlbumInfo(track.Item.Title, track.Item.Detail)
	}
	if b.lyrics.TrackID == "" {
		if lcmd := fetchStreamLyricsCmd(b); lcmd != nil {
			cmds = append(cmds, lcmd)
		}
	}
	return tea.Batch(cmds...)
}

func (a *App) holdStream(b *tuiBroadcast, status string) {
	b.close()
	b.idle = status
	b.playing, b.buffering, b.lyrics.Loading = false, false, false
	a.viz.Update(false)
	a.viz.SetSpectrum(nil)
}

func (a *App) finishStream(b *tuiBroadcast, e audio.Event) tea.Cmd {
	if !b.list.music() || b.item.Live {
		a.studio.stopBroadcast(a)
		if e.Error != "" {
			a.notice(e.Error)
		} else if b.item.Live {
			a.notice("Live stream ended")
		}
		return nil
	}
	b.position = max(b.position, e.PositionMs)
	if b.complete(e) {
		b.position = 0
		i, ok := b.list.next(1, true)
		if !ok {
			a.holdStream(b, "Queue ended")
			return nil
		}
		list := b.list
		list.at = i
		cmd := a.tuneStream(list, 0)
		if cmd == nil {
			b.list, b.item, b.lyrics = list, list.tracks[i].Item, components.Lyrics{}
			a.holdStream(b, "Playback interrupted")
		}
		return cmd
	}
	if !b.retried && (b.playing || b.buffering) && !strings.Contains(strings.ToLower(e.Error), "restricted") {
		if cmd := a.tuneStream(b.list, b.position); cmd != nil {
			if a.studio.live != nil {
				a.studio.live.retried = true
			}
			return cmd
		}
	}
	status := "Playback interrupted"
	if strings.Contains(strings.ToLower(e.Error), "restricted") {
		status = "Track restricted"
	}
	a.holdStream(b, status)
	if e.Error != "" {
		a.notice(e.Error)
	}
	return nil
}

func (a *App) handleStreamEvent(msg tuiStreamEventMsg) tea.Cmd {
	b := a.studio.live
	if b == nil || msg.source != b || b.idle != "" {
		return nil
	}
	switch e := msg.event; e.Kind {
	case "position":
		b.position = e.PositionMs
		b.posAt = time.Now()
		a.studio.prepareNext(b)
		return listenStreamEventsCmd(b)
	case "playing", "paused":
		b.position = e.PositionMs
		b.posAt = time.Now()
		b.playing = e.Kind == "playing"
		b.buffering = false
		a.viz.Update(b.playing)
		if !b.playing {
			b.discardNext()
		}
		return listenStreamEventsCmd(b)
	case "end_of_track", "error", "stopped":
		return a.finishStream(b, e)
	}
	return listenStreamEventsCmd(b)
}

func (a *App) handleStreamLyrics(msg tuiStreamLyricsMsg) {
	b := a.studio.live
	if b == nil || msg.source != b || b.idle != "" {
		return
	}
	if msg.err != nil {
		b.lyrics.SetError(lyrics.UserMessage(msg.err))
	} else if b.lyrics.Synced && (msg.result == nil || !msg.result.Synced) {
		b.lyrics.Loading = false
	} else {
		b.lyrics.SetLyrics(msg.result, b.item.ID)
	}
}

func (a *App) streamTogglePlay() tea.Cmd {
	b := a.studio.live
	if b == nil {
		return nil
	}
	if b.idle != "" {
		return a.tuneStream(b.list, b.position)
	}
	if b.buffering {
		if b.retried {
			a.holdStream(b, "Playback interrupted")
		} else {
			a.studio.stopBroadcast(a)
		}
		return nil
	}
	if b.playing {
		_ = b.engine.Pause()
	} else {
		_ = b.engine.Resume()
	}
	return nil
}

func (a *App) streamSkip(step int) tea.Cmd {
	b := a.studio.live
	if b == nil {
		return nil
	}
	if !b.list.music() {
		a.studio.stopBroadcast(a)
		return nil
	}
	list := b.list
	if i, ok := list.next(step, false); ok {
		list.at = i
		return a.tuneStream(list, 0)
	}
	if step < 0 && !b.item.Live {
		return a.tuneStream(list, 0)
	}
	a.notice("End of streaming queue")
	return nil
}

func (a *App) streamSeek(ms int64) tea.Cmd {
	b := a.studio.live
	if b == nil || b.item.MS <= 0 {
		return nil
	}
	target := max(0, min(ms, b.item.MS-1))
	return a.tuneStream(b.list, target)
}

func (a *App) streamShuffle() {
	b := a.studio.live
	if b == nil || !b.list.music() {
		return
	}
	rest := b.list.tracks[b.list.at+1:]
	if len(rest) < 2 {
		a.notice("Queue at least two upcoming streams to shuffle")
		return
	}
	b.discardNext()
	rand.Shuffle(len(rest), func(i, j int) { rest[i], rest[j] = rest[j], rest[i] })
	a.notice(fmt.Sprintf("Shuffled %d upcoming streams", len(rest)))
}

func (a *App) streamCycleRepeat() {
	b := a.studio.live
	if b == nil || !b.list.music() {
		return
	}
	b.discardNext()
	b.list.repeat = b.list.repeat.Next()
	a.notice("Repeat " + strings.ToLower(b.list.repeat.String()))
}

func (a *App) streamSelect(idx int) tea.Cmd {
	b := a.studio.live
	if b == nil || idx < 0 || idx >= len(b.list.tracks) {
		return nil
	}
	list := b.list
	list.at = idx
	return a.tuneStream(list, 0)
}

func (a *App) streamDrop(idx int) {
	b := a.studio.live
	if b == nil || idx < 0 || idx >= len(b.list.tracks) || idx == b.list.at {
		return
	}
	b.discardNext()
	b.list.tracks = slices.Delete(b.list.tracks, idx, idx+1)
	if idx < b.list.at {
		b.list.at--
	}
	a.notice("Removed from streaming queue")
}

func isStudioView(v model.View) bool {
	switch v {
	case model.ViewRadio, model.ViewPodcasts, model.ViewYouTube, model.ViewSoundCloud, model.ViewIHeart, model.ViewPandora, model.ViewTidal:
		return true
	}
	return false
}

func isNativeStreamView(v model.View) bool {
	return v == model.ViewYouTube || v == model.ViewSoundCloud || v == model.ViewIHeart
}

func studioViewTitle(v model.View) string {
	switch v {
	case model.ViewRadio:
		return "Radio"
	case model.ViewPodcasts:
		return "Podcasts"
	case model.ViewYouTube:
		return "YouTube Music"
	case model.ViewSoundCloud:
		return "SoundCloud"
	case model.ViewIHeart:
		return "iHeartRadio"
	case model.ViewPandora:
		return "Pandora"
	case model.ViewTidal:
		return "TIDAL"
	default:
		return ""
	}
}

func (a *App) enterStudioView(v model.View) tea.Cmd {
	s := a.studio
	s.serial++
	s.typing = false
	s.previewItem = nil
	s.previewSamples = nil
	s.previewBusy = false
	s.previewErr = ""
	s.episodeView = nil
	s.notesScroll = 0
	s.cursor = 0
	s.err = ""
	s.access = false
	s.ytGuide.active = false
	s.ytShowingRes = false

	switch v {
	case model.ViewRadio:
		return a.studioLoad(v, "radio", s.queries[v], "", false)
	case model.ViewPodcasts:
		s.podMode = "library"
		return a.studioLoad(v, "library", "", "", false)
	case model.ViewYouTube:
		s.rows = nil
		s.loading = false
		return a.refreshYTShelf()
	default:
		s.rows = nil
		s.loading = false
		return nil
	}
}

func (a *App) studioLoad(view model.View, op, key, label string, auto bool) tea.Cmd {
	s := a.studio
	cat := s.ensureCatalog()
	if cat == nil {
		s.err = "Cannot open listening library"
		s.loading = false
		return nil
	}
	s.serial++
	tok := s.serial
	s.loading = true
	s.err = ""
	s.access = false
	s.rows = nil
	s.cursor = 0
	s.previewItem = nil
	s.episodeView = nil
	s.label = label
	s.lastOp = op
	s.lastKey = key
	s.lastAuto = auto
	if view == model.ViewPodcasts {
		s.podMode = op
	}
	if view == model.ViewYouTube && op != "pins" {
		s.ytShowingRes = true
		if op == "checkPlaylist" {
			s.ytPlaylistID = studio.PlaylistID(key)
		} else {
			s.ytPlaylistID = ""
		}
	}
	return func() tea.Msg {
		res := cat.Query(op, key)
		return tuiStudioResultMsg{serial: tok, view: view, op: op, key: key, label: label, auto: auto, result: res}
	}
}

func (a *App) refreshYTShelf() tea.Cmd {
	s := a.studio
	cat := s.ensureCatalog()
	client := a.importClient
	cfg := a.config.Import
	return func() tea.Msg {
		var msg tuiYTShelfMsg
		if cat != nil {
			res := cat.Query("pins", "")
			msg.pins = res.Rows
		}
		if client == nil && cfg.GoogleClientID != "" && cfg.GoogleClientSecret != "" {
			if dir, err := config.ConfigDir(); err == nil && dir != "" {
				client, _ = importbackend.NewClient(filepath.Join(dir, "import"), oauth.GoogleConfig{ClientID: cfg.GoogleClientID, ClientSecret: cfg.GoogleClientSecret}, oauth.SpotifyConfig{})
			}
		}
		if client != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if lists, err := client.YouTubePlaylists(ctx); err == nil {
				for _, p := range lists {
					if studio.YouTubePlaylistURL(p.ID) != "" {
						msg.lists = append(msg.lists, studio.Item{ID: p.ID, Title: p.Name, Detail: fmt.Sprintf("%d videos", p.TrackCount), Kind: "playlist"})
					}
				}
			}
		}
		return msg
	}
}

func (s *tuiStudio) ytShelfItems() []studio.Item {
	out := make([]studio.Item, 0, len(s.ytPins)+len(s.ytLists))
	seen := map[string]bool{}
	for _, p := range s.ytPins {
		out = append(out, p)
		seen[p.ID] = true
	}
	for _, l := range s.ytLists {
		if !seen[l.ID] {
			out = append(out, l)
		}
	}
	return out
}

func (a App) handleStudioResult(msg tuiStudioResultMsg) (tea.Model, tea.Cmd) {
	s := a.studio
	if msg.serial != s.serial || msg.view != a.view {
		return a, nil
	}
	if msg.op == "preview" {
		s.previewBusy = false
		if msg.result.Error != "" {
			s.previewErr = msg.result.Error
		} else if len(msg.result.Rows) > 0 {
			it := msg.result.Rows[0]
			s.previewItem = &it
			s.previewSamples = msg.result.Rows[1:]
		}
		return a, nil
	}
	s.loading = false
	s.rows = msg.result.Rows
	s.err = msg.result.Error
	s.access = msg.result.PlaylistAccess
	if msg.result.Focus != nil {
		f := *msg.result.Focus
		if msg.view == model.ViewPodcasts {
			s.podFeed = &f
		}
		if f.Title != "" && s.label == "" {
			s.label = f.Title
		}
	}
	if msg.op == "discover" && (strings.HasPrefix(strings.ToLower(msg.key), "http://") || strings.HasPrefix(strings.ToLower(msg.key), "https://")) && s.err == "" {
		s.queries[model.ViewPodcasts] = ""
		a.notice("RSS subscription saved")
		return a, a.studioLoad(model.ViewPodcasts, "library", "", "", false)
	}
	if msg.auto && len(s.rows) > 0 {
		return a.playStudioList(s.rows, 0)
	}
	return a, nil
}

func (a App) handleStudioActionResult(msg tuiStudioActionMsg) (tea.Model, tea.Cmd) {
	s := a.studio
	delete(s.pending, msg.id)
	if msg.result.Error != "" {
		a.notice(msg.result.Error)
		return a, nil
	}
	switch msg.op {
	case "download":
		a.notice("Episode saved for offline listening")
		a.markStudioSaved(msg.id, true)
	case "delete":
		a.notice("Removed offline download")
		a.markStudioSaved(msg.id, false)
		if a.view == model.ViewPodcasts && s.podMode == "files" {
			return a, a.studioLoad(model.ViewPodcasts, "files", "", "", false)
		}
	case "follow":
		a.notice("Subscribed to podcast")
		if a.view == model.ViewPodcasts {
			return a, a.studioLoad(model.ViewPodcasts, "library", "", "", false)
		}
	case "unfollow":
		a.notice("Unsubscribed from podcast")
		if a.view == model.ViewPodcasts {
			return a, a.studioLoad(model.ViewPodcasts, "library", "", "", false)
		}
	case "auto":
		a.notice("Toggled auto-download for latest episode")
		if a.view == model.ViewPodcasts {
			return a, a.studioLoad(model.ViewPodcasts, "library", "", "", false)
		}
	case "unpin":
		s.ytPins = msg.result.Rows
		a.notice("Removed from playlist shelf")
	case "pin":
		s.ytPins = msg.result.Rows
		a.notice("Saved to Your playlists")
	}
	return a, nil
}

func (a *App) markStudioSaved(id string, saved bool) {
	s := a.studio
	if s.episodeView != nil && s.episodeView.ID == id {
		s.episodeView.Saved = saved
	}
	for i := range s.rows {
		if s.rows[i].ID == id {
			s.rows[i].Saved = saved
		}
	}
	for i := range s.previewSamples {
		if s.previewSamples[i].ID == id {
			s.previewSamples[i].Saved = saved
		}
	}
}

func (a App) playStudioList(items []studio.Item, idx int) (tea.Model, tea.Cmd) {
	if idx < 0 || idx >= len(items) {
		return a, nil
	}
	cat := a.studio.ensureCatalog()
	if cat == nil {
		return a, nil
	}
	ids := make([]string, len(items))
	for i, it := range items {
		ids[i] = it.ID
	}
	sel := cat.Select(ids)
	if len(sel) == 0 {
		// Fall back to single item selection (e.g., radio or single episode)
		sel = cat.Select([]string{items[idx].ID})
		idx = 0
	}
	if len(sel) == 0 {
		a.notice("Refresh the search to play this item")
		return a, nil
	}
	cmd := a.tuneStream(tuiStreamList{tracks: sel, at: idx}, 0)
	if cmd != nil {
		a.navigate(model.ViewHome)
	}
	return a, cmd
}

func (a App) appendStudioTrack(item studio.Item) (tea.Model, tea.Cmd) {
	b := a.studio.live
	cat := a.studio.ensureCatalog()
	if b == nil || !b.list.music() || cat == nil {
		a.notice("Start a YouTube or SoundCloud stream first to build a streaming queue")
		return a, nil
	}
	sel := cat.Select([]string{item.ID})
	if len(sel) != 1 || !sel[0].Streaming() {
		a.notice("Cannot add this track. Refresh and try again")
		return a, nil
	}
	if len(b.list.tracks) >= 250 {
		a.notice("Streaming queue is full")
		return a, nil
	}
	b.discardNext()
	b.list.tracks = append(b.list.tracks, sel[0])
	a.notice("Added to streaming queue · " + item.Title)
	return a, nil
}

func (a App) handleStudioKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	s := a.studio
	key := msg.String()

	// YouTube Music Import Guide modal takes priority while active
	if s.ytGuide.active {
		return a.handleYTGuideKey(msg)
	}

	// Search / URL input typing mode
	if s.typing {
		switch key {
		case "esc":
			s.typing = false
			return a, nil
		case "enter":
			s.typing = false
			q := strings.TrimSpace(s.queries[a.view])
			if a.view == model.ViewPandora || a.view == model.ViewTidal {
				if q != "" {
					a.openExternalService(a.view, "search", q)
				}
				return a, nil
			}
			if a.view == model.ViewRadio {
				return a, a.studioLoad(a.view, "radio", q, "", false)
			}
			if a.view == model.ViewPodcasts {
				if q == "" {
					a.notice("Enter a podcast title or RSS URL")
					return a, nil
				}
				return a, a.studioLoad(a.view, "discover", q, "", false)
			}
			if q == "" {
				a.notice("Enter a search query or public link")
				return a, nil
			}
			if a.view == model.ViewYouTube {
				if pl := studio.PlaylistID(q); pl != "" && (strings.Contains(q, "/playlist") || !strings.Contains(q, "v=")) {
					return a, a.studioLoad(a.view, "checkPlaylist", q, "", false)
				}
			}
			op := "youtube"
			if a.view == model.ViewSoundCloud {
				op = "soundcloud"
			} else if a.view == model.ViewIHeart {
				op = "iheart"
			}
			auto := a.view != model.ViewIHeart && (strings.HasPrefix(strings.ToLower(q), "http://") || strings.HasPrefix(strings.ToLower(q), "https://")) && !strings.Contains(q, "/playlist") && !strings.Contains(q, "/sets/")
			return a, a.studioLoad(a.view, op, q, "", auto)
		default:
			cur := s.queries[a.view]
			editField(&cur, msg)
			s.queries[a.view] = cur
			return a, nil
		}
	}

	// Episode detail / notes reader view
	if s.episodeView != nil {
		ep := *s.episodeView
		switch key {
		case "esc", "h":
			s.episodeView = nil
			s.notesScroll = 0
		case "j", "down":
			s.notesScroll++
		case "k", "up":
			s.notesScroll = max(0, s.notesScroll-1)
		case "pgdown":
			s.notesScroll += 10
		case "pgup":
			s.notesScroll = max(0, s.notesScroll-10)
		case "enter", "p":
			return a.playStudioList([]studio.Item{ep}, 0)
		case "d":
			if !ep.Live && !s.pending[ep.ID] {
				op := "download"
				if ep.Saved {
					op = "delete"
				}
				return a, a.runStudioAction(op, ep.ID)
			}
		}
		return a, nil
	}

	// Show / Station detail preview
	if s.previewItem != nil {
		it := *s.previewItem
		switch key {
		case "esc", "h":
			s.previewItem = nil
			s.previewSamples = nil
			s.previewErr = ""
			s.cursor = 0
		case "j", "down":
			if len(s.previewSamples) > 0 {
				s.cursor = min(len(s.previewSamples)-1, s.cursor+1)
			}
		case "k", "up":
			s.cursor = max(0, s.cursor-1)
		case "enter":
			if it.Kind == "radio" {
				return a.playStudioList([]studio.Item{it}, 0)
			}
			if len(s.previewSamples) > 0 && s.cursor < len(s.previewSamples) {
				ep := s.previewSamples[s.cursor]
				s.episodeView = &ep
				s.notesScroll = 0
			} else if it.Saved {
				return a, a.studioLoad(model.ViewPodcasts, "episodes", it.ID, "", false)
			} else {
				return a, a.runStudioAction("follow", it.ID)
			}
		case "p":
			if it.Kind == "radio" {
				return a.playStudioList([]studio.Item{it}, 0)
			}
			if len(s.previewSamples) > 0 && s.cursor < len(s.previewSamples) {
				return a.playStudioList([]studio.Item{s.previewSamples[s.cursor]}, 0)
			}
		case "f":
			if it.Kind == "show" && !it.Saved {
				return a, a.runStudioAction("follow", it.ID)
			}
		}
		return a, nil
	}

	// Pandora / TIDAL web-service cards
	if a.view == model.ViewPandora || a.view == model.ViewTidal {
		switch key {
		case "/":
			s.typing = true
		case "enter", "o":
			a.openExternalService(a.view, "open", "")
		case "c":
			a.openExternalService(a.view, "library", "")
		case "esc", "h":
			a.focus = model.FocusSidebar
		}
		return a, nil
	}

	// Determine active rows (YouTube shelf vs search/playlist rows)
	rows := s.rows
	onYTShelf := a.view == model.ViewYouTube && !s.ytShowingRes
	if onYTShelf {
		rows = s.ytShelfItems()
	}

	switch key {
	case "/":
		s.typing = true
		return a, nil
	case "esc", "h":
		if a.view == model.ViewYouTube && s.ytShowingRes {
			s.serial++
			s.loading = false
			s.ytShowingRes = false
			s.rows = nil
			s.err = ""
			s.cursor = 0
			return a, nil
		}
		if a.view == model.ViewPodcasts && s.podMode == "episodes" {
			return a, a.studioLoad(model.ViewPodcasts, "library", "", "", false)
		}
		a.focus = model.FocusSidebar
		return a, nil
	case "j", "down":
		if len(rows) > 0 {
			s.cursor = min(len(rows)-1, s.cursor+1)
		}
	case "k", "up":
		s.cursor = max(0, s.cursor-1)
	case "pgdown":
		if len(rows) > 0 {
			s.cursor = min(len(rows)-1, s.cursor+10)
		}
	case "pgup":
		s.cursor = max(0, s.cursor-10)
	case "1":
		if a.view == model.ViewPodcasts {
			return a, a.studioLoad(model.ViewPodcasts, "library", "", "", false)
		}
	case "2":
		if a.view == model.ViewPodcasts {
			s.podMode = "discover"
			s.rows = nil
			s.err = ""
			s.loading = false
			s.typing = true
			return a, nil
		}
	case "3":
		if a.view == model.ViewPodcasts {
			return a, a.studioLoad(model.ViewPodcasts, "files", "", "", false)
		}
	case "i":
		if a.view == model.ViewYouTube {
			s.ytGuideSeq++
			s.ytGuide = ytImportGuide{active: true, reqID: s.ytGuideSeq}
			if s.ytPlaylistID != "" {
				s.ytGuide.input = studio.YouTubePlaylistURL(s.ytPlaylistID)
				s.ytGuide.title = s.label
			}
			return a, nil
		}
	case "R":
		if s.err != "" && s.lastOp != "" {
			return a, a.studioLoad(a.view, s.lastOp, s.lastKey, s.label, s.lastAuto)
		}
		if a.view == model.ViewYouTube && onYTShelf {
			return a, a.refreshYTShelf()
		}
		if a.view == model.ViewPodcasts && s.podFeed != nil && s.podMode == "episodes" {
			return a, a.studioLoad(model.ViewPodcasts, "refresh", s.podFeed.ID, "", false)
		}
	case "a":
		if isNativeStreamView(a.view) && !onYTShelf && s.cursor < len(rows) {
			return a.appendStudioTrack(rows[s.cursor])
		}
		if a.view == model.ViewPodcasts && s.podMode == "library" && s.cursor < len(rows) {
			return a, a.runStudioAction("auto", rows[s.cursor].ID)
		}
	case "A":
		if (a.view == model.ViewYouTube || a.view == model.ViewSoundCloud) && !onYTShelf && len(rows) > 0 {
			return a.playStudioList(rows, 0)
		}
	case "d":
		if a.view == model.ViewPodcasts && s.cursor < len(rows) {
			it := rows[s.cursor]
			if it.Kind == "episode" && !it.Live && !s.pending[it.ID] {
				op := "download"
				if it.Saved {
					op = "delete"
				}
				return a, a.runStudioAction(op, it.ID)
			}
			if it.Kind == "feed" {
				return a, a.runStudioAction("unfollow", it.ID)
			}
		}
		if onYTShelf && s.cursor < len(rows) {
			it := rows[s.cursor]
			if it.Detail == "Pinned" || it.Kind == "localPlaylist" {
				return a, a.runStudioAction("unpin", it.ID)
			}
		}
	case "f":
		if a.view == model.ViewPodcasts && s.cursor < len(rows) && rows[s.cursor].Kind == "show" {
			return a, a.runStudioAction("follow", rows[s.cursor].ID)
		}
	case "o":
		if a.view == model.ViewYouTube {
			if onYTShelf && s.cursor < len(rows) && rows[s.cursor].Kind != "localPlaylist" {
				if u := studio.YouTubePlaylistURL(rows[s.cursor].ID); u != "" {
					openBrowser(u)
				}
			} else if s.ytPlaylistID != "" {
				if u := studio.YouTubePlaylistURL(s.ytPlaylistID); u != "" {
					openBrowser(u)
				}
			}
		}
	case "S":
		if a.view == model.ViewYouTube && s.ytPlaylistID != "" && len(s.rows) > 0 {
			payload, _ := json.Marshal(struct{ Link, Title string }{studio.YouTubePlaylistURL(s.ytPlaylistID), s.label})
			return a, a.runStudioAction("pin", string(payload))
		}
	case "p":
		if s.cursor < len(rows) {
			it := rows[s.cursor]
			if onYTShelf {
				if it.Kind == "localPlaylist" {
					return a, a.studioLoad(model.ViewYouTube, "localPlaylist", it.ID, it.Title, true)
				}
				return a, a.studioLoad(model.ViewYouTube, "checkPlaylist", studio.YouTubePlaylistURL(it.ID), it.Title, true)
			}
			if it.Kind == "radio" || it.Kind == "episode" || it.Kind == "youtube" || it.Kind == "soundcloud" || it.Kind == "iheart" {
				return a.playStudioList(rows, s.cursor)
			}
		}
	case "enter":
		if s.cursor >= len(rows) {
			s.typing = true
			return a, nil
		}
		it := rows[s.cursor]
		if onYTShelf {
			if it.Kind == "localPlaylist" {
				return a, a.studioLoad(model.ViewYouTube, "localPlaylist", it.ID, it.Title, false)
			}
			return a, a.studioLoad(model.ViewYouTube, "checkPlaylist", studio.YouTubePlaylistURL(it.ID), it.Title, false)
		}
		switch it.Kind {
		case "feed":
			cp := it
			s.podFeed = &cp
			return a, a.studioLoad(model.ViewPodcasts, "episodes", it.ID, "", false)
		case "episode":
			// Open formatted Episode Notes & details (1:1 with musicGUI!)
			cp := it
			s.episodeView = &cp
			s.notesScroll = 0
			return a, nil
		case "show":
			return a, a.openStudioPreview(it)
		case "radio":
			return a.playStudioList(rows, s.cursor)
		default:
			return a.playStudioList(rows, s.cursor)
		}
	case "v":
		// In Radio, 'v' previews station info if not playing; otherwise global 'v' handles visualizer.
		if a.view == model.ViewRadio && s.cursor < len(rows) && a.playback.Track == nil && s.live == nil {
			return a, a.openStudioPreview(rows[s.cursor])
		}
	}
	return a, nil
}

func (a *App) openStudioPreview(it studio.Item) tea.Cmd {
	s := a.studio
	cat := s.ensureCatalog()
	cp := it
	s.previewItem = &cp
	s.previewSamples = nil
	s.previewErr = ""
	s.cursor = 0
	if cat == nil || (it.Kind != "show" && it.Site == "") {
		s.previewBusy = false
		return nil
	}
	s.serial++
	tok := s.serial
	s.previewBusy = true
	return func() tea.Msg {
		res := cat.Query("preview", it.ID)
		return tuiStudioResultMsg{serial: tok, view: a.view, op: "preview", key: it.ID, result: res}
	}
}

func (a *App) runStudioAction(op, id string) tea.Cmd {
	s := a.studio
	cat := s.ensureCatalog()
	if cat == nil {
		return nil
	}
	if op == "download" || op == "follow" {
		s.pending[id] = true
	}
	return func() tea.Msg {
		res := cat.Query(op, id)
		return tuiStudioActionMsg{op: op, id: id, result: res}
	}
}

func (a *App) openExternalService(v model.View, op, q string) {
	svc := "pandora"
	if v == model.ViewTidal {
		svc = "tidal"
	}
	u := studio.ServiceURL(svc, op, q)
	if u == "" {
		a.notice("Enter a search query first")
		return
	}
	a.studio.stopBroadcast(a)
	a.pauseLocalMusic()
	openBrowser(u)
	a.notice("Opened " + studioViewTitle(v) + " in browser")
}

func (a App) handleYTGuideKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	g := &a.studio.ytGuide
	key := msg.String()
	if g.busy {
		if key == "esc" {
			a.studio.ytGuideSeq++
			g.active = false
			g.busy = false
		}
		return a, nil
	}
	if g.saved != nil {
		switch key {
		case "enter":
			tracks := g.samples
			g.active = false
			g.saved = nil
			return a.playStudioList(tracks, 0)
		case "esc":
			g.active = false
			g.saved = nil
		}
		return a, nil
	}
	switch key {
	case "esc":
		g.active = false
		return a, nil
	case "tab":
		g.field = (g.field + 1) % 2
	case "ctrl+n", "f2":
		g.mode = (g.mode + 1) % 3
		g.status = ""
		g.access = false
	case "enter":
		in := strings.TrimSpace(g.input)
		title := strings.TrimSpace(g.title)
		if in == "" {
			switch g.mode {
			case 0:
				g.status = "Paste a YouTube Music playlist URL containing list="
			case 1:
				g.status = "Paste one or more YouTube song URLs (space or comma separated)"
			case 2:
				g.status = "Enter path to your Google Takeout *-videos.csv file"
			}
			return a, nil
		}
		if g.mode != 0 && title == "" {
			g.status = "Press Tab and enter a playlist name"
			g.field = 1
			return a, nil
		}
		a.studio.ytGuideSeq++
		reqID := a.studio.ytGuideSeq
		g.reqID = reqID
		g.busy = true
		g.status = "Checking available tracks…"
		g.access = false
		mode := g.mode
		cat := a.studio.ensureCatalog()
		return a, func() tea.Msg {
			if cat == nil {
				return tuiYTImportDoneMsg{reqID: reqID, err: "Listening library unavailable"}
			}
			if mode == 0 {
				check := cat.Query("checkPlaylist", in)
				if check.Error != "" {
					return tuiYTImportDoneMsg{reqID: reqID, err: check.Error, access: check.PlaylistAccess}
				}
				if len(check.Rows) == 0 {
					return tuiYTImportDoneMsg{reqID: reqID, err: "No available tracks were found."}
				}
				name := title
				if name == "" && check.Focus != nil {
					name = check.Focus.Title
				}
				payload, _ := json.Marshal(struct{ Link, Title string }{in, name})
				shelf := cat.Query("pin", string(payload))
				if shelf.Error != "" {
					return tuiYTImportDoneMsg{reqID: reqID, err: shelf.Error}
				}
				saved := studio.Item{Title: name, Kind: "playlist", Detail: fmt.Sprintf("%d tracks", len(check.Rows))}
				if len(shelf.Rows) > 0 {
					saved = shelf.Rows[0]
				}
				return tuiYTImportDoneMsg{reqID: reqID, result: shelf, tracks: check.Rows, saved: saved}
			}
			var rawText string
			if mode == 2 {
				path := in
				if strings.HasPrefix(path, "~/") {
					if home, err := os.UserHomeDir(); err == nil {
						path = filepath.Join(home, path[2:])
					}
				}
				data, err := os.ReadFile(path)
				if err != nil {
					return tuiYTImportDoneMsg{reqID: reqID, err: "Could not read CSV file: " + err.Error()}
				}
				rawText = string(data)
			} else {
				rawText = strings.NewReplacer(",", "\n", " ", "\n").Replace(in)
			}
			payload, _ := json.Marshal(struct{ Title, Text string }{title, rawText})
			shelf := cat.Query("importTracks", string(payload))
			if shelf.Error != "" {
				return tuiYTImportDoneMsg{reqID: reqID, err: shelf.Error}
			}
			if len(shelf.Rows) == 0 {
				return tuiYTImportDoneMsg{reqID: reqID, err: "Could not save local playlist"}
			}
			list := cat.Query("localPlaylist", shelf.Rows[0].ID)
			return tuiYTImportDoneMsg{reqID: reqID, result: shelf, tracks: list.Rows, saved: shelf.Rows[0]}
		}
	default:
		if g.field == 0 {
			editField(&g.input, msg)
		} else {
			editField(&g.title, msg)
		}
	}
	return a, nil
}

func (a App) handleYTImportDone(msg tuiYTImportDoneMsg) (tea.Model, tea.Cmd) {
	if msg.err == "" && len(msg.result.Rows) > 0 {
		a.studio.ytPins = msg.result.Rows
	}
	g := &a.studio.ytGuide
	if !g.active || msg.reqID != g.reqID {
		return a, nil
	}
	g.busy = false
	if msg.err != "" {
		g.status = msg.err
		g.access = msg.access
		return a, nil
	}
	saved := msg.saved
	g.saved = &saved
	g.samples = msg.tracks
	g.status = ""
	return a, nil
}

var (
	noteTimestampRe = regexp.MustCompile(`^(\(?\d{1,2}:\d{2}(?::\d{2})?\)?)(\s*[-–\x{2014}·]?\s+)(.+)$`)
	noteBulletRe    = regexp.MustCompile(`^(?:•|-|\*)\s+(.+)$`)
)

var (
	noteBlockTagRe = regexp.MustCompile(`(?i)</?(p|div|h[1-6]|blockquote|section|article)\b[^>]*>`)
	noteBreakTagRe = regexp.MustCompile(`(?i)<br\s*/?>`)
	noteListItemRe = regexp.MustCompile(`(?i)<li\b[^>]*>`)
	noteAnyTagRe   = regexp.MustCompile(`<[^>]+>`)
)

func cleanNotesHTML(raw string) string {
	s := strings.ReplaceAll(raw, "\r\n", "\n")
	if strings.Contains(s, "<") && strings.Contains(s, ">") {
		s = noteBreakTagRe.ReplaceAllString(s, "\n")
		s = noteListItemRe.ReplaceAllString(s, "\n- ")
		s = noteBlockTagRe.ReplaceAllString(s, "\n\n")
		s = noteAnyTagRe.ReplaceAllString(s, "")
	}
	return html.UnescapeString(s)
}

func formatEpisodeNotesTUI(th theme.Theme, raw string, width int) []string {
	raw = cleanNotesHTML(raw)
	if strings.TrimSpace(raw) == "" {
		return []string{lipgloss.NewStyle().Foreground(th.FgMuted).Italic(true).Render(" No episode notes were provided by the publisher.")}
	}
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	heading := lipgloss.NewStyle().Foreground(th.Fg).Bold(true)
	body := lipgloss.NewStyle().Foreground(th.FgDim)
	tsStyle := lipgloss.NewStyle().Foreground(th.Accent).Background(th.SurfaceBright).Bold(true)

	wrapW := max(20, width-4)
	blocks := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n\n")
	var out []string
	for bi, block := range blocks {
		block = strings.TrimSpace(block)
		if block == "" {
			continue
		}
		if bi > 0 && len(out) > 0 {
			out = append(out, "")
		}
		rawLines := strings.Split(block, "\n")
		for _, l := range rawLines {
			l = strings.TrimSpace(l)
			if l == "" {
				continue
			}
			if m := noteTimestampRe.FindStringSubmatch(l); m != nil {
				ts := strings.Trim(m[1], "()")
				rest := ansi.Wrap(m[3], max(12, wrapW-len(ts)-4), "")
				for j, part := range strings.Split(rest, "\n") {
					if j == 0 {
						out = append(out, " "+tsStyle.Render(" "+ts+" ")+"  "+body.Render(part))
					} else {
						out = append(out, " "+strings.Repeat(" ", len(ts)+4)+body.Render(part))
					}
				}
				continue
			}
			if m := noteBulletRe.FindStringSubmatch(l); m != nil {
				rest := ansi.Wrap(m[1], max(12, wrapW-3), "")
				for j, part := range strings.Split(rest, "\n") {
					if j == 0 {
						out = append(out, " "+accent.Render("•")+" "+body.Render(part))
					} else {
						out = append(out, "   "+body.Render(part))
					}
				}
				continue
			}
			if len(rawLines) == 1 && len(l) <= 64 && strings.HasSuffix(l, ":") {
				out = append(out, " "+heading.Render(strings.TrimSuffix(l, ":")))
				continue
			}
			for _, part := range strings.Split(ansi.Wrap(l, wrapW, ""), "\n") {
				out = append(out, " "+body.Render(part))
			}
		}
	}
	return out
}

func formatItemMS(ms int64, live bool) string {
	if live {
		return "LIVE"
	}
	if ms <= 0 {
		return ""
	}
	sec := ms / 1000
	if sec >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", sec/3600, (sec%3600)/60, sec%60)
	}
	return fmt.Sprintf("%d:%02d", sec/60, sec%60)
}

func (a App) studioView(w, h int) string {
	s := a.studio
	th := a.theme
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	bright := lipgloss.NewStyle().Foreground(th.Fg).Bold(true)
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	muted := lipgloss.NewStyle().Foreground(th.FgMuted)
	title := studioViewTitle(a.view)

	// YouTube Music Import Guide view
	if s.ytGuide.active {
		return a.ytGuideView(w, h)
	}

	// Episode detail & formatted Episode Notes reader
	if s.episodeView != nil {
		ep := *s.episodeView
		var head []string
		head = append(head, " "+accent.Render("← Esc Episodes")+"   "+bright.Render("Podcast Episode"))
		head = append(head, " "+muted.Render(strings.Repeat("─", max(10, w-2))))
		head = append(head, " "+bright.Render(ansi.Truncate(ep.Title, w-2, "…")))
		meta := []string{ep.Detail}
		if ep.Published != "" {
			meta = append(meta, ep.Published)
		}
		if dur := formatItemMS(ep.MS, ep.Live); dur != "" {
			meta = append(meta, dur)
		}
		if ep.Saved {
			meta = append(meta, "Saved offline")
		}
		head = append(head, " "+dim.Render(ansi.Truncate(strings.Join(meta, " · "), w-2, "…")))
		dlHint := "d Download"
		if ep.Saved {
			dlHint = "d Remove download"
		} else if s.pending[ep.ID] {
			dlHint = "◌ Saving…"
		}
		if ep.Live {
			dlHint = ""
		}
		head = append(head, " "+accent.Render("Enter Play episode")+"   "+dim.Render(dlHint+"   ↑↓ Scroll notes"), "")
		head = append(head, " "+muted.Render("EPISODE NOTES"))

		notes := formatEpisodeNotesTUI(th, ep.About, w)
		avail := max(3, h-len(head))
		start := min(s.notesScroll, max(0, len(notes)-avail))
		end := min(len(notes), start+avail)
		head = append(head, notes[start:end]...)
		return strings.Join(head, "\n")
	}

	// Show / Station detail preview
	if s.previewItem != nil {
		it := *s.previewItem
		var lines []string
		lines = append(lines, " "+accent.Render("← Esc Results")+"   "+bright.Render(title))
		lines = append(lines, " "+muted.Render(strings.Repeat("─", max(10, w-2))))
		lines = append(lines, " "+bright.Render(ansi.Truncate(it.Title, w-2, "…")))
		sub := it.Publisher
		if it.Kind == "radio" {
			sub = it.Location
			if it.Format != "" {
				sub += " · " + it.Format
			}
		} else if it.Count > 0 {
			sub += fmt.Sprintf(" · %d episodes", it.Count)
		}
		if sub != "" {
			lines = append(lines, " "+dim.Render(ansi.Truncate(sub, w-2, "…")))
		}
		if it.Genres != "" {
			lines = append(lines, " "+muted.Render(ansi.Truncate(it.Genres, w-2, "…")))
		}
		if it.Kind == "radio" {
			lines = append(lines, "", " "+accent.Render("Enter Listen live"))
		} else if it.Saved {
			lines = append(lines, "", " "+accent.Render("Enter Open episodes"))
		} else {
			lines = append(lines, "", " "+accent.Render("f Subscribe")+"   "+dim.Render("Enter Episode notes   p Play sample"))
		}
		if s.previewBusy {
			lines = append(lines, "", " "+accent.Render("◌ Loading details…"))
		} else if s.previewErr != "" {
			lines = append(lines, "", " "+lipgloss.NewStyle().Foreground(th.Error).Render(s.previewErr))
		} else if it.About != "" {
			lines = append(lines, "")
			notes := formatEpisodeNotesTUI(th, it.About, w)
			lines = append(lines, notes[:min(len(notes), 5)]...)
		}
		if len(s.previewSamples) > 0 {
			lines = append(lines, "", " "+muted.Render("RECENT EPISODES"))
			for i, ep := range s.previewSamples {
				prefix := "   "
				st := lipgloss.NewStyle().Foreground(th.Fg)
				if i == s.cursor {
					prefix = " › "
					c := th.Controls()
					st = lipgloss.NewStyle().Foreground(c.RowFg).Background(c.RowBg).Bold(true)
				}
				dur := formatItemMS(ep.MS, ep.Live)
				lines = append(lines, st.Render(prefix+ansi.Truncate(ep.Title, max(10, w-14), "…"))+"  "+dim.Render(dur))
			}
		}
		return strings.Join(lines, "\n")
	}

	// Pandora / TIDAL service launcher view
	if a.view == model.ViewPandora || a.view == model.ViewTidal {
		extra := "Sign in in your browser to access your collection."
		if a.view == model.ViewTidal {
			extra = "TIDAL opens in your system browser (DRM playback is restricted on Linux webviews)."
		}
		q := s.queries[a.view]
		searchBox := dim.Render("/ Search " + title)
		if s.typing {
			searchBox = accent.Render("/ " + q + "▏")
		} else if q != "" {
			searchBox = bright.Render("/ " + q)
		}
		lines := []string{
			" " + accent.Render("◈  "+title),
			" " + muted.Render(strings.Repeat("─", max(10, w-2))),
			"",
			" " + dim.Render(extra),
			"",
			" " + searchBox,
			"",
			" " + accent.Render("Enter / o  Open player") + "     " + dim.Render("c  Collection     /  Search in browser"),
		}
		return strings.Join(lines, "\n")
	}

	var lines []string
	// Header toolbar
	rightTools := ""
	switch a.view {
	case model.ViewPodcasts:
		tab := func(id, num, lbl string) string {
			if s.podMode == id {
				return lipgloss.NewStyle().Foreground(th.Bg).Background(th.Accent).Bold(true).Render(" " + num + " " + lbl + " ")
			}
			return dim.Render(" " + num + " " + lbl + " ")
		}
		rightTools = tab("library", "1", "My shows") + " " + tab("discover", "2", "Discover") + " " + tab("files", "3", "Downloads")
	case model.ViewYouTube:
		rightTools = accent.Render("i Import guide") + "  " + dim.Render("R Refresh")
	case model.ViewRadio:
		rightTools = dim.Render("/ Search or URL   Enter Listen live")
	default:
		rightTools = dim.Render("/ Search   Enter Play   A Play all")
	}
	lines = append(lines, components.StatusBar(" "+accent.Render(title), rightTools+" ", w, th))
	lines = append(lines, " "+muted.Render(strings.Repeat("─", max(10, w-2))))

	// Search bar line
	hint := "Search or paste URL"
	switch a.view {
	case model.ViewRadio:
		hint = "Station, genre or public stream URL"
	case model.ViewPodcasts:
		hint = "Podcast title or RSS feed URL"
	case model.ViewYouTube:
		hint = "Song, artist or YouTube / playlist URL"
	case model.ViewSoundCloud:
		hint = "Song, artist or SoundCloud link"
	case model.ViewIHeart:
		hint = "Station, genre or city"
	}
	q := s.queries[a.view]
	if s.typing {
		lines = append(lines, " "+accent.Render("⌕ "+q+"▏")+"   "+muted.Render("Enter search · Esc cancel"))
	} else if q != "" {
		lines = append(lines, " "+bright.Render("⌕ "+q)+"   "+muted.Render("/ edit"))
	} else {
		lines = append(lines, " "+muted.Render("⌕ / "+hint))
	}

	// Sub-header & rows
	onYTShelf := a.view == model.ViewYouTube && !s.ytShowingRes
	rows := s.rows
	if onYTShelf {
		rows = s.ytShelfItems()
		lines = append(lines, "", " "+muted.Render("YOUR PLAYLISTS  ·  Enter open · p play · i import guide · d remove"))
	} else if s.label != "" {
		extra := ""
		if a.view == model.ViewYouTube && s.ytPlaylistID != "" {
			extra = "   S Save playlist   o Open in browser"
		}
		lines = append(lines, "", " "+accent.Render(ansi.Truncate(s.label, max(12, w-len(extra)-4), "…"))+muted.Render(extra))
	} else if a.view == model.ViewPodcasts && s.podMode == "episodes" && s.podFeed != nil {
		lines = append(lines, "", " "+bright.Render(ansi.Truncate(s.podFeed.Title, w-20, "…"))+"   "+dim.Render("Esc Shows   R Refresh"))
	} else if a.view == model.ViewRadio {
		sub := "Radio Browser · Popular worldwide"
		if q != "" {
			sub = "Radio Browser · Search results"
		}
		lines = append(lines, "", " "+muted.Render(sub))
	} else if a.view == model.ViewPodcasts && s.podMode == "library" {
		lines = append(lines, "", " "+muted.Render("SUBSCRIPTIONS  ·  Enter episodes · a toggle auto-download · d unsubscribe"))
	} else if a.view == model.ViewPodcasts && s.podMode == "files" {
		lines = append(lines, "", " "+muted.Render("OFFLINE DOWNLOADS  ·  Enter notes · p play · d delete"))
	}

	if s.loading {
		lines = append(lines, "", " "+accent.Render("◌  Loading…"))
		return strings.Join(lines, "\n")
	}
	if s.err != "" {
		lines = append(lines, "", " "+lipgloss.NewStyle().Foreground(th.Error).Render("✗ "+s.err))
		if s.access {
			lines = append(lines, " "+dim.Render("If you own this playlist: Edit playlist → Privacy → Unlisted → Save, then press R to retry (or o to open in browser)."))
		} else {
			lines = append(lines, " "+dim.Render("Press R to retry or / to search again."))
		}
		return strings.Join(lines, "\n")
	}
	if len(rows) == 0 {
		empty := "Press / to search."
		if onYTShelf {
			empty = "No saved playlists yet. Press / to search YouTube Music, or press i for the Import guide."
		} else if a.view == model.ViewPodcasts && s.podMode == "library" {
			empty = "No podcast subscriptions yet. Press / to search or paste an RSS feed URL."
		} else if a.view == model.ViewPodcasts && s.podMode == "files" {
			empty = "No offline episodes downloaded yet. Press d on an episode to save it."
		}
		lines = append(lines, "", " "+dim.Render(empty))
		return strings.Join(lines, "\n")
	}

	// Render scrollable list
	listH := max(1, h-len(lines)-2)
	start := components.PageStart(s.cursor, listH)
	streamID := ""
	if s.live != nil {
		streamID = s.live.item.ID
	}
	for i := start; i < min(len(rows), start+listH); i++ {
		it := rows[i]
		marker := "  "
		if it.ID == streamID && streamID != "" {
			marker = "▶ "
		}
		selected := i == s.cursor && a.focus == model.FocusContent
		if selected {
			marker = "› "
		}
		right := formatItemMS(it.MS, it.Live)
		if it.Kind == "feed" {
			if it.Auto {
				right = "Auto ON"
			} else {
				right = "Auto off"
			}
		} else if it.Kind == "episode" && it.Saved {
			right = "↓ " + right
		} else if s.pending[it.ID] {
			right = "Saving…"
		} else if it.Kind == "show" && it.Saved {
			right = "Subscribed"
		}
		rightW := lipgloss.Width(right) + 2
		avail := max(16, w-4-rightW)
		titleW := avail * 56 / 100
		subW := avail - titleW - 2
		sub := it.Detail
		if it.Album != "" && sub != "" {
			sub += " · " + it.Album
		}
		tCell := ansi.Truncate(it.Title, titleW, "…")
		tPad := strings.Repeat(" ", max(1, titleW-lipgloss.Width(tCell)+1))
		sCell := ansi.Truncate(sub, max(4, subW), "…")
		sPad := strings.Repeat(" ", max(1, subW-lipgloss.Width(sCell)+1))

		if selected {
			c := th.Controls()
			rowStr := lipgloss.NewStyle().Foreground(c.RowFg).Background(c.RowBg).Bold(true).Render(" "+marker+tCell+tPad) +
				lipgloss.NewStyle().Foreground(c.RowDetail).Background(c.RowBg).Render(sCell+sPad+right+" ")
			lines = append(lines, ansi.Truncate(rowStr, w, "…"))
		} else {
			tStyle := lipgloss.NewStyle().Foreground(th.Fg)
			if it.ID == streamID && streamID != "" {
				tStyle = accent
			}
			rowStr := tStyle.Render(" "+marker+tCell+tPad) + dim.Render(sCell+sPad) + muted.Render(right)
			lines = append(lines, ansi.Truncate(rowStr, w, "…"))
		}
	}

	// Action footer hint
	var foot string
	switch a.view {
	case model.ViewPodcasts:
		if s.podMode == "episodes" || s.podMode == "files" {
			foot = "Enter Notes   p Play   d Download/Remove   Esc Back"
		} else if s.podMode == "discover" {
			foot = "Enter Preview show   f Subscribe   / Search"
		} else {
			foot = "Enter Episodes   a Auto-download   d Unsubscribe   / Add RSS"
		}
	case model.ViewRadio:
		foot = "Enter Listen live   / Search or URL   Esc Sidebar"
	default:
		if onYTShelf {
			foot = "Enter Open   p Play   i Import guide   o Browser   d Remove"
		} else {
			foot = "Enter Play   a Queue stream   A Play all   / Search   Esc Back"
		}
	}
	lines = append(lines, "", " "+muted.Render(ansi.Truncate(foot, w-2, "…")))
	return strings.Join(lines, "\n")
}

func (a App) ytGuideView(w, h int) string {
	g := a.studio.ytGuide
	th := a.theme
	accent := lipgloss.NewStyle().Foreground(th.Accent).Bold(true)
	bright := lipgloss.NewStyle().Foreground(th.Fg).Bold(true)
	dim := lipgloss.NewStyle().Foreground(th.FgDim)
	muted := lipgloss.NewStyle().Foreground(th.FgMuted)

	modes := [3]string{"Playlist URL", "Song links", "Takeout CSV"}
	var tabs []string
	for i, m := range modes {
		if i == g.mode {
			tabs = append(tabs, lipgloss.NewStyle().Foreground(th.Bg).Background(th.Accent).Bold(true).Render(" "+m+" "))
		} else {
			tabs = append(tabs, dim.Render(" "+m+" "))
		}
	}

	var lines []string
	lines = append(lines, " "+accent.Render("▶  Import from YouTube Music"))
	lines = append(lines, " "+muted.Render(strings.Repeat("─", max(10, w-2))), "")
	lines = append(lines, " "+strings.Join(tabs, "  ")+"   "+muted.Render("(Ctrl+N / F2 switch mode)"), "")

	if g.saved != nil {
		lines = append(lines,
			" "+lipgloss.NewStyle().Foreground(th.Success).Bold(true).Render("✓  Ready to listen: "+g.saved.Title),
			" "+dim.Render(fmt.Sprintf("%d track(s) saved to Your playlists.", len(g.samples))),
			"",
			" "+accent.Render("Enter Play now")+"     "+dim.Render("Esc View shelf"),
		)
		return strings.Join(lines, "\n")
	}

	switch g.mode {
	case 0:
		lines = append(lines,
			" "+dim.Render("Paste a public or unlisted YouTube Music playlist URL containing list=."),
			" "+muted.Render("For a private playlist you own: Edit playlist → Privacy → Unlisted → Save."),
		)
	case 1:
		lines = append(lines,
			" "+dim.Render("Paste one or more YouTube song links (space or comma separated) to save a local copy."),
		)
	case 2:
		lines = append(lines,
			" "+dim.Render("Enter the path to your Google Takeout *-videos.csv file (keeps playlist private)."),
		)
	}
	lines = append(lines, "")

	inputLbl := [3]string{"Playlist URL:", "Song links:", "CSV file path:"}[g.mode]
	titleLbl := "Playlist name:"
	if g.mode == 0 {
		titleLbl = "Playlist name (optional):"
	}

	f0Cursor, f1Cursor := "", ""
	if g.field == 0 {
		f0Cursor = "▏"
	} else {
		f1Cursor = "▏"
	}
	lines = append(lines,
		" "+bright.Render(inputLbl),
		" "+accent.Render("› ")+bright.Render(ansi.TruncateLeft(g.input, max(0, lipgloss.Width(g.input)-w+8), ""))+f0Cursor,
		"",
		" "+bright.Render(titleLbl),
		" "+accent.Render("› ")+bright.Render(g.title)+f1Cursor,
		"",
	)

	if g.status != "" {
		st := dim
		if !g.busy {
			st = lipgloss.NewStyle().Foreground(th.Error)
		}
		lines = append(lines, " "+st.Render(g.status))
		if g.access {
			lines = append(lines, " "+dim.Render("In YouTube Music: Edit playlist → Privacy → Unlisted → Save, then press Enter to retry."))
		}
		lines = append(lines, "")
	}
	lines = append(lines, " "+muted.Render("Tab Switch field   Ctrl+N Mode   Enter Import   Ctrl+U Clear   Esc Close"))
	return strings.Join(lines, "\n")
}
