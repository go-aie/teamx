package gitlab

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlab"
	gitlabtypes "github.com/go-aie/teamx/internal/platform/gitlab/types"
	"github.com/go-aie/teamx/internal/platform/gitlabauth"
)

func (a Accounts) ReadAccountHTTP(ctx context.Context, origin string, credential platform.AccessCredential, transport http.RoundTripper, path string, query url.Values, headers http.Header, limit int64) (platforms.SelectionHTTPResponse, error) {
	r, err := a.ReadAPI(ctx, origin, credential, transport, path, query, headers, limit)
	return platforms.SelectionHTTPResponse{Data: r.Data, Header: r.Header, Status: r.Status, Bytes: r.Bytes}, err
}

// Access credentials are supplied for one original core lease; no token is cached.
func (Accounts) ReadAPI(ctx context.Context, origin string, credential platform.AccessCredential, transport http.RoundTripper, path string, query url.Values, headers http.Header, limit int64) (gitlabauth.APIResponse, error) {
	return gitlab.NewReadAPIWithCredential(origin, credential, transport)(ctx, path, query, headers, limit)
}
func (Accounts) ListProjects(ctx context.Context, read gitlabauth.ReadAPI, search string, page int) (gitlabtypes.ProjectPage, error) {
	result, err := gitlab.ListProjects(ctx, read, search, page)
	return result, projectReadDiagnostic(err)
}
func (Accounts) GetProject(ctx context.Context, read gitlabauth.ReadAPI, id int64) (gitlabtypes.Project, error) {
	result, err := gitlab.GetProject(ctx, read, id)
	return result, projectReadDiagnostic(err)
}
func (Accounts) VerifyProject(ctx context.Context, origin, project string, credential platform.AccessCredential, transport http.RoundTripper) (int64, error) {
	result, err := gitlab.VerifyProjectWithCredential(ctx, origin, project, credential, transport)
	return result, projectReadDiagnostic(err)
}

// Project queries and Selection share the native diagnostic projection. Core
// transports retain the original JSON/status without interpreting GitLab errors.
func projectReadDiagnostic(err error) error {
	code := gitlab.ProjectReadErrorCode(err)
	status := http.StatusBadGateway
	switch {
	case errors.Is(err, context.Canceled):
		code, status = "cancelled", http.StatusRequestTimeout
	case errors.Is(err, context.DeadlineExceeded):
		code, status = "timeout", http.StatusGatewayTimeout
	case code == "credential":
		status = http.StatusUnauthorized
	case code == "permission_denied":
		status = http.StatusForbidden
	case code == "not_found":
		status = http.StatusNotFound
	case code == "invalid_request":
		status = http.StatusBadRequest
	case code == "rate_limited":
		status = http.StatusTooManyRequests
	}
	if code == "" {
		return err
	}
	body, _ := json.Marshal(struct {
		Code string `json:"code"`
	}{code})
	return &platformtools.ReadError{Status: status, Body: body, Cause: err}
}
