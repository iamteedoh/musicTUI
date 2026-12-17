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

	tea "charm.land/bubbletea/v2"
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

// Both players park the saved Plex/Spotify queue while a stream is active.
type tuiStreamList struct {
	tracks  []studio.Selection
	orig    []studio.Selection
	at      int
	repeat  model.RepeatMode
	shuffle bool
}

func newShuffledStreamList(tracks []studio.Selection, startIdx int) tuiStreamList {
	orig := append([]studio.Selection(nil), tracks...)
	shuffled := append([]studio.Selection(nil), tracks...)
	if len(shuffled) >= 2 {
		if startIdx >= 0 && startIdx < len(shuffled) {
			shuffled[0], shuffled[startIdx] = shuffled[startIdx], shuffled[0]
			rest := shuffled[1:]
			rand.Shuffle(len(rest), func(i, j int) { rest[i], rest[j] = rest[j], rest[i] })
		} else {
			rand.Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
		}
	}
	return tuiStreamList{tracks: shuffled, orig: orig, at: 0, shuffle: true}
}

func (q *tuiStreamList) setShuffle(on bool) int {
	if on {
		q.shuffle = true
		if len(q.tracks) < 2 {
			if len(q.orig) == 0 && len(q.tracks) > 0 {
				q.orig = append([]studio.Selection(nil), q.tracks...)
			}
			return 0
		}
		if len(q.orig) == 0 {
			q.orig = append([]studio.Selection(nil), q.tracks...)
		}
		if q.at >= 0 && q.at < len(q.tracks) {
			cur := q.tracks[q.at]
			others := make([]studio.Selection, 0, len(q.tracks)-1)
			others = append(others, q.tracks[:q.at]...)
			others = append(others, q.tracks[q.at+1:]...)
			rand.Shuffle(len(others), func(i, j int) { others[i], others[j] = others[j], others[i] })
			q.tracks = append([]studio.Selection{cur}, others...)
			q.at = 0
			return len(others)
		}
		rand.Shuffle(len(q.tracks), func(i, j int) { q.tracks[i], q.tracks[j] = q.tracks[j], q.tracks[i] })
		return len(q.tracks)
	}
	q.shuffle = false
	if len(q.orig) == 0 {
		return 0
	}
	curID := ""
	if q.at >= 0 && q.at < len(q.tracks) {
		curID = q.tracks[q.at].ID
	}
	restored := q.orig
	q.orig = nil
	q.tracks = restored
	if curID != "" {
		for i, t := range q.tracks {
			if t.ID == curID {
				q.at = i
				break
			}
		}
	}
	return 0
}

func (q *tuiStreamList) reshuffleWrap() {
	if !q.shuffle || len(q.tracks) < 2 {
		return
	}
	lastID := q.tracks[len(q.tracks)-1].ID
	rand.Shuffle(len(q.tracks), func(i, j int) { q.tracks[i], q.tracks[j] = q.tracks[j], q.tracks[i] })
	if q.tracks[0].ID == lastID {
		q.tracks[0], q.tracks[1] = q.tracks[1], q.tracks[0]
	}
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
	return q.tracks[q.at].Streaming() || (q.tracks[q.at].Kind == "episode" && len(q.tracks) > 1)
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
	posOffset time.Duration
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
		pos += displayAdvance(time.Since(b.posAt), b.posOffset).Milliseconds()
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
	serial  int
	view    model.View
	op      string
	key     string
	label   string
	auto    bool
	shuffle bool
	result  studio.Result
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

type tuiYTAccountMsg struct {
	reqID  int
	op     string
	result YTAccountResult
}

// ytImportGuide implements musicGUI's 4-mode YouTube Music import guide in TUI:
// 0=Account picker, 1=Playlist URL, 2=Song links, 3=Takeout CSV path.
type ytImportGuide struct {
	active  bool
	reqID   int
	mode    int // 0=Account, 1=Playlist URL, 2=Song links, 3=Takeout CSV path
	field   int // 0=input (URL/links/csv path), 1=title (optional for playlist)
	input   string
	title   string
	busy    bool
	status  string
	access  bool
	saved   *studio.Item
	samples []studio.Item

	// Account mode state (mode == 0)
	acctLoaded          bool
	acctLoading         bool
	acctEditing         bool
	acctWaitingAuth     bool
	acctConfigured      bool
	acctConnected       bool
	acctHasSecret       bool
	acctClientID        string
	acctClientSecret    string
	acctField           int
	acctPlaylists       []YTAccountPlaylist
	acctMusicClassified bool
	acctMusicOnly       bool
	acctMusicTouched    bool
	acctSelected        map[string]bool
	acctCursor          int
	acctFilter          string
	acctFiltering       bool
	acctEmptyNew        bool
	acctImportedCount   int
	acctSkipped         []string
	acctAuthCancel      context.CancelFunc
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
	cookiesFrom string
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
		cat.SetCookiesFrom(s.cookiesFrom)
		s.catalog = cat
	}
	return s.catalog
}

func (s *tuiStudio) setCookiesFrom(browser string) {
	if s == nil {
		return
	}
	s.cookiesFrom = browser
	if s.catalog != nil {
		s.catalog.SetCookiesFrom(browser)
	}
}

func (s *tuiStudio) close() {
	if s == nil {
		return
	}
	if s.ytGuide.acctAuthCancel != nil {
		s.ytGuide.acctAuthCancel()
		s.ytGuide.acctAuthCancel = nil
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
	// Let the library preview replace (or clear) the last cover. Retuning
	// the same stream, e.g. after a seek, can reuse the decoded image.
	a.previewURL = s.live.item.Art
	s.live = nil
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

func studioCoverCmd(art *components.Artwork, cat *studio.Catalog, path string) tea.Cmd {
	if cat == nil || path == "" {
		return nil
	}
	return func() tea.Msg {
		img, err := cat.ArtworkImage(context.Background(), path)
		r := components.ArtworkResult{URL: path, Img: img}
		if err != nil {
			r.Err = "Cover unavailable"
		}
		return ArtworkLoadedMsg{Result: art.Prepare(r)}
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
			if cmd := studioCoverCmd(a.artwork, s.ensureCatalog(), track.Item.Art); cmd != nil {
				cmds = append(cmds, cmd)
			}
		}
	} else {
		a.artwork.LoadURL("")
		a.artwork.SetAlbumInfo(track.Item.Title, track.Item.Detail)
	}
	a.viz.SetCover(a.artwork)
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
		list := b.list
		wrapped := list.repeat == model.RepeatContext && list.at+1 >= len(list.tracks)
		i, ok := list.next(1, true)
		if !ok {
			a.holdStream(b, "Queue ended")
			return nil
		}
		if wrapped {
			list.reshuffleWrap()
			i = 0
		}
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
		now := time.Now()
		advance := time.Duration(e.PositionMs-b.position) * time.Millisecond
		b.posOffset = playbackCorrection(now.Sub(b.posAt), b.posOffset, advance)
		b.position = e.PositionMs
		b.posAt = now
		a.studio.prepareNext(b)
		return listenStreamEventsCmd(b)
	case "playing", "paused":
		b.position = e.PositionMs
		b.posAt, b.posOffset = time.Now(), 0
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
	if b == nil || b.item.Live || b.item.MS <= 0 {
		return nil
	}
	target := max(0, min(ms, b.item.MS-1))
	cmd := a.tuneStream(b.list, target)
	if a.studio.live != b && a.studio.live != nil {
		a.reportSeek(target)
		if !a.desktop {
			sec := int(target / 1000)
			a.notice(fmt.Sprintf("Seek · %d:%02d / %s", sec/60, sec%60, formatItemMS(b.item.MS, false)))
		}
	}
	return cmd
}

func (a *App) streamShuffle() {
	b := a.studio.live
	if b == nil || !b.list.music() {
		a.toggleShuffle()
		return
	}
	on := !b.list.shuffle
	b.discardNext()
	n := b.list.setShuffle(on)
	a.setShuffle(on)
	if on {
		if n > 0 {
			a.notice(fmt.Sprintf("Shuffle on · %d streams randomized", n))
		} else {
			a.notice("Shuffle on")
		}
	} else {
		a.notice("Shuffle off")
	}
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
	return a.studioLoadOpts(view, op, key, label, auto, false)
}

func (a *App) studioLoadOpts(view model.View, op, key, label string, auto, shuffle bool) tea.Cmd {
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
		return tuiStudioResultMsg{serial: tok, view: view, op: op, key: key, label: label, auto: auto, shuffle: shuffle, result: res}
	}
}

func (a *App) refreshYTShelf() tea.Cmd {
	s := a.studio
	cat := s.ensureCatalog()
	return func() tea.Msg {
		var msg tuiYTShelfMsg
		if cat != nil {
			res := cat.Query("pins", "")
			msg.pins = res.Rows
		}
		return msg
	}
}

func (s *tuiStudio) ytShelfItems() []studio.Item {
	return s.ytPins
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
		if msg.shuffle {
			return a.playStudioShuffled(s.rows)
		}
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
	list := tuiStreamList{tracks: sel, at: idx}
	if a.queue.Shuffle && len(sel) >= 2 && list.music() {
		list = newShuffledStreamList(sel, idx)
	}
	cmd := a.tuneStream(list, 0)
	if cmd != nil {
		a.navigate(model.ViewHome)
	}
	return a, cmd
}

func (a App) playStudioShuffled(items []studio.Item) (tea.Model, tea.Cmd) {
	cat := a.studio.ensureCatalog()
	if cat == nil {
		return a, nil
	}
	var ids []string
	for _, it := range items {
		if it.Live {
			continue
		}
		if it.Kind == "youtube" || it.Kind == "soundcloud" || it.Kind == "episode" {
			ids = append(ids, it.ID)
		}
	}
	if len(ids) == 0 {
		a.notice("No playable tracks to shuffle")
		return a, nil
	}
	if len(ids) > 250 {
		ids = ids[:250]
	}
	sel := cat.Select(ids)
	if len(sel) == 0 {
		a.notice("Refresh the search to shuffle these tracks")
		return a, nil
	}
	a.setShuffle(true)
	list := newShuffledStreamList(sel, -1)
	cmd := a.tuneStream(list, 0)
	if cmd != nil {
		a.notice(fmt.Sprintf("Shuffling %d tracks", len(sel)))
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

func (a App) handleStudioKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	s := a.studio
	key := keyName(msg)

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
			return a, a.openYTImportGuide()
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
	case "Z":
		if onYTShelf && s.cursor < len(rows) {
			it := rows[s.cursor]
			if it.Kind == "localPlaylist" {
				return a, a.studioLoadOpts(model.ViewYouTube, "localPlaylist", it.ID, it.Title, true, true)
			}
			return a, a.studioLoadOpts(model.ViewYouTube, "checkPlaylist", studio.YouTubePlaylistURL(it.ID), it.Title, true, true)
		}
		if (a.view == model.ViewYouTube || a.view == model.ViewSoundCloud || a.view == model.ViewPodcasts) && len(rows) > 0 {
			return a.playStudioShuffled(rows)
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
			if strings.HasPrefix(it.Detail, "Pinned") || it.Kind == "localPlaylist" {
				return a, a.runStudioAction("unpin", it.ID)
			}
		}
	case "f":
		if a.view == model.ViewPodcasts && s.cursor < len(rows) && rows[s.cursor].Kind == "show" {
			return a, a.runStudioAction("follow", rows[s.cursor].ID)
		}
	case "o":
		if a.view == model.ViewYouTube {
			if onYTShelf && s.cursor < len(rows) {
				if src := studio.YouTubeSourcePlaylistID(rows[s.cursor].ID); src != "" {
					if u := studio.YouTubePlaylistURL(src); u != "" {
						openBrowser(u)
					}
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

func (a *App) openYTImportGuide() tea.Cmd {
	s := a.studio
	if s.ytGuide.acctAuthCancel != nil {
		s.ytGuide.acctAuthCancel()
	}
	s.ytGuideSeq++
	reqID := s.ytGuideSeq
	g := ytImportGuide{
		active:       true,
		reqID:        reqID,
		acctSelected: map[string]bool{},
	}
	if s.ytShowingRes && s.ytPlaylistID != "" {
		g.mode = 1
		g.input = studio.YouTubePlaylistURL(s.ytPlaylistID)
		g.title = s.label
		s.ytGuide = g
		return nil
	}
	g.mode = 0
	g.acctLoading = true
	s.ytGuide = g
	return a.loadYTAccountCmd(reqID)
}

func (a *App) loadYTAccountCmd(reqID int) tea.Cmd {
	cfg := a.config.Import
	cat := a.studio.ensureCatalog()
	return func() tea.Msg {
		var pins []studio.Item
		if cat != nil {
			pins = cat.Query("pins", "").Rows
		}
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		return tuiYTAccountMsg{
			reqID:  reqID,
			op:     "playlists",
			result: listYouTubeAccountPlaylists(ctx, cfg, pins),
		}
	}
}

func (a *App) authYTAccountCmd(reqID int) tea.Cmd {
	g := &a.studio.ytGuide
	if g.acctAuthCancel != nil {
		g.acctAuthCancel()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	g.acctAuthCancel = cancel
	g.acctWaitingAuth = true
	g.status = ""
	cfg := a.config.Import
	cat := a.studio.ensureCatalog()
	return func() tea.Msg {
		defer cancel()
		client, err := googleOnlyClient(cfg)
		if err != nil {
			res := youtubeAccountStatus(cfg)
			res.Error = err.Error()
			return tuiYTAccountMsg{reqID: reqID, op: "auth", result: res}
		}
		if err := client.AuthYouTube(ctx); err != nil {
			msg, reauth := formatYouTubeAccountError(err)
			res := youtubeAccountStatus(cfg)
			res.Error = msg
			res.NeedsReauth = reauth
			return tuiYTAccountMsg{reqID: reqID, op: "auth", result: res}
		}
		var pins []studio.Item
		if cat != nil {
			pins = cat.Query("pins", "").Rows
		}
		listCtx, listCancel := context.WithTimeout(ctx, 45*time.Second)
		defer listCancel()
		return tuiYTAccountMsg{
			reqID:  reqID,
			op:     "auth",
			result: listYouTubeAccountPlaylists(listCtx, cfg, pins),
		}
	}
}

func (a *App) disconnectYTAccountCmd(reqID int) tea.Cmd {
	cfg := a.config.Import
	return func() tea.Msg {
		var delErr error
		if client, err := googleOnlyClient(cfg); err == nil {
			delErr = client.DeleteServiceToken("youtube")
		}
		res := youtubeAccountStatus(cfg)
		if delErr != nil {
			res.Error = "Could not disconnect YouTube account: " + delErr.Error()
		}
		return tuiYTAccountMsg{
			reqID:  reqID,
			op:     "disconnect",
			result: res,
		}
	}
}

func (a *App) importYTAccountCmd(reqID int, selected []YTAccountPlaylist) tea.Cmd {
	cfg := a.config.Import
	cat := a.studio.ensureCatalog()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		return tuiYTAccountMsg{
			reqID:  reqID,
			op:     "import",
			result: importYouTubeAccountPlaylists(ctx, cfg, cat, selected, nil),
		}
	}
}

func (g *ytImportGuide) musicPlaylistCount() int {
	n := 0
	for _, pl := range g.acctPlaylists {
		if pl.IsMusic {
			n++
		}
	}
	return n
}

func (g *ytImportGuide) filteredAccountPlaylists() []YTAccountPlaylist {
	q := strings.ToLower(strings.TrimSpace(g.acctFilter))
	var out []YTAccountPlaylist
	for _, pl := range g.acctPlaylists {
		if g.acctMusicOnly && g.acctMusicClassified && !pl.IsMusic {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(pl.Title), q) {
			continue
		}
		out = append(out, pl)
	}
	return out
}

func (a App) handleYTAccountMsg(msg tuiYTAccountMsg) (tea.Model, tea.Cmd) {
	if msg.op == "import" {
		if cat := a.studio.ensureCatalog(); cat != nil {
			a.studio.ytPins = cat.Query("pins", "").Rows
		} else if len(msg.result.Shelf) > 0 {
			a.studio.ytPins = msg.result.Shelf
		}
	}
	g := &a.studio.ytGuide
	if !g.active || msg.reqID != g.reqID {
		return a, nil
	}
	res := msg.result
	g.acctLoading = false
	g.acctWaitingAuth = false
	g.busy = false
	if msg.op == "auth" && g.acctAuthCancel != nil {
		g.acctAuthCancel = nil
	}
	if msg.op == "disconnect" {
		g.acctConfigured = res.Configured
		g.acctConnected = res.Connected
		if res.Error != "" {
			g.status = res.Error
			return a, nil
		}
		g.acctPlaylists = nil
		g.acctSelected = map[string]bool{}
		g.acctEmptyNew = false
		g.acctCursor = 0
		g.status = "Disconnected YouTube account."
		return a, nil
	}
	if msg.op == "import" {
		if res.NeedsReauth {
			g.acctConnected = false
			g.status = res.Error
			return a, nil
		}
		if res.Error != "" && res.Imported == 0 {
			g.status = res.Error
			return a, nil
		}
		importedIDs := map[string]bool{}
		for _, id := range res.ImportedIDs {
			importedIDs[id] = true
		}
		for i := range g.acctPlaylists {
			if importedIDs[g.acctPlaylists[i].ID] {
				g.acctPlaylists[i].Imported = true
				g.acctPlaylists[i].LocalCopy = g.acctPlaylists[i].Privacy == "private"
			}
		}
		g.acctSelected = map[string]bool{}
		g.acctEmptyNew = false
		g.acctImportedCount = res.Imported
		g.acctSkipped = res.Skipped
		if res.LastSaved != nil {
			cp := *res.LastSaved
			g.saved = &cp
		}
		g.samples = res.LastTracks
		g.status = res.Error
		return a, nil
	}
	g.acctLoaded = true
	g.acctConfigured = res.Configured
	g.acctConnected = res.Connected
	g.acctHasSecret = res.HasSecret
	if res.ClientID != "" && g.acctClientID == "" {
		g.acctClientID = res.ClientID
	}
	if res.Connected {
		g.acctEditing = false
		g.acctPlaylists = res.Playlists
		g.acctMusicClassified = res.MusicClassified
		if res.MusicClassified && !g.acctMusicTouched {
			g.acctMusicOnly = g.musicPlaylistCount() > 0
		}
		validIDs := make(map[string]bool, len(res.Playlists))
		for _, pl := range res.Playlists {
			if g.acctMusicOnly && g.acctMusicClassified && !pl.IsMusic {
				continue
			}
			validIDs[pl.ID] = true
		}
		for id := range g.acctSelected {
			if !validIDs[id] {
				delete(g.acctSelected, id)
			}
		}
		filtered := g.filteredAccountPlaylists()
		g.acctCursor = min(g.acctCursor, max(0, len(filtered)-1))
	}
	g.status = res.Error
	return a, nil
}

func (a App) handleYTGuideKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	g := &a.studio.ytGuide
	key := keyName(msg)
	if g.acctWaitingAuth {
		if key == "esc" {
			if g.acctAuthCancel != nil {
				g.acctAuthCancel()
				g.acctAuthCancel = nil
			}
			a.studio.ytGuideSeq++
			g.reqID = a.studio.ytGuideSeq
			g.acctWaitingAuth = false
			st := youtubeAccountStatus(a.config.Import)
			g.acctConnected = st.Connected
			if st.Connected {
				g.status = "Playlist loading cancelled. Press R to load your playlists."
			} else {
				g.status = "Sign-in cancelled."
			}
		}
		return a, nil
	}
	if g.busy || g.acctLoading {
		if key == "esc" {
			a.studio.ytGuideSeq++
			g.active = false
			g.busy = false
			g.acctLoading = false
		}
		return a, nil
	}
	if g.mode == 0 && g.acctImportedCount > 0 {
		switch key {
		case "enter":
			tracks := g.samples
			saved := g.saved
			n := g.acctImportedCount
			g.active = false
			g.saved = nil
			g.acctImportedCount = 0
			g.status = ""
			if n == 1 && len(tracks) > 0 {
				return a.playStudioList(tracks, 0)
			}
			if n == 1 && saved != nil {
				if saved.Kind == "localPlaylist" {
					return a, a.studioLoad(model.ViewYouTube, "localPlaylist", saved.ID, saved.Title, false)
				}
				return a, a.studioLoad(model.ViewYouTube, "checkPlaylist", studio.YouTubePlaylistURL(saved.ID), saved.Title, false)
			}
			return a, nil
		case "m":
			g.acctImportedCount = 0
			g.acctSkipped = nil
			g.saved = nil
			g.samples = nil
			g.status = ""
			return a, nil
		case "esc":
			g.active = false
			g.saved = nil
			g.acctImportedCount = 0
			g.status = ""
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

	if g.mode == 0 {
		return a.handleYTAccountGuideKey(msg)
	}

	switch key {
	case "esc":
		g.active = false
		return a, nil
	case "tab":
		g.field = (g.field + 1) % 2
	case "ctrl+n", "f2":
		g.mode = (g.mode + 1) % 4
		g.status = ""
		g.access = false
		if g.mode == 0 && !g.acctLoaded && !g.acctLoading {
			a.studio.ytGuideSeq++
			g.reqID = a.studio.ytGuideSeq
			g.acctLoading = true
			return a, a.loadYTAccountCmd(g.reqID)
		}
	case "enter":
		in := strings.TrimSpace(g.input)
		title := strings.TrimSpace(g.title)
		if in == "" {
			switch g.mode {
			case 1:
				g.status = "Paste a YouTube Music playlist URL containing list="
			case 2:
				g.status = "Paste one or more YouTube song URLs (space or comma separated)"
			case 3:
				g.status = "Enter path to your Google Takeout *-videos.csv file"
			}
			return a, nil
		}
		if g.mode != 1 && title == "" {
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
			if mode == 1 {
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
			if mode == 3 {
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

func (a App) handleYTAccountGuideKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	g := &a.studio.ytGuide
	key := keyName(msg)

	if !g.acctConfigured || g.acctEditing {
		switch key {
		case "esc":
			if g.acctEditing {
				g.acctEditing = false
				g.status = ""
				return a, nil
			}
			g.active = false
			return a, nil
		case "ctrl+n", "f2":
			g.mode = (g.mode + 1) % 4
			g.status = ""
			return a, nil
		case "tab":
			g.acctField = (g.acctField + 1) % 2
			return a, nil
		case "ctrl+o":
			openBrowser("https://console.cloud.google.com/auth/clients")
			a.notice("Opened Google Cloud Console in browser")
			return a, nil
		case "enter":
			if err := saveGoogleCredentials(&a.config, g.acctClientID, g.acctClientSecret); err != nil {
				g.status = err.Error()
				return a, nil
			}
			g.acctConfigured = true
			g.acctHasSecret = true
			g.acctClientSecret = ""
			g.acctEditing = false
			spotifyID := a.config.SpotifyImportClientID()
			if spotifyID != "" && a.config.Import.SpotifyClientSecret != "" {
				if dir, err := config.ConfigDir(); err == nil && dir != "" {
					if c, err := importbackend.NewClient(
						filepath.Join(dir, "import"),
						oauth.GoogleConfig{ClientID: a.config.Import.GoogleClientID, ClientSecret: a.config.Import.GoogleClientSecret},
						oauth.SpotifyConfig{ClientID: spotifyID, ClientSecret: a.config.Import.SpotifyClientSecret},
					); err == nil {
						a.importClient = c
					}
				}
			}
			a.studio.ytGuideSeq++
			g.reqID = a.studio.ytGuideSeq
			return a, a.authYTAccountCmd(g.reqID)
		default:
			if g.acctField == 0 {
				editField(&g.acctClientID, msg)
			} else {
				editField(&g.acctClientSecret, msg)
			}
			return a, nil
		}
	}

	if !g.acctConnected {
		switch key {
		case "esc":
			g.active = false
		case "ctrl+n", "f2":
			g.mode = (g.mode + 1) % 4
			g.status = ""
		case "c":
			g.acctEditing = true
			g.acctField = 0
			g.status = ""
		case "enter":
			a.studio.ytGuideSeq++
			g.reqID = a.studio.ytGuideSeq
			return a, a.authYTAccountCmd(g.reqID)
		}
		return a, nil
	}

	if g.acctFiltering {
		switch key {
		case "esc":
			if g.acctFilter != "" {
				g.acctFilter = ""
				g.acctCursor = 0
			}
			g.acctFiltering = false
		case "enter":
			g.acctFiltering = false
		default:
			editField(&g.acctFilter, msg)
			g.acctCursor = 0
		}
		return a, nil
	}

	filtered := g.filteredAccountPlaylists()
	switch key {
	case "esc":
		g.active = false
	case "ctrl+n", "f2":
		g.mode = (g.mode + 1) % 4
		g.status = ""
	case "/":
		g.acctFiltering = true
	case "j", "down":
		g.acctEmptyNew = false
		if len(filtered) > 0 {
			g.acctCursor = min(len(filtered)-1, g.acctCursor+1)
		}
	case "k", "up":
		g.acctEmptyNew = false
		g.acctCursor = max(0, g.acctCursor-1)
	case "pgdown":
		g.acctEmptyNew = false
		if len(filtered) > 0 {
			g.acctCursor = min(len(filtered)-1, g.acctCursor+10)
		}
	case "pgup":
		g.acctEmptyNew = false
		g.acctCursor = max(0, g.acctCursor-10)
	case " ":
		g.acctEmptyNew = false
		if g.acctCursor < len(filtered) {
			id := filtered[g.acctCursor].ID
			if g.acctSelected == nil {
				g.acctSelected = map[string]bool{}
			}
			if g.acctSelected[id] {
				delete(g.acctSelected, id)
			} else {
				g.acctSelected[id] = true
			}
		}
	case "a":
		g.acctEmptyNew = false
		if g.acctSelected == nil {
			g.acctSelected = map[string]bool{}
		}
		allSelected := len(filtered) > 0
		for _, pl := range filtered {
			if !g.acctSelected[pl.ID] {
				allSelected = false
				break
			}
		}
		if allSelected {
			for _, pl := range filtered {
				delete(g.acctSelected, pl.ID)
			}
		} else {
			for _, pl := range filtered {
				g.acctSelected[pl.ID] = true
			}
		}
	case "n":
		g.acctSelected = map[string]bool{}
		for _, pl := range filtered {
			if !pl.Imported {
				g.acctSelected[pl.ID] = true
			}
		}
		if len(g.acctSelected) == 0 {
			g.acctEmptyNew = true
			g.status = "All visible playlists are already imported."
		} else {
			g.acctEmptyNew = false
			g.status = ""
		}
	case "m":
		if g.acctMusicClassified {
			g.acctEmptyNew = false
			g.acctMusicTouched = true
			g.acctMusicOnly = !g.acctMusicOnly
			if g.acctMusicOnly {
				for _, pl := range g.acctPlaylists {
					if !pl.IsMusic {
						delete(g.acctSelected, pl.ID)
					}
				}
			}
			g.acctCursor = min(g.acctCursor, max(0, len(g.filteredAccountPlaylists())-1))
			g.status = ""
		}
	case "R":
		g.acctEmptyNew = false
		a.studio.ytGuideSeq++
		g.reqID = a.studio.ytGuideSeq
		g.acctLoading = true
		g.status = ""
		return a, a.loadYTAccountCmd(g.reqID)
	case "c":
		g.acctEmptyNew = false
		g.acctEditing = true
		g.acctField = 0
		g.status = ""
	case "D":
		g.acctEmptyNew = false
		a.studio.ytGuideSeq++
		g.reqID = a.studio.ytGuideSeq
		g.busy = true
		g.status = "Disconnecting YouTube account…"
		return a, a.disconnectYTAccountCmd(g.reqID)
	case "enter":
		var chosen []YTAccountPlaylist
		for _, pl := range g.acctPlaylists {
			if g.acctSelected[pl.ID] {
				chosen = append(chosen, pl)
			}
		}
		if len(chosen) == 0 && !g.acctEmptyNew && g.acctCursor < len(filtered) {
			chosen = []YTAccountPlaylist{filtered[g.acctCursor]}
			if g.acctSelected == nil {
				g.acctSelected = map[string]bool{}
			}
			g.acctSelected[filtered[g.acctCursor].ID] = true
		}
		if len(chosen) == 0 {
			if g.acctEmptyNew {
				g.status = "All visible playlists are already imported. Press Space to select one to re-import."
			} else {
				g.status = "Select at least one playlist to import."
			}
			return a, nil
		}
		g.acctEmptyNew = false
		a.studio.ytGuideSeq++
		g.reqID = a.studio.ytGuideSeq
		g.busy = true
		g.status = fmt.Sprintf("Importing %d playlist(s)…", len(chosen))
		return a, a.importYTAccountCmd(g.reqID, chosen)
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
		rightTools = dim.Render("/ Search   Enter Play   A Play all   Z Shuffle")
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
			empty = "No saved playlists yet. Press i to connect your YouTube account and pick playlists, or press / to search."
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
			foot = "Enter Notes   p Play   Z Shuffle   d Download/Remove   Esc Back"
		} else if s.podMode == "discover" {
			foot = "Enter Preview show   f Subscribe   / Search"
		} else {
			foot = "Enter Episodes   a Auto-download   d Unsubscribe   / Add RSS"
		}
	case model.ViewRadio:
		foot = "Enter Listen live   / Search or URL   Esc Sidebar"
	default:
		if onYTShelf {
			foot = "Enter Open   p Play   Z Shuffle   i Import guide   o Browser   d Remove"
		} else {
			foot = "Enter Play   a Queue stream   A Play all   Z Shuffle   / Search   Esc Back"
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
	okStyle := lipgloss.NewStyle().Foreground(th.Success).Bold(true)
	errStyle := lipgloss.NewStyle().Foreground(th.Error)

	modes := [4]string{"Account", "Link", "Songs", "Takeout CSV"}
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

	if g.mode == 0 {
		if g.acctImportedCount > 0 {
			lines = append(lines,
				" "+okStyle.Render(fmt.Sprintf("✓  Imported %d playlist(s) to Your playlists", g.acctImportedCount)),
				" "+dim.Render("Public and unlisted playlists stay live-synced. Private playlists are saved as local copies."),
			)
			if len(g.acctSkipped) > 0 {
				lines = append(lines, "", " "+errStyle.Render("Skipped: "+ansi.Truncate(strings.Join(g.acctSkipped, "; "), max(20, w-12), "…")))
			}
			if g.status != "" {
				lines = append(lines, "", " "+errStyle.Render("Interrupted: "+ansi.Truncate(g.status, max(20, w-16), "…")))
			}
			actionHint := "Enter Done"
			if g.acctImportedCount == 1 && len(g.samples) > 0 {
				actionHint = "Enter Play now"
			} else if g.acctImportedCount == 1 && g.saved != nil {
				actionHint = "Enter Open playlist"
			}
			lines = append(lines, "", " "+accent.Render(actionHint)+"     "+dim.Render("m Import more     Esc Back"))
			return strings.Join(lines, "\n")
		}
		if g.acctLoading {
			lines = append(lines, " "+accent.Render("◌  Loading your YouTube playlists…"))
			return strings.Join(lines, "\n")
		}
		if g.acctWaitingAuth {
			lines = append(lines,
				" "+accent.Render("◌  Waiting for Google sign-in in your browser…"),
				" "+dim.Render("Approve read-only YouTube access in your browser tab. Listening on 127.0.0.1:8889."),
				"",
				" "+muted.Render("Esc Cancel sign-in"),
			)
			return strings.Join(lines, "\n")
		}
		if !g.acctConfigured || g.acctEditing {
			lines = append(lines,
				" "+bright.Render("Connect your Google account (one-time local setup)"),
				" "+dim.Render("1. Create or pick a project in Google Cloud Console and enable YouTube Data API v3."),
				" "+dim.Render("2. Under Google Auth Platform → Audience, choose External and add your email to Test users."),
				" "+dim.Render("3. Under Clients, create a Web application client with redirect URI: http://127.0.0.1:8889/callback"),
				"",
			)
			c0, c1 := "", ""
			if g.acctField == 0 {
				c0 = "▏"
			} else {
				c1 = "▏"
			}
			maskedSecret := strings.Repeat("•", len([]rune(g.acctClientSecret)))
			secretHint := ""
			if g.acctClientSecret == "" && g.acctHasSecret {
				secretHint = muted.Render("(leave blank to keep saved secret)")
			}
			lines = append(lines,
				" "+bright.Render("Google Client ID:"),
				" "+accent.Render("› ")+bright.Render(ansi.TruncateLeft(g.acctClientID, max(0, lipgloss.Width(g.acctClientID)-w+8), ""))+c0,
				"",
				" "+bright.Render("Google Client Secret:"),
				" "+accent.Render("› ")+bright.Render(maskedSecret)+c1+" "+secretHint,
				"",
			)
			if g.status != "" {
				lines = append(lines, " "+errStyle.Render(g.status), "")
			}
			lines = append(lines, " "+muted.Render("Tab Switch field   Enter Save & sign in   Ctrl+O Cloud Console   Ctrl+N Mode   Esc Back"))
			return strings.Join(lines, "\n")
		}
		if !g.acctConnected {
			lines = append(lines,
				" "+bright.Render("Sign in to your YouTube account"),
				" "+dim.Render("Read-only YouTube Data API v3 access lists your playlists so you can pick which ones to import."),
				" "+muted.Render("Public and unlisted playlists stay live-synced. Private playlists are saved as local copies."),
				"",
			)
			if g.status != "" {
				lines = append(lines, " "+errStyle.Render(g.status), "")
			}
			lines = append(lines, " "+accent.Render("Enter Sign in with Google")+"     "+dim.Render("c Edit credentials     Esc Close"))
			return strings.Join(lines, "\n")
		}

		// Connected: interactive playlist checklist
		filtered := g.filteredAccountPlaylists()
		selectedCount := len(g.acctSelected)
		filterLine := muted.Render("⌕ / Filter playlists")
		if g.acctFiltering {
			filterLine = accent.Render("⌕ " + g.acctFilter + "▏")
		} else if g.acctFilter != "" {
			filterLine = bright.Render("⌕ " + g.acctFilter)
		}
		scopeLine := fmt.Sprintf("Your YouTube playlists (%d)", len(g.acctPlaylists))
		if g.acctMusicClassified {
			musicN := g.musicPlaylistCount()
			if g.acctMusicOnly {
				scopeLine = fmt.Sprintf("Music playlists (%d of %d) · press m for all", musicN, len(g.acctPlaylists))
			} else {
				scopeLine = fmt.Sprintf("All playlists (%d) · %d music · press m for music only", len(g.acctPlaylists), musicN)
			}
		}
		lines = append(lines,
			" "+bright.Render(scopeLine)+"   "+accent.Render(fmt.Sprintf("%d selected", selectedCount)),
			" "+filterLine,
			"",
		)
		if g.busy {
			lines = append(lines, " "+accent.Render("◌  "+g.status))
			return strings.Join(lines, "\n")
		}
		if len(filtered) == 0 {
			empty := "No playlists were found on this YouTube account."
			if len(g.acctPlaylists) > 0 {
				if g.acctMusicOnly && g.acctMusicClassified {
					empty = "No music playlists match. Press m to show all YouTube playlists."
				} else {
					empty = "No playlists match your filter."
				}
			}
			lines = append(lines, " "+dim.Render(empty))
		} else {
			listH := max(3, h-len(lines)-5)
			start := components.PageStart(g.acctCursor, listH)
			for i := start; i < min(len(filtered), start+listH); i++ {
				pl := filtered[i]
				box := "[ ]"
				if g.acctSelected[pl.ID] {
					box = "[x]"
				}
				privacy := "Public"
				if pl.Privacy == "private" {
					privacy = "Private · local copy"
				} else if pl.Privacy == "unlisted" {
					privacy = "Unlisted"
				}
				meta := fmt.Sprintf("%d tracks · %s", pl.TrackCount, privacy)
				if pl.TrackCount == 1 {
					meta = "1 track · " + privacy
				}
				badge := ""
				if pl.Imported {
					badge = "  ✓ Imported"
				}
				right := meta + badge
				rightW := lipgloss.Width(right) + 2
				titleW := max(12, w-10-rightW)
				tCell := ansi.Truncate(pl.Title, titleW, "…")
				tPad := strings.Repeat(" ", max(1, titleW-lipgloss.Width(tCell)+1))
				if i == g.acctCursor {
					c := th.Controls()
					rowStr := lipgloss.NewStyle().Foreground(c.RowFg).Background(c.RowBg).Bold(true).Render(" › "+box+" "+tCell+tPad) +
						lipgloss.NewStyle().Foreground(c.RowDetail).Background(c.RowBg).Render(right+" ")
					lines = append(lines, ansi.Truncate(rowStr, w, "…"))
				} else {
					boxStyle := dim
					if g.acctSelected[pl.ID] {
						boxStyle = accent
					}
					rowStr := "   " + boxStyle.Render(box) + " " + bright.Render(tCell+tPad) + dim.Render(meta) + okStyle.Render(badge)
					lines = append(lines, ansi.Truncate(rowStr, w, "…"))
				}
			}
		}
		if g.status != "" {
			lines = append(lines, "", " "+errStyle.Render(g.status))
		}
		lines = append(lines, "", " "+muted.Render("Space Toggle   a All   n New   m Music/All   / Filter   Enter Import   R Refresh   c Creds   D Disconnect   Esc Close"))
		return strings.Join(lines, "\n")
	}

	if g.saved != nil {
		lines = append(lines,
			" "+okStyle.Render("✓  Ready to listen: "+g.saved.Title),
			" "+dim.Render(fmt.Sprintf("%d track(s) saved to Your playlists.", len(g.samples))),
			"",
			" "+accent.Render("Enter Play now")+"     "+dim.Render("Esc View shelf"),
		)
		return strings.Join(lines, "\n")
	}

	switch g.mode {
	case 1:
		lines = append(lines,
			" "+dim.Render("Paste a public or unlisted YouTube Music playlist URL containing list=."),
			" "+muted.Render("For a private playlist you own: use Account mode above or set Privacy to Unlisted."),
		)
	case 2:
		lines = append(lines,
			" "+dim.Render("Paste one or more YouTube song links (space or comma separated) to save a local copy."),
		)
	case 3:
		lines = append(lines,
			" "+dim.Render("Enter the path to your Google Takeout *-videos.csv file (keeps playlist private)."),
		)
	}
	lines = append(lines, "")

	inputLbl := [4]string{"", "Playlist URL:", "Song links:", "CSV file path:"}[g.mode]
	titleLbl := "Playlist name:"
	if g.mode == 1 {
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
			st = errStyle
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
