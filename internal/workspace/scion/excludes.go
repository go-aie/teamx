package scion

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const localExcludesMarker = "# TeamX isolated execution mount points"

// Local Scion ignores keep SRT's mandatory deny mounts out of native changes.
// Never edit the native index or a versioned ignore file, and never hide a
// tracked file (including a tracked child of a protected directory).
func configureLocalExcludes(target string, initial bool, names []string) error {
	if len(names) == 0 {
		return nil
	}
	var state struct {
		Files map[string]any
	}
	if err := readJSON(filepath.Join(target, ".scion", "dirstate.json"), &state); err != nil || state.Files == nil {
		return errors.New("Scion local ignores require the verified clone index")
	}
	rules := []string{"/.scionignore"}
	for _, name := range names {
		if name == "" || filepath.IsAbs(name) || strings.ContainsAny(name, "\\*?[]\r\n\x00") {
			return errors.New("invalid execution artifact path")
		}
		for i, part := range strings.Split(name, "/") {
			if part == "" || part == "." || part == ".." || i == 0 && part == ".scion" {
				return errors.New("invalid execution artifact path")
			}
		}
		tracked := false
		for path := range state.Files {
			tracked = tracked || path == name || strings.HasPrefix(path, name+"/")
		}
		if !tracked {
			rules = append(rules, "/"+name)
		}
	}
	slices.Sort(rules)
	rules = slices.Compact(rules)
	path := filepath.Join(target, ".scionignore")
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) && !initial {
		// Retained pre-R4 copies keep their original configuration. New copies
		// receive the local metadata through their original preparation owner.
		return nil
	}
	var previous []byte
	if err == nil {
		if !info.Mode().IsRegular() || info.Size() > 64<<10 {
			return errors.New("Scion local ignore file must be a bounded regular file")
		}
		previous, err = os.ReadFile(path)
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	lines := strings.Split(string(previous), "\n")
	missing := []string{}
	for _, rule := range rules {
		if !slices.Contains(lines, rule) {
			missing = append(missing, rule)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	if _, tracked := state.Files[".scionignore"]; tracked {
		return errors.New("versioned .scionignore lacks execution artifact exclusions; preserve it and inspect Workspace preparation")
	}
	if !initial {
		return errors.New("managed Scion execution exclusions changed; explicit Workspace preparation required")
	}
	text := string(previous)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	text += localExcludesMarker + "\n" + strings.Join(missing, "\n") + "\n"
	if len(text) > 64<<10 {
		return errors.New("Scion local ignores exceed preparation limit")
	}
	f, err := os.CreateTemp(target, ".teamx-scion-ignore-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if _, err = f.WriteString(text); err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("Scion local ignore preparation failed: %w", err)
	}
	return os.Rename(f.Name(), path)
}
