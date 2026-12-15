package room

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

// These transport checks all reject writes against the same legacy execution.
// Keep one authenticated Room/Workspace/Session setup; code workflows and their
// failure matrices are exercised by Runner tests and the successful Room path.
func TestCodeWorkflowCLIHTTPAndLegacyIsolation(t *testing.T) {
	m, _, req, _ := collaborationExecutionFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		return collaborationConsumeInput(ctx, s, id)
	}, nil)
	collaborationExecutionOperation(t, m, "start", req)
	v := waitCollaborationExecution(t, m, req, "needs_attention")
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	m.mu.Unlock()
	for _, tc := range []struct {
		name string
		run  func(*testing.T, *roomManager, *service, collaborationExecutionRequest, collaboration.ExecutionView)
	}{
		{"publication", testCodePublicationHTTPCLIAndLegacyIsolation},
		{"review", testCodeReviewHTTPCLIAndLegacyIsolation},
		{"acceptance", testCodeAcceptanceCLIHTTPPreservesSubjectAndOriginalCaller},
		{"merge", testCodeMergeHTTPCLIAndLegacyIsolation},
		{"compact-inputs", testCollaborationCodeInputsAuthenticatedCLIAndLegacyIsolation},
	} {
		if !t.Run(tc.name, func(t *testing.T) { tc.run(t, m, svc, req, v) }) {
			// A failed no-write check cannot supply the next transport's fixture.
			t.FailNow()
		}
	}
}

func testCodePublicationHTTPCLIAndLegacyIsolation(t *testing.T, m *roomManager, svc *service, req collaborationExecutionRequest, v collaboration.ExecutionView) {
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

func testCodeReviewHTTPCLIAndLegacyIsolation(t *testing.T, m *roomManager, svc *service, req collaborationExecutionRequest, v collaboration.ExecutionView) {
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

func testCodeAcceptanceCLIHTTPPreservesSubjectAndOriginalCaller(t *testing.T, m *roomManager, svc *service, req collaborationExecutionRequest, v collaboration.ExecutionView) {
	caller := agentCallerIdentity(svc.collaborationRun.Lead())
	repository := codeapi.RepositoryRef{Provider: "git", Instance: "private-store", RepositoryID: "code"}
	snapshot := codeapi.ReviewSnapshot{Review: codeapi.ReviewRef{Provider: "review", Instance: "reviews", Scope: "independent-space", Repository: repository, NativeID: "original"}, Head: codeapi.VersionRef{Repository: repository, ID: "immutable-head"}, Target: codeapi.BranchHead{Branch: codeapi.BranchRef{Repository: repository, Name: "epic"}, Version: codeapi.VersionRef{Repository: repository, ID: "target-input"}}, Token: "opaque/token", State: codeapi.ReviewOpen}
	acceptance := &collaboration.AcceptanceInput{Subject: &codeapi.VerificationSubject{Stage: codeapi.VerifyAuthor, Snapshot: snapshot, Version: snapshot.Head}, DeliveryID: "original-delivery", DeliveryDigest: "original-digest", Decision: "ready_for_review", Summary: "actual independent report", Checks: []collaboration.AcceptanceCheck{{Commit: snapshot.Head.ID, Description: "actual check", Result: "passed", Source: "independent_execution", Executor: "agent:" + caller.ID + "/" + caller.MembershipID, Evidence: []string{"actual record"}, Required: true, TargetInput: true}}}
	var captured collaborationExecutionRequest
	_, env := collaborationDiagnosticEndpoint(t, m, svc, caller, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/collaboration/acceptance" {
				b, _ := io.ReadAll(r.Body)
				_ = json.Unmarshal(b, &captured)
				r.Body = io.NopCloser(bytes.NewReader(b))
			}
			next.ServeHTTP(w, r)
		})
	})
	body, _ := json.Marshal(map[string]any{"acceptance": acceptance})
	args := []string{"acceptance", "--assignment", req.AssignmentID, "--id", "original-acceptance", "--revision", strconv.FormatUint(v.Revision, 10), "--input", "-"}
	if err := runCollaborationCLI(t.Context(), args, bytes.NewReader(body), io.Discard, io.Discard, func(k string) string { return env[k] }); err == nil {
		t.Fatal("legacy workflow accepted code subject")
	}
	if captured.Caller != caller || captured.ExpectedRevision != v.Revision || captured.OperationID != "original-acceptance" || !reflect.DeepEqual(captured.Acceptance, acceptance) {
		t.Fatal("transport lost subject or verifier ownership", captured)
	}
	// Result verification uses the same endpoint and binds the original merge,
	// exact result and author delivery without accepting a forged verifier.
	acceptance.Subject.Stage = codeapi.VerifyResult
	acceptance.Subject.Version.ID = "immutable-merge-result"
	acceptance.Subject.MergeRequestID = "original-merge"
	acceptance.Checks[0].Commit = acceptance.Subject.Version.ID
	acceptance.Decision = "accepted"
	resultBody, _ := json.Marshal(map[string]any{"acceptance": acceptance})
	resultArgs := append([]string(nil), args...)
	resultArgs[4] = "result-acceptance"
	if err := runCollaborationCLI(t.Context(), resultArgs, bytes.NewReader(resultBody), io.Discard, io.Discard, func(k string) string { return env[k] }); err == nil {
		t.Fatal("legacy accepted a result subject")
	}
	if !reflect.DeepEqual(captured.Acceptance, acceptance) || captured.Caller != caller {
		t.Fatal("lost exact result subject", captured)
	}
	// Verifier is server-bound output. It is never accepted as an input override.
	bad := bytes.Replace(body, []byte(`"decision":"ready_for_review"`), []byte(`"verifier":{"agent_id":"someone"},"decision":"ready_for_review"`), 1)
	if err := runCollaborationCLI(t.Context(), args, bytes.NewReader(bad), io.Discard, io.Discard, func(k string) string { return env[k] }); err == nil || !strings.Contains(err.Error(), "unknown field") {
		t.Fatal("input forged verifier", err)
	}
	for _, worker := range []Caller{agentCallerIdentity(v.Assignment.Worker)} {
		denied := req
		denied.Caller = worker
		denied.ServiceEpoch = m.epoch
		denied.OperationID = "worker-acceptance"
		denied.Acceptance = acceptance
		denied.ExpectedRevision = v.Revision
		w := managerHTTP(m, "/v1/collaboration/acceptance", denied)
		if w.Code != http.StatusForbidden {
			t.Fatal("author could save own conclusion", w.Code, w.Body.String())
		}
	}
}

func testCodeMergeHTTPCLIAndLegacyIsolation(t *testing.T, m *roomManager, svc *service, req collaborationExecutionRequest, v collaboration.ExecutionView) {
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

func testCollaborationCodeInputsAuthenticatedCLIAndLegacyIsolation(t *testing.T, m *roomManager, svc *service, req collaborationExecutionRequest, v collaboration.ExecutionView) {
	caller := agentCallerIdentity(v.Assignment.Worker)
	var captured collaborationExecutionRequest
	_, env := collaborationDiagnosticEndpoint(t, m, svc, caller, func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(body, &captured); err != nil {
				t.Error(err)
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
			next.ServeHTTP(w, r)
		})
	})
	for _, tc := range []struct{ action, body string }{
		{"publish", `{"publish":{"expected_head":"c1` + strings.Repeat("b", 64) + `"}}`},
		{"delivery", `{"delivery":{"publication_id":"publication","review_request_id":"review","commit":"c1` + strings.Repeat("b", 64) + `","changes":["actual"],"verification_refs":["actual check"]}}`},
	} {
		args := []string{tc.action, "--assignment", req.AssignmentID, "--id", "compact-" + tc.action, "--input", "-"}
		if tc.action == "publish" {
			args = append(args, "--revision", "1")
		}
		err := runCollaborationCLI(t.Context(), args, strings.NewReader(tc.body), io.Discard, io.Discard, func(k string) string { return env[k] })
		if err == nil || !strings.Contains(err.Error(), codeapi.ErrUnsupported.Error()) {
			t.Fatal("compact input entered non-code workflow", err)
		}
		if captured.Caller != caller || captured.OperationID != "compact-"+tc.action || captured.AssignmentID != req.AssignmentID {
			t.Fatal("lost authenticated identity", captured)
		}
		if tc.action == "publish" && (captured.PublishCommit == nil || captured.Publish != nil) || tc.action == "delivery" && (captured.DeliveryReferences == nil || captured.Delivery != nil) {
			t.Fatal("lost compact shape", captured)
		}
	}
	// HTTP decoding also catches mixed shapes before an explicit null disappears.
	body, _ := json.Marshal(collaborationExecutionRequest{ServiceInfo: svc.info, Caller: caller, AssignmentID: req.AssignmentID, OperationID: "mixed"})
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(body, &fields)
	fields["delivery"] = json.RawMessage(`{"publication_id":"publication","review_request_id":"review","commit":"exact","dependencies":null}`)
	w := managerHTTP(m, "/v1/collaboration/delivery", fields)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), `"reason":"mixed_delivery_input"`) || !strings.Contains(w.Body.String(), `"field":"delivery.dependencies"`) {
		t.Fatal(w.Code, w.Body.String())
	}
	if len(svc.collaborationExecution(req.AssignmentID).Snapshot().CodePublications) != 0 || svc.collaborationExecution(req.AssignmentID).Snapshot().Delivery != nil {
		t.Fatal("rejection changed execution")
	}
	// The resident role routes to the implemented short inputs in local help.
	help, ok := collaborationHelpText("delivery")
	if !ok || !strings.Contains(collaborationWorkerInstructions, "submit_delivery --help") || !strings.Contains(help, "review_request_id") || strings.Contains(help, "expects a complete repository/version") {
		t.Fatal(help)
	}
}
