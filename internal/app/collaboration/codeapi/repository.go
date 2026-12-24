package codeapi

import (
	"context"
	"errors"
	"time"
)

var (
	ErrInvalid     = errors.New("code_request_invalid")
	ErrUnsupported = errors.New("code_capability_unsupported")
	ErrUnavailable = errors.New("code_capability_unavailable")
	ErrConflict    = errors.New("code_precondition_conflict")
	// ErrNotApplied may accompany a definite rejection before native mutation.
	ErrNotApplied     = errors.New("code_write_not_applied")
	ErrOutcomeUnknown = errors.New("code_outcome_unknown")
)

// RequestID fields carry the original host intent ID, not a new ID namespace or
// an assertion of remote idempotency. All writes require a durable host intent
// before invocation. Inspect methods are read-only, even after a timeout;
// unavailable/unknown never permits trying a fresh ID or an alternate source.
// Implementations use existing Workspace/Account Call process ownership and
// settle cancellation before returning; these interfaces do not execute tools.
type PrepareRequest struct {
	RequestID string
	Directory string // Host-owned private path, never chosen by model input.
	Branch    BranchRef
	Base      VersionRef
	Required  []VersionRef // Actual merged dependency results, not object existence.
}

type Preparation struct {
	RequestID  string
	Branch     BranchRef
	Base       VersionRef
	Required   []VersionRef
	ObservedAt time.Time
}

type PublishRequest struct {
	RequestID    string
	Directory    string
	Branch       BranchRef
	ExpectedHead VersionRef
}

// Publication identifies a verified remote review source. PreparedFrom names
// the original preparation when no publish operation was needed.
type Publication struct {
	PreparedFrom string     `json:"prepared_from,omitempty"`
	RequestID    string     `json:"request_id"`
	Head         BranchHead `json:"head"`
	ObservedAt   time.Time  `json:"observed_at"`
}

type VersionObservation struct {
	Version    VersionRef
	TreeID     string // Opaque immutable result-tree identity, native syntax.
	ObservedAt time.Time
}

type BranchObservation struct {
	Head       BranchHead
	ObservedAt time.Time
}

type ContainmentRequest struct {
	Version  VersionRef
	Required []VersionRef
}

type Containment struct {
	ContainmentRequest
	Contains   bool
	ObservedAt time.Time
}

// Repository supplies code facts and publishes the unique source branch. It
// never advances a review target: only Reviews.Merge owns that operation.
// All returned identities must match the request and selected binding.
type Repository interface {
	// Prepare follows the existing directory/clone check. Success guarantees
	// matching origin/repository, clean fully checked-out files, no conflicts or
	// pending operation, and Base containing Required. Create Branch at exactly
	// Base; an existing name is recoverable only with proof of the same intent.
	// Never reset, stash or replace an obstructing directory. Long I/O runs
	// outside Runner/manager locks; the host rechecks control before admission.
	Prepare(context.Context, PrepareRequest) (Preparation, error)
	InspectPreparation(context.Context, PrepareRequest) (Preparation, error)
	// Publish returns the actual remote head. If the provider rewrites it, old
	// tests of ExpectedHead do not become tests of this returned version.
	Publish(context.Context, PublishRequest) (Publication, error)
	InspectPublication(context.Context, PublishRequest) (Publication, error)
	ReadBranch(context.Context, BranchRef) (BranchObservation, error)
	InspectVersion(context.Context, VersionRef) (VersionObservation, error)
	// Contains proves ancestry using real repository facts, not task state,
	// checkpoint text, or the mere availability of each required object.
	Contains(context.Context, ContainmentRequest) (Containment, error)
}

// WorkspaceInspector checks the retained preparation identity after coding has
// begun, allowing committed descendants without resetting the original base.
type WorkspaceInspector interface {
	InspectWorkspace(context.Context, PrepareRequest) (VersionObservation, error)
}
