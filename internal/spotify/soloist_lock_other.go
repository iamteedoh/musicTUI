//go:build !unix

// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: Spotify Soloist data-dir lock (non-Unix)
// ## Date Created: 2026-12-14
// ## Description: Acquire an exclusive lock file before touching shared Soloist runtime files on non-Unix hosts.

package spotify

import (
	"errors"
	"os"
	"path/filepath"
)

type soloistDirLock struct {
	path string
	file *os.File
}

func acquireSoloistLock(dataDir string) (*soloistDirLock, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	lockPath := filepath.Join(dataDir, ".musictui-soloist.lock")
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return nil, ErrSoloistBusy
		}
		return nil, err
	}
	return &soloistDirLock{path: lockPath, file: f}, nil
}

func (l *soloistDirLock) Release() {
	if l == nil {
		return
	}
	if l.file != nil {
		_ = l.file.Close()
		l.file = nil
	}
	if l.path != "" {
		_ = os.Remove(l.path)
		l.path = ""
	}
}
