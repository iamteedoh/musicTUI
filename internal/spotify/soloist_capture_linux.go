//go:build linux

// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: Spotify Soloist PipeWire PCM capture
// ## Date Created: 2026-12-14
// ## Description: Route Soloist audio into a private PipeWire null sink and stream raw float32le PCM into musicTUI's audio bridge.

package spotify

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	soloistCaptureRate     = 44100
	soloistCaptureChannels = 2
	soloistCaptureTimeout  = 3 * time.Second
)

var soloistSinkSeq atomic.Uint64

// CanPipeWireCapture reports whether pactl plus parec or pw-record are
// available and the PipeWire/PulseAudio server answers.
func CanPipeWireCapture() bool {
	if _, err := exec.LookPath("pactl"); err != nil {
		return false
	}
	if _, err := exec.LookPath("parec"); err != nil {
		if _, err := exec.LookPath("pw-record"); err != nil {
			return false
		}
	}
	// Fast-path headless hosts/CI: if neither PULSE_SERVER nor a local runtime
	// socket exists, skip spawning pactl (which can otherwise try to autospawn).
	if strings.TrimSpace(os.Getenv("PULSE_SERVER")) == "" {
		xdg := strings.TrimSpace(os.Getenv("XDG_RUNTIME_DIR"))
		if xdg == "" {
			return false
		}
		_, hasPulse := os.Stat(xdg + "/pulse/native")
		_, hasPW := os.Stat(xdg + "/pipewire-0")
		if hasPulse != nil && hasPW != nil {
			return false
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "pactl", "info")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	return cmd.Run() == nil
}

// SoloistCapture owns a private virtual null sink and a raw f32le PCM capture
// subprocess whose read pipe feeds directly into musicTUI's Rust audio bridge
// (enabling 10-band EQ, 14 visualizers, vocal/percussion analysis, and meters).
type SoloistCapture struct {
	SinkName  string
	PCMReader *os.File // read end of OS pipe delivering 44100 Hz stereo f32le PCM

	moduleID  string
	cmd       *exec.Cmd
	done      chan struct{}
	waitErr   error
	closeOnce sync.Once
}

// Done is closed when the PipeWire capture subprocess exits.
func (c *SoloistCapture) Done() <-chan struct{} {
	if c == nil {
		return nil
	}
	return c.done
}

// StartSoloistCapture creates a private null sink and starts capturing raw PCM.
func StartSoloistCapture() (*SoloistCapture, error) {
	sinkName := fmt.Sprintf("musictui_soloist_%d_%d", os.Getpid(), soloistSinkSeq.Add(1))

	ctx, cancel := context.WithTimeout(context.Background(), soloistCaptureTimeout)
	defer cancel()
	loadCmd := exec.CommandContext(ctx,
		"pactl", "load-module", "module-null-sink",
		"sink_name="+sinkName,
		"rate="+strconv.Itoa(soloistCaptureRate),
		"channels="+strconv.Itoa(soloistCaptureChannels),
		"channel_map=front-left,front-right",
		"sink_properties=device.description=musicTUI-soloist-capture",
	)
	loadCmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := loadCmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("create PipeWire capture sink: %s (%w)", strings.TrimSpace(string(out)), err)
	}
	moduleID := strings.TrimSpace(string(out))
	if moduleID == "" {
		return nil, fmt.Errorf("create PipeWire capture sink: empty module id")
	}

	rPipe, wPipe, err := os.Pipe()
	if err != nil {
		unloadSoloistSink(moduleID)
		return nil, err
	}

	capCmd, err := buildSoloistCaptureCmd(sinkName)
	if err != nil {
		rPipe.Close()
		wPipe.Close()
		unloadSoloistSink(moduleID)
		return nil, err
	}
	capCmd.Stdout = wPipe
	capCmd.Stderr = io.Discard
	if err := capCmd.Start(); err != nil {
		rPipe.Close()
		wPipe.Close()
		unloadSoloistSink(moduleID)
		return nil, fmt.Errorf("start PipeWire capture: %w", err)
	}
	// Child owns write end now; close parent copy so EOF propagates cleanly on exit.
	_ = wPipe.Close()

	done := make(chan struct{})
	capHandle := &SoloistCapture{
		SinkName:  sinkName,
		PCMReader: rPipe,
		moduleID:  moduleID,
		cmd:       capCmd,
		done:      done,
	}
	go func() {
		capHandle.waitErr = capCmd.Wait()
		close(done)
	}()

	// Verify capture did not exit immediately (e.g. failed to open monitor sink).
	select {
	case <-done:
		capHandle.Close()
		return nil, fmt.Errorf("PipeWire capture exited immediately: %v", capHandle.waitErr)
	case <-time.After(150 * time.Millisecond):
	}

	return capHandle, nil
}

func buildSoloistCaptureCmd(sinkName string) (*exec.Cmd, error) {
	if path, err := exec.LookPath("parec"); err == nil {
		return exec.Command(path,
			"--raw",
			"--format=float32le",
			"--rate="+strconv.Itoa(soloistCaptureRate),
			"--channels="+strconv.Itoa(soloistCaptureChannels),
			"--device="+sinkName+".monitor",
			"--latency-msec=40",
			"--client-name=musicTUI",
			"--stream-name=soloist-capture",
		), nil
	}
	if path, err := exec.LookPath("pw-record"); err == nil {
		return exec.Command(path,
			"--container=raw",
			"--format=f32",
			"--rate="+strconv.Itoa(soloistCaptureRate),
			"--channels="+strconv.Itoa(soloistCaptureChannels),
			"--target="+sinkName+".monitor",
			"-",
		), nil
	}
	return nil, fmt.Errorf("neither parec nor pw-record found on PATH")
}

// Close tears down the capture subprocess and unloads the virtual PipeWire sink.
func (c *SoloistCapture) Close() {
	if c == nil {
		return
	}
	c.closeOnce.Do(func() {
		if c.cmd != nil && c.cmd.Process != nil {
			_ = c.cmd.Process.Kill()
		}
		if c.done != nil {
			<-c.done
		}
		if c.PCMReader != nil {
			_ = c.PCMReader.Close()
		}
		if c.moduleID != "" {
			unloadSoloistSink(c.moduleID)
		}
	})
}

func unloadSoloistSink(moduleID string) {
	ctx, cancel := context.WithTimeout(context.Background(), soloistCaptureTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "pactl", "unload-module", moduleID)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	_ = cmd.Run()
}
