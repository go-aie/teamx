package collaboration

import (
	"cmp"
	"context"
	"errors"
	"reflect"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/identity"
)

type PublishInput struct {
	ExpectedHead codeapi.VersionRef `json:"expected_head"`
}

// Publications retain each original author request, including uncertain writes.
// Their private host evidence never enters ExecutionView.
type CodePublication struct {
	ResumePhase  string `json:",omitempty"`
	Control      uint64 `json:",omitempty"`
	Inspections  int    `json:",omitempty"`
	Assignment   Assignment
	Bindings     codeapi.Bindings
	BindingID    string
	Revision     uint64
	Request      codeapi.PublishRequest
	State        string
	Receipt      *codeapi.Publication
	Failure      *codeapi.Failure
	FirstFailure *codeapi.Failure `json:",omitempty"`
}

// Keep the original diagnostic after later inspections replace or clear
// Failure. Only Failure participates in current recovery decisions.
func (p *CodePublication) recordFailure(stage string, err error) {
	next := codeFailure(stage, err)
	p.FirstFailure = cmp.Or(p.FirstFailure, p.Failure, next)
	p.Failure = next
}

type PublicationView struct {
	RequestID    string               `json:"request_id"`
	ExpectedHead codeapi.VersionRef   `json:"expected_head"`
	State        string               `json:"state"`
	Receipt      *codeapi.Publication `json:"receipt,omitempty"`
	Failure      *codeapi.Failure     `json:"failure,omitempty"`
	FirstFailure *codeapi.Failure     `json:"first_failure,omitempty"`
	Inspections  int                  `json:"inspections,omitempty"`
}

func (e Execution) publicationViews() []PublicationView {
	var out []PublicationView
	for _, p := range e.CodePublications {
		out = append(out, PublicationView{
			RequestID: p.Request.RequestID, ExpectedHead: p.Request.ExpectedHead, State: p.State, Receipt: p.Receipt,
			Failure: p.Failure, FirstFailure: p.FirstFailure, Inspections: p.Inspections,
		})
	}
	return out
}
func (e Execution) publicationPending() bool {
	for _, p := range e.CodePublications {
		if p.State != "not_applied" && (p.State != "published" || p.Receipt == nil) {
			return true
		}
	}
	return false
}
func (r *Runner) publicationMatches(p CodePublication) bool {
	c := r.host.Code
	prep := r.record.CodePreparation
	return r.preparationMatches(prep) && prep.Receipt != nil && p.Assignment == r.assignment && p.Bindings == c.Bindings && p.BindingID == c.BindingID && p.Request.Directory == c.Directory && p.Request.Branch == prep.Request.Branch && p.Request.ExpectedHead.Repository == c.Bindings.Repository.Repository && codeText(p.Request.ExpectedHead.ID)
}

// Publish is the reusable publication step. Call without mu or controlMu held.
// It compares original receipts before current admission, saves the exact new
// request under mu, then hands that lock to publicationIO. Maintenance retains
// PendingID; pause/stop cancel and physically join the shared code I/O slot.
func (r *Runner) Publish(ctx context.Context, id string, worker identity.MemberIdentity, revision uint64, input PublishInput) error {
	r.mu.Lock()
	if r.definition.CodePolicy == nil || r.host.Code == nil {
		r.mu.Unlock()
		return codeapi.ErrUnsupported
	}
	if worker != r.assignment.Worker {
		r.mu.Unlock()
		return taskapi.ErrPermissionDenied
	}
	for _, p := range r.record.CodePublications {
		if p.Request.RequestID != id {
			continue
		}
		if p.Revision != revision || p.Request.ExpectedHead != input.ExpectedHead || !r.publicationMatches(p) {
			r.mu.Unlock()
			return codeapi.ErrConflict
		}
		r.mu.Unlock()
		if p.State == "published" && p.Receipt != nil {
			return nil
		}
		if p.State == "not_applied" {
			return publicationRejection(id)
		}
		return publicationUnknown(id, codeapi.ErrOutcomeUnknown)
	}
	if !r.deliveryStepAllowed(ctx, id, "publication") {
		r.mu.Unlock()
		return submissionBusy(id)
	}
	if revision == 0 || revision != r.record.Revision {
		err := codeRevisionRejected(revision, r.record.Revision, id)
		r.mu.Unlock()
		return err
	}
	if !codeText(id) || r.record.operationIDUsed(id) || !r.record.codingPhaseAllowed() || !r.active() || !r.codeAllowed() || r.record.publicationPending() || r.record.reviewPending() || r.record.codeTransitionPending() || r.preparationDone != nil || len(r.record.CodePublications) >= 32 || input.ExpectedHead.Repository != r.host.Code.Bindings.Repository.Repository || !codeText(input.ExpectedHead.ID) || !r.preparationMatches(r.record.CodePreparation) || r.record.CodePreparation.Receipt == nil {
		r.mu.Unlock()
		return codeapi.ErrConflict
	}
	p := CodePublication{Assignment: r.assignment, Bindings: r.host.Code.Bindings, BindingID: r.host.Code.BindingID, Revision: revision, State: "pending", Request: codeapi.PublishRequest{RequestID: id, Directory: r.host.Code.Directory, Branch: r.record.CodePreparation.Request.Branch, ExpectedHead: input.ExpectedHead}}
	if s := r.record.activeDeliverySubmission(); s != nil && s.PublicationID == id {
		p.ResumePhase, p.Control = r.record.Phase, r.record.ControlRevision
	}
	r.record.CodePublications = append(r.record.CodePublications, p)
	if err := r.save(); err != nil {
		r.mu.Unlock()
		return err
	}
	return r.publicationIO(ctx, len(r.record.CodePublications)-1, false, false) // consumes mu
}

// Caller owns mu. Intent persistence precedes native invocation. Once an intent
// exists, every recovery is InspectPublication, including after a failed save.
func (r *Runner) publicationIO(ctx context.Context, index int, inspect, automatic bool) error {
	if r.preparationDone != nil || !r.publicationMatches(r.record.CodePublications[index]) {
		r.mu.Unlock()
		return codeapi.ErrConflict
	}
	p := r.record.CodePublications[index]
	control := r.record.ControlRevision
	use, cancel := context.WithTimeout(ctx, 45*time.Second)
	stop := context.AfterFunc(r.ctx, cancel)
	done := make(chan struct{})
	r.preparationCancel, r.preparationDone = cancel, done
	r.mu.Unlock()
	defer func() {
		cancel()
		stop()
		r.mu.Lock()
		r.preparationCancel, r.preparationDone = nil, nil
		close(done)
		r.mu.Unlock()
	}()
	var receipt codeapi.Publication
	var err error
	stage := "publication_inspect"
	if !inspect {
		// Retry only the read-only checks inside the original I/O slot.
		// Once Publish is entered even a timeout must go through inspection.
		for attempt := 0; ; attempt++ {
			if r.host.CheckTechnical != nil {
				if check := r.host.CheckTechnical(); check != nil {
					stage, err = "publication_technical", errors.Join(codeapi.ErrNotApplied, check)
					break
				}
			}
			step, check := r.codeWriteAdmission(use, control)
			if check == nil {
				break
			}
			if attempt > 0 || use.Err() != nil || !retryableRead(check) || errors.Is(check, context.Canceled) {
				stage, err = "publication_"+step, errors.Join(codeapi.ErrNotApplied, check)
				break
			}
		}
	}
	if err == nil {
		if automatic && p.State == "published" {
			receipt = *p.Receipt
		} else if inspect {
			receipt, err = r.host.Code.Repository.InspectPublication(use, p.Request)
		} else {
			stage = "publication_write"
			receipt, err = r.host.Code.Repository.Publish(use, p.Request)
		}
	}
	if err == nil && (receipt.RequestID != p.Request.RequestID || receipt.Head.Branch != p.Request.Branch || receipt.Head.Version != p.Request.ExpectedHead || !codeText(receipt.Head.Version.ID) || !(automatic && p.State == "published") && !freshCode(receipt.ObservedAt)) {
		err = codeapi.ErrConflict
	}
	if err == nil && p.Receipt != nil && p.Receipt.Head != receipt.Head {
		// A later observation cannot rewrite the version of an already saved
		// publication. New author versions require a separate durable intent.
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
	current := &r.record.CodePublications[index]
	if !r.publicationMatches(*current) || !reflect.DeepEqual(current.Request, p.Request) {
		return codeapi.ErrConflict
	}
	if automatic {
		return r.finishPublicationCheck(use, index, receipt, err)
	}
	if inspect {
		current.ResumePhase = ""
	}
	if err == nil && !inspect {
		err = r.acceptAuthority(grant)
	}
	if err == nil && !inspect && (use.Err() != nil || r.record.StopRequested || r.record.ControlRevision != control || r.record.PendingID != "" || r.record.Paused || r.externallyPaused.Load() || r.record.Phase == "blocked") {
		stage = "execution_control"
		err = codeapi.ErrOutcomeUnknown
	}
	if confirmed {
		current.Receipt, current.State = &receipt, "published"
	}
	current.recordFailure(stage, err)
	if err != nil {
		if confirmed {
			if !retryablePublication(err) || r.record.Phase == "blocked" || r.record.Error != "" {
				current.ResumePhase = ""
			}
			if !r.record.StopRequested && !r.record.Paused {
				r.record.Phase = "blocked"
			}
			r.record.Error = "code_execution_requires_reconciliation"
			if saveErr := r.save(); saveErr != nil {
				current.Receipt, current.State = nil, "unknown"
				current.recordFailure("receipt_save", saveErr)
				return saveErr
			}
			return confirmedCodeWrite(p.Request.RequestID, err)
		}
		if errors.Is(err, codeapi.ErrNotApplied) {
			current.State = "not_applied"
			if saveErr := r.save(); saveErr != nil {
				return saveErr
			}
			if inspect {
				return nil
			}
			return publicationRejection(p.Request.RequestID)
		}
		current.State = "unknown"
		if errors.Is(err, codeapi.ErrConflict) {
			current.State = "blocked"
		}
		if !inspectablePublication(err) || r.record.Phase == "blocked" || r.record.Error != "" {
			current.ResumePhase = ""
		}
		r.record.Error = "code_publication_requires_reconciliation"
		if !r.record.StopRequested {
			r.record.Phase = "blocked"
		}
		_ = r.save()
		return publicationUnknown(p.Request.RequestID, err)
	}
	if r.record.Error == "code_publication_requires_reconciliation" {
		r.record.Error = ""
	}
	if err = r.save(); err != nil {
		current.Receipt, current.State = nil, "unknown"
		current.recordFailure("receipt_save", err)
		return publicationUnknown(p.Request.RequestID, err)
	}
	return nil
}

// Shared by publication and Review immediately before native writing. Caller
// owns the code I/O slot but holds neither mu nor controlMu. Source/dependency
// reads and original authority observation run unlocked; mu then protects the
// final control-generation check. This never acquires replacement authority.
func (r *Runner) checkCodeWriteAdmission(ctx context.Context, control uint64) error {
	_, err := r.codeWriteAdmission(ctx, control)
	return err
}

func (r *Runner) codeWriteAdmission(ctx context.Context, control uint64) (string, error) {
	// Submitted work is sealed after original tools settle. Check the exact
	// local version inside the original cancellable I/O slot before any write.
	if _, ok := ctx.Value(deliveryStepKey{}).(deliveryStep); ok {
		if err := r.checkSubmissionWorkspace(ctx); err != nil {
			return "workspace", err
		}
	}
	facts, err := r.facts.ReadScope(ctx, taskapi.Scope{Root: r.definition.Root, Limit: MaxTasks})
	step := "scope"
	var task taskapi.Task
	if err == nil {
		task, err = r.codeScopeCheck(facts)
	}
	if err == nil {
		err = r.checkCodeDependencies(task)
	}
	var grant taskapi.AuthorityObservation
	if err == nil {
		step = "authority"
		grant, err = r.host.Code.Authority.Observe(ctx, taskapi.InspectRequest{Task: r.assignment.Task, ClaimRef: r.Snapshot().Claim})
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err == nil {
		err = r.acceptAuthority(grant)
	}
	if err == nil && (ctx.Err() != nil || r.record.ControlRevision != control || r.record.StopRequested || r.record.Paused || r.externallyPaused.Load() || r.record.ControlPending != "" || r.record.PendingID != "" || r.record.Phase == "blocked") {
		step = "control"
		err = codeapi.ErrConflict
	}
	if err == nil && !r.codeAllowed() {
		return "authority", taskapi.ErrPermissionDenied
	}
	return step, err
}

func (r *Runner) reconcilePublications(ctx context.Context) error {
	if err := r.reconcileCommit(ctx); err != nil {
		return err
	}
	r.mu.Lock()
	count := len(r.record.CodePublications)
	latest := -1
	for i, p := range r.record.CodePublications {
		if p.State != "not_applied" {
			latest = i
		}
	}
	r.mu.Unlock()
	for i := 0; i < count; i++ {
		r.mu.Lock()
		if r.record.CodePublications[i].State == "not_applied" || i != latest && r.record.CodePublications[i].State == "published" {
			valid := r.publicationMatches(r.record.CodePublications[i])
			r.mu.Unlock()
			if !valid {
				return codeapi.ErrConflict
			}
			continue
		}
		if err := r.publicationIO(ctx, i, true, false); err != nil {
			return err
		}
	}
	return nil
}

func publicationRejection(id string) error {
	return &Diagnostic{Cause: codeapi.ErrConflict, Reason: "code_publication_precondition", Field: "publish", OperationID: id, Outcome: "not_applied", Hint: "No publication was performed. Check the exact local head, original prepared branch, clean full working copy and selected tool. Preserve the rejected receipt; after correcting the prerequisite, read current status and use a new stable intent. Do not reconcile a known pre-write rejection."}
}

func publicationUnknown(id string, cause error) error {
	return &Diagnostic{Cause: cause, Reason: "code_publication_unknown", Field: "publish", OperationID: id, Outcome: "unknown", Hint: "Preserve the original publication ID/body/revision and working copy. Follow collaboration status for service or operator read-only inspection; do not republish, replace the intent or resume coding on an uncertain result."}
}

func retryablePublication(err error) bool {
	var op *codeapi.OperationError
	return retryableRead(err) || errors.As(err, &op) && (op.Reason == "timeout" || op.Reason == "unavailable")
}

// Unknown is eligible for a read of the original write only, never for
// resuming a confirmed publication after an inconclusive authority check.
func inspectablePublication(err error) bool {
	return retryablePublication(err) || errors.Is(err, codeapi.ErrOutcomeUnknown)
}

// Only the service's original submission may undo its own publication block.
func (e Execution) publicationCheckIndex() int {
	if e.Phase != "blocked" || e.Paused || e.StopRequested || e.ControlPending != "" || e.PendingID != "" || e.LocalSettled || e.RecoveryFailure != nil || e.RenewalFailure != nil || e.reviewPending() || e.codeTransitionPending() {
		return -1
	}
	s := e.activeDeliverySubmission()
	if s == nil || s.TechnicalID != e.TechnicalID || s.supersedes() != e.DeliveryID || s.Author != e.Assignment.Worker {
		return -1
	}
	for i, p := range e.CodePublications {
		if p.Request.RequestID != s.PublicationID || p.Request.ExpectedHead.ID != s.report().Commit || p.Control != e.ControlRevision || p.Inspections >= 3 || p.Failure == nil {
			continue
		}
		if p.ResumePhase != "running" && p.ResumePhase != "waiting" && p.ResumePhase != "needs_attention" {
			continue
		}
		// An unknown write may only trigger inspection of this exact intent.
		// It never substitutes for a positive receipt or a fresh grant.
		transient := p.Failure.Reason == "timeout" || p.Failure.Reason == "unavailable"
		if p.State == "unknown" && p.Receipt == nil && e.Error == "code_publication_requires_reconciliation" && (transient || p.Failure.Reason == "outcome_unknown") {
			return i
		}
		if transient && p.State == "published" && p.Receipt != nil && e.Error == "code_execution_requires_reconciliation" && p.Failure.Stage == "authority_observe" {
			return i
		}
	}
	return -1
}

// Keep the shared inspection slot until both the receipt and authority settle.
// Caller holds mu. Never replay land, even if the second read fails.
func (r *Runner) finishPublicationCheck(ctx context.Context, i int, receipt codeapi.Publication, err error) error {
	p := &r.record.CodePublications[i]
	p.Inspections++
	if err != nil && !errors.Is(err, codeapi.ErrNotApplied) {
		p.recordFailure("publication_inspect", err)
		if !inspectablePublication(err) {
			p.ResumePhase = ""
		}
		return errors.Join(err, r.save())
	}
	if err == nil {
		p.State, p.Receipt = "published", &receipt
	} else {
		p.State = "not_applied"
	}
	if r.record.ControlRevision != p.Control || r.record.Paused || r.record.StopRequested || r.externallyPaused.Load() || r.record.ControlPending != "" ||
		r.record.Phase != "blocked" || r.record.LocalSettled || r.record.RecoveryFailure != nil || r.record.RenewalFailure != nil ||
		(r.record.Error != "code_publication_requires_reconciliation" && r.record.Error != "code_execution_requires_reconciliation") {
		p.ResumePhase = ""
		return r.save()
	}
	r.record.Error = "code_execution_requires_reconciliation"
	p.Failure = &codeapi.Failure{Stage: "authority_observe", Reason: "unavailable"}
	if err = r.save(); err != nil {
		return err
	}
	before := cloneExecution(r.record)
	r.mu.Unlock()
	if r.host.CheckTechnical != nil {
		err = r.host.CheckTechnical()
	}
	if err == nil && r.host.CheckDeliverySubmission != nil {
		err = r.host.CheckDeliverySubmission(ctx, before)
	}
	if err == nil && before.CodePublications[i].State == "published" {
		err = r.checkSubmissionWorkspace(ctx)
	}
	var grant taskapi.AuthorityObservation
	if err == nil {
		grant, err = r.host.Code.Authority.Observe(ctx, taskapi.InspectRequest{Task: r.assignment.Task, ClaimRef: before.Claim})
	}
	r.mu.Lock()
	p = &r.record.CodePublications[i]
	e := r.record
	if e.ControlRevision != before.ControlRevision || e.ControlPending != "" || e.Paused || e.StopRequested || r.externallyPaused.Load() || e.Error != before.Error || e.Phase != "blocked" || e.PendingID != "" || e.RecoveryFailure != nil || e.RenewalFailure != nil || e.LocalSettled || e.DeliveryID != before.DeliveryID || e.TechnicalID != before.TechnicalID || !r.publicationMatches(*p) {
		return codeapi.ErrConflict
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil {
		err = r.acceptAuthority(grant)
	}
	if err == nil && !r.codeAllowed() {
		err = taskapi.ErrOwnershipLost
	}
	if err != nil {
		p.recordFailure("authority_observe", err)
		if !retryablePublication(err) {
			p.ResumePhase = ""
		}
		return errors.Join(err, r.save())
	}
	r.record.Phase, r.record.Error = p.ResumePhase, ""
	p.ResumePhase, p.Failure = "", nil
	return r.save()
}
