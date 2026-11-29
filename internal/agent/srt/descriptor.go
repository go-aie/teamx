package srt

import (
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"reflect"
)

func managedDescriptor(c Config) bool {
	release := filepath.Dir(filepath.Dir(c.Runtime.Path))
	if c.Runtime.Path != filepath.Join(release, "runtime/srt") || c.Node.Path != filepath.Join(release, "runtime/node/bin/node") {
		return false
	}
	_, err := os.Lstat(filepath.Join(release, "share/teamx/srt-runtime.json"))
	return !errors.Is(err, os.ErrNotExist)
}

// Validate the observed installation without adapting historical descriptors.
func checkInstalledComposition(c, current Config) error {
	if c.SchemaVersion != 2 {
		return errors.New("managed SRT descriptor requires offline maintenance with the transition version")
	}
	if c.Node != current.Node || c.Bwrap != current.Bwrap || c.Socat != current.Socat || c.Ripgrep != current.Ripgrep || c.Runtime != current.Runtime || !reflect.DeepEqual(c.ReadOnly, current.ReadOnly) {
		return errors.New("SRT fixed release programs differ")
	}
	if len(c.HostLibraries) == 0 || len(c.HostLibraries) != len(current.HostLibraries) {
		return errors.New("SRT host library closure changed")
	}
	for i, lib := range c.HostLibraries {
		sha, err := hex.DecodeString(lib.SHA256)
		if err != nil || len(sha) != 32 || lib.Path != current.HostLibraries[i].Path {
			return errors.New("SRT host library path or digest is invalid")
		}
	}
	return nil
}
