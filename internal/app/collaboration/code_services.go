package collaboration

import (
	"context"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// CodeServices is injected by the original execution host, never reconstructed
// from task scope or native JSON. Methods must use call-scoped host facades;
// retaining a settled account's SelectionAccess here is invalid. The public
// constructor checks the assembled fixed-flow capabilities; formal UI/CLI
// launch remains separately gated during entry integration.
type CodeServices struct {
	Directory     string           // Original Workspace owner supplies this private directory.
	BindingID     string           // Non-secret fingerprint of the frozen account/program binding.
	Dependencies  []CodeDependency // Host-confirmed completed and settled merge results.
	Bindings      codeapi.Bindings
	Facts         taskapi.TaskFacts
	Authority     taskapi.Authority
	Repository    codeapi.Repository
	Reviews       codeapi.Reviews
	Closure       codeapi.ClosureGates
	MergeCommit   bool
	Merges        *MergeCoordinator // Shared application owner; never allocated per Runner.
	ManagedWrites bool              // Trusted host assembly; formal launch has its own gate.

	PreparedIntegration bool // Host permits verification of the unchanged final preparation.

	ReadExecutions func(context.Context) ([]Execution, error) // Journal order, including archived responsibilities.
}

func (s CodeServices) Capabilities() CodeCapabilities {
	return CodeCapabilities{Bindings: s.Bindings, TaskAuthority: s.Facts != nil && s.Authority != nil, Repository: s.Repository != nil,
		Reviews: s.Reviews != nil, MergeCommit: s.Reviews != nil && s.MergeCommit, Closure: s.Closure, ManagedWrites: s.ManagedWrites && s.Merges != nil && s.Directory != "" && s.BindingID != ""}
}
