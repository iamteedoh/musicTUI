// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: Player bridge EQ protocol tests
// ## Date Created: 2026-12-12
// ## Description: Check EQ startup, live adjustments and provider changes.

package audio

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/iamteedoh/musicTUI/internal/config"
)

type commandBuffer struct{ bytes.Buffer }

func (*commandBuffer) Close() error { return nil }

func TestDesktopPresetsReachBridgeUnchanged(t *testing.T) {
	e := NewEngine("", "")
	pipe := &commandBuffer{}
	e.stdin, e.started = pipe, true
	stream := json.NewDecoder(pipe)
	for _, preset := range config.Presets {
		if err := e.SetEQ(preset.Gains); err != nil {
			t.Fatal(err)
		}
		if err := e.PlayPlexAt("", "", 0); err != nil {
			t.Fatal(err)
		}
		for _, op := range []string{"eq", "plex"} {
			var got bridgeCommand
			if err := stream.Decode(&got); err != nil {
				t.Fatal(err)
			}
			if got.Cmd != op || got.Gains == nil || *got.Gains != preset.Gains {
				t.Fatalf("%s: %s command lost one or more gains", preset.Name, op)
			}
		}
	}
}

func TestGainsAppliedBeforeAndDuringPlayback(t *testing.T) {
	e := NewEngine("", "")
	curve := [10]int{5, 2, 1, 0, -1, -2, -3}
	if err := e.SetEQ(curve); err != nil || e.Started() {
		t.Fatal("EQ should not start bridge")
	}
	pipe := &commandBuffer{}
	e.stdin = pipe
	e.started = true
	if err := e.PlayTrack("track"); err != nil {
		t.Fatal(err)
	}
	if err := e.SetEQ([10]int{}); err != nil {
		t.Fatal(err)
	}
	if err := e.PlayPlexAt("", "", 1500); err != nil {
		t.Fatal(err)
	}
	stream := json.NewDecoder(pipe)
	for i, cmd := range []string{"play", "eq", "plex"} {
		var got bridgeCommand
		if err := stream.Decode(&got); err != nil {
			t.Fatal(err)
		}
		if i == 1 {
			curve = [10]int{}
		}
		if got.Cmd != cmd || got.Gains == nil || *got.Gains != curve {
			t.Fatal("missing curve in", cmd)
		}
	}
}
