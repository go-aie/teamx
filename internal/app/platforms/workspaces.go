package platforms

import (
	"context"
	"time"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
	"github.com/go-aie/teamx/internal/workspace"
)

// WorkspaceApplication contains platform rules only. Room retains directory,
// operation, process-settlement and effective-configuration ownership.
type WorkspaceApplication struct {
	MemberEnvironment   func(map[string]string) map[string]string
	InstructionPrefix   string
	Normalize           func(workspace.Source, *platform.ProjectBinding, bool) (workspace.Source, *platform.ProjectBinding, error)
	ManagedGit          func(WorkspaceRequest, string, string, []string) (tool.Process, error)
	Kind                string
	TrackCall, Isolated bool
	Repository          func(platform.Execute, workspace.Source, *platform.ProjectBinding) workspace.Repository
	Verify              func(context.Context, WorkspaceHost, WorkspaceRequest) (WorkspaceVerification, error)
	Prepare             func(context.Context, WorkspaceHost, WorkspaceRequest) (workspace.Access, error)
	Execute             func(context.Context, WorkspaceHost, string, map[string]string, string, ...string) ([]byte, error)
	Askpass             func(context.Context, string, string, func(string) string) (string, error)
	RepositoryScope     func(registry.Account) error
}

type WorkspaceRequest struct {
	Owner        platform.RoomIdentity
	Source       workspace.Source
	Binding      platform.ProjectBinding
	Initial      bool
	ToolsVersion int
}

type WorkspaceVerification struct {
	ProjectID int64
	Branch    string
	Changeset string
}

type WorkspaceHost struct {
	Environment                          ConnectionEnvironment
	Runtime                              ConnectionRuntime
	Account                              registry.Account
	Run                                  platform.Execute
	RunCommand                           func(context.Context, tool.Definition, string, map[string]string, ...string) ([]byte, error)
	Read                                 AccountRead
	Acquire                              func(context.Context, time.Duration) (context.Context, platform.AccessCredential, func() error, error)
	VerifyProject                        func(context.Context, string) (int64, error)
	Check                                func() error
	Write                                func(string, any) error
	Directory                            func(string) (string, error)
	Request, Conflict, Identity, Invalid error
}

func (c *Catalog) WorkspaceApplication(provider string) (WorkspaceApplication, bool) {
	if c != nil {
		for _, d := range c.definitions {
			if d.Type.Provider == provider && d.Workspace != nil {
				return *d.Workspace, true
			}
		}
	}
	return WorkspaceApplication{}, false
}

func (c *Catalog) AskpassApplication() (WorkspaceApplication, bool) {
	for _, d := range c.Definitions() {
		if d.Workspace != nil && d.Workspace.Askpass != nil {
			return *d.Workspace, true
		}
	}
	return WorkspaceApplication{}, false
}
