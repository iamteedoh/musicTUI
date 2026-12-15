// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI and musicGUI media controls
// ## Date Created: 2026-12-14
// ## Description: Share playback button names and public player state across platforms.

package mpris

// MediaCommand uses the standard KeyboardEvent names so a focused window
// can deliver the same commands as the desktop's media service.
type MediaCommand string

const (
	CmdPlayPause  MediaCommand = "MediaPlayPause"
	CmdPlay       MediaCommand = "MediaPlay"
	CmdPause      MediaCommand = "MediaPause"
	CmdNext       MediaCommand = "MediaTrackNext"
	CmdPrevious   MediaCommand = "MediaTrackPrevious"
	CmdStop       MediaCommand = "MediaStop"
	CmdForward    MediaCommand = "MediaFastForward"
	CmdRewind     MediaCommand = "MediaRewind"
	CmdVolumeUp   MediaCommand = "AudioVolumeUp"
	CmdVolumeDown MediaCommand = "AudioVolumeDown"
	CmdMute       MediaCommand = "AudioVolumeMute"

	// Parameterized controls supplied by desktop media shortcuts.
	CmdSeek        MediaCommand = "Seek"
	CmdSetPosition MediaCommand = "SetPosition"
	CmdSetVolume   MediaCommand = "SetVolume"
)

// Command carries seeks in microseconds and per-player volume in percent.
// TrackID pins an absolute seek to the song the controller displayed.
type Command struct {
	Cmd     MediaCommand
	Value   int64
	TrackID string
}

// State is copied on the player loop. No library URLs, credentials, or
// references to mutable queue data are needed by the desktop.
type State struct {
	Status                        string
	PositionUS                    int64
	Volume                        int
	Track                         Track
	CanSeek                       bool
	CanPlay, CanNext, CanPrevious bool
}

type Track struct {
	ID, Title, Artist, Album string
	LengthUS                 int64
}

// SeekTarget converts both keyboard and desktop seeks to the player's
// milliseconds. MPRIS treats a relative seek past the end as Next.
func (s State) SeekTarget(c Command) (ms int64, next, ok bool) {
	length, pos := s.Track.LengthUS, s.PositionUS
	if !s.CanSeek || length <= 0 {
		return 0, false, false
	}
	switch c.Cmd {
	case CmdSetPosition:
		if c.TrackID != s.Track.ID || c.Value < 0 || c.Value >= length {
			return 0, false, false
		}
		pos = c.Value
	case CmdSeek:
		if c.Value > length-pos {
			return 0, true, s.CanNext
		}
		pos += c.Value
	case CmdForward:
		pos += 10_000_000
	case CmdRewind:
		pos -= 10_000_000
	default:
		return 0, false, false
	}
	return max(0, min(pos, length-1)) / 1000, false, true
}
