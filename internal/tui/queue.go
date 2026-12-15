// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI queue controls
// ## Date Created: 2026-12-12
// ## Description: Edit a listening queue without changing provider playlists.

package tui

import (
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/iamteedoh/musicTUI/internal/model"
	"github.com/iamteedoh/musicTUI/internal/tui/components"
)

type queueEdit struct {
	returnFocus model.FocusMode
	undo        *model.Track
	undoAt      int
	clear       bool
	replace     []model.Track
	replaceAt   int
	changed     bool
}

func (a *App) notice(s string) {
	a.noticeText = s
	a.noticeUntil = time.Now().Add(2400 * time.Millisecond)
}

func (a *App) noticeLong(s string) {
	a.noticeText = s
	a.noticeUntil = time.Now().Add(5000 * time.Millisecond)
}

func (a *App) toggleQueue() {
	if a.focus == model.FocusRight {
		a.focus = a.edit.returnFocus
		a.edit.clear = false
	} else {
		a.edit.returnFocus = a.focus
		a.focus = model.FocusRight
		a.queueCursor = max(0, a.queue.Index)
	}
	a.status = ""
}

// Return the visible source list, never a different provider's selection.
func (a App) selection() ([]model.Track, int) {
	if a.focus != model.FocusContent || a.immersive {
		return nil, -1
	}
	switch a.view {
	case model.ViewPlex:
		if a.plex.stage == plexBrowse && !a.plex.filtering {
			return a.plex.list.Tracks, a.plex.list.Selected
		}
	case model.ViewLibrary:
		return a.library.Tracks, a.library.Selected
	case model.ViewPlaylists:
		p := a.activeLists()
		if p.Mode == components.PlaylistModeTracks {
			return p.Tracks, p.TrackSelected
		}
	case model.ViewSearch:
		if kind, _ := a.search.SelectedItem(); a.search.ResultsFocused && kind == "track" {
			return a.search.Results.Tracks, a.search.TrackIndex()
		}
	}
	return nil, -1
}

func (a *App) queueChanged() {
	a.mixFade = 0
	if a.mix != nil {
		a.mix.confirmed = false
	}
	a.edit.changed = true
	a.edit.undo = nil
	a.status = ""
}

func (a *App) setRepeat(mode model.RepeatMode) {
	a.queue.Repeat = mode
	a.playback.Repeat = mode
}

func (a *App) setShuffle(on bool) {
	a.queue.Shuffle = on
	a.playback.Shuffle = on
}

// Repeat one belongs to the song the listener chose to loop. A new
// selection should carry on through the queue, including after a skip.
func (a *App) leaveRepeatOne() {
	if a.queue.Repeat == model.RepeatTrack {
		a.setRepeat(model.RepeatOff)
	}
}

// Follow the playing occurrence only if the listener hasn't moved away
// to browse or edit another row. Track IDs can occur more than once.
func (a *App) stepQueue(step func() *model.Track) *model.Track {
	previous := a.queue.Index
	track := step()
	if track != nil && a.queue.Index != previous {
		a.leaveRepeatOne()
		if a.queueCursor == previous && a.actions == nil && !a.modal.Active && !a.edit.clear {
			a.queueCursor = a.queue.Index
		}
	}
	return track
}

func (a App) playAt(index int) (tea.Model, tea.Cmd) {
	if index < 0 || index >= a.queue.Len() {
		return a, nil
	}
	a.queue.Index = index
	a.edit.changed = true
	a.noticeText = ""
	return a.Update(PlayTrackMsg{Track: a.queue.Tracks[index]})
}

func (a App) replaceQueue(tracks []model.Track, i int) (tea.Model, tea.Cmd) {
	a.queueChanged()
	a.leaveRepeatOne()
	a.queuePlex = nil
	if tracks[i].PlexPart != "" {
		a.queuePlex = a.plex.client
	}
	if a.queue.Shuffle && len(tracks) >= 2 {
		a.queue.SetQueueShuffled(tracks, i)
		a.playback.Shuffle = true
		return a.playAt(0)
	}
	a.queue.SetQueue(tracks, i)
	return a.playAt(i)
}

func (a App) shufflePlay(tracks []model.Track) (tea.Model, tea.Cmd) {
	if len(tracks) == 0 {
		a.notice("No tracks to shuffle")
		return a, nil
	}
	a.queueChanged()
	a.leaveRepeatOne()
	a.queuePlex = nil
	for _, t := range tracks {
		if t.PlexPart != "" {
			a.queuePlex = a.plex.client
			break
		}
	}
	a.queue.SetQueueShuffled(tracks, -1)
	a.playback.Shuffle = true
	a.queueCursor = 0
	m, cmd := a.playAt(0)
	next := m.(App)
	next.notice(fmt.Sprintf("Shuffling %d songs", len(tracks)))
	return next, cmd
}

// Enter never implicitly queues an entire album, playlist or library.
func (a App) trackAction(key string, tracks []model.Track, i int) (tea.Model, tea.Cmd) {
	t := tracks[i]
	if key == "S" {
		return a.saveToPlaylist(t)
	}
	if key == "L" || key == "A" || key == "Z" {
		if a.view == model.ViewPlaylists && a.activeLists().TracksLoading {
			a.notice("Wait for the playlist to finish loading")
			return a, nil
		}
	}
	if key == "Z" {
		return a.shufflePlay(tracks)
	}
	if key == "L" {
		if a.queue.Len() > 0 {
			a.edit.replace, a.edit.replaceAt = tracks, i
			a.modal.ShowConfirm("Replace queue?", fmt.Sprintf("Play this list from track %d of %d? Your current queue will be replaced.", i+1, len(tracks)), components.ActionReplaceQueue, "")
			return a, nil
		}
		return a.replaceQueue(tracks, i)
	}
	if t.PlexPart != "" {
		if a.queuePlex != nil && a.queuePlex != a.plex.client {
			for _, song := range a.queue.Tracks {
				if song.PlexPart != "" {
					a.notice("Queue uses another Plex connection. Open Q and clear it first.")
					return a, nil
				}
			}
		}
		a.queuePlex = a.plex.client
	}
	a.queueChanged()
	q := &a.queue
	switch key {
	case "enter", "N":
		a.leaveRepeatOne()
		if current := q.Current(); current != nil && current.ID == t.ID {
			if key == "N" {
				a.notice("Already playing  ·  " + t.Name)
				return a, nil
			}
			return a.playAt(q.Index)
		}
		// Promote an upcoming copy instead of inserting a second one.
		next := q.Index + 1
		if pos := trackIndex(q.Tracks[next:], t.ID); pos >= 0 {
			q.Move(next+pos, next)
		} else {
			q.Insert(next, t)
		}
		if key == "N" {
			a.notice("Playing next  ·  " + t.Name)
			return a, nil
		}
		return a.playAt(next)
	case "a":
		q.Insert(q.Len(), t)
		a.notice(fmt.Sprintf("Added to queue  ·  %d total  ·  %s", q.Len(), t.Name))
	case "A":
		// Starting a song and then queueing its list shouldn't play the
		// opener twice. Keep any duplicates within the list itself.
		if q.Index == q.Len()-1 && q.Current() != nil && q.Current().ID == tracks[0].ID {
			tracks = tracks[1:]
		}
		q.Insert(q.Len(), tracks...)
		a.notice(fmt.Sprintf("Added %d songs  ·  %d in queue", len(tracks), q.Len()))
	}
	return a, nil
}

func (a *App) stopSong() {
	if a.engine != nil && a.playback.Track != nil && !a.resumePending {
		_ = a.engine.Stop()
	}
	a.resumePending = false
	a.pendingRetryTrack = nil
	a.playback.Track = nil
	a.playback.Position = 0
	a.playback.IsPlaying = false
	a.library.PlayingTrackID = ""
	a.playlist.PlayingTrackID = ""
	a.lyrics = components.NewLyrics()
	a.artwork.LoadURL("")
	a.previewURL = ""
	a.viz.Reset()
	a.viz.Update(false)
	a.queue.Index = -1
}

func (a *App) clearQueue(keep bool) {
	a.queueChanged()
	a.edit.clear = false
	a.queueCursor = 0
	keepShuffle := a.queue.Shuffle
	if keep && a.playback.Track != nil {
		a.queue.SetQueue([]model.Track{*a.playback.Track}, 0)
		a.setShuffle(keepShuffle)
		a.notice("Queue cleared  ·  kept the current song")
	} else {
		a.stopSong()
		a.queue = model.NewQueue()
		a.setShuffle(keepShuffle)
		a.queuePlex = nil
		a.notice("Queue cleared")
	}
	a.setRepeat(model.RepeatOff)
}

func (a App) handleRightKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	key := keyName(msg)
	// Streaming queue navigation when a YouTube/SoundCloud streaming queue is active.
	if a.isStreaming() && a.studio.live.list.music() {
		b := a.studio.live
		n := len(b.list.tracks)
		i := min(max(0, a.queueCursor), max(0, n-1))
		switch key {
		case "esc", "h", "left":
			a.toggleQueue()
			return a, nil
		case "x":
			a.studio.stopBroadcast(&a)
			a.notice("Returned to saved music queue")
			return a, nil
		case "j", "down":
			if n > 0 {
				a.queueCursor = min(n-1, i+1)
			}
		case "k", "up":
			a.queueCursor = max(0, i-1)
		case "enter":
			return a, a.streamSelect(i)
		case "d", "delete":
			a.streamDrop(i)
			a.queueCursor = min(max(0, a.queueCursor), max(0, len(b.list.tracks)-1))
		}
		return a, nil
	}
	q := &a.queue
	if q.IsEmpty() {
		a.queueCursor = 0
	} else {
		a.queueCursor = min(max(0, a.queueCursor), q.Len()-1)
	}
	i := a.queueCursor
	if a.edit.clear {
		switch key {
		case "y", "Y":
			a.clearQueue(false)
		case "k", "K":
			if a.playback.Track != nil {
				a.clearQueue(true)
			}
		case "n", "esc":
			a.edit.clear = false
		}
		return a, nil
	}
	if key == "esc" || key == "h" || key == "left" {
		a.toggleQueue()
		return a, nil
	}
	if key == "u" && a.edit.undo != nil {
		at := min(a.edit.undoAt, q.Len())
		q.Insert(at, *a.edit.undo)
		a.queueCursor = at
		a.edit.undo = nil
		a.notice("Restored to queue")
		return a, nil
	}
	if q.IsEmpty() {
		return a, nil
	}
	switch key {
	case "j", "down":
		a.queueCursor = min(q.Len()-1, i+1)
	case "k", "up":
		a.queueCursor = max(0, i-1)
	case "pgdown":
		a.queueCursor = min(q.Len()-1, i+10)
	case "pgup":
		a.queueCursor = max(0, i-10)
	case "home":
		a.queueCursor = 0
	case "end":
		a.queueCursor = q.Len() - 1
	case "enter":
		a.leaveRepeatOne()
		return a.playAt(i)
	case "J", "K", "shift+down", "shift+up":
		to := i + 1
		if key == "K" || key == "shift+up" {
			to = i - 1
		}
		if to >= 0 && to < q.Len() {
			q.Move(i, to)
			a.queueCursor = to
			a.queueChanged()
		}
	case "c":
		a.edit.clear = true
		a.noticeText = ""
	case "S":
		return a.saveToPlaylist(q.Tracks[i])
	case "d", "delete", "x":
		a.queueChanged()
		removed := q.Tracks[i]
		a.edit.undo, a.edit.undoAt = &removed, i
		current := q.Index == i
		q.Remove(i)
		a.queueCursor = max(0, min(i, q.Len()-1))
		if current {
			a.leaveRepeatOne()
			playing := a.playback.IsPlaying
			if i < q.Len() && playing {
				return a.playAt(i)
			}
			a.stopSong()
			if i < q.Len() {
				a.stageSong(i, 0)
			}
		}
		a.notice("Removed  ·  u undo  ·  " + removed.Name)
	}
	return a, nil
}

func (a *App) toggleShuffle() {
	on := !a.queue.Shuffle
	follow := a.queueCursor == a.queue.Index
	n := a.queue.SetShuffle(on)
	a.playback.Shuffle = a.queue.Shuffle
	if !a.queue.IsEmpty() {
		a.queueChanged()
		if follow && a.queue.Index >= 0 {
			a.queueCursor = a.queue.Index
		} else {
			a.queueCursor = min(max(0, a.queueCursor), a.queue.Len()-1)
		}
	}
	if on {
		if n > 0 {
			a.notice(fmt.Sprintf("Shuffle on · %d tracks randomized", n))
		} else {
			a.notice("Shuffle on")
		}
	} else {
		a.notice("Shuffle off")
	}
}
