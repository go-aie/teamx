package room

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"reflect"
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
	m, req, svc := collaborationDiagnosticFixture(t)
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
	d, e := reviewedRoomSnapshot(t)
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

func TestCollaborationAgentCurrentDeliveryOnce(t *testing.T) {
	d := taskapi.Delivery{Commit: "head", PublicationID: "pub", ReviewID: "42", VerificationRefs: []string{"independent evidence reference"}, Unverified: []string{"pending check"}}
	version := collaboration.DeliveryVersion{ID: "delivery", Delivery: d, RecordedBy: "agent:worker/member"}
	version.Author.AgentID, version.Author.MembershipID = "worker", "member"
	version.Supersedes, version.CreatedAt, version.Revision = "prior", time.Unix(100, 0).UTC(), 5
	sub := collaboration.DeliverySubmissionView{
		DeliverySubmission: collaboration.DeliverySubmission{
			ID: version.ID, PublicationID: d.PublicationID, Author: version.Author, TechnicalID: "rework", Revision: 4, ReviewRequestID: "review-id",
			Input: collaboration.DeliverySubmissionInput{Commit: d.Commit, Unverified: d.Unverified, VerificationRefs: d.VerificationRefs, SupersedesDeliveryID: version.Supersedes},
		},
		State: "delivered", OperationID: version.ID,
	}
	sub.Input.Review.Title, sub.Input.Review.Body = "original title", "original body"
	v := collaboration.ExecutionView{
		Assignment: collaboration.Assignment{ID: "task"}, DeliveryID: version.ID, Delivery: &d,
		Baseline: "base", WorkID: "work", Turn: 1, Dependencies: []taskapi.DependencyVersion{{}},
		DeliveryVersions:    []collaboration.DeliveryVersion{version},
		DeliverySubmissions: []collaboration.DeliverySubmissionView{sub},
		Acceptances:         []collaboration.Acceptance{{ID: "decision", AcceptanceInput: collaboration.AcceptanceInput{DeliveryID: version.ID, Decision: "needs_verification"}}},
	}
	before, _ := json.Marshal(v)
	for _, action := range []string{"status", "acceptance", "merge"} {
		body, err := json.Marshal(agentExecutionView(v, action, "decision"))
		if err != nil || bytes.Count(body, []byte("independent evidence reference")) != 1 || !bytes.Contains(body, []byte("status --assignment task --detail")) ||
			action == "acceptance" && !bytes.Contains(body, []byte(`"receipt":{"action":"acceptance"`)) {
			t.Fatal(action, string(body), err)
		}
		var got collaboration.ExecutionView
		if err := json.Unmarshal(body, &got); err != nil {
			t.Fatal(err)
		}
		wantVersion, wantSub := version, sub
		wantVersion.Delivery.VerificationRefs = nil
		wantSub.Input.VerificationRefs = nil
		if !reflect.DeepEqual(got.Delivery, &d) || !reflect.DeepEqual(got.DeliveryVersions, []collaboration.DeliveryVersion{wantVersion}) ||
			!reflect.DeepEqual(got.DeliverySubmissions, []collaboration.DeliverySubmissionView{wantSub}) {
			t.Fatal("lost delivery metadata or rework references", string(body))
		}
		// The Lead reads these keys directly in the public diamond journey.
		var cli bytes.Buffer
		if err := writeManagedCodeJSON(&cli, agentExecutionView(v, action, "decision")); err != nil {
			t.Fatal(err)
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(cli.Bytes(), &fields); err != nil {
			t.Fatal(err)
		}
		for _, key := range []string{"dependencies", "delivery", "baseline", "work_id", "turn", "delivery_versions", "delivery_submissions"} {
			if len(fields[key]) == 0 {
				t.Fatalf("%s missing %s", action, key)
			}
		}
		if !bytes.Contains(fields["delivery_submissions"], []byte(`"pr":{"title":"original title","body":"original body"}`)) ||
			!bytes.Contains(fields["delivery_versions"], []byte(`"pr_id":"42"`)) {
			t.Fatal(cli.String())
		}
	}
	after, _ := json.Marshal(v)
	if !bytes.Equal(before, after) {
		t.Fatal("presentation modified the source execution")
	}
	check := func(operation string) {
		t.Helper()
		body, err := json.Marshal(agentExecutionView(v, "status", operation))
		var got collaboration.ExecutionView
		if err != nil || json.Unmarshal(body, &got) != nil || !reflect.DeepEqual(got.DeliverySubmissions, v.DeliverySubmissions) || !reflect.DeepEqual(got.DeliveryVersions, v.DeliveryVersions) {
			t.Fatal("missing original evidence", string(body), err)
		}
	}
	check(version.ID)
	v.DeliverySubmissions[0].State = "unknown"
	check("")
	v.DeliverySubmissions[0] = sub
	v.DeliverySubmissions[0].Input.Unverified = []string{"different check"}
	check("")
	v.DeliverySubmissions[0] = sub
	v.DeliveryVersions[0].Delivery.Commit = "different"
	check("")
	v.Delivery = nil
	check("")

	// A managed submission has no commit until TeamX records the delivery.
	d.Changes = []string{"file"}
	d.AuthorChecks = []taskapi.AuthorCheck{{Commit: d.Commit, Description: "file", Result: "passed", Required: true, Evidence: []string{"ok"}}}
	sub.Managed = &collaboration.CommitIntent{Result: d.Commit, Supersedes: version.Supersedes}
	sub.Input.Commit, sub.Input.SupersedesDeliveryID = "", ""
	sub.Input.Changes = d.Changes
	sub.Input.AuthorChecks = []taskapi.AuthorCheck{d.AuthorChecks[0]}
	sub.Input.AuthorChecks[0].Commit = ""
	v.Delivery, v.DeliveryVersions[0].Delivery, v.DeliverySubmissions[0] = &d, d, sub
	body, err := json.Marshal(agentExecutionView(v, "status", ""))
	var managed collaboration.ExecutionView
	if err != nil || json.Unmarshal(body, &managed) != nil || len(managed.DeliverySubmissions) != 1 || len(managed.DeliverySubmissions[0].Input.AuthorChecks) != 0 ||
		!reflect.DeepEqual(managed.Delivery, &d) || !bytes.Contains(body, []byte("--detail")) || len(v.DeliverySubmissions[0].Input.AuthorChecks) != 1 {
		t.Fatal("managed checks must show the delivered version and preserve original evidence", string(body), err)
	}
	check(version.ID)
}
