// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI and musicGUI media buttons
// ## Date Created: 2026-12-14
// ## Description: Route desktop and focused media buttons to the active playback source.

package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/mpris"
	"github.com/iamteedoh/musicTUI/internal/studio"
)

type mprisCommandMsg struct {
	mpris.Command
	direct bool // A terminal or window event did not consume the D-Bus listener.
}

func directButton(cmd mpris.MediaCommand) mprisCommandMsg {
	return mprisCommandMsg{Command: mpris.Command{Cmd: cmd}, direct: true}
}

type mediaPress struct {
	cmd    mpris.MediaCommand
	direct bool
	at     time.Time
}

// Physical media keys are independent of the active text field, menu or
// equalizer. Match key codes only, never user text or a paste.
func terminalMediaKey(k tea.KeyPressMsg) mpris.MediaCommand {
	switch k.Code {
	case tea.KeyMediaPlayPause:
		return mpris.CmdPlayPause
	case tea.KeyMediaPlay:
		return mpris.CmdPlay
	case tea.KeyMediaPause:
		return mpris.CmdPause
	case tea.KeyMediaNext:
		return mpris.CmdNext
	case tea.KeyMediaPrev:
		return mpris.CmdPrevious
	case tea.KeyMediaStop:
		return mpris.CmdStop
	case tea.KeyMediaFastForward:
		return mpris.CmdForward
	case tea.KeyMediaRewind:
		return mpris.CmdRewind
	case tea.KeyRaiseVol:
		return mpris.CmdVolumeUp
	case tea.KeyLowerVol:
		return mpris.CmdVolumeDown
	case tea.KeyMute:
		return mpris.CmdMute
	}
	return ""
}

func (a *App) mediaButton(msg mprisCommandMsg, playing, buffering bool) (mpris.MediaCommand, tea.Cmd) {
	var listen tea.Cmd
	if !msg.direct && a.mprisServer != nil {
		listen = listenMprisCmd(a.mprisServer)
	}
	// Some desktops send both the raw key and a player command. Pair
	// only across sources, so two deliberate presses can skip two songs.
	prev, cmd := a.lastMedia, msg.Cmd
	button := cmd
	if cmd == mpris.CmdSeek {
		button = mpris.CmdForward
		if msg.Value < 0 {
			button = mpris.CmdRewind
		}
	}
	same := prev.cmd == button ||
		prev.cmd == mpris.CmdPlayPause && (button == mpris.CmdPlay || button == mpris.CmdPause) ||
		button == mpris.CmdPlayPause && (prev.cmd == mpris.CmdPlay || prev.cmd == mpris.CmdPause)
	if prev.direct != msg.direct && same && time.Since(prev.at) < 120*time.Millisecond {
		a.lastMedia = mediaPress{}
		return "", listen
	}
	a.lastMedia = mediaPress{button, msg.direct, time.Now()}
	switch cmd {
	case mpris.CmdPlay, mpris.CmdPause:
		// A dedicated Play or Pause is a request for a state, never a
		// toggle. In particular Play must not cancel a loading stream.
		if buffering || (cmd == mpris.CmdPlay) == playing {
			return "", listen
		}
		cmd = mpris.CmdPlayPause
	}
	return cmd, listen
}

func (a App) handleMedia(msg mprisCommandMsg) (tea.Model, tea.Cmd) {
	buffering := a.status == "Loading track..."
	if a.isStreaming() {
		buffering = a.studio.live.buffering
	}
	cmd, listen := a.mediaButton(msg, a.activePlaying(), buffering)
	switch cmd {
	case mpris.CmdSetVolume:
		a.setVolumeAll(int(msg.Value))
		return a, listen
	case mpris.CmdSeek, mpris.CmdSetPosition, mpris.CmdRewind, mpris.CmdForward:
		target, next, ok := a.mediaState().SeekTarget(msg.Command)
		if !ok {
			return a, listen
		}
		if !next {
			action := a.seekTo(target)
			return a, tea.Batch(action, listen)
		}
		cmd = mpris.CmdNext
	}
	if (cmd == mpris.CmdNext || cmd == mpris.CmdPrevious) && a.isStreaming() && !a.studio.live.list.music() {
		return a, listen // No track list on radio. Leave the parked queue alone.
	}
	next, action := a.transportButton(cmd)
	return next, tea.Batch(action, listen)
}

// Reuse the normal transport, including saved positions and end-of-queue
// replay. Sending synthetic letter shortcuts would edit searches or the EQ.
func (a App) transportButton(cmd mpris.MediaCommand) (tea.Model, tea.Cmd) {
	switch cmd {
	case mpris.CmdPlayPause:
		if a.isStreaming() {
			return a, a.streamTogglePlay()
		}
		if a.resumePending && a.playback.Track != nil {
			return a.resumePlayback()
		}
		if a.playback.Track == nil {
			if !a.queue.IsEmpty() {
				return a.playAt(0)
			}
			if a.desktop {
				if t := a.preview(); t != nil {
					return a.trackAction("enter", []model.Track{*t}, 0)
				}
			} else if ts, i := a.selection(); i >= 0 && i < len(ts) {
				return a.trackAction("enter", ts, i)
			}
			a.notice("Select a song to play")
			return a, nil
		}
		if !a.playback.IsPlaying && a.playback.Track.Duration > 0 && a.playback.Position >= a.playback.Track.Duration {
			return a.playAt(min(a.queue.Index+1, a.queue.Len()-1))
		}
		if a.soloistActive && a.soloist != nil {
			if a.playback.IsPlaying {
				_ = a.soloist.Pause()
			} else {
				_ = a.soloist.Resume()
			}
		} else if a.engine != nil {
			if a.playback.IsPlaying {
				_ = a.engine.Pause()
			} else {
				_ = a.engine.Resume()
			}
		}
	case mpris.CmdNext, mpris.CmdPrevious:
		step, advance := 1, a.queue.Skip
		if cmd == mpris.CmdPrevious {
			step, advance = -1, a.queue.Previous
		}
		if a.isStreaming() {
			return a, a.streamSkip(step)
		}
		if a.stepQueue(advance) != nil {
			return a.playAt(a.queue.Index)
		}
		if step > 0 {
			a.notice("End of queue")
		}
	case mpris.CmdStop:
		if a.isStreaming() {
			a.studio.stopBroadcast(&a)
		} else if a.playback.Track != nil {
			if a.soloistActive {
				a.stopSoloistPlayback()
			} else if a.engine != nil && !a.resumePending {
				_ = a.engine.Stop()
			}
			// Preserve the selected queue entry. Play starts it from zero.
			a.playback.IsPlaying, a.resumePending = false, true
			a.playback.Position, a.positionAt = 0, time.Time{}
			a.pendingRetryTrack, a.status = nil, ""
			a.viz.Update(false)
		}
	case mpris.CmdVolumeUp:
		a.setVolumeAll(a.playback.Volume + 5)
	case mpris.CmdVolumeDown:
		a.setVolumeAll(a.playback.Volume - 5)
	case mpris.CmdMute:
		a.toggleMute()
	}
	return a, nil
}

func (a *App) mediaState() mpris.State {
	if a.isStreaming() {
		b := a.studio.live
		return streamMediaState(b.item, b.list, b.playing, b.idle, b.position, a.playback.Volume)
	}
	q, t := &a.queue, a.playback.Track
	state := mpris.State{
		Status:      "Stopped",
		PositionUS:  max(0, a.playback.Position.Microseconds()),
		Volume:      a.playback.Volume,
		CanSeek:     t != nil && t.Duration > 0,
		CanPlay:     t != nil || !q.IsEmpty(),
		CanNext:     !q.IsEmpty() && (q.Index+1 < q.Len() || q.Repeat == model.RepeatContext),
		CanPrevious: !q.IsEmpty(),
	}
	if t == nil {
		if !state.CanPlay {
			if a.desktop {
				state.CanPlay = a.preview() != nil
			} else {
				tracks, i := a.selection()
				state.CanPlay = i >= 0 && i < len(tracks)
			}
		}
		return state
	}
	if a.playback.IsPlaying {
		state.Status = "Playing"
	} else if !(a.resumePending && a.playback.Position == 0) && (t.Duration <= 0 || a.playback.Position < t.Duration) {
		state.Status = "Paused"
	}
	state.Track = mpris.Track{ID: t.ID, Title: t.Name, Artist: t.ArtistNames(), LengthUS: t.Duration.Microseconds()}
	if t.Album != nil {
		state.Track.Album = t.Album.Name
	}
	return state
}

func streamMediaState(item studio.Item, list tuiStreamList, playing bool, idle string, positionMS int64, volume int) mpris.State {
	state := mpris.State{
		Status: "Paused", CanPlay: true, PositionUS: max(0, positionMS) * 1000,
		Volume: volume, CanSeek: !item.Live && item.MS > 0,
		Track: mpris.Track{ID: item.ID, Title: item.Title, Artist: item.Detail, Album: item.Album, LengthUS: item.MS * 1000},
	}
	if playing {
		state.Status = "Playing"
	} else if idle != "" {
		state.Status = "Stopped"
	}
	if list.music() {
		_, state.CanNext = list.next(1, false)
		state.CanPrevious = !item.Live
	}
	return state
}

func (a App) preview() *model.Track {
	if t := a.playback.Track; t != nil {
		return t
	}
	if !a.queue.IsEmpty() {
		return &a.queue.Tracks[0]
	}
	if t := a.featuredTrack(); t != nil {
		return t
	}
	if a.plex.stage == plexBrowse {
		if t := a.plex.list.SelectedTrack(); t != nil {
			return t
		}
	}
	return a.library.SelectedTrack()
}
