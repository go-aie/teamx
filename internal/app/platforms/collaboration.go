package platforms

import (
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// TaskSource is an optional, static built-in contribution. Constructing a
// Catalog never binds an account, discovers a program or starts maintenance.
// The host supplies access scoped to each admitted, settled account Call.
type TaskSource struct {
	// DefaultCodeBindings is a provider-owned mapping for integrated task/code
	// services. It grants no access; each binding is independently preflighted.
	DefaultCodeBindings func(taskapi.TaskRef, codeapi.AccessRef) (codeapi.Bindings, error)
	Authority           func(SelectionAccess, taskapi.TaskRef, taskapi.PrivateClaims) (taskapi.Authority, error)
	SafeCodeCompletion  bool
	TaskURL             func(taskapi.TaskRef) string
	ResolveTaskURL      func(instance, link string) (taskapi.TaskRef, error)
	Facts               func(SelectionAccess, taskapi.TaskRef) (taskapi.TaskFacts, error)
	Claims              func(SelectionAccess, taskapi.TaskRef, taskapi.PrivateClaims) (taskapi.TaskClaims, error)
	Deliveries          func(SelectionAccess, taskapi.TaskRef) (taskapi.TaskDeliveries, error)
	ManagedArguments    func([]string) error
	WorkspaceVersion    func(taskapi.TaskRef, string) (string, error)
}

func (c *Catalog) TaskSource(provider string) (TaskSource, bool) {
	if c != nil {
		for _, d := range c.definitions {
			if d.Type.Provider == provider && d.Collaboration != nil {
				return *d.Collaboration, true
			}
		}
	}
	return TaskSource{}, false
}
