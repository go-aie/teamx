//go:build amd64 || arm64

package codex

import (
	"context"
	"debug/elf"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
)

// Trust only a native installation controlled by root or the Worker account.
// In particular, never hand credentials to a shell wrapper found on PATH.
func trustedExecutable(_ context.Context, path, _ string) bool {
	for p := path; ; p = filepath.Dir(p) {
		info, err := os.Lstat(p)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0022 != 0 {
			return false
		}
		uid := info.Sys().(*syscall.Stat_t).Uid
		if uid != 0 && uid != uint32(os.Geteuid()) {
			return false
		}
		if p == path && (!info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0) {
			return false
		}
		if p == filepath.Dir(p) {
			break
		}
	}
	file, err := elf.Open(path)
	if err != nil {
		return false
	}
	defer file.Close()
	return runtime.GOARCH == "amd64" && file.Machine == elf.EM_X86_64 || runtime.GOARCH == "arm64" && file.Machine == elf.EM_AARCH64
}
