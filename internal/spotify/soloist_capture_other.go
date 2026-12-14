//go:build !linux

// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: Spotify Soloist capture stub
// ## Date Created: 2026-12-14
// ## Description: Non-Linux stub (Soloist outputs directly to Core Audio / WASAPI).

package spotify

import "os"

// SoloistCapture is a no-op stub on non-Linux platforms where Soloist outputs
// directly to the OS audio stack.
type SoloistCapture struct {
	SinkName  string
	PCMReader *os.File
}

func CanPipeWireCapture() bool                      { return false }
func StartSoloistCapture() (*SoloistCapture, error) { return nil, nil }
func (c *SoloistCapture) Done() <-chan struct{}     { return nil }
func (c *SoloistCapture) Close()                    {}
