package room

import (
	"fmt"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/go-aie/teamx/internal/app/platforms"
)

// Start only selected connection resources at the original startup boundary.
// Native construction and program/storage rules belong to the selected factory.
func (m *roomManager) startPlatformConnections(home string) error {
	scoped := m.config.hostTools.restricted
	if a := m.config.access; a != nil && (runtime.GOOS == "linux" || a.control != nil && a.space.SpaceID != a.control.space.SpaceID) {
		scoped = true
	}
	directory := func(relative string) (string, error) {
		if err := checkWorkspaceDirectory(home, relative); err != nil {
			return "", err
		}
		path := filepath.Join(home, relative)
		return path, makeDurableDir(path)
	}
	// Shared subprocess temporary material also serves non-Lark tools.
	if scoped {
		path, err := directory("platform-tmp")
		if err != nil {
			return err
		}
		m.config.platformTempRoot = path
	}
	for _, definition := range m.platformCatalog.Definitions() {
		adapter := m.connectionProviders[definition.Type.Provider]
		if adapter.Runtime.Start == nil {
			continue
		}
		e := m.connectionEnvironment()
		e.Scoped, e.Directory = scoped, directory
		if err := adapter.Runtime.Start(e); err != nil {
			return fmt.Errorf("%s connection runtime: %w", definition.Type.Provider, err)
		}
	}
	return nil
}

// Data/program authority comes from service assembly, never an HTTP field.
func (m *roomManager) connectionEnvironment() platforms.ConnectionEnvironment {
	root := ""
	if m.store != nil {
		root = m.store.dir
	}
	return platforms.ConnectionEnvironment{DataRoot: root,
		ManagedProgram: m.config.platformBinDir != "" || m.config.hostTools.restricted, BinDir: m.config.platformBinDir,
		Environment: slices.Clone(m.config.environment)}
}

// Business execution and identity verification share the Space-bound backend.
// Operator login/discover keep connectionEnvironment and their fixed native path.
func (m *roomManager) platformExecutionEnvironment() platforms.ConnectionEnvironment {
	e := m.connectionEnvironment()
	if m.config.hostTools.restricted {
		e.RequireIsolation, e.CommandExecution, e.TempRoot = true, m.config.commandExecution, m.config.platformTempRoot
	}
	return e
}
