package room

import (
	"context"
	"net/http"
	"net/url"

	"github.com/go-aie/teamx/internal/platform"
	gitlabtypes "github.com/go-aie/teamx/internal/platform/gitlab/types"
	"github.com/go-aie/teamx/internal/platform/gitlabauth"
)

// Native DTOs stay provider-owned. The owner retains the original OAuth lease,
// Call, member admission and version checks, including late-result rejection.
type gitlabReadRuntime interface {
	ReadAPI(context.Context, string, platform.AccessCredential, http.RoundTripper, string, url.Values, http.Header, int64) (gitlabauth.APIResponse, error)
	ValidProjectSearch(string) bool
	ListProjects(context.Context, gitlabauth.ReadAPI, string, int) (gitlabtypes.ProjectPage, error)
	GetProject(context.Context, gitlabauth.ReadAPI, int64) (gitlabtypes.Project, error)
	VerifyProject(context.Context, string, string, platform.AccessCredential, http.RoundTripper) (int64, error)
}

func (m *roomManager) gitlabReads() (gitlabReadRuntime, error) {
	r, ok := m.connectionProviders["gitlab"].Runtime.Native.(gitlabReadRuntime)
	if !ok || r == nil {
		return nil, ErrRequest
	}
	return r, nil
}
