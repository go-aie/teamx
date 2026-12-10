package room

import (
	"context"
	"errors"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/platform"
)

// Planning reports task facts independently from repository readiness. These
// observations authorize no writes and are never a substitute for final checks.
type collaborationRepositoryReadiness struct {
	Status     string                          `json:"status"`
	Provider   string                          `json:"provider"`
	Repository string                          `json:"repository"`
	Branch     string                          `json:"branch,omitempty"`
	Changeset  string                          `json:"changeset,omitempty"`
	ObservedAt time.Time                       `json:"observed_at,omitempty"`
	Blocker    *collaborationRepositoryBlocker `json:"blocker,omitempty"`
}

type collaborationRepositoryBlocker struct {
	Code    string `json:"code"`
	Reason  string `json:"reason"`
	Message string `json:"message"`
	Field   string `json:"field,omitempty"`
	Hint    string `json:"hint,omitempty"`
}

type collaborationRepositoryPreflightError struct{ cause error }

func (e *collaborationRepositoryPreflightError) Error() string { return "repository preflight failed" }
func (e *collaborationRepositoryPreflightError) Unwrap() error { return e.cause }

func collaborationWorkspace(root taskapi.TaskRef, platformID string) workspaceConfig {
	return workspaceConfig{Root: "workspaces", Repository: &workspaceRepository{Kind: root.Provider, URL: root.Instance + "/" + root.Scope}, Binding: &workspaceBinding{Provider: root.Provider, URL: root.Instance, Project: root.Scope, PlatformID: platformID}}
}

// All remote I/O runs outside manager.mu using the original account Call and
// credential isolation. This reserves no Room, Workspace, member or native claim.
func (m *roomManager) collaborationRepositoryPreflight(ctx context.Context, owner RoomIdentity, root taskapi.TaskRef, platformID string, version uint64) (collaborationRepositoryReadiness, projectPlatformResolution, error) {
	return m.collaborationWorkspacePreflight(ctx, owner, collaborationWorkspace(root, platformID), version)
}

// The new policy supplies an explicit repository Workspace. Task scope is used
// only by the legacy wrapper above; account/process ownership remains shared.
func (m *roomManager) collaborationWorkspacePreflight(ctx context.Context, owner RoomIdentity, input workspaceConfig, version uint64) (collaborationRepositoryReadiness, projectPlatformResolution, error) {
	v := collaborationRepositoryReadiness{Status: "blocked"}
	if input.Binding == nil || input.Repository == nil {
		return v, projectPlatformResolution{}, ErrRequest
	}
	v.Provider, v.Repository = input.Binding.Provider, input.Binding.Project
	w, err := normalizeWorkspace(input, true, m.platformCatalog)
	var resolved projectPlatformResolution
	if err == nil {
		if !m.collaborationProviderAvailable(input.Binding.Provider) {
			err = hostToolUnavailable("managed_repository")
		} else {
			err = m.checkWorkspaceRepository(&w)
		}
	}
	if err == nil {
		m.mu.Lock()
		resolved, err = m.resolveWorkspacePlatformLocked(owner, w)
		if err == nil && resolved.record.Version != version {
			err = ErrConflict
		}
		m.mu.Unlock()
	}
	if err == nil {
		app, ok := m.platformCatalog.WorkspaceApplication(input.Binding.Provider)
		if !ok {
			err = ErrRequest
		} else {
			facts, verifyErr := m.verifyWorkspaceRepository(ctx, owner, w, resolved, app)
			err = verifyErr
			if err == nil {
				v.Status, v.Branch, v.Changeset, v.ObservedAt = "ready", facts.Branch, facts.Changeset, time.Now().UTC()
			}
		}
	}
	if err != nil {
		v.Blocker = &collaborationRepositoryBlocker{Code: "failed", Reason: "repository_read_failed", Message: "Repository baseline readiness could not be verified."}
		var d *requestDiagnostic
		if errors.As(err, &d) {
			v.Blocker.Reason, v.Blocker.Message, v.Blocker.Field, v.Blocker.Hint = d.Reason, d.Message, d.Field, d.Hint
		}
		switch {
		case errors.Is(err, ErrIdentity), errors.Is(err, platform.ErrCredential):
			v.Blocker.Code = "identity"
			if v.Blocker.Reason == "repository_read_failed" {
				v.Blocker.Reason = "repository_identity_changed"
			}
		case errors.Is(err, context.Canceled):
			v.Blocker.Reason = "repository_read_cancelled"
		case errors.Is(err, context.DeadlineExceeded):
			v.Blocker.Reason = "repository_read_timeout"
		case errors.Is(err, ErrConflict):
			v.Blocker.Code = "conflict"
			if v.Blocker.Reason == "repository_read_failed" {
				v.Blocker.Reason = "repository_observation_changed"
			}
		}
		// requestDiagnostic.Error includes its cause's text. Keep that cause
		// locally authored while retaining the original errors.Is/As chain.
		return v, resolved, &requestDiagnostic{cause: &collaborationRepositoryPreflightError{cause: err}, Reason: v.Blocker.Reason, Message: v.Blocker.Message, Field: v.Blocker.Field, Hint: v.Blocker.Hint}
	}
	return v, resolved, nil
}
