// SPDX-License-Identifier: AGPL-3.0-or-later
// ## Author: iamteedoh
// ## Name of Program: musicTUI bridge cache tests
// ## Date Created: 2026-12-12
// ## Description: Verify different running releases can keep independent audio engines.

package main

import (
	"os"
	"testing"
)

func TestCacheBridgeKeepsTheRunningVersion(t *testing.T) {
	root := t.TempDir()
	first := cacheBridge(root, bridgeName(), []byte("engine one"))
	second := cacheBridge(root, bridgeName(), []byte("engine two"))
	if first == second || first == "" || second == "" {
		t.Fatal("audio builds share the same executable")
	}
	b, err := os.ReadFile(first)
	if err != nil || string(b) != "engine one" {
		t.Fatal("running binary was replaced")
	}
	if second != cacheBridge(root, bridgeName(), []byte("engine two")) {
		t.Fatal("cache miss on identical build")
	}
}
