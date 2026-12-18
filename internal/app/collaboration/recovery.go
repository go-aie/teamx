package collaboration

import (
	"context"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func (r *Runner) closeWork(ctx context.Context, stopping bool) error {
	if r.host.CloseWork != nil {
		return r.host.CloseWork(ctx, stopping)
	}
	return nil
}

// Control saves the operator's intent before cancellation or recovery. Receipts
// are checked before revisions so a lost response cannot allocate another run.
func (r *Runner) Control(ctx context.Context, id, action string, revision uint64) error {
	if r.definition.CodePolicy != nil {
		return r.controlCode(ctx, id, action, revision)
	}
	r.controlMu.Lock()
	defer r.controlMu.Unlock()
	r.mu.Lock()
	old, exists := r.record.ControlReceipts[id]
	if exists {
		if old.Action != action || old.Revision != revision {
			r.mu.Unlock()
			return taskapi.ErrConflict
		}
		if old.Done {
			r.mu.Unlock()
			return nil
		}
	} else {
		if id == "" || r.record.idUsed(id) || (revision != 0 && revision != r.record.ControlRevision) || len(r.record.ControlReceipts) >= 256 || r.record.ControlPending != "" || ((r.record.StopID != "" || r.record.StopRequested) && action != "reconcile") || r.record.CodingEnded() || (action != "pause" && action != "continue" && action != "reconcile") {
			r.mu.Unlock()
			return taskapi.ErrConflict
		}
		if r.record.ControlReceipts == nil {
			r.record.ControlReceipts = map[string]ExecutionControlReceipt{}
		}
		r.record.ControlReceipts[id] = ExecutionControlReceipt{Action: action, Revision: revision}
		r.record.ControlPending = id
		r.record.ControlRevision++
		r.record.Paused = true
		if e := r.save(); e != nil {
			r.mu.Unlock()
			return e
		}
	}
	r.mu.Unlock()
	// Pause joins the original owner but keeps its identity and continuation.
	if r.host.Pause != nil {
		if e := r.host.Pause(ctx); e != nil {
			return e
		}
	} else if e := r.host.Settle(ctx); e != nil {
		return e
	}
	r.mu.Lock()
	r.record.LocalSettled = true
	err := r.save()
	r.mu.Unlock()
	if err != nil {
		return err
	}
	if action != "pause" {
		if e := r.reconcile(ctx); e != nil {
			return e
		}
	}
	if action == "continue" {
		if r.host.CheckRecovery != nil {
			if e := r.host.CheckRecovery(ctx); e != nil {
				return e
			}
		}
		r.mu.Lock()
		if r.record.CodingEnded() || r.record.StopID != "" || r.record.Claim == "" || r.record.PendingID != "" || !legacyClaimUsable(r.record.ExpiresAt, time.Now()) || r.record.HandoffSeq == 0 {
			r.mu.Unlock()
			return taskapi.ErrConflict
		}
		pendingDelivery := r.record.Delivery != nil && r.record.TechnicalID == ""
		r.record.Paused = false
		r.record.Phase = "running"
		r.record.Error = ""
		r.record.LocalSettled = pendingDelivery
		if pendingDelivery {
			r.record.Phase = "delivery_ready"
			if r.record.FinishID != "" {
				r.record.Phase = "finalizing"
			}
		}
		e := r.save()
		r.mu.Unlock()
		if e != nil {
			return e
		}
		if !pendingDelivery && r.recordTechnicalPending() == "" {
			if e = r.host.Start(ctx); e != nil {
				r.mu.Lock()
				r.record.Paused = true
				_ = r.save()
				r.mu.Unlock()
				return e
			}
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	receipt := r.record.ControlReceipts[id]
	receipt.Done = true
	r.record.ControlReceipts[id] = receipt
	r.record.ControlPending = ""
	return r.save()
}

// Recover performs read-only reconciliation. It never replays an uncertain
// native mutation or model turn and never removes a retained operator pause.
func (r *Runner) Recover(ctx context.Context) error {
	if r.definition.CodePolicy != nil {
		return r.recoverCode(ctx)
	}
	r.controlMu.Lock()
	defer r.controlMu.Unlock()
	r.mu.Lock()
	r.record.Paused = true
	e := r.save()
	r.mu.Unlock()
	if e != nil {
		return e
	}
	return r.reconcile(ctx)
}

func (r *Runner) reconcile(ctx context.Context) error {
	if r.definition.CodePolicy != nil {
		return r.reconcileCode(ctx, "")
	}
	if r.host.CheckRecovery != nil {
		if e := r.host.CheckRecovery(ctx); e != nil {
			return e
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.record.legacyClaimActive() {
		return nil
	}
	ref := r.record.Claim
	c, e := r.claims.Inspect(ctx, taskapi.InspectRequest{Task: r.assignment.Task, ClaimRef: ref, AcquireRequestID: taskapi.RequestID(r.record.StartID)})
	if e != nil {
		return e
	}
	if c.Task != r.assignment.Task || c.ObservedAt.IsZero() || time.Since(c.ObservedAt) > time.Minute {
		return taskapi.ErrUnavailable
	}
	// The adapter may recover only the private record of this exact intent.
	if ref == "" && c.Ownership == taskapi.Owned && c.ClaimRef != "" {
		r.record.Claim = c.ClaimRef
		ref = c.ClaimRef
	}
	pending := r.record.PendingAction
	switch {
	case pending == string(taskapi.CloseCompleted) && r.record.Verification != nil && c.Fact != nil && c.Fact.Ref == r.assignment.Task && c.Fact.State == taskapi.Completed && !c.Fact.Claimed && c.Fact.Handoff == nil:
		r.record.Phase = "completed"
	case pending == string(taskapi.Submit) && c.Ownership == taskapi.Submitted && c.Fact != nil && c.Fact.Ref == r.assignment.Task && c.Fact.Handoff != nil && r.record.Verification != nil && r.record.Verification.Review != nil && r.record.Delivery != nil && c.Fact.Handoff.ReviewID == r.record.Delivery.ReviewID && c.Fact.Handoff.Head == r.record.Verification.Commit && c.Fact.Handoff.Revision == r.record.Verification.Review.Revision:
		r.record.Phase = "submitted"
	case c.Ownership == taskapi.Released || c.Ownership == taskapi.Lost && ref != "":
		// Local execution must be joined independently of expiry/remote ownership.
		r.record.Phase = "released"
	case c.Ownership == taskapi.Owned && ref != "" && legacyClaimUsable(c.ExpiresAt, time.Now()):
		r.record.ExpiresAt = c.ExpiresAt
		r.maintenanceReady.Store(true)
		// A confirmed live lease can be maintained before a slow graph refresh.
		if pending == "renew" || pending == "acquire" {
			r.record.PendingID, r.record.PendingAction = "", ""
		} else if pending != "" {
			return taskapi.ErrOutcomeUnknown
		}
		r.record.Phase = "paused"
		if e = r.save(); e != nil {
			return e
		}
		// Keep the lease lock independent of the bounded graph query.
		r.mu.Unlock()
		o, err := r.facts.ReadScope(ctx, taskapi.Scope{Root: r.definition.Root, Limit: MaxTasks})
		r.mu.Lock()
		if err != nil {
			return err
		}
		task, err := ScopeCheck(r.definition, r.assignment.Task, o)
		if err != nil || !dependencySetMatches(task, r.record.Dependencies) {
			return taskapi.ErrConflict
		}
		if err = r.checkDependencies(ctx, task, r.record.Dependencies); err != nil {
			return err
		}
		r.record.ObservedAt = o.ObservedAt
		if r.record.HandoffText == "" {
			r.record.HandoffText = r.handoffText(task)
			if err = r.save(); err != nil {
				return err
			}
		}
		if r.record.Delivery != nil {
			r.record.Phase = "delivery_ready"
			if r.record.FinishID != "" {
				r.record.Phase = "finalizing"
			}
		}
		// Republish the original stable notification only when its receipt was lost.
		if r.record.HandoffText != "" && r.record.HandoffSeq == 0 {
			seq, err := r.host.Handoff(ctx, r.record)
			if err != nil {
				return err
			}
			r.record.HandoffSeq = seq
		}
	default:
		r.record.Phase = "blocked"
		r.record.Error = "claim_requires_reconciliation"
		_ = r.save()
		return taskapi.ErrOwnershipLost
	}
	if !r.record.legacyClaimActive() {
		r.mu.Unlock()
		err := r.host.Settle(ctx)
		if err == nil {
			err = r.closeWork(ctx, false)
		}
		r.mu.Lock()
		if err != nil {
			r.record.Phase = "blocked"
			_ = r.save()
			return err
		}
		if f, ok := r.record.FinishReceipts[r.record.FinishID]; ok && (r.record.Phase == "completed" || r.record.Phase == "submitted") {
			f.Done = true
			r.record.FinishReceipts[r.record.FinishID] = f
		}
		r.record.PendingID, r.record.PendingAction = "", ""
		r.record.LocalSettled = true
	}
	r.record.Error = ""
	r.record.RenewalFailure = nil
	return r.save()
}

// AbortAssembly joins the dormant maintenance workers when the original host
// could not be assembled. Durable claim responsibility remains on disk; no
// native cleanup is inferred from the absence of a usable Session owner.
func (r *Runner) AbortAssembly(ctx context.Context) error {
	if r.maintenanceReady.Load() || r.Admitted() {
		return taskapi.ErrConflict
	}
	r.cancel()
	for _, done := range []chan struct{}{r.done, r.refreshDone} {
		select {
		case <-done:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return nil
}

func (r *Runner) recordTechnicalPending() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.record.TechnicalPending
}
