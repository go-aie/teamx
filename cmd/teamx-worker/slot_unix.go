//go:build darwin || (linux && (amd64 || arm64))

package main

import (
	"errors"
	"fmt"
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
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, errors.New("当前设备的 Worker 已在运行，无需重复启动。\n如需调整并发上限，请先停止原进程，再使用 --max-workers 参数重新启动。")
		}
		return nil, fmt.Errorf("无法锁定 Worker 设备目录 %q：%w", root, err)
	}
	return f, nil
}
