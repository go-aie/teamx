package srt

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
)

// One startup observation validates protected paths while hashing the actual
// programs and library closure. Composition checks and identity construction reuse
// these bytes; they must not independently rescan the published program trees.
func measureInstalled(c Config) (Config, installedHost, error) {
	release := filepath.Dir(filepath.Dir(c.Runtime.Path))
	if _, err := protectedDigest(filepath.Join(release, "share/teamx/srt-runtime.json")); err != nil {
		return Config{}, installedHost{}, err
	}
	var baseline installedHost
	current, err := installedConfigWithDigest(release, c.PrivateRoots, c.Endpoints, func(contract *installedContract) ([]string, error) {
		paths, err := checkInstalledHost(contract)
		baseline = contract.installedHost
		return paths, err
	}, protectedDigest)
	return current, baseline, err
}

// Format 2 is exclusively the published installation composition. Re-derive
// the actual closure from its pinned tools and Node, never from file suffixes.
func (f *Factory) verifyInstalledLibraries() ([]Artifact, string, error) {
	c := f.config
	current, baseline, err := measureInstalled(c)
	if err != nil {
		return nil, "", err
	}
	if c.Node != current.Node || c.Bwrap != current.Bwrap || c.Socat != current.Socat || c.Ripgrep != current.Ripgrep || c.Runtime != current.Runtime || !reflect.DeepEqual(c.ReadOnly, current.ReadOnly) {
		return nil, "", errors.New("SRT format 2 fixed programs differ from the physical release")
	}
	if len(c.HostLibraries) == 0 || len(c.HostLibraries) != len(current.HostLibraries) {
		return nil, "", errors.New("SRT host library closure changed")
	}
	paths := make([]string, len(c.HostLibraries))
	for i, original := range c.HostLibraries {
		decoded, err := hex.DecodeString(original.SHA256)
		if err != nil || len(decoded) != 32 || original.Path != current.HostLibraries[i].Path {
			return nil, "", errors.New("SRT host library paths changed")
		}
		resolved, err := physical(original.Path)
		if err != nil || resolved != original.Path {
			return nil, "", errors.New("SRT host library must retain its physical path")
		}
		sha, err := protectedDigest(original.Path)
		if err != nil {
			return nil, "", err
		}
		current.HostLibraries[i].SHA256 = sha
		paths[i] = original.Path
	}
	return current.HostLibraries, compatibilityDigest(c, baseline, paths), nil
}

func compatibilityDigest(c Config, baseline installedHost, paths []string) string {
	data, _ := json.Marshal(struct {
		Domain, Version string
		Programs        []Artifact
		Supervisor      string
		Baseline        any
		Libraries       []string
	}{"srt-session-compat-v1", Version, append([]Artifact{c.Node, c.Bwrap, c.Socat, c.Ripgrep, c.Runtime}, c.ReadOnly...), supervisor, baseline.System, paths})
	return digest(data)
}
