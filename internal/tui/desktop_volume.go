// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI output volume
// ## Date Created: 2026-12-12
// ## Description: Follow Linux output level and mute for desktop visuals only.

//go:build musicgui

package tui

import (
	"context"
	"runtime"
)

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
