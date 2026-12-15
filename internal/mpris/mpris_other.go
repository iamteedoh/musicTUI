//go:build !linux

package mpris

// Server is a no-op on non-Linux platforms (no D-Bus).
type Server struct{}

// New returns nil on non-Linux platforms.
func New(profile, identity string) *Server { return nil }

func (s *Server) Update(State) {}

func (s *Server) Seeked(int64) {}

func (s *Server) ShareSession() {}

func (s *Server) Requests() <-chan chan bool { return nil }

// Commands returns nil on non-Linux platforms.
func (s *Server) Commands() <-chan Command { return nil }

// Close is a no-op.
func (s *Server) Close() {}
