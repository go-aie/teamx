package room

import (
	"context"
	"errors"
	"fmt"

	"github.com/go-aie/teamx/internal/inputstream"
)

// Keep authored diagnostics separate from a transport or provider's raw body.
// The cause remains available to the existing recovery and settlement checks.
type inputReadFailure struct {
	page, stage, reason string
	cause               error
}

func (e *inputReadFailure) Error() string {
	return fmt.Sprintf("input read failed (stage=%s, page=%s, reason=%s)", e.stage, e.page, e.reason)
}
func (e *inputReadFailure) Unwrap() error { return e.cause }

func (s *inputSession) recordReadFailure(page, stage string, err error) {
	reason := "preparation_failed"
	switch {
	case errors.Is(err, ErrCommitUnknown), errors.Is(err, inputstream.ErrCommitUnknown):
		reason = "commit_unknown"
	case errors.Is(err, context.DeadlineExceeded):
		reason = "timeout"
	case errors.Is(err, context.Canceled):
		reason = "canceled"
	case errors.Is(err, ErrClosing):
		reason = "closing"
	case errors.Is(err, ErrIdentity):
		reason = "identity_unavailable"
	case errors.Is(err, ErrConflict):
		reason = "state_conflict"
	}
	s.receiptMu.Lock()
	s.readErr = &inputReadFailure{page: page, stage: stage, reason: reason, cause: err}
	s.receiptMu.Unlock()
}
