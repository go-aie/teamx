package srt

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/go-aie/teamx/agent"
)

// LegacyDigest preserves the original artifact order and supervisor bytes.
// A digest is evidence only after NormalizeInstalled has checked its composition.
func LegacyDigest(c Config) string {
	artifacts := append([]Artifact{c.Node, c.Bwrap, c.Socat, c.Ripgrep, c.Runtime}, c.ReadOnly...)
	data, _ := json.Marshal(struct {
		Artifacts  []Artifact
		Supervisor string
	}{artifacts, supervisor})
	return digest(data)
}

// NormalizeInstalled proves a historical descriptor against the physical release
// and actual host closure. It does not start an Agent or grant new authority.
// Additional original baselines share this physical observation. Startup
// additionally verifies protected ownership and a real sandbox launch.
func NormalizeInstalled(c Config, baselines ...Config) (Config, string, error) {
	release := filepath.Dir(filepath.Dir(c.Runtime.Path))
	current, err := InstalledConfig(release, c.PrivateRoots, c.Endpoints)
	if err != nil {
		return Config{}, "", err
	}
	return normalizeInstalledBaselines(c, current, baselines)
}

func normalizeInstalledBaselines(c, current Config, baselines []Config) (Config, string, error) {
	normalized, proof, err := normalizeInstalled(c, current)
	if err != nil {
		return Config{}, "", err
	}
	for _, baseline := range baselines {
		if baseline.SchemaVersion == 2 {
			return Config{}, "", errors.New("backup baseline must be an original format descriptor")
		}
		if _, _, err := normalizeInstalled(baseline, current); err != nil {
			return Config{}, "", err
		}
	}
	return normalized, proof, nil
}

func normalizeInstalled(c, current Config) (Config, string, error) {
	if c.SchemaVersion != 0 && c.SchemaVersion != 1 && c.SchemaVersion != 2 {
		return Config{}, "", errors.New("unsupported SRT descriptor schema")
	}
	if c.Node != current.Node || c.Bwrap != current.Bwrap || c.Socat != current.Socat || c.Ripgrep != current.Ripgrep || c.Runtime != current.Runtime || !reflect.DeepEqual(c.Endpoints, current.Endpoints) || !reflect.DeepEqual(c.PrivateRoots, current.PrivateRoots) {
		return Config{}, "", errors.New("legacy SRT fixed programs or authority differ from installed release")
	}
	old := ""
	if c.SchemaVersion != 2 {
		if len(c.HostLibraries) != 0 || len(c.ReadOnly) != len(current.ReadOnly)+len(current.HostLibraries) || !reflect.DeepEqual(c.ReadOnly[:len(current.ReadOnly)], current.ReadOnly) {
			return Config{}, "", errors.New("legacy SRT descriptor is not the installed composition")
		}
		old = LegacyDigest(c)
		c.HostLibraries = append([]Artifact(nil), c.ReadOnly[len(current.ReadOnly):]...)
		c.ReadOnly = append([]Artifact(nil), current.ReadOnly...)
		c.SchemaVersion = 2
	} else if !reflect.DeepEqual(c.ReadOnly, current.ReadOnly) {
		return Config{}, "", errors.New("SRT fixed release trees differ")
	}
	if len(c.HostLibraries) != len(current.HostLibraries) || len(c.HostLibraries) == 0 {
		return Config{}, "", errors.New("legacy SRT library closure differs")
	}
	for i, lib := range c.HostLibraries {
		sha, err := hex.DecodeString(lib.SHA256)
		if err != nil || len(sha) != 32 || lib.Path != current.HostLibraries[i].Path {
			return Config{}, "", errors.New("legacy SRT library path or digest is invalid")
		}
	}
	return c, old, nil
}

func managedDescriptor(c Config) bool {
	release := filepath.Dir(filepath.Dir(c.Runtime.Path))
	if c.Runtime.Path != filepath.Join(release, "runtime/srt") || c.Node.Path != filepath.Join(release, "runtime/node/bin/node") {
		return false
	}
	_, err := os.Lstat(filepath.Join(release, "share/teamx/srt-runtime.json"))
	return !errors.Is(err, os.ErrNotExist)
}

// ReadDeploymentConfig is used only by deployment assembly. Baselines are bounded,
// private files, never request inputs. Bad evidence is a startup error.
func ReadDeploymentConfig(path string) (Config, error) {
	c, err := ReadConfig(path)
	if err != nil {
		return c, err
	}
	if !managedDescriptor(c) {
		return c, nil
	}
	release := filepath.Base(filepath.Dir(filepath.Dir(c.Runtime.Path)))
	dir := filepath.Join(filepath.Dir(path), "baselines", release)
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if len(entries) > 128 {
		return c, errors.New("too many SRT execution baselines")
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil || real != dir {
		return c, errors.New("SRT baseline directory must be physical")
	}
	for _, parent := range []string{dir, filepath.Dir(dir)} {
		info, err := os.Lstat(parent)
		if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
			return c, errors.New("SRT baseline directories must be private")
		}
	}
	for _, entry := range entries {
		name := filepath.Join(dir, entry.Name())
		info, err := os.Lstat(name)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || !strings.HasSuffix(entry.Name(), ".json") {
			return c, errors.New("invalid SRT baseline file")
		}
		baseline, err := ReadConfig(name)
		if err != nil {
			return c, err
		}
		if !reflect.DeepEqual(baseline.PrivateRoots, c.PrivateRoots) || !reflect.DeepEqual(baseline.Endpoints, c.Endpoints) {
			return c, errors.New("SRT baseline authority differs from descriptor")
		}
		if LegacyDigest(baseline)+".json" != entry.Name() || baseline.SchemaVersion == 2 {
			return c, errors.New("SRT baseline digest or schema mismatch")
		}
		c.baselines = append(c.baselines, baseline)
	}
	return c, nil
}

// CheckCompatibility consults only the startup-verified immutable projection.
func (f *Factory) CheckCompatibility(actual, expected agent.ExecutionIdentity) error {
	f.verified.mu.Lock()
	defer f.verified.mu.Unlock()
	current := f.verified.identity
	if current == nil || actual.Kind != current.Kind || actual.Version != current.Version || actual.RuntimeSHA256 != current.RuntimeSHA256 || actual.CompatibilitySHA256 != current.CompatibilitySHA256 || actual.PolicySHA256 != expected.PolicySHA256 || expected.Kind != actual.Kind || expected.Version != actual.Version || expected.CompatibilitySHA256 != "" || !f.verified.legacy[expected.RuntimeSHA256] {
		return errors.New("SRT legacy execution baseline missing or incompatible")
	}
	return nil
}
