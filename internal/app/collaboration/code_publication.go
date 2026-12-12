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

type PublishInput struct {
	ExpectedHead codeapi.VersionRef `json:"expected_head"`
}

// Publications retain each original author request, including uncertain writes.
// Their private host evidence never enters ExecutionView.
type CodePublication struct {
	Assignment Assignment
	Bindings   codeapi.Bindings
	BindingID  string
	Revision   uint64
	Request    codeapi.PublishRequest
	State      string
	Receipt    *codeapi.Publication
	Failure    *codeapi.Failure
}
type PublicationView struct {
	RequestID    string               `json:"request_id"`
	ExpectedHead codeapi.VersionRef   `json:"expected_head"`
	State        string               `json:"state"`
	Receipt      *codeapi.Publication `json:"receipt,omitempty"`
	Failure      *codeapi.Failure     `json:"failure,omitempty"`
}

func (e Execution) publicationViews() []PublicationView {
	var out []PublicationView
	for _, p := range e.CodePublications {
		out = append(out, PublicationView{p.Request.RequestID, p.Request.ExpectedHead, p.State, p.Receipt, p.Failure})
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
	r.record.CodePublications = append(r.record.CodePublications, p)
	if err := r.save(); err != nil {
		r.mu.Unlock()
		return err
	}
	return r.publicationIO(ctx, len(r.record.CodePublications)-1, false) // consumes mu
}

// Caller owns mu. Intent persistence precedes native invocation. Once an intent
// exists, every recovery is InspectPublication, including after a failed save.
func (r *Runner) publicationIO(ctx context.Context, index int, inspect bool) error {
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
	if !inspect && r.host.CheckTechnical != nil {
		if check := r.host.CheckTechnical(); check != nil {
			err = errors.Join(codeapi.ErrNotApplied, check)
		}
	}
	if !inspect && err == nil {
		if check := r.checkCodeWriteAdmission(use, control); check != nil {
			err = errors.Join(codeapi.ErrNotApplied, check)
		}
	}
	if err == nil {
		if inspect {
			receipt, err = r.host.Code.Repository.InspectPublication(use, p.Request)
		} else {
			receipt, err = r.host.Code.Repository.Publish(use, p.Request)
		}
	}
	if err == nil && (receipt.RequestID != p.Request.RequestID || receipt.Head.Branch != p.Request.Branch || receipt.Head.Version.Repository != p.Request.Branch.Repository || !codeText(receipt.Head.Version.ID) || !freshCode(receipt.ObservedAt)) {
		err = codeapi.ErrConflict
	}
	if err == nil && p.Receipt != nil && p.Receipt.Head != receipt.Head {
		// A later observation cannot rewrite the version of an already saved
		// publication. New author versions require a separate durable intent.
		err = codeapi.ErrConflict
	}
	confirmed := err == nil
	stage := "publication_inspect"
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
	current.Failure = codeFailure(stage, err)
	if err != nil {
		if confirmed {
			if !r.record.StopRequested && !r.record.Paused {
				r.record.Phase = "blocked"
			}
			r.record.Error = "code_execution_requires_reconciliation"
			if saveErr := r.save(); saveErr != nil {
				current.Receipt, current.State = nil, "unknown"
				current.Failure = codeFailure("receipt_save", saveErr)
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
		current.Failure = codeFailure("receipt_save", err)
		return publicationUnknown(p.Request.RequestID, err)
	}
	return nil
}

// Shared by publication and Review immediately before native writing. Caller
// owns the code I/O slot but holds neither mu nor controlMu. Source/dependency
// reads and original authority observation run unlocked; mu then protects the
// final control-generation check. This never acquires replacement authority.
func (r *Runner) checkCodeWriteAdmission(ctx context.Context, control uint64) error {
	// Submitted work is sealed after original tools settle. Check the exact
	// local version inside the original cancellable I/O slot before any write.
	if _, ok := ctx.Value(deliveryStepKey{}).(deliveryStep); ok {
		if err := r.checkSubmissionWorkspace(ctx); err != nil {
			return err
		}
	}
	facts, err := r.facts.ReadScope(ctx, taskapi.Scope{Root: r.definition.Root, Limit: MaxTasks})
	var task taskapi.Task
	if err == nil {
		task, err = r.codeScopeCheck(facts)
	}
	if err == nil {
		err = r.checkCodeDependencies(task)
	}
	var grant taskapi.AuthorityObservation
	if err == nil {
		grant, err = r.host.Code.Authority.Observe(ctx, taskapi.InspectRequest{Task: r.assignment.Task, ClaimRef: r.Snapshot().Claim})
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err == nil {
		err = r.acceptAuthority(grant)
	}
	if err == nil && (ctx.Err() != nil || r.record.ControlRevision != control || r.record.StopRequested || r.record.Paused || r.externallyPaused.Load() || r.record.ControlPending != "" || r.record.PendingID != "" || r.record.Phase == "blocked") {
		err = codeapi.ErrConflict
	}
	return err
}

func (r *Runner) reconcilePublications(ctx context.Context) error {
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
		if err := r.publicationIO(ctx, i, true); err != nil {
			return err
		}
	}
	return nil
}

func publicationRejection(id string) error {
	return &Diagnostic{Cause: codeapi.ErrConflict, Reason: "code_publication_precondition", Field: "publish", OperationID: id, Outcome: "not_applied", Hint: "No publication was performed. Check the exact local head, original prepared branch, clean full working copy and selected tool. Preserve the rejected receipt; after correcting the prerequisite, read current status and use a new stable intent. Do not reconcile a known pre-write rejection."}
}

func publicationUnknown(id string, cause error) error {
	return &Diagnostic{Cause: cause, Reason: "code_publication_unknown", Field: "publish", OperationID: id, Outcome: "unknown", Hint: "Preserve the original publication ID/body/revision and working copy. Only the operator reconciles this saved intent through read-only inspection; do not republish, replace the intent or resume coding on an uncertain result."}
}
