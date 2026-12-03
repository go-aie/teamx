package platformtools

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/go-aie/teamx/internal/platform"
)

// Reads is bound to the selected account runtime, retaining its native client
// queues. The core supplies immutable targets and rechecks access after reading.
// Missing functions denote unsupported capabilities, never another provider.
type Reads struct {
	AccountMessages func(context.Context, platform.AccountSnapshot, platform.AccessCredential, http.RoundTripper, MessageReadRequest) (json.RawMessage, error)
	AccountTarget   func(context.Context, platform.AccountSnapshot, platform.AccessCredential, http.RoundTripper, platform.ReadTargetRequest, platform.AccessContext) (json.RawMessage, error)
	// Available optionally projects native reader readiness without admitting a
	// call. It must not perform I/O; nil keeps the original provider-specific
	// availability projection. This never establishes native permissions.
	Available  func(platform.CLIProfile) bool
	Messages   func(context.Context, platform.CLIProfile, platform.AccountIdentity, MessageReadRequest) (json.RawMessage, error)
	Target     func(context.Context, platform.CLIProfile, platform.ReadTargetRequest, platform.AccessContext) (json.RawMessage, error)
	Invalidate func(error) string
	Diagnostic func(error) error
	Document   func(context.Context, platform.CLIProfile, platform.AccountIdentity, string) (json.RawMessage, error)
}

// TargetPage is the existing bounded saved-target read wire format.
type TargetPage struct {
	Status     platform.ResolutionStatus `json:"status"`
	ReasonCode string                    `json:"reason_code,omitempty"`
	Contents   []platform.TargetContent  `json:"contents"`
	Complete   bool                      `json:"complete"`
	Next       string                    `json:"next,omitempty"`
}

// ReadError carries the existing provider read diagnostic through any transport.
// Cause remains available to identity/credential checks; Body is JSON only.
type ReadError struct {
	Status int
	Body   json.RawMessage
	Cause  error
}

func (e *ReadError) Error() string { return "platform read failed" }
func (e *ReadError) Unwrap() error { return e.Cause }

// MessageReadRequest selects exactly one bounded native read; adapters strictly decode Messages.
type MessageReadRequest struct {
	MessageID string
	Messages  *json.RawMessage
	// Access is overwritten by the host after exact entry admission. It is not
	// accepted from tool JSON and binds native continuations to the member.
	Access platform.AccessContext
}

func (r MessageReadRequest) Valid() bool {
	return (r.MessageID != "") != (r.Messages != nil) && (r.Messages == nil || len(*r.Messages) <= 32<<10 && json.Valid(*r.Messages))
}
