package platforms

import "github.com/go-aie/teamx/internal/app/collaboration/taskapi"

// TaskSource is an optional, static built-in contribution. Constructing a
// Catalog never binds an account, discovers a program or starts maintenance.
// The host supplies access scoped to each admitted, settled account Call.
type TaskSource struct {
	Facts func(SelectionAccess, taskapi.TaskRef) (taskapi.TaskFacts, error)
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
