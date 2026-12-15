package model

import (
	"math/rand/v2"
	"slices"
)

// Queue manages an ordered list of tracks for playback.
type Queue struct {
	Tracks     []Track
	Index      int // currently playing index, -1 = none
	Shuffle    bool
	Repeat     RepeatMode
	origTracks []Track
}

// NewQueue creates an empty queue.
func NewQueue() Queue {
	return Queue{Index: -1}
}

// SetQueue replaces the queue with a new track list, starting at startIdx.
func (q *Queue) SetQueue(tracks []Track, startIdx int) {
	q.Tracks = make([]Track, len(tracks))
	copy(q.Tracks, tracks)
	q.origTracks = nil
	q.Index = startIdx
	if len(q.Tracks) == 0 {
		q.Index = -1
	} else if q.Index >= len(q.Tracks) || q.Index < -1 {
		q.Index = 0
	}
}

// SetQueueShuffled replaces the queue with tracks in random order and enables
// shuffle mode, preserving the original order so turning shuffle off restores it.
// If startIdx is in range, that track is placed first at index 0; if startIdx < 0,
// all tracks are shuffled including the opener.
func (q *Queue) SetQueueShuffled(tracks []Track, startIdx int) {
	q.origTracks = make([]Track, len(tracks))
	copy(q.origTracks, tracks)
	q.Tracks = make([]Track, len(tracks))
	copy(q.Tracks, tracks)
	q.Shuffle = true
	if len(q.Tracks) == 0 {
		q.Index = -1
		return
	}
	if startIdx >= 0 && startIdx < len(q.Tracks) {
		q.Tracks[0], q.Tracks[startIdx] = q.Tracks[startIdx], q.Tracks[0]
		rest := q.Tracks[1:]
		rand.Shuffle(len(rest), func(i, j int) { rest[i], rest[j] = rest[j], rest[i] })
	} else {
		rand.Shuffle(len(q.Tracks), func(i, j int) { q.Tracks[i], q.Tracks[j] = q.Tracks[j], q.Tracks[i] })
	}
	q.Index = 0
}

// SetShuffle toggles random playback order on or off. Turning shuffle on saves
// the current order, places the active track first (if any), and randomizes the
// rest. Turning shuffle off restores the saved order while keeping the current
// track selected. Returns the number of tracks randomized when turning on.
func (q *Queue) SetShuffle(on bool) int {
	if on {
		q.Shuffle = true
		if len(q.Tracks) < 2 {
			if len(q.origTracks) == 0 && len(q.Tracks) > 0 {
				q.origTracks = append([]Track(nil), q.Tracks...)
			}
			return 0
		}
		if len(q.origTracks) == 0 {
			q.origTracks = append([]Track(nil), q.Tracks...)
		}
		if q.Index >= 0 && q.Index < len(q.Tracks) {
			current := q.Tracks[q.Index]
			others := make([]Track, 0, len(q.Tracks)-1)
			others = append(others, q.Tracks[:q.Index]...)
			others = append(others, q.Tracks[q.Index+1:]...)
			rand.Shuffle(len(others), func(i, j int) { others[i], others[j] = others[j], others[i] })
			q.Tracks = append([]Track{current}, others...)
			q.Index = 0
			return len(others)
		}
		rand.Shuffle(len(q.Tracks), func(i, j int) { q.Tracks[i], q.Tracks[j] = q.Tracks[j], q.Tracks[i] })
		return len(q.Tracks)
	}

	q.Shuffle = false
	if len(q.origTracks) == 0 {
		return 0
	}
	var currentID string
	if cur := q.Current(); cur != nil {
		currentID = cur.ID
	}
	restored := q.origTracks
	q.origTracks = nil
	q.Tracks = restored
	if currentID != "" {
		q.Index = -1
		for i, t := range q.Tracks {
			if t.ID == currentID {
				q.Index = i
				break
			}
		}
	} else if q.Index >= len(q.Tracks) {
		q.Index = len(q.Tracks) - 1
	}
	return 0
}

// ApplyToOriginal lets metadata updates keep the saved unshuffled order in sync.
func (q *Queue) ApplyToOriginal(fn func([]Track)) {
	if len(q.origTracks) > 0 {
		fn(q.origTracks)
	}
}

// Current returns the currently playing track, or nil if none.
func (q *Queue) Current() *Track {
	if q.Index >= 0 && q.Index < len(q.Tracks) {
		return &q.Tracks[q.Index]
	}
	return nil
}

// Next advances to the next track and returns it.
// Returns nil if at the end with no repeat.
func (q *Queue) Next() *Track {
	if len(q.Tracks) == 0 {
		return nil
	}

	if q.Repeat == RepeatTrack && q.Index >= 0 {
		return q.Current()
	}

	q.Index++
	if q.Index >= len(q.Tracks) {
		if q.Repeat == RepeatContext {
			if q.Shuffle && len(q.Tracks) >= 2 {
				lastID := q.Tracks[len(q.Tracks)-1].ID
				rand.Shuffle(len(q.Tracks), func(i, j int) { q.Tracks[i], q.Tracks[j] = q.Tracks[j], q.Tracks[i] })
				if q.Tracks[0].ID == lastID {
					q.Tracks[0], q.Tracks[1] = q.Tracks[1], q.Tracks[0]
				}
			}
			q.Index = 0
		} else {
			q.Index = len(q.Tracks) - 1
			return nil // end of queue
		}
	}
	return q.Current()
}

// Previous goes back one track and returns it.
func (q *Queue) Previous() *Track {
	if len(q.Tracks) == 0 {
		return nil
	}

	q.Index--
	if q.Index < 0 {
		if q.Repeat == RepeatContext {
			q.Index = len(q.Tracks) - 1
		} else {
			q.Index = 0
		}
	}
	return q.Current()
}

// IsEmpty returns true if the queue has no tracks.
func (q *Queue) IsEmpty() bool {
	return len(q.Tracks) == 0
}

// Len returns the number of tracks in the queue.
func (q *Queue) Len() int {
	return len(q.Tracks)
}

// Insert keeps the same occurrence playing, even with duplicate track IDs.
// A queue built before playback begins has Index -1.
func (q *Queue) Insert(at int, tracks ...Track) {
	if at < 0 || at > q.Len() {
		return
	}
	q.Tracks = slices.Insert(q.Tracks, at, tracks...)
	if q.Shuffle && len(q.origTracks) > 0 {
		q.origTracks = append(q.origTracks, tracks...)
	}
	if at <= q.Index {
		q.Index += len(tracks)
	}
}

// Remove leaves playback decisions to the caller when removing the current row.
func (q *Queue) Remove(at int) {
	if at < 0 || at >= q.Len() {
		return
	}
	removed := q.Tracks[at]
	q.Tracks = slices.Delete(q.Tracks, at, at+1)
	if q.Shuffle && len(q.origTracks) > 0 {
		for i, t := range q.origTracks {
			if t.ID == removed.ID {
				q.origTracks = slices.Delete(q.origTracks, i, i+1)
				break
			}
		}
	}
	if at == q.Index {
		q.Index = -1
	} else if at < q.Index {
		q.Index--
	}
}

func (q *Queue) Move(from, to int) {
	if from == to || min(from, to) < 0 || max(from, to) >= q.Len() {
		return
	}
	current := q.Index == from
	item := q.Tracks[from]
	q.Remove(from)
	q.Insert(to, item)
	if current {
		q.Index = to
	}
}

// A manual skip always advances, including while repeating one song.
func (q *Queue) Skip() *Track {
	repeat := q.Repeat
	if repeat == RepeatTrack {
		q.Repeat = RepeatOff
	}
	t := q.Next()
	q.Repeat = repeat
	return t
}
