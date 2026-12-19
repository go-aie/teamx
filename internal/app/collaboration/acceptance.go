package collaboration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/identity"
)

var (
	ErrCapacity   = errors.New("collaboration_execution_capacity")
	ErrSuperseded = errors.New("collaboration_finish_superseded")
)

// Evidence describes what the reviewer actually checked. External references
// are reviewer supplied; their presence is not a managed tool execution receipt.
type AcceptanceCheck struct {
	TargetInput bool     `json:"target_input,omitempty"` // This check also depends on the observed target tip.
	Commit      string   `json:"commit"`
	Description string   `json:"description"`
	Result      string   `json:"result"` // passed, failed, pending
	Source      string   `json:"source"` // author_report, independent_execution, manual
	Executor    string   `json:"executor"`
	Evidence    []string `json:"evidence"`
	Required    bool     `json:"required"`
}
type AcceptanceResolution struct {
	Index    int      `json:"index"` // zero-based original Unverified index
	Original string   `json:"original"`
	Outcome  string   `json:"outcome"` // verified, out_of_scope, review_pending
	Reason   string   `json:"reason"`
	Evidence []string `json:"evidence"`
}
type AcceptanceInput struct {
	Subject        *codeapi.VerificationSubject `json:"subject,omitempty"`
	DeliveryID     string                       `json:"delivery_id"`
	DeliveryDigest string                       `json:"delivery_digest"`
	Decision       string                       `json:"decision"`
	Checks         []AcceptanceCheck            `json:"checks"`
	Resolutions    []AcceptanceResolution       `json:"resolutions,omitempty"`
	Summary        string                       `json:"summary"`
}
type Acceptance struct {
	AcceptanceInput
	Verifier  *identity.MemberIdentity `json:"verifier,omitempty"`
	ID        string                   `json:"id"`
	Reviewer  string                   `json:"reviewer"`
	CreatedAt time.Time                `json:"created_at"`
	Epoch     uint64                   `json:"epoch"`
	Revision  uint64                   `json:"revision"`
}
type DeliveryVersion struct {
	Author     identity.MemberIdentity `json:"author"`
	ID         string                  `json:"id"`
	Delivery   taskapi.Delivery        `json:"delivery"`
	Supersedes string                  `json:"supersedes_delivery_id,omitempty"`
	RecordedBy string                  `json:"recorded_by,omitempty"`
	CreatedAt  time.Time               `json:"created_at"`
	Revision   uint64                  `json:"revision,omitempty"`
}
type TechnicalInput struct {
	// Automatic failures may reference the exact delivery without inventing an acceptance.
	AutomaticDeliveryID string `json:"automatic_delivery_id,omitempty"`
	DeliveryID          string `json:"delivery_id"`
	AcceptanceID        string `json:"acceptance_id,omitempty"`
	QuestionRef         string `json:"question_ref,omitempty"`
	Kind                string `json:"kind"` // verification, rework
	Summary             string `json:"summary"`
}
type TechnicalRequest struct {
	TechnicalInput
	ID        string    `json:"id"`
	Reviewer  string    `json:"reviewer"`
	CreatedAt time.Time `json:"created_at"`
	Revision  uint64    `json:"revision"`
	Seq       uint64    `json:"seq,omitempty"`
}
type FinishReceipt struct {
	Basis          CodeActionBasis `json:"basis,omitzero"`
	ResultVerified bool            `json:"result_verified,omitempty"`
	By             string          `json:"by"`
	Action         taskapi.Action  `json:"action"`
	DeliveryID     string          `json:"delivery_id"`
	AcceptanceID   string          `json:"acceptance_id"`
	NativeStarted  bool            `json:"native_started"`
	FailureStage   string          `json:"failure_stage,omitempty"`
	Superseded     bool            `json:"superseded"`
	Done           bool            `json:"done"`
}

func DeliveryDigest(task taskapi.TaskRef, d *taskapi.Delivery) string {
	if d == nil {
		return ""
	}
	b, _ := json.Marshal(struct {
		Task     taskapi.TaskRef
		Delivery taskapi.Delivery
	}{task, canonicalDelivery(*d)})
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func (e Execution) deliveryVersions() []DeliveryVersion {
	if len(e.DeliveryVersions) == 0 && e.Delivery != nil {
		return []DeliveryVersion{{ID: e.DeliveryID, Delivery: *e.Delivery, Author: e.Assignment.Worker, CreatedAt: e.DeliveryAt}}
	}
	return e.DeliveryVersions
}
func (e Execution) idUsed(id string) bool {
	return e.submissionIDUsed(id) || e.operationIDUsed(id)
}
func (e Execution) operationIDUsed(id string) bool {
	if e.FinalAuthorization != nil && e.FinalAuthorization.ID == id {
		return true
	}
	for _, m := range e.CodeMerges {
		if m.Request.RequestID == id {
			return true
		}
	}
	for _, v := range e.CodeTransitions {
		if string(v.Request.RequestID) == id {
			return true
		}
	}
	for _, v := range e.CodeReviews {
		if v.Request.RequestID == id {
			return true
		}
	}
	for _, p := range e.CodePublications {
		if p.Request.RequestID == id {
			return true
		}
	}
	if e.CodePreparation != nil && id == e.CodePreparation.Request.RequestID {
		return true
	}
	if id == e.StartID || id == e.StopID || id == e.DeliveryID || id == e.FinishID {
		return true
	}
	if _, ok := e.ProgressReceipts[id]; ok {
		return true
	}
	if _, ok := e.ControlReceipts[id]; ok {
		return true
	}
	if _, ok := e.FinishReceipts[id]; ok {
		return true
	}
	for _, d := range e.deliveryVersions() {
		if d.ID == id {
			return true
		}
	}
	for _, a := range e.Acceptances {
		if a.ID == id {
			return true
		}
	}
	for _, q := range e.TechnicalRequests {
		if q.ID == id {
			return true
		}
	}
	return false
}
func boundedText(s string, max int) bool {
	return strings.TrimSpace(s) != "" && len(s) <= max && !strings.ContainsRune(s, 0)
}
func boundedList(xs []string, max int, required bool) bool {
	if len(xs) > max || required && len(xs) == 0 {
		return false
	}
	for _, s := range xs {
		if !boundedText(s, 4096) {
			return false
		}
	}
	return true
}

// Leave space for the Room identity envelope and store metadata. Check before
// publication, cancellation or native writes; historical records are never cut.
func executionCapacity(e Execution) error {
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	if len(b) > (8<<20)-(64<<10) {
		return ErrCapacity
	}
	return nil
}
func (r *Runner) commitTechnical(e Execution) error {
	if err := executionCapacity(e); err != nil {
		return err
	}
	r.record = cloneExecution(e)
	return r.save()
}
func canonicalAcceptance(a AcceptanceInput) AcceptanceInput {
	if len(a.Resolutions) == 0 {
		a.Resolutions = nil
	}
	if len(a.Checks) == 0 {
		a.Checks = nil
	}
	return a
}
func (e Execution) currentAcceptance() *Acceptance {
	if e.TechnicalID != "" {
		return nil
	}
	for i := len(e.Acceptances) - 1; i >= 0; i-- {
		a := e.Acceptances[i]
		if a.DeliveryID == e.DeliveryID && a.DeliveryDigest == DeliveryDigest(e.Assignment.Task, e.Delivery) && a.Epoch == e.AcceptanceEpoch && e.acceptanceCandidateMatches(a) {
			return &a
		}
	}
	return nil
}
func (e Execution) acceptanceAllows(id string, action taskapi.Action) bool {
	a := e.currentAcceptance()
	if a != nil && a.Subject != nil && action == taskapi.CloseCompleted {
		return a.ID == id && a.Subject.Stage == codeapi.VerifyResult && a.Decision == "accepted"
	}
	return a != nil && a.ID == id && (action == taskapi.CloseCompleted && a.Decision == "accepted" || action == taskapi.Submit && a.Decision == "ready_for_review")
}
func validateAcceptance(a AcceptanceInput, e Execution) error {
	if e.Delivery == nil || a.DeliveryID != e.DeliveryID {
		return rejected(taskapi.ErrInvalid, ReasonDeliveryMismatch, "acceptance.delivery_id", acceptanceNext, "")
	}
	if a.DeliveryDigest != DeliveryDigest(e.Assignment.Task, e.Delivery) {
		return rejected(taskapi.ErrInvalid, ReasonDeliveryMismatch, "acceptance.delivery_digest", acceptanceNext, "")
	}
	if !slices.Contains([]string{"accepted", "ready_for_review", "needs_verification", "changes_requested"}, a.Decision) {
		return rejected(taskapi.ErrInvalid, ReasonAcceptanceDecision, "acceptance.decision", "Use an evidence-based decision: accepted, ready_for_review, needs_verification or changes_requested. Never promote a decision to bypass incomplete checks.", "")
	}
	if !boundedText(a.Summary, 8192) || len(a.Checks) > 64 || len(a.Resolutions) > 64 {
		return taskapi.ErrInvalid
	}
	final := a.Decision == "accepted" || a.Decision == "ready_for_review"
	if final && a.Subject == nil && (a.Decision == "accepted" && e.Delivery.ReviewID != "" || a.Decision == "ready_for_review" && e.Delivery.ReviewID == "") {
		return rejected(taskapi.ErrConflict, ReasonAcceptanceDecision, "acceptance.decision", "Preserve native independent review: accepted requires no pending native ReviewID; ready_for_review requires the exact native ReviewID. Reassess evidence; do not automatically promote a decision.", "")
	}
	if final && len(a.Checks) == 0 {
		return rejected(taskapi.ErrConflict, ReasonAcceptanceChecks, "acceptance.checks", "A final conclusion needs actual commit-bound checks with evidence; run the required verification or save needs_verification/request_changes instead. Never fabricate evidence.", "")
	}
	passed := false
	for i, c := range a.Checks {
		field := fmt.Sprintf("acceptance.checks[%d]", i)
		expectedCommit := e.Delivery.Commit
		if a.Subject != nil && a.Subject.Stage == codeapi.VerifyResult {
			expectedCommit = a.Subject.Version.ID
		}
		if c.Commit != expectedCommit {
			hint := "Checks must refer to the exact current delivery commit. Read status and verify that version."
			if a.Subject != nil && a.Subject.Stage == codeapi.VerifyResult {
				hint = "Checks must refer to the exact saved merge result. Read the original merge receipt and verify that immutable result version."
			}
			return rejected(taskapi.ErrInvalid, ReasonDeliveryMismatch, field+".commit", hint, "")
		}
		if !boundedText(c.Description, 4096) || !boundedText(c.Executor, 512) || !slices.Contains([]string{"passed", "failed", "pending"}, c.Result) || !slices.Contains([]string{"author_report", "independent_execution", "manual"}, c.Source) || !boundedList(c.Evidence, 16, true) {
			return rejected(taskapi.ErrInvalid, ReasonAcceptanceChecks, field, "Supply a real verifier, allowed result/source and actual evidence for this check. Author reports are not independent execution.", "")
		}
		if c.Result == "passed" {
			passed = true
		}
		if final && (c.Result == "failed" || c.Required && c.Result != "passed") {
			return rejected(taskapi.ErrConflict, ReasonAcceptanceChecks, field+".result", "A failed check or incomplete required check blocks a final conclusion. Perform real supplemental verification or request rework; do not erase or relabel the failure.", "")
		}
		if c.Source == "independent_execution" && (c.Executor == e.Assignment.Worker.AgentID || c.Executor == "agent:"+e.Assignment.Worker.AgentID+"/"+e.Assignment.Worker.MembershipID) {
			return rejected(taskapi.ErrConflict, ReasonAcceptanceChecks, field+".source", "The author's execution is not independent verification. Preserve its actual source and arrange independent checks when required.", "")
		}
	}
	if final && !passed {
		return rejected(taskapi.ErrConflict, ReasonAcceptanceChecks, "acceptance.checks", "No check passed. Obtain real evidence before a final conclusion.", "")
	}
	seen := map[int]bool{}
	for i, v := range a.Resolutions {
		field := fmt.Sprintf("acceptance.resolutions[%d]", i)
		if v.Index < 0 || v.Index >= len(e.Delivery.Unverified) {
			hint := fmt.Sprintf("Resolution index %d is outside delivery.unverified; valid zero-based indices are 0 through %d. Use the bound delivery_id/digest; never derive unresolved items from verification_refs or notes. Do not resubmit this unchanged payload.", v.Index, len(e.Delivery.Unverified)-1)
			if len(e.Delivery.Unverified) == 0 {
				hint = "Current delivery.unverified is empty: resolutions must be empty. verification_refs are author evidence, not unverified requirements. Do not fabricate resolutions or resubmit this unchanged payload; read current status and correct the new intent."
			}
			return rejected(taskapi.ErrInvalid, ReasonAcceptanceChecks, field+".index", hint, "")
		}
		if seen[v.Index] {
			return rejected(taskapi.ErrInvalid, ReasonAcceptanceChecks, field+".index", fmt.Sprintf("delivery.unverified[%d] is already resolved in this request; provide exactly one evidenced resolution per original item. Do not resubmit the duplicate.", v.Index), "")
		}
		if v.Original != e.Delivery.Unverified[v.Index] {
			return rejected(taskapi.ErrInvalid, ReasonAcceptanceChecks, field+".original", fmt.Sprintf("original must exactly match delivery.unverified[%d] for the bound delivery_id/digest. Do not substitute verification_refs, notes or a paraphrase; do not resubmit the unchanged mismatch.", v.Index), "")
		}
		if !boundedText(v.Reason, 4096) || !boundedList(v.Evidence, 16, true) || !slices.Contains([]string{"verified", "out_of_scope", "review_pending"}, v.Outcome) {
			return rejected(taskapi.ErrInvalid, ReasonAcceptanceChecks, field, "Resolve each exact original unverified item once by index and unchanged original text, with a specific reason and actual evidence.", "")
		}
		seen[v.Index] = true
		if final && v.Outcome == "review_pending" && a.Decision != "ready_for_review" {
			return rejected(taskapi.ErrConflict, ReasonAcceptanceChecks, field+".outcome", "A pending native review cannot be accepted as completed; review_pending requires ready_for_review.", "")
		}
	}
	if final && len(seen) != len(e.Delivery.Unverified) {
		d := rejected(taskapi.ErrConflict, ReasonAcceptanceChecks, "acceptance.resolutions", "Resolve the zero-based missing_indices in the bound delivery.unverified with actual evidence and exact original text before resubmitting. Do not repeat the unchanged request; tool enablement or continue is not verification.", "").(*Diagnostic)
		// Valid deliveries contain at most 64 items. Bound diagnostics even for
		// an oversized historical snapshot; never present a partial list as all.
		for index := range e.Delivery.Unverified {
			if !seen[index] {
				if len(d.MissingIndices) == 64 {
					d.Hint += " missing_indices is incomplete (first 64 only); inspect the bound delivery.unverified for all remaining items."
					break
				}
				d.MissingIndices = append(d.MissingIndices, index)
			}
		}
		return d
	}
	return nil
}
func (r *Runner) Accept(ctx context.Context, id, by string, revision uint64, a AcceptanceInput) error {
	if r.definition.CodePolicy != nil {
		return r.acceptCode(ctx, id, by, revision, a)
	}
	if a.Subject != nil {
		return taskapi.ErrInvalid
	}
	a = canonicalAcceptance(a)
	r.mu.Lock()
	if r.record.HasActiveDeliverySubmission() {
		r.mu.Unlock()
		return submissionBusy(id)
	}
	for _, old := range r.record.Acceptances {
		if old.ID == id {
			r.mu.Unlock()
			if old.Reviewer == by && old.Revision == revision && reflect.DeepEqual(canonicalAcceptance(old.AcceptanceInput), a) {
				return nil
			}
			return taskapi.ErrConflict
		}
	}
	r.mu.Unlock()
	if !r.controlMu.TryLock() {
		return r.technicalBusy(id)
	}
	defer r.controlMu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	a = canonicalAcceptance(a)
	for _, old := range r.record.Acceptances {
		if old.ID == id {
			if old.Reviewer == by && old.Revision == revision && reflect.DeepEqual(canonicalAcceptance(old.AcceptanceInput), a) {
				return nil
			}
			return taskapi.ErrConflict
		}
	}
	if err := r.technicalSafety(id); err != nil {
		return err
	}
	if r.record.FinishID != "" {
		return r.savedFinishConflict()
	}

	if revision == 0 || revision != r.record.Revision {
		return revisionRejected(revision, r.record.Revision, id)
	}
	if id == "" || by == "" || r.record.idUsed(id) || !r.active() || r.record.Phase != "delivery_ready" || r.record.TechnicalID != "" {
		return taskapi.ErrConflict
	}
	if len(r.record.Acceptances) >= 64 {
		return ErrCapacity
	}
	if err := validateAcceptance(a, r.record); err != nil {
		var d *Diagnostic
		if errors.As(err, &d) {
			d.OperationID = id
		}
		return err
	}
	next := cloneExecution(r.record)
	next.Acceptances = append(next.Acceptances, Acceptance{AcceptanceInput: a, ID: id, Reviewer: by, Revision: revision, CreatedAt: time.Now().UTC(), Epoch: next.AcceptanceEpoch})
	return r.commitTechnical(next)
}

// checkDeliveryReceipt compares only the saved intent, never current admission.
// Caller holds mu; d is canonical. A matching receipt can re-notify the host,
// but cannot repeat remote inspection or replace the current delivery.
func (e Execution) checkDeliveryReceipt(id, by string, revision uint64, supersedes string, d taskapi.Delivery) (bool, error) {
	for _, old := range e.deliveryVersions() {
		if old.ID == id {
			if old.Supersedes != supersedes || old.RecordedBy != by && old.RecordedBy != "" || old.Revision != revision || !reflect.DeepEqual(canonicalDelivery(old.Delivery), d) {
				return true, taskapi.ErrConflict
			}
			return true, nil
		}
	}
	return false, nil
}

// DeliverRevision is the reusable delivery step. Call without mu or controlMu
// held. Receipt comparison precedes code I/O; after inspection releases the I/O
// slot, controlMu and mu protect revalidation and local delivery persistence.
func (r *Runner) DeliverRevision(ctx context.Context, id, by string, revision uint64, supersedes string, d taskapi.Delivery) error {
	d = canonicalDelivery(d)
	r.mu.Lock()
	if saved, err := r.record.checkDeliveryReceipt(id, by, revision, supersedes, d); saved {
		snapshot := cloneExecution(r.record)
		r.mu.Unlock()
		if err != nil {
			return err
		}
		if id == snapshot.DeliveryID && r.host.DeliveryReady != nil {
			return r.host.DeliveryReady(ctx, snapshot)
		}
		return nil
	}
	if !r.deliveryStepAllowed(ctx, id, "delivery") {
		r.mu.Unlock()
		return submissionBusy(id)
	}
	r.mu.Unlock()
	var proof *codeDeliveryProof
	if r.definition.CodePolicy != nil {
		var err error
		proof, err = r.inspectCodeDelivery(ctx, d)
		if err != nil {
			return err
		}
	}
	if !r.controlMu.TryLock() {
		return r.technicalBusy(id)
	}
	defer r.controlMu.Unlock()
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.saveDeliveryRevision(ctx, id, by, revision, supersedes, d, proof)
}

// Caller holds controlMu and mu, and d is canonical. The inspection proof is
// evidence only: all local admission and exact bindings are checked again.
// No platform I/O occurs here. DeliveryReady follows only a successful save
// (or an exact saved retry); its error does not undo that delivery receipt.
func (r *Runner) saveDeliveryRevision(ctx context.Context, id, by string, revision uint64, supersedes string, d taskapi.Delivery, proof *codeDeliveryProof) error {
	if saved, err := r.record.checkDeliveryReceipt(id, by, revision, supersedes, d); saved {
		if err != nil {
			return err
		}
		if id == r.record.DeliveryID && r.host.DeliveryReady != nil {
			return r.host.DeliveryReady(ctx, r.record)
		}
		return nil
	}
	if err := r.technicalSafety(id); err != nil {
		return err
	}
	if r.record.FinishID != "" {
		return r.savedFinishConflict()
	}

	if r.record.Delivery != nil && (supersedes != r.record.DeliveryID) {
		return rejected(taskapi.ErrConflict, ReasonDeliveryMismatch, "supersedes_delivery_id", "Read status and the admitted technical request; revise only the exact current delivery, preserving old versions.", id)
	}
	if r.record.Delivery != nil && (revision == 0 || revision != r.record.Revision) {
		return revisionRejected(revision, r.record.Revision, id)
	}
	if !r.deliveryStepAllowed(ctx, id, "delivery") {
		return submissionBusy(id)
	}
	if id == "" || r.record.operationIDUsed(id) || !r.active() || r.record.FinishID != "" {
		return taskapi.ErrConflict
	}
	if r.record.Delivery != nil {
		if supersedes != r.record.DeliveryID || revision == 0 || revision != r.record.Revision || r.record.TechnicalID == "" || r.record.TechnicalPending != "" && r.record.TechnicalRequests[len(r.record.TechnicalRequests)-1].Seq == 0 {
			return taskapi.ErrConflict
		}
		for _, q := range r.record.TechnicalRequests {
			if q.ID == r.record.TechnicalID && q.Kind == "rework" && r.record.Delivery.Commit == d.Commit {
				return taskapi.ErrConflict
			}
		}
	} else if supersedes != "" {
		return taskapi.ErrConflict
	}
	if !boundedText(d.Base, 256) || !boundedText(d.Commit, 256) || d.Commit == "HEAD" || !boundedText(d.Branch, 1024) || !boundedList(d.Changes, 256, true) || !boundedList(d.VerificationRefs, 64, true) || !boundedList(d.Unverified, 64, false) || !boundedList(d.Notes, 64, false) || len(d.ReviewID) > 512 || strings.ContainsRune(d.ReviewID, 0) {
		return taskapi.ErrInvalid
	}
	if err := validateAuthorChecks(d, false); err != nil {
		return err
	}
	if len(d.AuthorChecks) != 0 && (r.record.Version < 2 || r.definition.CodePolicy == nil) {
		return taskapi.ErrInvalid
	}
	if d.Base != r.record.Baseline || !slices.Equal(d.Dependencies, r.record.Dependencies) {
		return taskapi.ErrInvalid
	}
	allowed := false
	for _, pattern := range r.definition.BranchScope {
		ok, _ := path.Match(pattern, d.Branch)
		allowed = allowed || ok
	}
	if r.definition.CodePolicy != nil {
		allowed = r.record.CodePreparation != nil && d.Branch == r.record.CodePreparation.Request.Branch.Name && slices.Contains(r.definition.OperationScope, "code-workflow")
	} else {
		allowed = allowed && slices.Contains(r.definition.OperationScope, "publish-task-branch")
	}
	if !allowed {
		return taskapi.ErrPermissionDenied
	}
	if r.definition.CodePolicy != nil {
		if proof == nil {
			return codeapi.ErrConflict
		}
		if err := r.checkCodeDelivery(d, proof); err != nil {
			return err
		}
	} else if d.PublicationID != "" || d.ReviewSnapshot != nil {
		return taskapi.ErrInvalid
	}
	next := cloneExecution(r.record)
	next.DeliveryVersions = next.deliveryVersions()
	if len(next.DeliveryVersions) >= 32 {
		return ErrCapacity
	}
	if s := next.activeDeliverySubmission(); s != nil && s.ID == id {
		s.Proof = nil
	}
	next.DeliveryAt = time.Now().UTC()
	next.DeliveryVersions = append(next.DeliveryVersions, DeliveryVersion{ID: id, Delivery: d, Author: next.Assignment.Worker, Supersedes: supersedes, RecordedBy: by, Revision: revision, CreatedAt: next.DeliveryAt})
	next.DeliveryID = id
	next.Delivery = &d
	next.Verification = nil
	next.AcceptedBy = ""
	next.AcceptanceEpoch++
	next.TechnicalID = ""
	next.Phase = "delivery_ready"
	if err := r.commitTechnical(next); err != nil {
		return err
	}
	if r.host.DeliveryReady != nil {
		return r.host.DeliveryReady(ctx, r.record)
	}
	return nil
}

func (r *Runner) RequestChanges(ctx context.Context, id, by string, revision uint64, input TechnicalInput) error {
	if r.definition.CodePolicy != nil {
		return r.requestCodeChanges(ctx, id, by, revision, input)
	}
	if input.AutomaticDeliveryID != "" {
		return taskapi.ErrInvalid
	}
	r.mu.Lock()
	for _, old := range r.record.TechnicalRequests {
		if old.ID == id && r.record.TechnicalPending != id {
			r.mu.Unlock()
			if old.Reviewer != by || old.Revision != revision || old.TechnicalInput != input {
				return taskapi.ErrConflict
			}
			return nil
		}
	}
	r.mu.Unlock()
	if !r.controlMu.TryLock() {
		return r.technicalBusy(id)
	}
	defer r.controlMu.Unlock()
	r.mu.Lock()
	for _, old := range r.record.TechnicalRequests {
		if old.ID == id {
			same := old.Reviewer == by && old.Revision == revision && old.TechnicalInput == input
			r.mu.Unlock()
			if !same {
				return taskapi.ErrConflict
			}
			r.mu.Lock()
			pending := r.record.TechnicalPending == id
			r.mu.Unlock()
			if !pending {
				return nil
			}
			return r.resumeTechnicalLocked(ctx)
		}
	}
	if err := r.technicalSafety(id); err != nil {
		r.mu.Unlock()
		return err
	}
	if r.record.FinishID != "" {
		f, ok := r.record.FinishReceipts[r.record.FinishID]
		if !ok || f.NativeStarted || f.FailureStage == "" || f.FailureStage == "settlement" || !r.record.LocalSettled || r.record.Phase != "finalizing" {
			err := r.record.finishRecoveryBlock()
			r.mu.Unlock()
			return err
		}
	}
	if revision == 0 || revision != r.record.Revision {
		err := revisionRejected(revision, r.record.Revision, id)
		r.mu.Unlock()
		return err
	}
	if r.record.Delivery == nil || input.DeliveryID != r.record.DeliveryID {
		r.mu.Unlock()
		return rejected(taskapi.ErrConflict, ReasonDeliveryMismatch, "request_changes.delivery_id", "Read current status and preserve the exact delivery and original technical intent.", id)
	}
	if id == "" || by == "" || r.record.idUsed(id) || r.record.TechnicalID != "" || (input.AcceptanceID == "" && input.QuestionRef == "") || !slices.Contains([]string{"verification", "rework"}, input.Kind) || !boundedText(input.Summary, 8192) || len(input.QuestionRef) > 512 || strings.ContainsRune(input.QuestionRef, 0) {
		r.mu.Unlock()
		return taskapi.ErrConflict
	}
	if input.AcceptanceID != "" {
		found := false
		for _, a := range r.record.Acceptances {
			if a.ID != input.AcceptanceID {
				continue
			}
			found = true
			if a.DeliveryID != input.DeliveryID || a.Epoch != r.record.AcceptanceEpoch {
				r.mu.Unlock()
				return rejected(taskapi.ErrConflict, ReasonAcceptanceStale, "request_changes.acceptance_id", acceptanceNext, id)
			}
		}
		if !found {
			r.mu.Unlock()
			return rejected(taskapi.ErrConflict, ReasonAcceptanceNotFound, "request_changes.acceptance_id", acceptanceNext, id)
		}
	}
	if r.record.FinishID == "" && (!r.active() || r.record.Phase != "delivery_ready") {
		r.mu.Unlock()
		return rejected(taskapi.ErrConflict, ReasonExecutionUnavailable, "assignment_id", "Read exact Assignment status; technical work requires a current saved delivery and a legal execution phase.", id)
	}
	if len(r.record.TechnicalRequests) >= 64 {
		r.mu.Unlock()
		return ErrCapacity
	}
	if r.host.TechnicalReady == nil {
		r.mu.Unlock()
		return taskapi.ErrUnsupported
	}
	r.mu.Unlock()
	if err := r.checkTechnicalRecovery(ctx); err != nil {
		return err
	}
	r.mu.Lock()
	if revision != r.record.Revision || r.externallyPaused.Load() || r.record.Paused || r.record.StopRequested || r.record.ControlPending != "" || r.record.PendingID != "" || (r.record.Phase != "delivery_ready" && r.record.Phase != "finalizing") {
		r.mu.Unlock()
		return taskapi.ErrConflict
	}
	next := cloneExecution(r.record)
	if next.FinishID != "" {
		f := next.FinishReceipts[next.FinishID]
		f.Superseded = true
		next.FinishReceipts[next.FinishID] = f
		next.FinishID = ""
		next.FinishAction = ""
	}
	next.AcceptedBy = ""
	next.AcceptanceEpoch++
	next.TechnicalID = id
	next.TechnicalPending = id
	next.Phase = "delivery_ready"
	next.LastProgressAt = time.Now().UTC()
	next.ProgressEpoch++
	next.ProgressAlerted = false
	next.ProgressAlertPending = false
	next.TechnicalRequests = append(next.TechnicalRequests, TechnicalRequest{TechnicalInput: input, ID: id, Reviewer: by, Revision: revision, CreatedAt: time.Now().UTC()})
	err := r.commitTechnical(next)
	r.mu.Unlock()
	if err != nil {
		return err
	}
	return r.resumeTechnicalLocked(ctx)
}
func (r *Runner) checkTechnicalRecovery(ctx context.Context) error {
	if r.host.CheckTechnical != nil {
		if err := r.host.CheckTechnical(); err != nil {
			return err
		}
	}
	if r.host.CheckRecovery != nil {
		if err := r.host.CheckRecovery(ctx); err != nil {
			return err
		}
	}
	r.mu.Lock()
	ref := r.record.Claim
	task := r.assignment.Task
	r.mu.Unlock()
	c, err := r.claims.Inspect(ctx, taskapi.InspectRequest{Task: task, ClaimRef: ref})
	if err != nil {
		return err
	}
	if ref == "" || c.Task != task || c.Ownership != taskapi.Owned || c.ObservedAt.IsZero() || time.Since(c.ObservedAt) > time.Minute || !legacyClaimUsable(c.ExpiresAt, time.Now()) {
		return taskapi.ErrOwnershipLost
	}
	o, err := r.facts.ReadScope(ctx, taskapi.Scope{Root: r.definition.Root, Limit: MaxTasks})
	if err != nil {
		return err
	}
	fact, err := ScopeCheck(r.definition, task, o)
	if err != nil {
		return err
	}
	r.mu.Lock()
	deps := slices.Clone(r.record.Dependencies)
	r.mu.Unlock()
	if !dependencySetMatches(fact, deps) {
		return taskapi.ErrConflict
	}
	if err = r.checkDependencies(ctx, fact, deps); err != nil {
		return err
	}
	r.mu.Lock()
	r.record.ObservedAt = o.ObservedAt
	r.record.ExpiresAt = c.ExpiresAt
	r.mu.Unlock()
	return nil
}
func (r *Runner) resumeTechnical(ctx context.Context) error {
	if r.definition.CodePolicy != nil {
		return r.resumeCodeTechnical(ctx)
	}
	if !r.controlMu.TryLock() {
		return nil
	}
	defer r.controlMu.Unlock()
	return r.resumeTechnicalLocked(ctx)
}

// controlMu is held; mu is deliberately released across Room/MemberAgent calls.
func (r *Runner) resumeTechnicalLocked(ctx context.Context) error {
	r.mu.Lock()
	if r.record.TechnicalPending == "" {
		r.mu.Unlock()
		return nil
	}
	if r.externallyPaused.Load() || !r.active() {
		r.mu.Unlock()
		return taskapi.ErrConflict
	}
	q := r.record.TechnicalRequests[len(r.record.TechnicalRequests)-1]
	snapshot := cloneExecution(r.record)
	r.mu.Unlock()
	if err := r.checkTechnicalRecovery(ctx); err != nil {
		return err
	}
	if q.Seq == 0 {
		seq, err := r.host.TechnicalReady(ctx, snapshot, q)
		if err != nil {
			return err
		}
		if seq == 0 {
			return taskapi.ErrInvalidResponse
		}
		r.mu.Lock()
		if !r.active() {
			r.mu.Unlock()
			return taskapi.ErrConflict
		}
		r.record.TechnicalRequests[len(r.record.TechnicalRequests)-1].Seq = seq
		r.record.Phase = "running"
		r.record.Waiting = ""
		r.record.LocalSettled = false
		err = r.save()
		r.mu.Unlock()
		if err != nil {
			return err
		}
	}
	if err := r.host.Start(ctx); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.record.TechnicalPending = ""
	return r.save()
}
