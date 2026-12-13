// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI output volume
// ## Date Created: 2026-12-12
// ## Description: Follow Linux output level and mute for desktop visuals only.

//go:build musicgui

package tui

import (
	"bufio"
	"context"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type outputVolumeMsg struct {
	ctx     context.Context
	percent int
}

func (d *Desktop) syncOutputWatch() {
	active := d.volumeReactive && (d.a.playback.IsPlaying || d.live != nil && d.live.playing) && runtime.GOOS == "linux"
	if active == (d.stopOutputWatch != nil) {
		return
	}
	if !active {
		d.stopOutputWatch()
		d.stopOutputWatch = nil
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.stopOutputWatch = cancel
	d.outputWatchers.Go(func() {
		watchOutput(ctx, func(percent int) {
			d.program.Send(outputVolumeMsg{ctx, percent})
		})
	})
}

// Neither tool is required for playback. Leave the player slider in control
// if the output server is unavailable or disappears during a session.
func watchOutput(ctx context.Context, publish func(int)) {
	pactl, _ := exec.LookPath("pactl")
	wpctl, _ := exec.LookPath("wpctl")
	last := -1
	update := func(percent int) {
		if percent != last && ctx.Err() == nil {
			last = percent
			publish(percent)
		}
	}
	for ctx.Err() == nil {
		if pactl != "" {
			subscribeOutput(ctx, pactl, update)
		}
		if ctx.Err() != nil {
			return
		}
		if wpctl == "" && pactl == "" {
			update(100)
			return
		}
		// WirePlumber-only systems have no pactl subscription. Sample while
		// playing and occasionally retry a disconnected PulseAudio server.
		for i := 0; i < 10 && ctx.Err() == nil; i++ {
			level := 100
			if wpctl != "" {
				if out, ok := volumeCommand(ctx, wpctl, "get-volume", "@DEFAULT_AUDIO_SINK@"); ok {
					level = wireVolume(out)
				}
			}
			update(level)
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
		}
	}
}

func volumeCommand(ctx context.Context, path string, args ...string) (string, bool) {
	timeout, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	cmd := exec.CommandContext(timeout, path, args...)
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err == nil
}

func wireVolume(s string) int {
	fields := strings.Fields(s)
	if len(fields) < 2 || fields[0] != "Volume:" {
		return 100
	}
	if strings.Contains(s, "[MUTED]") {
		return 0
	}
	v, err := strconv.ParseFloat(fields[1], 64)
	if err != nil || !(v >= 0 && v < 1) {
		return 100
	}
	return int(v*100 + .5)
}

func pulseVolume(s string) int {
	// Use the louder channel so a balance adjustment doesn't look like mute.
	peak := -1
	for _, field := range strings.Fields(s) {
		value, ok := strings.CutSuffix(field, "%")
		if !ok {
			continue
		}
		if n, err := strconv.Atoi(value); err == nil {
			peak = max(peak, n)
		}
	}
	if peak < 0 {
		return 100
	}
	return min(100, peak)
}

func readOutput(ctx context.Context, pactl string) int {
	sink := os.Getenv("PULSE_SINK")
	if sink == "" {
		sink = "@DEFAULT_SINK@"
	}
	mute, ok := volumeCommand(ctx, pactl, "get-sink-mute", sink)
	if ok && mute == "Mute: yes" {
		return 0
	}
	if out, ok := volumeCommand(ctx, pactl, "get-sink-volume", sink); ok {
		return pulseVolume(out)
	}
	return 100
}

// PipeWire's PulseAudio service and native PulseAudio both provide these
// notifications. Coalesce slider bursts and ignore client events from our
// own read-only queries. No periodic subprocess runs on this path.
func subscribeOutput(ctx context.Context, pactl string, publish func(int)) {
	cmd := exec.CommandContext(ctx, pactl, "subscribe")
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	pipe, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return
	}
	changes := make(chan struct{}, 1)
	go func() {
		defer close(changes)
		scanner := bufio.NewScanner(pipe)
		for scanner.Scan() {
			event := scanner.Text()
			if strings.Contains(event, " on sink ") || strings.Contains(event, " on server ") {
				select {
				case changes <- struct{}{}:
				default:
				}
			}
		}
	}()
	publish(readOutput(ctx, pactl))
	for range changes {
		time.Sleep(35 * time.Millisecond)
		if ctx.Err() == nil {
			publish(readOutput(ctx, pactl))
		}
	}
	_ = cmd.Wait()
}
