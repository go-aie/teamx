package scion

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strconv"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/codetiming"
	"github.com/go-aie/teamx/internal/platform/registry"
	native "github.com/go-aie/teamx/internal/platform/scion"
)

// Private mapping inside the original claim store. Old claims do not acquire
// this protocol on load. There is no native submission and no second lease loop.
type privateCodeClaim struct {
	Protocol    string
	Subject     string
	Account     registry.Account
	Stage       string
	Review      *codeapi.ReviewSnapshot
	Transitions []taskapi.AuthorityTransition
	Completion  *privateCodeCompletion
	Merges      []privateManagedMerge
}
type privateCodeCompletion struct {
	Request taskapi.CompletionRequest
	// Ack is present only after this exact fenced close returned success and
	// the original private owner saved it. Current completed cannot create it.
	Ack *native.TaskIssue
}
type retainedClaimAuthority struct {
	claims  *taskClaims
	subject string
	execute func(context.Context, ...string) ([]byte, error)
	account registry.Account
}

// Construction is Call-scoped. Contribution/launch readiness is separately
// gated; this factory alone does not advertise a safe production combination.
func retainedAuthority(a platforms.SelectionAccess, root taskapi.TaskRef, store taskapi.PrivateClaims) (taskapi.Authority, error) {
	f, err := bindTaskFacts(a, root)
	if err != nil {
		return nil, err
	}
	if store == nil || a.Account.Identity.ID.Value == "" {
		return nil, taskapi.ErrInvalid
	}
	return &retainedClaimAuthority{claims: &taskClaims{facts: f, store: store}, subject: a.Account.Identity.ID.Value, execute: a.Execute, account: a.Account}, nil
}
func (a *retainedClaimAuthority) load(ctx context.Context, task taskapi.TaskRef, ref taskapi.ClaimRef) (privateTaskClaim, error) {
	var v privateTaskClaim
	if _, err := a.claims.lease(ctx, task, ref); err != nil {
		return v, err
	}
	b, err := a.claims.store.Load(ctx, ref)
	if err != nil || json.Unmarshal(b, &v) != nil || v.Code == nil || v.Code.Protocol != "retained-claim/v1" || v.Code.Subject != a.subject || !reflect.DeepEqual(v.Code.Account, a.account) {
		return v, taskapi.ErrUnsupported
	}
	return v, nil
}
func (a *retainedClaimAuthority) save(ctx context.Context, ref taskapi.ClaimRef, v privateTaskClaim) error {
	b, err := json.Marshal(v)
	if err != nil || a.claims.store.Save(ctx, ref, b) != nil {
		return taskapi.ErrOutcomeUnknown
	}
	return nil
}
func (a *retainedClaimAuthority) Acquire(ctx context.Context, q taskapi.AcquireRequest) (taskapi.AuthorityObservation, error) {
	if q.RequestID == "" {
		return taskapi.AuthorityObservation{}, taskapi.ErrInvalid
	}
	// An existing private intent is inspection-only, including legacy claims.
	if _, err := a.claims.store.Load(ctx, taskapi.ClaimRef(q.RequestID)); err == nil {
		return a.Observe(ctx, taskapi.InspectRequest{Task: q.Task, AcquireRequestID: q.RequestID})
	} else if !errors.Is(err, os.ErrNotExist) {
		return taskapi.AuthorityObservation{}, taskapi.ErrUnavailable
	}
	got, err := a.claims.Acquire(ctx, q)
	if err != nil {
		return taskapi.AuthorityObservation{}, err
	}
	l, err := a.claims.lease(ctx, q.Task, got.ClaimRef)
	if err != nil {
		return taskapi.AuthorityObservation{}, err
	}
	v := privateTaskClaim{Task: q.Task, Lease: l, Code: &privateCodeClaim{Protocol: "retained-claim/v1", Subject: a.subject, Stage: "editing", Account: a.account}}
	if err := a.save(ctx, got.ClaimRef, v); err != nil {
		return taskapi.AuthorityObservation{}, err
	}
	o, err := a.Observe(ctx, taskapi.InspectRequest{Task: q.Task, ClaimRef: got.ClaimRef})
	if err != nil {
		return o, codeExecutionFailure("authority_acquire_observe", err)
	}
	return o, nil
}
func (a *retainedClaimAuthority) Observe(ctx context.Context, q taskapi.InspectRequest) (taskapi.AuthorityObservation, error) {
	if q.ClaimRef == "" && q.AcquireRequestID != "" {
		ref := taskapi.ClaimRef(q.AcquireRequestID)
		if _, err := a.claims.store.Load(ctx, ref); errors.Is(err, os.ErrNotExist) {
			// Without the receipt we can prove absence, never identify a holder
			// by account or agent label. Do not invent a private reference.
			n, err := a.claims.facts.number(q.Task)
			if err != nil {
				return taskapi.AuthorityObservation{}, err
			}
			got, err := a.claims.facts.native.Inspect(ctx, n, nil)
			if err != nil {
				return taskapi.AuthorityObservation{}, taskError(err)
			}
			fact := a.claims.facts.fact(got.Issue)
			if fact.Claimed || fact.Handoff != nil || fact.AwaitingIndependentReview {
				return taskapi.AuthorityObservation{}, taskapi.ErrOutcomeUnknown
			}
			now := time.Now().UTC()
			return taskapi.AuthorityObservation{Task: q.Task, Fact: &fact, Responsibility: taskapi.ResponsibilityEnded, ObservedAt: now, ValidUntil: now.Add(10 * time.Second)}, nil
		} else if err != nil {
			return taskapi.AuthorityObservation{}, taskapi.ErrUnavailable
		}
		q.ClaimRef = ref
	}
	v, err := a.load(ctx, q.Task, q.ClaimRef)
	if err != nil {
		return taskapi.AuthorityObservation{}, err
	}
	if v.Code.Completion != nil {
		return taskapi.AuthorityObservation{}, taskapi.ErrOutcomeUnknown
	}
	startedCall := time.Now()
	got, err := a.claims.Inspect(ctx, q)
	codetiming.Record(ctx, "read", "inspect_claim", startedCall, err)
	if err != nil {
		return taskapi.AuthorityObservation{}, err
	}
	now := time.Now().UTC()
	o := taskapi.AuthorityObservation{Task: q.Task, ClaimRef: q.ClaimRef, Fact: got.Fact, ObservedAt: now, Responsibility: taskapi.ResponsibilityLost, ValidUntil: now.Add(10 * time.Second)}
	// An expired/absent claim with no submission ends this responsibility even
	// if the release receipt was never saved or the task was externally closed.
	// Task closure is a separate fact, never proof of this execution's success.
	// Takeover and pending handoff still cannot establish ended responsibility.
	// Inspect retains ExpiresAt only for the matching private lease; an expired
	// matching claim is already classified Released, whereas takeover is not.
	expiredOriginal := (got.Ownership == taskapi.Owned || got.Ownership == taskapi.Released) && !got.ExpiresAt.IsZero() && !got.ExpiresAt.After(now)
	inactive := got.Fact != nil && got.Fact.Handoff == nil &&
		(got.Ownership == taskapi.Released && !got.Fact.Claimed || expiredOriginal)
	if v.Code.Stage == "released" && got.Ownership == taskapi.Released || inactive {
		o.Responsibility = taskapi.ResponsibilityEnded
		return o, nil
	}
	if got.Ownership != taskapi.Owned || got.Fact == nil || got.Fact.State != taskapi.Open || got.Fact.Handoff != nil || !got.ExpiresAt.After(now.Add(30*time.Second)) {
		return o, nil
	}
	o.Responsibility, o.ValidUntil = taskapi.ResponsibilityHeld, got.ExpiresAt.Add(-30*time.Second)
	o.Maintenance = taskapi.AuthorityMaintenance{Kind: taskapi.MaintainAuthority, DueAt: now.Add(30 * time.Second)}
	if o.Maintenance.DueAt.After(o.ValidUntil) {
		o.Maintenance.DueAt = o.ValidUntil
	}
	return stageAuthority(o, v.Code.Stage), nil
}

func stageAuthority(o taskapi.AuthorityObservation, stage string) taskapi.AuthorityObservation {
	o.Allowed = []taskapi.AuthorityAction{taskapi.ReleaseResponsibility}
	switch stage {
	case "editing":
		o.Allowed = append(o.Allowed, taskapi.EditCode, taskapi.EnterReview)
	case "review":
		o.Allowed = append(o.Allowed, taskapi.ResumeEditing, taskapi.MergeReview)
	default:
		o.Responsibility, o.Allowed = taskapi.ResponsibilityEnded, nil
	}
	return o
}
func (a *retainedClaimAuthority) Maintain(ctx context.Context, q taskapi.RenewRequest) (taskapi.AuthorityObservation, error) {
	v, err := a.load(ctx, q.Task, q.ClaimRef)
	if err != nil {
		return taskapi.AuthorityObservation{}, codeExecutionFailure("authority_load", err)
	}
	if v.Code.Completion != nil || (v.Code.Stage != "editing" && v.Code.Stage != "review") {
		return taskapi.AuthorityObservation{}, codeExecutionFailure("authority_load", taskapi.ErrOutcomeUnknown)
	}
	// Code-policy checkpoints describe local work. Their repository/versions
	// belong to managed publication and may not be published (or even use the
	// task source's repository). Native checkpoint code requires a published
	// branch and would let a local progress report poison lease maintenance.
	// Keep those references in the Runner; this temporary native mapping sends
	// progress only and never manufactures a publication or review handoff.
	q.Checkpoint.Branch, q.Checkpoint.Commit = "", ""
	if _, err := a.claims.Renew(ctx, q); err != nil {
		return taskapi.AuthorityObservation{}, codeExecutionFailure("heartbeat", err)
	}
	observation, err := a.Observe(ctx, taskapi.InspectRequest{Task: q.Task, ClaimRef: q.ClaimRef})
	if err != nil {
		return observation, codeExecutionFailure("authority_observe", err)
	}
	return observation, nil
}
func (a *retainedClaimAuthority) read(ctx context.Context, repo string, out any, args ...string) error {
	startedCall := time.Now()
	b, err := a.execute(ctx, append([]string{"--json", "--repo", repo}, args...)...)
	recordScionRead(ctx, args, startedCall, err)
	// Preserve the deadline classification for bounded read-only retries.
	// The original operation remains unproven, including on write paths.
	if errors.Is(err, context.DeadlineExceeded) || ctx.Err() == context.DeadlineExceeded {
		return errors.Join(taskapi.ErrOutcomeUnknown, context.DeadlineExceeded)
	}
	if err != nil || ctx.Err() != nil || len(b) > 1<<20 || json.Unmarshal(b, out) != nil {
		return taskapi.ErrOutcomeUnknown
	}
	return nil
}
func validateAuthorityReview(task taskapi.TaskRef, expected codeapi.ReviewSnapshot) error {
	r := expected.Review
	if r.Provider != task.Provider || r.Instance != task.Instance || r.Scope != task.Scope || r.Repository.Provider != task.Provider || r.Repository.Instance != task.Instance || r.Repository.RepositoryID != task.Scope || !reviewNumber(r.NativeID) || !reviewNumber(expected.Token) || expected.Head.Repository != r.Repository || expected.Target.Branch.Repository != r.Repository || !scionCodeID(expected.Head.ID) {
		return taskapi.ErrInvalid
	}
	return nil
}

func (a *retainedClaimAuthority) review(ctx context.Context, task taskapi.TaskRef, expected codeapi.ReviewSnapshot, state, result string) error {
	if err := validateAuthorityReview(task, expected); err != nil {
		return err
	}
	r := expected.Review
	var got struct {
		Schema, Repo, Head, Target, State, Landed string
		Number, Revision                          int64
	}
	if err := a.read(codetiming.Purpose(ctx, "authority"), task.Scope, &got, "review", "show", r.NativeID); err != nil {
		return err
	}
	if got.Schema != "scion.cli.review/v1" || got.Repo != task.Scope || strconv.FormatInt(got.Number, 10) != r.NativeID || strconv.FormatInt(got.Revision, 10) != expected.Token || got.Head != expected.Head.ID || got.Target != expected.Target.Branch.Name || got.State != state || got.Landed != result {
		return taskapi.ErrConflict
	}
	return nil
}
func (a *retainedClaimAuthority) Transition(ctx context.Context, q taskapi.AuthorityTransition) (taskapi.AuthorityObservation, error) {
	v, err := a.load(ctx, q.Task, q.ClaimRef)
	if err != nil || q.RequestID == "" {
		return taskapi.AuthorityObservation{}, errors.Join(taskapi.ErrInvalid, err)
	}
	for _, old := range v.Code.Transitions {
		if old.RequestID == q.RequestID {
			return a.InspectTransition(ctx, q)
		}
	}
	if v.Code.Completion != nil || len(v.Code.Transitions) >= 32 {
		return taskapi.AuthorityObservation{}, taskapi.ErrConflict
	}
	// Entering review changes only the private claim. Check the candidate
	// first so the lease observation immediately precedes that local save.
	if q.Action == taskapi.EnterReview {
		if q.Review == nil || q.Review.State != codeapi.ReviewOpen {
			return taskapi.AuthorityObservation{}, taskapi.ErrInvalid
		}
		if err := a.review(ctx, q.Task, *q.Review, "open", ""); err != nil {
			return taskapi.AuthorityObservation{}, enterReviewReadFailure(ctx, err)
		}
	}
	o, err := a.Observe(ctx, taskapi.InspectRequest{Task: q.Task, ClaimRef: q.ClaimRef})
	if err != nil && q.Action == taskapi.EnterReview {
		return o, enterReviewReadFailure(ctx, err)
	}
	if err != nil || !o.Allows(q.Action, time.Now()) {
		return o, errors.Join(taskapi.ErrOwnershipLost, err)
	}
	if q.Action == taskapi.ReleaseResponsibility {
		if err := a.clearMergeCredentials(ctx, q.ClaimRef, &v); err != nil {
			return o, err
		}
		if _, err := a.claims.Transition(ctx, taskapi.TransitionRequest{Task: q.Task, ClaimRef: q.ClaimRef, RequestID: q.RequestID, Action: taskapi.Release}); err != nil {
			return o, err
		}
		v.Code.Stage = "released"
	} else {
		if q.Review == nil || q.Review.State != codeapi.ReviewOpen {
			return o, taskapi.ErrInvalid
		}
		switch q.Action {
		case taskapi.EnterReview:
			v.Code.Stage = "review"
			s := *q.Review
			v.Code.Review = &s
		case taskapi.ResumeEditing:
			if err := a.review(ctx, q.Task, *q.Review, "open", ""); err != nil {
				return o, err
			}
			if v.Code.Review == nil || !v.Code.Review.SameCandidate(*q.Review) {
				return o, taskapi.ErrConflict
			}
			v.Code.Stage = "editing"
		default:
			return o, taskapi.ErrInvalid
		}
	}
	v.Code.Transitions = append(v.Code.Transitions, q)
	if err := a.save(ctx, q.ClaimRef, v); err != nil {
		return o, err
	}
	if q.Action == taskapi.EnterReview {
		// Preserve the actual observation time and expiry. Merge admission
		// independently rechecks the current claim and exact PR.
		return stageAuthority(o, v.Code.Stage), nil
	}
	return a.Observe(ctx, taskapi.InspectRequest{Task: q.Task, ClaimRef: q.ClaimRef})
}

// Before the private claim save, enter_review has performed only reads.
// A failed read cannot make this local write ambiguous.
func enterReviewReadFailure(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		err = ctx.Err()
	} else if errors.Is(err, taskapi.ErrOutcomeUnknown) {
		err = taskapi.ErrUnavailable
	}
	return errors.Join(codeapi.ErrNotApplied, err)
}

func sameAuthorityTransition(a, b taskapi.AuthorityTransition) bool {
	a.ClaimRef, b.ClaimRef = "", ""
	return reflect.DeepEqual(a, b)
}
func (a *retainedClaimAuthority) InspectTransition(ctx context.Context, q taskapi.AuthorityTransition) (taskapi.AuthorityObservation, error) {
	v, err := a.load(ctx, q.Task, q.ClaimRef)
	if err != nil {
		return taskapi.AuthorityObservation{}, err
	}
	for _, old := range v.Code.Transitions {
		if old.RequestID == q.RequestID {
			if !sameAuthorityTransition(old, q) {
				return taskapi.AuthorityObservation{}, taskapi.ErrOutcomeUnknown
			}
			return a.Observe(ctx, taskapi.InspectRequest{Task: q.Task, ClaimRef: q.ClaimRef})
		}
	}
	// This protocol saves the stage and the append-only receipt together on
	// the original claim. No remote mutation is involved in entering review.
	// Release and completion, in contrast, can have external side effects.
	if q.Action == taskapi.EnterReview && q.RequestID != "" && q.Review != nil && q.Review.State == codeapi.ReviewOpen &&
		validateAuthorityReview(q.Task, *q.Review) == nil && v.Code.editingBeforeHandoff() {
		return taskapi.AuthorityObservation{}, codeapi.ErrNotApplied
	}
	return taskapi.AuthorityObservation{}, taskapi.ErrOutcomeUnknown
}

func (c *privateCodeClaim) editingBeforeHandoff() bool {
	if c.Stage != "editing" || c.Completion != nil || len(c.Transitions) >= 32 {
		return false
	}
	if len(c.Transitions) == 0 {
		return c.Review == nil
	}
	// Rework keeps the previous Review and its matching resume receipt.
	last := c.Transitions[len(c.Transitions)-1]
	return last.Action == taskapi.ResumeEditing && last.Review != nil && c.Review != nil && c.Review.SameCandidate(*last.Review)
}

func sameCodeCompletion(a, b taskapi.CompletionRequest) bool {
	a.ClaimRef, b.ClaimRef = "", ""
	return reflect.DeepEqual(a, b)
}
func (a *retainedClaimAuthority) Complete(ctx context.Context, q taskapi.CompletionRequest) (taskapi.CompletionObservation, error) {
	start, err := a.BeginCompletion(ctx, q)
	if err != nil || !start.Acknowledged {
		return start.Observation, err
	}
	return a.InspectCompletion(ctx, q)
}

func (a *retainedClaimAuthority) BeginCompletion(ctx context.Context, q taskapi.CompletionRequest) (taskapi.CompletionStart, error) {
	v, err := a.load(ctx, q.Task, q.ClaimRef)
	if err != nil {
		return taskapi.CompletionStart{}, err
	}
	if v.Code.Completion != nil {
		o, err := a.InspectCompletion(ctx, q) // Never issue the close twice.
		return taskapi.CompletionStart{Observation: o}, err
	}
	m := q.Merge
	if q.RequestID == "" || v.Code.Stage != "review" || v.Code.Review == nil || !v.Code.Review.SameCandidate(m.Snapshot) || m.State != codeapi.MergeApplied || m.RequestID == "" || m.Result == nil || !scionCodeID(m.Result.ID) || m.Result.Repository != m.Snapshot.Review.Repository || m.AuthorHead != m.Snapshot.Head {
		return taskapi.CompletionStart{}, taskapi.ErrInvalid
	}
	if err := a.review(ctx, q.Task, m.Snapshot, "landed", m.Result.ID); err != nil {
		return taskapi.CompletionStart{}, err
	}
	if err := a.clearMergeCredentials(ctx, q.ClaimRef, &v); err != nil {
		return taskapi.CompletionStart{}, err
	}
	o, err := a.Observe(ctx, taskapi.InspectRequest{Task: q.Task, ClaimRef: q.ClaimRef})
	if err != nil || !o.Allows(taskapi.MergeReview, time.Now()) {
		return taskapi.CompletionStart{}, errors.Join(taskapi.ErrOwnershipLost, err)
	}
	v.Code.Completion = &privateCodeCompletion{Request: q}
	if err := a.save(ctx, q.ClaimRef, v); err != nil {
		return taskapi.CompletionStart{}, err
	}
	startedCall := time.Now()
	closed, err := a.claims.facts.native.Transition(ctx, v.Lease, native.TaskCloseCompleted, 0, "")
	codetiming.Record(ctx, "write", "close_task", startedCall, err)
	if err != nil {
		return taskapi.CompletionStart{}, taskError(err)
	}
	i := closed.Issue
	if i == nil || i.Closed <= 0 || i.ClosedBy != a.subject || i.State != "closed" || i.CloseReason != "completed" || i.Claim != nil || i.Submission != nil {
		return taskapi.CompletionStart{}, taskapi.ErrOutcomeUnknown
	}
	v.Code.Completion.Ack = i
	if err := a.save(ctx, q.ClaimRef, v); err != nil {
		return taskapi.CompletionStart{}, err
	}
	return taskapi.CompletionStart{Acknowledged: true}, nil
}
func (a *retainedClaimAuthority) InspectCompletion(ctx context.Context, q taskapi.CompletionRequest) (taskapi.CompletionObservation, error) {
	ctx = codetiming.Verification(ctx)
	v, err := a.load(ctx, q.Task, q.ClaimRef)
	if err != nil {
		return taskapi.CompletionObservation{}, err
	}
	c := v.Code.Completion
	if c == nil || c.Ack == nil || !sameCodeCompletion(c.Request, q) || q.Merge.Result == nil {
		return taskapi.CompletionObservation{}, taskapi.ErrOutcomeUnknown
	}
	if err := a.review(ctx, q.Task, q.Merge.Snapshot, "landed", q.Merge.Result.ID); err != nil {
		return taskapi.CompletionObservation{}, err
	}
	// Official GetIssue returns the complete ordered lifecycle timeline. Require
	// its creation anchor and the unique acknowledged close; any subsequent
	// reopen/close is a conflict, even if the task is currently completed again.
	var current struct {
		native.TaskIssue
		Timeline []struct {
			Kind, Actor, Detail string
			At                  int64 `json:"created_at_ms"`
		}
	}
	if err := a.read(ctx, q.Task.Scope, &current, "issue", "show", q.Task.NativeID); err != nil {
		return taskapi.CompletionObservation{}, err
	}
	i := current.TaskIssue
	ack := c.Ack
	if ack.Repo != q.Task.Scope || ack.Number != v.Lease.Number || ack.ClosedBy != a.subject || ack.Closed <= 0 || i.Schema != "scion.cli.issue/v1" || i.Repo != ack.Repo || i.Number != ack.Number || i.Created <= 0 || i.Relations == nil || i.Created != ack.Created || i.State != "closed" || i.CloseReason != "completed" || i.Closed != ack.Closed || i.ClosedBy != ack.ClosedBy || i.Claim != nil || i.Submission != nil || len(current.Timeline) == 0 || len(current.Timeline) > 4096 || current.Timeline[0].Kind != "created" || current.Timeline[0].At != i.Created {
		return taskapi.CompletionObservation{}, taskapi.ErrOutcomeUnknown
	}
	found := false
	for _, e := range current.Timeline {
		if e.Kind == "closed" && e.Actor == ack.ClosedBy && e.Detail == "completed" && e.At == ack.Closed {
			if found {
				return taskapi.CompletionObservation{}, taskapi.ErrOutcomeUnknown
			}
			found = true
		} else if found && (e.Kind == "closed" || e.Kind == "reopened") {
			return taskapi.CompletionObservation{}, taskapi.ErrOutcomeUnknown
		}
	}
	if !found {
		return taskapi.CompletionObservation{}, taskapi.ErrOutcomeUnknown
	}
	return taskapi.CompletionObservation{RequestID: q.RequestID, Task: q.Task, MergeRequestID: q.Merge.RequestID, Fact: a.claims.facts.fact(i), ObservedAt: time.Now().UTC()}, nil
}

var _ taskapi.Authority = (*retainedClaimAuthority)(nil)
