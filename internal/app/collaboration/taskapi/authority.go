package taskapi

import (
	"context"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

// Authority is the frozen intent-based boundary for the first code workflow.
// Existing TaskClaims/Runner retain their current contract until native protocol
// verification and lifecycle regression gates pass. No new action is admitted
// by adding this interface.
type Authority interface {
	Acquire(context.Context, AcquireRequest) (AuthorityObservation, error)
	// Without a private receipt, Observe may prove only ended responsibility
	// with a fresh, unclaimed task fact and no handoff. Keep ClaimRef empty.
	Observe(context.Context, InspectRequest) (AuthorityObservation, error)
	// A lost maintenance response may be reconciled by Observe of this same
	// private responsibility after the original Call settles. A live matching
	// grant permits later maintenance, without replaying the old heartbeat or
	// proving the outcome of any Review, handoff, release or completion write.
	Maintain(context.Context, RenewRequest) (AuthorityObservation, error)
	// Successful transitions prove their original outcome; the returned current
	// authority may no longer allow continuation and is admitted separately.
	Transition(context.Context, AuthorityTransition) (AuthorityObservation, error)
	// InspectTransition is read-only and proves the original request, action,
	// responsibility generation and exact Review candidate. A current editing
	// grant alone cannot prove that a lost resume/submit succeeded. Unknown
	// results never authorize replay; ErrNotApplied requires positive evidence.
	// A nil error proves that exact transition even if the returned current
	// responsibility has since ended/lost. It never grants continuation itself.
	InspectTransition(context.Context, AuthorityTransition) (AuthorityObservation, error)
	// Complete uses the original responsibility and exact landed review receipt.
	// It may confirm formally linked early completion, or perform a separately
	// authorized completion. It never requires inventing an editing claim after
	// landing. Reject unsupported protocols before writing; never reacquire or
	// issue an unfenced close. A lost response is recovered only by inspection.
	Complete(context.Context, CompletionRequest) (CompletionObservation, error)
	InspectCompletion(context.Context, CompletionRequest) (CompletionObservation, error)
}

// CompletionStart lets a scheduled caller yield after a durable acknowledgement.
// Acknowledged alone never proves the task lifecycle. Only InspectCompletion
// may produce the missing observation, using the same request.
type CompletionStart struct {
	Acknowledged bool
	Observation  CompletionObservation
}

type CompletionStarter interface {
	BeginCompletion(context.Context, CompletionRequest) (CompletionStart, error)
}

// Authorities with an atomic completion proof retain their synchronous path.
func BeginCompletion(ctx context.Context, a Authority, q CompletionRequest) (CompletionStart, error) {
	if starter, ok := a.(CompletionStarter); ok {
		return starter.BeginCompletion(ctx, q)
	}
	o, err := a.Complete(ctx, q)
	return CompletionStart{Observation: o}, err
}

type AuthorityAction string

const (
	EditCode              AuthorityAction = "edit"
	EnterReview           AuthorityAction = "enter_review"
	ResumeEditing         AuthorityAction = "resume_editing"
	MergeReview           AuthorityAction = "merge_review"
	ReleaseResponsibility AuthorityAction = "release_responsibility"
)

type Responsibility string

const (
	ResponsibilityHeld    Responsibility = "held"
	ResponsibilityEnded   Responsibility = "ended"
	ResponsibilityLost    Responsibility = "lost"
	ResponsibilityUnknown Responsibility = "unknown"
)

type MaintenanceKind string

const (
	ObserveAuthority  MaintenanceKind = "observe"
	MaintainAuthority MaintenanceKind = "maintain"
)

type AuthorityMaintenance struct {
	Kind  MaintenanceKind
	DueAt time.Time
}

// AuthorityObservation is fresh evidence of exclusive responsibility, not a
// generic lease. Sources without leases must still enforce atomic exclusion and
// supply a finite observation window. ValidUntil is an action-admission bound,
// not a native lease deadline; native safe windows/fencing stay in the adapter.
// Maintenance says whether the existing loop must observe or maintain next,
// including during review. Unknown/lost responsibility closes business admission.
type AuthorityObservation struct {
	Task           TaskRef
	ClaimRef       ClaimRef `json:"-"` // Existing service-private reference only.
	Responsibility Responsibility
	Allowed        []AuthorityAction
	ObservedAt     time.Time
	ValidUntil     time.Time
	Maintenance    AuthorityMaintenance
	Fact           *Task
}

// Allows checks only the source's bounded action grant. Host identity, control,
// preparation, pending writes and current-version gates remain independently
// required. A zero/expired/future observation cannot authorize business work.
func (o AuthorityObservation) Allows(action AuthorityAction, now time.Time) bool {
	if o.Responsibility != ResponsibilityHeld || o.ObservedAt.IsZero() ||
		now.Before(o.ObservedAt) || !now.Before(o.ValidUntil) {
		return false
	}
	for _, allowed := range o.Allowed {
		if allowed == action {
			return true
		}
	}
	return false
}

// EditCode (including preparation/publication/review edits) and MergeReview are
// grants checked before code/review calls, not task transitions.
// EnterReview requires the current published Review snapshot; ResumeEditing
// restores the original responsibility, never reacquires a new owner. Completion
// is a separate step after landing, not a transition on a possibly retired claim.
// ReleaseResponsibility ends responsibility according to its current mode.
// Stable request IDs and errors retain the existing TaskClaims retry semantics.
type AuthorityTransition struct {
	Task      TaskRef
	RequestID RequestID
	ClaimRef  ClaimRef `json:"-"`
	Action    AuthorityAction
	Review    *codeapi.ReviewSnapshot
	Reason    string
}

// CompletionRequest is durable host intent, not a new completion owner. ClaimRef
// resolves the original service-private responsibility, including its lifecycle
// generation even if its native liveness has ended. Merge must be Applied with
// an exact result. The host requires independent result acceptance before this
// call and separately gates local settlement/dependencies. The adapter must
// prove the exact task/review relationship and reject takeover, wrong identity
// or external reopen; current state=completed alone is insufficient.
type CompletionRequest struct {
	Task      TaskRef
	RequestID RequestID
	ClaimRef  ClaimRef `json:"-"`
	Merge     codeapi.MergeResult
}

// CompletionObservation reports only proven source completion for the original
// intent and issue lifecycle. Fact.Ref must equal Task and Fact.State Completed.
// Failure/unknown remains an error, never a completed receipt. Inspection is
// read-only, checks the original parameters/generation, and cannot merge again,
// overwrite reopen/takeover or substitute a fresh request ID. This receipt does
// not assert independent result acceptance, local settlement or readiness.
type CompletionObservation struct {
	RequestID      RequestID
	Task           TaskRef
	MergeRequestID string
	Fact           Task
	ObservedAt     time.Time
}
