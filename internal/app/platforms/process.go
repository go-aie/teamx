package platforms

import (
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// ProcessAdapter supplies native rules for an already admitted ordinary tool.
// These functions do no remote I/O; Process.Prepare runs later outside the lock.
// Calls, credential leases and output settlement remain with the caller.
type ProcessAdapter struct {
	Program   func(ConnectionEnvironment, tool.Definition, bool) tool.Definition
	Arguments func([]string, bool) (bool, error)
	// WorkspaceArguments is selected only for a host-admitted isolated member copy.
	WorkspaceArguments func([]string) (bool, error)
	// WorkspaceRead recognizes exact read-only commands on a member's own copy.
	// It does not replace argument validation or platform call admission.
	WorkspaceRead func([]string) bool
	// CodeReadArgs translates managed read aliases before native admission.
	CodeReadArgs  func([]string) ([]string, error)
	CodeArguments func([]string) error
	// CodeVerificationArguments is selected only for the frozen Lead, to read
	// an exact immutable version in its own Workspace without moving a branch.
	CodeVerificationArguments func([]string) error
	Prepare                   func(ProcessRequest) (tool.Process, error)
}

// ProcessRequest contains per-invocation snapshots fixed by the owner. HelpProfile
// carries executable metadata only; Account is empty for a help invocation.
type ProcessRequest struct {
	Environment      ConnectionEnvironment
	Process          tool.Process
	Account          registry.Account
	HelpProfile      *platform.CLIProfile
	Args             []string
	Entry            string // exact bound entry for extension-owned documentation
	Help, Restricted bool
	ManagedCode      bool // frozen code-policy context; documentation only, never an authority grant
}

func (c *Catalog) ProcessAdapter(provider string) (ProcessAdapter, bool) {
	if c == nil {
		return ProcessAdapter{}, false
	}
	for _, d := range c.definitions {
		if d.Type.Provider == provider && d.Tool != nil && d.Tool.Process != nil {
			return *d.Tool.Process, true
		}
	}
	return ProcessAdapter{}, false
}
