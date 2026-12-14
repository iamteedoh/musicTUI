// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI Spotify Soloist integration
// ## Date Created: 2026-12-14
// ## Description: Route optional Spotify Soloist playback and Linux PipeWire PCM capture through musicTUI's audio bridge.

package tui

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/iamteedoh/musicTUI/internal/audio"
	"github.com/iamteedoh/musicTUI/internal/model"
	sp "github.com/iamteedoh/musicTUI/internal/spotify"
)

type soloistEventMsg struct {
	Event audio.Event
}

func listenSoloistCmd(ctrl *sp.SoloistController) tea.Cmd {
	if ctrl == nil {
		return nil
	}
	ch := ctrl.Events()
	return func() tea.Msg {
		ev, ok := <-ch
		if !ok {
			return nil
		}
		return soloistEventMsg{Event: ev}
	}
}

func (a App) useSoloist() bool {
	return strings.EqualFold(strings.TrimSpace(a.config.Spotify.Backend), "soloist")
}

func (a App) soloistOptions() sp.SoloistOptions {
	return sp.SoloistOptions{
		APIKey:     a.config.Spotify.SoloistAPIKey,
		BinaryPath: a.config.Spotify.SoloistPath,
		DeviceName: a.config.Spotify.SoloistDevice,
		Quality:    a.config.Spotify.SoloistQuality,
		NoCapture:  a.config.Spotify.SoloistNoCapture,
	}
}

func (a *App) playSpotifySoloist(track model.Track, start uint32) (tea.Cmd, error) {
	if a.engine != nil {
		_ = a.engine.Stop()
	}
	if a.soloist == nil {
		a.soloist = sp.NewSoloistController(a.soloistOptions())
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := a.soloist.EnsureStarted(ctx); err != nil {
		return nil, err
	}

	// On Linux with PipeWire capture active, route the raw float32le PCM
	// monitor pipe straight into musicTUI's Rust audio bridge so 10-band EQ,
	// 14 vocal/percussion visualizers, Audio Telemetry, and volume all work!
	if capHandle := a.soloist.Capture(); capHandle != nil && capHandle.PCMReader != nil && a.soloistPCM == nil && a.bridgePath != "" {
		pcmEngine := audio.NewEngine(a.bridgePath, "")
		pcmEngine.DesktopAnalysis = true
		_ = pcmEngine.SetVolume(a.playback.Volume)
		_ = pcmEngine.SetEQ(a.config.ActiveEQ())
		if err := pcmEngine.PlayPCM(capHandle.PCMReader, 0); err == nil {
			a.soloistPCM = pcmEngine
			a.viz.SetSpectrum(pcmEngine.Spectrum)
		} else {
			pcmEngine.Close()
		}
	} else if a.soloistPCM != nil {
		a.viz.SetSpectrum(a.soloistPCM.Spectrum)
	}

	if err := a.soloist.PlayTrackAt(ctx, track.ID, start, track.Duration.Milliseconds()); err != nil {
		return nil, err
	}
	_ = a.soloist.SetVolume(a.playback.Volume)
	a.soloistActive = true
	if !a.soloistListening {
		a.soloistListening = true
		return listenSoloistCmd(a.soloist), nil
	}
	return nil, nil
}

func (a *App) stopSoloistPlayback() {
	if a.soloist != nil && a.soloistActive {
		_ = a.soloist.Stop()
	}
	a.soloistActive = false
	if a.engine != nil {
		a.viz.SetSpectrum(a.engine.Spectrum)
	}
}

func (a *App) closeSoloist() {
	a.soloistActive = false
	a.soloistListening = false
	if a.soloistPCM != nil {
		a.soloistPCM.Close()
		a.soloistPCM = nil
	}
	if a.soloist != nil {
		a.soloist.Close()
		a.soloist = nil
	}
}
