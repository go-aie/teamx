package scion

import (
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/scion/settings"
	"github.com/go-aie/teamx/internal/workspace"
)

func notificationWorkspace() *platforms.NotificationRepositoryWorkspace {
	return &platforms.NotificationRepositoryWorkspace{
		Directory: "scion-workspace-intents", RetryPath: "/v1/platform/scion/workspace/retry", SelectionKind: "repositories", ValidBinding: settings.ValidBinding, NormalizeRepository: settings.NormalizeRepository,
		Observe: func(state notification.State) (platforms.RepositoryWorkspaceObservation, bool) {
			s, ok := platforms.NotificationNative(state).(scion.State)
			if !ok {
				return platforms.RepositoryWorkspaceObservation{}, false
			}
			return platforms.RepositoryWorkspaceObservation{Binding: s.Binding, Config: s.Config, Repository: s.Repository}, true
		},
		SelectionConfig: func(in platforms.SelectionInput, d platforms.SelectionDraft, target notification.Target) (notification.RepositoryConfig, error) {
			if in.Provider != "scion" || in.Kind != "repositories" {
				return notification.RepositoryConfig{}, notification.ErrRequest
			}
			var repo scion.RepositoryEvidence
			if d.Repository == nil || !platforms.DecodeSelectionValue(*d.Repository, &repo) || !repo.Valid() {
				return notification.RepositoryConfig{}, notification.ErrRequest
			}
			cfg := scion.DefaultConfig(in.PlatformID)
			cfg.Repository, cfg.Target = repo.Name, target
			return cfg, nil
		},
		SelectionEvidence: func(d platforms.SelectionDraft) any {
			var repo scion.RepositoryEvidence
			if d.Repository != nil {
				platforms.DecodeSelectionValue(*d.Repository, &repo)
			}
			return repo
		},
		Target: func(a registry.Account, repo string) (workspace.Source, platform.ProjectBinding) {
			return workspace.Source{URL: a.URL + "/" + repo}, platform.ProjectBinding{Provider: "scion", URL: a.URL, Project: repo, PlatformID: a.PlatformID}
		},
	}
}
