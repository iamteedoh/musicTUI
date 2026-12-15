//go:build unix

// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: Spotify Soloist data-dir lock (Unix)
// ## Date Created: 2026-12-14
// ## Description: Acquire an exclusive non-blocking flock before touching shared Soloist runtime files.

package spotify

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

type soloistDirLock struct {
	file *os.File
}

func acquireSoloistLock(dataDir string) (*soloistDirLock, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, err
	}
	lockPath := filepath.Join(dataDir, ".musictui-soloist.lock")
	f, err := os.OpenFile(lockPath, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, ErrSoloistBusy
		}
		return nil, err
	}
	return &soloistDirLock{file: f}, nil
}

func (l *soloistDirLock) Release() {
	if l == nil || l.file == nil {
		return
	}
	_ = syscall.Flock(int(l.file.Fd()), syscall.LOCK_UN)
	_ = l.file.Close()
	l.file = nil
}
