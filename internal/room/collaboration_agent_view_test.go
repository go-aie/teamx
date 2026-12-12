package room

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func TestCollaborationAgentViewKeepsCurrentAndUnknownEvidence(t *testing.T) {
	v := collaboration.ExecutionView{Assignment: collaboration.Assignment{ID: "exact-assignment"}, Revision: 12, DeliveryID: "current", CurrentAcceptanceID: "current-acceptance", Delivery: &taskapi.Delivery{PublicationID: "current-publication", Commit: "actual"}, FinishReceipts: map[string]collaboration.FinishReceipt{
		"old-done": {DeliveryID: "old", Done: true}, "current-finish": {DeliveryID: "current", Done: true}, "unknown-finish": {DeliveryID: "old"},
	}}
	for i := 0; i < 10; i++ {
		id := fmt.Sprintf("old-%d", i)
		v.DeliveryVersions = append(v.DeliveryVersions, collaboration.DeliveryVersion{ID: id, Delivery: taskapi.Delivery{Changes: []string{strings.Repeat("retained evidence ", 50)}}})
		v.Acceptances = append(v.Acceptances, collaboration.Acceptance{ID: id, AcceptanceInput: collaboration.AcceptanceInput{Summary: strings.Repeat("old actual check ", 50)}})
		v.Publications = append(v.Publications, collaboration.PublicationView{RequestID: id, State: "published", Receipt: &codeapi.Publication{}})
		v.CodeReviews = append(v.CodeReviews, collaboration.ReviewView{RequestID: id, State: "saved", PublicationID: id, Snapshot: &codeapi.ReviewSnapshot{}})
	}
	v.DeliveryVersions = append(v.DeliveryVersions, collaboration.DeliveryVersion{ID: "current"})
	v.Acceptances = append(v.Acceptances, collaboration.Acceptance{ID: "current-acceptance"})
	v.Publications = append(v.Publications, collaboration.PublicationView{RequestID: "unknown-publication", State: "unknown"}, collaboration.PublicationView{RequestID: "unproven-publication", State: "published"}, collaboration.PublicationView{RequestID: "current-publication", State: "published"})
	v.CodeReviews = append(v.CodeReviews, collaboration.ReviewView{RequestID: "unknown-review", State: "unknown"}, collaboration.ReviewView{RequestID: "unproven-review", State: "saved"}, collaboration.ReviewView{RequestID: "current-review", PublicationID: "current-publication", State: "saved"})
	v.CodeMerges = []collaboration.MergeView{{RequestID: "old-merged", State: codeapi.MergeApplied, Receipt: &codeapi.MergeResult{Result: &codeapi.VersionRef{ID: "actual"}}}, {RequestID: "unknown-merge", State: codeapi.MergeUnknown}, {RequestID: "unproven-merge", State: codeapi.MergeApplied}, {RequestID: "current-merge", State: codeapi.MergeApplied}}
	before, _ := json.Marshal(v)
	body, err := json.Marshal(compactCollaborationExecution(v, "old-0"))
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"current", "current-acceptance", "old-0", "unknown-publication", "unknown-review", "unknown-merge", "unknown-finish", "current-finish", "unproven-publication", "unproven-review", "unproven-merge", "--detail"} {
		if !bytes.Contains(body, []byte(ref)) {
			t.Fatal("lost required evidence", ref)
		}
	}
	for _, ref := range []string{"old-1", "old-done", "old-merged"} {
		if bytes.Contains(body, []byte(ref)) {
			t.Fatal("unrelated successful history retained", ref)
		}
	}
	after, _ := json.Marshal(v)
	if !bytes.Equal(before, after) || len(body)*2 >= len(before) {
		t.Fatalf("source mutated or history not reduced: %d -> %d", len(before), len(body))
	}
	t.Logf("execution JSON bytes: %d -> %d", len(before), len(body))
	normal, _ := json.Marshal(compactCollaborationExecution(collaboration.ExecutionView{Assignment: collaboration.Assignment{ID: "current"}}, ""))
	if bytes.Contains(normal, []byte("--detail")) {
		t.Fatal("normal state unnecessarily requests another history read")
	}
}

func TestCollaborationAgentStatusDetailRestoresFullHistory(t *testing.T) {
	m, req, _, svc := collaborationDiagnosticFixture(t)
	for _, id := range []string{"old-conclusion", "current-conclusion"} {
		v := svc.collaborationExecution(req.AssignmentID).Snapshot().View()
		req.OperationID, req.ExpectedRevision = id, v.Revision
		req.Acceptance = &collaboration.AcceptanceInput{DeliveryID: v.DeliveryID, DeliveryDigest: v.DeliveryDigest, Decision: "needs_verification", Summary: "Actual pending independent verification"}
		collaborationExecutionOperation(t, m, "acceptance", req)
	}
	_, env := collaborationDiagnosticEndpoint(t, m, svc, req.Caller, nil)
	for _, detail := range []bool{false, true} {
		args := []string{"status", "--assignment", req.AssignmentID}
		if detail {
			args = append(args, "--detail")
		}
		var out bytes.Buffer
		if err := runCollaborationCLI(t.Context(), args, nil, &out, io.Discard, func(k string) string { return env[k] }); err != nil {
			t.Fatal(err)
		}
		var view collaboration.ExecutionView
		if err := json.Unmarshal(out.Bytes(), &view); err != nil {
			t.Fatal(err)
		}
		want := 1
		if detail {
			want = 2
		}
		if len(view.Acceptances) != want || view.CurrentAcceptanceID != "current-conclusion" {
			t.Fatal("wrong history view", detail, out.String())
		}
	}
	w := managerHTTP(m, "/v1/collaboration/status", req)
	var full collaboration.ExecutionView
	if err := json.Unmarshal(w.Body.Bytes(), &full); err != nil || len(full.Acceptances) != 2 {
		t.Fatal("HTTP history changed", err)
	}
}

func TestCollaborationAgentWriteAndStatusSameSnapshot(t *testing.T) {
	_, d, e := reviewedRoomSnapshot(t)
	v := e.View()
	v.Guidance = localCollaborationExecutionGuidance(e, v, collaborationControl{}, d)
	next := e.CodeReviewNext(d, time.Now())
	for _, action := range []string{"acceptance", "status"} {
		raw, err := json.Marshal(agentExecutionView(v, action, "ready"))
		var got struct {
			collaboration.ExecutionView
			Receipt *collaborationWriteReceipt `json:"receipt"`
		}
		if err != nil || json.Unmarshal(raw, &got) != nil || next == nil || got.Guidance == nil || got.Guidance.Owner != "service" || got.Guidance.Owner != next.Owner || got.Guidance.Action != next.Action || got.Guidance.CodeReferences != next.References() || got.Revision != e.Revision || got.DeliveryID != e.DeliveryID || got.LocalSettled != e.LocalSettled || got.DeliveryDigest != v.DeliveryDigest {
			t.Fatal("inconsistent current step", string(raw), next, err)
		}
		if action == "acceptance" {
			if got.Receipt == nil || got.Receipt.State != "saved" || got.Receipt.Decision != "ready_for_review" || got.Receipt.Stage != codeapi.VerifyAuthor || got.Receipt.ID != "ready" || !bytes.HasPrefix(raw, []byte(`{"receipt":`)) {
				t.Fatal(string(raw))
			}
		} else if got.Receipt != nil || !bytes.HasPrefix(raw, []byte(`{"guidance":`)) {
			t.Fatal(string(raw))
		}
	}
}

func TestCollaborationAgentReplayKeepsOriginalAndCurrent(t *testing.T) {
	v := collaboration.ExecutionView{DeliveryID: "new", Revision: 42, Guidance: &collaboration.ExecutionGuidance{Owner: "operator", CodeReferences: collaboration.CodeReferences{OperationID: "inspect"}}, CodeMerges: []collaboration.MergeView{
		{RequestID: "original", MergeInput: collaboration.MergeInput{DeliveryID: "old", AcceptanceID: "author"}, State: codeapi.MergeApplied, Receipt: &codeapi.MergeResult{Result: &codeapi.VersionRef{ID: "landed"}}},
		{RequestID: "inspect", State: codeapi.MergeRejected},
		{RequestID: "missing", State: codeapi.MergeApplied},
		{RequestID: "pending", State: codeapi.MergePending},
	}}
	// A compact status can omit the saved ID even though replay returns it.
	status, err := json.Marshal(agentExecutionView(v, "status", ""))
	if err != nil || bytes.Contains(status, []byte(`"original"`)) || !bytes.Contains(status, []byte("--detail")) {
		t.Fatal(string(status), err)
	}
	for _, tc := range []struct{ id, state string }{{"original", "merged"}, {"missing", "unknown"}, {"pending", "pending"}} {
		raw, err := json.Marshal(agentExecutionView(v, "merge", tc.id))
		var got struct {
			collaboration.ExecutionView
			Receipt *collaborationWriteReceipt `json:"receipt"`
		}
		if err != nil || json.Unmarshal(raw, &got) != nil || got.Receipt == nil || got.Receipt.ID != tc.id || got.Receipt.State != tc.state || got.DeliveryID != "new" || got.Revision != 42 || got.LocalSettled || len(got.CodeMerges) < 3 || got.CodeMerges[len(got.CodeMerges)-3].RequestID != "inspect" {
			t.Fatal(string(raw), err)
		}
		if tc.id == "original" && (got.Receipt.DeliveryID != "old" || got.Receipt.AcceptanceID != "author" || got.Receipt.Result == nil || got.Receipt.Result.ID != "landed") {
			t.Fatal(string(raw))
		}
	}
}

func TestCollaborationAgentSupersededHistory(t *testing.T) {
	old := collaboration.CodeActionBasis{DeliveryID: "old"}
	v := collaboration.ExecutionView{DeliveryID: "new", CodeTransitions: []collaboration.CodeTransitionView{
		{RequestID: "old-applied", Basis: old, State: "applied", Snapshot: &codeapi.ReviewSnapshot{}},
		{RequestID: "old-pending", Basis: old, State: "pending"},
		{RequestID: "old-unproven", Basis: old, State: "applied"},
		{RequestID: "current", Basis: collaboration.CodeActionBasis{DeliveryID: "new"}, State: "applied", Snapshot: &codeapi.ReviewSnapshot{}},
	}, OperationNotices: []collaboration.OperationNotice{
		{Key: "published", Kind: "native_approval", Seq: 1, Basis: `{"delivery_id":"old"}`},
		{Key: "not-sent", Kind: "native_approval", Basis: `{"delivery_id":"old"}`},
		{Key: "legacy", Kind: "native_approval", Seq: 2, Basis: "legacy"},
	}}
	raw, err := json.Marshal(compactCollaborationExecution(v, ""))
	var got collaboration.ExecutionView
	if err != nil || json.Unmarshal(raw, &got) != nil || len(got.CodeTransitions) != 3 || got.CodeTransitions[0].RequestID != "old-pending" || len(got.OperationNotices) != 2 || got.OperationNotices[0].Key != "not-sent" || !bytes.Contains(raw, []byte("--detail")) {
		t.Fatal(string(raw), err)
	}
}
