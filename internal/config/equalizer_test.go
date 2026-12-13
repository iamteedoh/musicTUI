// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: Player equalizer tests
// ## Date Created: 2026-12-12
// ## Description: Check every preset, flat bypass and persistence for both frontends.

package config

import "testing"

func TestSharedPresets(t *testing.T) {
	t.Setenv(DirEnvVar, t.TempDir())
	c := Default()
	if len(Presets) < 10 || c.Equalizer.Name() != "Flat" {
		t.Fatal("missing presets")
	}
	for _, p := range Presets {
		if p.Name != c.Equalizer.Name() || c.ActiveEQ() != p.Gains {
			t.Fatalf("duplicate or skipped %s", p.Name)
		}
		if err := Save(c); err != nil {
			t.Fatal(err)
		}
		c = Load()
		if c.ActiveEQ() != p.Gains {
			t.Fatalf("lost %s", p.Name)
		}
		c.CycleEQ(1)
	}
	if c.Equalizer.Name() != "Flat" {
		t.Fatal("did not wrap")
	}
	c.CycleEQ(-1)
	if c.Equalizer != Presets[len(Presets)-1].Gains {
		t.Fatal("backward step failed")
	}
}
