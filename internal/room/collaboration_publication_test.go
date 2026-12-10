package room

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

func TestCodePublicationHTTPCLIAndLegacyIsolation(t *testing.T) {
	m, _, req, _ := collaborationExecutionFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		return collaborationConsumeInput(ctx, s, id)
	}, nil)
	collaborationExecutionOperation(t, m, "start", req)
	v := waitCollaborationExecution(t, m, req, "needs_attention")
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	m.mu.Unlock()
	req.ServiceInfo = svc.info
	req.Caller = agentCallerIdentity(v.Assignment.Worker)
	req.OperationID, req.ExpectedRevision = "publication-cli", v.Revision
	req.Publish = &collaboration.PublishInput{ExpectedHead: codeapi.VersionRef{Repository: codeapi.RepositoryRef{Provider: "scion", Instance: "https://scion.invalid", RepositoryID: "code/independent"}, ID: "c1" + strings.Repeat("b", 64)}}
	var captured collaborationExecutionRequest
	_, env := collaborationDiagnosticEndpoint(t, m, svc, req.Caller, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/collaboration/publish" {
				b, _ := io.ReadAll(r.Body)
				_ = json.Unmarshal(b, &captured)
				r.Body = io.NopCloser(bytes.NewReader(b))
			}
			next.ServeHTTP(w, r)
		})
	})
	body, _ := json.Marshal(map[string]any{"publish": req.Publish})
	var out bytes.Buffer
	err := runCollaborationCLI(t.Context(), []string{"publish", "--assignment", req.AssignmentID, "--id", req.OperationID, "--revision", strconv.FormatUint(req.ExpectedRevision, 10), "--input", "-"}, bytes.NewReader(body), &out, io.Discard, func(k string) string { return env[k] })
	if err == nil || !strings.Contains(err.Error(), codeapi.ErrUnsupported.Error()) {
		t.Fatal("legacy workflow admitted publication", err)
	}
	if captured.Publish == nil || *captured.Publish != *req.Publish || captured.OperationID != req.OperationID || captured.ExpectedRevision != req.ExpectedRevision || captured.Caller != req.Caller {
		t.Fatal("CLI lost original request", captured)
	}
	for _, caller := range []Caller{humanCaller, agentCallerIdentity(svc.collaborationRun.Lead())} {
		q := req
		q.Caller = caller
		q.ServiceEpoch = m.epoch
		w := managerHTTP(m, "/v1/collaboration/publish", q)
		if w.Code != http.StatusForbidden {
			t.Fatal("non-author publication", w.Code, w.Body.String())
		}
	}
	after := svc.collaborationExecution(req.AssignmentID).Snapshot()
	if len(after.CodePublications) != 0 || after.Delivery != nil || after.FinishID != "" || after.Baseline != v.Baseline {
		t.Fatal("rejected publication changed legacy work")
	}
	for _, args := range [][]string{{"publish", "--assignment", req.AssignmentID}, {"publish", "--assignment", req.AssignmentID, "--id", "missing-revision"}} {
		if err := runCollaborationCLI(t.Context(), args, bytes.NewReader(body), io.Discard, io.Discard, func(k string) string { return env[k] }); err == nil {
			t.Fatal("missing stable owner accepted", args)
		}
	}
	text, ok := collaborationHelpText("publish")
	if !ok || !strings.Contains(text, "Original worker") || !strings.Contains(text, "Full code-policy launch remains closed") {
		t.Fatal(text)
	}
}

func TestCodePublicationDiagnosticsRetainOutcome(t *testing.T) {
	for _, tc := range []struct {
		cause           error
		reason, outcome string
	}{{codeapi.ErrConflict, "code_publication_precondition", "not_applied"}, {codeapi.ErrOutcomeUnknown, "code_publication_unknown", "unknown"}} {
		w := httptest.NewRecorder()
		writeAPIError(w, collaborationDiagnostic(&collaboration.Diagnostic{Cause: tc.cause, Reason: tc.reason, Outcome: tc.outcome, OperationID: "original-publication", Field: "publish", Hint: "Preserve original intent."}))
		var failure apiError
		if json.Unmarshal(w.Body.Bytes(), &failure) != nil || w.Code != http.StatusConflict || failure.Reason != tc.reason || failure.Outcome != tc.outcome || failure.OperationID != "original-publication" {
			t.Fatal(w.Code, w.Body.String())
		}
	}
}
