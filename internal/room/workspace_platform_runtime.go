package room

import (
	"context"
	"net/http"
	"net/url"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/execution/command"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/workspace"
)

func workspaceApplicationRequest(saved managedRoomConfig, initial bool) platforms.WorkspaceRequest {
	w := saved.Workspace
	return platforms.WorkspaceRequest{Owner: saved.RoomIdentity, Source: workspace.Source{URL: w.Repository.URL, Branch: w.Repository.Branch}, Binding: *w.Binding, Initial: initial, ToolsVersion: saved.PlatformToolsVersion}
}

func (m *roomManager) workspaceHost(r projectPlatformResolution, run platform.Execute) platforms.WorkspaceHost {
	check := func() error { m.mu.Lock(); defer m.mu.Unlock(); return m.checkProjectPlatformLocked(r) }
	read := m.sourceAccountRead(r.owner, r.account)
	environment := m.platformExecutionEnvironment()
	if m.config.hostTools.restricted {
		environment.CommandExecution = func(ctx context.Context, q command.Request) command.Result {
			backend := m.config.commandExecution
			if !privatePreparationDirectory(m.config.platformTempRoot, q.Directory) {
				if m.config.workspaceCommands == nil || !m.workspaceCommandDirectory(r.owner, q.Directory) {
					return command.Result{ExitCode: -1, Failure: "workspace_authority", Settled: true}
				}
				backend = m.config.workspaceCommands(q.Directory)
			}
			if backend == nil {
				return command.Result{ExitCode: -1, Failure: "workspace_backend", Settled: true}
			}
			return backend(ctx, q)
		}
	}
	return platforms.WorkspaceHost{Environment: environment, RunCommand: runCommandPreparation, Runtime: m.connectionProviders[r.record.Provider].Runtime, Account: r.account, Run: run, Request: ErrRequest, Conflict: ErrConflict, Identity: ErrIdentity, Invalid: ErrInvalid, Check: check,
		Read: func(ctx context.Context, path string, q url.Values, h http.Header, limit int64) (platforms.SelectionHTTPResponse, error) {
			if err := check(); err != nil {
				return platforms.SelectionHTTPResponse{}, err
			}
			result, err := read(ctx, path, q, h, limit)
			if err := check(); err != nil {
				return platforms.SelectionHTTPResponse{}, err
			}
			return result, err
		},
		Acquire: func(ctx context.Context, d time.Duration) (context.Context, platform.AccessCredential, func() error, error) {
			return m.acquireSourceAccess(ctx, r.owner, r.account, d)
		},
	}
}

func (m *roomManager) connectionExecute(owner RoomIdentity, w workspaceConfig, run platform.Execute) platform.Execute {
	return m.platformWorkspaceExecute(owner, w, run)
}

func (m *roomManager) platformWorkspaceExecute(owner RoomIdentity, w workspaceConfig, run platform.Execute) platform.Execute {
	return func(ctx context.Context, dir string, env map[string]string, executable string, args ...string) ([]byte, error) {
		if err := m.checkWorkspaceRepository(&w); err != nil {
			return nil, err
		}
		if w.Binding == nil {
			return nil, ErrRequest
		}
		app, ok := m.platformCatalog.WorkspaceApplication(w.Binding.Provider)
		if !ok {
			return nil, ErrRequest
		}
		m.mu.Lock()
		r, err := m.resolveWorkspacePlatformLocked(owner, w)
		if err != nil {
			m.mu.Unlock()
			return nil, err
		}
		useCtx := ctx
		if app.TrackCall {
			var cancel context.CancelFunc
			useCtx, cancel = context.WithCancel(ctx)
			call := &platformCall{owner: owner, tool: r.record.Provider, platformID: r.record.ID, account: r.account}
			call.Call = m.platformCalls.Register(call, cancel)
			defer m.finishPlatformCall(call)
		}
		m.mu.Unlock()
		return app.Execute(useCtx, m.workspaceHost(r, run), dir, env, executable, args...)
	}
}

// Verification pins the original account across every native read. A changed
// account is rejected before another process can use it.
func (m *roomManager) pinnedWorkspaceExecute(r projectPlatformResolution, app platforms.WorkspaceApplication, run platform.Execute) platform.Execute {
	return func(ctx context.Context, dir string, env map[string]string, executable string, args ...string) ([]byte, error) {
		m.mu.Lock()
		if err := m.checkProjectPlatformLocked(r); err != nil {
			m.mu.Unlock()
			return nil, err
		}
		if app.TrackCall {
			var cancel context.CancelFunc
			ctx, cancel = context.WithCancel(ctx)
			call := &platformCall{owner: r.owner, tool: r.record.Provider, platformID: r.record.ID, account: r.account}
			call.Call = m.platformCalls.Register(call, cancel)
			defer m.finishPlatformCall(call)
		}
		m.mu.Unlock()
		return app.Execute(ctx, m.workspaceHost(r, run), dir, env, executable, args...)
	}
}
