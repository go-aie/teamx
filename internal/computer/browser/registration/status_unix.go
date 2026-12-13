//go:build unix

package registration

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"syscall"
)

// The status port never connects to the task socket. Chrome closes stdin
// when the extension is disabled, reloaded or the browser exits.
func Hold(dir string, in io.Reader) error {
	f, err := os.OpenFile(filepath.Join(dir, "status-v3.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_SH); err != nil {
		return err
	}
	_, err = io.Copy(io.Discard, in)
	return err
}

// Serialize exclusive checks so two settings readers cannot detect each other.
var checking sync.Mutex

func Connected(dir string) bool {
	checking.Lock()
	defer checking.Unlock()
	f, err := os.OpenFile(filepath.Join(dir, "status-v3.lock"), os.O_RDWR, 0)
	if err != nil {
		return false
	}
	defer f.Close()
	return errors.Is(syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB), syscall.EWOULDBLOCK)
}
