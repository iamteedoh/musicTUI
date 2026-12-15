// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI stream transport
// ## Date Created: 2026-12-12
// ## Description: Keep streaming playback separate from the shared music queue.

//go:build musicgui

package tui

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/iamteedoh/musicTUI/internal/audio"
	"github.com/iamteedoh/musicTUI/internal/lyrics"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/mpris"
	"github.com/iamteedoh/musicTUI/internal/studio"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
)

// Streaming selections never overwrite the saved Plex/Spotify queue.
type streamList = tuiStreamList

// A full pipe applies backpressure to the decoder and network reader. The
// next track can connect early without staging a song on disk or opening a
// second audio device. Only the desktop loop owns the read end.
type streamInput struct {
	id     string
	pipe   *os.File
	ctx    context.Context
	cancel context.CancelFunc
	done   chan error
}

// The decoder can exit with a second of audio still queued in the bridge.
// Only the bridge knows when the last sample has actually played. Decode
// owns the pipe writer until it returns, so EOF also guarantees a result.
func (in *streamInput) forward(events <-chan audio.Event, send func(audio.Event)) {
	for {
		select {
		case <-in.ctx.Done():
			return
		case e := <-events:
			switch e.Kind {
			case "end_of_track":
				if err := <-in.done; err != nil {
					e.Error = err.Error()
				}
			case "error", "stopped":
				// An output device failure can precede the first byte of
				// audio. Never wait on a writer blocked on a dead bridge.
				// When the bridge reports zero audio received, the pipe writer
				// has already hit EOF, so give Decode's error a moment to land.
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
			default:
				send(e)
				continue
			}
			send(e)
			return
		}
	}
}

func (d *Desktop) openStream(track studio.Selection, start int64) (*streamInput, error) {
	rd, wr, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	in := &streamInput{id: track.ID, pipe: rd, ctx: ctx, cancel: cancel, done: make(chan error, 1)}
	go func() { in.done <- d.catalog.Decode(ctx, track, start, wr) }()
	return in, nil
}

type broadcast struct {
	ctx       context.Context
	lyrics    components.Lyrics
	next      *streamInput
	list      streamList
	item      studio.Item
	engine    *audio.Engine
	cancel    context.CancelFunc
	position  int64
	playing   bool
	buffering bool
	retried   bool
	idle      string
}
type streamEvent struct {
	source *broadcast
	event  audio.Event
}

type streamLyrics struct {
	source *broadcast
	result *lyrics.Result
	err    error
}

func (d *Desktop) fetchStreamLyrics(b *broadcast) {
	r := b.item
	if b.idle != "" || b.lyrics.Loading || r.Live || (r.Kind != "youtube" && r.Kind != "soundcloud") {
		return
	}
	b.lyrics.Loading = true
	b.lyrics.Error = ""
	b.lyrics.TrackID = r.ID
	go func() {
		result, err := lyrics.FetchStream(b.ctx, r.Title, r.Detail, r.Album, int((r.MS+500)/1000))
		if b.ctx.Err() == nil {
			d.program.Send(streamLyrics{b, result, err})
		}
	}()
}

func (b *broadcast) discardNext() {
	if in := b.next; in != nil {
		in.cancel()
		in.pipe.Close()
		b.next = nil
	}
}

func (d *Desktop) prepareNext(b *broadcast) {
	if b.next != nil || !b.playing || !b.list.music() || b.item.Live || b.item.MS <= 0 || b.item.MS-b.position > 25000 {
		return
	}
	i, ok := b.list.next(1, true)
	if ok && !b.list.tracks[i].Live {
		b.next, _ = d.openStream(b.list.tracks[i], 0)
	}
}

func (b *broadcast) close() {
	b.discardNext()
	b.cancel()
	if b.engine != nil {
		b.engine.Close()
		b.engine = nil
	}
}

func (d *Desktop) stopBroadcast() {
	if b := d.live; b != nil {
		b.close()
		d.live = nil
		if d.a.engine != nil {
			d.spectrum.Store(d.a.engine.Spectrum)
		} else {
			d.spectrum.Store(nil)
		}
	}
}
func (d *Desktop) pauseMusic() {
	if d.a.engine != nil && d.a.playback.Track != nil && !d.a.resumePending {
		_ = d.a.engine.Stop()
		d.a.playback.IsPlaying = false
		d.a.resumePending = true
		d.a.positionAt = time.Time{}
	}
}
func (d *Desktop) tune(list streamList, start int64) *broadcast {
	if list.at < 0 || list.at >= len(list.tracks) {
		d.emit("notice", "Search again to refresh this selection")
		return nil
	}
	track := list.tracks[list.at]
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		d.emit("notice", "Install FFmpeg to play streams")
		return nil
	}
	var in *streamInput
	if b := d.live; b != nil && b.next != nil && b.next.id == track.ID && start == 0 {
		select {
		case <-b.next.done:
			// A producer that exited before handoff may have failed. Retry on demand.
			b.discardNext()
		default:
			in, b.next = b.next, nil
		}
	}
	if in == nil {
		var err error
		in, err = d.openStream(track, start)
		if err != nil {
			d.emit("notice", "Audio pipe unavailable")
			return nil
		}
	}
	defer in.pipe.Close()
	// A seek rebuilds the decoder. Keep the captions for the same recording.
	var captions components.Lyrics
	if b := d.live; b != nil && b.item.ID == track.ID && (b.lyrics.Synced || b.lyrics.PlainText != "") {
		captions = b.lyrics
		captions.Loading = false
	}
	engine := audio.NewEngine(d.a.bridgePath, "")
	engine.DesktopAnalysis = true
	_ = engine.SetVolume(d.a.playback.Volume)
	_ = engine.SetEQ(d.a.config.ActiveEQ())
	if err := engine.PlayPCM(in.pipe, uint32(start)); err != nil {
		in.cancel()
		engine.Close()
		d.emit("notice", "Cannot start the audio engine")
		return nil
	}
	d.stopBroadcast()
	d.pauseMusic()
	b := &broadcast{ctx: in.ctx, lyrics: captions, item: track.Item, list: list, cancel: in.cancel, engine: engine, position: start, buffering: true}
	d.live = b
	d.spectrum.Store(engine.Spectrum)
	if b.lyrics.TrackID == "" {
		d.fetchStreamLyrics(b)
	}
	go in.forward(engine.Events(), func(e audio.Event) {
		d.program.Send(streamEvent{b, e})
	})
	return b
}

// Playlist durations are rounded to seconds. A late downloader error after
// the audio has played through is harmless. A materially short stream can
// also look like clean EOF if FFmpeg decoded the available bytes normally.
func (b *broadcast) complete(e audio.Event) bool {
	if e.Kind != "end_of_track" {
		return false
	}
	if b.item.MS == 0 {
		return e.Error == ""
	}
	return b.item.MS-e.PositionMs <= 1500
}

func (d *Desktop) finishStream(b *broadcast, e audio.Event) {
	if !b.list.music() || b.item.Live {
		d.stopBroadcast()
		if e.Error != "" {
			d.emit("notice", e.Error)
		} else if b.item.Live {
			d.emit("notice", "Live stream ended")
		}
		return
	}

	b.position = max(b.position, e.PositionMs)
	if b.complete(e) {
		b.position = 0
		list := b.list
		wrapped := list.repeat == model.RepeatContext && list.at+1 >= len(list.tracks)
		i, ok := list.next(1, true)
		if !ok {
			d.holdStream(b, "Queue ended")
			return
		}
		if wrapped {
			list.reshuffleWrap()
			i = 0
		}
		list.at = i
		if d.tune(list, 0) == nil {
			// Even a local failure starting the bridge should leave Play
			// pointing at the requested track.
			b.list, b.item, b.lyrics = list, list.tracks[i].Item, components.Lyrics{}
			d.holdStream(b, "Playback interrupted")
		}
		return
	}

	// Reopen once per song at the last frame heard. A failed retry
	// must not recursively restart the song or erase the queue.
	if !b.retried && (b.playing || b.buffering) && !strings.Contains(strings.ToLower(e.Error), "restricted") {
		if retry := d.tune(b.list, b.position); retry != nil {
			retry.retried = true
			return
		}
	}
	status := "Playback interrupted"
	if strings.Contains(strings.ToLower(e.Error), "restricted") {
		status = "Track restricted"
	}
	d.holdStream(b, status)
	if e.Error != "" {
		d.emit("notice", e.Error)
	}
}

func (d *Desktop) holdStream(b *broadcast, status string) {
	b.close()
	b.idle = status
	b.playing, b.buffering, b.lyrics.Loading = false, false, false
	d.spectrum.Store(nil)
}

func (d *Desktop) streamState(s data) {
	if b := d.live; b != nil {
		r := b.item
		album := r.Album
		if album == "" {
			album = r.Genres
		}
		s["Song"] = row{Kind: r.Kind, Name: r.Title, Artist: r.Detail, Art: r.Art, Album: album, MS: r.MS}
		s["Current"], s["Playing"], s["Position"] = true, b.playing, b.position
		s["Buffering"] = b.buffering
		if b.idle != "" {
			s["StreamStatus"] = b.idle
		} else if b.buffering && b.retried {
			s["StreamStatus"] = "Reconnecting…"
		}
		if b.list.music() {
			all := make([]row, len(b.list.tracks))
			var remain int64
			for i, t := range b.list.tracks {
				all[i] = row{Index: i, Kind: t.Kind, Name: t.Title, Artist: t.Detail, MS: t.MS, Art: t.Art}
				if i >= b.list.at {
					remain += t.MS
				}
			}
			s["StreamRows"], s["StreamAt"], s["Repeat"], s["Shuffle"] = all, b.list.at, b.list.repeat, b.list.shuffle
			s["StreamID"] = r.ID
			s["QueueMS"] = remain
		}
		s["Broadcast"], s["Live"] = r.Kind, r.Live
		l := b.lyrics
		s["Synced"], s["Lines"], s["Fetching"], s["Plain"], s["LyricError"] = l.Synced, desktopLyrics(l), l.Loading, l.PlainText, l.Error
		s["Delay"] = d.a.config.LyricOffset + d.a.config.LyricLines*l.LineInterval
		if r.Live || (r.Kind != "youtube" && r.Kind != "soundcloud") {
			s["Plain"] = "Lyrics are unavailable for this source."
		}
	}
}
func (d *Desktop) handleStream(msg tea.Msg) (bool, tea.Cmd) {
	b := d.live
	if ev, ok := msg.(streamLyrics); ok {
		if b == nil || ev.source != b || b.idle != "" {
			return true, nil
		}
		if ev.err != nil {
			b.lyrics.SetError(lyrics.UserMessage(ev.err))
		} else if b.lyrics.Synced && (ev.result == nil || !ev.result.Synced) {
			b.lyrics.Loading = false
		} else {
			b.lyrics.SetLyrics(ev.result, b.item.ID)
		}
		d.emit("state", d.snapshot())
		return true, nil
	}
	if ev, ok := msg.(streamEvent); ok {
		if b == nil || ev.source != b || b.idle != "" {
			return true, nil
		}
		switch e := ev.event; e.Kind {
		case "position":
			b.position = e.PositionMs
			d.prepareNext(b)
			d.emit("clock", b.position)
			return true, nil
		case "playing", "paused":
			b.position = e.PositionMs
			b.playing = e.Kind == "playing"
			b.buffering = false
			if !b.playing {
				b.discardNext()
			}
		case "end_of_track", "error", "stopped":
			d.finishStream(b, e)
		}
		d.emit("state", d.snapshot())
		return true, nil
	}
	x, action := msg.(Action)
	if action && x.Op == "stream" {
		switch x.Key {
		case "play", "list", "shuffleList", "append":
			if d.catalog == nil {
				return true, nil
			}
			keys := x.IDs
			if x.Key != "list" && x.Key != "shuffleList" {
				keys = []string{x.Text}
			}
			selected := d.catalog.Select(keys)
			list := streamList{tracks: selected, at: x.Index}
			if x.Key == "shuffleList" && len(selected) > 0 {
				d.a.setShuffle(true)
				list = newShuffledStreamList(selected, -1)
			} else if x.Key == "list" && d.a.queue.Shuffle && len(selected) >= 2 && list.music() {
				list = newShuffledStreamList(selected, x.Index)
			}
			if x.Key == "append" {
				if b == nil || !b.list.music() || len(list.tracks) != 1 || !list.tracks[0].Streaming() {
					d.emit("notice", "Cannot add this track. Refresh the search and try again")
					return true, nil
				}
				if len(b.list.tracks) >= 250 {
					d.emit("notice", "Streaming queue is full")
				} else {
					b.discardNext()
					b.list.tracks = append(b.list.tracks, list.tracks[0])
					d.emit("notice", "Added to streaming queue")
				}
			} else {
				d.tune(list, 0)
			}
		case "select", "drop":
			if b == nil || x.Index < 0 || x.Index >= len(b.list.tracks) {
				return true, nil
			}
			if x.Key == "select" {
				list := b.list
				list.at = x.Index
				d.tune(list, 0)
			} else if x.Index != b.list.at {
				b.discardNext()
				b.list.tracks = slices.Delete(b.list.tracks, x.Index, x.Index+1)
				if x.Index < b.list.at {
					b.list.at--
				}
			}
		case "stop":
			d.stopBroadcast()
		case "web":
			d.stopBroadcast()
			d.pauseMusic()
		}
		d.emit("state", d.snapshot())
		return true, nil
	}
	if b == nil {
		return false, nil
	}
	seek := func(ms int64) {
		if d.tune(b.list, ms) != nil {
			d.a.reportSeek(ms)
		}
		d.emit("state", d.snapshot())
	}
	skip := func(step int) {
		list := b.list
		if i, ok := list.next(step, false); ok {
			list.at = i
			d.tune(list, 0)
		} else if step < 0 && !b.item.Live {
			d.tune(list, 0)
		} else {
			d.emit("notice", "End of streaming queue")
		}
		d.emit("state", d.snapshot())
	}
	toggle := func() {
		if b.idle != "" {
			d.tune(b.list, b.position)
			d.emit("state", d.snapshot())
			return
		}
		if b.buffering {
			if b.retried {
				d.holdStream(b, "Playback interrupted")
			} else {
				d.stopBroadcast()
			}
			d.emit("state", d.snapshot())
			return
		}
		if b.playing {
			_ = b.engine.Pause()
		} else {
			_ = b.engine.Resume()
		}
	}
	if m, ok := msg.(mprisCommandMsg); ok {
		switch m.Cmd {
		case mpris.CmdVolumeUp, mpris.CmdVolumeDown, mpris.CmdMute, mpris.CmdSetVolume:
			return false, nil // Shared player volume is propagated to this stream.
		}
		cmd, listen := d.a.mediaButton(m, b.playing, b.buffering)
		switch cmd {
		case mpris.CmdPlayPause:
			toggle()
		case mpris.CmdNext, mpris.CmdPrevious:
			if b.list.music() {
				if cmd == mpris.CmdNext {
					skip(1)
				} else {
					skip(-1)
				}
			}
		case mpris.CmdStop:
			d.stopBroadcast()
			d.emit("state", d.snapshot())
		case mpris.CmdRewind, mpris.CmdForward, mpris.CmdSeek, mpris.CmdSetPosition:
			if target, next, ok := d.mediaState().SeekTarget(m.Command); ok {
				if next {
					skip(1)
				} else {
					seek(target)
				}
			}
		}
		return true, listen
	}
	if action {
		switch x.Op {
		case "transport":
			switch x.Key {
			case " ":
				toggle()
				return true, nil
			case "n", "p":
				if b.list.music() {
					if x.Key == "n" {
						skip(1)
					} else {
						skip(-1)
					}
					return true, nil
				}
				d.stopBroadcast()
			case "s", "r":
				if b.list.music() {
					b.discardNext()
					if x.Key == "s" {
						on := !b.list.shuffle
						n := b.list.setShuffle(on)
						d.a.setShuffle(on)
						if on {
							if n > 0 {
								d.emit("notice", fmt.Sprintf("Shuffle on · %d tracks randomized", n))
							} else {
								d.emit("notice", "Shuffle on")
							}
						} else {
							d.emit("notice", "Shuffle off")
						}
					} else {
						b.list.repeat = b.list.repeat.Next()
					}
					d.emit("state", d.snapshot())
					return true, nil
				}
			case "[", "]", "{", "}", "\\":
				d.a.adjustLyricTiming(x.Key, b.lyrics.Synced)
				d.emit("state", d.snapshot())
				return true, nil
			}
		case "seek":
			if !b.item.Live && b.item.MS > 0 {
				seek(max(0, min(int64(x.Value), b.item.MS-1)))
			}
			return true, nil
		case "seekBy":
			if !b.item.Live && b.item.MS > 0 {
				seek(max(0, min(b.position+int64(x.Value), b.item.MS-1)))
			}
			return true, nil
		case "lyrics":
			d.fetchStreamLyrics(b)
			d.emit("state", d.snapshot())
			return true, nil
		}
	}
	return false, nil
}
