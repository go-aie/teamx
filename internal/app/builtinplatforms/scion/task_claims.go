package scion

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strconv"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/platform/scion"
)

type taskClaims struct {
	facts *TaskFacts
	store taskapi.PrivateClaims
}
type privateTaskClaim struct {
	Task  taskapi.TaskRef
	Lease scion.TaskLease
	Code  *privateCodeClaim `json:",omitempty"`
}

func (a *taskClaims) lease(ctx context.Context, task taskapi.TaskRef, ref taskapi.ClaimRef) (scion.TaskLease, error) {
	n, e := a.facts.number(task)
	if e != nil || ref == "" {
		return scion.TaskLease{}, taskapi.ErrInvalid
	}
	b, e := a.store.Load(ctx, ref)
	if e != nil {
		return scion.TaskLease{}, taskapi.ErrUnavailable
	}
	var v privateTaskClaim
	if json.Unmarshal(b, &v) != nil || v.Task != task || v.Lease.Repo != task.Scope || v.Lease.Number != n || v.Lease.RunID == "" || v.Lease.FencingToken == 0 {
		return scion.TaskLease{}, taskapi.ErrInvalid
	}
	return v.Lease, nil
}
func (a *taskClaims) save(ctx context.Context, task taskapi.TaskRef, ref taskapi.ClaimRef, l scion.TaskLease) error {
	b, e := json.Marshal(privateTaskClaim{Task: task, Lease: l})
	if e != nil {
		return taskapi.ErrOutcomeUnknown
	}
	if a.store.Save(ctx, ref, b) != nil {
		return taskapi.ErrOutcomeUnknown
	}
	return nil
}
func (a *taskClaims) Acquire(ctx context.Context, r taskapi.AcquireRequest) (taskapi.ClaimResult, error) {
	n, e := a.facts.number(r.Task)
	if e != nil || r.RequestID == "" {
		return taskapi.ClaimResult{}, taskapi.ErrInvalid
	}
	// Request identity selects a private record; it is NOT a remote idempotency key.
	c, e := a.facts.native.Acquire(ctx, n, r.AgentLabel)
	if e != nil {
		return taskapi.ClaimResult{}, taskError(e)
	}
	ref := taskapi.ClaimRef(r.RequestID)
	if e = a.save(ctx, r.Task, ref, c.Lease()); e != nil {
		return taskapi.ClaimResult{}, e
	}
	fact := a.facts.fact(*c.Issue)
	return taskapi.ClaimResult{Task: r.Task, ClaimRef: ref, Ownership: taskapi.Owned, ExpiresAt: time.UnixMilli(c.Expires), ObservedAt: time.Now().UTC(), Fact: &fact}, nil
}
func (a *taskClaims) Inspect(ctx context.Context, r taskapi.InspectRequest) (taskapi.ClaimResult, error) {
	n, e := a.facts.number(r.Task)
	if e != nil {
		return taskapi.ClaimResult{}, e
	}
	// A lost execution snapshot may still have the exact intent's private receipt.
	if r.ClaimRef == "" && r.AcquireRequestID != "" {
		ref := taskapi.ClaimRef(r.AcquireRequestID)
		if _, err := a.store.Load(ctx, ref); err == nil {
			r.ClaimRef = ref
		} else if !errors.Is(err, os.ErrNotExist) {
			return taskapi.ClaimResult{}, taskapi.ErrUnavailable
		}
	}
	var lease *scion.TaskLease
	if r.ClaimRef != "" {
		v, e := a.lease(ctx, r.Task, r.ClaimRef)
		if e != nil {
			return taskapi.ClaimResult{}, e
		}
		lease = &v
	}
	v, e := a.facts.native.Inspect(ctx, n, lease)
	if e != nil {
		return taskapi.ClaimResult{}, taskError(e)
	}
	fact := a.facts.fact(v.Issue)
	result := taskapi.ClaimResult{Task: r.Task, ClaimRef: r.ClaimRef, Ownership: taskapi.Ownership(v.Ownership), Fact: &fact, ObservedAt: time.Now().UTC()}
	if (v.Issue.Claim == nil || v.Issue.Claim.Expires <= time.Now().UnixMilli()) && v.Issue.Submission == nil {
		result.Ownership = taskapi.Released
	}
	if v.Ownership == scion.TaskOwned {
		if v.Issue.Claim != nil {
			result.ExpiresAt = time.UnixMilli(v.Issue.Claim.Expires)
		} else {
			result.Ownership = taskapi.Submitted
			if v.Issue.Submission != nil {
				if err := a.save(ctx, r.Task, r.ClaimRef, v.Issue.Submission.Lease()); err != nil {
					return taskapi.ClaimResult{}, err
				}
			}
		}
	}
	return result, nil
}
func (a *taskClaims) Renew(ctx context.Context, r taskapi.RenewRequest) (taskapi.ClaimResult, error) {
	l, e := a.lease(ctx, r.Task, r.ClaimRef)
	if e != nil {
		return taskapi.ClaimResult{}, e
	}
	p := r.Checkpoint
	c, e := a.facts.native.Renew(ctx, l, scion.TaskCheckpoint{Stage: p.Stage, Progress: p.Progress, Branch: p.Branch, Commit: p.Commit})
	if e != nil {
		return taskapi.ClaimResult{}, taskError(e)
	}
	return taskapi.ClaimResult{Task: r.Task, ClaimRef: r.ClaimRef, Ownership: taskapi.Owned, ExpiresAt: time.UnixMilli(c.Expires), ObservedAt: time.Now().UTC()}, nil
}
func (a *taskClaims) Transition(ctx context.Context, r taskapi.TransitionRequest) (taskapi.ClaimResult, error) {
	l, e := a.lease(ctx, r.Task, r.ClaimRef)
	if e != nil {
		return taskapi.ClaimResult{}, e
	}
	actions := map[taskapi.Action]scion.TaskTransition{taskapi.Complete: scion.TaskComplete, taskapi.CloseCompleted: scion.TaskCloseCompleted, taskapi.Release: scion.TaskRelease, taskapi.Submit: scion.TaskSubmit, taskapi.Resume: scion.TaskResume, taskapi.ReleaseSubmission: scion.TaskReleaseSubmission}
	action, ok := actions[r.Action]
	if !ok || r.RequestID == "" {
		return taskapi.ClaimResult{}, taskapi.ErrInvalid
	}
	var review int64
	if r.ReviewID != "" {
		review, e = strconv.ParseInt(r.ReviewID, 10, 64)
		if e != nil || review <= 0 || strconv.FormatInt(review, 10) != r.ReviewID {
			return taskapi.ClaimResult{}, taskapi.ErrInvalid
		}
	}
	v, e := a.facts.native.Transition(ctx, l, action, review, r.Reason)
	if e != nil {
		return taskapi.ClaimResult{}, taskError(e)
	}
	result := taskapi.ClaimResult{Task: r.Task, ClaimRef: r.ClaimRef, Ownership: taskapi.Released, ObservedAt: time.Now().UTC()}
	if v.Issue != nil {
		f := a.facts.fact(*v.Issue)
		result.Fact = &f
	}
	if v.Submission != nil {
		s := v.Submission
		result.Ownership = taskapi.Submitted
		if e = a.save(ctx, r.Task, r.ClaimRef, s.Lease()); e != nil {
			return taskapi.ClaimResult{}, e
		}
		f := a.facts.fact(*s.Issue)
		result.Fact = &f
	}
	if v.Claim != nil {
		c := v.Claim
		result.Ownership = taskapi.Owned
		result.ExpiresAt = time.UnixMilli(c.Expires)
		if e = a.save(ctx, r.Task, r.ClaimRef, c.Lease()); e != nil {
			return taskapi.ClaimResult{}, e
		}
		f := a.facts.fact(*c.Issue)
		result.Fact = &f
	}
	return result, nil
}

type taskDeliveries struct {
	facts   *TaskFacts
	execute func(context.Context, ...string) ([]byte, error)
}

func (a *taskDeliveries) VerifyVersion(ctx context.Context, t taskapi.TaskRef, id string) error {
	if t.Provider != "scion" || t.Instance != a.facts.instance {
		return taskapi.ErrInvalid
	}
	return taskError(scion.VerifyTaskVersion(ctx, a.execute, t.Scope, id))
}

func (a *taskDeliveries) VerifyDelivery(ctx context.Context, t taskapi.TaskRef, d taskapi.Delivery) (taskapi.DeliveryVerification, error) {
	if _, e := a.facts.number(t); e != nil {
		return taskapi.DeliveryVerification{}, e
	}
	v, e := scion.VerifyTaskDelivery(ctx, func(ctx context.Context, args ...string) ([]byte, error) { return a.execute(ctx, args...) }, t.Scope, d.Base, d.Branch, d.Commit, d.ReviewID)
	if e != nil {
		return taskapi.DeliveryVerification{}, taskError(e)
	}
	result := taskapi.DeliveryVerification{Base: v.Base, Commit: v.Commit, ObservedAt: time.Now().UTC()}
	if v.ReviewID != "" {
		result.Review = &taskapi.Handoff{ReviewID: v.ReviewID, Revision: v.Revision, Head: v.Commit, Phase: v.Phase}
	}
	return result, nil
}
