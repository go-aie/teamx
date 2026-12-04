package room

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func (m *roomManager) requireRepositoryScope(a registry.Account) error {
	app, ok := m.platformCatalog.WorkspaceApplication(a.Identity.Provider)
	if !ok || app.ManagedGit == nil {
		return ErrRequest
	}
	if app.RepositoryScope != nil {
		if err := app.RepositoryScope(a); err != nil {
			return fmt.Errorf("%w: %s", ErrRequest, err)
		}
	}
	return nil
}

// Only network Git operations use the service. Local diff/commit stays local.
// Derive both directory and remote from the saved Workspace, never agent input.
func (m *roomManager) prepareWorkspaceGitLocked(ctx context.Context, req toolsRequest) (tool.Process, *platformCall, context.Context, error) {
	var p tool.Process
	if m.config.hostTools.restricted {
		return p, nil, nil, hostToolUnavailable("managed_repository")
	}
	if err := m.checkToolMemberLocked(ctx, req); err != nil {
		return p, nil, nil, err
	}
	if m.checkWorkspaceOperations(req.RoomIdentity) != nil || len(req.Args) == 0 {
		return p, nil, nil, ErrBusy
	}
	command := req.Args[0]
	if command != "fetch" && command != "push" && command != "ls-remote" {
		return p, nil, nil, ErrRequest
	}
	for _, arg := range req.Args[1:] {
		if arg == "" || strings.ContainsAny(arg, " \t\r\n\\:") || strings.HasPrefix(arg, "-") && arg != "--prune" && arg != "--tags" && arg != "--dry-run" && arg != "--force-with-lease" && arg != "--delete" && arg != "--heads" {
			return p, nil, nil, ErrRequest
		}
	}
	entry, err := m.workspaceRoom(req.RoomIdentity)
	if err != nil {
		return p, nil, nil, err
	}
	saved, err := m.readWorkspaceRoomConfig(entry)
	if err != nil || saved.Workspace == nil {
		return p, nil, nil, ErrRequest
	}
	for _, member := range saved.Members {
		if member.AgentID == req.Caller.ID && member.MembershipID == req.Caller.MembershipID && saved.Workspace.MemberDirectories[member.MembershipID] != "" {
			return p, nil, nil, directoryError("managed_repository_required")
		}
	}
	if saved.Workspace.Binding == nil || saved.Workspace.Repository == nil || saved.Workspace.Binding.PlatformID == "" {
		return p, nil, nil, ErrRequest
	}
	resolved, err := m.resolveWorkspacePlatformLocked(req.RoomIdentity, *saved.Workspace)
	if err != nil {
		return p, nil, nil, err
	}
	account, secret, err := m.resolvePlatformAccountLocked(req.RoomIdentity, resolved.record.ID, resolved.record.Provider)
	if err != nil {
		return p, nil, nil, err
	}
	if err := m.requireRepositoryScope(account); err != nil {
		return p, nil, nil, err
	}
	for _, member := range saved.Members {
		if member.AgentID == req.Caller.ID && member.MembershipID == req.Caller.MembershipID {
			if member.Workspace == "" {
				return p, nil, nil, ErrRequest
			}
			if err := checkWorkspaceDirectory(m.roomDir(req.RoomID), member.Workspace); err != nil {
				return p, nil, nil, err
			}
			p.Directory = filepath.Join(m.roomDir(req.RoomID), filepath.FromSlash(member.Workspace))
		}
	}
	if p.Directory == "" {
		return p, nil, nil, ErrIdentity
	}
	cli, err := os.Executable()
	if err != nil {
		return p, nil, nil, ErrRequest
	}

	app, ok := m.platformCatalog.WorkspaceApplication(saved.Workspace.Binding.Provider)
	if !ok || app.ManagedGit == nil {
		return p, nil, nil, ErrRequest
	}
	directory := p.Directory
	p, err = app.ManagedGit(workspaceApplicationRequest(saved, false), m.roomDir(req.RoomID), cli, req.Args)
	if err != nil {
		return p, nil, nil, err
	}
	p.Directory = directory

	callCtx, cancel := context.WithCancel(ctx)
	call := &platformCall{owner: req.RoomIdentity, agentID: req.Caller.ID, membershipID: req.Caller.MembershipID, tool: "workspace-git", platformID: account.PlatformID, account: account, secret: secret}
	call.Call = m.platformCalls.Register(call, cancel)
	return p, call, callCtx, nil
}
