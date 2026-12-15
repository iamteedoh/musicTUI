// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI and musicGUI media service tests
// ## Date Created: 2026-12-14
// ## Description: Verify player discovery, session handoff and command routing on a private bus.

//go:build linux

package mpris

import (
	"bufio"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
)

func privateBus(t *testing.T) *dbus.Conn {
	t.Helper()
	path, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("no dbus-daemon for the isolated session")
	}
	daemon := exec.CommandContext(t.Context(), path, "--session", "--nofork", "--print-address=1")
	out, err := daemon.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := daemon.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = daemon.Process.Kill(); _ = daemon.Wait() })
	address, err := bufio.NewReader(out).ReadString('\n')
	if err != nil || strings.TrimSpace(address) == "" {
		t.Fatalf("private bus address unavailable: %v", err)
	}
	t.Setenv("DBUS_SESSION_BUS_ADDRESS", strings.TrimSpace(address))
	c, err := dbus.ConnectSessionBus()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func TestIndependentPlayersAndSessionHandoff(t *testing.T) {
	client := privateBus(t)
	tui := New("shared", "musicTUI")
	if tui == nil {
		t.Fatal("terminal failed to register")
	}
	defer tui.Close()
	tui.ShareSession()
	checkpointed := make(chan struct{})
	go func() {
		select {
		case reply := <-tui.Requests():
			close(checkpointed)
			reply <- true
		case <-t.Context().Done():
		}
	}()
	gui := New("shared", "musicGUI")
	if gui == nil {
		t.Fatal("desktop failed to register alongside the terminal")
	}
	defer gui.Close()
	select {
	case <-checkpointed:
	default:
		t.Fatal("saved state was not requested before opening the other player")
	}

	for name, server := range map[string]*Server{"musicGUI": gui, "musicTUI": tui} {
		obj := client.Object(busPrefix+name, objectPath)
		id, err := obj.GetProperty(rootIface + ".Identity")
		if err != nil || id.Value() != name {
			t.Fatalf("wrong identity %v: %v", id, err)
		}
		for method, want := range map[string]MediaCommand{
			"Play": CmdPlay, "Pause": CmdPause, "PlayPause": CmdPlayPause,
			"Next": CmdNext, "Previous": CmdPrevious, "Stop": CmdStop,
		} {
			if err := obj.Call(playerIface+"."+method, 0).Err; err != nil {
				t.Fatal(err)
			}
			select {
			case got := <-server.Commands():
				if got.Cmd != want {
					t.Fatalf("%s.%s sent %v, want %v", name, method, got, want)
				}
			default:
				t.Fatalf("%s.%s was lost", name, method)
			}
		}
	}
	other := New("different", "musicTUI")
	if other == nil {
		t.Fatal("another profile lost access to media controls")
	}
	other.Close()
}

func TestDesktopSeesPlaybackTransitionsOnly(t *testing.T) {
	client := privateBus(t)
	s := New("", "musicTUI")
	if s == nil {
		t.Fatal("cannot register media player")
	}
	defer s.Close()
	obj := client.Object(busPrefix+"musicTUI", objectPath)
	get := func(name string) any {
		t.Helper()
		v, err := obj.GetProperty(playerIface + "." + name)
		if err != nil {
			t.Fatal(err)
		}
		return v.Value()
	}
	if get("PlaybackStatus") != "Stopped" || get("CanPlay") != false {
		t.Fatal("idle player claims playback")
	}
	signals := make(chan *dbus.Signal, 8)
	client.Signal(signals)
	defer client.RemoveSignal(signals)
	if err := client.AddMatchSignal(dbus.WithMatchInterface(propsIface), dbus.WithMatchMember("PropertiesChanged")); err != nil {
		t.Fatal(err)
	}
	state := State{
		Status: "Playing", CanPlay: true, CanNext: true,
		Track: Track{ID: "private/file/path", Title: "Orbit", Artist: "Nova", Album: "Night", LengthUS: 90000000},
	}
	s.Update(state)
	if get("PlaybackStatus") != "Playing" || get("CanGoNext") != true {
		t.Fatal("controls did not follow playback")
	}
	meta := get("Metadata").(map[string]dbus.Variant)
	id := meta["mpris:trackid"].Value().(dbus.ObjectPath)
	if !id.IsValid() || strings.Contains(string(id), "private") || meta["xesam:title"].Value() != "Orbit" || meta["mpris:length"].Value() != int64(90000000) {
		t.Fatalf("invalid public metadata: %v", meta)
	}
	for i := range 20 {
		state.PositionUS = int64(i) * 100000
		s.Update(state)
	}
	state.Status = "Paused"
	s.Update(state)
	if get("Position") != state.PositionUS || get("PlaybackStatus") != "Paused" {
		t.Fatal("paused position unavailable")
	}
	for _, want := range []string{"Playing", "Paused"} {
		select {
		case sig := <-signals:
			changed := sig.Body[1].(map[string]dbus.Variant)
			if changed["PlaybackStatus"].Value() != want || changed["Position"].Value() != nil {
				t.Fatalf("unexpected signal %v, want %s", sig.Body, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("missing state change", want)
		}
	}
}

func TestDesktopPositionAndVolume(t *testing.T) {
	client := privateBus(t)
	s := New("", "musicGUI")
	if s == nil {
		t.Fatal("cannot register media player")
	}
	defer s.Close()
	obj := client.Object(busPrefix+"musicGUI", objectPath)
	track := Track{ID: "current", LengthUS: 80_000_000}
	s.Update(State{Status: "Paused", Track: track, Volume: 75, CanSeek: true, CanPlay: true})
	wantCommand := func(want Command) {
		t.Helper()
		select {
		case got := <-s.Commands():
			if got != want {
				t.Fatalf("got %+v, want %+v", got, want)
			}
		default:
			t.Fatalf("missing command %+v", want)
		}
	}
	if v, err := obj.GetProperty(playerIface + ".Volume"); err != nil || v.Value() != 0.75 {
		t.Fatalf("volume %v, error %v", v, err)
	}
	if err := obj.SetProperty(playerIface+".Volume", 0.29); err != nil {
		t.Fatal(err)
	}
	wantCommand(Command{Cmd: CmdSetVolume, Value: 29})
	if err := obj.SetProperty(playerIface+".Volume", "loud"); err == nil {
		t.Fatal("expected an error for a nonnumeric volume")
	}
	if err := obj.Call(playerIface+".Seek", 0, int64(-5_000_000)).Err; err != nil {
		t.Fatal(err)
	}
	wantCommand(Command{Cmd: CmdSeek, Value: -5_000_000})
	for _, id := range []string{"previous", track.ID} {
		if err := obj.Call(playerIface+".SetPosition", 0, trackPath(id), int64(34_000_000)).Err; err != nil {
			t.Fatal(err)
		}
	}
	wantCommand(Command{Cmd: CmdSetPosition, TrackID: track.ID, Value: 34_000_000})
	signals := make(chan *dbus.Signal, 1)
	client.Signal(signals)
	defer client.RemoveSignal(signals)
	if err := client.AddMatchSignal(dbus.WithMatchInterface(playerIface), dbus.WithMatchMember("Seeked")); err != nil {
		t.Fatal(err)
	}
	s.Seeked(34_000_000)
	select {
	case sig := <-signals:
		if sig.Body[0] != int64(34_000_000) {
			t.Fatalf("wrong seek position: %v", sig.Body)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("missing Seeked signal")
	}
	if v, err := obj.GetProperty(playerIface + ".Position"); err != nil || v.Value() != int64(34_000_000) {
		t.Fatalf("position after seek %v, error %v", v, err)
	}
}
