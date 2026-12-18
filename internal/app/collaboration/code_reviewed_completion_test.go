package collaboration

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

type stagedAuthority struct {
	taskapi.Authority
	readErr error
}

func (a *stagedAuthority) BeginCompletion(ctx context.Context, q taskapi.CompletionRequest) (taskapi.CompletionStart, error) {
	_, err := a.Authority.Complete(ctx, q)
	return taskapi.CompletionStart{Acknowledged: err == nil}, err
}

func (a *stagedAuthority) InspectCompletion(ctx context.Context, q taskapi.CompletionRequest) (taskapi.CompletionObservation, error) {
	if a.readErr != nil {
		return taskapi.CompletionObservation{}, a.readErr
	}
	return a.Authority.InspectCompletion(ctx, q)
}

func TestReviewedServiceCompletion(t *testing.T) {
	for _, scenario := range []string{"strict", "final", "target-changed", "strict-cleanup", "final-cleanup"} {
		t.Run(scenario, func(t *testing.T) {
			final := scenario == "final" || scenario == "final-cleanup"
			cleanup := scenario == "strict-cleanup" || scenario == "final-cleanup"
			var h *preparationHarness
			var v *mergeReviews
			var c *completionAuthority
			if final {
				h, v = finalReviewFixture(t)
				c = &completionAuthority{Authority: h.r.host.Code.Authority, h: h}
				h.r.host.Code.Authority = c
				h.r.host.Code.Closure.SafeTaskCompletion = true
				h.r.facts = &completionFacts{h.f, c}
				h.r.definition.CodePolicy.Authorization.MergeFinal = false
			} else {
				var input DeliveryReferences
				h, _, v, c, input = automaticFixture(t)
				h.r.definition.CodePolicy.SubtaskMergeMode = SubtaskMergeLeadReview
				deliverAutomatic(t, h, input)
			}
			r := h.r
			observeServiceFinish(t, r)
			r.mu.Lock()
			r.definition.Version, r.record.Version = CodeDefinitionVersion, reviewedExecutionVersion
			r.host.CheckTechnical = func() error { return nil }
			r.mu.Unlock()
			acceptCodeFixture(t, h, "ready", "ready_for_review")
			if err := r.AdvanceCode(t.Context()); err != nil {
				t.Fatal(err)
			}
			acceptCodeFixture(t, h, "author", "accepted")
			if err := r.AdvanceCode(t.Context()); err != nil || v.writes.Load() != 0 {
				t.Fatal("implicit merge", err)
			}
			in := MergeInput{DeliveryID: r.Snapshot().DeliveryID, AcceptanceID: "author"}
			if final {
				if err := runMerge(t, h, in); err == nil || v.writes.Load() != 0 {
					t.Fatal("missing final authorization")
				}
				if err := r.AuthorizeFinalMerge(t.Context(), "grant", r.definition.CodePolicy.Authorization.HumanID, r.Snapshot().Revision, r.definition.Source, 42); err != nil {
					t.Fatal(err)
				}
			}
			if err := runMerge(t, h, in); err != nil {
				t.Fatal(err)
			}
			if err := r.AdvanceCode(t.Context()); err != nil || c.writes.Load() != 0 || r.Snapshot().CodeCompletion != nil {
				t.Fatal("author verdict used for result", err)
			}
			report := resultAcceptance(t, h)
			revision := r.Snapshot().Revision
			save := func() error { return r.Accept(t.Context(), "result", codeReviewer(h), revision, report) }
			if err := save(); err != nil {
				t.Fatal(err)
			}
			e := r.Snapshot()
			if n := r.ReviewedServiceNext(e); n == nil || n.Action != "reviewed_finish" || e.CodeCompletion != nil || e.CanArchive() || c.writes.Load() != 0 {
				t.Fatal(n)
			}
			for name, change := range map[string]func(*Acceptance){
				"result":   func(a *Acceptance) { a.Subject.Version.ID = "other" },
				"merge":    func(a *Acceptance) { a.Subject.MergeRequestID = "other" },
				"checks":   func(a *Acceptance) { a.Checks = nil },
				"reviewer": func(a *Acceptance) { a.Verifier.MembershipID = "other" },
				"epoch":    func(a *Acceptance) { a.Epoch++ },
			} {
				bad := cloneExecution(e)
				change(&bad.Acceptances[len(bad.Acceptances)-1])
				if r.ReviewedServiceNext(bad) != nil {
					t.Fatal("invalid result evidence", name)
				}
			}
			wrongMerge := cloneExecution(e)
			wrongMerge.CodeMerges[0].Request.Expected.Token = "replaced"
			if r.ReviewedServiceNext(wrongMerge) != nil {
				t.Fatal("receipt does not match original merge request")
			}
			id := e.codeActionID("result", string(taskapi.CloseCompleted))
			if scenario == "target-changed" {
				repo := r.host.Code.Repository.(*mergeRepository)
				repo.badProof = true
				if err := r.AdvanceCode(t.Context()); err == nil || c.writes.Load() != 0 || r.Snapshot().FinishID != id {
					t.Fatal("missing target containment", err)
				}
				return
			}
			child := taskapi.Task{Relations: []taskapi.Relation{{Kind: "blocked_by", Target: &e.Assignment.Task, State: taskapi.Completed}}}
			deps := func(e Execution) error {
				scope, err := r.facts.ReadScope(t.Context(), taskapi.Scope{})
				if err != nil {
					t.Fatal(err)
				}
				_, err = CompletedCodeDependencies(r.definition, child, scope, []Execution{e})
				return err
			}
			staged := &stagedAuthority{Authority: r.host.Code.Authority}
			r.host.Code.Authority = staged
			for _, state := range []string{"acknowledged", "applied"} {
				before := r.Snapshot()
				if r.CodeStepBudget(before).Limit != 20*time.Second {
					t.Fatal("missing full completion window", state)
				}
				if err := r.AdvanceCode(t.Context()); err != nil {
					t.Fatal(err)
				}
				after := r.Snapshot()
				if !after.CodeAdvancedSince(before) || after.FinishID != id || after.CodeCompletion.State != state || after.completionView().SourceCompleted != (state == "applied") || after.CanArchive() || after.BusinessCompleted() || !final && deps(after) == nil || c.writes.Load() != 1 {
					t.Fatal("premature completion or missed wake", after.completionView())
				}
				if state == "acknowledged" && scenario == "strict" {
					staged.readErr = context.DeadlineExceeded
					if err := r.AdvanceCode(t.Context()); !errors.Is(err, context.DeadlineExceeded) || r.Snapshot().CodeCompletion.State != "acknowledged" || r.ReviewedServiceNext(r.Snapshot()) == nil {
						t.Fatal("lost read-only retry", err)
					}
					staged.readErr = nil
				}
			}
			if cleanup {
				r.host.CloseWork = func(context.Context, bool) error { return taskapi.ErrUnavailable }
				if err := r.AdvanceCode(t.Context()); !errors.Is(err, taskapi.ErrUnavailable) {
					t.Fatal(err)
				}
				e = r.Snapshot()
				if !e.completionView().SourceCompleted || e.LocalSettled || e.BusinessCompleted() || e.CanArchive() || e.FinishReceipts[id].Done || !final && deps(e) == nil {
					t.Fatal(e.completionView())
				}
				if n := e.CodeReviewNext(r.definition, time.Now()); n == nil || n.Owner != "service" || n.OperationID != id {
					t.Fatal(n)
				}
				r.host.CloseWork = nil
			}
			if err := r.AdvanceCode(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := save(); err != nil {
				t.Fatal(err)
			}
			for _, op := range []string{id, "old-client"} {
				if err := r.Finish(t.Context(), op, codeReviewer(h), taskapi.CloseCompleted, e.DeliveryID, "result"); !errors.Is(err, taskapi.ErrConflict) {
					t.Fatal(err)
				}
			}
			if err := r.AdvanceCode(t.Context()); err != nil {
				t.Fatal(err)
			}
			e = r.Snapshot()
			f := e.FinishReceipts[id]
			if len(e.Acceptances) != 3 || len(e.FinishReceipts) != 2 || v.writes.Load() != 1 || c.writes.Load() != 1 || (!cleanup && c.reads.Load() != 1 || cleanup && c.reads.Load() != 2) {
				t.Fatal("unexpected report, receipt or native call count", len(e.Acceptances), len(e.FinishReceipts), v.writes.Load(), c.writes.Load(), c.reads.Load())
			}
			if !e.CanArchive() || !e.completedCodeBasis(r.definition) || e.ValidateFormat() != nil || e.validateCodePolicyFormat(r.definition) != nil {
				t.Fatal(e.Phase, e.ValidateFormat(), f)
			}
			if scenario == "final" {
				checkCompletionRefresh(t, r)
			}
			if !final {
				if err := deps(e); err != nil {
					t.Fatal(err)
				}
			}
			if !f.Done || !f.ResultVerified || f.By != "" || f.Basis.Actor != "service" || f.AcceptanceID != "result" || f.Basis.MergeRequestID != "merge-one" || f.Basis.Result != report.Subject.Version {
				t.Fatal(f)
			}
		})
	}
}

// Observe the persisted pending interval inside each native call, without sleeps.
type observingFinishAuthority struct {
	taskapi.Authority
	check func(string)
}

func (a observingFinishAuthority) Transition(ctx context.Context, q taskapi.AuthorityTransition) (taskapi.AuthorityObservation, error) {
	a.check("await_transition")
	return a.Authority.Transition(ctx, q)
}

func (a observingFinishAuthority) Complete(ctx context.Context, q taskapi.CompletionRequest) (taskapi.CompletionObservation, error) {
	a.check("await_completion")
	return a.Authority.Complete(ctx, q)
}

func observeServiceFinish(t *testing.T, r *Runner) {
	r.host.Code.Authority = observingFinishAuthority{r.host.Code.Authority, func(action string) {
		e := r.Snapshot()
		live := r.ForDisplay(e)
		if n := live.CodeReviewNext(r.definition, time.Now()); n == nil || n.Owner != "service" || n.Action != action || n.OperationID != e.FinishID {
			t.Errorf("%s during native call: %+v", action, n)
		}
		stale := e
		stale.Revision++
		for _, offline := range []Execution{r.ForDisplay(stale), cloneExecution(live), e} {
			if n := offline.SavedCodeNext(); n == nil || n.Owner != "operator" || n.Action != "reconcile" {
				t.Errorf("offline pending operation lost recovery: %+v", n)
			}
		}
		scope, err := r.facts.ReadScope(t.Context(), taskapi.Scope{})
		if err != nil {
			t.Fatal(err)
		}
		in := ProgressInput{Now: time.Now(), Definition: r.definition, Scope: scope, ReadyAt: scope.ObservedAt, Assignments: []Assignment{e.Assignment}, Executions: []Execution{live}}
		for _, p := range ProjectProgress(in).Tasks {
			if p.Task == e.Assignment.Task {
				if p.Next.Owner != "service" || p.Next.Action != action || p.Next.OperationID != e.FinishID {
					t.Errorf("progress during %s: %+v", action, p.Next)
				}
				return
			}
		}
		t.Error("missing active task")
	}}
}
