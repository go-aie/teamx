package scion

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/codetiming"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	native "github.com/go-aie/teamx/internal/platform/scion"
)

// Partial review contribution inside an admitted Account Call. The bridge can
// use a native Issue fence only when all three independently resolved bindings
// identify the same Scion account/repository. It never upgrades merge support.
func reviewDrafts(a platforms.SelectionAccess, b codeapi.Bindings, task taskapi.TaskRef, claim taskapi.ClaimRef, store taskapi.PrivateClaims) (codeapi.Reviews, error) {
	r := b.Review
	if err := codeReviewSource().Validate(r, a.Account); err != nil {
		return nil, err
	}
	if a.Execute == nil || store == nil || claim == "" || b.Task.Provider != "scion" || b.Task.Instance != r.Instance || b.Task.Scope != r.Scope || b.Task.Access != r.Access || b.Repository.Repository != r.Repository || b.Repository.Access != r.Access || task.Provider != b.Task.Provider || task.Instance != b.Task.Instance || task.Scope != b.Task.Scope {
		return nil, codeapi.ErrUnsupported
	}
	facts, err := bindTaskFacts(a, task)
	if err != nil {
		return nil, err
	}
	claims := &taskClaims{facts: facts, store: store}
	return &scionReviews{binding: r, execute: a.Execute, fence: func(ctx context.Context) (native.TaskLease, error) {
		l, err := claims.lease(ctx, task, claim)
		if err != nil {
			return l, err
		}
		observed, err := facts.native.Inspect(ctx, l.Number, &l)
		if err != nil {
			return l, taskError(err)
		}
		if observed.Ownership != native.TaskOwned || observed.Issue.State != "open" || observed.Issue.Claim == nil || observed.Issue.Claim.Expires-time.Now().UnixMilli() <= 30000 {
			return l, taskapi.ErrOwnershipLost
		}
		return l, nil
	}}, nil
}

type scionReviews struct {
	binding codeapi.ReviewBinding
	execute func(context.Context, ...string) ([]byte, error)
	fence   func(context.Context) (native.TaskLease, error)
	managed *scionManagedReviews
}

func reviewText(s string, n int) bool {
	return strings.TrimSpace(s) != "" && len(s) <= n && !strings.ContainsRune(s, 0)
}
func reviewNumber(s string) bool {
	n, e := strconv.ParseInt(s, 10, 64)
	return e == nil && n > 0 && strconv.FormatInt(n, 10) == s
}
func (a *scionReviews) ref(id string) codeapi.ReviewRef {
	b := a.binding
	return codeapi.ReviewRef{Provider: b.Provider, Instance: b.Instance, Scope: b.Scope, NativeID: id, Repository: b.Repository}
}
func (a *scionReviews) valid(q codeapi.ReviewWrite) bool {
	r := a.binding.Repository
	if !reviewText(q.RequestID, 4096) || !reviewText(q.Title, 512) || !reviewText(q.Body, 16384) || q.Publication.RequestID == "" || q.Publication.ObservedAt.IsZero() || q.Publication.Head.Branch.Repository != r || !validBindingProject(q.Publication.Head.Branch.Name) || q.Publication.Head.Version.Repository != r || !scionCodeID(q.Publication.Head.Version.ID) || q.Target.Repository != r || !validBindingProject(q.Target.Name) || strings.HasPrefix(q.Target.Name, "-") || q.Target == q.Publication.Head.Branch {
		return false
	}
	if q.Existing != nil {
		s := q.Existing
		if s.Review != a.ref(s.Review.NativeID) || !reviewNumber(s.Review.NativeID) || s.Head.Repository != r || !scionCodeID(s.Head.ID) || !reviewNumber(s.Token) || s.Target.Branch != q.Target || s.Target.Version.Repository != r || !scionCodeID(s.Target.Version.ID) || s.ObservedAt.IsZero() || s.State != codeapi.ReviewOpen {
			return false
		}
	}
	return true
}
func (a *scionReviews) read(ctx context.Context, out any, args ...string) error {
	stage := "branch_read"
	if args[0] == "review" {
		stage = "review_read"
		if args[1] == "op-status" {
			stage = "op_status"
		}
	}
	// Only reads are retried, within the enclosing Account Call's budget. A
	// cancelled call, known rejection or invalid response is never retried.
	for attempt := 0; ; attempt++ {
		startedCall := time.Now()
		b, err := a.execute(ctx, append([]string{"--json", "--repo", a.binding.Scope}, args...)...)
		recordScionRead(ctx, args, startedCall, err)
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if err == nil {
			if len(b) > 1<<20 || json.Unmarshal(b, out) != nil {
				return &codeapi.OperationError{Failure: codeapi.Failure{Stage: stage, Reason: "invalid_response"}, Cause: codeapi.ErrConflict}
			}
			return nil
		}
		failure := codeExecutionFailure(stage, err)
		if failure.Reason != "unavailable" || attempt == 2 {
			failure.ReadRetriesExhausted = attempt > 0
			return failure
		}
		timer := time.NewTimer(time.Duration(attempt+1) * 100 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return codeExecutionFailure(stage, ctx.Err())
		case <-timer.C:
		}
	}
}

func codeExecutionFailure(stage string, err error) *codeapi.OperationError {
	reason, cause := "unavailable", codeapi.ErrUnavailable
	switch {
	case errors.Is(err, context.Canceled):
		reason, cause = "cancelled", context.Canceled
	case errors.Is(err, context.DeadlineExceeded):
		reason, cause = "timeout", context.DeadlineExceeded
	case errors.Is(err, native.ErrTaskPermission), errors.Is(err, taskapi.ErrPermissionDenied), errors.Is(err, platform.ErrCredential), errors.Is(err, notification.ErrIdentity):
		reason, cause = "permission_denied", taskapi.ErrPermissionDenied
	case errors.Is(err, native.ErrTaskOwnershipLost), errors.Is(err, taskapi.ErrOwnershipLost):
		reason, cause = "ownership_lost", taskapi.ErrOwnershipLost
	case errors.Is(err, taskapi.ErrInvalidResponse), errors.Is(err, native.ErrTaskResponse):
		reason, cause = "invalid_response", taskapi.ErrInvalidResponse
	case errors.Is(err, taskapi.ErrInvalid), errors.Is(err, native.ErrTaskRequest):
		reason, cause = "invalid_request", taskapi.ErrInvalid
	case errors.Is(err, taskapi.ErrUnsupported):
		reason, cause = "unsupported", taskapi.ErrUnsupported
	case errors.Is(err, taskapi.ErrUnavailable):
		reason, cause = "unavailable", errors.Join(codeapi.ErrUnavailable, taskapi.ErrUnavailable)
	case errors.Is(err, taskapi.ErrOutcomeUnknown), errors.Is(err, native.ErrTaskUnknown):
		reason, cause = "outcome_unknown", taskapi.ErrOutcomeUnknown
	case errors.Is(err, native.ErrTaskConflict), errors.Is(err, taskapi.ErrConflict), errors.Is(err, notification.ErrConflict):
		reason, cause = "conflict", codeapi.ErrConflict
	default:
		var coded interface{ NotificationCode() string }
		if errors.As(err, &coded) {
			switch code := coded.NotificationCode(); code {
			case "permission_denied", "identity_mismatch", "credential_unavailable", "credential_rejected":
				reason, cause = code, taskapi.ErrPermissionDenied
			case "cli_unavailable", "output_limit":
				reason = code
			}
		}
	}
	if errors.Is(err, taskapi.ErrOutcomeUnknown) {
		cause = errors.Join(cause, taskapi.ErrOutcomeUnknown)
	}
	return &codeapi.OperationError{Failure: codeapi.Failure{Stage: stage, Reason: reason}, Cause: cause}
}

// The context is local to one public Review call. Keep its private evidence
// through the native fence and confirmation, never through a later recovery.
type reviewVerificationKey struct{}

func reviewCall(ctx context.Context) context.Context {
	return context.WithValue(ctx, reviewVerificationKey{}, &operationVerification{})
}

func (a *scionReviews) branches(ctx context.Context) (map[string]string, error) {
	var list nativeBranchList
	if err := a.read(ctx, &list, "branch", "ls"); err != nil {
		return nil, err
	}
	return list.tips(a.binding.Scope)
}

func (a *scionReviews) Read(ctx context.Context, ref codeapi.ReviewRef) (codeapi.ReviewObservation, error) {
	return a.readReview(reviewCall(ctx), ref, nil)
}

func (a *scionReviews) ReadCandidate(ctx context.Context, ref codeapi.ReviewRef, source codeapi.BranchRef) (codeapi.ReviewCandidate, error) {
	if source.Repository != a.binding.Repository || !validBindingProject(source.Name) {
		return codeapi.ReviewCandidate{}, codeapi.ErrInvalid
	}
	var c codeapi.ReviewCandidate
	c.Source.Head.Branch = source
	review, err := a.readReview(reviewCall(ctx), ref, &c.Source)
	if err != nil {
		return codeapi.ReviewCandidate{}, err
	}
	c.Review = review
	return c, nil
}

func (a *scionReviews) readReview(ctx context.Context, ref codeapi.ReviewRef, source *codeapi.BranchObservation) (codeapi.ReviewObservation, error) {
	if ref != a.ref(ref.NativeID) || !reviewNumber(ref.NativeID) {
		return codeapi.ReviewObservation{}, codeapi.ErrInvalid
	}
	var v nativeReviewDetail
	if err := a.read(ctx, &v, "review", "show", ref.NativeID); err != nil {
		return codeapi.ReviewObservation{}, err
	}
	if v.Schema != "scion.cli.review/v1" || v.Repo != a.binding.Scope || strconv.FormatInt(v.Number, 10) != ref.NativeID || v.Revision <= 0 || !scionCodeID(v.Head) || !validBindingProject(v.Target) || (v.State != "open" && v.State != "closed" && v.State != "landed") {
		return codeapi.ReviewObservation{}, codeapi.ErrConflict
	}
	branches, err := a.branches(ctx)
	if err != nil {
		return codeapi.ReviewObservation{}, err
	}
	target := branches[v.Target]
	if target == "" {
		return codeapi.ReviewObservation{}, codeapi.ErrConflict
	}
	repo := a.binding.Repository
	state := codeapi.ReviewState(v.State)
	if v.State == "landed" {
		state = codeapi.ReviewMerged
	}
	s := codeapi.ReviewSnapshot{Review: ref, Head: codeapi.VersionRef{Repository: repo, ID: v.Head}, Target: codeapi.BranchHead{Branch: codeapi.BranchRef{Repository: repo, Name: v.Target}, Version: codeapi.VersionRef{Repository: repo, ID: target}}, Token: strconv.FormatInt(v.Revision, 10), State: state, ObservedAt: time.Now().UTC()}
	if source != nil {
		tip := branches[source.Head.Branch.Name]
		if tip == "" {
			return codeapi.ReviewObservation{}, codeapi.ErrConflict
		}
		source.Head.Version = codeapi.VersionRef{Repository: repo, ID: tip}
		source.ObservedAt = s.ObservedAt
	}
	if a.managed != nil {
		gates := nativeReviewGates(v)
		allowed := len(gates) == 0
		reason := ""
		if !allowed {
			reason = gates[0].Code
		}
		return codeapi.ReviewObservation{Snapshot: s, MergeAllowed: allowed, BlockReason: reason, Gates: gates}, nil
	}
	// P1.3's missing target guard is unaffected by create/update/read support.
	return codeapi.ReviewObservation{Snapshot: s, BlockReason: string(codeapi.MissingTargetProtection)}, nil
}
func (a *scionReviews) Create(ctx context.Context, q codeapi.ReviewWrite) (codeapi.ReviewSnapshot, error) {
	if !a.valid(q) || q.Existing != nil {
		return codeapi.ReviewSnapshot{}, errors.Join(codeapi.ErrNotApplied, codeapi.ErrInvalid)
	}
	return a.write(reviewCall(ctx), q)
}
func (a *scionReviews) Update(ctx context.Context, q codeapi.ReviewWrite) (codeapi.ReviewSnapshot, error) {
	if !a.valid(q) || q.Existing == nil {
		return codeapi.ReviewSnapshot{}, errors.Join(codeapi.ErrNotApplied, codeapi.ErrInvalid)
	}
	return a.write(reviewCall(ctx), q)
}
func (a *scionReviews) writePreflight(ctx context.Context, q codeapi.ReviewWrite) (native.TaskLease, error) {
	// One complete branch list proves both tips at the same instant. Never
	// reuse this observation across the write or the host admission checks.
	if q.Existing != nil {
		source := codeapi.BranchObservation{Head: codeapi.BranchHead{Branch: q.Publication.Head.Branch}}
		current, err := a.readReview(ctx, q.Existing.Review, &source)
		if err != nil {
			return native.TaskLease{}, err
		}
		if source.Head != q.Publication.Head || !current.Snapshot.SameCandidate(*q.Existing) {
			return native.TaskLease{}, codeapi.ErrConflict
		}
	} else {
		tips, err := a.branches(codetiming.Purpose(ctx, "write_source"))
		if err != nil {
			return native.TaskLease{}, err
		}
		if tips[q.Publication.Head.Branch.Name] != q.Publication.Head.Version.ID {
			return native.TaskLease{}, codeapi.ErrConflict
		}
	}
	return a.fence(ctx)
}

func (a *scionReviews) write(ctx context.Context, q codeapi.ReviewWrite) (codeapi.ReviewSnapshot, error) {
	if a.fence == nil {
		return codeapi.ReviewSnapshot{}, errors.Join(codeapi.ErrNotApplied, codeapi.ErrUnsupported)
	}
	// read already retries unavailable native reads. Only a local timeout
	// or a transient lease lookup can restart the checks before execute.
	l, err := a.writePreflight(ctx, q)
	var op *codeapi.OperationError
	retry := err == taskapi.ErrUnavailable || err == context.DeadlineExceeded
	if errors.As(err, &op) {
		retry = op.Reason == "timeout" && !op.ReadRetriesExhausted
	} else if errors.Is(err, taskapi.ErrUnavailable) && errors.Is(err, context.DeadlineExceeded) {
		// taskError preserves both the task classification and the local deadline.
		retry = true
	}
	if retry && ctx.Err() == nil {
		l, err = a.writePreflight(ctx, q)
	}
	if err != nil {
		return codeapi.ReviewSnapshot{}, errors.Join(codeapi.ErrNotApplied, err)
	}
	if err := ctx.Err(); err != nil {
		return codeapi.ReviewSnapshot{}, errors.Join(codeapi.ErrNotApplied, err)
	}
	if l.Repo != a.binding.Scope || l.Number <= 0 || l.RunID == "" || l.FencingToken == 0 {
		return codeapi.ReviewSnapshot{}, errors.Join(codeapi.ErrNotApplied, codeapi.ErrInvalid)
	}
	args := []string{"review", "create", q.Publication.Head.Version.ID, "--target", q.Target.Name, "--title", q.Title, "--description", q.Body}
	if q.Existing != nil {
		args = []string{"review", "push", q.Existing.Review.NativeID, q.Publication.Head.Version.ID, "--expected-revision", q.Existing.Token, "--expected-head", q.Existing.Head.ID}
	}
	args = append(args, "--request-id", q.RequestID, "--issue", strconv.FormatInt(l.Number, 10), "--run-id="+l.RunID, "--fencing-token="+strconv.FormatUint(l.FencingToken, 10))
	startedCall := time.Now()
	_, err = a.execute(ctx, append([]string{"--json", "--repo", a.binding.Scope}, args...)...)
	codetiming.Record(ctx, "write", "review_write", startedCall, err)
	if err != nil {
		failure := codeExecutionFailure("review_write", err)
		// A lost create response may hide a committed PR. Stay within the
		// original call budget and never repeat the write.
		if q.Existing == nil && ctx.Err() == nil && (failure.Reason == "unavailable" || failure.Reason == "outcome_unknown" || failure.Reason == "timeout") {
			if snapshot, inspectErr := a.inspectWrite(ctx, q); inspectErr == nil {
				return snapshot, nil
			}
		}
		return codeapi.ReviewSnapshot{}, errors.Join(codeapi.ErrOutcomeUnknown, failure)
	}
	return a.inspectWrite(ctx, q)
}
func (a *scionReviews) InspectWrite(ctx context.Context, q codeapi.ReviewWrite) (codeapi.ReviewSnapshot, error) {
	return a.inspectWrite(reviewCall(ctx), q)
}
func (a *scionReviews) inspectWrite(ctx context.Context, q codeapi.ReviewWrite) (codeapi.ReviewSnapshot, error) {
	ctx = codetiming.Verification(ctx)
	if !a.valid(q) {
		return codeapi.ReviewSnapshot{}, codeapi.ErrInvalid
	}
	var v struct {
		Schema, Repo, Operation, State, Head string
		RequestID                            string `json:"request_id"`
		ReviewNumber                         int64  `json:"review_number"`
		Revision                             int64  `json:"revision"`
	}
	if err := a.read(ctx, &v, "review", "op-status", q.RequestID); err != nil {
		return codeapi.ReviewSnapshot{}, err
	}
	operation := "create_review"
	if q.Existing != nil {
		operation = "push_revision"
	}
	if v.Schema != "scion.cli.review-write-status/v1" || v.Repo != a.binding.Scope || v.RequestID != q.RequestID || v.Operation != operation || v.State != "succeeded" || v.ReviewNumber <= 0 || v.Head != q.Publication.Head.Version.ID {
		return codeapi.ReviewSnapshot{}, codeapi.ErrOutcomeUnknown
	}
	ref := a.ref(strconv.FormatInt(v.ReviewNumber, 10))
	if q.Existing != nil && ref != q.Existing.Review {
		return codeapi.ReviewSnapshot{}, codeapi.ErrConflict
	}
	current, err := a.readReview(codetiming.Purpose(ctx, "write_receipt"), ref, nil)
	if err != nil {
		return codeapi.ReviewSnapshot{}, err
	}
	s := current.Snapshot
	if s.Head != q.Publication.Head.Version || s.Target.Branch != q.Target || s.State != codeapi.ReviewOpen {
		return codeapi.ReviewSnapshot{}, codeapi.ErrConflict
	}
	expectedRevision := int64(1)
	if q.Existing != nil {
		// Scion acknowledges a push of the same commit without creating
		// a revision. Only the original operation can prove this no-op.
		if s.Head == q.Existing.Head {
			if !s.SameCandidate(*q.Existing) || strconv.FormatInt(v.Revision, 10) != s.Token {
				return codeapi.ReviewSnapshot{}, codeapi.ErrConflict
			}
			return s, nil
		}
		previous, e := strconv.ParseInt(q.Existing.Token, 10, 64)
		if e != nil || previous == 1<<63-1 {
			return codeapi.ReviewSnapshot{}, codeapi.ErrConflict
		}
		expectedRevision = previous + 1
	}
	if s.Token != strconv.FormatInt(expectedRevision, 10) {
		return codeapi.ReviewSnapshot{}, codeapi.ErrConflict
	}
	return s, nil
}
func (a *scionReviews) Merge(ctx context.Context, q codeapi.MergeRequest) (codeapi.MergeResult, error) {
	if a.managed == nil {
		return codeapi.MergeResult{}, codeapi.ErrUnsupported
	}
	return a.managed.merge(ctx, q)
}
func (a *scionReviews) InspectMerge(ctx context.Context, q codeapi.MergeRequest) (codeapi.MergeResult, error) {
	if a.managed == nil {
		return codeapi.MergeResult{}, codeapi.ErrUnsupported
	}
	return a.managed.inspect(ctx, q)
}

var _ codeapi.Reviews = (*scionReviews)(nil)
