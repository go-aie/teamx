package room

import (
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/workspace"
)

// Kind-less snapshots retain their original Git semantics. Other backends must
// have a selected normalizer; reading a snapshot never supplies a platform.
func normalizeWorkspaceBackend(w workspaceConfig, suggestion bool, catalogs ...*platforms.Catalog) (workspaceConfig, error) {
	if w.Repository == nil {
		if w.Binding != nil {
			return workspaceConfig{}, ErrRequest
		}
		return w, nil
	}
	if w.Binding == nil && (w.Repository.Kind == "" || w.Repository.Kind == "git") {
		return normalizeGitWorkspace(w, suggestion)
	}
	if w.Binding == nil || len(catalogs) == 0 {
		return workspaceConfig{}, ErrRequest
	}
	app, ok := catalogs[0].WorkspaceApplication(w.Binding.Provider)
	kind := w.Repository.Kind
	if kind == "" {
		kind = "git"
	}
	if !ok || app.Kind != kind || app.Normalize == nil {
		return workspaceConfig{}, ErrRequest
	}
	source, binding, err := app.Normalize(workspace.Source{URL: w.Repository.URL, Branch: w.Repository.Branch}, w.Binding, suggestion)
	if err != nil {
		return workspaceConfig{}, notificationRoomError(err)
	}
	repo := *w.Repository
	repo.URL, repo.Branch = source.URL, source.Branch
	w.Repository, w.Binding = &repo, binding
	return w, nil
}
