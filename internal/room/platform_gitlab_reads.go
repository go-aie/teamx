package room

import (
	"context"
	"net/http"
	"net/url"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlab"
)

// Native DTOs stay provider-owned. The owner retains the original OAuth lease,
// Call, member admission and version checks, including late-result rejection.
type gitlabReadRuntime interface {
	ReadAPI(context.Context, string, platform.AccessCredential, http.RoundTripper, string, url.Values, http.Header, int64) (gitlab.APIResponse, error)
	ValidProjectSearch(string) bool
	ListProjects(context.Context, gitlab.ReadAPI, string, int) (gitlab.ProjectPage, error)
	GetProject(context.Context, gitlab.ReadAPI, int64) (gitlab.Project, error)
	VerifyProject(context.Context, string, string, platform.AccessCredential, http.RoundTripper) (int64, error)
}

func (m *roomManager) gitlabReads() (gitlabReadRuntime, error) {
	r, ok := m.connectionProviders["gitlab"].Runtime.Native.(gitlabReadRuntime)
	if !ok || r == nil {
		return nil, ErrRequest
	}
	return r, nil
}
