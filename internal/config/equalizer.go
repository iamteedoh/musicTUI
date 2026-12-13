// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: music equalizer presets
// ## Date Created: 2026-12-12
// ## Description: Share band levels and bypass across the terminal and desktop players.

package config

type Gains [10]int
type Preset struct {
	Name  string
	Gains Gains
}

var Presets = []Preset{
	{"Flat", Gains{}},
	{"Bass Boost", Gains{6, 5, 4, 2, 0, -1, 0, 0, 1, 1}},
	{"Electronic", Gains{5, 4, 2, 0, -2, -1, 1, 3, 4, 4}},
	{"Rock", Gains{4, 3, 1, -1, -2, 0, 2, 4, 4, 2}},
	{"Pop", Gains{-1, 1, 3, 4, 3, 1, 0, 0, 2, 2}},
	{"Hip Hop", Gains{5, 5, 3, 1, 0, 1, 2, 0, 2, 3}},
	{"Jazz", Gains{3, 2, 1, 2, -1, -1, 0, 1, 2, 3}},
	{"Classical", Gains{3, 2, 1, 0, 0, 0, -1, -2, -2, -3}},
	{"Acoustic", Gains{2, 2, 1, 0, 1, 2, 3, 2, 2, 1}},
	{"Vocal", Gains{-4, -3, -2, 0, 2, 4, 4, 2, 0, -1}},
	{"Late Night", Gains{-5, -4, -2, 0, 1, 2, 1, 0, -2, -4}},
}

func (g Gains) Name() string {
	for _, p := range Presets {
		if p.Gains == g {
			return p.Name
		}
	}
	return "Custom"
}

func (c Config) ActiveEQ() Gains {
	if c.Bypass {
		return Gains{}
	}
	return c.Equalizer
}

func (c *Config) CycleEQ(delta int) {
	index := 0
	for i, p := range Presets {
		if c.Equalizer == p.Gains {
			index = i
			break
		}
	}
	c.Equalizer = Presets[(index+delta+len(Presets))%len(Presets)].Gains
	c.Bypass = false
}
