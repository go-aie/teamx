package room

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

func TestCodeReviewHTTPCLIAndLegacyIsolation(t *testing.T) {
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
	req.OperationID = "review-cli"
	req.ExpectedRevision = v.Revision
	req.Review = &collaboration.ReviewInput{PublicationID: "publication-one", Title: "Actual change", Body: "Actual checks"}
	var captured collaborationExecutionRequest
	_, env := collaborationDiagnosticEndpoint(t, m, svc, req.Caller, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/collaboration/review" {
				b, _ := io.ReadAll(r.Body)
				_ = json.Unmarshal(b, &captured)
				r.Body = io.NopCloser(bytes.NewReader(b))
			}
			next.ServeHTTP(w, r)
		})
	})
	body, _ := json.Marshal(map[string]any{"review": req.Review})
	args := []string{"review", "--assignment", req.AssignmentID, "--id", req.OperationID, "--revision", strconv.FormatUint(v.Revision, 10), "--input", "-"}
	err := runCollaborationCLI(t.Context(), args, bytes.NewReader(body), io.Discard, io.Discard, func(k string) string { return env[k] })
	if err == nil || !strings.Contains(err.Error(), codeapi.ErrUnsupported.Error()) {
		t.Fatal("legacy workflow admitted Review", err)
	}
	if captured.Review == nil || *captured.Review != *req.Review || captured.ExpectedRevision != req.ExpectedRevision || captured.OperationID != req.OperationID || captured.Caller != req.Caller {
		t.Fatal("CLI lost stable request", captured)
	}
	for _, caller := range []Caller{humanCaller, agentCallerIdentity(svc.collaborationRun.Lead())} {
		q := req
		q.Caller = caller
		q.ServiceEpoch = m.epoch
		w := managerHTTP(m, "/v1/collaboration/review", q)
		if w.Code != http.StatusForbidden {
			t.Fatal("non-author Review", w.Code, w.Body.String())
		}
	}
	after := svc.collaborationExecution(req.AssignmentID).Snapshot()
	if len(after.CodeReviews) != 0 || after.Delivery != nil || after.Baseline != v.Baseline {
		t.Fatal("legacy work changed")
	}
	for _, args := range [][]string{{"review", "--assignment", req.AssignmentID}, {"review", "--assignment", req.AssignmentID, "--id", "missing-revision"}} {
		if err := runCollaborationCLI(t.Context(), args, bytes.NewReader(body), io.Discard, io.Discard, func(k string) string { return env[k] }); err == nil {
			t.Fatal("missing stable owner admitted")
		}
	}
	// The original structured body has no destination or native handle override.
	bad := []byte(`{"review":{"publication_id":"one","title":"Change","body":"Checks","target":"other"}}`)
	if err := runCollaborationCLI(t.Context(), args, bytes.NewReader(bad), io.Discard, io.Discard, func(k string) string { return env[k] }); err == nil {
		t.Fatal("target override admitted")
	}
	help, ok := collaborationHelpText("review")
	if !ok || !strings.Contains(help, "review_snapshot") || !strings.Contains(help, "admitted complete workflow") {
		t.Fatal(help)
	}
}
