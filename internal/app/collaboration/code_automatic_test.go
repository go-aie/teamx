package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// Real Git publication, independent merger clone and ancestry, with isolated
// source/Review fixtures. This is component evidence, not Hub/model acceptance.
func automaticFixture(t *testing.T) (*preparationHarness, *codeReviewAuthority, *mergeReviews, *completionAuthority, DeliveryReferences) {
	t.Helper()
	h, source, _ := reviewFixture(t)
	h.r.mu.Lock()
	h.r.record.Version = 2
	h.r.definition.CodePolicy.SubtaskMergeMode = SubtaskMergeAuto
	final := h.r.definition.Root
	final.NativeID = "final"
	h.r.definition.Integration = final
	h.r.definition.Tasks = append(h.r.definition.Tasks, final)
	h.f.d = h.r.definition
	a := &codeReviewAuthority{preparationAuthority: h.a}
	independent := &independentReviews{reviewService: source}
	independent.allowed.Store(true)
	h.r.host.Code.Authority = a
	h.r.host.Code.Reviews = independent
	h.r.host.TechnicalReady = func(context.Context, Execution, TechnicalRequest) (uint64, error) { return 23, nil }
	h.r.mu.Unlock()
	in := reviewPublish(t, h, "one")
	if err := h.r.Review(t.Context(), "review-one", h.r.Worker(), h.r.Snapshot().Revision, in); err != nil {
		t.Fatal(err)
	}
	clone := filepath.Join(t.TempDir(), "merger")
	if b, err := exec.Command("git", "clone", h.g.git("remote", "get-url", "origin"), clone).CombinedOutput(); err != nil {
		t.Fatal(string(b), err)
	}
	g := &preparationGit{t: t, ref: h.g.ref, dir: clone}
	g.git("config", "user.name", "Merger")
	g.git("config", "user.email", "merger@example.test")
	v := &mergeReviews{independentReviews: independent, git: g, saved: map[string]codeapi.MergeResult{}}
	c := &completionAuthority{Authority: a, h: h}
	h.r.mu.Lock()
	h.r.host.Code.Authority = c
	h.r.host.Code.Reviews = v
	h.r.host.Code.Repository = &mergeRepository{Repository: h.r.host.Code.Repository, git: g}
	h.r.host.Code.Merges = &MergeCoordinator{}
	h.r.host.Code.MergeCommit = true
	h.r.host.Code.Closure = codeapi.ClosureGates{TargetProtection: true, SafeTaskCompletion: true}
	h.r.facts = &completionFacts{h.f, c}
	h.r.mu.Unlock()
	d := deliveryReferences(h, "review-one")
	d.Unverified = nil
	d.AuthorChecks = []taskapi.AuthorCheck{{Commit: d.Commit, Description: "checked actual one.txt contents", Result: "passed", Required: true, Evidence: []string{"author checked one.txt=one on published commit"}}}
	return h, a, v, c, d
}

func deliverAutomatic(t *testing.T, h *preparationHarness, d DeliveryReferences) {
	t.Helper()
	if err := h.r.DeliverReferences(t.Context(), "delivery-one", h.r.Worker().AgentID, 0, "", d); err != nil {
		t.Fatal(err)
	}
}

func automaticProgress(t *testing.T, h *preparationHarness) TaskProgress {
	t.Helper()
	e := h.r.Snapshot()
	scope, err := h.r.facts.ReadScope(t.Context(), taskapi.Scope{})
	if err != nil {
		t.Fatal(err)
	}
	in := ProgressInput{Now: time.Now(), Definition: h.r.definition, Scope: scope, ReadyAt: scope.ObservedAt, Assignments: []Assignment{e.Assignment}, Executions: []Execution{e}}
	for _, p := range ProjectProgress(in).Tasks {
		if p.Task == e.Assignment.Task {
			return p
		}
	}
	t.Fatal("task missing")
	return TaskProgress{}
}

func TestCodeAutomaticFullClosureAndDependencyBasis(t *testing.T) {
	h, a, v, c, d := automaticFixture(t)
	deliverAutomatic(t, h, d)
	observeServiceFinish(t, h.r)
	if err := h.r.MergeAutomatic(t.Context(), "too-early"); err == nil || v.writes.Load() != 0 {
		t.Fatal("merge before handoff", err)
	}
	if p := automaticProgress(t, h); p.Next.Owner != "service" || p.Next.Action != "automatic_submit" {
		t.Fatal(p)
	}
	if err := h.r.SubmitAutomatic(t.Context(), "policy-submit"); err != nil {
		t.Fatal(err)
	}
	e := h.r.Snapshot()
	if !e.LocalSettled || !e.reviewHandedOff() || h.r.Admitted() || e.CodeTransitions[0].Basis.Kind != "automatic" || e.FinishReceipts["policy-submit"].By != "" {
		t.Fatal(e.View())
	}
	if p := automaticProgress(t, h); p.Next.Owner != "service" || p.Next.Action != "automatic_merge" {
		t.Fatal(p)
	}
	if err := h.r.MergeAutomatic(t.Context(), "policy-merge"); err != nil {
		t.Fatal(err)
	}
	if p := automaticProgress(t, h); p.Next.Owner != "service" || p.Next.Action != "automatic_finish" {
		t.Fatal(p)
	}
	h.r.host.Code.Authority = &stagedAuthority{Authority: h.r.host.Code.Authority}
	if err := h.r.FinishAutomatic(t.Context(), "policy-complete"); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"acknowledged", "applied"} {
		e = h.r.Snapshot()
		h.r.RefreshObservation(t.Context(), taskapi.Observation{}, taskapi.ErrUnavailable)
		if next := automaticProgress(t, h).Next; next.Action != "automatic_finish" || next.OperationID != "policy-complete" {
			t.Fatal(state, next)
		}
		if e.CodeCompletion.State != state || e.CanArchive() || e.BusinessCompleted() || h.r.CodeStepBudget(e).Limit != codeLongLimit {
			t.Fatal(e.completionView())
		}
		if err := h.r.AdvanceCode(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	e = h.r.Snapshot()
	if !e.BusinessCompleted() || !e.CanArchive() || e.AcceptedBy != "" || len(e.Acceptances) != 0 || e.View().DeliveryAccepted || e.View().CurrentAcceptanceID != "" || !e.completedCodeBasis(h.r.definition) || e.ValidateFormat() != nil {
		t.Fatal(e.View(), e.ValidateFormat())
	}
	if p := automaticProgress(t, h); p.Stage != "completed" || p.Delivery.Acceptance != "automatic_completed" || p.Delivery.TestEvidence != "author_reported" || p.Code.MergeMode != SubtaskMergeAuto {
		t.Fatal(p)
	}
	checkCompletionRefresh(t, h.r)
	for range 2 {
		if err := h.r.SubmitAutomatic(t.Context(), "policy-submit"); err != nil {
			t.Fatal(err)
		}
		if err := h.r.MergeAutomatic(t.Context(), "policy-merge"); err != nil {
			t.Fatal(err)
		}
		if err := h.r.FinishAutomatic(t.Context(), "policy-complete"); err != nil {
			t.Fatal(err)
		}
	}
	if a.writes.Load() != 1 || v.writes.Load() != 1 || c.writes.Load() != 1 || h.started.Load() != 1 || h.a.acquired.Load() != 1 {
		t.Fatal("replayed write or model", a.writes.Load(), v.writes.Load(), c.writes.Load())
	}
	scope, _ := h.r.facts.ReadScope(t.Context(), taskapi.Scope{})
	child := taskapi.Task{Relations: []taskapi.Relation{{Kind: "blocked_by", Target: &e.Assignment.Task, State: taskapi.Completed}}}
	deps, err := CompletedCodeDependencies(h.r.definition, child, scope, []Execution{e})
	if err != nil || len(deps) != 1 || deps[0].Result != *e.appliedMerge().Receipt.Result {
		t.Fatal(deps, err)
	}
	for _, kind := range []string{"report", "epoch", "delivery", "result", "merge", "source", "settlement", "finish", "proof", "mode", "final"} {
		t.Run(kind, func(t *testing.T) {
			bad, def := cloneExecution(e), h.r.definition
			policy := *def.CodePolicy
			def.CodePolicy = &policy
			switch kind {
			case "report":
				bad.Delivery.AuthorChecks[0].Result = "failed"
			case "epoch":
				bad.AcceptanceEpoch++
			case "delivery":
				bad.DeliveryID = "replacement"
			case "result":
				bad.CodeMerges[0].Receipt.Result.ID = h.g.base
			case "merge":
				bad.CodeMerges[0].Request.RequestID = "other"
			case "source":
				bad.CodeCompletion.Receipt.Fact.State = taskapi.Open
			case "settlement":
				bad.LocalSettled = false
			case "finish":
				f := bad.FinishReceipts["policy-complete"]
				f.Done = false
				bad.FinishReceipts["policy-complete"] = f
			case "proof":
				f := bad.FinishReceipts["policy-complete"]
				f.ResultVerified = false
				bad.FinishReceipts["policy-complete"] = f
			case "mode":
				def.CodePolicy.SubtaskMergeMode = SubtaskMergeLeadReview
			case "final":
				def.Integration = bad.Assignment.Task
			}
			if _, err := CompletedCodeDependencies(def, child, scope, []Execution{bad}); err == nil {
				t.Fatal("invalid automatic completion unlocked dependency")
			}
		})
	}
	raw, _ := json.Marshal(e.View())
	for _, secret := range []string{"private-original-owner", h.g.dir, h.r.host.Code.BindingID} {
		if strings.Contains(string(raw), secret) {
			t.Fatal("private receipt leaked")
		}
	}
}

func mergedAutomaticFixture(t *testing.T) (*preparationHarness, *mergeReviews, *completionAuthority) {
	t.Helper()
	h, _, v, c, d := automaticFixture(t)
	r := h.r
	deliverAutomatic(t, h, d)
	if err := r.SubmitAutomatic(t.Context(), "submit"); err != nil {
		t.Fatal(err)
	}
	if err := r.MergeAutomatic(t.Context(), "merge"); err != nil {
		t.Fatal(err)
	}
	return h, v, c
}

func TestCodeAutomaticBlockedCompletionRecovery(t *testing.T) {
	h, v, c := mergedAutomaticFixture(t)
	r := h.r
	r.host.CheckRecovery = func(context.Context) error {
		if c.completed.Load() {
			return context.DeadlineExceeded
		}
		return nil
	}
	if err := r.AdvanceCode(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	// Reproduce the persisted pre-fix record without a scope resume phase.
	r.mu.Lock()
	id := r.record.FinishID
	r.record.Phase, r.record.Error = "blocked", "task_facts_require_reconciliation"
	r.record.ScopeFailure = &ScopeFailure{Failure: *codeFailure("scope_read", taskapi.ErrUnavailable), ObservedAt: time.Now().UTC(), ControlRevision: r.record.ControlRevision}
	err := r.save()
	r.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	automaticRestart(t, h)
	r = h.r
	if err := r.Recover(t.Context()); !errors.Is(err, context.DeadlineExceeded) || r.Snapshot().BusinessCompleted() {
		t.Fatal("failed recovery must not complete", err)
	}
	r.host.CheckRecovery = nil
	if err := r.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	e := r.Snapshot()
	if e.ScopeFailure != nil || !e.Paused || !e.BusinessCompleted() || !e.FinishReceipts[id].Done || c.reads.Load() == 0 || c.writes.Load() != 1 || v.writes.Load() != 1 {
		t.Fatal(e.Phase, e.Error, c.reads.Load())
	}
}

func TestCodeAutomaticReopenDuringSettlement(t *testing.T) {
	h, v, c := mergedAutomaticFixture(t)
	r := h.r
	r.host.CloseWork = func(ctx context.Context, _ bool) error {
		// The original result was valid, but the source reopened before
		// the local join returned. A late success cannot clear that fact.
		c.reopened.Store(true)
		scope, err := r.facts.ReadScope(ctx, taskapi.Scope{})
		r.RefreshObservation(ctx, scope, err)
		return nil
	}
	if err := r.AdvanceCode(t.Context()); err != nil {
		t.Fatal(err)
	}
	e := r.Snapshot()
	if e.Phase != "blocked" || !e.LocalSettled || e.CanArchive() || e.FinishReceipts[e.FinishID].Done || e.ScopeFailure == nil || e.ScopeFailure.Failure.Stage != "scope_validation" {
		t.Fatal(e.Phase, e.Error, e.ScopeFailure)
	}
	if err := r.AdvanceCode(t.Context()); err != nil || c.reads.Load() != 0 || c.writes.Load() != 1 || v.writes.Load() != 1 {
		t.Fatal(err, c.reads.Load())
	}
}

func TestCodeAutomaticCleanupRecovery(t *testing.T) {
	h, v, c := mergedAutomaticFixture(t)
	r := h.r
	attempts := 0
	r.host.CloseWork = func(context.Context, bool) error {
		attempts++
		return taskapi.ErrUnavailable
	}
	for i := 1; i <= 3; i++ {
		if err := r.AdvanceCode(t.Context()); !errors.Is(err, taskapi.ErrUnavailable) {
			t.Fatal(i, err)
		}
		if e := r.Snapshot(); e.CanArchive() || e.LocalSettled || e.BusinessCompleted() {
			t.Fatal("cleanup still pending")
		}
	}
	p := automaticProgress(t, h)
	if p.Next.Action != "reconcile" || !hasProgressReason(p, "local_cleanup_failed") || hasProgressReason(p, "execution_authority_unavailable") {
		t.Fatal(p.Next, p.Reasons)
	}
	if err := r.AdvanceCode(t.Context()); err != nil || attempts != 3 {
		t.Fatal(err, attempts)
	}
	r.host.CloseWork = nil
	if err := r.Control(t.Context(), "verify-cleanup", "reconcile", r.Snapshot().ControlRevision); err != nil {
		t.Fatal(err)
	}
	if e := r.Snapshot(); !e.CanArchive() || !e.FinishReceipts[p.Next.OperationID].Done || v.writes.Load() != 1 || c.writes.Load() != 1 {
		t.Fatal(e.Phase)
	}
}

func TestCodeAutomaticCompletionReadLimit(t *testing.T) {
	h, v, c := mergedAutomaticFixture(t)
	r := h.r
	r.host.CheckRecovery = func(context.Context) error {
		if c.completed.Load() {
			return taskapi.ErrUnavailable
		}
		return nil
	}
	var finishID string
	for i := 1; i <= 3; i++ {
		if err := r.AdvanceCode(t.Context()); !errors.Is(err, taskapi.ErrUnavailable) {
			t.Fatal(i, err)
		}
		if i == 1 {
			finishID = r.Snapshot().FinishID
			r.RefreshObservation(t.Context(), taskapi.Observation{}, taskapi.ErrUnavailable)
		}
		if e := r.Snapshot(); finishID == "" || e.FinishID != finishID || e.FinishReceipts[finishID].Done {
			t.Fatal("lost unfinished operation", i)
		}
		p := automaticProgress(t, h)
		if i < 3 && p.Next.Action != "automatic_finish" {
			t.Fatal(i, p.Next)
		}
		if i == 3 && (p.Next.Action != "reconcile" || !hasProgressReason(p, "post_merge_verification_failed") || hasProgressReason(p, "execution_authority_unavailable")) {
			t.Fatal(p.Next, p.Reasons)
		}
	}
	if err := r.AdvanceCode(t.Context()); err != nil || c.writes.Load() != 1 || v.writes.Load() != 1 || c.reads.Load() != 2 || r.Snapshot().BusinessCompleted() {
		t.Fatal(err, c.reads.Load())
	}
}

func TestCodeAutomaticAuthorReportAdmission(t *testing.T) {
	// Report permutations belong to validateAuthorChecks. Keep one real
	// delivery proving rejection has no write and formal supplementation
	// resumes the original worker without inventing an Acceptance.
	h, a, _, _, d := automaticFixture(t)
	d.AuthorChecks[0].Result = "failed"
	deliverAutomatic(t, h, d)
	err := h.r.Accept(t.Context(), "ready", codeReviewer(h), h.r.Snapshot().Revision, codeAcceptance(h, "ready_for_review"))
	var diag *Diagnostic
	if !errors.As(err, &diag) || diag.Field != "delivery.author_checks[0].result" || diag.Outcome != "not_applied" {
		t.Fatal("failed author check", err)
	}
	if err := h.r.SubmitAutomatic(t.Context(), "policy-submit"); err == nil || a.writes.Load() != 0 || len(h.r.Snapshot().Acceptances) != 0 {
		t.Fatal("invalid report admitted", err)
	}
	if err := h.r.RequestChanges(t.Context(), "supplement", codeReviewer(h), h.r.Snapshot().Revision, TechnicalInput{DeliveryID: "delivery-one", AutomaticDeliveryID: "delivery-one", Kind: "verification", Summary: "Run required author checks and deliver their results"}); err != nil {
		t.Fatal(err)
	}
	if h.started.Load() != 2 || !h.r.Admitted() {
		t.Fatal("formal supplemental verification did not resume original worker")
	}
}

func TestCodeAutomaticUnverifiedSupplement(t *testing.T) {
	h, a, _, _, d := automaticFixture(t)
	d.Unverified = []string{"Cross-file check deferred to integration"}
	deliverAutomatic(t, h, d)
	lead := codeReviewer(h)
	before := h.r.Snapshot()
	report := codeAcceptance(h, "ready_for_review")
	report.Resolutions = []AcceptanceResolution{{Original: d.Unverified[0], Outcome: "out_of_scope", Reason: "Integration owns this check", Evidence: []string{"Task only requires one.txt"}}}
	for _, decision := range []string{"ready_for_review", "accepted"} {
		report.Decision = decision
		err := h.r.AcceptReport(t.Context(), decision, lead, before.Revision, report, nil)
		var diag *Diagnostic
		if !errors.As(err, &diag) || diag.Reason != "author_checks_incomplete" || diag.Outcome != "not_applied" || diag.OperationID != decision || diag.Field != "delivery.unverified" || !strings.Contains(diag.Hint, "automatic_delivery_id") {
			t.Fatal(decision, err)
		}
	}
	if e := h.r.Snapshot(); e.Revision != before.Revision || len(e.Acceptances) != 0 || a.writes.Load() != 0 {
		t.Fatal("rejected verdict changed the delivery", e.View())
	}

	blocker := codeAcceptance(h, "needs_verification")
	if err := h.r.Accept(t.Context(), "blocker", lead, before.Revision, blocker); err != nil {
		t.Fatal(err)
	}
	input := TechnicalInput{DeliveryID: before.DeliveryID, AutomaticDeliveryID: before.DeliveryID, Kind: "verification", Summary: "Keep the integration reminder in notes"}
	if err := h.r.RequestChanges(t.Context(), "supplement", lead, h.r.Snapshot().Revision, input); err != nil {
		t.Fatal(err)
	}
	d.Notes, d.Unverified = d.Unverified, nil
	if err := h.r.DeliverReferences(t.Context(), "supplemented", h.r.Worker().AgentID, h.r.Snapshot().Revision, before.DeliveryID, d); err != nil {
		t.Fatal(err)
	}
	if err := h.r.Accept(t.Context(), "blocker", lead, before.Revision, blocker); err != nil {
		t.Fatal("original receipt", err)
	}
	if e := h.r.Snapshot(); e.Delivery.Commit != before.Delivery.Commit || len(e.DeliveryVersions) != 2 || len(e.DeliveryVersions[0].Delivery.Unverified) != 1 || len(e.Acceptances) != 1 || e.currentAcceptance() != nil {
		t.Fatal(e.View())
	}
	if err := h.r.SubmitAutomatic(t.Context(), "handoff"); err != nil {
		t.Fatal(err)
	}
}

func TestCodeAutomaticCannotReplaceStrictOrFinalChecks(t *testing.T) {
	// These refusals must not write. Restore the same candidate between cases;
	// Stop owns resource settlement and therefore keeps its own fixture.
	h, a, v, _, d := automaticFixture(t)
	deliverAutomatic(t, h, d)
	before, definition := h.r.Snapshot(), h.r.definition
	policy := *definition.CodePolicy
	for _, kind := range []string{"strict", "v1-policy", "final", "missing-rework-basis", "strict-rework-reference", "final-rework-reference", "worker-finish", "empty-acceptance", "worker-merge", "paused", "stopped"} {
		t.Run(kind, func(t *testing.T) {
			h, a, v := h, a, v
			if kind == "stopped" {
				var d DeliveryReferences
				h, a, v, _, d = automaticFixture(t)
				deliverAutomatic(t, h, d)
			} else {
				t.Cleanup(func() {
					h.r.mu.Lock()
					p := policy
					h.r.definition = definition
					h.r.definition.CodePolicy = &p
					h.r.record = cloneExecution(before)
					h.r.publishAdmission()
					h.r.mu.Unlock()
				})
			}
			var err error
			switch kind {
			case "strict":
				h.r.definition.CodePolicy.SubtaskMergeMode = SubtaskMergeLeadReview
				err = h.r.SubmitAutomatic(t.Context(), "blocked")
			case "v1-policy":
				h.r.definition.CodePolicy.Version = 1
				h.r.definition.CodePolicy.SubtaskMergeMode = ""
				err = h.r.SubmitAutomatic(t.Context(), "blocked")
			case "final":
				h.r.definition.Integration = h.r.assignment.Task
				err = h.r.SubmitAutomatic(t.Context(), "blocked")
			case "missing-rework-basis":
				h.r.definition.CodePolicy.SubtaskMergeMode = SubtaskMergeLeadReview
				err = h.r.RequestChanges(t.Context(), "blocked", codeReviewer(h), h.r.Snapshot().Revision, TechnicalInput{DeliveryID: "delivery-one", Kind: "rework", Summary: "Actual failed check"})
				var diagnostic *Diagnostic
				if !errors.As(err, &diagnostic) || diagnostic.Reason != "technical_basis_required" || diagnostic.Outcome != "not_applied" || len(h.r.Snapshot().TechnicalRequests) != 0 {
					t.Fatal("missing review evidence must not create a rework intent", err)
				}
			case "strict-rework-reference", "final-rework-reference":
				if kind == "strict-rework-reference" {
					h.r.definition.CodePolicy.SubtaskMergeMode = SubtaskMergeLeadReview
				} else {
					h.r.definition.Integration = h.r.assignment.Task
				}
				err = h.r.RequestChanges(t.Context(), "blocked", codeReviewer(h), h.r.Snapshot().Revision, TechnicalInput{DeliveryID: "delivery-one", AutomaticDeliveryID: "delivery-one", Kind: "rework", Summary: "Actual failed check"})
				var diagnostic *Diagnostic
				if !errors.As(err, &diagnostic) || diagnostic.Reason != "automatic_delivery_not_allowed" || diagnostic.Outcome != "not_applied" || len(h.r.Snapshot().TechnicalRequests) != 0 {
					t.Fatal("strict rework must explain its required saved conclusion without creating an intent", err)
				}
			case "worker-finish":
				err = h.r.Finish(t.Context(), "blocked", "agent:"+h.r.Worker().AgentID+"/"+h.r.Worker().MembershipID, taskapi.Submit, "delivery-one", "")
			case "empty-acceptance":
				err = h.r.Finish(t.Context(), "blocked", codeReviewer(h), taskapi.Submit, "delivery-one", "")
			case "worker-merge":
				err = h.r.Merge(t.Context(), "blocked", "agent:"+h.r.Worker().AgentID+"/"+h.r.Worker().MembershipID, h.r.Snapshot().Revision, MergeInput{DeliveryID: "delivery-one"})
			case "paused":
				if err = h.r.Control(t.Context(), "pause", "pause", 0); err != nil {
					t.Fatal(err)
				}
				err = h.r.SubmitAutomatic(t.Context(), "blocked")
			case "stopped":
				if err = h.r.Stop(t.Context()); err != nil {
					t.Fatal(err)
				}
				err = h.r.SubmitAutomatic(t.Context(), "blocked")
			}
			if err == nil || a.writes.Load() != 0 || v.writes.Load() != 0 {
				t.Fatal("automatic bypass", err)
			}
		})
	}
}

func automaticRestart(t *testing.T, h *preparationHarness) {
	t.Helper()
	raw, err := os.ReadFile(h.journal)
	var saved Execution
	if err != nil || json.Unmarshal(raw, &saved) != nil {
		t.Fatal(err)
	}
	old := h.r
	crashMergeRunner(old)
	h.r, err = newRunner(old.definition, saved, old.facts, nil, nil, old.host)
	if err != nil {
		t.Fatal(err)
	}
}

func TestCodeAutomaticOriginalIntentRecovery(t *testing.T) {
	for _, stage := range []string{"handoff", "merge", "completion"} {
		t.Run(stage, func(t *testing.T) {
			h, a, v, c, d := automaticFixture(t)
			deliverAutomatic(t, h, d)
			if stage == "handoff" {
				a.lose = taskapi.EnterReview
			}
			err := h.r.SubmitAutomatic(t.Context(), "policy-submit")
			if stage == "handoff" {
				if !errors.Is(err, codeapi.ErrOutcomeUnknown) {
					t.Fatal(err)
				}
				automaticRestart(t, h)
				if err = h.r.Recover(t.Context()); err != nil {
					t.Fatal(err)
				}
				if !h.r.Snapshot().Paused {
					t.Fatal("recovery lifted original pause")
				}
				if err = h.r.Control(t.Context(), "continue-after-"+stage, "continue", 0); err != nil {
					t.Fatal(err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if stage == "merge" {
				v.lost = true
			}
			err = h.r.MergeAutomatic(t.Context(), "policy-merge")
			if stage == "merge" {
				if !errors.Is(err, codeapi.ErrOutcomeUnknown) {
					t.Fatal(err)
				}
				if err = h.r.MergeAutomatic(t.Context(), "policy-merge"); !errors.Is(err, codeapi.ErrOutcomeUnknown) {
					t.Fatal(err)
				}
				automaticRestart(t, h)
				if err = h.r.Recover(t.Context()); err != nil {
					t.Fatal(err)
				}
				if !h.r.Snapshot().Paused {
					t.Fatal("recovery lifted original pause")
				}
				if err = h.r.Control(t.Context(), "continue-after-"+stage, "continue", 0); err != nil {
					t.Fatal(err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if stage == "completion" {
				c.lose = true
			}
			err = h.r.FinishAutomatic(t.Context(), "policy-complete")
			if stage == "completion" {
				if !errors.Is(err, codeapi.ErrOutcomeUnknown) {
					t.Fatal(err)
				}
				automaticRestart(t, h)
				if err = h.r.Recover(t.Context()); err != nil {
					t.Fatal(err)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if !h.r.Snapshot().BusinessCompleted() {
				if err = h.r.FinishAutomatic(t.Context(), "policy-complete"); err != nil {
					t.Fatal(err)
				}
			}
			if !h.r.Snapshot().completedCodeBasis(h.r.definition) || a.writes.Load() != 1 || v.writes.Load() != 1 || c.writes.Load() != 1 || h.started.Load() != 1 || h.a.acquired.Load() != 1 {
				t.Fatal("recovery duplicated action or lost completion")
			}
		})
	}
}

func TestCodeAutomaticFormatAndOriginalDelivery(t *testing.T) {
	h, _, _, _, input := automaticFixture(t)
	deliverAutomatic(t, h, input)
	e := h.r.Snapshot()
	full := *e.Delivery
	if err := h.r.DeliverRevision(t.Context(), "delivery-one", h.r.Worker().AgentID, 0, "", full); err != nil {
		t.Fatal("short/full delivery retry differs", err)
	}
	changed := input
	changed.AuthorChecks = append([]taskapi.AuthorCheck(nil), input.AuthorChecks...)
	changed.AuthorChecks[0].Description = "changed report"
	if err := h.r.DeliverReferences(t.Context(), "delivery-one", h.r.Worker().AgentID, 0, "", changed); !errors.Is(err, taskapi.ErrConflict) {
		t.Fatal("same delivery ID changed author report", err)
	}
	if err := h.r.SubmitAutomatic(t.Context(), "policy-submit"); err != nil {
		t.Fatal(err)
	}
	e = h.r.Snapshot()
	for _, kind := range []string{"old-outer", "unknown-outer", "unknown-kind", "fake-verifier", "acceptance", "digest", "transition"} {
		t.Run(kind, func(t *testing.T) {
			bad := cloneExecution(e)
			f := bad.FinishReceipts["policy-submit"]
			switch kind {
			case "old-outer":
				bad.Version = 1
			case "unknown-outer":
				bad.Version = 99
			case "unknown-kind":
				f.Basis.Kind = "other"
			case "fake-verifier":
				f.By = codeReviewer(h)
			case "acceptance":
				f.AcceptanceID = "fake-acceptance"
			case "digest":
				f.Basis.DeliveryDigest = "wrong"
			case "transition":
				bad.CodeTransitions[0].Basis.Epoch++
			}
			bad.FinishReceipts["policy-submit"] = f
			if err := bad.ValidateFormat(); err == nil {
				t.Fatal("invalid persisted format admitted")
			}
		})
	}
	for _, kind := range []string{"strict", "final"} {
		d := h.r.definition
		policy := *d.CodePolicy
		d.CodePolicy = &policy
		if kind == "strict" {
			policy.SubtaskMergeMode = SubtaskMergeLeadReview
		} else {
			d.Integration = e.Assignment.Task
		}
		if _, err := newRunner(d, e, h.r.facts, nil, nil, h.r.host); err == nil {
			t.Fatal("restored automatic basis under strict/final policy")
		}
	}
	if h.r.definition.CodePolicy.Preflight(h.r.host.Code.Capabilities()).Check() == nil {
		t.Fatal("public auto launch opened before M4")
	}
	// Formal rework retains the same Review and history, and invalidates all old
	// basis references even when supplemental checks reuse the author commit.
	if err := h.r.RequestChanges(t.Context(), "supplement", codeReviewer(h), h.r.Snapshot().Revision, TechnicalInput{DeliveryID: "delivery-one", AutomaticDeliveryID: "delivery-one", Kind: "verification", Summary: "Run additional author checks"}); err != nil {
		t.Fatal(err)
	}
	before := h.r.Snapshot()
	if err := before.requireCodeBasis(h.r.definition, e.FinishReceipts["policy-submit"].Basis, "", taskapi.Submit, ""); err == nil {
		t.Fatal("old handoff basis survived rework")
	}
	if err := h.r.DeliverReferences(t.Context(), "delivery-two", h.r.Worker().AgentID, before.Revision, "delivery-one", changed); err != nil {
		t.Fatal(err)
	}
	if err := h.r.DeliverReferences(t.Context(), "delivery-one", h.r.Worker().AgentID, 0, "", input); err != nil {
		t.Fatal("historical delivery retry lost report", err)
	}
	current := h.r.Snapshot()
	if len(current.DeliveryVersions) != 2 || current.DeliveryID != "delivery-two" || current.DeliveryVersions[0].Delivery.AuthorChecks[0].Description != input.AuthorChecks[0].Description || current.Delivery.AuthorChecks[0].Description != changed.AuthorChecks[0].Description {
		t.Fatal("author report history changed")
	}
	if current.ValidateFormat() != nil {
		t.Fatal(current.ValidateFormat())
	}
	bad := cloneExecution(current)
	bad.TechnicalRequests[0].AcceptanceID = "fake-acceptance"
	if bad.ValidateFormat() == nil {
		t.Fatal("restored mutually conflicting automatic rework references")
	}
}

func TestCodeAutomaticSharedStrictV2Receipts(t *testing.T) {
	h, _, v, c, d := automaticFixture(t)
	h.r.definition.CodePolicy.SubtaskMergeMode = SubtaskMergeLeadReview
	deliverAutomatic(t, h, d)
	acceptCodeFixture(t, h, "ready", "ready_for_review")
	submitCodeFixture(t, h, "handoff", "ready")
	acceptCodeFixture(t, h, "accepted", "accepted")
	if err := runMerge(t, h, MergeInput{DeliveryID: "delivery-one", AcceptanceID: "accepted"}); err != nil {
		t.Fatal(err)
	}
	if err := h.r.Finish(t.Context(), "bad-result", codeReviewer(h), taskapi.CloseCompleted, "delivery-one", "accepted"); err == nil || c.writes.Load() != 0 {
		t.Fatal("author conclusion replaced result checks", err)
	}
	acceptResult(t, h)
	if err := finishResult(h); err != nil {
		t.Fatal(err)
	}
	e := h.r.Snapshot()
	if !e.completedCodeBasis(h.r.definition) || !e.View().DeliveryAccepted || e.AcceptedBy != codeReviewer(h) || e.CodeMerges[0].Basis.Kind != "reviewed" || e.FinishReceipts["complete-one"].Basis.Kind != "reviewed" || e.ValidateFormat() != nil || v.writes.Load() != 1 || c.writes.Load() != 1 {
		t.Fatal(e.View(), e.ValidateFormat())
	}
	if p := automaticProgress(t, h); p.Stage != "completed" || p.Delivery.Acceptance != "accepted" || p.Code.MergeMode != SubtaskMergeLeadReview {
		t.Fatal(p)
	}
}

func TestCodeAutomaticMergeAndResultGates(t *testing.T) {
	// Static refusals share a handed-off candidate. Native writes and result
	// verification below retain independent Git targets and durable journals.
	t.Run("preflight", func(t *testing.T) {
		h, _, v, c, d := automaticFixture(t)
		deliverAutomatic(t, h, d)
		if err := h.r.SubmitAutomatic(t.Context(), "policy-submit"); err != nil {
			t.Fatal(err)
		}
		before := h.r.Snapshot()
		policy := *h.r.definition.CodePolicy
		v.reviewService.mu.Lock()
		candidate := v.current
		v.reviewService.mu.Unlock()
		for _, kind := range []string{"checks", "token", "target", "head", "settlement", "authorization", "authority", "pause"} {
			t.Run(kind, func(t *testing.T) {
				t.Cleanup(func() {
					h.r.mu.Lock()
					p := policy
					h.r.definition.CodePolicy = &p
					h.r.record = cloneExecution(before)
					h.r.publishAdmission()
					h.r.mu.Unlock()
					h.a.lost.Store(false)
					v.allowed.Store(true)
					v.reviewService.mu.Lock()
					v.current = candidate
					v.reviewService.mu.Unlock()
				})
				switch kind {
				case "checks":
					v.allowed.Store(false)
				case "token":
					v.reviewService.mu.Lock()
					v.current.Token = "changed"
					v.reviewService.mu.Unlock()
				case "target":
					v.reviewService.mu.Lock()
					v.current.Target.Branch.Name = "unauthorized"
					v.reviewService.mu.Unlock()
				case "head":
					v.reviewService.mu.Lock()
					v.current.Head.ID = h.g.base
					v.reviewService.mu.Unlock()
				case "settlement":
					h.r.mu.Lock()
					h.r.record.LocalSettled = false
					h.r.mu.Unlock()
				case "authorization":
					h.r.definition.CodePolicy.Authorization.MergeEpic = false
				case "authority":
					h.a.lost.Store(true)
				case "pause":
					if err := h.r.Control(t.Context(), "pause", "pause", 0); err != nil {
						t.Fatal(err)
					}
				}
				if err := h.r.MergeAutomatic(t.Context(), "policy-merge"); err == nil || v.writes.Load() != 0 || c.writes.Load() != 0 || len(h.r.Snapshot().CodeMerges) != 0 {
					t.Fatal("merge gate bypassed or intent saved", err)
				}
			})
		}
	})
	for _, kind := range []string{"target-advance", "containment", "queued", "unknown-completion"} {
		t.Run(kind, func(t *testing.T) {
			h, _, v, c, d := automaticFixture(t)
			deliverAutomatic(t, h, d)
			if err := h.r.SubmitAutomatic(t.Context(), "policy-submit"); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "target-advance":
				v.before = func() {
					v.git.git("switch", "--detach", "origin/epics/unique")
					if err := os.WriteFile(filepath.Join(v.git.dir, "extra.txt"), []byte("extra"), 0600); err != nil {
						t.Fatal(err)
					}
					v.git.git("add", "extra.txt")
					v.git.git("commit", "-m", "advance target")
					v.git.git("push", "origin", "HEAD:refs/heads/epics/unique")
				}
			case "queued":
				v.queued = true
			}
			err := h.r.MergeAutomatic(t.Context(), "policy-merge")
			if kind == "queued" {
				if err == nil || v.writes.Load() != 1 {
					t.Fatal("queued merge not retained", err)
				}
				if err = h.r.FinishAutomatic(t.Context(), "no-complete"); err == nil || c.writes.Load() != 0 {
					t.Fatal("queued merge completed", err)
				}
				if err = h.r.MergeAutomatic(t.Context(), "policy-merge"); err == nil || v.writes.Load() != 1 {
					t.Fatal("queued merge replay", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if kind == "containment" {
				h.r.host.Code.Repository.(*mergeRepository).badProof = true
				if err = h.r.FinishAutomatic(t.Context(), "policy-complete"); err == nil || c.writes.Load() != 0 || h.r.Snapshot().BusinessCompleted() {
					t.Fatal("bad result completed", err)
				}
				return
			}
			if kind == "unknown-completion" {
				c.lose, c.unknown = true, true
				if err = h.r.FinishAutomatic(t.Context(), "policy-complete"); !errors.Is(err, codeapi.ErrOutcomeUnknown) {
					t.Fatal(err)
				}
				automaticRestart(t, h)
				if err = h.r.Recover(t.Context()); err == nil || h.r.Snapshot().BusinessCompleted() || c.writes.Load() != 1 {
					t.Fatal("unknown completion inferred/replayed", err)
				}
				return
			}
			m := h.r.Snapshot().CodeMerges[0]
			if m.Receipt.TargetBefore == m.Request.Expected.Target.Version {
				t.Fatal("actual target input not recorded")
			}
			if err = h.r.FinishAutomatic(t.Context(), "policy-complete"); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestCodeAutomaticReferencesRejectedByLegacyWorkflow(t *testing.T) {
	r := deliveredRunner(t, &executionSource{}, ExecutionHost{})
	aid := saveExecutionAcceptance(t, r, "operator")
	before := r.Snapshot()
	if err := r.RequestChanges(t.Context(), "invalid-automatic-reference", "operator", before.Revision, TechnicalInput{DeliveryID: before.DeliveryID, AcceptanceID: aid, AutomaticDeliveryID: before.DeliveryID, Kind: "verification", Summary: "Supplement checks"}); !errors.Is(err, taskapi.ErrInvalid) {
		t.Fatal("legacy workflow accepted an automatic reference", err)
	}
	after := r.Snapshot()
	if after.Revision != before.Revision || len(after.TechnicalRequests) != 0 || after.TechnicalID != "" || after.currentAcceptance() == nil || after.currentAcceptance().ID != aid {
		t.Fatal("rejected automatic reference changed original legacy execution")
	}
}
