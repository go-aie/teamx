package collaboration

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

type automaticGateReviews struct {
	codeapi.Reviews
	gate    string
	readErr error
}

func (v *automaticGateReviews) Read(ctx context.Context, q codeapi.ReviewRef) (codeapi.ReviewObservation, error) {
	if v.readErr != nil {
		return codeapi.ReviewObservation{}, v.readErr
	}
	o, err := v.Reviews.Read(ctx, q)
	if v.gate != "" {
		state := "waiting"
		if v.gate == codeapi.NativeChecksFailed {
			state = "failed"
		}
		o.MergeAllowed = false
		o.Gates = []codeapi.ReviewGate{{Code: v.gate, State: state}}
	}
	return o, err
}

func TestCodeAdvanceAutomaticStepsAndDependency(t *testing.T) {
	h, a, v, c, d := automaticFixture(t)
	attention := 0
	h.r.host.Attention = func(context.Context, Execution) error { attention++; return nil }
	deliverAutomatic(t, h, d)
	reads := 0
	for step := 1; step <= 3; step++ {
		if step == 2 {
			v.onRead = func() { reads++ }
			h.r.host.Code.Reviews = &pairedReviews{Reviews: v, source: h.r.Snapshot().currentCodePublication().Receipt.Head}
		}
		if err := h.r.AdvanceCode(t.Context()); err != nil {
			t.Fatal(step, err)
		}
		if step == 2 && reads != 1 {
			t.Fatalf("automatic merge read Review %d times, want one candidate inspection", reads)
		}
		if a.writes.Load() != 1 || (v.writes.Load() == 1) != (step >= 2) || (c.writes.Load() == 1) != (step >= 3) {
			t.Fatal("more than one step per invocation", step)
		}
	}
	for range 3 {
		if err := h.r.AdvanceCode(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	e := h.r.Snapshot()
	if !e.completedCodeBasis(h.r.definition) || len(e.Acceptances) != 0 || attention != 0 || h.started.Load() != 1 || a.writes.Load() != 1 || v.writes.Load() != 1 || c.writes.Load() != 1 {
		t.Fatal("normal automatic closure called Lead or replayed a write", e.View(), attention)
	}
	scope, _ := h.r.facts.ReadScope(t.Context(), taskapi.Scope{})
	child := taskapi.Task{Relations: []taskapi.Relation{{Kind: "blocked_by", Target: &e.Assignment.Task, State: taskapi.Completed}}}
	if deps, err := CompletedCodeDependencies(h.r.definition, child, scope, []Execution{e}); err != nil || len(deps) != 1 {
		t.Fatal("automatic completion failed downstream admission", deps, err)
	}
}

func TestCodeAdvanceAutomaticControlsAndWaiting(t *testing.T) {
	// Control-only turns share preparation, but platform handoff/merge and
	// Stop still exercise their own native writes and resource lifecycle.
	h, a, v, c, original := automaticFixture(t)
	before, definition := h.r.Snapshot(), h.r.definition
	mode := definition.CodePolicy.SubtaskMergeMode
	for _, kind := range []string{"no-delivery", "strict", "final", "paused", "frozen", "stopped", "failed-report", "native-wait", "native-approval", "native-failure"} {
		t.Run(kind, func(t *testing.T) {
			h, a, v, c := h, a, v, c
			d := original
			if kind == "stopped" || kind == "native-wait" || kind == "native-approval" || kind == "native-failure" {
				h, a, v, c, d = automaticFixture(t)
			} else {
				d.AuthorChecks = append([]taskapi.AuthorCheck(nil), original.AuthorChecks...)
				t.Cleanup(func() {
					h.r.Freeze(false)
					h.r.mu.Lock()
					// The maintenance loop reads the policy pointer for the
					// runner's lifetime. Restore only the two fixture overrides.
					h.r.definition.Integration = definition.Integration
					h.r.definition.CodePolicy.SubtaskMergeMode = mode
					h.r.record = cloneExecution(before)
					h.r.host.Code.Reviews = v
					h.r.host.Attention = nil
					h.r.publishAdmission()
					h.r.mu.Unlock()
				})
			}
			attention := 0
			gates := &automaticGateReviews{Reviews: v}
			h.r.host.Code.Reviews = gates
			h.r.host.Attention = func(context.Context, Execution) error { attention++; return nil }
			if kind == "failed-report" {
				d.AuthorChecks[0].Result = "failed"
			}
			if kind != "no-delivery" {
				deliverAutomatic(t, h, d)
			}
			switch kind {
			case "strict", "final":
				h.r.mu.Lock()
				if kind == "strict" {
					h.r.definition.CodePolicy.SubtaskMergeMode = SubtaskMergeLeadReview
				} else {
					h.r.definition.Integration = h.r.assignment.Task
				}
				h.r.mu.Unlock()
			case "paused":
				if err := h.r.Control(t.Context(), "operator-pause", "pause", 0); err != nil {
					t.Fatal(err)
				}
			case "frozen":
				h.r.Freeze(true)
			case "stopped":
				if err := h.r.Stop(t.Context()); err != nil {
					t.Fatal(err)
				}
			case "native-wait", "native-approval", "native-failure":
				if err := h.r.AdvanceCode(t.Context()); err != nil {
					t.Fatal(err)
				}
				gates.gate = codeapi.NativeChecksPending
				if kind == "native-approval" {
					gates.gate = codeapi.NativeApprovalRequired
				}
				if kind == "native-failure" {
					gates.gate = codeapi.NativeChecksFailed
				}
			}
			if err := h.r.AdvanceCode(t.Context()); err != nil {
				t.Fatal(err)
			}
			wantHandoffs := int32(0)
			if kind == "native-wait" || kind == "native-approval" || kind == "native-failure" {
				wantHandoffs = 1
			}
			if v.writes.Load() != 0 || c.writes.Load() != 0 || a.writes.Load() != wantHandoffs {
				t.Fatal("control or gate bypassed")
			}
			if (kind == "failed-report" || kind == "native-failure") && attention != 1 {
				t.Fatal("missing exception notification")
			}
			if kind == "native-wait" || kind == "native-approval" {
				if attention != 0 {
					t.Fatal("normal platform waiting woke Lead")
				}
				before := h.r.Snapshot()
				if err := h.r.AdvanceCode(t.Context()); err != nil || h.r.Snapshot().CodeAdvancedSince(before) {
					t.Fatal("waiting Review caused redispatch", err)
				}
				gates.gate = ""
				if err := h.r.AdvanceCode(t.Context()); err != nil {
					t.Fatal(err)
				}
				if v.writes.Load() != 1 {
					t.Fatal("platform readiness did not resume original owner")
				}
			}
		})
	}
}

func TestCodeAdvanceAutomaticPrewriteRestart(t *testing.T) {
	h, a, v, c, d := automaticFixture(t)
	deliverAutomatic(t, h, d)
	var planned Execution
	originalSave := h.r.host.Save
	h.r.host.Save = func(e Execution) error {
		if e.FinishID != "" && len(e.CodeTransitions) > 0 && e.CodeTransitions[0].State == "planned" {
			planned = cloneExecution(e)
		}
		return originalSave(e)
	}
	settle := h.r.host.Settle
	h.r.host.Settle = func(context.Context) error { return context.DeadlineExceeded }
	if err := h.r.AdvanceCode(t.Context()); err == nil || planned.FinishID == "" {
		t.Fatal("no original prewrite intent", err)
	}
	h.r.host.Settle = settle
	old := h.r
	crashMergeRunner(old)
	old.host.Code.Facts, old.host.Code.ManagedWrites = old.facts, true
	restored, err := NewRunner(old.definition, planned, old.facts, nil, nil, old.host)
	if err != nil {
		t.Fatal(err)
	}
	h.r = restored
	if err = h.r.Recover(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err = h.r.AdvanceCode(t.Context()); err != nil {
		t.Fatal(err)
	}
	if a.writes.Load() != 0 {
		t.Fatal("restart wrote before continue")
	}
	if err = h.r.Control(t.Context(), "continue-original-plan", "continue", 0); err != nil {
		t.Fatal(err)
	}
	if p := automaticProgress(t, h); p.Next.Owner != "service" || p.Next.Action != "automatic_submit" {
		t.Fatal("saved handoff owner", p.Next)
	}
	for range 3 {
		if err = h.r.AdvanceCode(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	e := h.r.Snapshot()
	if !e.completedCodeBasis(h.r.definition) || a.writes.Load() != 1 || v.writes.Load() != 1 || c.writes.Load() != 1 || !e.FinishReceipts[planned.FinishID].Done {
		t.Fatal("prewrite restart replaced original intent", e.View())
	}
	// Freshness and control revisions never alter the original action identity.
	changed := cloneExecution(planned)
	changed.Revision++
	changed.ControlRevision++
	changed.ObservedAt = time.Now()
	if changed.automaticActionID("automatic_submit") != planned.automaticActionID("automatic_submit") {
		t.Fatal("observation minted a new operation")
	}
}

func TestCodeAdvanceAutomaticRejectedIntentAndFormalSupplement(t *testing.T) {
	h, a, v, c, d := automaticFixture(t)
	attention := 0
	h.r.host.Attention = func(context.Context, Execution) error { attention++; return nil }
	deliverAutomatic(t, h, d)
	if err := h.r.AdvanceCode(t.Context()); err != nil {
		t.Fatal(err)
	}
	v.refusal = codeapi.MergeConflict
	if err := h.r.AdvanceCode(t.Context()); !errors.Is(err, codeapi.ErrNotApplied) {
		t.Fatal("rejection lost", err)
	}
	if err := h.r.AdvanceCode(t.Context()); err != nil {
		t.Fatal(err)
	}
	if attention != 1 || v.writes.Load() != 1 {
		t.Fatal("rejected intent retried")
	}
	e := h.r.Snapshot()
	n := e.CodeReviewNext(h.r.definition, time.Now())
	if n == nil || n.Owner != "lead" || n.Action != "request_changes" {
		t.Fatal("projection disagrees with dispatcher", n)
	}
	v.refusal = ""
	if err := h.r.RequestChanges(t.Context(), "supplement-rejected", codeReviewer(h), e.Revision, TechnicalInput{DeliveryID: e.DeliveryID, AutomaticDeliveryID: e.DeliveryID, Kind: "verification", Summary: "Supplement checks on original candidate"}); err != nil {
		t.Fatal(err)
	}
	if err := h.r.DeliverReferences(t.Context(), "supplemented-delivery", h.r.Worker().AgentID, h.r.Snapshot().Revision, e.DeliveryID, d); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if err := h.r.AdvanceCode(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if !h.r.Snapshot().completedCodeBasis(h.r.definition) || a.writes.Load() != 3 || v.writes.Load() != 2 || c.writes.Load() != 1 {
		t.Fatal("historical rejection blocked new formal delivery", h.r.Snapshot().View())
	}
}

func TestCodeAdvanceAutomaticResultFailureNotifiesWithoutCompleting(t *testing.T) {
	h, _, v, c, d := automaticFixture(t)
	attention := 0
	h.r.host.Attention = func(context.Context, Execution) error { attention++; return nil }
	deliverAutomatic(t, h, d)
	for range 2 {
		if err := h.r.AdvanceCode(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	repository := h.r.host.Code.Repository.(*mergeRepository)
	repository.badProof = true
	if err := h.r.AdvanceCode(t.Context()); err == nil {
		t.Fatal("invalid result accepted")
	}
	before := h.r.Snapshot()
	if p := automaticProgress(t, h); p.Next.Action != "reconcile" || p.Next.OperationID != before.FinishID || !hasProgressReason(p, "completion_preflight_failed") {
		t.Fatal(p.Next, p.Reasons)
	}
	if err := h.r.AdvanceCode(t.Context()); err != nil || attention != 1 || c.writes.Load() != 0 {
		t.Fatal("conflict must wait for operator", err, attention)
	}
	if err := h.r.Control(t.Context(), "recheck-invalid", "reconcile", before.ControlRevision); err == nil || c.writes.Load() != 0 {
		t.Fatal("unresolved conflict reported as recovered", err)
	}
	repository.badProof = false
	if err := h.r.Control(t.Context(), "recheck-invalid", "reconcile", before.ControlRevision); err != nil || c.writes.Load() != 0 {
		t.Fatal("reconciliation must be read-only", err)
	}
	if err := h.r.AdvanceCode(t.Context()); err != nil || c.writes.Load() != 0 || before.BusinessCompleted() || before.CodeCompletion.State != "planned" || attention != 1 {
		t.Fatal("conflict must wait for explicit recovery", err, attention)
	}
	if err := h.r.Control(t.Context(), "continue-verified", "continue", h.r.Snapshot().ControlRevision); err != nil {
		t.Fatal(err)
	}
	if err := h.r.AdvanceCode(t.Context()); err != nil {
		t.Fatal(err)
	}
	after := h.r.Snapshot()
	if !after.completedCodeBasis(h.r.definition) || v.writes.Load() != 1 || c.writes.Load() != 1 || !after.FinishReceipts[before.FinishID].Done {
		t.Fatal("result recovery changed original intent", after.View())
	}
}

func TestCodeAdvanceAutomaticOriginalRecovery(t *testing.T) {
	for _, stage := range []string{"handoff", "merge", "completion", "queued"} {
		t.Run(stage, func(t *testing.T) {
			h, a, v, c, d := automaticFixture(t)
			deliverAutomatic(t, h, d)
			step := 1
			if stage == "handoff" {
				a.lose = taskapi.EnterReview
			} else {
				step = 2
			}
			if stage == "completion" {
				step = 3
				c.lose = true
			}
			if stage == "merge" {
				v.lost = true
			}
			if stage == "queued" {
				v.queued = true
			}
			for i := 1; i <= step; i++ {
				err := h.r.AdvanceCode(t.Context())
				if i < step && err != nil {
					t.Fatal(err)
				}
				if i == step && err == nil {
					t.Fatal("lost/pending response treated as success")
				}
			}
			before := h.r.Snapshot()
			for range 2 {
				_ = h.r.AdvanceCode(t.Context())
			}
			if stage == "queued" {
				if v.writes.Load() != 1 || c.writes.Load() != 0 || h.r.Snapshot().BusinessCompleted() {
					t.Fatal("queued merge replayed or completed")
				}
				return
			}
			automaticRestart(t, h)
			if err := h.r.Recover(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := h.r.AdvanceCode(t.Context()); err != nil {
				t.Fatal(err)
			}
			if !h.r.Snapshot().BusinessCompleted() {
				if !h.r.Snapshot().Paused {
					t.Fatal("recovery lifted pause")
				}
				if err := h.r.Control(t.Context(), "operator-continue", "continue", 0); err != nil {
					t.Fatal(err)
				}
				for range 3 {
					if err := h.r.AdvanceCode(t.Context()); err != nil {
						t.Fatal(err)
					}
				}
			}
			after := h.r.Snapshot()
			if !after.completedCodeBasis(h.r.definition) || a.writes.Load() != 1 || v.writes.Load() != 1 || c.writes.Load() != 1 || h.a.acquired.Load() != 1 {
				t.Fatal("restart lost original intent or duplicated native writes", after.View())
			}
			for id := range before.FinishReceipts {
				if _, ok := after.FinishReceipts[id]; !ok {
					t.Fatal("changed original ID")
				}
			}
			if err := h.r.AdvanceCode(t.Context()); err != nil && !errors.Is(err, codeapi.ErrConflict) {
				t.Fatal(err)
			}
		})
	}
}

type unappliedHandoff struct {
	taskapi.Authority
	unknown  bool
	failure  error
	attempts []taskapi.RequestID
}

func (a *unappliedHandoff) Transition(ctx context.Context, q taskapi.AuthorityTransition) (taskapi.AuthorityObservation, error) {
	if q.Action == taskapi.EnterReview {
		a.attempts = append(a.attempts, q.RequestID)
		if a.failure != nil {
			return taskapi.AuthorityObservation{}, a.failure
		}
	}
	return a.Authority.Transition(ctx, q)
}
func (a *unappliedHandoff) InspectTransition(_ context.Context, q taskapi.AuthorityTransition) (taskapi.AuthorityObservation, error) {
	if !a.unknown && len(a.attempts) == 1 && q.RequestID == a.attempts[0] && q.Action == taskapi.EnterReview {
		return taskapi.AuthorityObservation{}, codeapi.ErrNotApplied
	}
	return taskapi.AuthorityObservation{}, codeapi.ErrOutcomeUnknown
}

func TestCodeHandoffProvenAbsent(t *testing.T) {
	for _, mode := range []string{"restart", "stop", "stopping-restart", "transient", "backoff", "exhausted"} {
		t.Run(mode, func(t *testing.T) {
			h, a, v, _, d := automaticFixture(t)
			deliverAutomatic(t, h, d)
			gate := &unappliedHandoff{Authority: h.r.host.Code.Authority, failure: codeapi.ErrOutcomeUnknown}
			h.r.host.Code.Authority = gate
			if mode == "transient" || mode == "backoff" || mode == "exhausted" {
				gate.failure = errors.Join(codeapi.ErrNotApplied, context.DeadlineExceeded)
			}
			if err := h.r.AdvanceCode(t.Context()); err == nil || len(gate.attempts) != 1 {
				t.Fatal(err, gate.attempts)
			}
			id := string(gate.attempts[0])
			switch mode {
			case "stopping-restart":
				gate.unknown = true
				if err := h.r.Stop(t.Context(), "stop-original"); !errors.Is(err, codeapi.ErrOutcomeUnknown) || a.ended.Load() {
					t.Fatal(err)
				}
				automaticRestart(t, h)
				gate.unknown = false
				a.ended.Store(true)
				if err := h.r.Recover(t.Context()); err != nil {
					t.Fatal(err)
				}
				e := h.r.Snapshot()
				if e.Phase != "released" || e.RecoveryFailure != nil || e.codeTransitionPending() || len(gate.attempts) != 1 || v.writes.Load() != 0 {
					t.Fatal(e.Phase, gate.attempts)
				}
				return
			case "stop":
				if err := h.r.Stop(t.Context(), "stop-original"); err != nil {
					t.Fatal(err)
				}
				e := h.r.Snapshot()
				if e.Phase != "released" || e.CodeTransitions[0].State != "not_applied" || len(gate.attempts) != 1 || a.writes.Load() != 0 || v.writes.Load() != 0 {
					t.Fatal(e.Phase, gate.attempts)
				}
				return
			case "restart":
				automaticRestart(t, h)
				if err := h.r.Recover(t.Context()); err != nil {
					t.Fatal(err)
				}
				if err := h.r.AdvanceCode(t.Context()); err != nil || !h.r.Snapshot().Paused || len(gate.attempts) != 1 {
					t.Fatal(err, gate.attempts)
				}
				if err := h.r.Control(t.Context(), "continue-original", "continue", 0); err != nil {
					t.Fatal(err)
				}
			case "backoff":
				h.r.RefreshObservation(t.Context(), taskapi.Observation{}, taskapi.ErrUnavailable)
				for range 3 {
					_ = h.r.AdvanceCode(t.Context())
				}
				if len(gate.attempts) != 3 || h.r.Snapshot().RecoveryFailure != nil {
					t.Fatal(gate.attempts)
				}
				h.r.handoffRetryAt = time.Time{}
				gate.failure = nil
				for range 3 {
					if err := h.r.AdvanceCode(t.Context()); err != nil {
						t.Fatal(err)
					}
				}
				if len(gate.attempts) != 4 || gate.attempts[3] != gate.attempts[0] || !h.r.Snapshot().BusinessCompleted() || a.writes.Load() != 1 || v.writes.Load() != 1 {
					t.Fatal(gate.attempts)
				}
				return
			case "exhausted":
				for range 4 {
					_ = h.r.AdvanceCode(t.Context())
				}
				if len(gate.attempts) != 3 || h.r.Snapshot().RecoveryFailure != nil {
					t.Fatal("early wake ignored backoff or escalated", gate.attempts)
				}
				for range 4 {
					h.r.handoffRetryAt = time.Time{}
					_ = h.r.AdvanceCode(t.Context())
				}
				next := h.r.Snapshot().CodeReviewNext(h.r.definition, time.Now())
				if next == nil || next.Action != "reconcile" || len(next.Reasons) != 1 || next.Reasons[0] != "handoff_check_failed" {
					t.Fatal(next)
				}
				if len(gate.attempts) != 6 || h.r.Snapshot().RecoveryFailure == nil {
					t.Fatal(gate.attempts)
				}
				return
			}
			e := h.r.Snapshot()
			if e.FinishID != id || e.FinishReceipts[id].NativeStarted || e.CodeTransitions[0].State != "planned" {
				t.Fatal(e.FinishID, e.CodeTransitions)
			}
			gate.failure = nil
			if err := h.r.AdvanceCode(t.Context()); err != nil {
				t.Fatal(err)
			}
			if len(gate.attempts) != 2 || gate.attempts[1] != gate.attempts[0] || !h.r.Snapshot().FinishReceipts[id].Done || a.writes.Load() != 1 || v.writes.Load() != 0 {
				t.Fatal(gate.attempts)
			}
		})
	}
}

func TestAutomaticHandoffPreflightRecoversBeforeWriting(t *testing.T) {
	h, a, v, _, d := automaticFixture(t)
	deliverAutomatic(t, h, d)
	gate := &automaticGateReviews{Reviews: v, readErr: context.DeadlineExceeded}
	h.r.host.Code.Reviews = gate
	if err := h.r.AdvanceCode(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	e := h.r.Snapshot()
	if e.FinishID == "" || e.FinishReceipts[e.FinishID].NativeStarted || e.CodeTransitions[0].State != "planned" || a.writes.Load() != 0 {
		t.Fatal(e.CodeTransitions)
	}
	gate.readErr = nil
	if err := h.r.AdvanceCode(t.Context()); err != nil {
		t.Fatal(err)
	}
	if !h.r.Snapshot().FinishReceipts[e.FinishID].Done || a.writes.Load() != 1 || v.writes.Load() != 0 {
		t.Fatal("did not recover original handoff")
	}
}

func TestShortReviewRefreshWakesOnlyOnReadiness(t *testing.T) {
	h, _, v, _, d := automaticFixture(t)
	gates := &automaticGateReviews{Reviews: v}
	h.r.host.Code.Reviews = gates
	deliverAutomatic(t, h, d)
	if err := h.r.AdvanceCode(t.Context()); err != nil {
		t.Fatal(err)
	}
	h.r.host.Code.Reviews = &pairedReviews{Reviews: gates, source: h.r.Snapshot().currentCodePublication().Receipt.Head}
	gates.gate = codeapi.NativeChecksPending
	if err := h.r.AdvanceCode(t.Context()); err != nil {
		t.Fatal(err)
	}
	for _, ready := range []bool{false, true} {
		if ready {
			gates.gate = ""
		}
		before := h.r.Snapshot()
		b := h.r.CodeStepBudget(before)
		ctx, cancel := context.WithTimeout(t.Context(), b.Limit)
		err := h.r.AdvanceCode(ctx)
		cancel()
		after := h.r.Snapshot()
		if err != nil || after.CodeAdvancedSince(before) || b.NeedsLongerTurn(h.r, after) != ready || v.writes.Load() != 0 {
			t.Fatalf("ready=%v budget=%v next=%v err=%v", ready, b, h.r.CodeStepBudget(after), err)
		}
	}
	gates.gate = codeapi.NativeChecksPending
	_ = h.r.AdvanceCode(t.Context())
	if v.writes.Load() != 0 {
		t.Fatal("deferred merge bypassed a new gate")
	}
}

func TestAutomaticMergeCandidateRefresh(t *testing.T) {
	h, _, v, _, d := automaticFixture(t)
	deliverAutomatic(t, h, d)
	if err := h.r.AdvanceCode(t.Context()); err != nil {
		t.Fatal(err)
	}
	pair := &pairedReviews{Reviews: v, source: h.r.Snapshot().currentCodePublication().Receipt.Head}
	h.r.host.Code.Reviews = pair
	pair.source.Version.ID += "-changed"
	v.current.Token += "-changed"
	attention := 0
	h.r.host.Attention = func(context.Context, Execution) error { attention++; return nil }
	ctx, cancel := context.WithCancel(t.Context())
	v.onRead = cancel
	if err := h.r.AdvanceCode(ctx); !errors.Is(err, context.Canceled) || attention != 0 || automaticProgress(t, h).Next.Action != "automatic_merge" {
		t.Fatal("cancelled observation changed readiness", err)
	}
	v.onRead = nil
	if err := h.r.AdvanceCode(t.Context()); err != nil {
		t.Fatal(err)
	}
	n := automaticProgress(t, h).Next
	if n.Owner != "lead" || n.Action != "request_changes" || attention != 1 || v.writes.Load() != 0 || len(h.r.Snapshot().CodeMerges) != 0 {
		t.Fatal(n, attention, v.writes.Load())
	}
}

func TestAutomaticMergeCandidateTimeout(t *testing.T) {
	h, _, v, _, d := automaticFixture(t)
	deliverAutomatic(t, h, d)
	if err := h.r.AdvanceCode(t.Context()); err != nil {
		t.Fatal(err)
	}
	gates := &automaticGateReviews{Reviews: v, readErr: context.DeadlineExceeded}
	pair := &pairedReviews{Reviews: gates, source: h.r.Snapshot().currentCodePublication().Receipt.Head}
	h.r.host.Code.Reviews = pair
	if err := h.r.AdvanceCode(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	gates.readErr = nil
	if err := h.r.AdvanceCode(t.Context()); err != nil || pair.reads != 1 || len(h.r.Snapshot().CodeMerges) != 0 || v.writes.Load() != 0 {
		t.Fatal("expected backoff before saving intent", err, pair.reads)
	}
	expireMergeCheck(t, h.r)
	if err := h.r.AdvanceCode(t.Context()); err != nil || pair.reads != 2 || v.writes.Load() != 1 {
		t.Fatal("expected fresh inspection and one merge", err, pair.reads)
	}
}
