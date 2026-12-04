package room

import (
	"fmt"

	"github.com/go-aie/teamx/internal/workspace"
	workspacegit "github.com/go-aie/teamx/internal/workspace/git"
)

// Unbound Git repositories use the common local backend.
func normalizeGitWorkspace(w workspaceConfig, _ bool) (workspaceConfig, error) {
	if w.Repository != nil {
		source, err := workspacegit.Normalize(workspace.Source{URL: w.Repository.URL, Branch: w.Repository.Branch})
		if err != nil {
			return workspaceConfig{}, fmt.Errorf("%w: invalid workspace repository", ErrRequest)
		}
		repo := *w.Repository
		repo.URL, repo.Branch = source.URL, source.Branch
		w.Repository = &repo
	}

	return w, nil
}
