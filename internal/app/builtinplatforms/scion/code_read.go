package scion

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os/exec"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/codetiming"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	native "github.com/go-aie/teamx/internal/platform/scion"
)

var errUnclassified = errors.New("unclassified Scion failure")

func codeExecutionFailure(stage string, err error) *codeapi.OperationError {
	var prior *codeapi.OperationError
	if errors.As(err, &prior) {
		copy := *prior
		copy.Stage = stage
		return &copy
	}
	var exit interface {
		ExitCode() int
		ExitOutput() []byte
	}
	if errors.As(err, &exit) {
		err = accountProcessError(exit.ExitCode(), exit.ExitOutput(), nil)
	}
	reason, cause := "unclassified", errUnclassified
	switch {
	case errors.Is(err, context.Canceled):
		reason, cause = "cancelled", context.Canceled
	case errors.Is(err, native.ErrTaskPermission), errors.Is(err, taskapi.ErrPermissionDenied), errors.Is(err, platform.ErrCredential), errors.Is(err, notification.ErrIdentity):
		reason, cause = "permission_denied", taskapi.ErrPermissionDenied
	case errors.Is(err, native.ErrTaskOwnershipLost), errors.Is(err, taskapi.ErrOwnershipLost):
		reason, cause = "ownership_lost", taskapi.ErrOwnershipLost
	case errors.Is(err, taskapi.ErrInvalidResponse), errors.Is(err, native.ErrTaskResponse):
		reason, cause = "invalid_response", taskapi.ErrInvalidResponse
	case errors.Is(err, taskapi.ErrInvalid), errors.Is(err, native.ErrTaskRequest):
		reason, cause = "invalid_request", taskapi.ErrInvalid
	case errors.Is(err, codeapi.ErrInvalid):
		reason, cause = "invalid_request", codeapi.ErrInvalid
	case errors.Is(err, taskapi.ErrUnsupported):
		reason, cause = "unsupported", taskapi.ErrUnsupported
	case errors.Is(err, exec.ErrNotFound):
		reason = "cli_unavailable"
	case errors.Is(err, codeapi.ErrConflict), errors.Is(err, native.ErrTaskConflict), errors.Is(err, taskapi.ErrConflict), errors.Is(err, notification.ErrConflict):
		reason, cause = "conflict", codeapi.ErrConflict
	case errors.Is(err, context.DeadlineExceeded):
		reason, cause = "timeout", context.DeadlineExceeded
	case errors.Is(err, taskapi.ErrUnavailable), errors.Is(err, native.ErrTaskUnavailable), errors.Is(err, codeapi.ErrUnavailable):
		reason, cause = "unavailable", errors.Join(codeapi.ErrUnavailable, taskapi.ErrUnavailable)
	case errors.Is(err, taskapi.ErrOutcomeUnknown), errors.Is(err, native.ErrTaskUnknown):
		reason, cause = "outcome_unknown", taskapi.ErrOutcomeUnknown
	default:
		var coded interface{ NotificationCode() string }
		if errors.As(err, &coded) {
			switch code := coded.NotificationCode(); code {
			case "permission_denied", "identity_mismatch", "credential_unavailable", "credential_rejected":
				reason, cause = code, taskapi.ErrPermissionDenied
			case "timeout":
				reason, cause = code, context.DeadlineExceeded
			case "cancelled":
				reason, cause = code, context.Canceled
			case "invalid_response":
				reason, cause = code, taskapi.ErrInvalidResponse
			case "native_exit_4":
				reason, cause = "unavailable", codeapi.ErrUnavailable
			case "output_limit":
				reason, cause = code, taskapi.ErrInvalidResponse
			case "cli_unavailable":
				reason = code
			}
		}
	}
	if errors.Is(err, taskapi.ErrOutcomeUnknown) || errors.Is(err, native.ErrTaskUnknown) {
		cause = errors.Join(cause, taskapi.ErrOutcomeUnknown)
	}
	return &codeapi.OperationError{Failure: codeapi.Failure{Stage: stage, Reason: reason}, Cause: cause}
}

func scionReadLabels(args []string) (string, string) {
	kind, op := "read", "other"
	switch args[0] {
	case "remote", "status", "rev-parse", "branch", "log", "merge-base", "issue", "diff", "clean", "show":
		op = args[0]
	case "land":
		kind, op = "verify", "land_status"
	case "review":
		op = "review_show"
		if len(args) > 1 && args[1] == "op-status" {
			kind, op = "verify", "review_status"
		}
	}
	return kind, op
}

// A command or its entire read-only preflight owns this budget, never both.
// A local timeout gets one more attempt. A parent deadline ends the call.
func retryScionRead[T any](ctx context.Context, read func() (T, error)) (T, error) {
	var zero T
	for attempt := 1; ; attempt++ {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		started := time.Now()
		v, err := read()
		if err == nil {
			return v, nil
		}
		var op *codeapi.OperationError
		if !errors.As(err, &op) {
			op = codeExecutionFailure("scion_preflight", err)
		}
		slog.DebugContext(ctx, "Scion read failed", "operation", op.Stage, "reason", op.Reason, "elapsed", time.Since(started), "attempt", attempt)
		if ctx.Err() != nil {
			return zero, codeExecutionFailure(op.Stage, ctx.Err())
		}
		if op.Reason != "unavailable" && op.Reason != "timeout" {
			return v, op
		}
		if attempt >= 3 || attempt >= 2 && op.Reason == "timeout" {
			copy := *op
			copy.ReadRetriesExhausted = true
			return v, &copy
		}
		timer := time.NewTimer(time.Duration(attempt) * 100 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return zero, codeExecutionFailure(op.Stage, ctx.Err())
		case <-timer.C:
		}
	}
}

func readCodeJSON(ctx context.Context, stage string, out any, retry bool, args []string, run func() ([]byte, error)) error {
	kind, op := scionReadLabels(args)
	read := func() (struct{}, error) {
		if ctx.Err() != nil {
			return struct{}{}, codeExecutionFailure(stage, ctx.Err())
		}
		start := time.Now()
		b, err := run()
		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if err == nil {
			switch {
			case len(b) > 1<<20:
				err = notificationQueryError("output_limit")
			case json.Unmarshal(b, out) != nil:
				err = taskapi.ErrInvalidResponse
			}
		}
		codetiming.Record(ctx, kind, op, start, err)
		if err != nil {
			return struct{}{}, codeExecutionFailure(stage, err)
		}
		return struct{}{}, nil
	}
	if retry && ctx.Err() == nil {
		_, err := retryScionRead(ctx, read)
		return err
	}
	_, err := read()
	return err
}
