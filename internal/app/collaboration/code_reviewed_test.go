package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// reviewedSnapshots uses isolated Git and the existing controlled native
// owners. Return detached snapshots so recovery and notification tests can
// vary controls, observations and original receipt states independently.
func reviewedSnapshots(t *testing.T) (*preparationHarness, map[string]Execution) {
	t.Helper()
	h, _, _, _, input := automaticFixture(t)
	r := h.r
	r.mu.Lock()
	r.definition.CodePolicy.SubtaskMergeMode = SubtaskMergeLeadReview
	r.record.Version = 4
	r.host.CheckTechnical = func() error { return nil }
	r.mu.Unlock()
	deliverAutomatic(t, h, input)
	snapshots := map[string]Execution{"delivery": r.Snapshot()}
	acceptCodeFixture(t, h, "ready", "ready_for_review")
	snapshots["ready"] = r.Snapshot()
	submitCodeFixture(t, h, "handoff", "ready")
	snapshots["handoff"] = r.Snapshot()
	acceptCodeFixture(t, h, "author", "accepted")
	snapshots["author"] = r.Snapshot()
	if err := runMerge(t, h, MergeInput{DeliveryID: "delivery-one", AcceptanceID: "author"}); err != nil {
		t.Fatal(err)
	}
	snapshots["merged"] = r.Snapshot()
	acceptResult(t, h)
	snapshots["result"] = r.Snapshot()
	return h, snapshots
}

func TestReviewedWorkflowSnapshots(t *testing.T) {
	h, ss := reviewedSnapshots(t)
	d := h.r.definition
	policy := *d.CodePolicy
	d.CodePolicy = &policy
	for _, tc := range []struct{ stage, old, new, acceptance string }{
		{"delivery", "verify_delivery", "verify_delivery", ""},
		{"ready", "submit_review", "reviewed_submit", "ready"},
		{"handoff", "verify_delivery", "verify_delivery", ""},
		{"author", "merge", "merge", "author"},
		{"merged", "verify_merge_result", "verify_merge_result", ""},
		{"result", "finish", "reviewed_finish", "result-accepted"},
	} {
		for _, modern := range []bool{false, true} {
			e := cloneExecution(ss[tc.stage])
			def := d
			owner, action := "lead", tc.old
			if modern {
				def.Version, e.Version = CodeDefinitionVersion, reviewedExecutionVersion
				action = tc.new
				if action != tc.old {
					owner = "service"
				}
			}
			n := e.CodeReviewNext(def, time.Now())
			if n == nil || n.Owner != owner || n.Action != action || n.AcceptanceID != tc.acceptance || n.DeliveryID != e.DeliveryID || n.OperationID != "" {
				t.Fatal(tc.stage, modern, n)
			}
			if m := e.appliedMerge(); m != nil && n.MergeRequestID != m.Request.RequestID {
				t.Fatal(n)
			}
			if tc.stage == "merged" && !slices.Contains(n.Reasons, "merge_result_verification_pending") {
				t.Fatal(n)
			}
			if e.ValidateFormat() != nil || e.validateCodePolicyFormat(def) != nil {
				t.Fatal(tc.stage, e.ValidateFormat())
			}
			in := ProgressInput{Now: time.Now(), Definition: def, Assignments: []Assignment{e.Assignment}, Executions: []Execution{e}, Scope: taskapi.Observation{Root: def.Root, ObservedAt: time.Now(), Tasks: []taskapi.Task{{Ref: e.Assignment.Task, State: taskapi.Open}, {Ref: def.Integration, State: taskapi.Open}}}}
			p := ProjectProgress(in).Tasks[0]
			if p.Next.Owner != owner || p.Next.Action != action || p.Next.CodeReferences != n.References() || p.Next.AssignmentID != e.Assignment.ID {
				t.Fatal(tc.stage, n, p.Next)
			}
		}
	}
	d.CodePolicy.SubtaskMergeMode = SubtaskMergeAuto
	if n := ss["delivery"].CodeReviewNext(d, time.Now()); n.Owner != "service" || n.Action != "automatic_submit" {
		t.Fatal(n)
	}
	for _, stage := range []string{"merged", "result"} {
		e := ss[stage]
		n := e.CodeReviewNext(d, time.Now())
		if n.Owner != "lead" || n.Action != map[string]string{"merged": "verify_merge_result", "result": "finish"}[stage] {
			t.Fatal(n)
		}
	}
	// An original reviewed plan remains Lead-owned even under auto.
	original := cloneExecution(ss["handoff"])
	original.CodeTransitions[0].State = "planned"
	original.FinishID = "handoff"
	f := original.FinishReceipts["handoff"]
	f.Done, f.NativeStarted = false, false
	original.FinishReceipts["handoff"] = f
	for _, mode := range []SubtaskMergeMode{SubtaskMergeLeadReview, SubtaskMergeAuto} {
		policy.SubtaskMergeMode = mode
		n := original.CodeReviewNext(d, time.Now())
		if n.Owner != "lead" || n.Action != "await_transition" || n.OperationID != "handoff" || n.AcceptanceID != "ready" {
			t.Fatal(mode, n)
		}
	}
}

func TestReviewedHostAndReceiptFormats(t *testing.T) {
	h, ss := reviewedSnapshots(t)
	r := h.r
	if _, err := r.prepareReviewedFinish(); err == nil {
		t.Fatal("old execution admitted")
	}
	for _, stage := range []string{"ready", "result"} {
		e := cloneExecution(ss[stage])
		e.Version = reviewedExecutionVersion
		r.mu.Lock()
		r.definition.Version = CodeDefinitionVersion
		r.record = cloneExecution(e)
		r.mu.Unlock()
		f, err := r.prepareReviewedFinish()
		if err != nil || f.By != "" || f.Basis.Actor != "service" || f.Basis.Kind != "reviewed" || f.AcceptanceID != e.currentAcceptance().ID || f.Basis.AcceptanceID != f.AcceptanceID || r.Snapshot().Revision != e.Revision {
			t.Fatal(stage, f, err)
		}
		if err := e.requireCodeBasis(r.definition, f.Basis, f.AcceptanceID, f.Action, "original"); err != nil {
			t.Fatal(err)
		}
		if err := r.Finish(t.Context(), "human-finish", "human", f.Action, f.DeliveryID, f.AcceptanceID); !errors.Is(err, taskapi.ErrConflict) {
			t.Fatal(err)
		}
		r.Freeze(true)
		if _, err := r.prepareReviewedFinish(); err == nil {
			t.Fatal("frozen")
		}
		r.Freeze(false)
		r.host.CheckTechnical = func() error { return taskapi.ErrPermissionDenied }
		if _, err := r.prepareReviewedFinish(); !errors.Is(err, taskapi.ErrPermissionDenied) {
			t.Fatal(err)
		}
		r.host.CheckTechnical = func() error { return nil }
		e.FinishID = "original"
		e.FinishAction = f.Action
		if e.FinishReceipts == nil {
			e.FinishReceipts = map[string]FinishReceipt{}
		}
		e.FinishReceipts[e.FinishID] = f
		if stage == "ready" {
			e.CodeTransitions = []CodeTransition{{Assignment: e.Assignment, Claim: e.Claim, Basis: f.Basis, State: "planned", Request: taskapi.AuthorityTransition{RequestID: "original", Task: e.Assignment.Task, Action: taskapi.EnterReview, Review: e.currentCodeReview()}}}
		} else {
			e.CodeCompletion = &CodeCompletion{Assignment: e.Assignment, Claim: e.Claim, State: "planned", Request: taskapi.CompletionRequest{RequestID: "original", Task: e.Assignment.Task, Merge: *e.appliedMerge().Receipt}}
		}
		raw, err := json.Marshal(e)
		var saved Execution
		if err != nil || json.Unmarshal(raw, &saved) != nil || saved.ValidateFormat() != nil || saved.validateCodePolicyFormat(r.definition) != nil {
			t.Fatal(stage, err, saved.ValidateFormat())
		}
		n := saved.CodeReviewNext(r.definition, time.Now())
		if n.Owner != "service" || n.OperationID != "original" || n.AcceptanceID != f.AcceptanceID || len(n.Reasons) == 0 {
			t.Fatal(n)
		}
		wrongMember := cloneExecution(saved)
		wrongMember.Acceptances[len(wrongMember.Acceptances)-1].Verifier.MembershipID = "replaced"
		if wrongMember.validateCodePolicyFormat(r.definition) == nil {
			t.Fatal("foreign verifier")
		}
		saved.Paused = true
		if n := saved.CodeReviewNext(r.definition, time.Now()); n.Owner != "operator" {
			t.Fatal(n)
		}
		if stage == "ready" {
			saved.CodeTransitions[0].State = "pending"
		} else {
			saved.CodeCompletion.State = "pending"
		}
		if n := saved.CodeReviewNext(r.definition, time.Now()); n.Action != "reconcile" || n.OperationID != "original" {
			t.Fatal(n)
		}
		for _, mutate := range []func(*Execution){
			func(e *Execution) { e.Version = 4 },
			func(e *Execution) { bad := f; bad.By = codeReviewer(h); e.FinishReceipts["original"] = bad },
			func(e *Execution) { e.Acceptances[len(e.Acceptances)-1].Epoch++ },
			func(e *Execution) {
				bad := f
				bad.Basis.Result = codeapi.VersionRef{ID: "other"}
				e.FinishReceipts["original"] = bad
			},
		} {
			bad := cloneExecution(e)
			mutate(&bad)
			if bad.ValidateFormat() == nil {
				t.Fatal("malformed receipt", stage)
			}
		}
	}
}

func TestReviewedWorkflowInvalidEvidence(t *testing.T) {
	h, _, _ := codeAcceptanceFixture(t)
	acceptCodeFixture(t, h, "ready", "ready_for_review")
	d, e := h.r.definition, h.r.Snapshot()
	d.Version, e.Version = CodeDefinitionVersion, reviewedExecutionVersion
	policy := *d.CodePolicy
	policy.SubtaskMergeMode = SubtaskMergeAuto
	d.CodePolicy = &policy
	if e.Assignment.Task != d.Integration {
		t.Fatal("expected final integration")
	}
	if n := e.CodeReviewNext(d, time.Now()); n.Owner != "service" || n.Action != "reviewed_submit" {
		t.Fatal(n)
	}
	for name, change := range map[string]func(*Execution){
		"epoch":          func(e *Execution) { e.AcceptanceEpoch++ },
		"digest":         func(e *Execution) { e.Acceptances[0].DeliveryDigest = "other" },
		"candidate":      func(e *Execution) { e.CodeReviewObservation.Snapshot.Token = "other" },
		"member":         func(e *Execution) { e.Acceptances[0].Verifier.MembershipID = "other" },
		"missing checks": func(e *Execution) { e.Acceptances[0].Checks = nil },
		"unresolved": func(e *Execution) {
			e.Delivery.Unverified = []string{"still required"}
			e.Acceptances[0].DeliveryDigest = DeliveryDigest(e.Assignment.Task, e.Delivery)
		},
		"subject": func(e *Execution) { e.Acceptances[0].Subject.Stage = codeapi.VerifyResult },
	} {
		bad := cloneExecution(e)
		change(&bad)
		if n := bad.CodeReviewNext(d, time.Now()); n == nil || n.Owner == "service" {
			t.Fatal(name, n)
		}
	}
}

func TestReviewedWorkflowVersionPair(t *testing.T) {
	d, c := codePolicyFixture()
	if d.InitialExecutionVersion() != 4 || d.CodePreflight(c).Summary.ReviewedExecution != "" {
		t.Fatal("legacy handoff changed")
	}
	legacy, _ := codePolicyFixture()
	legacy.Version, legacy.CodePolicy.Version, legacy.CodePolicy.SubtaskMergeMode = 2, 1, ""
	if legacy.Validate() != nil || legacy.CodePreflight(c).Check() != nil {
		t.Fatal("legacy definition rejected")
	}
	next := d
	next.Version = CodeDefinitionVersion
	preflight := next.CodePreflight(c)
	if next.Validate() != nil || preflight.Summary.ReviewedExecution == "" || preflight.Check() != nil || next.InitialExecutionVersion() != 5 {
		t.Fatal(preflight)
	}
	for _, version := range []int{1, 2, 3, 4, 5} {
		e := Execution{Version: version}
		if (e.validateCodePolicyFormat(d) == nil) != (version <= 4) {
			t.Fatal(version)
		}
		if (e.validateCodePolicyFormat(legacy) == nil) != (version == 1) || (e.validateCodePolicyFormat(next) == nil) != (version == 5) {
			t.Fatal(version)
		}
	}
}

func TestReviewedSubmissionFormat(t *testing.T) {
	h, _, _, input := submissionFixture(t)
	h.r.mu.Lock()
	h.r.definition.Version = CodeDefinitionVersion
	h.r.record.Version = reviewedExecutionVersion
	h.r.mu.Unlock()
	submitFixture(t, h, "delivery", input)
	e := h.r.Snapshot()
	if e.ValidateFormat() != nil || !e.HasActiveDeliverySubmission() {
		t.Fatal(e.ValidateFormat())
	}
	n := e.CodeReviewNext(h.r.definition, time.Now())
	if n == nil || n.Action != "submit_delivery" || n.OperationID != "delivery" {
		t.Fatal(n)
	}
	restartSubmission(t, h)
	if after := h.r.Snapshot(); after.Version != reviewedExecutionVersion || !after.HasActiveDeliverySubmission() {
		t.Fatal("submission lost on restore")
	}
}

func TestReviewedServiceHandoff(t *testing.T) {
	for _, gate := range []string{"open", codeapi.NativeChecksPending, "unknown", "transient", "planned", "revoked", "changed", "paused"} {
		t.Run(gate, func(t *testing.T) {
			h, a, v, c, input := automaticFixture(t)
			r := h.r
			r.mu.Lock()
			r.definition.CodePolicy.SubtaskMergeMode = SubtaskMergeLeadReview
			r.definition.Version, r.record.Version = CodeDefinitionVersion, reviewedExecutionVersion
			r.host.CheckTechnical = func() error { return nil }
			if gate == codeapi.NativeChecksPending {
				r.host.Code.Reviews = &automaticGateReviews{Reviews: v, gate: gate}
			}
			r.mu.Unlock()
			deliverAutomatic(t, h, input)
			before := r.Snapshot()
			report := codeAcceptance(h, "ready_for_review")
			save := func() error {
				return r.AcceptReport(t.Context(), "ready", codeReviewer(h), before.Revision, report, nil)
			}
			if err := save(); err != nil {
				t.Fatal(err)
			}
			if a.writes.Load() != 0 || r.Snapshot().FinishID != "" {
				t.Fatal("acceptance performed handoff")
			}
			switch gate {
			case "unknown":
				a.lose = taskapi.EnterReview
			case "transient":
				gate := &unappliedHandoff{Authority: r.host.Code.Authority, failure: errors.Join(codeapi.ErrNotApplied, taskapi.ErrUnavailable)}
				r.host.Code.Authority = gate
				if err := r.AdvanceCode(t.Context()); !errors.Is(err, codeapi.ErrNotApplied) || a.writes.Load() != 0 {
					t.Fatal(err)
				}
				gate.failure = nil
			case "planned":
				f, err := r.prepareReviewedFinish()
				if err != nil {
					t.Fatal(err)
				}
				r.mu.Lock()
				err = r.planCodeSubmitLocked("saved-request", f)
				r.mu.Unlock()
				if err != nil {
					t.Fatal(err)
				}
			case "paused":
				r.Freeze(true)
				if err := r.AdvanceCode(t.Context()); err != nil || a.writes.Load() != 0 || r.Snapshot().FinishID != "" {
					t.Fatal(err)
				}
				r.Freeze(false)
			case "changed":
				v.reviewService.mu.Lock()
				v.current.Token = "other"
				v.reviewService.mu.Unlock()
				if err := r.AdvanceCode(t.Context()); err == nil || a.writes.Load() != 0 {
					t.Fatal("changed candidate handed off", err)
				}
				return
			case "revoked":
				r.host.CheckTechnical = func() error { return taskapi.ErrPermissionDenied }
				if err := r.AdvanceCode(t.Context()); !errors.Is(err, taskapi.ErrPermissionDenied) || a.writes.Load() != 0 || r.Snapshot().FinishID != "" {
					t.Fatal(err)
				}
				return
			}
			err := r.AdvanceCode(t.Context())
			if (err != nil) != (gate == "unknown") {
				t.Fatal(err)
			}
			if err := save(); err != nil {
				t.Fatal(err)
			}
			if err := r.AdvanceCode(t.Context()); err != nil {
				t.Fatal(err)
			}
			e := r.Snapshot()
			if len(e.Acceptances) != 1 || len(e.CodeTransitions) != 1 || len(e.FinishReceipts) != 1 || a.writes.Load() != 1 || v.writes.Load() != 0 || c.writes.Load() != 0 || !e.LocalSettled || e.ValidateFormat() != nil || e.validateCodePolicyFormat(r.definition) != nil {
				t.Fatal(e.View())
			}
			id := string(e.CodeTransitions[0].Request.RequestID)
			f := e.FinishReceipts[id]
			if gate == "planned" && id != "saved-request" || f.By != "" || f.Basis.Actor != "service" || f.AcceptanceID != "ready" || !f.NativeStarted || f.Done == (gate == "unknown") {
				t.Fatal(id, f)
			}
			want := "verify_delivery"
			switch gate {
			case "unknown":
				if r.activeFinish.Load() != nil {
					t.Fatal("lost native response still marked in flight")
				}
				want = "reconcile"
			case codeapi.NativeChecksPending:
				want = "await_native_checks"
			}
			if n := e.CodeReviewNext(r.definition, time.Now()); n == nil || n.Action != want {
				t.Fatal(n)
			}
			if gate == "open" {
				report.Decision = "accepted"
				if err := r.AcceptReport(t.Context(), "accepted", codeReviewer(h), e.Revision, report, nil); err != nil {
					t.Fatal(err)
				}
				if err := r.AdvanceCode(t.Context()); err != nil || v.writes.Load() != 0 || r.Snapshot().CodeReviewNext(r.definition, time.Now()).Action != "merge" {
					t.Fatal(err)
				}
			}
		})
	}
}

func TestReviewedFinalHandoffEvidence(t *testing.T) {
	h, a, v := codeAcceptanceFixture(t)
	r := h.r
	r.mu.Lock()
	r.definition.Version, r.record.Version = CodeDefinitionVersion, reviewedExecutionVersion
	r.definition.CodePolicy.Authorization.MergeFinal = false
	r.host.CheckTechnical = func() error { return nil }
	r.mu.Unlock()
	if r.definition.Integration != r.assignment.Task {
		t.Fatal("expected final assignment")
	}
	report := codeAcceptance(h, "ready_for_review")
	target := report.Checks[0]
	target.TargetInput = true
	target.Description = "check target-dependent input"
	report.Checks = append(report.Checks, target)
	if err := r.Accept(t.Context(), "ready", codeReviewer(h), r.Snapshot().Revision, report); err != nil {
		t.Fatal(err)
	}
	if r.ReviewedServiceNext(r.Snapshot()) == nil {
		t.Fatal("missing wake")
	}
	if err := r.AdvanceCode(t.Context()); err != nil {
		t.Fatal(err)
	}
	e := r.Snapshot()
	if r.ReviewedServiceNext(e) != nil || !e.reviewHandedOff() || e.FinalAuthorization != nil || a.writes.Load() != 1 {
		t.Fatal(e.View())
	}
	check := func(reason string, reuse, recheck []int) {
		t.Helper()
		ev := r.Snapshot().View().HandoffEvidence
		if ev == nil || ev.AcceptanceID != "ready" || ev.Reason != reason || !slices.Equal(ev.ReusableChecks, reuse) || !slices.Equal(ev.Recheck, recheck) {
			t.Fatal(ev)
		}
	}
	check("", []int{0, 1}, nil)
	v.mu.Lock()
	v.current.Target.Version.ID = "advanced"
	v.mu.Unlock()
	if err := r.AdvanceCode(t.Context()); err != nil {
		t.Fatal(err)
	}
	check("target_input_changed", []int{0}, []int{1})
	report.Decision = "accepted"
	if err := r.Accept(t.Context(), "stale", codeReviewer(h), r.Snapshot().Revision, report); err == nil {
		t.Fatal("accepted old target input")
	}
	v.mu.Lock()
	v.current.Token = "replacement"
	v.mu.Unlock()
	if err := r.AdvanceCode(t.Context()); err != nil {
		t.Fatal(err)
	}
	check("candidate_changed", nil, []int{0, 1})
}

func TestReviewedCompletionRefresh(t *testing.T) {
	h, _ := reviewedSnapshots(t)
	r := h.r
	c := r.facts.(*completionFacts).a
	r.mu.Lock()
	r.definition.Version, r.record.Version = CodeDefinitionVersion, reviewedExecutionVersion
	r.host.CheckRecovery = func(context.Context) error {
		if c.completed.Load() {
			return context.DeadlineExceeded
		}
		return nil
	}
	r.mu.Unlock()
	if err := r.AdvanceCode(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	e := r.Snapshot()
	if e.CodeCompletion == nil || e.CodeCompletion.State != "applied" || e.FinishReceipts[e.FinishID].FailureStage != "result_verification" || e.BusinessCompleted() {
		t.Fatal(e.View())
	}
	r.RefreshObservation(t.Context(), taskapi.Observation{}, taskapi.ErrUnavailable)
	if n := r.ReviewedServiceNext(r.Snapshot()); n == nil || n.OperationID != e.FinishID {
		t.Fatalf("lost original finish: %+v", n)
	}
	r.host.CheckRecovery = nil
	if err := r.AdvanceCode(t.Context()); err != nil {
		t.Fatal(err)
	}
	after := r.Snapshot()
	if !after.BusinessCompleted() || !after.FinishReceipts[e.FinishID].Done || c.writes.Load() != 1 || c.reads.Load() == 0 || after.ScopeFailure != nil {
		t.Fatal(after.View())
	}
}
