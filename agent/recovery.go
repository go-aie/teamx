package agent

// FailedTurn identifies the original execution. Failure is the persisted
// diagnostic, including any shutdown failure, not a request to run the turn.
type FailedTurn struct {
	MemberIdentity
	StateDir string
	Turn     uint64
	Failure  string
}

// InputReceiptCheck describes the only outstanding call of this execution.
// The page binds the host call. A backend may use a different native call ID.
type InputReceiptCheck struct {
	Page, Stream string
	Limit        int
	BodySHA256   string
}

// ToolDiagnostic is the bounded part of the host's last turn snapshot needed
// to corroborate a native result. Older snapshots may omit Turn.
type ToolDiagnostic struct {
	Turn  uint64
	Error string
	Tools []ToolUpdate
}

// InputReceiptChecker is an optional read-only Factory operation after exit.
// A match proves receipt only. The host still owns admission and consumption.
type InputReceiptChecker interface {
	CheckInputReceipt(FailedTurn, InputReceiptCheck, func() (ToolDiagnostic, bool)) bool
}

// ModelRejectionChecker returns the exact shutdown failure attributable to a
// rejected model request without tool execution, or "" if unverified.
// This optional read-only Factory operation never proves input receipt.
type ModelRejectionChecker interface {
	RejectedModelShutdown(FailedTurn) string
}

// FailureClassifier is an optional, read-only Factory capability. Inspect the
// complete chain, including shutdown errors. Unknown or conflicting causes
// cannot establish a retry or a clean stop. Diagnostics never prove a stop.
type FailureClassifier interface {
	ClassifyFailure(error) FailureFacts
	ClassifyDiagnostic(string) FailureFacts
}

// FailureFacts describe the original execution. A retryable cause alone
// proves neither settlement nor permission to resume or replace a session.
type FailureFacts struct {
	Retryable         bool
	Cancelled         bool
	SessionDisabled   bool
	ResumeUnsupported bool
	Stop              TurnStop
}

type TurnStop uint8

const (
	StopTokenLimit TurnStop = iota + 1
	StopRequestLimit
	StopRefusal
)
