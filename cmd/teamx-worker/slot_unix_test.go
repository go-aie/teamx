//go:build darwin || (linux && (amd64 || arm64))

package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDuplicateWorkerStart(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	slot, err := lockDevice(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer slot.Close()

	err = run(t.Context(), []string{"connect", "http://127.0.0.1:8088", "--state", dir})
	if err == nil || !strings.Contains(err.Error(), "Worker 已在运行") || !strings.Contains(err.Error(), "--max-workers") {
		t.Fatalf("unexpected duplicate start error: %v", err)
	}
	if _, err := lockDevice(filepath.Join(dir, "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("lost directory error: %v", err)
	}
}
