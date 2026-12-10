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

func TestCodeAcceptanceCLIHTTPPreservesSubjectAndOriginalCaller(t *testing.T) {
	m, _, req, _ := collaborationExecutionFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		return collaborationConsumeInput(ctx, s, id)
	}, nil)
	collaborationExecutionOperation(t, m, "start", req)
	v := waitCollaborationExecution(t, m, req, "needs_attention")
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	m.mu.Unlock()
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
