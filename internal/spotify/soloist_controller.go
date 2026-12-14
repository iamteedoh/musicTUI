// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: Spotify Soloist controller
// ## Date Created: 2026-12-14
// ## Description: Supervise the official Spotify Soloist daemon, control playback over local WebSocket, and emit audio.Event updates.

package spotify

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/iamteedoh/musicTUI/internal/audio"
)

const (
	soloistWSReadyTimeout   = 15 * time.Second
	soloistLoginWaitTimeout = 10 * time.Second
)

type soloistEntity struct {
	URI         string `json:"uri"`
	Decorations struct {
		Playback struct {
			DurationMs int64 `json:"duration_ms"`
		} `json:"playback"`
	} `json:"decorations"`
}

type soloistPosition struct {
	PositionMs  int64   `json:"position_ms"`
	TimestampMs int64   `json:"timestamp_ms"`
	Speed       float64 `json:"speed"`
}

type soloistEvent struct {
	Type     string           `json:"type"`
	LoggedIn bool             `json:"logged_in"`
	Status   string           `json:"status"`
	Item     *soloistEntity   `json:"item"`
	Context  *soloistEntity   `json:"context"`
	Position *soloistPosition `json:"position"`
	Command  string           `json:"command"`
	Message  string           `json:"message"`
}

// SoloistController manages a single Soloist daemon + optional PipeWire capture
// + local WebSocket control loop, emitting musicTUI audio.Event updates.
type SoloistController struct {
	opts    SoloistOptions
	events  chan audio.Event
	mu      sync.Mutex
	cmd     *exec.Cmd
	ws      *websocket.Conn
	wsMu    sync.Mutex
	capture *SoloistCapture
	done    chan struct{}
	closed  bool

	// Active track tracking
	loggedIn   bool
	authSeen   bool
	activeURI  string
	playingURI string
	started    bool
	userPaused bool
	finished   bool
	durationMs int64
	maxPosMs   int64
	posAnchor  int64
	posAt      time.Time
	posSpeed   float64
	busyDir    bool
	unpaired   bool
	exitCode   int
	notifyCh   chan struct{}
}

// NewSoloistController prepares a lazy Soloist controller. Call Start() or PlayTrackAt().
func NewSoloistController(opts SoloistOptions) *SoloistController {
	return &SoloistController{
		opts:     opts,
		events:   make(chan audio.Event, 64),
		notifyCh: make(chan struct{}),
	}
}

func (s *SoloistController) Events() <-chan audio.Event { return s.events }

func (s *SoloistController) emit(ev audio.Event) {
	select {
	case s.events <- ev:
	default:
	}
}

func (s *SoloistController) signalLocked() {
	close(s.notifyCh)
	s.notifyCh = make(chan struct{})
}

// Capture returns the active Linux PipeWire capture handle (or nil in direct mode).
func (s *SoloistController) Capture() *SoloistCapture {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.capture
}

// EnsureStarted launches the Soloist daemon (and PipeWire capture on Linux if enabled)
// and waits for WebSocket readiness + paired Spotify Connect login.
func (s *SoloistController) EnsureStarted(ctx context.Context) error {
	s.mu.Lock()
	if s.ws != nil && !s.closed {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	apiKey, _ := ResolveSoloistAPIKey(s.opts.APIKey)
	if apiKey == "" {
		return ErrSoloistNoAPIKey
	}
	binPath, err := ResolveSoloistBinary(s.opts.BinaryPath)
	if err != nil {
		return err
	}
	if _, vErr := CheckSoloistVersion(ctx, binPath); errors.Is(vErr, ErrSoloistExpired) {
		return ErrSoloistExpired
	}

	dataDir := s.opts.DataDir
	if dataDir == "" {
		dataDir, err = SoloistDataDir()
		if err != nil {
			return err
		}
	}
	cacheDir := s.opts.CacheDir
	if cacheDir == "" {
		cacheDir, err = SoloistCacheDir()
		if err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		return err
	}
	if err := WriteSoloistAudioPrefs(dataDir, s.opts.Quality); err != nil {
		return err
	}

	_ = os.Remove(filepath.Join(dataDir, "ws.addr"))
	_ = os.Remove(filepath.Join(dataDir, "ws.port"))

	var capHandle *SoloistCapture
	pipewireSink := ""
	if !s.opts.NoCapture && CanPipeWireCapture() {
		if ch, capErr := StartSoloistCapture(); capErr == nil && ch != nil {
			capHandle = ch
			pipewireSink = ch.SinkName
		}
	}

	device := strings.TrimSpace(s.opts.DeviceName)
	if device == "" {
		device = SoloistDefaultDeviceName
	}
	args := []string{
		"--device-name", device,
		"--api-key", apiKey,
		"--data-dir", dataDir,
		"--cache-dir", cacheDir,
		"--cache-size", strconv.Itoa(soloistCacheSizeMB),
		"--ws", "127.0.0.1:0",
	}
	if pipewireSink != "" {
		args = append(args, "--pipewire-device", pipewireSink, "--initial-volume", "100")
	}

	// Never log cmd.Args since it contains the user's Soloist API key.
	cmd := exec.Command(binPath, args...)
	if pipewireSink != "" {
		cmd.Env = append(os.Environ(), "PULSE_SINK="+pipewireSink)
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		capHandle.Close()
		return err
	}
	cmd.Stdout = cmd.Stderr
	if err := cmd.Start(); err != nil {
		capHandle.Close()
		return fmt.Errorf("start Soloist: %w", err)
	}

	done := make(chan struct{})
	s.mu.Lock()
	s.cmd = cmd
	s.capture = capHandle
	s.done = done
	s.closed = false
	s.loggedIn = false
	s.authSeen = false
	s.busyDir = false
	s.unpaired = false
	s.exitCode = 0
	s.mu.Unlock()

	go s.scanStderr(stderr)
	go s.waitProcess(cmd, done)

	wsURL, err := s.waitWSEndpoint(ctx, dataDir, done)
	if err != nil {
		s.Close()
		return err
	}
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		s.Close()
		return fmt.Errorf("connect Soloist WebSocket: %w", err)
	}
	conn.SetReadLimit(4 << 20)

	s.mu.Lock()
	s.ws = conn
	s.mu.Unlock()

	go s.readLoop(conn)

	if err := s.waitLoggedIn(ctx, dataDir, done); err != nil {
		s.Close()
		return err
	}

	// musicTUI owns shuffle and repeat.
	_ = s.sendCommand(map[string]any{"command": "set_shuffle", "enabled": false})
	_ = s.sendCommand(map[string]any{"command": "set_repeat_track", "enabled": false})
	_ = s.sendCommand(map[string]any{"command": "set_repeat_context", "enabled": false})
	return nil
}

// PairSoloist runs Soloist interactively until paired via Spotify Connect.
func PairSoloist(ctx context.Context, opts SoloistOptions, onReady func(deviceName string)) error {
	opts.NoCapture = true
	apiKey, _ := ResolveSoloistAPIKey(opts.APIKey)
	if apiKey == "" {
		return ErrSoloistNoAPIKey
	}
	binPath, err := ResolveSoloistBinary(opts.BinaryPath)
	if err != nil {
		return err
	}
	dataDir := opts.DataDir
	if dataDir == "" {
		dataDir, err = SoloistDataDir()
		if err != nil {
			return err
		}
	}
	cacheDir := opts.CacheDir
	if cacheDir == "" {
		cacheDir, err = SoloistCacheDir()
		if err != nil {
			return err
		}
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		return err
	}
	_ = os.Remove(filepath.Join(dataDir, "ws.addr"))
	_ = os.Remove(filepath.Join(dataDir, "ws.port"))

	device := strings.TrimSpace(opts.DeviceName)
	if device == "" {
		device = SoloistDefaultDeviceName
	}
	cmd := exec.Command(binPath,
		"--device-name", device,
		"--api-key", apiKey,
		"--data-dir", dataDir,
		"--cache-dir", cacheDir,
		"--cache-size", strconv.Itoa(soloistCacheSizeMB),
		"--ws", "127.0.0.1:0",
	)
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	cmd.Stdout = cmd.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	go io.Copy(io.Discard, stderr)

	s := NewSoloistController(opts)
	done := make(chan struct{})
	go func() {
		_ = cmd.Wait()
		close(done)
	}()

	wsURL, err := s.waitWSEndpoint(ctx, dataDir, done)
	if err != nil {
		return err
	}
	conn, _, err := websocket.DefaultDialer.DialContext(ctx, wsURL, nil)
	if err != nil {
		return err
	}
	defer conn.Close()

	if onReady != nil {
		onReady(device)
	}
	for {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		_ = conn.SetReadDeadline(time.Now().Add(2 * time.Second))
		_, data, err := conn.ReadMessage()
		if err != nil {
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				continue
			}
			return err
		}
		var ev soloistEvent
		if json.Unmarshal(data, &ev) == nil && ev.Type == "auth_state" && ev.LoggedIn {
			return nil
		}
	}
}

func (s *SoloistController) PlayTrackAt(ctx context.Context, trackID string, startMs uint32, durationMs int64) error {
	if err := s.EnsureStarted(ctx); err != nil {
		return err
	}
	uri := trackID
	if !strings.HasPrefix(uri, "spotify:") {
		uri = "spotify:track:" + trackID
	}
	s.mu.Lock()
	s.activeURI = uri
	s.playingURI = ""
	s.started = false
	s.userPaused = false
	s.finished = false
	s.durationMs = durationMs
	s.maxPosMs = 0
	s.posAnchor = int64(startMs)
	s.posAt = time.Now()
	s.posSpeed = 0
	s.mu.Unlock()

	s.emit(audio.Event{Kind: "loading", TrackID: trackID})
	if err := s.sendCommand(map[string]any{"command": "play", "uri": uri}); err != nil {
		return err
	}
	if startMs > 0 {
		_ = s.sendCommand(map[string]any{"command": "seek", "position_ms": int64(startMs)})
	}
	return nil
}

func (s *SoloistController) Pause() error {
	s.mu.Lock()
	s.userPaused = true
	s.posSpeed = 0
	s.mu.Unlock()
	return s.sendCommand(map[string]any{"command": "pause"})
}

func (s *SoloistController) Resume() error {
	s.mu.Lock()
	s.userPaused = false
	s.mu.Unlock()
	return s.sendCommand(map[string]any{"command": "play"})
}

func (s *SoloistController) Stop() error {
	s.mu.Lock()
	s.activeURI = ""
	s.started = false
	s.userPaused = true
	s.posSpeed = 0
	s.mu.Unlock()
	return s.sendCommand(map[string]any{"command": "pause"})
}

func (s *SoloistController) Seek(positionMs uint32) error {
	return s.sendCommand(map[string]any{"command": "seek", "position_ms": int64(positionMs)})
}

func (s *SoloistController) SetVolume(vol int) error {
	// In PipeWire capture mode, keep Soloist at 100% digital gain and let our
	// Rust PCM bridge control volume for full lossless dynamic range.
	if s.Capture() != nil {
		return nil
	}
	vol = max(0, min(100, vol))
	return s.sendCommand(map[string]any{"command": "set_volume", "volume": vol})
}

func (s *SoloistController) sendCommand(payload map[string]any) error {
	s.mu.Lock()
	conn := s.ws
	s.mu.Unlock()
	if conn == nil {
		return errors.New("Soloist not connected")
	}
	payload["type"] = "command"
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	s.wsMu.Lock()
	defer s.wsMu.Unlock()
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	return conn.WriteMessage(websocket.TextMessage, data)
}

func (s *SoloistController) readLoop(conn *websocket.Conn) {
	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var ev soloistEvent
		if json.Unmarshal(data, &ev) != nil {
			continue
		}
		s.handleEvent(ev)
	}
}

func (s *SoloistController) handleEvent(ev soloistEvent) {
	now := time.Now()
	var stopAutoplay bool

	s.mu.Lock()
	switch ev.Type {
	case "auth_state":
		s.authSeen = true
		s.loggedIn = ev.LoggedIn
		s.signalLocked()
	case "playback_state", "playback_changed":
		if ev.Item != nil && ev.Item.URI != "" {
			if s.activeURI != "" && s.playingURI == "" {
				s.playingURI = ev.Item.URI
			} else if s.started && s.playingURI != "" && ev.Item.URI != s.playingURI && ev.Item.URI != s.activeURI && !s.finished {
				s.finished = true
				s.posSpeed = 0
				stopAutoplay = true
			}
			if ev.Item.Decorations.Playback.DurationMs > 0 {
				s.durationMs = ev.Item.Decorations.Playback.DurationMs
			}
		}
		if ev.Position != nil {
			s.posAnchor = max(int64(0), ev.Position.PositionMs)
			s.posAt = now
			s.posSpeed = ev.Position.Speed
			if s.posAnchor > s.maxPosMs {
				s.maxPosMs = s.posAnchor
			}
		}
		switch ev.Status {
		case "playing":
			s.started = true
			s.posSpeed = 1.0
			pos := s.posAnchor
			s.mu.Unlock()
			s.emit(audio.Event{Kind: "playing", PositionMs: pos})
			return
		case "paused":
			pos := s.posAnchor
			ended := s.started && !s.userPaused && !s.finished &&
				((pos <= 1000 && s.maxPosMs >= 2000) || (s.durationMs > 0 && pos >= s.durationMs-2000))
			if ended {
				s.finished = true
			}
			s.posSpeed = 0
			s.mu.Unlock()
			if ended {
				s.emit(audio.Event{Kind: "end_of_track", PositionMs: pos})
			} else {
				s.emit(audio.Event{Kind: "paused", PositionMs: pos})
			}
			return
		case "idle":
			if s.started && !s.userPaused && !s.finished {
				s.finished = true
				s.mu.Unlock()
				s.emit(audio.Event{Kind: "end_of_track"})
				return
			}
		}
	case "position_sync":
		if ev.Position != nil {
			s.posAnchor = max(int64(0), ev.Position.PositionMs)
			s.posAt = now
			s.posSpeed = ev.Position.Speed
			if s.posAnchor > s.maxPosMs {
				s.maxPosMs = s.posAnchor
			}
			pos := s.posAnchor
			s.mu.Unlock()
			s.emit(audio.Event{Kind: "position", PositionMs: pos})
			return
		}
	case "track_changed":
		if ev.Item != nil && ev.Item.URI != "" && s.started && s.playingURI != "" && ev.Item.URI != s.playingURI && ev.Item.URI != s.activeURI && !s.finished {
			s.finished = true
			s.posSpeed = 0
			stopAutoplay = true
		}
	case "error":
		if ev.Message != "" {
			msg := ev.Message
			s.mu.Unlock()
			s.emit(audio.Event{Kind: "error", Error: "Soloist: " + msg})
			return
		}
	}
	s.mu.Unlock()

	if stopAutoplay {
		_ = s.sendCommand(map[string]any{"command": "pause"})
		s.emit(audio.Event{Kind: "end_of_track"})
	}
}

func (s *SoloistController) scanStderr(r io.Reader) {
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		low := strings.ToLower(sc.Text())
		s.mu.Lock()
		if strings.Contains(low, "another session is running") {
			s.busyDir = true
		}
		if strings.Contains(low, "waiting for login") {
			s.unpaired = true
		}
		s.mu.Unlock()
	}
}

func (s *SoloistController) waitProcess(cmd *exec.Cmd, done chan struct{}) {
	err := cmd.Wait()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		}
	}
	s.mu.Lock()
	s.exitCode = code
	s.mu.Unlock()
	close(done)
	if code == SoloistExitExpired {
		s.emit(audio.Event{Kind: "error", Error: ErrSoloistExpired.Error()})
	}
}

func (s *SoloistController) startupErr() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.exitCode == SoloistExitExpired {
		return ErrSoloistExpired
	}
	if s.busyDir {
		return ErrSoloistBusy
	}
	if s.unpaired {
		return ErrSoloistNotPaired
	}
	return fmt.Errorf("Soloist exited unexpectedly (code %d)", s.exitCode)
}

func (s *SoloistController) waitWSEndpoint(ctx context.Context, dataDir string, done <-chan struct{}) (string, error) {
	deadline := time.NewTimer(soloistWSReadyTimeout)
	defer deadline.Stop()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	addrPath := filepath.Join(dataDir, "ws.addr")
	portPath := filepath.Join(dataDir, "ws.port")
	for {
		addrB, aErr := os.ReadFile(addrPath)
		portB, pErr := os.ReadFile(portPath)
		if aErr == nil && pErr == nil {
			addr, port := strings.TrimSpace(string(addrB)), strings.TrimSpace(string(portB))
			if addr != "" && port != "" {
				return "ws://" + net.JoinHostPort(addr, port), nil
			}
		}
		select {
		case <-done:
			return "", s.startupErr()
		case <-ctx.Done():
			return "", ctx.Err()
		case <-deadline.C:
			return "", errors.New("timed out waiting for Soloist WebSocket endpoint")
		case <-tick.C:
		}
	}
}

func (s *SoloistController) waitLoggedIn(ctx context.Context, dataDir string, done <-chan struct{}) error {
	deadline := time.NewTimer(soloistLoginWaitTimeout)
	defer deadline.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for {
		s.mu.Lock()
		loggedIn, authSeen, unpaired, ch := s.loggedIn, s.authSeen, s.unpaired, s.notifyCh
		s.mu.Unlock()
		if loggedIn {
			return nil
		}
		if unpaired || (authSeen && !HasSoloistSession(dataDir)) {
			return ErrSoloistNotPaired
		}
		select {
		case <-ch:
		case <-done:
			return s.startupErr()
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return ErrSoloistNotPaired
		case <-tick.C:
		}
	}
}

// Close shuts down the WebSocket, Soloist daemon, and PipeWire capture sink.
func (s *SoloistController) Close() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.closed = true
	conn := s.ws
	s.ws = nil
	cmd := s.cmd
	s.cmd = nil
	capHandle := s.capture
	s.capture = nil
	s.mu.Unlock()

	if conn != nil {
		_ = conn.Close()
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	capHandle.Close()
}
