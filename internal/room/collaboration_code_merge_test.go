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

func TestCodeMergeHTTPCLIAndLegacyIsolation(t *testing.T) {
	m, _, req, _ := collaborationExecutionFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		return collaborationConsumeInput(ctx, s, id)
	}, nil)
	collaborationExecutionOperation(t, m, "start", req)
	v := waitCollaborationExecution(t, m, req, "needs_attention")
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	m.mu.Unlock()
	req.ServiceInfo = svc.info
	req.Caller = agentCallerIdentity(svc.collaborationRun.Lead())
	req.OperationID, req.ExpectedRevision = "merge-cli", v.Revision
	req.Merge = &collaboration.MergeInput{DeliveryID: "delivery-one", AcceptanceID: "accepted-one"}
	var captured collaborationExecutionRequest
	_, env := collaborationDiagnosticEndpoint(t, m, svc, req.Caller, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/collaboration/merge" {
				b, _ := io.ReadAll(r.Body)
				_ = json.Unmarshal(b, &captured)
				r.Body = io.NopCloser(bytes.NewReader(b))
			}
			next.ServeHTTP(w, r)
		})
	})
	body, _ := json.Marshal(map[string]any{"merge": req.Merge})
	args := []string{"merge", "--assignment", req.AssignmentID, "--id", req.OperationID, "--revision", strconv.FormatUint(v.Revision, 10), "--input", "-"}
	err := runCollaborationCLI(t.Context(), args, bytes.NewReader(body), io.Discard, io.Discard, func(k string) string { return env[k] })
	if err == nil || !strings.Contains(err.Error(), codeapi.ErrUnsupported.Error()) {
		t.Fatal("legacy merge admitted", err)
	}
	if captured.Merge == nil || *captured.Merge != *req.Merge || captured.ExpectedRevision != req.ExpectedRevision || captured.OperationID != req.OperationID || captured.Caller != req.Caller {
		t.Fatal("lost merge owner", captured)
	}
	q := req
	q.Caller, q.ServiceEpoch = agentCallerIdentity(v.Assignment.Worker), m.epoch
	w := managerHTTP(m, "/v1/collaboration/merge", q)
	if w.Code != http.StatusForbidden {
		t.Fatal("worker merge admitted", w.Code, w.Body.String())
	}
	// Final target authorization is an authenticated human control, never a
	// Lead/worker claim of permission or a technical acceptance side effect.
	grant := req
	grant.Action = "authorize_final"
	grant.OperationID = "grant-final"
	for _, denied := range []Caller{agentCallerIdentity(v.Assignment.Worker), req.Caller} {
		grant.Caller = denied
		w := managerHTTP(m, "/v1/collaboration/control", grant)
		if w.Code != http.StatusForbidden {
			t.Fatal("agent authorized final target", w.Code, w.Body.String())
		}
	}
	q.Caller = humanCaller
	w = managerHTTP(m, "/v1/collaboration/merge", q)
	if !strings.Contains(w.Body.String(), codeapi.ErrUnsupported.Error()) {
		t.Fatal("human legacy merge not refused", w.Code, w.Body.String())
	}
	for _, missing := range [][]string{{"merge", "--assignment", req.AssignmentID}, {"merge", "--assignment", req.AssignmentID, "--id", "no-revision"}} {
		if err := runCollaborationCLI(t.Context(), missing, bytes.NewReader(body), io.Discard, io.Discard, func(k string) string { return env[k] }); err == nil {
			t.Fatal("missing stable owner admitted")
		}
	}
	for _, body := range []string{`{"merge":{"delivery_id":"one","acceptance_id":"accepted","target":"other"}}`, `{"merge":{"delivery_id":"one","acceptance_id":"accepted","strategy":"squash"}}`} {
		if err := runCollaborationCLI(t.Context(), args, strings.NewReader(body), io.Discard, io.Discard, func(k string) string { return env[k] }); err == nil {
			t.Fatal("native override admitted")
		}
	}
	if e := svc.collaborationExecution(req.AssignmentID).Snapshot(); len(e.CodeMerges) != 0 || e.Baseline != v.Baseline || e.BusinessCompleted() {
		t.Fatal("legacy changed", e.View())
	}
	help, ok := collaborationHelpText("merge")
	if !ok || !strings.Contains(help, "ACTUAL target input") || !strings.Contains(help, "same-subject land credential scoped only to this exact target") || !strings.Contains(help, "close without persisted success evidence stays unknown") {
		t.Fatal(help)
	}
	for _, want := range []string{"guidance.owner=lead", "guidance.action=merge", "GUIDANCE_ACCEPTANCE_ID", "never the ready_for_review", "Never just refresh --revision", "--detail", "Keep stderr separate", "exit status before parsing stdout", "Never replay an unknown write"} {
		if !strings.Contains(help, want) {
			t.Fatal("missing merge guidance", want)
		}
	}
	for _, text := range []string{help, collaborationLeadInstructions} {
		if !strings.Contains(text, "status.final_authorization") || !strings.Contains(text, "duplicate") {
			t.Fatal("saved final authorization recovery guidance missing", text)
		}
	}
}

func TestCodeMergeExplicitHTTPCLI(t *testing.T) {
	m, room, q, r := collaborationOperationActionFixture(t, true, false)
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	svc.collaborationRun = r
	m.mu.Unlock()
	_, env := collaborationDiagnosticEndpoint(t, m, svc, agentCallerIdentity(r.Lead()), nil)
	e := r.Snapshot()
	run := func(rev uint64, acceptance string, want ...string) {
		t.Helper()
		body, _ := json.Marshal(map[string]any{"merge": collaboration.MergeInput{DeliveryID: e.DeliveryID, AcceptanceID: acceptance}})
		args := []string{"merge", "--assignment", q.AssignmentID, "--id", "explicit", "--revision", strconv.FormatUint(rev, 10), "--input", "-"}
		err := runCollaborationCLI(t.Context(), args, bytes.NewReader(body), io.Discard, io.Discard, func(k string) string { return env[k] })
		for _, s := range want {
			if err == nil || !strings.Contains(err.Error(), s) {
				t.Errorf("missing %q in %v", s, err)
			}
		}
		if after := r.Snapshot(); after.Revision != e.Revision || len(after.CodeMerges) != 0 {
			t.Fatal("preflight saved merge")
		}
	}
	accepted := e.Acceptances[len(e.Acceptances)-1].ID
	run(e.Revision+1, accepted, collaboration.ReasonRevisionConflict, "not_applied", "code_merges")
	run(e.Revision, "ready", collaboration.ReasonAcceptanceStale, "already saved", "not_applied")
	run(e.Revision, accepted, "code_merge_not_authorized", "not_applied", "original_operation_id=explicit", "authorize_final")
}
