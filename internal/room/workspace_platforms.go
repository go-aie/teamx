package room

import (
	"context"
	"fmt"
	"maps"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
)

// Requires manager.mu. The caller supplies a validated effective Workspace or a
// pending operator target, never an agent-selected connection or target URL.
func (m *roomManager) resolveWorkspacePlatformLocked(owner RoomIdentity, w workspaceConfig) (projectPlatformResolution, error) {
	normalized, err := normalizeWorkspace(w, true, m.platformCatalog)
	if err != nil || normalized.Binding == nil {
		return projectPlatformResolution{}, ErrRequest
	}
	return m.resolveProjectPlatformLocked(owner, *normalized.Binding)
}

func (m *roomManager) prepareWorkspacePlatform(ctx context.Context, req *workspaceApplyRequest) error {
	if err := m.config.hostTools.checkRepository(&req.Target); err != nil {
		return err
	}
	m.mu.Lock()
	if req.ServiceEpoch != m.epoch || req.Caller.Kind != "human" || !validText(req.Caller.ID) || req.Caller.MembershipID != "" {
		m.mu.Unlock()
		return ErrIdentity
	}
	for _, op := range m.index.WorkspaceOperations {
		if op.OperationID == req.OperationID {
			m.mu.Unlock()
			return nil
		} // startWorkspaceApply checks the exact intent
	}
	if m.closing || m.roomBusyLocked(req.RoomIdentity) {
		m.mu.Unlock()
		return ErrBusy
	}
	replacement := false
	for _, op := range m.index.WorkspaceOperations {
		if op.OperationID == req.ReplacesOperationID && op.RoomIdentity == req.RoomIdentity && op.revisable() {
			replacement = true
		}
	}
	entry, err := m.workspaceRoom(req.RoomIdentity)
	var saved managedRoomConfig
	if err == nil {
		saved, err = m.readWorkspaceRoomConfig(entry)
	}
	if err != nil {
		m.mu.Unlock()
		return err
	}
	normalized, err := normalizeWorkspace(req.Target, true, m.platformCatalog)
	if err != nil {
		m.mu.Unlock()
		return err
	}
	if saved.Workspace != nil && sameManagedWorkspace(*saved.Workspace, normalized) {
		m.mu.Unlock()
		return nil
	}
	if saved.Workspace != nil && !maps.Equal(saved.Workspace.MemberDirectories, normalized.MemberDirectories) {
		m.mu.Unlock()
		return ErrRequest
	}
	if req.Target.Binding == nil || req.Target.Binding.PlatformID == "" {
		m.mu.Unlock()
		return nil
	}
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	if !replacement && saved.Collaboration == nil && (svc == nil || svc.closing.Load()) {
		m.mu.Unlock()
		return ErrIdentity
	}
	if saved.WorkspaceVersion != req.ExpectedVersion {
		m.mu.Unlock()
		return ErrConflict
	}
	resolved, err := m.resolveWorkspacePlatformLocked(req.RoomIdentity, req.Target)
	if err == nil && req.PlatformVersion != resolved.record.Version {
		err = ErrConflict
	}
	m.mu.Unlock()
	if err != nil {
		return err
	}

	normalized, err = normalizeWorkspace(req.Target, true, m.platformCatalog)
	if err != nil {
		return err
	}
	app, ok := m.platformCatalog.WorkspaceApplication(normalized.Binding.Provider)
	if !ok {
		return ErrRequest
	}
	result, err := m.verifyWorkspaceRepository(ctx, req.RoomIdentity, normalized, resolved, app)
	if err != nil {
		return err
	}
	if result.ProjectID > 0 && (normalized.Binding.ProjectID != 0 && normalized.Binding.ProjectID != result.ProjectID || saved.Workspace != nil && saved.Workspace.Binding != nil && saved.Workspace.Binding.PlatformID != "" && saved.Workspace.Binding.ProjectID != result.ProjectID) {
		return ErrConflict
	}
	resolved.projectID, resolved.branch = result.ProjectID, result.Branch

	req.connection = &resolved
	return nil
}

// Requires manager.mu. Keep the verified platform-native identity out of the
// common Workspace operation flow; only this bridge fills GitLab ProjectID.
func (m *roomManager) workspacePlatformTargetLocked(w workspaceConfig, resolved *projectPlatformResolution) (workspaceConfig, error) {
	if w.Binding == nil || w.Binding.PlatformID == "" {
		return w, nil
	}
	if resolved == nil || m.checkProjectPlatformLocked(*resolved) != nil {
		return workspaceConfig{}, ErrConflict
	}
	b := *w.Binding
	b.PlatformGeneration, b.ProjectID = resolved.record.Generation, resolved.projectID
	w.Binding = &b
	if resolved.branch != "" && w.Repository.Branch == "" {
		repo := *w.Repository
		repo.Branch = resolved.branch
		w.Repository = &repo
	}
	return w, nil
}

// No target Room or Workspace operation is needed: owner may be the source
// conversation. Both preflight and final admission use the same bounded read.
func (m *roomManager) verifyWorkspaceRepository(ctx context.Context, owner RoomIdentity, w workspaceConfig, resolved projectPlatformResolution, app platforms.WorkspaceApplication) (platforms.WorkspaceVerification, error) {
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	run := runPreparation
	if app.Isolated {
		run = runIsolatedPreparation
	}
	host := m.workspaceHost(resolved, m.pinnedWorkspaceExecute(resolved, app, run))
	m.mu.Lock()
	verify := m.platformProject
	m.mu.Unlock()
	host.VerifyProject = func(ctx context.Context, project string) (int64, error) {
		return m.verifyAccountProject(ctx, owner, resolved.account, project, verify)
	}
	result, err := app.Verify(ctx, host, workspaceApplicationRequest(managedRoomConfig{RoomIdentity: owner, Workspace: &w}, true))
	if err != nil {
		return result, fmt.Errorf("%w: repository or branch verification failed", workspaceDiagnostic(err))
	}
	if err := ctx.Err(); err != nil {
		return result, err
	}
	if err := host.Check(); err != nil {
		return result, err
	}
	return result, nil
}
