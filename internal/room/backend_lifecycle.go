package room

import (
	"context"
	"errors"
	"time"

	"github.com/go-aie/teamx/agent"
)

// Private capability contracts describe existing operations. A Backend that only
// implements OpenSession remains usable by bounded members and test fixtures.
type ownedSessionCloser interface{ closeOwned() error }
type backendRunCheck interface{ CheckRun() error }
type modelChangingBackend interface {
	switchModel(SessionOptions, string, string, modelSessionSnapshot) (Backend, error)
}
type backendRecoveryPolicy interface {
	recoverableFailure(error) bool
	settledOpenFailure(SessionOptions, error) bool
}

// storedBackend reads the same adapter-owned reference and settlement evidence
// for startup, closed Rooms, rotation reconciliation and model application.
// Calls neither launch a process nor admit a model turn.
type storedBackend interface {
	rotatingBackend
	checkResume(SessionOptions, string) error
	checkReset(SessionOptions, string) error
	activity(MemberIdentity, activityRead) (backendActivity, error)
	switchPreparedSession(SessionOptions, string, string, *modelSessionSnapshot) (Backend, error)
}

type sessionReference = agent.Reference

// A launcher probe failed before a business Session was admitted. Keep this
// distinct from transport/provider failures: explicit enable may rotate through
// the normal settlement gates, but automatic retries cannot repair an install.
var errRuntimeInspectionFailed = errors.New("Agent 运行时启动预检失败；启用时将尝试切换到已验证的运行时")

type pendingBackendClose struct{ error }

func (e *pendingBackendClose) Unwrap() error { return e.error }

// A settled close may still carry a resume/checkpoint failure. This receipt
// permits checking rotation, never replaying or reusing an original Session.
type settledBackendClose struct{ error }

func (e *settledBackendClose) Unwrap() error { return e.error }
func backendCleanupSettled(err error) bool {
	if err == nil {
		return true
	}
	switch e := err.(type) {
	case *pendingBackendClose:
		return false
	case *settledBackendClose:
		return true
	case interface{ Unwrap() []error }:
		children := e.Unwrap()
		if len(children) == 0 {
			return false
		}
		for _, child := range children {
			if !backendCleanupSettled(child) {
				return false
			}
		}
		return true
	case interface{ Unwrap() error }:
		return e.Unwrap() != nil && backendCleanupSettled(e.Unwrap())
	default:
		return false
	}
}

func recoverableBackendFailure(backend Backend, err error) bool {
	policy, ok := backend.(backendRecoveryPolicy)
	return ok && policy.recoverableFailure(err)
}
func settledSessionOpenFailure(backend Backend, opts SessionOptions, err error) bool {
	policy, ok := backend.(backendRecoveryPolicy)
	return ok && policy.settledOpenFailure(opts, err)
}

// The checkpoint owner is unchanged. The Actor needs no private backend files,
// Store mutex or directory access. finishMCPTurn only retires turn resources;
// formal input confirmation remains in its existing proof/owner protocol.
type memberStateStore interface {
	SaveAgent(AgentSnapshot) error
	loadScheduling(MemberIdentity) (memberScheduling, error)
	saveScheduling(memberScheduling) error
	loadRotation(MemberIdentity) (*rotationRecord, error)
	saveRotation(rotationRecord) error
	finishMCPTurn(MemberIdentity, uint64)
	continueInputRecovery(MemberIdentity, func() time.Time) error
}

// Cancellation classification is supplied by the executing backend. Plain
// fixtures retain the conservative context-only behavior.
func backendTurnCancellation(backend Backend, err error) bool {
	if policy, ok := backend.(interface{ settledCancellation(error) bool }); ok {
		return policy.settledCancellation(err)
	}
	return cancellationOnly(err, func(err error) bool { return err == context.Canceled })
}
func cancellationOnly(err error, allowed func(error) bool) bool {
	return errors.Is(err, context.Canceled) && onlyCauses(err, allowed)
}

func contextFailure(err error) bool {
	return (errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)) && onlyCauses(err, func(e error) bool {
		return e == errBackendPaused || e == errBackendDisabled || e == errNoSession || e == context.Canceled || e == context.DeadlineExceeded
	})
}

func onlyCauses(err error, allowed func(error) bool) bool {
	if err == nil {
		return false
	}
	if allowed(err) {
		return true
	}
	switch wrapped := err.(type) {
	case interface{ Unwrap() []error }:
		for _, child := range wrapped.Unwrap() {
			if !onlyCauses(child, allowed) {
				return false
			}
		}
		return true
	case interface{ Unwrap() error }:
		return onlyCauses(wrapped.Unwrap(), allowed)
	}
	return false
}

type backendRecovery struct {
	remoteExitReady  func() bool
	retryFreshOpen   bool
	runtimeResume    bool
	reference        sessionReference
	resume, recovery bool
	blocked, notice  string
}

// Only the bare exit check can be deferred to the bound remote receipt.
// A wrapped or joined error may also report a failed recovery check.
func (r backendRecovery) permitsResume(err error) bool {
	return err == nil || r.remoteExitReady != nil && err == agent.ErrExitPending
}

type activeSessionOutput interface{ currentActivity() *backendDiagnostic }
type activityRead struct {
	active       bool
	previousTurn uint64
	omitPrevious bool
}
type backendActivity struct {
	last, current *backendDiagnostic
	updated       *time.Time
	error         string
}
