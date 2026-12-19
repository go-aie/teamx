package collaboration

import (
	"context"
	"errors"
	"reflect"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/identity"
)

// The worker selects a saved publication, never a target, native handle or an
// arbitrary Review. Updates always retain the first Review on this Assignment.
type ReviewInput struct {
	PublicationID string `json:"publication_id"`
	Title         string `json:"title"`
	Body          string `json:"body"`
}
type CodeReview struct {
	InspectionControl uint64 `json:",omitempty"`
	Inspections       int    `json:",omitempty"`
	Assignment        Assignment
	Bindings          codeapi.Bindings
	BindingID         string
	Revision          uint64
	Input             ReviewInput
	Request           codeapi.ReviewWrite
	State             string
	Snapshot          *codeapi.ReviewSnapshot
	Failure           *codeapi.Failure
}
type ReviewView struct {
	RequestID     string                  `json:"request_id"`
	PublicationID string                  `json:"publication_id"`
	State         string                  `json:"state"`
	Snapshot      *codeapi.ReviewSnapshot `json:"snapshot,omitempty"`
	Failure       *codeapi.Failure        `json:"failure,omitempty"`
}

func (e Execution) reviewViews() []ReviewView {
	var out []ReviewView
	for _, v := range e.CodeReviews {
		out = append(out, ReviewView{v.Request.RequestID, v.Input.PublicationID, v.State, v.Snapshot, v.Failure})
	}
	return out
}
func (e Execution) reviewPending() bool {
	for _, v := range e.CodeReviews {
		if v.State != "not_applied" && (v.State != "saved" || v.Snapshot == nil) {
			return true
		}
	}
	return false
}
func (e Execution) currentCodeReviewRecord() *CodeReview {
	if e.reviewPending() {
		return nil
	}
	for i := len(e.CodeReviews) - 1; i >= 0; i-- {
		if e.CodeReviews[i].State == "saved" && e.CodeReviews[i].Snapshot != nil {
			return &e.CodeReviews[i]
		}
	}
	return nil
}
func (e Execution) currentCodeReview() *codeapi.ReviewSnapshot {
	if v := e.currentCodeReviewRecord(); v != nil {
		return v.Snapshot
	}
	return nil
}
func (e Execution) currentCodePublication() *CodePublication {
	if e.publicationPending() {
		return nil
	}
	for i := len(e.CodePublications) - 1; i >= 0; i-- {
		if e.CodePublications[i].State == "published" && e.CodePublications[i].Receipt != nil {
			return &e.CodePublications[i]
		}
	}
	return nil
}

func reviewRejection(id string) error {
	return rejected(codeapi.ErrConflict, "review_not_applied", "review", "The saved Review request was rejected before native writing. Read the current publication/snapshot and correct the specific precondition with a new stable intent; do not repeat the unchanged request or reconcile an unknown write.", id)
}

func reviewUnknown(id string, cause error) error {
	return &Diagnostic{Cause: errors.Join(codeapi.ErrOutcomeUnknown, cause), Reason: "code_review_unknown", Field: "review", OperationID: id, Outcome: "unknown", Hint: "Preserve the original Review ID/body/revision. Follow status for service or operator read-only inspection; do not create another Review, replace the intent or submit a delivery on an uncertain result."}
}
func (e Execution) pendingReviewID() string {
	for _, v := range e.CodeReviews {
		if v.State != "not_applied" && (v.State != "saved" || v.Snapshot == nil) {
			return v.Request.RequestID
		}
	}
	return ""
}

// A failed create may need a read of the original receipt. A confirmed
// create or update needs only the missing authority observation.
func (e Execution) reviewCheckID() string {
	if len(e.CodeReviews) == 0 {
		return ""
	}
	v := e.CodeReviews[len(e.CodeReviews)-1]
	if v.InspectionControl == 0 || v.InspectionControl != e.ControlRevision || v.Inspections >= 3 ||
		v.Failure == nil || !transientReviewReason(v.Failure.Reason) {
		return ""
	}
	switch v.State {
	case "saved":
		p := e.currentCodePublication()
		if p == nil || p.Failure != nil || p.Request.RequestID != v.Input.PublicationID || p.Receipt.RequestID != v.Request.Publication.RequestID ||
			p.Receipt.Head != v.Request.Publication.Head || p.BindingID != v.BindingID || p.Bindings != v.Bindings || p.Assignment != e.Assignment ||
			!e.canCheckSubmission() || e.Error != "code_execution_requires_reconciliation" || v.Failure.Stage != "authority_observe" ||
			v.Assignment != e.Assignment || v.Snapshot == nil || !v.matchesSnapshot(*v.Snapshot) {
			return ""
		}
	case "unknown":
		if v.Snapshot != nil || v.Request.Existing != nil || e.publicationPending() || !e.codingPhaseAllowed() || !e.acceptsBusinessUpdates() || e.LocalSettled ||
			e.Error != "" || e.RecoveryFailure != nil || e.RenewalFailure != nil || e.ScopeFailure != nil || e.codeTransitionPending() {
			return ""
		}
	default:
		return ""
	}
	s := e.ownedSubmission()
	if s == nil || s.ReviewRequestID != v.Request.RequestID || s.PublicationID != v.Input.PublicationID || s.report().Commit != v.Request.Publication.Head.Version.ID {
		return ""
	}
	return s.ReviewRequestID
}

func (r *Runner) reviewTarget() codeapi.BranchRef {
	if r.assignment.Task == r.definition.Integration {
		return r.definition.CodePolicy.Target
	}
	return r.definition.CodePolicy.Epic
}
func matchesReview(s codeapi.ReviewSnapshot, b codeapi.ReviewBinding, target codeapi.BranchRef, head codeapi.VersionRef) bool {
	return s.Review.Provider == b.Provider && s.Review.Instance == b.Instance && s.Review.Scope == b.Scope && s.Review.Repository == b.Repository && codeText(s.Review.NativeID) && s.Head == head && s.Target.Branch == target && s.Target.Version.Repository == b.Repository && codeText(s.Target.Version.ID) && codeText(s.Token) && s.State == codeapi.ReviewOpen
}
func (r *Runner) validReview(s codeapi.ReviewSnapshot, head codeapi.VersionRef) bool {
	return matchesReview(s, r.host.Code.Bindings.Review, r.reviewTarget(), head) && freshCode(s.ObservedAt)
}
func (v CodeReview) matchesSnapshot(s codeapi.ReviewSnapshot) bool {
	return matchesReview(s, v.Bindings.Review, v.Request.Target, v.Request.Publication.Head.Version) && !s.ObservedAt.IsZero() && (v.Request.Existing == nil || s.Review == v.Request.Existing.Review)
}
func (r *Runner) reviewMatches(v CodeReview) bool {
	if v.Assignment != r.assignment || v.Bindings != r.host.Code.Bindings || v.BindingID != r.host.Code.BindingID || v.Request.Target != r.reviewTarget() {
		return false
	}
	if v.Request.Title != v.Input.Title || v.Request.Body != v.Input.Body || !codeText(v.Request.RequestID) {
		return false
	}
	var previous *codeapi.ReviewSnapshot
	found := false
	for _, old := range r.record.CodeReviews {
		if old.Request.RequestID == v.Request.RequestID {
			found = true
			break
		}
		if old.State == "saved" && old.Snapshot != nil {
			previous = old.Snapshot
		}
	}
	if !found || (previous == nil) != (v.Request.Existing == nil) || previous != nil && !previous.SameVersion(*v.Request.Existing) {
		return false
	}
	for _, p := range r.record.CodePublications {
		if p.Request.RequestID == v.Input.PublicationID && p.State == "published" && p.Receipt != nil && r.publicationMatches(p) && p.Receipt.RequestID == v.Request.Publication.RequestID && p.Receipt.Head == v.Request.Publication.Head {
			return true
		}
	}
	return false
}

// Review is the reusable Review step. Call without mu or controlMu held.
// Original ID/revision/input comparison precedes new admission. A new request
// binds the selected publication and original Review before saving pending;
// reviewIO consumes mu and uses the same I/O slot as publication and delivery.
func (r *Runner) Review(ctx context.Context, id string, worker identity.MemberIdentity, revision uint64, input ReviewInput) error {
	r.mu.Lock()
	if r.definition.CodePolicy == nil || r.host.Code == nil || r.host.Code.Reviews == nil {
		r.mu.Unlock()
		return codeapi.ErrUnsupported
	}
	if worker != r.assignment.Worker {
		r.mu.Unlock()
		return taskapi.ErrPermissionDenied
	}
	for _, old := range r.record.CodeReviews {
		if old.Request.RequestID != id {
			continue
		}
		if old.Revision != revision || old.Input != input || !r.reviewMatches(old) {
			r.mu.Unlock()
			return codeapi.ErrConflict
		}
		r.mu.Unlock()
		if old.State == "saved" && old.Snapshot != nil {
			return nil
		}
		if old.State == "not_applied" {
			return reviewRejection(id)
		}
		return reviewUnknown(id, codeapi.ErrOutcomeUnknown)
	}
	if pending := r.record.pendingReviewID(); pending != "" {
		r.mu.Unlock()
		return reviewUnknown(pending, codeapi.ErrOutcomeUnknown)
	}
	if err := r.technicalSafety(id); err != nil {
		r.mu.Unlock()
		return err
	}
	if !r.deliveryStepAllowed(ctx, id, "review") {
		r.mu.Unlock()
		return submissionBusy(id)
	}
	if revision == 0 || revision != r.record.Revision {
		err := codeRevisionRejected(revision, r.record.Revision, id)
		r.mu.Unlock()
		return err
	}
	if !codeText(id) || r.record.operationIDUsed(id) || !r.active() || !r.record.codingPhaseAllowed() || !r.codeAllowed() || r.record.publicationPending() || r.record.reviewPending() || r.record.codeTransitionPending() || r.preparationDone != nil || len(r.record.CodeReviews) >= 32 || !codeText(input.PublicationID) || !boundedText(input.Title, 512) || !boundedText(input.Body, 16384) {
		r.mu.Unlock()
		return codeapi.ErrConflict
	}
	p := r.record.currentCodePublication()
	if p == nil || p.Request.RequestID != input.PublicationID || p.State != "published" || p.Receipt == nil || !r.publicationMatches(*p) {
		r.mu.Unlock()
		return codeapi.ErrConflict
	}
	q := codeapi.ReviewWrite{RequestID: id, Publication: *p.Receipt, Target: r.reviewTarget(), Title: input.Title, Body: input.Body}
	if old := r.record.currentCodeReview(); old != nil {
		copy := *old
		q.Existing = &copy
	}
	r.record.CodeReviews = append(r.record.CodeReviews, CodeReview{Assignment: r.assignment, Bindings: r.host.Code.Bindings, BindingID: r.host.Code.BindingID, Revision: revision, Input: input, Request: q, State: "pending"})
	if err := r.save(); err != nil {
		r.mu.Unlock()
		return err
	}
	return r.reviewIO(ctx, len(r.record.CodeReviews)-1, false, false) // consumes mu
}

// Only the live caller knows that Create/Update has never been entered.
// A recovered pending intent must go directly to InspectWrite.
func (r *Runner) reviewPreflight(ctx context.Context, q codeapi.ReviewWrite, control uint64) (string, error) {
	if r.host.CheckTechnical != nil {
		if err := r.host.CheckTechnical(); err != nil {
			return "technical", err
		}
	}
	head := q.Publication.Head
	if q.Existing != nil {
		observed, err := r.readPublishedReview(ctx, q.Existing.Review, head, codeapi.ErrConflict, codeapi.ErrConflict)
		if err != nil {
			return "review_candidate", err
		}
		if !observed.Snapshot.SameCandidate(*q.Existing) || !freshCode(observed.Snapshot.ObservedAt) {
			return "review_candidate", codeapi.ErrConflict
		}
	} else {
		branch, err := r.host.Code.Repository.ReadBranch(ctx, head.Branch)
		if err != nil {
			return "review_source", err
		}
		if branch.Head != head || !freshCode(branch.ObservedAt) {
			return "review_source", codeapi.ErrConflict
		}
	}
	return r.codeWriteAdmission(ctx, control)
}

// A joined denial, invalid response or ambiguous outcome overrides a
// transient cause. Only explicitly transient reads get another attempt.
func retryReviewRead(err error) bool {
	switch e := err.(type) {
	case *codeapi.OperationError:
		return !e.ReadRetriesExhausted && transientReviewReason(e.Reason) && retryReviewRead(e.Cause)
	case interface{ Unwrap() []error }:
		causes := e.Unwrap()
		for _, cause := range causes {
			if !retryReviewRead(cause) {
				return false
			}
		}
		return len(causes) > 0
	case interface{ Unwrap() error }:
		return retryReviewRead(e.Unwrap())
	default:
		return err == codeapi.ErrUnavailable || err == taskapi.ErrUnavailable || err == context.DeadlineExceeded
	}
}

func transientReviewReason(reason string) bool { return reason == "timeout" || reason == "unavailable" }

// Shares the original Runner's cancellable I/O slot; no state/control lock is
// held across account I/O. Intent recovery is inspection only, even after a
// failed local save or an unknown native operation status.
func (r *Runner) reviewIO(ctx context.Context, index int, inspect, automatic bool) error {
	if r.preparationDone != nil || !r.reviewMatches(r.record.CodeReviews[index]) {
		r.mu.Unlock()
		return codeapi.ErrConflict
	}
	v := r.record.CodeReviews[index]
	if automatic && v.State == "saved" {
		defer r.mu.Unlock()
		return r.recoverReviewAuthority(ctx, index)
	}
	control, revision := r.record.ControlRevision, r.record.Revision
	use, cancel := context.WithTimeout(ctx, 45*time.Second)
	stop := context.AfterFunc(r.ctx, cancel)
	done := make(chan struct{})
	r.preparationCancel, r.preparationDone = cancel, done
	// Include preflight and receipt verification, never recovery of a saved intent.
	if !inspect && v.Request.Existing == nil {
		r.activeReview.Store(&nativeWriteCall{v.Request.RequestID, r.record.Revision, use})
	}
	r.mu.Unlock()
	defer func() {
		cancel()
		stop()
		r.mu.Lock()
		r.activeReview.Store(nil)
		r.preparationCancel, r.preparationDone = nil, nil
		close(done)
		r.mu.Unlock()
	}()
	var s codeapi.ReviewSnapshot
	var err error
	stage := "review_inspect"
	if !inspect {
		stage, err = r.reviewPreflight(use, v.Request, control)
		if stage != "technical" && use.Err() == nil && retryReviewRead(err) {
			r.mu.Lock()
			recheck := r.record.Revision == revision && r.record.ControlRevision == control &&
				r.active() && r.codeAllowed() && r.reviewMatches(v) &&
				r.deliveryStepAllowed(use, v.Request.RequestID, "review")
			r.mu.Unlock()
			if recheck {
				stage, err = r.reviewPreflight(use, v.Request, control)
			}
		}
		if err != nil {
			err = errors.Join(codeapi.ErrNotApplied, err)
		} else {
			stage = "review_write"
		}
	}
	if err == nil {
		switch {
		case inspect:
			s, err = r.host.Code.Reviews.InspectWrite(use, v.Request)
		case v.Request.Existing == nil:
			s, err = r.host.Code.Reviews.Create(use, v.Request)
		default:
			s, err = r.host.Code.Reviews.Update(use, v.Request)
		}
	}
	if err == nil && (!v.matchesSnapshot(s) || !freshCode(s.ObservedAt)) {
		err = codeapi.ErrConflict
	}
	confirmed := err == nil
	var grant taskapi.AuthorityObservation
	if confirmed && !inspect {
		stage = "authority_observe"
		grant, err = r.host.Code.Authority.Observe(use, taskapi.InspectRequest{Task: r.assignment.Task, ClaimRef: r.Snapshot().Claim})
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	current := &r.record.CodeReviews[index]
	if !r.reviewMatches(*current) || !reflect.DeepEqual(current.Request, v.Request) {
		return codeapi.ErrConflict
	}
	if automatic {
		current.Inspections++
	}
	if err == nil && !inspect {
		err = r.acceptAuthority(grant)
	}
	if err == nil && !inspect && (use.Err() != nil || r.record.StopRequested || r.record.ControlRevision != control || r.record.PendingID != "" || r.record.Paused || r.externallyPaused.Load() || r.record.Phase == "blocked") {
		stage = "execution_control"
		err = codeapi.ErrOutcomeUnknown
	}
	// Confirmed remote facts survive control/authority changes. Saving evidence
	// does not admit execution, release responsibility or clear a retained pause.
	if confirmed {
		if old := r.record.currentCodeReview(); old == nil || !old.SameCandidate(s) {
			r.record.AcceptanceEpoch++
		}
		current.Snapshot, current.State = &s, "saved"
	}
	current.Failure = codeFailure(stage, err)
	if err != nil {
		if confirmed {
			if stage == "authority_observe" && retryReviewRead(err) && r.active() && r.record.Error == "" &&
				r.record.ControlRevision == control && r.record.ownedSubmission() != nil && r.deliveryStepAllowed(use, v.Request.RequestID, "review") {
				current.InspectionControl = control
			}
			if !r.record.StopRequested && !r.record.Paused {
				r.record.Phase = "blocked"
			}
			r.record.Error = "code_execution_requires_reconciliation"
			if saveErr := r.save(); saveErr != nil {
				current.Snapshot, current.State = nil, "unknown"
				current.Failure = codeFailure("receipt_save", saveErr)
				return saveErr
			}
			return confirmedCodeWrite(v.Request.RequestID, err)
		}
		if errors.Is(err, codeapi.ErrNotApplied) {
			current.State = "not_applied"
			r.record.Error = ""
			if saveErr := r.save(); saveErr != nil {
				return saveErr
			}
			return reviewRejection(v.Request.RequestID)
		}
		current.State = "unknown"
		if !inspect && v.Request.Existing == nil && retryableRead(err) {
			current.InspectionControl = control
		}
		// Leave the sealed submission in charge. The next turn only reads
		// the original receipt. Delivery separately revalidates all gates.
		if (!inspect || automatic) && retryableRead(err) && !r.externallyPaused.Load() && r.record.reviewCheckID() == v.Request.RequestID {
			if saveErr := r.save(); saveErr != nil {
				return saveErr
			}
			return reviewUnknown(v.Request.RequestID, err)
		}
		if errors.Is(err, codeapi.ErrConflict) {
			current.State = "blocked"
		}
		r.record.Error = "code_review_requires_reconciliation"
		if !r.record.StopRequested {
			r.record.Phase = "blocked"
		}
		_ = r.save()
		return reviewUnknown(v.Request.RequestID, err)
	}
	if r.record.Error == "code_review_requires_reconciliation" {
		r.record.Error = ""
	}
	if err = r.save(); err != nil {
		current.Snapshot, current.State = nil, "unknown"
		current.Failure = codeFailure("receipt_save", err)
		return err
	}
	return nil
}
func (r *Runner) reconcileReviews(ctx context.Context) error {
	r.mu.Lock()
	count := len(r.record.CodeReviews)
	latest := -1
	for i, v := range r.record.CodeReviews {
		if v.State != "not_applied" {
			latest = i
		}
	}
	r.mu.Unlock()
	for i := 0; i < count; i++ {
		r.mu.Lock()
		// Historical successful snapshots remain immutable evidence. The latest
		// request is re-inspected before resuming; no write is replayed.
		if r.record.CodeReviews[i].State == "not_applied" || i != latest && r.record.CodeReviews[i].State == "saved" && r.record.CodeReviews[i].Snapshot != nil {
			r.mu.Unlock()
			continue
		}
		if err := r.reviewIO(ctx, i, true, false); err != nil {
			return err
		}
	}
	return nil
}

// Called with mu and submissionMu held. Spend the attempt durably before
// dropping mu. No Review API call is needed for a saved native receipt.
func (r *Runner) recoverReviewAuthority(ctx context.Context, index int) error {
	use, finish, err := r.codeInspection(ctx)
	if err != nil {
		return err
	}
	defer finish()
	r.record.CodeReviews[index].Inspections++
	v := r.record.CodeReviews[index]
	if err = r.save(); err != nil {
		return err
	}
	unchanged, err := r.checkSubmissionAuthority(use, true)
	current := &r.record.CodeReviews[index]
	if !unchanged || !r.reviewMatches(*current) || !reflect.DeepEqual(*current, v) {
		return codeapi.ErrConflict
	}
	if err != nil {
		current.Failure = codeFailure("authority_observe", err)
		if !retryReviewRead(err) {
			current.InspectionControl = 0
		}
		return errors.Join(err, r.save())
	}
	// The sealed submission owns the next dispatch. This never starts a
	// worker or admits a delivery without the normal proof checks.
	current.Failure, current.InspectionControl = nil, 0
	r.record.Phase, r.record.Error = "running", ""
	return r.save()
}
