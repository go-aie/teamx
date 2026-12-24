//go:build darwin || linux

package claude

import (
	"errors"
	"os/exec"
	"syscall"
	"time"
)

func runProcess(cmd *exec.Cmd) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 3 * time.Second
	err := cmd.Run()
	if cmd.Process != nil {
		pid := -cmd.Process.Pid
		if !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH) {
			_ = syscall.Kill(pid, syscall.SIGKILL)
			for deadline := time.Now().Add(3 * time.Second); !errors.Is(syscall.Kill(pid, 0), syscall.ESRCH); {
				if time.Now().After(deadline) {
					return ErrPending
				}
				time.Sleep(10 * time.Millisecond)
			}
		}
	}
	if err != nil {
		return errWork
	}
	return nil
}
