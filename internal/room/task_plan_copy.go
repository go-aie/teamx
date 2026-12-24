package room

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// The Room owns the files and their lifetime. Only an admitted direct DSH
// turn can obtain a writable path. Held copies are never a source for save.
type planCopies struct {
	mu      sync.Mutex
	closed  bool
	changed func()
	root    string
	turn    context.Context
	directTurn
	dirs map[uint64]planDirectory
}

type planDirectory struct {
	path      string
	info      os.FileInfo
	duplicate *duplicateEdit
}

func (d planDirectory) matches() bool {
	info, err := os.Lstat(d.path)
	return err == nil && info.IsDir() && os.SameFile(info, d.info)
}

func (c *planCopies) held(seq uint64) string {
	return filepath.Join(c.root, "held-"+strconv.FormatUint(seq, 10))
}

// Before any new Session runs, retire paths left by abnormal termination.
// No user-supplied (or serialized absolute) path participates in cleanup.
func (c *planCopies) init(roomDir string) error {
	c.root = filepath.Join(roomDir, "plan-edits")
	c.dirs = make(map[uint64]planDirectory)
	if err := c.checkRoot(); err != nil {
		return err
	}
	list, err := os.ReadDir(c.root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, entry := range list {
		name := entry.Name()
		if strings.HasPrefix(name, ".stage-") {
			if err := os.RemoveAll(filepath.Join(c.root, name)); err != nil {
				return err
			}
		} else if suffix, ok := strings.CutPrefix(name, "work-"); ok {
			id, _, _ := strings.Cut(suffix, "-")
			seq, err := strconv.ParseUint(id, 10, 64)
			if err != nil || seq == 0 || !entry.IsDir() {
				return ErrInvalid
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			c.dirs[seq] = planDirectory{path: filepath.Join(c.root, name), info: info}
		}
	}
	return c.retire()
}

func (c *planCopies) checkRoot() error {
	info, err := os.Lstat(c.root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return ErrInvalid
	}
	return nil
}

func (c *planCopies) begin(ctx context.Context, after, through uint64) func() {
	c.mu.Lock()
	c.turn, c.after, c.through = ctx, after, through
	c.mu.Unlock()
	finish := sync.OnceFunc(func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.turn = nil
		if err := c.retire(); err != nil {
			c.closed = true // fail closed until service cleanup retries
		}
	})
	stop := context.AfterFunc(ctx, finish)
	return func() { stop(); finish() }
}

func (c *planCopies) admitted(seq uint64) bool {
	return !c.closed && c.turn != nil && c.turn.Err() == nil && seq > c.after && seq <= c.through
}

func (c *planCopies) retire() error {
	var result error
	for seq := range c.dirs {
		result = errors.Join(result, c.freeze(seq))
	}
	return result
}

func (c *planCopies) freeze(seq uint64) error {
	dir, ok := c.dirs[seq]
	if !ok || c.checkRoot() != nil || !dir.matches() {
		return invalidField("edit", "未保存。原副本目录已被移动或替换，请先核对。")
	}
	if err := os.Rename(dir.path, c.held(seq)); err != nil {
		return err
	}
	delete(c.dirs, seq)
	if c.changed != nil {
		c.changed()
	}
	return syncDirectory(c.root)
}

func (c *planCopies) close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	return c.retire()
}

// Caller holds mu through selection, collection and settlement.
func (c *planCopies) open(seq uint64, workspace string, files map[string][]byte) (string, error) {
	if !c.admitted(seq) {
		return "", &requestDiagnostic{
			cause: ErrIdentity, Field: "source_seq", Outcome: "not_applied",
			Message: "未打开编辑副本。只能用本轮的改稿消息编辑计划。",
			Hint:    "本轮仅一个请求时用 tasks open --edit，省略 --source-seq。多条请求请指定本轮改稿消息序号。目标不明时先向用户确认。",
		}
	}
	if dir, ok := c.dirs[seq]; ok {
		if !dir.matches() {
			return "", invalidField("edit", "副本已不可用，请重新发起请求。")
		}
		return dir.path, nil
	}
	if _, err := os.Lstat(c.held(seq)); !errors.Is(err, os.ErrNotExist) {
		return "", invalidField("edit", "该请求已有未结清副本。请先核对，确认恢复后使用新消息。")
	}
	work, err := filepath.EvalSymlinks(workspace)
	if err != nil {
		return "", err
	}
	room, err := filepath.EvalSymlinks(filepath.Dir(c.root))
	if err != nil || !filepath.IsAbs(work) || pathWithin(work, room) {
		return "", invalidField("edit", "无法在项目之外准备副本。")
	}
	if err := makeDurableDir(c.root); err != nil {
		return "", err
	}
	stage, err := os.MkdirTemp(c.root, ".stage-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(stage)
	if err = writePlanCopy(stage, files); err != nil {
		return "", err
	}
	info, err := os.Lstat(stage)
	if err != nil {
		return "", err
	}
	dir := filepath.Join(c.root, fmt.Sprintf("work-%d-%s", seq, filepath.Base(stage)[len(".stage-"):]))
	if err := os.Rename(stage, dir); err != nil {
		return "", err
	}
	c.dirs[seq] = planDirectory{path: dir, info: info}
	return dir, syncDirectory(c.root)
}

func writePlanCopy(dir string, files map[string][]byte) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	for name, data := range files {
		path := filepath.FromSlash(name)
		if err = root.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return err
		}
		f, err := root.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		if _, err = f.Write(data); err == nil {
			err = f.Sync()
		}
		if err = errors.Join(err, f.Close()); err != nil {
			return err
		}
	}
	return nil
}
