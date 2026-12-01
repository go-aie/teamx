package room

import (
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// platformProgram selects service dependencies without changing connection
// evidence. Each invocation retains the selected paths until settlement.
func (m *roomManager) platformProgram(provider string, original *platform.CLIProfile) (string, error) {
	d, err := m.selectedPlatformProgram(provider, original)
	return d.Executable, err
}

// Project the same native dependency into both the local preflight and the
// wrapper's filtered process environment. The admitted Definition owns these
// values until its process settles; no persistent account evidence is changed.
func (m *roomManager) bindProgramDependencies(d tool.Definition) tool.Definition {
	return tool.BindProgramDependencies(d, m.config.platformBinDir, m.config.environment)
}

// scionProgram projects one selection into the existing process description.
// External native scn needs no wrapper dependency. Installed services declare a
// wrapper/native pair, including when an administrator renames the wrapper.
func (m *roomManager) scionProgram(original *platform.CLIProfile) (tool.Definition, error) {
	return m.selectedPlatformProgram("scion", original)
}

func (m *roomManager) selectedPlatformProgram(provider string, original *platform.CLIProfile) (tool.Definition, error) {
	program := m.connectionProviders[provider].Runtime.Program
	if program == nil {
		return tool.Definition{}, ErrRequest
	}
	return program(m.connectionEnvironment(), original)
}
