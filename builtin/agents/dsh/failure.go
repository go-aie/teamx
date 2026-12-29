package dsh

import (
	"context"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/inputstream"
)

var _ agent.FailureClassifier = factory{}

// Keep the same priority for typed failures and saved diagnostics. A hint
// survives an unrelated shutdown error without making the chain retryable.
func modelFailure(matches func(error) bool) agent.ModelFailure {
	switch {
	case matches(dsh.ErrQuotaExceeded):
		return agent.ModelQuotaExhausted
	case matches(dsh.ErrAuthentication):
		return agent.ModelAuthentication
	case matches(dsh.ErrRateLimited):
		return agent.ModelRateLimited
	case matches(dsh.ErrModelNotFound):
		return agent.ModelNotFound
	case matches(dsh.ErrContextWindowExceeded):
		return agent.ModelContextWindowExceeded
	}
	return ""
}

func retryableStatus(code int) bool {
	return code == 408 || code == 429 || code >= 500 && code < 600
}

// Disabling an unhealthy session is independent of retry eligibility. In
// particular a provider refusal can also be wrapped in ErrUncertain.
func (factory) ClassifyFailure(err error) agent.FailureFacts {
	var facts agent.FailureFacts
	facts.Model = modelFailure(func(target error) bool { return errors.Is(err, target) })
	transport := errors.Is(err, dsh.ErrTransportClosed)
	incompatible := errors.Is(err, dsh.ErrRecoveryUnsupported)
	facts.SessionDisabled = incompatible || errors.Is(err, dsh.ErrUnavailable) || errors.Is(err, dsh.ErrUncertain)
	var visit func(error) bool
	visit = func(e error) bool {
		switch e {
		case ErrMemberPaused, ErrBackendDisabled, ErrNoSession:
			return true
		case context.Canceled, dsh.ErrCancelled:
			facts.Cancelled = true
			return true
		case context.DeadlineExceeded, dsh.ErrTransportClosed, dsh.ErrRecoveryUnsupported, dsh.ErrUnavailable,
			dsh.ErrUncertain, dsh.ErrModelUnavailable, dsh.ErrRateLimited, dsh.ErrDNS, dsh.ErrConnection, dsh.ErrUpstreamTimeout:
			facts.Retryable = true
			return true
		case inputstream.ErrBusy:
			// A cancelled receipt can require reconciliation. The outstanding
			// page still blocks delivery until the host proves receipt.
			return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
		case io.EOF:
			return transport
		}
		switch v := e.(type) {
		case *dsh.ProcessInspectionError:
			return errors.Is(err, dsh.ErrUnavailable)
		case *dsh.HTTPStatusError:
			facts.Retryable = retryableStatus(v.StatusCode)
			return facts.Retryable
		case *dsh.StopError:
			var stop agent.TurnStop
			switch v.Reason {
			case "max_tokens":
				stop = agent.StopTokenLimit
			case "max_turn_requests":
				stop = agent.StopRequestLimit
			case "refusal":
				stop = agent.StopRefusal
			default:
				return false
			}
			if facts.Stop != 0 && facts.Stop != stop {
				return false
			}
			facts.Stop = stop
			return true
		case interface{ Unwrap() []error }:
			for _, child := range v.Unwrap() {
				if !visit(child) {
					return false
				}
			}
			return true
		case interface{ Unwrap() error }:
			return visit(v.Unwrap())
		}
		return e != nil && incompatible && compatibilityDetail(e.Error())
	}
	if !visit(err) || facts.Stop != 0 && (facts.Retryable || facts.Cancelled || errors.Is(err, ErrBackendDisabled) || errors.Is(err, ErrNoSession)) {
		return agent.FailureFacts{SessionDisabled: facts.SessionDisabled, Model: facts.Model}
	}
	facts.ResumeUnsupported = incompatible
	return facts
}

// These details were joined as separate causes by the runtime checks.
func compatibilityDetail(line string) bool {
	switch line {
	case "DSH script bytes changed", "execution implementation or policy changed", "execution compatibility changed",
		"execution runtime changed", "execution compatibility identity is missing; offline maintenance required", "invalid execution identity":
		return true
	}
	return false
}

// Only the failed-open envelope proves a historical transport failure. A
// mention of EOF in arbitrary tool output is insufficient.
var transportOpenHistory = regexp.MustCompile(`^DSH member paused; inspect backend failure before continuing\nDSH open during (initialize|session/new|session/resume|model configuration|ready) \((execution exited normally|execution exit status [0-9]+|execution signal: [a-z ]+|process required forced cleanup)\): ACP transport EOF: EOF\nDSH did not open a session$`)
var savedStatus = regexp.MustCompile(`^HTTP ([0-9]{3})$`)
var savedOpen = regexp.MustCompile(`^DSH open during (execution setup|initialize|session/new|session/resume|model configuration|ready) \([^\n]+\): `)
var savedRequest = regexp.MustCompile(`^ACP request failed \(code -?[0-9]+\): `)
var cancelledRead = regexp.MustCompile(`^input read failed \(stage=result, page=[^,()]+, reason=canceled\)$`)

func (factory) ClassifyDiagnostic(text string) agent.FailureFacts {
	facts := diagnosticRecovery(text)
	facts.Model = modelFailure(func(target error) bool { return strings.Contains(text, target.Error()) })
	return facts
}

func diagnosticRecovery(text string) agent.FailureFacts {
	if text == errors.Join(ErrMemberPaused, dsh.ErrTransportClosed, ErrNoSession).Error() || transportOpenHistory.MatchString(text) {
		return agent.FailureFacts{Retryable: true}
	}
	var facts agent.FailureFacts
	receiptCancelled := strings.Contains(text, receiptCancellation)
	for line := range strings.SplitSeq(text, "\n") {
		switch line {
		case ErrMemberPaused.Error(), ErrBackendDisabled.Error(), ErrNoSession.Error(), dsh.ErrUncertain.Error():
			continue
		}
		if receiptCancelled && (line == inputstream.ErrBusy.Error() || cancelledRead.MatchString(line)) {
			continue
		}
		if facts.ResumeUnsupported && compatibilityDetail(line) {
			continue
		}
		for _, denied := range []error{dsh.ErrCleanupPending, dsh.ErrLocked, dsh.ErrProtocol, dsh.ErrAuthentication, dsh.ErrModelNotFound, dsh.ErrQuotaExceeded, dsh.ErrContextWindowExceeded, dsh.ErrTLS} {
			if strings.Contains(line, denied.Error()) {
				return agent.FailureFacts{}
			}
		}
		line = strings.TrimPrefix(line, savedOpen.FindString(line))
		if rest, ok := strings.CutPrefix(line, dsh.ErrRecoveryUnsupported.Error()); ok {
			facts.ResumeUnsupported = true
			if !strings.Contains(rest, "HTTP ") {
				facts.Retryable = true
				continue
			}
			line = strings.TrimPrefix(rest, ": ")
		}
		line = strings.TrimPrefix(line, savedRequest.FindString(line))
		if status, ok := strings.CutPrefix(line, "model request failed ("); ok {
			if line, ok = strings.CutSuffix(status, ")"); !ok {
				return agent.FailureFacts{}
			}
		}
		if match := savedStatus.FindStringSubmatch(line); match != nil {
			code, _ := strconv.Atoi(match[1])
			if !retryableStatus(code) {
				return agent.FailureFacts{}
			}
			facts.Retryable = true
			continue
		}
		switch {
		case line == dsh.ErrRateLimited.Error(), line == dsh.ErrModelUnavailable.Error(),
			strings.Contains(line, "cannot inspect owned DSH processes"),
			strings.Contains(line, dsh.ErrUnavailable.Error()), strings.Contains(line, dsh.ErrDNS.Error()),
			strings.Contains(line, dsh.ErrConnection.Error()), strings.Contains(line, dsh.ErrUpstreamTimeout.Error()),
			strings.Contains(line, context.DeadlineExceeded.Error()):
			facts.Retryable = true
		case strings.Contains(line, context.Canceled.Error()), strings.Contains(line, dsh.ErrCancelled.Error()):
			facts.Cancelled = true
		default:
			return agent.FailureFacts{}
		}
	}
	return facts
}
