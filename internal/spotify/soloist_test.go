package spotify

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSoloistVersionParsingAndExpiry(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

	fresh := ParseSoloistVersionOutput("soloist 2026-12-01", now)
	if fresh.Expired || fresh.ExpiringSoon || fresh.DaysLeft < 70 {
		t.Fatalf("expected fresh build, got %+v", fresh)
	}

	soon := ParseSoloistVersionOutput("soloist 2026-09-18", now)
	if soon.Expired || !soon.ExpiringSoon {
		t.Fatalf("expected expiring-soon build, got %+v", soon)
	}

	expired := ParseSoloistVersionOutput("soloist 2026-08-01", now)
	if !expired.Expired {
		t.Fatalf("expected expired build, got %+v", expired)
	}
}

func TestSoloistAudioPrefsAndSessionDetection(t *testing.T) {
	dir := t.TempDir()
	if HasSoloistSession(dir) {
		t.Fatal("empty dir should not report paired session")
	}
	if err := WriteSoloistAudioPrefs(dir, "lossless"); err != nil {
		t.Fatalf("WriteSoloistAudioPrefs: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "settings", "prefs"))
	if err != nil {
		t.Fatalf("read prefs: %v", err)
	}
	if !strings.Contains(string(data), "audio.play_bitrate_enumeration=5") {
		t.Fatalf("prefs missing lossless enumeration: %s", data)
	}
	if HasSoloistSession(dir) {
		t.Fatal("settings dir alone must not count as paired session")
	}
	if err := os.MkdirAll(filepath.Join(dir, "settings", "Users", "alice-user"), 0o700); err != nil {
		t.Fatal(err)
	}
	if !HasSoloistSession(dir) {
		t.Fatal("settings/Users/<user> should detect paired session")
	}
}

func TestSoloistDownloadArchivePlatforms(t *testing.T) {
	for _, tc := range []struct {
		goos, goarch string
		wantArchive  string
		ok           bool
	}{
		{"linux", "amd64", "soloist_release_x86_64.tar.gz", true},
		{"linux", "arm64", "soloist_release_arm64.tar.gz", true},
		{"darwin", "arm64", "soloist_release_osx_arm64.tar.gz", true},
		{"windows", "amd64", "soloist_release_windows_x86_64.zip", true},
		{"darwin", "amd64", "", false},
	} {
		arc, _, ok := SoloistDownloadArchive(tc.goos, tc.goarch)
		if ok != tc.ok || arc != tc.wantArchive {
			t.Errorf("SoloistDownloadArchive(%s, %s) = (%q, %v), want (%q, %v)", tc.goos, tc.goarch, arc, ok, tc.wantArchive, tc.ok)
		}
	}
}

func TestSoloistDirLockExclusive(t *testing.T) {
	dir := t.TempDir()
	lock1, err := acquireSoloistLock(dir)
	if err != nil {
		t.Fatalf("first lock failed: %v", err)
	}
	if _, err := acquireSoloistLock(dir); !errors.Is(err, ErrSoloistBusy) {
		lock1.Release()
		t.Fatalf("second lock error = %v, want ErrSoloistBusy", err)
	}
	lock1.Release()

	lock2, err := acquireSoloistLock(dir)
	if err != nil {
		t.Fatalf("lock after release failed: %v", err)
	}
	lock2.Release()
}

func TestSoloistHandleEventForeignTrackEmitsEndOfTrack(t *testing.T) {
	ctrl := NewSoloistController(SoloistOptions{NoCapture: true})
	ctrl.mu.Lock()
	ctrl.playGen = 7
	ctrl.activeURI = "spotify:track:orig"
	ctrl.playingURI = "spotify:track:orig"
	ctrl.started = true
	ctrl.mu.Unlock()

	ctrl.handleEvent(soloistEvent{
		Type:   "playback_changed",
		Status: "playing",
		Item:   &soloistEntity{URI: "spotify:track:autoplay"},
	})

	select {
	case ev := <-ctrl.Events():
		if ev.Gen != 7 || ev.Event.Kind != "end_of_track" {
			t.Fatalf("got event %+v, want Gen=7 Kind=end_of_track", ev)
		}
	default:
		t.Fatal("expected end_of_track event when Spotify Autoplay switches to a foreign track")
	}
}
