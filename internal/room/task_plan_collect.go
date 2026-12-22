package room

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path"
	"strings"

	"github.com/go-aie/teamx/internal/app/localtasks"
)

// The working path has already been withdrawn. An editor may still own an
// open descriptor. Require two identical bounded reads before parsing bytes.
func collectPlan(dir string) (map[string][]byte, error) {
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return nil, errors.New("副本目录不可用")
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	var previous map[string][]byte
	for range 2 {
		c := planCollector{files: make(map[string][]byte), remaining: localtasks.MaxPackageBytes}
		if err := c.walk(root, info, ""); err != nil {
			return nil, err
		}
		if previous != nil && !maps.EqualFunc(previous, c.files, bytes.Equal) {
			return nil, errors.New("收集时文件发生变化，请停止写入后重试")
		}
		previous = c.files
	}
	return previous, nil
}

type planCollector struct {
	files              map[string][]byte
	remaining, entries int
}

// Pin each parent separately. A symlink or replacement between Lstat and
// Open must not redirect the scan, even to another file inside the copy.
func (c *planCollector) walk(root *os.Root, expected os.FileInfo, prefix string) error {
	info, err := root.Stat(".")
	if err != nil || !os.SameFile(info, expected) {
		return fmt.Errorf("%q: 目录已变化", prefix)
	}
	dir, err := root.Open(".")
	if err != nil {
		return err
	}
	defer dir.Close()
	for {
		entries, err := dir.ReadDir(32)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name := entry.Name()
			key := path.Join(prefix, name)
			c.entries++
			if c.entries > 2*localtasks.MaxFiles || len(key) > 4096 || strings.ContainsAny(name, "\\:\r\n") {
				return fmt.Errorf("%q: 路径无效或条目过多", key)
			}
			before, err := root.Lstat(name)
			if err != nil {
				return err
			}
			if before.IsDir() {
				if key != "tasks" && key != "assets" && !strings.HasPrefix(key, "assets/") {
					return fmt.Errorf("%q: 非任务包目录", key)
				}
				child, err := root.OpenRoot(name)
				if err != nil {
					return err
				}
				err = c.walk(child, before, key)
				child.Close()
				if err != nil {
					return err
				}
				continue
			}
			if !before.Mode().IsRegular() || !singleLinkFile(before) || len(c.files) >= localtasks.MaxFiles {
				return fmt.Errorf("%q: 只允许独立普通文件，最多 %d 个", key, localtasks.MaxFiles)
			}
			data, err := readPlanFile(root, name, before, min(c.remaining, localtasks.MaxFileBytes))
			if err != nil {
				return fmt.Errorf("%q: %w", key, err)
			}
			c.files[key] = data
			c.remaining -= len(data)
		}
	}
}

func readPlanFile(root *os.Root, name string, before os.FileInfo, limit int) ([]byte, error) {
	f, err := openWorkspaceFile(root, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !os.SameFile(before, info) || !singleLinkFile(info) || info.Size() > int64(limit) {
		return nil, errors.New("文件已变化或超过大小限制")
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil || int64(len(data)) != info.Size() {
		return nil, errors.New("未能完整读取文件")
	}
	return data, nil
}
