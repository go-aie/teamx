//go:build darwin || linux

package dsh

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func lockDirectory(dir string) (*os.File, error) {
	// Do not follow a caller-supplied lock symlink.
	fd, err := syscall.Open(filepath.Join(dir, ".lock"), syscall.O_CREAT|syscall.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	syscall.CloseOnExec(fd)
	f := os.NewFile(uintptr(fd), ".lock")
	if err := syscall.Flock(fd, syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		_ = f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) || errors.Is(err, syscall.EAGAIN) {
			return nil, ErrLocked
		}
		return nil, err
	}
	return f, nil
}

func ownProcess(cmd *exec.Cmd)                       { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
func signalPID(pid int, signal syscall.Signal) error { return syscall.Kill(pid, signal) }

// An unnamed socket cannot be reopened as a pipe through a descendant's
// filesystem. Only the DSH parent owns the child end after sandbox startup.
func openCredentialSocket() (*credentialPipe, []*os.File, error) {
	syscall.ForkLock.RLock()
	pair, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err == nil {
		syscall.CloseOnExec(pair[0])
		syscall.CloseOnExec(pair[1])
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return nil, nil, err
	}
	if err := syscall.SetNonblock(pair[0], true); err != nil {
		syscall.Close(pair[0])
		syscall.Close(pair[1])
		return nil, nil, err
	}
	host := os.NewFile(uintptr(pair[0]), "credential-host")
	return &credentialPipe{send: host, receive: host}, []*os.File{os.NewFile(uintptr(pair[1]), "credential-child")}, nil
}
