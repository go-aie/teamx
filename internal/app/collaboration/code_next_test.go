package collaboration

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func codeNextFixture() ProgressInput {
	in := taskProgressFixture()
	d, _ := codePolicyFixture()
	in.Definition.CodePolicy = d.CodePolicy
	in.Definition.CodePolicy.Authorization.MergeEpic = true
	in.LeadToolReason = ""
	e := &in.Executions[1]
	s := codeapi.ReviewSnapshot{Review: codeapi.ReviewRef{NativeID: "23"}, Head: codeapi.VersionRef{ID: e.Delivery.Commit}, Target: codeapi.BranchHead{Branch: d.CodePolicy.Epic}, Token: "revision-1", State: codeapi.ReviewOpen, ObservedAt: in.Now}
	e.CodeReviews = []CodeReview{{State: "saved", Snapshot: &s}}
	e.CodeReviewObservation = &codeapi.ReviewObservation{Snapshot: s, MergeAllowed: true}
	e.CodeTransitions = []CodeTransition{{State: "applied", Request: taskapi.AuthorityTransition{Action: taskapi.EnterReview}}}
	e.Phase, e.LocalSettled = "awaiting_review", true
	a := testAcceptance(*e)
	a.Subject = &codeapi.VerificationSubject{Stage: codeapi.VerifyAuthor, Snapshot: s, Version: s.Head}
	e.Acceptances = []Acceptance{{ID: "author-accepted", AcceptanceInput: a, Epoch: e.AcceptanceEpoch}}
	return in
}

func TestCodeNextStrictProgress(t *testing.T) {
	for _, tc := range []struct {
		name          string
		change        func(*ProgressInput, *Execution)
		owner, action string
		reason        string
	}{
		{"accepted can merge", func(*ProgressInput, *Execution) {}, "lead", "merge", ""},
		{"ready still needs handoff", func(_ *ProgressInput, e *Execution) {
			e.Acceptances[0].Decision = "ready_for_review"
			e.CodeTransitions = nil
			e.Phase, e.LocalSettled = "delivery_ready", false
		}, "lead", "submit_review", ""},
		{"strict still needs independent acceptance", func(_ *ProgressInput, e *Execution) { e.Acceptances = nil }, "lead", "verify_delivery", ""},
		{"settlement before merge", func(_ *ProgressInput, e *Execution) { e.LocalSettled = false }, "none", "await_settlement", "author_settlement_pending"},
		{"observation absent", func(_ *ProgressInput, e *Execution) { e.CodeReviewObservation = nil }, "external", "refresh_source", "source_stale"},
		{"observation old", func(_ *ProgressInput, e *Execution) {
			e.CodeReviewObservation.Snapshot.ObservedAt = e.CodeReviewObservation.Snapshot.ObservedAt.Add(-time.Minute)
		}, "external", "refresh_source", "source_stale"},
		{"different candidate", func(_ *ProgressInput, e *Execution) { e.CodeReviewObservation.Snapshot.Token = "other" }, "lead", "request_changes", "candidate_changed"},
		{"target-dependent acceptance expired", func(_ *ProgressInput, e *Execution) {
			e.Acceptances[0].Checks[0].TargetInput = true
			e.CodeReviewObservation.Snapshot.Target.Version.ID = "new-target-input"
		}, "lead", "verify_delivery", ""},
		{"unexplained gate", func(_ *ProgressInput, e *Execution) { e.CodeReviewObservation.MergeAllowed = false }, "external", "refresh_source", codeapi.NativeGateUnknown},
		{"old unclassified observation", func(_ *ProgressInput, e *Execution) {
			e.CodeReviewObservation.MergeAllowed = false
			e.CodeReviewObservation.BlockReason = "native_review_not_ready"
		}, "external", "refresh_source", codeapi.NativeGateUnknown},
		{"explicit missing capability", func(_ *ProgressInput, e *Execution) {
			e.CodeReviewObservation.MergeAllowed = false
			e.CodeReviewObservation.BlockReason = string(codeapi.MissingTargetProtection)
		}, "external", "await_managed_merge", "managed_merge_unavailable"},
		{"native checks wait", func(_ *ProgressInput, e *Execution) {
			e.CodeReviewObservation.MergeAllowed = false
			e.CodeReviewObservation.Gates = []codeapi.ReviewGate{{Code: codeapi.NativeChecksPending, State: "waiting"}}
		}, "external", "await_native_checks", codeapi.NativeChecksPending},
		{"native check failure", func(_ *ProgressInput, e *Execution) {
			e.CodeReviewObservation.MergeAllowed = false
			e.CodeReviewObservation.Gates = []codeapi.ReviewGate{{Code: codeapi.NativeChecksFailed, State: "failed"}, {Code: codeapi.NativeApprovalRequired, State: "waiting"}}
		}, "lead", "request_changes", codeapi.NativeChecksFailed},
		{"native approval", func(_ *ProgressInput, e *Execution) {
			e.CodeReviewObservation.MergeAllowed = false
			e.CodeReviewObservation.Gates = []codeapi.ReviewGate{{Code: codeapi.NativeApprovalRequired, State: "waiting"}}
		}, "external", "await_native_approval", codeapi.NativeApprovalRequired},
		{"incomplete gate state is unknown", func(_ *ProgressInput, e *Execution) {
			e.CodeReviewObservation.Gates = []codeapi.ReviewGate{{Code: codeapi.NativeApprovalRequired}}
		}, "external", "refresh_source", codeapi.NativeGateUnknown},
		{"draft", func(_ *ProgressInput, e *Execution) {
			e.CodeReviewObservation.MergeAllowed = false
			e.CodeReviewObservation.Gates = []codeapi.ReviewGate{{Code: codeapi.ReviewDraft, State: "waiting"}}
		}, "lead", "prepare_review", codeapi.ReviewDraft},
		{"unauthorized epic", func(in *ProgressInput, _ *Execution) { in.Definition.CodePolicy.Authorization.MergeEpic = false }, "operator", "inspect_merge_authorization", "merge_not_authorized"},
		{"unauthorized final", func(in *ProgressInput, e *Execution) {
			in.Definition.Integration = e.Assignment.Task
			in.Definition.CodePolicy.Authorization.MergeFinal = false
		}, "operator", "authorize_final_merge", "final_authorization_required"},
		{"saved target grant", func(in *ProgressInput, e *Execution) {
			in.Definition.Integration = e.Assignment.Task
			p := in.Definition.CodePolicy
			p.Authorization.MergeFinal = false
			e.FinalAuthorization = &FinalMergeAuthorization{AssignmentID: e.Assignment.ID, Target: p.Target, Source: in.Definition.Source, SourceSeq: 42, By: p.Authorization.HumanID}
		}, "lead", "merge", ""},
		{"saved collaboration Room grant", func(in *ProgressInput, e *Execution) {
			in.Definition.Integration = e.Assignment.Task
			p := in.Definition.CodePolicy
			p.Authorization.MergeFinal = false
			e.FinalAuthorization = &FinalMergeAuthorization{AssignmentID: e.Assignment.ID, Target: p.Target, Source: in.Definition.Lead.RoomIdentity, SourceSeq: 42, By: p.Authorization.HumanID}
		}, "lead", "merge", ""},
		{"foreign target grant", func(in *ProgressInput, e *Execution) {
			in.Definition.Integration = e.Assignment.Task
			in.Definition.CodePolicy.Authorization.MergeFinal = false
			e.FinalAuthorization = &FinalMergeAuthorization{AssignmentID: "other", SourceSeq: 42}
		}, "operator", "authorize_final_merge", "final_authorization_required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := codeNextFixture()
			e := &in.Executions[1]
			tc.change(&in, e)
			before, _ := json.Marshal(in)
			n := e.CodeReviewNext(in.Definition, in.Now)
			p := ProjectProgress(in).Tasks[1]
			if n == nil || n.Owner != tc.owner || n.Action != tc.action || p.Next.Owner != n.Owner || p.Next.Action != n.Action || tc.reason != "" && !hasProgressReason(p, tc.reason) {
				t.Fatal(n, p)
			}
			if tc.action != "await_managed_merge" && hasProgressReason(p, "managed_merge_unavailable") {
				t.Fatal("invented missing merge capability", p)
			}
			after, _ := json.Marshal(in)
			if !bytes.Equal(before, after) {
				t.Fatal("projection changed original facts")
			}
		})
	}
}

func TestCodeNextControlsAndOriginalReceiptsTakePriority(t *testing.T) {
	for _, tc := range []struct {
		name   string
		change func(*ProgressInput, *Execution)
		action string
	}{
		{"paused", func(in *ProgressInput, _ *Execution) { in.Paused = true }, "continue_collaboration"},
		{"ended", func(in *ProgressInput, _ *Execution) { in.Ended = true }, "none"},
		{"unknown write", func(_ *ProgressInput, e *Execution) { e.PendingID = "original-unknown" }, "reconcile"},
		{"pending merge", func(_ *ProgressInput, e *Execution) {
			e.CodeMerges = []CodeMerge{{State: codeapi.MergePending, Request: codeapi.MergeRequest{RequestID: "original-merge"}}}
		}, "reconcile"},
		{"stopping", func(_ *ProgressInput, e *Execution) { e.StopRequested = true }, "await_settlement"},
		{"task control stopped", func(in *ProgressInput, e *Execution) { in.Stopped = []taskapi.TaskRef{e.Assignment.Task} }, "inspect_execution"},
		{"dispatch disabled still permits finish", func(in *ProgressInput, _ *Execution) { in.DispatchDisabled = true }, "merge"},
		{"stale task facts", func(in *ProgressInput, _ *Execution) { in.SourceError = "unavailable" }, "refresh_source"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := codeNextFixture()
			tc.change(&in, &in.Executions[1])
			if p := ProjectProgress(in).Tasks[1]; p.Next.Action != tc.action {
				t.Fatal(p)
			}
		})
	}
}

func TestCodeReviewGatePublicViewsAreDetached(t *testing.T) {
	in := codeNextFixture()
	e := in.Executions[1]
	e.CodeReviewObservation.Gates = []codeapi.ReviewGate{{Code: codeapi.NativeApprovalRequired, State: "waiting", Approvers: []string{"platform:eligible-account"}}}
	v := e.View()
	v.CodeReviewObservation.Gates[0].Approvers[0] = "changed-view"
	if e.CodeReviewObservation.Gates[0].Approvers[0] != "platform:eligible-account" {
		t.Fatal("public view changed persisted gate facts")
	}
	copy := cloneExecution(e)
	if copy.CodeReviewObservation.Gates[0].Approvers[0] != "platform:eligible-account" {
		t.Fatal("snapshot lost native facts")
	}
}

func TestEndedAuthorityOverridesPauseButNeverUnknownWrites(t *testing.T) {
	in := codeNextFixture()
	e := &in.Executions[1]
	e.Phase, e.Paused, e.Error = "blocked", true, "code_authority_requires_reconciliation"
	e.Delivery.ReviewSnapshot = e.currentCodeReview()
	e.Authority = &taskapi.AuthorityObservation{Task: e.Assignment.Task, Responsibility: taskapi.ResponsibilityEnded, ObservedAt: in.Now}
	p := ProjectProgress(in).Tasks[1]
	if p.Next.Action != "reconcile" || !hasProgressReason(p, "execution_authority_ended") || !hasProgressReason(p, "saved_review_unverified") {
		t.Fatal(p)
	}
	e.PendingID, e.PendingAction = "original-release", "release_responsibility"
	p = ProjectProgress(in).Tasks[1]
	if !hasProgressReason(p, "write_outcome_unknown") || hasProgressReason(p, "execution_authority_ended") {
		t.Fatal(p)
	}
}
