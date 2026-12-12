package collaboration

import (
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// Diagnostic is authored by the owner at the rejection point. It never carries
// a claim handle, native error text, or evidence inferred after a failed write.
type Diagnostic struct {
	Cause                                     error
	Reason, Field, Hint, OperationID, Outcome string
	ExpectedVersion, ActualVersion            *uint64
	MissingIndices                            []int
}

func (d *Diagnostic) Error() string { return d.Reason + "; " + d.Hint }
func (d *Diagnostic) Unwrap() error { return d.Cause }

const (
	ReasonAcceptanceMissing    = "acceptance_missing"
	ReasonAcceptanceNotFound   = "acceptance_not_found"
	ReasonAcceptanceStale      = "acceptance_stale"
	ReasonAcceptanceDecision   = "acceptance_decision_mismatch"
	ReasonAcceptanceChecks     = "acceptance_checks_incomplete"
	ReasonDeliveryMismatch     = "delivery_mismatch"
	ReasonRevisionConflict     = "execution_revision_conflict"
	ReasonExecutionPaused      = "execution_paused"
	ReasonExecutionStopped     = "execution_stopped"
	ReasonControlPending       = "execution_control_pending"
	ReasonNativeUnknown        = "native_write_unknown"
	ReasonExecutionUnavailable = "execution_unavailable"
	ReasonOperationConflict    = "operation_conflict"
	ReasonSettlementPending    = "execution_settlement_pending"
	ReasonOperationPending     = "execution_operation_in_progress"
)

const acceptanceNext = "Read collaboration status --assignment ID for the exact delivery_id/digest, revision and saved acceptance. Verify the actual commit and resolve every original delivery.unverified item; if absent/empty, resolutions=[] (not verification_refs or notes). Save a real conclusion, then follow the saved next owner. Only a caller-owned finish uses the returned acceptance_id and delivery_id. Successful time/lease refreshes preserve revision; on a definite business version conflict, read current status and reassess that evidence. Saved/unknown intents keep their original ID/body/revision. Lead/operator may correct this not_applied precondition within existing authority without human reconcile. Chat approval is not a saved acceptance."

// Used only before this invocation has saved any business change or issued a
// native operation. A prior saved attempt is a separate, explicitly named intent.
func rejected(cause error, reason, field, hint, id string) error {
	return &Diagnostic{Cause: cause, Reason: reason, Field: field, Hint: hint, OperationID: id, Outcome: "not_applied"}
}

func revisionRejected(expected, actual uint64, id string) error {
	d := rejected(taskapi.ErrConflict, ReasonRevisionConflict, "expected_revision", "Read current status and reassess the exact delivery. Preserve any saved original operation/body; a changed body or version is a new intent only after a confirmed not_applied rejection.", id).(*Diagnostic)
	d.ExpectedVersion, d.ActualVersion = &expected, &actual
	return d
}

// The caller holds mu. Safety gates precede technical parameter diagnostics.
func (r *Runner) technicalSafety(id string) error {
	if m := r.record.unresolvedMerge(); m != nil {
		return mergeStatus(m.Request.RequestID, m.State, codeapi.ErrOutcomeUnknown)
	}
	if m := r.record.appliedMerge(); m != nil {
		return rejected(codeapi.ErrConflict, "code_already_merged", "merge", "The saved merge is applied. Preserve its exact result for separate result verification and official task completion; author acceptance/rework and a second merge cannot alter that fact.", m.Request.RequestID)
	}

	if r.record.PendingID != "" || r.record.Phase == "outcome_unknown" {
		original := r.record.PendingID
		if original == "" {
			original = r.record.FinishID
		}
		return &Diagnostic{Cause: taskapi.ErrConflict, Reason: ReasonNativeUnknown, Field: "operation_id", OperationID: original, Outcome: "unknown", Hint: "A native write may already have started. Inspect status and the original operation/finish receipt; only the operator may reconcile the original intent. Never replay close or change IDs to probe."}
	}
	if r.record.StopRequested || r.record.Phase == "stopping" {
		return r.controlRejection(ReasonExecutionStopped, "assignment_id", "The original execution is stopping/stopped. Only the operator's existing task control may change that restriction; acceptance cannot reopen it.", id)
	}
	if r.externallyPaused.Load() || r.record.Paused {
		return r.controlRejection(ReasonExecutionPaused, "assignment_id", "The execution or collaboration is paused. The operator must use the original control/continue path; technical acceptance does not lift pause.", id)
	}
	if r.record.ControlPending != "" {
		return r.controlRejection(ReasonControlPending, "assignment_id", "An original control is pending. Inspect its receipt and wait for settlement; do not bypass it with technical writes.", id)
	}
	return nil
}

func (r *Runner) controlRejection(reason, field, hint, id string) error {
	d := rejected(taskapi.ErrConflict, reason, field, hint, id).(*Diagnostic)
	if r.record.FinishID != "" {
		d.OperationID, d.Outcome = r.record.FinishID, "attempt_saved"
		d.Hint += " The original local finish attempt remains saved; inspect its failure_stage/native_started. This is not a whole-request not_applied result."
	}
	return d
}

// A concurrent control owns this execution. Inspect only under mu; do not
// infer a precondition failure from TryLock or guess whether a native call ran.
func (r *Runner) technicalBusy(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := r.technicalSafety(id); err != nil {
		return err
	}
	if r.record.FinishID != "" {
		return r.savedFinishConflict()
	}
	return rejected(taskapi.ErrConflict, ReasonOperationPending, "operation_id", "Another execution operation is in progress. Wait for its original receipt/settlement and read status before reassessing; this is not evidence of missing acceptance or lost ownership. Do not change IDs to probe.", id)
}

func (r *Runner) savedFinishConflict() error {
	return &Diagnostic{Cause: taskapi.ErrConflict, Reason: ReasonOperationPending, Field: "operation_id", OperationID: r.record.FinishID, Outcome: "attempt_saved", Hint: "The original local finish attempt is already saved. Inspect its failure_stage/native_started and settlement. Preserve that ID/body for retry; technical work may supersede only a known pre-native failure after physical settlement. Never start another close or assume the whole intent is not_applied."}
}

// A saved finish awaiting physical settlement cannot be superseded. A known
// pre-native settlement restriction is distinct from an unknown native write.
func (e Execution) finishRecoveryBlock() *Diagnostic {
	f, ok := e.FinishReceipts[e.FinishID]
	if ok && !f.NativeStarted {
		return &Diagnostic{Cause: taskapi.ErrOutcomeUnknown, Reason: ReasonSettlementPending, Field: "operation_id", OperationID: e.FinishID, Outcome: "attempt_saved", Hint: "The local finish attempt is saved but physical settlement is not confirmed. Native writing has not started. Inspect the original failure_stage/native_started and wait for the original settlement/control owner; do not supersede it or issue a new close."}
	}
	return &Diagnostic{Cause: taskapi.ErrOutcomeUnknown, Reason: ReasonNativeUnknown, Field: "operation_id", OperationID: e.FinishID, Outcome: "unknown", Hint: "The original finish may have issued a native write. Inspect its original receipt; only the operator may reconcile unknown results. Do not replace it or change IDs."}
}

func (e Execution) requireAcceptance(id string, action taskapi.Action, operation string) error {
	if id == "" {
		return rejected(taskapi.ErrConflict, ReasonAcceptanceMissing, "acceptance_id", acceptanceNext, operation)
	}
	for _, a := range e.Acceptances {
		if a.ID != id {
			continue
		}
		if a.DeliveryID != e.DeliveryID || a.DeliveryDigest != DeliveryDigest(e.Assignment.Task, e.Delivery) || a.Epoch != e.AcceptanceEpoch || e.TechnicalID != "" || e.currentAcceptance() == nil || e.currentAcceptance().ID != id {
			return rejected(taskapi.ErrConflict, ReasonAcceptanceStale, "acceptance_id", acceptanceNext+" The referenced conclusion is no longer current; do not reuse it or automatically change its decision to accepted.", operation)
		}
		if !e.acceptanceAllows(id, action) {
			return rejected(taskapi.ErrConflict, ReasonAcceptanceDecision, "acceptance_id", "The saved decision does not permit this action: close_completed requires accepted; submit requires ready_for_review. Reassess actual evidence/native review requirements; never promote a decision automatically. "+acceptanceNext, operation)
		}
		return nil
	}
	return rejected(taskapi.ErrConflict, ReasonAcceptanceNotFound, "acceptance_id", acceptanceNext, operation)
}
