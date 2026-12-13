// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicGUI
// ## Date Created: 2026-12-12
// ## Description: Host the embedded desktop interface and route input to the shared player.

//go:build musicgui

package main

import (
	"context"
	"embed"
	"fmt"
	"github.com/iamteedoh/musicTUI/internal/config"
	"github.com/iamteedoh/musicTUI/internal/playerweb"
	"github.com/iamteedoh/musicTUI/internal/studio"
	"github.com/iamteedoh/musicTUI/internal/tui"
	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"io/fs"
	"os"
)

//go:embed desktop/ui
var desktopFiles embed.FS

func init() {
	playerName = "musicGUI"
	launchPlayer = runDesktop
}

type Player struct{ player *tui.Desktop }

func (p *Player) Discover(op, key string) studio.Result { return p.player.Discover(op, key) }
func (p *Player) YouTubeAccount(op, payload string) tui.YTAccountResult {
	return p.player.YouTubeAccount(op, payload)
}
func (p *Player) Service(service, op, q string) string {
	dir, _ := config.ConfigDir()
	return playerweb.Action(dir, service, op, q)
}
func (p *Player) Act(action tui.Action) { p.player.Send(action) }
func (p *Player) Spectrum() tui.Signal  { return p.player.Signal() }

func runDesktop(cfg config.Config, path string) {
	assets, err := fs.Sub(desktopFiles, "desktop/ui")
	if err != nil {
		panic(err)
	}
	d := tui.NewDesktop(cfg, path, Version)
	err = wails.Run(&options.App{
		Title: "musicGUI", Width: 1440, Height: 946, MinWidth: 540, MinHeight: 510,
		BackgroundColour: options.NewRGB(10, 13, 21),
		Linux:            &linux.Options{ProgramName: "musicGUI", WebviewGpuPolicy: linux.WebviewGpuPolicyOnDemand},
		AssetServer:      &assetserver.Options{Assets: assets, Handler: d},
		Bind:             []any{&Player{d}},
		OnStartup: func(ctx context.Context) {
			playerweb.Init(func(name string, value any) { runtime.EventsEmit(ctx, name, value) })
			d.Start(func(name string, value any) { runtime.EventsEmit(ctx, name, value) })
		},
		OnShutdown: func(ctx context.Context) {
			if err := d.Close(); err != nil {
				fmt.Fprintln(os.Stderr, "musicGUI:", err)
			}
		},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
