//go:build !integration && !e2e

package room

import (
	"errors"
	"os"
	"syscall"
)

// Component fixtures exercise publication and reopen on the local filesystem.
// Ordinary fsync keeps both commit boundaries without asking macOS to flush the
// device cache on every snapshot. Storage tests use the production operations.
type fixtureSnapshotFile struct{ *os.File }

func (f fixtureSnapshotFile) Sync() error {
	return syscall.Fsync(int(f.Fd()))
}

func fixtureSnapshotOps() snapshotOps {
	ops := defaultSnapshotOps()
	// The tree itself is disposable. Directory initialization and replacement
	// are exercised with production operations by the Store tests.
	ops.makeDir = func(dir string) error { return os.MkdirAll(dir, 0700) }
	ops.createTemp = func(dir, pattern string) (snapshotFile, error) {
		f, err := os.CreateTemp(dir, pattern)
		if err != nil {
			return nil, err
		}
		return fixtureSnapshotFile{f}, nil
	}
	ops.syncDir = func(path string) error {
		f, err := os.Open(path)
		if err != nil {
			return err
		}
		return errors.Join(fixtureSnapshotFile{f}.Sync(), f.Close())
	}
	return ops
}
