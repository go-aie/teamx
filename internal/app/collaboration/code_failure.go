package collaboration

import (
	"context"
	"errors"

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
