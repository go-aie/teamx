package codeapi

import (
	"context"
	"time"
)

// ReviewWrite binds a published branch and the selected target. Create requires
// Existing=nil; Update requires the current snapshot and must preserve the
// original review identity and target branch. Neither may publish code.
type ReviewWrite struct {
	RequestID   string
	Publication Publication
	Target      BranchRef
	Existing    *ReviewSnapshot
	Title, Body string
}

// CandidateReader is optional for adapters that observe both branch tips
// from the same complete response under the frozen repository account.
type CandidateReader interface {
	ReadCandidate(context.Context, ReviewRef, BranchRef) (ReviewCandidate, error)
}

type ReviewCandidate struct {
	Source BranchObservation
	Review ReviewObservation
}

// ReviewObservation reports native checks/approval gates for this snapshot.
// It cannot replace the host's independent, membership-bound technical verdict.
type ReviewObservation struct {
	Snapshot     ReviewSnapshot `json:"snapshot"`
	MergeAllowed bool           `json:"merge_allowed"`
	BlockReason  string         `json:"block_reason,omitempty"` // Bounded public classification, not native diagnostics.
	Gates        []ReviewGate   `json:"gates,omitempty"`
}

// ReviewGate is a native fact, not a TeamX assignee or an approval request.
// Multiple blockers may coexist. Approvers contains only public references to
// eligible platform accounts actually supplied by the provider; omission means
// unknown, never the collaboration initiator or a reviewer inferred by name.
type ReviewGate struct {
	Code      string   `json:"code"`
	State     string   `json:"state"` // waiting, failed, unknown
	Approvers []string `json:"approvers,omitempty"`
}

const (
	ReviewDraft            = "review_draft"
	NativeChecksPending    = "native_checks_pending"
	NativeChecksFailed     = "native_checks_failed"
	NativeApprovalRequired = "native_approval_required"
	NativeGateUnknown      = "native_gate_unknown"
)

type MergeStrategy string

const MergeCommit MergeStrategy = "merge_commit"

type MergeRequest struct {
	RequestID string
	Expected  ReviewSnapshot // Fixed candidate/target identity; observed tip is not a CAS.
	Strategy  MergeStrategy  // First workflow supports MergeCommit only.
}

// Only a direct Merge failure at these read-only stages certifies that
// the adapter has not persisted private state, minted authority or sent a write.
const (
	MergeReviewRead    = "merge_review_read"
	MergeAuthorityRead = "merge_authority_read"
	MergeIssuerRead    = "merge_issuer_read"
	MergeWindow        = "merge_window"
	MergeConflict      = "merge_conflict"
)

func (f Failure) MergePrewrite() bool {
	switch f.Stage {
	case MergeReviewRead, MergeAuthorityRead, MergeIssuerRead, MergeWindow:
		return true
	}
	return false
}

type MergeState string

const (
	MergePending    MergeState = "pending" // Includes native queued/gate-pending.
	MergeApplied    MergeState = "merged"
	MergeRejected   MergeState = "rejected"
	MergeUnknown    MergeState = "unknown"
	MergeNotApplied MergeState = "not_applied" // Local intent only, with explicit prewrite evidence.
)

// MergeResult separates author version, actual target input and landed result.
// Result is present only for MergeApplied; the adapter proves both source and
// target ancestry. TargetBefore is the ACTUAL input, possibly newer than the
// snapshot's observed tip; never fill it from a preflight read. The fixed target
// identity is Snapshot.Target.Branch. This receipt does not assert tests or task
// completion. Result acceptance must bind RequestID and the exact Result, even
// when an author-version conclusion already passed.
type MergeResult struct {
	Rejection    string         `json:"rejection,omitempty"` // Public reason from a confirmed native refusal only.
	RequestID    string         `json:"request_id"`
	State        MergeState     `json:"state"`
	Snapshot     ReviewSnapshot `json:"snapshot"` // Original input snapshot; merged state is read separately.
	AuthorHead   VersionRef     `json:"author_head"`
	TargetBefore VersionRef     `json:"target_before"`
	Result       *VersionRef    `json:"result,omitempty"`
	ObservedAt   time.Time      `json:"observed_at"`

	// DirectParents is observation-only. Supply it only when this read
	// resolved the result and both ordered parents in the same repository.
	DirectParents *MergeParents `json:"-"`
}

// MergeParents identifies the direct parents in Result’s repository.
type MergeParents struct {
	Result             VersionRef
	TargetID, AuthorID string
}

// Reviews is selected independently of the task and repository sources. The
// host binds authorization and, when necessary, the service-private task bridge
// at construction. Native fencing/submission handles never enter these values.
type Reviews interface {
	Create(context.Context, ReviewWrite) (ReviewSnapshot, error)
	Update(context.Context, ReviewWrite) (ReviewSnapshot, error)
	// InspectWrite resolves the original request/parameters; failure to prove
	// identity remains unknown, never permission to create another review.
	InspectWrite(context.Context, ReviewWrite) (ReviewSnapshot, error)
	Read(context.Context, ReviewRef) (ReviewObservation, error)
	// Merge must atomically enforce the exact review candidate (head/token),
	// authorized target BRANCH IDENTITY and native checks. Retargeting must fail
	// even after preflight. A client read then write cannot supply this guarantee.
	// The same target's tip may advance: return its actual input and merge result
	// for separate result acceptance. An adapter with a stronger target-tip CAS
	// may reject drift; the host refreshes/redecides without inheriting old
	// target-input checks. Unsupported contracts fail before any write.
	// Preserve source history/branch. Recheck host authorization/control and
	// settled author execution before calling. Strict prevalidated automatic
	// landing is outside this contract.
	Merge(context.Context, MergeRequest) (MergeResult, error)
	InspectMerge(context.Context, MergeRequest) (MergeResult, error)
}
