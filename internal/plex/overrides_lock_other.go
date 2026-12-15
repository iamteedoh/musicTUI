//go:build !unix

// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI Plex override lock (fallback)
// ## Date Created: 2026-12-15
// ## Description: Non-Unix fallback for plex_overrides.json serialization.

package plex

import "os"

func lockOverridesFile(dir string) (func(), error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	return func() {}, nil
}
