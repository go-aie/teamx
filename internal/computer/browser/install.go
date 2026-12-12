package browser

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

//go:embed extension/*
var assets embed.FS

const host = "com.teamx.worktab"
const Relay = "teamx-worktab"

type Installation struct {
	Dir, Hosts, Binary string
}

func (i Installation) manifest() (string, []byte) {
	data, _ := json.Marshal(map[string]any{"name": host, "description": "TeamX Chrome work tab", "type": "stdio", "path": filepath.Join(i.Dir, Relay), "allowed_origins": []string{"chrome-extension://lecldnppbjlpldknihppgdpeflojlpda/"}})
	return filepath.Join(i.Hosts, host+".json"), data
}

func (i Installation) Installed() bool {
	path, want := i.manifest()
	data, err := os.ReadFile(path)
	info, e := os.Lstat(i.Dir)
	return err == nil && bytes.Equal(data, want) && e == nil && info.IsDir() && info.Mode().Perm()&0077 == 0
}

func replace(path string, r io.Reader, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".worktab-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = io.Copy(f, r)
	if err == nil {
		err = f.Chmod(mode)
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}

func (i Installation) Install() error {
	for _, dir := range []string{i.Dir, filepath.Join(i.Dir, "extension"), i.Hosts} {
		if !filepath.IsAbs(dir) {
			return denied
		}
		if err := os.MkdirAll(dir, 0700); err != nil {
			return err
		}
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || dir != i.Hosts && info.Mode().Perm()&0077 != 0 {
			return denied
		}
	}
	path, data := i.manifest()
	if existing, err := os.ReadFile(path); !errors.Is(err, os.ErrNotExist) && !bytes.Equal(existing, data) {
		return denied
	}
	f, err := os.Open(i.Binary)
	if err != nil {
		return err
	}
	defer f.Close()
	if err = replace(filepath.Join(i.Dir, Relay), f, 0700); err != nil {
		return err
	}
	files, err := assets.ReadDir("extension")
	if err != nil {
		return err
	}
	for _, file := range files {
		raw, err := assets.ReadFile("extension/" + file.Name())
		if err != nil {
			return err
		}
		if err = replace(filepath.Join(i.Dir, "extension", file.Name()), bytes.NewReader(raw), 0600); err != nil {
			return err
		}
	}
	return replace(path, bytes.NewReader(data), 0600)
}
