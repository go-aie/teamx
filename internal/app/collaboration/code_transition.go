package collaboration

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// These bounded records extend the original finish/technical receipts. Native
// request parameters and the original responsibility remain private.
type CodeTransition struct {
	Basis      CodeActionBasis  `json:",omitzero"`
	Claim      taskapi.ClaimRef // Original private generation, persisted separately from the public API request.
	Assignment Assignment
	Bindings   codeapi.Bindings
	BindingID  string
	Request    taskapi.AuthorityTransition
	State      string // planned (no write), pending (inspect only), applied, not_applied
	Failure    *codeapi.Failure
}
type CodeTransitionView struct {
	RequestID string                  `json:"request_id"`
	Action    taskapi.AuthorityAction `json:"action"`
	State     string                  `json:"state"`
	Snapshot  *codeapi.ReviewSnapshot `json:"snapshot,omitempty"`
	Basis     CodeActionBasis         `json:"basis,omitzero"`
	Failure   *codeapi.Failure        `json:"failure,omitempty"`
}

func (e Execution) transitionViews() []CodeTransitionView {
	var out []CodeTransitionView
	for _, v := range e.CodeTransitions {
		out = append(out, CodeTransitionView{string(v.Request.RequestID), v.Request.Action, v.State, v.Request.Review, v.Basis, v.Failure})
	}
	return out
}
func (e Execution) codeTransitionPending() bool {
	for _, v := range e.CodeTransitions {
		if v.State == "planned" || v.State == "pending" {
			return true
		}
	}
	return false
}
func (e Execution) codeTransitionUnknown() bool {
	for _, v := range e.CodeTransitions {
		if v.State == "pending" {
			return true
		}
	}
	return false
}

func (e Execution) reviewHandedOff() bool {
	for i := len(e.CodeTransitions) - 1; i >= 0; i-- {
		v := e.CodeTransitions[i]
		if v.State == "applied" {
			return v.Request.Action == taskapi.EnterReview
		}
	}
	return false
}
func transitionUnknown(id string, cause error) error {
	return &Diagnostic{Cause: errors.Join(codeapi.ErrOutcomeUnknown, cause), Reason: "code_transition_unknown", Field: "operation_id", OperationID: id, Outcome: "unknown", Hint: "Preserve the original finish/request_changes ID and body. The operator reconciles the saved responsibility transition read-only; do not reacquire, replay submit/resume, change the PR or lift pause."}
}
func (r *Runner) transitionMatches(v CodeTransition) bool {
	return r.host.Code != nil && v.Assignment == r.assignment && v.Bindings == r.host.Code.Bindings && v.BindingID == r.host.Code.BindingID && v.Claim == r.record.Claim && v.Request.Task == r.assignment.Task && v.Request.Review != nil && v.Request.Review.Target.Branch == r.reviewTarget()
}
func (r *Runner) addCodeTransition(id string, action taskapi.AuthorityAction) {
	s := *r.record.currentCodeReview()
	if observed := r.record.CodeReviewObservation; observed != nil && s.SameCandidate(observed.Snapshot) {
		s = observed.Snapshot
	}
	r.record.CodeTransitions = append(r.record.CodeTransitions, CodeTransition{Claim: r.record.Claim, Assignment: r.assignment, Bindings: r.host.Code.Bindings, BindingID: r.host.Code.BindingID, Request: taskapi.AuthorityTransition{Task: r.assignment.Task, ClaimRef: r.record.Claim, RequestID: taskapi.RequestID(id), Action: action, Review: &s}, State: "planned"})
}

func (r *Runner) submitCode(ctx context.Context, id, by string, action taskapi.Action, refs ...string) error {
	return r.submitCodeWithBasis(ctx, id, by, action, false, refs...)
}

func (r *Runner) submitCodeWithBasis(ctx context.Context, id, by string, action taskapi.Action, automatic bool, refs ...string) error {
	if action != taskapi.Submit || len(refs) != 2 {
		return codeapi.ErrUnsupported
	}
	r.mu.Lock()
	if r.host.Code == nil || r.host.Code.Reviews == nil {
		r.mu.Unlock()
		return codeapi.ErrUnsupported
	}
	if old, ok := r.record.FinishReceipts[id]; ok {
		if (old.Basis.Kind == "automatic") != automatic || old.By != by || old.Action != action || old.DeliveryID != refs[0] || old.AcceptanceID != refs[1] {
			r.mu.Unlock()
			return taskapi.ErrConflict
		}
		if old.Superseded {
			r.mu.Unlock()
			return ErrSuperseded
		}
		if old.Done {
			r.mu.Unlock()
			return nil
		}
		r.mu.Unlock()
		return r.runCodeTransition(ctx, id, false)
	}
	if !automatic {
		if _, err := r.codeVerifier(by); err != nil {
			r.mu.Unlock()
			return err
		}
	}
	f := FinishReceipt{Basis: r.record.actionBasis(refs[1], automatic, action), By: by, Action: action, DeliveryID: refs[0], AcceptanceID: refs[1]}
	err := r.planCodeSubmitLocked(id, f)
	r.mu.Unlock()
	if err != nil {
		return err
	}
	return r.runCodeTransition(ctx, id, false)
}

// Persist the exact finish and transition together before joining the author.
func (r *Runner) planCodeSubmitLocked(id string, f FinishReceipt) error {
	if err := r.codeTechnicalSafety(id); err != nil {
		return err
	}
	if !codeText(id) || r.record.idUsed(id) || r.record.FinishID != "" || r.record.Phase != "delivery_ready" || r.record.reviewHandedOff() || r.record.TechnicalID != "" || r.record.DeliveryID != f.DeliveryID || r.preparationDone != nil || len(r.record.FinishReceipts) >= 64 || len(r.record.CodeTransitions) >= 128 {
		return codeapi.ErrConflict
	}
	if err := r.record.requireCodeBasis(r.definition, f.Basis, f.AcceptanceID, taskapi.Submit, id); err != nil {
		return err
	}
	next := cloneExecution(r.record)
	if next.FinishReceipts == nil {
		next.FinishReceipts = map[string]FinishReceipt{}
	}
	next.FinishReceipts[id] = f
	next.FinishID = id
	next.FinishAction = f.Action
	r.record = next
	r.addCodeTransition(id, taskapi.EnterReview)
	r.record.CodeTransitions[len(r.record.CodeTransitions)-1].Basis = f.Basis
	return r.save()
}

func (r *Runner) requestCodeChanges(ctx context.Context, id, by string, revision uint64, input TechnicalInput) error {
	r.mu.Lock()
	if r.host.Code == nil || r.host.Code.Reviews == nil {
		r.mu.Unlock()
		return codeapi.ErrUnsupported
	}
	for _, old := range r.record.TechnicalRequests {
		if old.ID != id {
			continue
		}
		if old.Reviewer != by || old.Revision != revision || old.TechnicalInput != input {
			r.mu.Unlock()
			return taskapi.ErrConflict
		}
		pending := r.record.TechnicalPending == id
		r.mu.Unlock()
		if !pending {
			return nil
		}
		return r.resumeCodeTechnical(ctx)
	}
	if _, err := r.codeVerifier(by); err != nil {
		r.mu.Unlock()
		return err
	}
	if err := r.codeTechnicalSafety(id); err != nil {
		r.mu.Unlock()
		return err
	}
	if revision == 0 || revision != r.record.Revision {
		err := revisionRejected(revision, r.record.Revision, id)
		r.mu.Unlock()
		return err
	}
	if !codeText(id) || r.record.idUsed(id) || r.record.TechnicalID != "" || r.preparationDone != nil || r.host.TechnicalReady == nil || r.record.Delivery == nil || r.record.DeliveryID != input.DeliveryID || (r.record.Phase != "delivery_ready" && r.record.Phase != "awaiting_review") || (input.Kind != "verification" && input.Kind != "rework") || !boundedText(input.Summary, 8192) || len(input.QuestionRef) > 512 || strings.ContainsRune(input.QuestionRef, 0) || len(r.record.TechnicalRequests) >= 64 || len(r.record.CodeTransitions) >= 128 {
		r.mu.Unlock()
		return codeapi.ErrConflict
	}
	if input.AcceptanceID == "" && input.QuestionRef == "" && input.AutomaticDeliveryID == "" {
		r.mu.Unlock()
		hint := "Save the actual independent checks with collaboration acceptance on this exact delivery (changes_requested or needs_verification), then reference its acceptance_id. An original published question_ref is also valid."
		if automaticTask(r.definition, r.record) {
			hint = "For an ordinary automatic subtask use the exact current automatic_delivery_id or an original published question_ref."
		}
		return rejected(codeapi.ErrConflict, "technical_basis_required", "request_changes", hint+" No request or native write was saved.", id)
	}
	if input.AutomaticDeliveryID != "" && !automaticTask(r.definition, r.record) {
		r.mu.Unlock()
		return rejected(codeapi.ErrConflict, "automatic_delivery_not_allowed", "request_changes.automatic_delivery_id", "automatic_delivery_id is only for ordinary auto subtasks. This Assignment requires independent review (lead_review or final integration). Save the actual changes_requested/needs_verification technical conclusion on this exact delivery, then reference its acceptance_id, or use an original published question_ref. This request saved no intent or native write; correct this not_applied input, not operator reconciliation.", id)
	}
	if input.AutomaticDeliveryID != "" && (input.AutomaticDeliveryID != r.record.DeliveryID || input.AcceptanceID != "" || input.QuestionRef != "") {
		r.mu.Unlock()
		return rejected(codeapi.ErrConflict, "automatic_delivery_invalid", "request_changes.automatic_delivery_id", "Use only the exact current automatic delivery_id, without acceptance_id or question_ref. This request saved no intent; preserve any previously saved original operation separately.", id)
	}
	if input.AcceptanceID != "" {
		a := r.record.currentAcceptance()
		if a == nil || a.ID != input.AcceptanceID {
			r.mu.Unlock()
			return rejected(codeapi.ErrConflict, ReasonAcceptanceStale, "request_changes.acceptance_id", acceptanceNext, id)
		}
	}
	before := cloneExecution(r.record)
	use, finish, err := r.codeInspection(ctx)
	if err != nil {
		r.mu.Unlock()
		return err
	}
	action := taskapi.EditCode
	if before.reviewHandedOff() {
		action = taskapi.ResumeEditing
	}
	r.mu.Unlock()
	observed, grant, err := r.inspectCodeCandidate(use, before, action)
	r.mu.Lock()
	canceled := use.Err()
	finish()
	if err != nil {
		if errors.Is(err, codeapi.ErrConflict) || errors.Is(err, taskapi.ErrOwnershipLost) {
			r.record.AcceptanceEpoch++
			if saveErr := r.save(); saveErr != nil {
				err = saveErr
			}
		}
		r.mu.Unlock()
		return err
	}
	if canceled != nil {
		r.mu.Unlock()
		return canceled
	}
	if r.record.ControlRevision != before.ControlRevision || r.record.DeliveryID != before.DeliveryID || r.record.AcceptanceEpoch != before.AcceptanceEpoch {
		r.mu.Unlock()
		return codeapi.ErrConflict
	}
	if err = r.codeTechnicalSafety(id); err != nil {
		r.mu.Unlock()
		return err
	}
	if err = r.acceptAuthority(grant); err != nil {
		r.mu.Unlock()
		return err
	}
	r.record.CodeReviewObservation = &observed
	next := cloneExecution(r.record)
	next.AcceptanceEpoch++
	next.AcceptedBy = ""
	next.TechnicalID = id
	next.TechnicalPending = id
	next.TechnicalBaseline, next.TechnicalAttempts = nil, 0
	next.TechnicalRequests = append(next.TechnicalRequests, TechnicalRequest{TechnicalInput: input, ID: id, Reviewer: by, Revision: revision, CreatedAt: time.Now().UTC()})
	if next.FinishID != "" {
		f := next.FinishReceipts[next.FinishID]
		if !f.Done && (f.NativeStarted || f.FailureStage == "" || !next.LocalSettled) {
			r.mu.Unlock()
			return codeapi.ErrConflict
		}
		f.Superseded = true
		next.FinishReceipts[next.FinishID] = f
		next.FinishID = ""
		next.FinishAction = ""
	}
	r.record = next
	if before.reviewHandedOff() {
		r.addCodeTransition(id, taskapi.ResumeEditing)
	}
	err = r.save()
	r.mu.Unlock()
	if err != nil {
		return err
	}
	return r.resumeCodeTechnical(ctx)
}

// The original I/O slot makes transition/settlement cancellable by pause/stop.
// A pending record is never written again, including a same-ID retry.
func (r *Runner) runCodeTransition(ctx context.Context, id string, inspect bool) error {
	r.mu.Lock()
	index := -1
	for i, v := range r.record.CodeTransitions {
		if string(v.Request.RequestID) == id {
			index = i
			break
		}
	}
	if index < 0 {
		r.mu.Unlock()
		return codeapi.ErrConflict
	}
	v := r.record.CodeTransitions[index]
	v.Request.ClaimRef = v.Claim
	if !r.transitionMatches(v) {
		r.mu.Unlock()
		return codeapi.ErrConflict
	}
	if v.State == "applied" {
		r.mu.Unlock()
		return nil
	}
	if v.State == "not_applied" && !inspect && v.Request.Action == taskapi.EnterReview && !r.record.FinishReceipts[id].NativeStarted && !r.record.FinishReceipts[id].Superseded {
		r.record.CodeTransitions[index].State = "planned"
		v.State = "planned"
	}
	if v.State == "not_applied" {
		r.mu.Unlock()
		return rejected(codeapi.ErrNotApplied, "code_transition_not_applied", "operation_id", "The original transition is proven not applied. Keep its receipt; correct the precondition through the original control path.", id)
	}
	if !inspect && v.State == "pending" {
		r.mu.Unlock()
		return transitionUnknown(id, nil)
	}
	if inspect && v.State == "planned" {
		r.mu.Unlock()
		return nil
	} // no write was issued
	if !inspect {
		if v.Basis.Actor == "service" {
			e := r.record
			f := e.FinishReceipts[id]
			if e.FinishID != id || e.FinishAction != taskapi.Submit || e.Phase != "delivery_ready" || e.Error != "" || e.RecoveryFailure != nil || e.RenewalFailure != nil ||
				f.NativeStarted || f.Done || f.Superseded || f.By != "" || f.Basis != v.Basis || f.Action != taskapi.Submit || f.DeliveryID != e.DeliveryID ||
				!e.validServiceReceipt(id, f) || e.requireCodeBasis(r.definition, v.Basis, f.AcceptanceID, taskapi.Submit, id) != nil {
				r.mu.Unlock()
				return codeapi.ErrConflict
			}
		}
		if err := r.technicalSafety(id); err != nil {
			r.mu.Unlock()
			return err
		}
	}
	before := cloneExecution(r.record)
	use, finish, err := r.codeInspection(ctx)
	if err != nil {
		r.mu.Unlock()
		return err
	}
	readFailed := false
	r.mu.Unlock()
	if !inspect {
		// Physically join the author, retaining its WorkContinuation and Session.
		err = r.host.Settle(use)
		if err == nil {
			var grant taskapi.AuthorityObservation
			var observed codeapi.ReviewObservation
			observed, grant, err = r.inspectCodeCandidate(use, before, v.Request.Action)
			r.mu.Lock()
			r.record.LocalSettled = true
			if err != nil && (v.Basis.Actor == "service" || v.Basis.Kind == "automatic") && before.ControlRevision == r.record.ControlRevision {
				readFailed = r.retryHandoffRead(v, "transition_preflight", err)
			}
			if err == nil {
				r.record.CodeReviewObservation = &observed
			}
			if err == nil {
				err = r.acceptAuthority(grant)
			}
			if err == nil {
				err = r.technicalSafety(id)
			}
			if err == nil && (use.Err() != nil || r.record.ControlRevision != before.ControlRevision || r.record.DeliveryID != before.DeliveryID) {
				err = codeapi.ErrConflict
			}
			if err == nil && v.Request.Action == taskapi.EnterReview {
				f := before.FinishReceipts[id]
				err = r.record.requireCodeBasis(r.definition, v.Basis, f.AcceptanceID, taskapi.Submit, id)
				if err != nil && v.Basis.Actor == "service" && before.AcceptanceEpoch == r.record.AcceptanceEpoch && r.record.currentAcceptance() == nil && v.Request.Review.Target.Version != observed.Snapshot.Target.Version {
					err = &codeapi.OperationError{Failure: codeapi.Failure{Stage: "transition_preflight", Reason: "target_input_changed"}, Cause: err}
				}
			}
			if err == nil {
				r.record.LocalSettled = true
				r.record.CodeTransitions[index].State = "pending"
				if v.Request.Action == taskapi.EnterReview {
					f := r.record.FinishReceipts[id]
					f.NativeStarted = true
					r.record.FinishReceipts[id] = f
				}
				err = r.save()
				if err == nil && v.Request.Action == taskapi.EnterReview {
					r.activeFinish.Store(&nativeWriteCall{id, r.record.Revision, use})
				}
			}
			r.mu.Unlock()
		}
	}
	var grant taskapi.AuthorityObservation
	called := false
	if err == nil {
		called = true
		if inspect {
			grant, err = r.host.Code.Authority.InspectTransition(use, v.Request)
		} else {
			grant, err = r.host.Code.Authority.Transition(use, v.Request)
			r.activeFinish.Store(nil)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	defer finish()
	// A successful exact-request transition inspection proves the operation.
	// Current authority controls subsequent work, not that historical outcome.
	if err == nil && (grant.Task != v.Request.Task || grant.ClaimRef != v.Claim || !freshCode(grant.ObservedAt)) {
		err = taskapi.ErrInvalidResponse
	}
	var authorityErr error
	if err == nil {
		required := taskapi.EditCode
		if v.Request.Action == taskapi.EnterReview {
			required = taskapi.ResumeEditing
		}
		if !grant.Allows(required, time.Now()) || v.Request.Action == taskapi.EnterReview && grant.Allows(taskapi.EditCode, time.Now()) {
			authorityErr = taskapi.ErrOwnershipLost
		} else {
			authorityErr = r.acceptAuthority(grant)
		}
	}
	if err != nil {
		stage := "authority_transition"
		if !called {
			stage = "transition_preflight"
		} else if inspect {
			stage = "transition_inspection"
		}
		r.record.CodeTransitions[index].Failure = codeFailure(stage, err)
		if !called && !readFailed && !(v.Basis.Actor == "service" && before.ControlRevision != r.record.ControlRevision) {
			r.record.CodeTransitions[index].State = "not_applied"
			if v.Request.Action == taskapi.EnterReview {
				f := r.record.FinishReceipts[id]
				f.NativeStarted = false
				f.FailureStage = "preflight"
				r.record.FinishReceipts[id] = f
			}
		}
		// A negative receipt resolves the pending write, never the delivery.
		// Keep the exact request for a later turn with fresh admission checks.
		notApplied := called && errors.Is(err, codeapi.ErrNotApplied)
		resolved := notApplied && v.Request.Action == taskapi.EnterReview
		if notApplied {
			r.record.CodeTransitions[index].State = "not_applied"
		} else if called {
			r.record.CodeTransitions[index].State = "pending"
		}
		if resolved {
			f := r.record.FinishReceipts[id]
			f.NativeStarted = false
			r.record.FinishReceipts[id] = f
			t := &r.record.CodeTransitions[index]
			if inspect {
				t.Failure = nil
			}
			if !r.record.StopRequested && (inspect || r.retryHandoffRead(v, stage, err)) {
				t.State = "planned"
			}
		}
		if saveErr := r.save(); saveErr != nil {
			return saveErr
		}
		if resolved && inspect {
			return nil
		}
		if called && !notApplied {
			return transitionUnknown(id, err)
		}
		return err
	}
	r.codeReadFailures = 0
	previous := cloneExecution(r.record)
	r.record.CodeTransitions[index].State = "applied"
	r.record.CodeTransitions[index].Failure = codeFailure("execution_authority", authorityErr)
	if v.Request.Action == taskapi.EnterReview {
		f := r.record.FinishReceipts[id]
		f.Done = true
		r.record.FinishReceipts[id] = f
		r.record.FinishID = ""
		r.record.FinishAction = ""
	}
	// Native facts are retained even if control won. Late results never start a
	// model or lift a retained pause; explicit continue owns further advancement.
	if authorityErr != nil {
		if grant.Responsibility == taskapi.ResponsibilityEnded || grant.Responsibility == taskapi.ResponsibilityLost {
			r.record.Authority = &grant
		}
		if !r.record.StopRequested {
			r.record.Phase = "blocked"
		}
		r.record.Error = "code_authority_requires_reconciliation"
	} else if !r.record.StopRequested && !r.record.Paused && !r.externallyPaused.Load() && r.record.ControlRevision == before.ControlRevision && !inspect {
		if v.Request.Action == taskapi.EnterReview {
			r.record.Phase = "awaiting_review"
		} else {
			r.record.Phase = "delivery_ready"
		}
	}
	if err = r.save(); err != nil {
		r.record.CodeTransitions[index].State = "pending"
		r.record.FinishReceipts = previous.FinishReceipts
		return transitionUnknown(id, err)
	}
	if !inspect && (use.Err() != nil || r.record.Paused || r.record.StopRequested || r.record.ControlRevision != before.ControlRevision) {
		return codeapi.ErrConflict
	}
	if !inspect && authorityErr != nil {
		return confirmedCodeWrite(id, authorityErr)
	}
	return nil
}

func (r *Runner) reconcileCodeTransitions(ctx context.Context) error {
	snapshot := r.Snapshot()
	for i, v := range snapshot.CodeTransitions {
		if v.State == "planned" && snapshot.StopRequested {
			r.mu.Lock()
			r.record.CodeTransitions[i].State = "not_applied"
			err := r.save()
			r.mu.Unlock()
			if err != nil {
				return err
			}
		}
		if v.State == "pending" {
			if err := r.runCodeTransition(ctx, string(v.Request.RequestID), true); err != nil {
				return err
			}
		}
	}
	return nil
}

var ErrTechnicalBusy = errors.New("technical delivery busy")

func (e Execution) technicalRecovery() bool {
	if !e.acceptsBusinessUpdates() || e.TechnicalPending == "" || e.TechnicalPending != e.TechnicalID || len(e.TechnicalRequests) == 0 || e.TechnicalAttempts >= 3 || e.Error != "" || e.RecoveryFailure != nil || e.RenewalFailure != nil || e.PendingID != "" || e.HasActiveDeliverySubmission() || e.reviewPending() || e.publicationPending() {
		return false
	}
	q := e.TechnicalRequests[len(e.TechnicalRequests)-1]
	return q.ID == e.TechnicalPending && q.DeliveryID == e.DeliveryID && q.Kind == "rework" && e.Delivery != nil
}

func (r *Runner) resumeCodeTechnical(ctx context.Context) error {
	r.technicalMu.Lock()
	defer r.technicalMu.Unlock()
	return r.continueTechnical(ctx, false)
}

func (r *Runner) advanceTechnical(ctx context.Context, id string) error {
	if !r.technicalMu.TryLock() {
		return nil
	}
	defer r.technicalMu.Unlock()
	r.mu.Lock()
	if !r.record.technicalRecovery() || r.record.TechnicalPending != id || r.externallyPaused.Load() || r.preparationDone != nil {
		r.mu.Unlock()
		return nil
	}
	r.mu.Unlock()
	return r.continueTechnical(ctx, true)
}

func (r *Runner) continueTechnical(ctx context.Context, automatic bool) (result error) {
	r.mu.Lock()
	if r.record.TechnicalPending == "" {
		r.mu.Unlock()
		return nil
	}
	if err := r.technicalSafety(r.record.TechnicalPending); err != nil {
		r.mu.Unlock()
		return err
	}
	if len(r.record.TechnicalRequests) == 0 {
		r.mu.Unlock()
		return codeapi.ErrConflict
	}
	q := r.record.TechnicalRequests[len(r.record.TechnicalRequests)-1]
	if q.ID != r.record.TechnicalPending || r.host.TechnicalReady == nil {
		r.mu.Unlock()
		return codeapi.ErrConflict
	}
	defer func() {
		if result == nil || q.Kind != "rework" {
			return
		}
		r.mu.Lock()
		defer r.mu.Unlock()
		if r.record.TechnicalPending != q.ID || r.record.Paused || r.record.StopRequested || r.record.ControlPending != "" || r.record.Phase == "blocked" {
			return
		}
		if errors.Is(result, ErrTechnicalBusy) || retryableRead(result) || r.record.codeTransitionUnknown() || r.record.TechnicalBaseline != nil && errors.Is(result, codeapi.ErrOutcomeUnknown) {
			r.record.TechnicalAttempts++
		} else {
			r.record.TechnicalAttempts = 3
		}
		result = errors.Join(result, r.saveFreshness())
	}()
	inspect := false
	needTransition := false
	for _, v := range r.record.CodeTransitions {
		if string(v.Request.RequestID) == q.ID && v.State != "applied" {
			needTransition = true
			inspect = automatic && v.State == "pending"
		}
	}
	r.mu.Unlock()
	if needTransition {
		if err := r.runCodeTransition(ctx, q.ID, inspect); err != nil {
			return err
		}
	}
	r.mu.Lock()
	if r.record.codeTransitionPending() || r.record.reviewHandedOff() || !r.codeAllowed() || r.preparationDone != nil {
		r.mu.Unlock()
		return codeapi.ErrConflict
	}
	before := cloneExecution(r.record)
	use, finish, err := r.codeInspection(ctx)
	if err != nil {
		r.mu.Unlock()
		return err
	}
	r.mu.Unlock()
	_, grant, err := r.inspectCodeCandidate(use, before, taskapi.EditCode)
	r.mu.Lock()
	if err == nil {
		err = r.acceptAuthority(grant)
	}
	if err == nil {
		err = r.technicalSafety(q.ID)
	}
	if err == nil && (use.Err() != nil || r.record.ControlRevision != before.ControlRevision || r.record.TechnicalPending != q.ID) {
		err = codeapi.ErrConflict
	}
	snapshot := cloneExecution(r.record)
	r.mu.Unlock()
	if err == nil && q.Seq == 0 {
		var seq uint64
		seq, err = r.host.TechnicalReady(use, snapshot, q)
		r.mu.Lock()
		if err == nil && seq == 0 {
			err = taskapi.ErrInvalidResponse
		}
		if err == nil {
			// The Room has its own durable, idempotent receipt. If this save
			// fails, leave the same request eligible for receipt lookup only.
			prior := cloneExecution(r.record)
			r.record.TechnicalRequests[len(r.record.TechnicalRequests)-1].Seq = seq
			r.record.TechnicalAttempts = 0
			if err = r.save(); err != nil {
				r.record = prior
				r.publishAdmission()
				err = errors.Join(err, ErrTechnicalBusy)
			}
		}
		r.mu.Unlock()
	}
	var baseline uint64
	if err == nil && before.TechnicalBaseline == nil && r.host.WorkerExecution != nil {
		baseline, err = r.host.WorkerExecution(use)
	}
	r.mu.Lock()
	if err == nil {
		err = r.technicalSafety(q.ID)
	}
	if err == nil && (use.Err() != nil || r.record.ControlRevision != before.ControlRevision || !r.codeAllowed()) {
		err = codeapi.ErrConflict
	}
	if err == nil {
		if r.record.TechnicalBaseline == nil && r.host.WorkerExecution != nil {
			r.record.TechnicalBaseline = &baseline
		}
		r.record.Phase = "running"
		r.record.Waiting = ""
		r.record.LocalSettled = false
		err = r.save()
	}
	// Serialize Start with the original control owner. Release the cancellable
	// slot first so pause can join it; then recheck its durable control revision.
	finish()
	r.mu.Unlock()
	if err != nil {
		return err
	}
	r.controlMu.Lock()
	defer r.controlMu.Unlock()
	r.mu.Lock()
	if r.record.TechnicalPending != q.ID || r.record.ControlRevision != before.ControlRevision || !r.active() || !r.codeAllowed() {
		r.mu.Unlock()
		return codeapi.ErrConflict
	}
	saved := r.record.TechnicalBaseline
	r.mu.Unlock()
	started := false
	if saved != nil {
		if r.host.WorkerExecution == nil {
			return codeapi.ErrConflict
		}
		current, check := r.host.WorkerExecution(ctx)
		if check != nil {
			return check
		}
		if current < *saved {
			return codeapi.ErrConflict
		}
		started = current > *saved
	}
	if !started {
		if err = r.host.Start(ctx); err != nil {
			return err
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.record.TechnicalPending = ""
	r.record.TechnicalBaseline = nil
	r.record.TechnicalAttempts = 0
	if err = r.save(); err != nil {
		r.record.TechnicalPending = q.ID
		r.record.TechnicalBaseline = saved
	}
	return err
}
