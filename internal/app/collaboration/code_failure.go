package collaboration

import (
	"context"
	"errors"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func codeFailure(stage string, err error) *codeapi.Failure {
	if err == nil {
		return nil
	}
	var operation *codeapi.OperationError
	if errors.As(err, &operation) {
		copy := operation.Failure
		return &copy
	}
	reason := "unavailable"
	switch {
	case errors.Is(err, context.Canceled):
		reason = "cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		reason = "timeout"
	case errors.Is(err, taskapi.ErrPermissionDenied):
		reason = "permission_denied"
	case errors.Is(err, taskapi.ErrOwnershipLost):
		reason = "ownership_lost"
	case errors.Is(err, taskapi.ErrInvalidResponse):
		reason = "invalid_response"
	case errors.Is(err, taskapi.ErrInvalid), errors.Is(err, codeapi.ErrInvalid):
		reason = "invalid_request"
	case errors.Is(err, taskapi.ErrUnsupported), errors.Is(err, codeapi.ErrUnsupported):
		reason = "unsupported"
	case errors.Is(err, codeapi.ErrConflict), errors.Is(err, taskapi.ErrConflict):
		reason = "conflict"
	case errors.Is(err, codeapi.ErrOutcomeUnknown), errors.Is(err, taskapi.ErrOutcomeUnknown):
		reason = "outcome_unknown"
	}
	return &codeapi.Failure{Stage: stage, Reason: reason}
}

func transientCodeFailure(reason string) bool {
	return reason == "unavailable" || reason == "timeout" || reason == "cancelled" || reason == "outcome_unknown"
}

func confirmedCodeWrite(id string, err error) error {
	return &Diagnostic{Cause: err, Reason: "code_execution_requires_reconciliation", Field: "execution", OperationID: id, Outcome: "applied", Hint: "The original code operation result is saved. Inspect the original responsibility and controls before continuing; do not repeat the write or replace its ID."}
}

func candidateChanged() error {
	return &codeapi.OperationError{Failure: codeapi.Failure{Stage: "candidate_inspection", Reason: "candidate_changed"}, Cause: codeapi.ErrConflict}
}

// Count failed observations across existing dispatch turns. Never retry a
// write here. Exhaustion retains the original intent for operator recovery.
// Called under Runner.mu, with the caller responsible for saving the record.
func (r *Runner) retryCodeObservation(stage string, err error) bool {
	if !retryableRead(err) {
		return false
	}
	r.codeReadFailures++
	if r.codeReadFailures >= 3 && r.record.RecoveryFailure == nil {
		r.record.RecoveryFailure = codeFailure(stage, err)
	}
	return true
}

func retryableRead(err error) bool {
	return errors.Is(err, codeapi.ErrUnavailable) || errors.Is(err, taskapi.ErrUnavailable) || errors.Is(err, context.DeadlineExceeded)
}

// Only before a write or after a definitive negative receipt. Give automatic
// handoff three further dispatch turns without blocking other assignments.
func (r *Runner) retryHandoffRead(v CodeTransition, stage string, err error) bool {
	if v.Basis.Kind != "automatic" {
		return r.retryCodeObservation(stage, err)
	}
	if !retryableRead(err) {
		return false
	}
	id := string(v.Request.RequestID)
	if r.handoffRetryID != id {
		r.handoffRetryID, r.codeReadFailures = id, 0
	}
	r.codeReadFailures++
	switch {
	case r.codeReadFailures >= 6:
		if r.record.RecoveryFailure == nil {
			r.record.RecoveryFailure = codeFailure(stage, err)
		}
	case r.codeReadFailures >= 3:
		r.handoffRetryAt = time.Now().Add((10 * time.Second) << (r.codeReadFailures - 3))
	}
	return true
}
