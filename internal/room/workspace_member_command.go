package room

import (
	"context"
	"path/filepath"

	"github.com/go-aie/teamx/internal/execution/command"
	"github.com/go-aie/teamx/internal/workspace"
)

type isolatedMemberCommand struct {
	directory, origin string
	run               command.Run
}

// Called under the manager lock. Membership, platform account and tool grants
// still pass normal admission; this only selects an eligible member copy.
func (m *roomManager) isolatedToolWorkspaceLocked(req toolsRequest, provider string) (isolatedMemberCommand, error) {
	if !m.config.hostTools.restricted || req.Caller.Kind != "agent" || !m.workspaceProviderAvailable(provider) {
		return isolatedMemberCommand{}, nil
	}
	entry, err := m.workspaceRoom(req.RoomIdentity)
	if err != nil {
		return isolatedMemberCommand{}, err
	}
	if entry.Selection.Collaboration && !m.collaborationProviderAvailable(provider) {
		return isolatedMemberCommand{}, hostToolUnavailable("managed_repository")
	}
	saved, err := m.readWorkspaceRoomConfig(entry)
	if err != nil {
		return isolatedMemberCommand{}, err
	}
	w := saved.Workspace
	if w == nil || w.Repository == nil || w.Binding == nil || w.Binding.Provider != provider {
		return isolatedMemberCommand{}, nil
	}
	if err := m.checkWorkspaceRepository(w); err != nil {
		return isolatedMemberCommand{}, err
	}
	app, _ := m.platformCatalog.WorkspaceApplication(provider)
	for _, member := range saved.Members {
		if member.AgentID != req.Caller.ID || member.MembershipID != req.Caller.MembershipID {
			continue
		}
		// External directories retain their prior shared-host policy.
		if w.MemberDirectories[member.MembershipID] != "" {
			return isolatedMemberCommand{}, nil
		}
		if err := checkWorkspaceDirectory(m.roomDir(req.RoomID), member.Workspace); err != nil {
			return isolatedMemberCommand{}, err
		}
		dir := filepath.Join(m.roomDir(req.RoomID), member.Workspace)
		repository := app.Repository(nil, workspace.Source{URL: w.Repository.URL, Branch: w.Repository.Branch}, w.Binding)
		backend := m.config.workspaceCommands(dir)
		if backend == nil {
			return isolatedMemberCommand{}, hostToolUnavailable("managed_repository")
		}
		return isolatedMemberCommand{directory: dir, origin: w.Binding.URL, run: func(ctx context.Context, r command.Request) command.Result {
			if r.Directory != dir {
				// Prepare's version/whoami stays in its own private directory.
				return m.config.commandExecution(ctx, r)
			}
			bad := command.Result{ExitCode: -1, Failure: "workspace_authority", Settled: true}
			if !m.workspaceCommandDirectory(req.RoomIdentity, dir) {
				return bad
			}
			if _, err := repository.Check(ctx, dir, false); err != nil {
				return bad
			}
			r.WritePaths = append(r.WritePaths, dir)
			return backend(ctx, r)
		}}, nil
	}
	return isolatedMemberCommand{}, ErrIdentity
}
