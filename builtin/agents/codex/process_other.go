//go:build !darwin && (!linux || (!amd64 && !arm64))

package codex

import (
	"context"
	"errors"
	"os"
	"os/exec"
)

func group(*exec.Cmd) {}

func lock(string) (*os.File, error) {
	return nil, errors.New("Codex local execution unavailable on this platform")
}
func settled(int) bool                                       { return false }
func trustedExecutable(context.Context, string, string) bool { return false }
