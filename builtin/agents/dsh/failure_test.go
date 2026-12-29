package dsh

import (
	"context"
	"errors"
	"fmt"
	"io"
	"testing"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
)

func TestFailureClassification(t *testing.T) {
	f := NewFactory().(agent.FailureClassifier)
	status := func(code int) error { return &dsh.HTTPStatusError{StatusCode: code} }
	// The same hint can appear in the request and its settled shutdown.
	request := fmt.Errorf("ACP request failed (code -32603): %w", status(503))
	closed := &dsh.ClosedError{Err: fmt.Errorf("%w: %w", dsh.ErrRecoveryUnsupported, request)}
	inspection := fmt.Errorf("%w: %w", dsh.ErrUnavailable, &dsh.ProcessInspectionError{Err: errors.Join(errors.New("signal: killed"), context.DeadlineExceeded)})
	open := fmt.Errorf("DSH open during initialize (execution exit status 7): %w: %w", dsh.ErrTransportClosed, io.EOF)
	for _, tc := range []struct {
		err   error
		retry bool
	}{
		{status(408), true}, {status(429), true}, {status(500), true}, {status(599), true}, {status(403), false},
		{errors.Join(ErrMemberPaused, ErrBackendDisabled, dsh.ErrUncertain, request, closed), true},
		{errors.Join(ErrMemberPaused, open, ErrNoSession), true},
		{errors.Join(ErrMemberPaused, fmt.Errorf("DSH open during session/resume (execution exited normally): %w", request), ErrNoSession), true},
		{errors.Join(ErrMemberPaused, fmt.Errorf("DSH open during initialize (execution exited normally): %w", status(403)), ErrNoSession), false},
		{errors.Join(ErrMemberPaused, dsh.ErrTransportClosed, ErrNoSession), true},
		{errors.Join(ErrMemberPaused, dsh.ErrCancelled, context.Canceled), true},
		{inspection, true}, {errors.Join(inspection, dsh.ErrProtocol), false},
		{errors.Join(dsh.ErrUnavailable, dsh.ErrProtocol), false},
		{errors.Join(status(503), status(400)), false}, {errors.Join(status(401), status(429)), false},
		{errors.Join(status(503), errors.New("failed to save checkpoint")), false},
		{errors.Join(dsh.ErrRateLimited, dsh.ErrCleanupPending), false},
		{errors.Join(dsh.ErrUncertain, dsh.ErrAuthentication), false},
		{errors.Join(dsh.ErrUncertain, dsh.ErrContextWindowExceeded), false},
		{fmt.Errorf("%w: %w", dsh.ErrRecoveryUnsupported, dsh.ErrContextWindowExceeded), false},
		{errors.Join(dsh.ErrUnavailable, dsh.ErrModelNotFound), false},
		{errors.Join(dsh.ErrQuotaExceeded, status(503)), false},
		{errors.Join(dsh.ErrLocked, context.Canceled), false},
		{errors.New("tool output mentions ACP transport EOF"), false},
		{errors.New("tool output mentions HTTP 503"), false},
		{dsh.ErrModelUnavailable, true}, {dsh.ErrRateLimited, true},
		{errors.Join(ErrMemberPaused, open, ErrNoSession, errors.New("unknown operation")), false},
		{errors.Join(ErrMemberPaused, open, ErrNoSession, dsh.ErrAuthentication), false},
	} {
		live, saved := f.ClassifyFailure(tc.err), f.ClassifyDiagnostic(tc.err.Error())
		if (live.Retryable || live.Cancelled) != tc.retry || (saved.Retryable || saved.Cancelled) != tc.retry || live.Stop != 0 || saved.Stop != 0 {
			t.Errorf("%v: expected candidate=%t, live=%+v saved=%+v", tc.err, tc.retry, live, saved)
		}
	}
	if !f.ClassifyFailure(errors.Join(dsh.ErrUncertain, dsh.ErrProtocol)).SessionDisabled || !f.ClassifyFailure(closed).ResumeUnsupported {
		t.Fatal("session health lost")
	}
	if f.ClassifyDiagnostic(dsh.ErrUncertain.Error()).Retryable || f.ClassifyDiagnostic("HTTP 5").Retryable {
		t.Fatal("incomplete diagnostic became a candidate")
	}
}

func TestModelFailureHints(t *testing.T) {
	f := factory{}
	for _, tc := range []struct {
		err  error
		want agent.ModelFailure
	}{
		{dsh.ErrQuotaExceeded, agent.ModelQuotaExhausted},
		{dsh.ErrAuthentication, agent.ModelAuthentication},
		{dsh.ErrRateLimited, agent.ModelRateLimited},
		{dsh.ErrModelNotFound, agent.ModelNotFound},
		{dsh.ErrContextWindowExceeded, agent.ModelContextWindowExceeded},
		{errors.New("ACP request failed (code -32603)"), ""},
	} {
		// An unrelated failure must deny recovery without hiding the hint.
		err := errors.Join(fmt.Errorf("prompt: %w", tc.err), dsh.ErrCleanupPending)
		for _, facts := range []agent.FailureFacts{f.ClassifyFailure(err), f.ClassifyDiagnostic(err.Error())} {
			if facts.Model != tc.want || facts.Retryable || facts.Cancelled || facts.Stop != 0 {
				t.Errorf("%v: want hint %q without retry, got %+v", tc.err, tc.want, facts)
			}
		}
	}
}

func TestFailureTurnStops(t *testing.T) {
	f := factory{}
	tokens := &dsh.StopError{Reason: "max_tokens"}
	requests := &dsh.StopError{Reason: "max_turn_requests"}
	for _, tc := range []struct {
		err  error
		want agent.TurnStop
	}{
		{errors.Join(ErrMemberPaused, fmt.Errorf("prompt: %w", tokens)), agent.StopTokenLimit},
		{requests, agent.StopRequestLimit},
		{&dsh.StopError{Reason: "refusal"}, agent.StopRefusal},
		{&dsh.StopError{Reason: "unknown"}, 0},
		{errors.New(tokens.Error()), 0},
		{errors.Join(tokens, requests), 0},
		{errors.Join(tokens, dsh.ErrProtocol), 0},
		{errors.Join(tokens, dsh.ErrCleanupPending), 0},
		{errors.Join(tokens, dsh.ErrRateLimited), 0},
		{errors.Join(tokens, context.Canceled), 0},
	} {
		live, saved := f.ClassifyFailure(tc.err), f.ClassifyDiagnostic(tc.err.Error())
		if live.Stop != tc.want || live.Retryable || live.Cancelled || saved.Stop != 0 || saved.Retryable || saved.Cancelled {
			t.Errorf("%v: wanted stop=%v, live=%+v saved=%+v", tc.err, tc.want, live, saved)
		}
	}
}
