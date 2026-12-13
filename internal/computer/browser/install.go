package browser

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"

	"github.com/go-aie/teamx/internal/computer/browser/registration"
)

//go:embed extension/*
var assets embed.FS

// BrandIcon returns the same high-resolution mark used by the Chrome popup.
func BrandIcon() []byte {
	data, _ := assets.ReadFile("extension/icon-48.png")
	return data
}

const host = "com.teamx.worktab"
const Relay = "teamx-worktab"

type Installation struct {
	Dir, Hosts, Binary string
}

func (i Installation) manifest(name, binary, storeID string) (string, []byte) {
	data, _ := json.Marshal(map[string]any{"name": name, "description": "TeamX Chrome work tab", "type": "stdio", "path": filepath.Join(i.Dir, binary), "allowed_origins": []string{registration.Origin(storeID)}})
	return filepath.Join(i.Hosts, name+".json"), data
}

func (i Installation) Installed() bool {
	path, want := i.manifest(host, Relay, registration.StoreID)
	data, err := os.ReadFile(path)
	info, e := os.Lstat(i.Dir)
	return err == nil && bytes.Equal(data, want) && e == nil && info.IsDir() && info.Mode().Perm()&0077 == 0
}

func (i Installation) NeedsUpdate() bool {
	path, want := i.manifest(host+".status", registration.Probe, registration.StoreID)
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want) {
		return true
	}
	if registration.StoreID != "" {
		return false
	}
	bundled, _ := assets.ReadFile("extension/manifest.json")
	installed, err := os.ReadFile(filepath.Join(i.Dir, "extension", "manifest.json"))
	return err != nil || !bytes.Equal(installed, bundled)
}

// Updating files does not reload a running Chrome worker. A disconnected
// browser can still start and connect during the normal approval window.
func (i Installation) needsReload() bool {
	return registration.Held(i.Dir, registration.Presence) && !registration.Held(i.Dir, registration.Compatible)
}

func (i Installation) BrowserIssue() string {
	if !i.Installed() {
		return "browser_install"
	}
	if i.NeedsUpdate() {
		return "browser_update"
	}
	if i.needsReload() {
		return "browser_reload"
	}
	return ""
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
	return i.install(registration.StoreID)
}

func (i Installation) install(storeID string) error {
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
	path, data := i.manifest(host, Relay, storeID)
	statusPath, statusData := i.manifest(host+".status", registration.Probe, storeID)
	type entry struct {
		path           string
		want, previous []byte
	}
	_, oldTask := i.manifest(host, Relay, "")
	_, oldStatus := i.manifest(host+".status", registration.Probe, "")
	entries := []entry{{path, data, oldTask}, {statusPath, statusData, oldStatus}}
	if storeID != "" {
		if len(storeID) != 32 || filepath.Base(storeID) != storeID {
			return denied
		}
		external := filepath.Join(filepath.Dir(i.Hosts), "External Extensions")
		if err := os.MkdirAll(external, 0700); err != nil {
			return err
		}
		entries = append(entries, entry{path: filepath.Join(external, storeID+".json"), want: []byte(`{"external_update_url":"https://clients2.google.com/service/update2/crx"}`)})
	}
	// Only migrate the exact unpacked registration from this installation.
	for _, item := range entries {
		existing, err := os.ReadFile(item.path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !bytes.Equal(existing, item.want) && (item.previous == nil || !bytes.Equal(existing, item.previous)) {
			return denied
		}
	}
	f, err := os.Open(i.Binary)
	if err != nil {
		return err
	}
	defer f.Close()
	if err = replace(filepath.Join(i.Dir, Relay), f, 0700); err != nil {
		return err
	}
	probe := filepath.Join(i.Dir, registration.Probe)
	if err = os.Remove(probe); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err = os.Link(filepath.Join(i.Dir, Relay), probe); err != nil {
		return err
	}
	if storeID == "" {
		if err = i.extract(); err != nil {
			return err
		}
	}
	for _, item := range entries {
		if err = replace(item.path, bytes.NewReader(item.want), 0600); err != nil {
			return err
		}
	}
	return nil
}

func (i Installation) extract() error {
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
	return nil
}
