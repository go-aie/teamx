package room

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/execution/command"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// Repository kinds require both the selected platform and its verified command
// capability. Restricted deployments retain the Git gate.
func (m *roomManager) workspaceRepositoryKinds() []string {
	kinds := []string{}
	if !m.config.hostTools.restricted {
		kinds = append(kinds, "git")
	}
	for _, d := range m.platformCatalog.Definitions() {
		if d.Workspace != nil && d.Workspace.Kind != "git" && m.workspaceProviderAvailable(d.Type.Provider) {
			kinds = append(kinds, d.Workspace.Kind)
		}
	}
	return kinds
}

func (m *roomManager) workspaceProviderAvailable(provider string) bool {
	app, ok := m.platformCatalog.WorkspaceApplication(provider)
	return ok && (!m.config.hostTools.restricted || app.Isolated && m.config.commandExecution != nil && m.config.workspaceCommands != nil && m.config.platformTempRoot != "")
}

func (m *roomManager) checkWorkspaceRepository(w *workspaceConfig) error {
	if !m.config.hostTools.restricted || w == nil || w.Repository == nil && w.Binding == nil {
		return nil
	}
	if w.Repository != nil && w.Binding != nil && m.workspaceProviderAvailable(w.Binding.Provider) {
		app, ok := m.platformCatalog.WorkspaceApplication(w.Binding.Provider)
		if ok && app.Isolated && app.Kind == w.Repository.Kind {
			return nil
		}
	}
	return hostToolUnavailable("managed_repository")
}

func privatePreparationDirectory(root, path string) bool {
	return root != "" && path != root && filepath.Dir(path) == root && strings.HasPrefix(filepath.Base(path), "teamx-scion-workspace-")
}

func (m *roomManager) workspaceCommandDirectory(owner RoomIdentity, path string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	// Before config commit, only the frozen operation's member paths apply.
	for _, op := range m.index.WorkspaceOperations {
		if op.RoomIdentity == owner && !op.finished() {
			if op.Status != "running" {
				return false
			}
			for _, member := range op.Members {
				if filepath.Join(m.roomDir(owner.RoomID), member.Workspace) == path {
					return true
				}
			}
			return false
		}
	}
	entry, err := m.workspaceRoom(owner)
	if err != nil {
		return false
	}
	saved, err := m.readWorkspaceRoomConfig(entry)
	if err != nil {
		return false
	}
	if saved.Collaboration != nil {
		j, err := m.loadCollaborationJournal(owner)
		if err != nil {
			return false
		}
		if p := j.Pending; p != nil {
			if !m.collaborationProviderAvailable(collaborationRepositoryBinding(saved.Collaboration.Definition).Repository.Provider) || m.checkCollaborationJournal(entry, j) != nil {
				return false
			}
			if p.Action == "prepare" && p.Phase == "preparing" {
				for _, a := range j.Assignments {
					if a.ID == p.AssignmentID && a.Phase == "preparing" && filepath.Join(m.roomDir(owner.RoomID), a.Member.Workspace) == path {
						return true
					}
				}
			}
			// Existing members retain their own tool authority while this new
			// member is prepared. The preparer itself receives only the new path.
		}
	}
	for _, member := range saved.Members {
		if filepath.Join(m.roomDir(owner.RoomID), member.Workspace) == path {
			return true
		}
	}
	return false
}

func runCommandPreparation(ctx context.Context, d tool.Definition, dir string, env map[string]string, args ...string) ([]byte, error) {
	if d.Execute == nil {
		return nil, tool.ErrIsolation
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if track, ok := ctx.Value(preparationTrackerKey{}).(preparationTracker); ok {
		ctx = command.WithObserver(ctx, func(o command.Observation) error {
			return track(workspacePreparationProcess{Phase: o.Phase, PID: o.PID, Command: &o, PrivateDirectory: env["HOME"]})
		})
	}
	out := preparationOutput{limit: 64 << 10}
	result := d.Execute(ctx, command.Request{Executable: d.Executable, Args: args, Directory: dir, Environment: isolatedPreparationEnvironment(env), WritePaths: []string{dir}, Stdout: &out})
	if !result.Settled {
		select {}
	}
	if result.Failure != "" {
		return nil, tool.ErrIsolation
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("workspace preparation stopped: %w", ctx.Err())
	}
	if result.Signal != "" {
		return nil, tool.ErrIsolation
	}
	if out.overflow {
		return nil, accountExecutionError("output_limit")
	}
	if result.ExitCode != 0 {
		return nil, preparationExitError{code: result.ExitCode, output: bytes.TrimSpace(out.buffer.Bytes())}
	}
	return bytes.TrimSpace(out.buffer.Bytes()), nil
}

func (p workspacePreparationProcess) valid() bool {
	if (p.Phase != "starting" || p.PID != 0) && (p.Phase != "running" || p.PID <= 0) {
		return false
	}
	if p.Command == nil {
		return p.PrivateDirectory == ""
	}
	o := p.Command
	return o.Phase == p.Phase && o.PID == p.PID && filepath.IsAbs(o.Receipt) && filepath.IsAbs(p.PrivateDirectory) &&
		(p.Phase == "starting" && o.BootID == "" && o.StartTime == "" || p.Phase == "running" && o.BootID != "" && o.StartTime != "")
}

func (m *roomManager) preparationSettled(p *workspacePreparationProcess) bool {
	if p.Command == nil {
		return preparationGroupSettled(p.PID)
	}
	return privatePreparationDirectory(m.config.platformTempRoot, p.PrivateDirectory) && command.Recovered(m.config.platformTempRoot, *p.Command)
}

func (m *roomManager) cleanRecoveredPreparation(p *workspacePreparationProcess) error {
	if p.Command == nil {
		return nil
	}
	if !m.preparationSettled(p) {
		return ErrBusy
	}
	// The CLI never receives this receipt directory. Preserve the member copy
	// and clone-pending marker; only this invocation's private material is removed.
	if err := os.RemoveAll(p.PrivateDirectory); err != nil {
		return err
	}
	return os.RemoveAll(filepath.Dir(p.Command.Receipt))
}
