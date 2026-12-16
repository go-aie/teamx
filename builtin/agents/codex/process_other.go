//go:build !darwin

package codex

import (
	"errors"
	"os"
	"os/exec"
)

// Native execution remains gated to the verified macOS runtime.
func group(*exec.Cmd) {}

func lock(string) (*os.File, error) {
	return nil, errors.New("Codex local execution requires macOS arm64")
}
func settled(int) bool { return false }
