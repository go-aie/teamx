package room

import (
	"context"
	"path/filepath"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/workspace"
	workspacegit "github.com/go-aie/teamx/internal/workspace/git"
)

// Unbound Git is a core repository capability. Platform repositories require
// their selected declaration and never fall back to another backend.
func workspaceRepositoryAdapter(run platform.Execute, w workspaceConfig) (workspace.Repository, error) {
	if w.Binding != nil || w.Repository.Kind != "" && w.Repository.Kind != "git" {
		return nil, ErrRequest
	}
	cloneURL := w.Repository.URL
	return workspacegit.Adapter{Source: workspace.Source{URL: w.Repository.URL, Branch: w.Repository.Branch}, CloneURL: cloneURL, Run: workspace.Execute(run)}, nil
}

func (m *roomManager) workspaceRepositoryAdapter(run platform.Execute, w workspaceConfig) (workspace.Repository, error) {
	if w.Binding == nil {
		return workspaceRepositoryAdapter(run, w)
	}
	app, ok := m.platformCatalog.WorkspaceApplication(w.Binding.Provider)
	if !ok {
		return nil, ErrRequest
	}
	kind := w.Repository.Kind
	if kind == "" {
		kind = "git"
	}
	if app.Kind != kind {
		return nil, ErrRequest
	}
	return app.Repository(run, workspace.Source{URL: w.Repository.URL, Branch: w.Repository.Branch}, w.Binding), nil
}

// Internal capability only. The management application in step 3 must establish
// durable ownership and settle Sessions before using initial=true. Preparation
// never edits effective room/member/Session snapshots or enables scheduling.
func (m *roomManager) ensureWorkspaces(ctx context.Context, saved managedRoomConfig, initial bool) (preparedWorkspaces, error) {
	if err := m.checkWorkspaceRepository(saved.Workspace); err != nil {
		return preparedWorkspaces{}, err
	}
	m.mu.Lock()
	_, ownerErr := m.workspaceRoom(saved.RoomIdentity)
	storeErr := m.store.check(true)
	closing := m.closing
	m.mu.Unlock()
	if ownerErr != nil {
		return preparedWorkspaces{}, ownerErr
	}
	if storeErr != nil {
		return preparedWorkspaces{}, storeErr
	}
	if closing {
		return preparedWorkspaces{}, ErrClosing
	}
	if err := m.validateEffectiveWorkspace(saved); err != nil {
		return preparedWorkspaces{}, err
	}
	p := workspacePreparer{cloneInTarget: m.config.hostTools.restricted, catalog: m.platformCatalog, access: func(context.Context, string, managedRoomConfig, bool) (workspace.Access, error) {
		return workspace.Access{Env: map[string]string{}}, nil
	}, run: runPreparation, repository: m.workspaceRepositoryAdapter,
		write: func(name string, v any) error {
			m.mu.Lock()
			defer m.mu.Unlock()
			if m.closing {
				return ErrClosing
			}
			if err := m.store.check(true); err != nil {
				return err
			}
			return m.store.save(name, v, maxPrivateFileBytes)
		}, remove: func(name string) error {
			m.mu.Lock()
			defer m.mu.Unlock()
			if err := m.store.check(true); err != nil {
				return err
			}
			return m.store.removeSnapshot(name)
		}}
	if m.workspaceRun != nil {
		p.run = m.workspaceRun
	}
	if saved.Workspace != nil && saved.Workspace.Binding != nil {
		app, ok := m.platformCatalog.WorkspaceApplication(saved.Workspace.Binding.Provider)
		if !ok {
			return preparedWorkspaces{}, ErrRequest
		}
		if app.Isolated && m.workspaceRun == nil {
			p.run = runIsolatedPreparation
		}
		p.run = m.platformWorkspaceExecute(saved.RoomIdentity, *saved.Workspace, p.run)
		p.access = func(ctx context.Context, dir string, _ managedRoomConfig, initial bool) (workspace.Access, error) {
			m.mu.Lock()
			resolved, err := m.resolveWorkspacePlatformLocked(saved.RoomIdentity, *saved.Workspace)
			m.mu.Unlock()
			if err != nil {
				return workspace.Access{}, err
			}
			host := m.workspaceHost(resolved, p.run)
			host.Write = p.write
			host.Directory = func(relative string) (string, error) {
				if err := checkWorkspaceDirectory(dir, relative); err != nil {
					return "", err
				}
				return filepath.Join(dir, filepath.FromSlash(relative)), nil
			}
			q := workspaceApplicationRequest(saved, initial)
			access, err := app.Prepare(ctx, host, q)
			if err == nil && m.config.hostTools.restricted {
				if backend, ok := m.config.execution.(interface{ RepositoryExcludes() []string }); ok {
					access.RootIgnorePaths = backend.RepositoryExcludes()
				}
			}
			return access, workspaceDiagnostic(err)
		}
	}
	return p.ensure(ctx, m.roomDir(saved.RoomID), saved, initial)
}
