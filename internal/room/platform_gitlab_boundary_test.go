package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"strings"
	"testing"

	builtingitlab "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/gitlabauth"
)

// Exercise native parsing through the selected account adapter and the actual
// member/Selection HTTP error writer. No other platform interprets these errors.
func TestSelectedGitLabProjectDiagnosticsRetainHTTPAndCause(t *testing.T) {
	for _, tc := range []struct {
		name   string
		remote int
		status int
		code   string
		cause  error
	}{
		{name: "unauthorized", remote: 401, status: 401, code: "credential"},
		{name: "forbidden", remote: 403, status: 403, code: "permission_denied"},
		{name: "missing", remote: 404, status: 404, code: "not_found"},
		{name: "rate limited", remote: 429, status: 429, code: "rate_limited"},
		{name: "server error", remote: 500, status: 502, code: "query_failed"},
		{name: "malformed response", remote: 200, status: 502, code: "invalid_response"},
		{name: "cancelled", status: 408, code: "cancelled", cause: context.Canceled},
		{name: "timeout", status: 504, code: "timeout", cause: context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			read := gitlab.NewReadAPI("https://gitlab.example", platform.NewSecret("test-token"), workspaceHTTPFunc(func(*http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: tc.remote, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(`{"private":"remote-body"}`))}, nil
			}))
			if tc.cause != nil {
				read = func(context.Context, string, url.Values, http.Header, int64) (gitlabauth.APIResponse, error) {
					return gitlabauth.APIResponse{}, fmt.Errorf("bounded read: %w", tc.cause)
				}
			}
			accounts := builtingitlab.Accounts{}
			for _, query := range []func() error{
				func() error { _, err := accounts.ListProjects(t.Context(), read, "", 1); return err },
				func() error { _, err := accounts.GetProject(t.Context(), read, 7); return err },
			} {
				err := query()
				var diagnostic *platformtools.ReadError
				if !errors.As(err, &diagnostic) || diagnostic.Cause == nil {
					t.Fatal("lost native error cause", err)
				}
				if tc.cause != nil && !errors.Is(err, tc.cause) {
					t.Fatal("lost cancellation/timeout", err)
				}
				if tc.cause == nil && gitlab.ProjectReadErrorCode(err) != tc.code {
					t.Fatal("native error no longer discoverable", err)
				}
				w := httptest.NewRecorder()
				writePlatformSetupReadError(w, err)
				var body map[string]string
				if w.Code != tc.status || json.Unmarshal(w.Body.Bytes(), &body) != nil || len(body) != 1 || body["code"] != tc.code {
					t.Fatal("changed HTTP diagnostic", w.Code, w.Body.String())
				}
			}
		})
	}
}

func TestGitLabMemberProjectReceiptReopensWithoutQuery(t *testing.T) {
	m, _, _, req, _ := gitlabProjectSelectionFixture(t)
	req.Input.TodosEnabled = nil
	req.Input.EventsEnabled = boolPointer(true)
	req.Input.ProjectID, req.Input.ProjectPath = 7, "team/project"
	saved := gitlabMemberApply(t, m, "notifications", req)
	path := m.platformMemberPath(req.OperationID)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]json.RawMessage
	if err := json.Unmarshal(raw, &wire); err != nil {
		t.Fatal(err)
	}
	// Freeze the pre-extraction project shape in an otherwise valid original
	// receipt. Opening/replaying must neither query the provider nor rewrite it.
	wire["project"] = json.RawMessage(`{"id":7,"name":"Project","path_with_namespace":"team/project"}`)
	raw, err = json.MarshalIndent(wire, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	reopened := testManager(t, m.store.dir, nil)
	svc := eventLiveService(t, &eventHarness{m: reopened, room: roomSummary{RoomIdentity: req.RoomIdentity}})
	req.ServiceInfo = svc.info
	selected := reopened.connectionProviders["gitlab"]
	selected.Runtime.Native = struct{}{}
	reopened.connectionProviders["gitlab"] = selected
	if got := gitlabMemberApply(t, reopened, "notifications", req); !reflect.DeepEqual(got, saved) {
		t.Fatal("legacy project receipt changed", got)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(after, raw) {
		t.Fatal("receipt opening or replay rewrote old bytes", err)
	}
}
