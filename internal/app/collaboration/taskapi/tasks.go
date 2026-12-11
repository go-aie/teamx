// Package taskapi contains the collaboration consumer's task contracts only.
// It owns no runtime, persistence, account access or provider implementation.
package taskapi

import (
	"context"
	"errors"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

// TaskRef is an identity, never a query, credential or completion assertion.
type TaskRef struct {
	Provider string `json:"provider"`
	Instance string `json:"instance"`
	Scope    string `json:"scope"`
	NativeID string `json:"native_id"`
}

type Scope struct {
	Root  TaskRef
	Limit int
}

type State string

const (
	Open          State = "open"
	Completed     State = "completed"
	NotPlanned    State = "not_planned"
	ClosedUnknown State = "closed_unknown"
)

type Relation struct {
	Kind   string
	Target *TaskRef
	// A provider may expose an unqualified ID without enough information to
	// establish a stable TaskRef. Do not guess its scope from the source task.
	UnresolvedTargetID string
	State              State
}

// Handoff preserves review facts without exposing native lease handles.
type Handoff struct {
	ReviewID    string
	Revision    int64
	Head, Phase string
}

type Task struct {
	Ref                       TaskRef
	Title, Body, Kind         string
	Acceptance, DesignDoc     string
	State                     State
	NativeState, CloseReason  string
	Parent                    *TaskRef
	Relations                 []Relation
	UpdatedAt                 time.Time
	Claimed                   bool
	Checkpoint                *Checkpoint
	Handoff                   *Handoff
	AwaitingIndependentReview bool
}

// Observation is a bounded source observation, not an atomic graph snapshot.
// Truncated observations cannot establish complete scope or completion.
type Observation struct {
	Root       TaskRef
	Tasks      []Task
	ObservedAt time.Time
	Truncated  bool
}

type TaskFacts interface {
	ReadScope(context.Context, Scope) (Observation, error)
	Ready(context.Context, Scope) (Observation, error)
}

// RequestID is a stable local intent identity. It does not imply that a remote
// provider accepts an idempotency key. Unknown writes must be inspected first.
type RequestID string

// ClaimRef refers to a service-private record; it is not a native credential.
// Keep it out of model input, Room messages and public response projections.
type ClaimRef string

type AcquireRequest struct {
	Task       TaskRef
	RequestID  RequestID
	AgentLabel string
}
type InspectRequest struct {
	Task             TaskRef
	AcquireRequestID RequestID
	ClaimRef         ClaimRef // May be empty after an acquisition response was lost.
}
type Checkpoint struct {
	Stage    string `json:"stage,omitempty"`
	Progress string `json:"progress,omitempty"`
	Branch   string `json:"branch,omitempty"`
	Commit   string `json:"commit,omitempty"`
}
type RenewRequest struct {
	Task       TaskRef
	RequestID  RequestID
	ClaimRef   ClaimRef
	Checkpoint Checkpoint
}
type Action string

const (
	Complete Action = "complete"
	// CloseCompleted requires an owned editing claim and validated delivery
	// policy. Complete alone may only end the provider's work attempt.
	CloseCompleted    Action = "close_completed"
	Release           Action = "release"
	Submit            Action = "submit"
	Resume            Action = "resume"
	ReleaseSubmission Action = "release_submission"
)

type TransitionRequest struct {
	Task      TaskRef
	RequestID RequestID
	ClaimRef  ClaimRef
	Action    Action
	ReviewID  string
	Reason    string
}
type Ownership string

const (
	Owned     Ownership = "owned"
	Released  Ownership = "released"
	Submitted Ownership = "submitted"
	Unknown   Ownership = "unknown"
	Lost      Ownership = "lost"
)

type ClaimResult struct {
	Task       TaskRef
	ClaimRef   ClaimRef
	Ownership  Ownership
	ExpiresAt  time.Time
	ObservedAt time.Time
	Fact       *Task
}
type TaskClaims interface {
	Acquire(context.Context, AcquireRequest) (ClaimResult, error)
	Inspect(context.Context, InspectRequest) (ClaimResult, error)
	Renew(context.Context, RenewRequest) (ClaimResult, error)
	Transition(context.Context, TransitionRequest) (ClaimResult, error)
}

// PrivateClaims stores opaque provider records under the host's private Store.
// Its keys are host-generated intent IDs, never file paths or model input.
type PrivateClaims interface {
	Load(context.Context, ClaimRef) ([]byte, error)
	Save(context.Context, ClaimRef, []byte) error
}

type Delivery struct {
	AuthorChecks     []AuthorCheck           `json:"author_checks,omitempty"`
	PublicationID    string                  `json:"publication_id,omitempty"`
	ReviewSnapshot   *codeapi.ReviewSnapshot `json:"review_snapshot,omitempty"`
	Notes            []string                `json:"notes,omitempty"`
	Base             string                  `json:"base"`
	Branch           string                  `json:"branch"`
	Commit           string                  `json:"commit"`
	Changes          []string                `json:"changes"`
	VerificationRefs []string                `json:"verification_refs"`
	Dependencies     []DependencyVersion     `json:"dependencies,omitempty"`
	Unverified       []string                `json:"unverified,omitempty"`
	ReviewID         string                  `json:"review_id,omitempty"`
}

// AuthorCheck is the current worker's report, never independent verification.
// The authenticated delivery author supplies identity; inputs cannot name one.
type AuthorCheck struct {
	Commit      string   `json:"commit"`
	Description string   `json:"description"`
	Result      string   `json:"result"`
	Required    bool     `json:"required"`
	Evidence    []string `json:"evidence"`
}
type DependencyVersion struct {
	Task   TaskRef `json:"task"`
	Commit string  `json:"commit"`
}

// Verification establishes remote version availability only. It cannot turn
// model-reported commands into independently executed tests.
type DeliveryVerification struct {
	Base       string    `json:"base"`
	Commit     string    `json:"commit"`
	Review     *Handoff  `json:"review,omitempty"`
	ObservedAt time.Time `json:"observed_at"`
}
type TaskDeliveries interface {
	VerifyDelivery(context.Context, TaskRef, Delivery) (DeliveryVerification, error)
	VerifyVersion(context.Context, TaskRef, string) error
}

// Errors distinguish an explicit rejection from an uncertain remote outcome.
// Neither Unavailable nor OutcomeUnknown permits blind mutation retries.
var (
	ErrInvalid          = errors.New("task_request_invalid")
	ErrInvalidResponse  = errors.New("task_response_invalid")
	ErrUnsupported      = errors.New("task_source_unsupported")
	ErrUnavailable      = errors.New("task_source_unavailable")
	ErrConflict         = errors.New("task_claim_conflict")
	ErrOutcomeUnknown   = errors.New("task_outcome_unknown")
	ErrOwnershipLost    = errors.New("task_claim_ownership_lost")
	ErrPermissionDenied = errors.New("task_permission_denied")
)
