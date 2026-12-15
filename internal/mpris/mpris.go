//go:build linux

package mpris

import (
	"context"
	"crypto/sha256"
	"fmt"
	"math"
	"os"
	"sync"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/introspect"
	"github.com/godbus/dbus/v5/prop"
)

const (
	busPrefix    = "org.mpris.MediaPlayer2."
	objectPath   = "/org/mpris/MediaPlayer2"
	playerIface  = "org.mpris.MediaPlayer2.Player"
	rootIface    = "org.mpris.MediaPlayer2"
	propsIface   = "org.freedesktop.DBus.Properties"
	sessionIface = "io.github.iamteedoh.musicTUI.Session"
)

// Server registers one player as an MPRIS media player on the session D-Bus.
// Media key presses from the desktop environment are sent to the Commands channel.
type Server struct {
	conn     *dbus.Conn
	commands chan Command
	requests chan chan bool
	profile  string
	identity string
	state    State
	mu       sync.Mutex
	closed   bool
}

// New creates and starts an MPRIS server. Returns nil if D-Bus is unavailable.
func New(profile, identity string) *Server {
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		return nil
	}

	s := &Server{
		conn:     conn,
		commands: make(chan Command, 16),
		profile:  profile,
		identity: identity,
		state:    State{Status: "Stopped"},
		requests: make(chan chan bool),
	}

	// Export each method only on its own interface. In particular, the
	// MPRIS Seek command takes a time offset, unlike Go's io.Seeker.
	button := func(cmd MediaCommand) func() *dbus.Error {
		return func() *dbus.Error {
			s.send(Command{Cmd: cmd})
			return nil
		}
	}
	noop := func() *dbus.Error { return nil }
	for iface, methods := range map[string]map[string]any{
		rootIface:  {"Raise": noop, "Quit": noop},
		propsIface: {"Get": s.Get, "GetAll": s.GetAll, "Set": s.Set},
		playerIface: {
			"PlayPause": button(CmdPlayPause), "Play": button(CmdPlay), "Pause": button(CmdPause),
			"Next": button(CmdNext), "Previous": button(CmdPrevious), "Stop": button(CmdStop),
			"Seek": s.seekRelative, "SetPosition": s.SetPosition,
		},
	} {
		if err := conn.ExportMethodTable(methods, objectPath, iface); err != nil {
			conn.Close()
			return nil
		}
	}

	// Export introspection so D-Bus tools can discover us
	info := introspect.NewIntrospectable(&introspect.Node{
		Name: objectPath,
		Interfaces: []introspect.Interface{
			introspect.IntrospectData,
			prop.IntrospectData,
			{
				Name: rootIface,
				Methods: []introspect.Method{
					{Name: "Quit"},
					{Name: "Raise"},
				},
				Properties: []introspect.Property{
					{Name: "CanQuit", Type: "b", Access: "read"},
					{Name: "CanRaise", Type: "b", Access: "read"},
					{Name: "HasTrackList", Type: "b", Access: "read"},
					{Name: "Identity", Type: "s", Access: "read"},
					{Name: "DesktopEntry", Type: "s", Access: "read"},
					{Name: "SupportedUriSchemes", Type: "as", Access: "read"},
					{Name: "SupportedMimeTypes", Type: "as", Access: "read"},
				},
			},
			{
				Name: playerIface,
				Methods: []introspect.Method{
					{Name: "PlayPause"},
					{Name: "Next"},
					{Name: "Previous"},
					{Name: "Stop"},
					{Name: "Play"},
					{Name: "Pause"},
					{Name: "Seek", Args: []introspect.Arg{{Name: "Offset", Type: "x", Direction: "in"}}},
					{Name: "SetPosition", Args: []introspect.Arg{
						{Name: "TrackId", Type: "o", Direction: "in"},
						{Name: "Position", Type: "x", Direction: "in"},
					}},
				},
				Signals: []introspect.Signal{
					{Name: "Seeked", Args: []introspect.Arg{{Name: "Position", Type: "x"}}},
				},
				Properties: []introspect.Property{
					{Name: "CanGoNext", Type: "b", Access: "read"},
					{Name: "CanGoPrevious", Type: "b", Access: "read"},
					{Name: "CanPlay", Type: "b", Access: "read"},
					{Name: "CanPause", Type: "b", Access: "read"},
					{Name: "CanControl", Type: "b", Access: "read"},
					{Name: "PlaybackStatus", Type: "s", Access: "read"},
					{Name: "Position", Type: "x", Access: "read"},
					{Name: "Volume", Type: "d", Access: "readwrite"},
					{Name: "Metadata", Type: "a{sv}", Access: "read"},
					{Name: "CanSeek", Type: "b", Access: "read"},
				},
			},
		},
	})
	if err := conn.Export(info, objectPath, "org.freedesktop.DBus.Introspectable"); err != nil {
		conn.Close()
		return nil
	}

	// The two launchers need independent controls, even when sharing a
	// profile. Ask the other launcher for its bookmark before restore.
	name := busPrefix + identity
	peer := busPrefix + "musicTUI"
	if identity == "musicTUI" {
		peer = busPrefix + "musicGUI"
	}
	reply, err := conn.RequestName(name, dbus.NameFlagDoNotQueue)
	if err == nil && reply == dbus.RequestNameReplyExists {
		// An earlier instance (possibly an installed build) owns the
		// primary name. Do not take its keys or leave this one unreachable.
		if s.checkpoint(name) {
			peer = ""
		}
		reply, err = conn.RequestName(fmt.Sprintf("%s.instance%d", name, os.Getpid()), dbus.NameFlagDoNotQueue)
	}
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		conn.Close()
		return nil
	}
	if peer != "" {
		s.checkpoint(peer)
	}
	return s
}

func (s *Server) checkpoint(name string) bool {
	if s.profile == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 600*time.Millisecond)
	defer cancel()
	var saved bool
	call := s.conn.Object(name, objectPath).CallWithContext(ctx, sessionIface+".Checkpoint", dbus.FlagNoAutoStart, s.profile)
	return call.Store(&saved) == nil && saved
}

// A separate interface keeps this request out of the standard MPRIS API.
// The only input is a profile fingerprint. No paths or tracks travel over D-Bus.
type sessionService struct{ server *Server }

func (s sessionService) Checkpoint(profile string) (bool, *dbus.Error) {
	if profile == "" || profile != s.server.profile {
		return false, nil
	}
	timer := time.NewTimer(500 * time.Millisecond)
	defer timer.Stop()
	reply := make(chan bool, 1)
	select {
	case s.server.requests <- reply:
	case <-timer.C:
		return false, nil
	}
	select {
	case ok := <-reply:
		return ok, nil
	case <-timer.C:
		return false, nil
	}
}

func (s *Server) ShareSession() {
	_ = s.conn.Export(sessionService{s}, objectPath, sessionIface)
}

func (s *Server) Requests() <-chan chan bool { return s.requests }

// Commands returns the channel that receives media key commands.
func (s *Server) Commands() <-chan Command {
	return s.commands
}

// Close shuts down the MPRIS server.
func (s *Server) Close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.closed = true
		close(s.commands)
		s.conn.Close()
	}
}

func (s *Server) send(cmd Command) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		select {
		case s.commands <- cmd:
		default:
		}
	}
}

func (s *Server) seekRelative(offset int64) *dbus.Error {
	if offset != 0 {
		s.send(Command{Cmd: CmdSeek, Value: offset})
	}
	return nil
}

func (s *Server) SetPosition(track dbus.ObjectPath, position int64) *dbus.Error {
	s.mu.Lock()
	current := s.state.Track
	s.mu.Unlock()
	if position >= 0 && position < current.LengthUS && track == trackPath(current.ID) {
		s.send(Command{Cmd: CmdSetPosition, Value: position, TrackID: current.ID})
	}
	return nil
}

// Seeked is a discrete event. Normal position samples never emit signals.
func (s *Server) Seeked(us int64) {
	s.mu.Lock()
	s.state.PositionUS = us
	s.mu.Unlock()
	_ = s.conn.Emit(objectPath, playerIface+".Seeked", us)
}

func trackPath(id string) dbus.ObjectPath {
	// Source IDs may contain URL components. Only expose an opaque path.
	return dbus.ObjectPath(fmt.Sprintf("%s/track/t%x", objectPath, sha256.Sum256([]byte(id))))
}

func metadata(track Track) map[string]dbus.Variant {
	props := make(map[string]dbus.Variant)
	if track == (Track{}) {
		return props
	}
	props["mpris:trackid"] = dbus.MakeVariant(trackPath(track.ID))
	props["xesam:title"] = dbus.MakeVariant(track.Title)
	if track.Artist != "" {
		props["xesam:artist"] = dbus.MakeVariant([]string{track.Artist})
	}
	if track.Album != "" {
		props["xesam:album"] = dbus.MakeVariant(track.Album)
	}
	if track.LengthUS > 0 {
		props["mpris:length"] = dbus.MakeVariant(track.LengthUS)
	}
	return props
}

// Update publishes transitions only. Playback ticks and visualizer frames
// must never cause bus traffic or repeated metadata encoding.
func (s *Server) Update(next State) {
	s.mu.Lock()
	old := s.state
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.state = next
	s.mu.Unlock()
	// Position is available on demand. MPRIS excludes it from
	// PropertiesChanged, including while playback is advancing.
	old.PositionUS = next.PositionUS
	if old == next {
		return
	}

	changed := make(map[string]dbus.Variant)
	if next.Status != old.Status {
		changed["PlaybackStatus"] = dbus.MakeVariant(next.Status)
	}
	if next.Track != old.Track {
		changed["Metadata"] = dbus.MakeVariant(metadata(next.Track))
	}
	if next.CanPlay != old.CanPlay {
		changed["CanPlay"] = dbus.MakeVariant(next.CanPlay)
		changed["CanPause"] = dbus.MakeVariant(next.CanPlay)
	}
	if next.CanNext != old.CanNext {
		changed["CanGoNext"] = dbus.MakeVariant(next.CanNext)
	}
	if next.CanPrevious != old.CanPrevious {
		changed["CanGoPrevious"] = dbus.MakeVariant(next.CanPrevious)
	}
	if next.CanSeek != old.CanSeek {
		changed["CanSeek"] = dbus.MakeVariant(next.CanSeek)
	}
	if next.Volume != old.Volume {
		changed["Volume"] = dbus.MakeVariant(float64(next.Volume) / 100)
	}
	_ = s.conn.Emit(objectPath, propsIface+".PropertiesChanged", playerIface, changed, []string{})
}

// org.freedesktop.DBus.Properties
func (s *Server) Get(iface, name string) (dbus.Variant, *dbus.Error) {
	if iface == playerIface && name == "Position" {
		s.mu.Lock()
		pos := s.state.PositionUS
		s.mu.Unlock()
		return dbus.MakeVariant(pos), nil
	}
	props, err := s.GetAll(iface)
	if err != nil {
		return dbus.Variant{}, err
	}
	if v, ok := props[name]; ok {
		return v, nil
	}
	return dbus.Variant{}, prop.ErrPropNotFound
}

func (s *Server) GetAll(iface string) (map[string]dbus.Variant, *dbus.Error) {
	switch iface {
	case rootIface:
		return map[string]dbus.Variant{
			"CanQuit":             dbus.MakeVariant(false),
			"CanRaise":            dbus.MakeVariant(false),
			"HasTrackList":        dbus.MakeVariant(false),
			"Identity":            dbus.MakeVariant(s.identity),
			"DesktopEntry":        dbus.MakeVariant(s.identity),
			"SupportedUriSchemes": dbus.MakeVariant([]string{}),
			"SupportedMimeTypes":  dbus.MakeVariant([]string{}),
		}, nil
	case playerIface:
		s.mu.Lock()
		state := s.state
		s.mu.Unlock()
		return map[string]dbus.Variant{
			"CanGoNext":      dbus.MakeVariant(state.CanNext),
			"CanGoPrevious":  dbus.MakeVariant(state.CanPrevious),
			"CanPlay":        dbus.MakeVariant(state.CanPlay),
			"CanPause":       dbus.MakeVariant(state.CanPlay),
			"CanControl":     dbus.MakeVariant(true),
			"CanSeek":        dbus.MakeVariant(state.CanSeek),
			"Volume":         dbus.MakeVariant(float64(state.Volume) / 100),
			"PlaybackStatus": dbus.MakeVariant(state.Status),
			"Position":       dbus.MakeVariant(state.PositionUS),
			"Metadata":       dbus.MakeVariant(metadata(state.Track)),
		}, nil
	}
	return nil, prop.ErrIfaceNotFound
}

func (s *Server) Set(iface, name string, value dbus.Variant) *dbus.Error {
	if iface == playerIface && name == "Volume" {
		level, ok := value.Value().(float64)
		if !ok || math.IsNaN(level) || math.IsInf(level, 0) {
			return prop.ErrInvalidArg
		}
		s.send(Command{Cmd: CmdSetVolume, Value: int64(math.Round(max(0, min(level, 1)) * 100))})
		return nil
	}
	return prop.ErrReadOnly
}
