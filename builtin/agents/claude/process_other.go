//go:build !darwin && !linux

package claude

import "os/exec"

func runProcess(*exec.Cmd) error { return ErrRuntime }
