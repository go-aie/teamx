//go:build darwin || (linux && (amd64 || arm64))

package main

import (
	"os"
	"syscall"
)

// Keep one writer for the device receipt even across connector processes.
func lockDevice(root string) (*os.File, error) {
	f, err := os.Open(root)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
