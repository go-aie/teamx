package recipe

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"golang.org/x/mod/modfile"
)

// Source records the original TeamX Git checkout, including the explicit local
// mapping. SDK Inputs separately hash the actual compiler/embed files.
type Source struct {
	ModuleVersion        string `json:"module_version,omitempty"`
	Sum                  string `json:"sum,omitempty"`
	GoModSum             string `json:"go_mod_sum,omitempty"`
	Directory            string `json:"directory"`
	Commit               string `json:"commit"`
	Dirty                bool   `json:"dirty"`
	StatusSHA256         string `json:"status_sha256"`
	TrackedDiffSHA256    string `json:"tracked_diff_sha256"`
	DependencyLockSHA256 string `json:"dependency_lock_sha256"`
	GoVersion            string `json:"go_version"`
}

type Metadata struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Dirty   bool   `json:"dirty"`
}

func command(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	c := exec.CommandContext(ctx, name, args...)
	c.Dir = dir
	c.WaitDelay = time.Second
	// The application checks the same native toolchain selected by the SDK.
	c.Env = append(os.Environ(), "GOWORK=off", "GOTOOLCHAIN=local")
	raw, err := c.Output()
	if err != nil {
		if failure, ok := err.(*exec.ExitError); ok {
			return nil, fmt.Errorf("%s %v: %w: %s", name, args, err, strings.TrimSpace(string(failure.Stderr)))
		}
		return nil, fmt.Errorf("%s %v: %w", name, args, err)
	}
	return raw, nil
}

func inspectSource(ctx context.Context, dir string) (Source, error) {
	var s Source
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return s, err
	}
	s.Directory, err = filepath.EvalSymlinks(absolute)
	if err != nil {
		return s, err
	}
	root, err := command(ctx, s.Directory, "git", "rev-parse", "--show-toplevel")
	if err != nil {
		return s, err
	}
	gitRoot, err := filepath.EvalSymlinks(strings.TrimSpace(string(root)))
	if err != nil || gitRoot != s.Directory {
		return s, fmt.Errorf("source must be the TeamX repository root")
	}
	raw, err := os.ReadFile(filepath.Join(s.Directory, "go.mod"))
	if err != nil {
		return s, err
	}
	mod, err := modfile.Parse("go.mod", raw, nil)
	if err != nil {
		return s, err
	}
	if mod.Module == nil || mod.Module.Mod.Path != TeamXModule || len(mod.Replace) != 0 {
		return s, fmt.Errorf("source must declare %s without local dependency replacements", TeamXModule)
	}
	raw, err = command(ctx, s.Directory, "git", "rev-parse", "HEAD")
	if err != nil {
		return s, err
	}
	s.Commit = strings.TrimSpace(string(raw))
	if len(s.Commit) != 40 {
		return s, fmt.Errorf("expected a full source commit")
	}
	raw, err = command(ctx, s.Directory, "git", "status", "--porcelain", "--untracked-files=all")
	if err != nil {
		return s, err
	}
	s.Dirty = len(raw) > 0
	s.StatusSHA256 = digest(raw)
	raw, err = command(ctx, s.Directory, "git", "diff", "--binary", "HEAD")
	if err != nil {
		return s, err
	}
	s.TrackedDiffSHA256 = digest(raw)
	return inspectToolchain(ctx, s)
}
func inspectToolchain(ctx context.Context, s Source) (Source, error) {
	raw, err := os.ReadFile(filepath.Join(s.Directory, "packaging/dependencies.lock.json"))
	if err != nil {
		return s, err
	}
	s.DependencyLockSHA256 = digest(raw)
	var lock struct {
		BuildTools struct {
			Go struct {
				Version string `json:"version"`
			} `json:"go"`
		} `json:"build_tools"`
	}
	if err := json.Unmarshal(raw, &lock); err != nil {
		return s, err
	}
	s.GoVersion = "go" + lock.BuildTools.Go.Version
	actual, err := command(ctx, s.Directory, "go", "env", "GOVERSION")
	if err != nil {
		return s, err
	}
	if strings.TrimSpace(string(actual)) != s.GoVersion || runtime.Version() != s.GoVersion {
		return s, fmt.Errorf("build requires %s for both builder and native Go toolchain", s.GoVersion)
	}
	return s, nil
}

func metadata(ctx context.Context, n Normalized, s Source) (Metadata, error) {
	version := "dev-" + s.Commit[:12]
	if s.Dirty {
		version += "-dirty"
	}
	if s.ModuleVersion != "" {
		if s.ModuleVersion != n.TeamXVersion || s.Sum == "" || s.GoModSum == "" {
			return Metadata{}, fmt.Errorf("published module identity mismatch")
		}
		if n.Channel == "release" {
			version = n.Version
		}
		return Metadata{version, s.Commit, false}, nil
	}
	if n.Channel == "release" {
		if s.Dirty {
			return Metadata{}, fmt.Errorf("release requires a clean TeamX worktree")
		}
		tag, err := command(ctx, s.Directory, "git", "rev-parse", "--verify", "refs/tags/"+n.Version+"^{commit}")
		if err != nil || strings.TrimSpace(string(tag)) != s.Commit {
			return Metadata{}, fmt.Errorf("release requires an existing version tag matching TeamX HEAD")
		}
		version = n.Version
	}
	return Metadata{version, s.Commit, s.Dirty}, nil
}

// inspectPublished requires an exact module, checksums and its full origin commit.
func inspectPublished(ctx context.Context, n Normalized) (Source, error) {
	raw, err := command(ctx, "", "go", "mod", "download", "-json", TeamXModule+"@"+n.TeamXVersion)
	if err != nil {
		return Source{}, err
	}
	var m struct {
		Path, Version, Dir, Sum, GoModSum string
		Origin                            struct{ Hash string }
	}
	if err := json.Unmarshal(raw, &m); err != nil {
		return Source{}, err
	}
	if m.Path != TeamXModule || m.Version != n.TeamXVersion || len(m.Origin.Hash) != 40 || m.Sum == "" || m.GoModSum == "" {
		return Source{}, fmt.Errorf("published TeamX requires exact version, checksums and full origin commit")
	}
	modRaw, err := os.ReadFile(filepath.Join(m.Dir, "go.mod"))
	if err != nil {
		return Source{}, err
	}
	mod, err := modfile.Parse("go.mod", modRaw, nil)
	if err != nil {
		return Source{}, err
	}
	if mod.Module == nil || mod.Module.Mod.Path != TeamXModule || len(mod.Replace) != 0 {
		return Source{}, fmt.Errorf("invalid published TeamX module")
	}
	return inspectToolchain(ctx, Source{Directory: m.Dir, Commit: m.Origin.Hash, ModuleVersion: m.Version, Sum: m.Sum, GoModSum: m.GoModSum})
}
