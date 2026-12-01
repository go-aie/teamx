package gitlab

import (
	"context"
	"net/http"
	"net/url"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlab"
)

// Access credentials are supplied for one original core lease; no token is cached.
func (Accounts) ReadAPI(ctx context.Context, origin string, credential platform.AccessCredential, transport http.RoundTripper, path string, query url.Values, headers http.Header, limit int64) (gitlab.APIResponse, error) {
	return gitlab.NewReadAPIWithCredential(origin, credential, transport)(ctx, path, query, headers, limit)
}
func (Accounts) ValidProjectSearch(search string) bool { return gitlab.ValidProjectSearch(search) }
func (Accounts) ListProjects(ctx context.Context, read gitlab.ReadAPI, search string, page int) (gitlab.ProjectPage, error) {
	return gitlab.ListProjects(ctx, read, search, page)
}
func (Accounts) GetProject(ctx context.Context, read gitlab.ReadAPI, id int64) (gitlab.Project, error) {
	return gitlab.GetProject(ctx, read, id)
}
func (Accounts) VerifyProject(ctx context.Context, origin, project string, credential platform.AccessCredential, transport http.RoundTripper) (int64, error) {
	return gitlab.VerifyProjectWithCredential(ctx, origin, project, credential, transport)
}
