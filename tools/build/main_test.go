// SPDX-License-Identifier: AGPL-3.0-or-later
package main

import (
	"strings"
	"testing"
)

func TestDetectLinuxDistroFamily(t *testing.T) {
	cases := []struct {
		name      string
		osRelease string
		want      string
	}{
		{
			name:      "arch",
			osRelease: "NAME=\"Arch Linux\"\nID=arch\n",
			want:      "arch",
		},
		{
			name:      "omarchy",
			osRelease: "NAME=\"Omarchy\"\nID=omarchy\nID_LIKE=arch\n",
			want:      "arch",
		},
		{
			name:      "ubuntu",
			osRelease: "NAME=\"Ubuntu\"\nID=ubuntu\nID_LIKE=debian\n",
			want:      "debian",
		},
		{
			name:      "fedora",
			osRelease: "NAME=\"Fedora Linux\"\nID=fedora\n",
			want:      "fedora",
		},
		{
			name:      "unknown",
			osRelease: "NAME=\"Custom\"\nID=custom\n",
			want:      "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := detectLinuxDistroFamily(tc.osRelease); got != tc.want {
				t.Fatalf("detectLinuxDistroFamily(%q) = %q, want %q", tc.osRelease, got, tc.want)
			}
		})
	}
}

func TestLinuxDepsHint(t *testing.T) {
	archGUI := linuxDepsHint("arch", true)
	if !strings.Contains(archGUI, "webkit2gtk-4.1") || !strings.Contains(archGUI, "pacman -S --needed") {
		t.Fatalf("unexpected arch GUI hint: %s", archGUI)
	}
	archTUI := linuxDepsHint("arch", false)
	if strings.Contains(archTUI, "webkit2gtk-4.1") {
		t.Fatalf("TUI hint should not require webkit2gtk-4.1: %s", archTUI)
	}
	debGUI := linuxDepsHint("debian", true)
	if !strings.Contains(debGUI, "libwebkit2gtk-4.1-dev") {
		t.Fatalf("unexpected debian GUI hint: %s", debGUI)
	}
	fedGUI := linuxDepsHint("fedora", true)
	if !strings.Contains(fedGUI, "webkit2gtk4.1-devel") {
		t.Fatalf("unexpected fedora GUI hint: %s", fedGUI)
	}
	unknownGUI := linuxDepsHint("", true)
	if !strings.Contains(unknownGUI, "Arch / Omarchy") || !strings.Contains(unknownGUI, "Debian / Ubuntu") || !strings.Contains(unknownGUI, "Fedora") {
		t.Fatalf("unknown distro hint should list all supported families: %s", unknownGUI)
	}
}
