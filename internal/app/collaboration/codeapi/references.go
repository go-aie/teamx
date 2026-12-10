// Package codeapi defines frozen consumer contracts for the first code-review
// workflow. Contract fixtures do not establish native support. These contracts
// are not wired into production; lifecycle and launch gates precede integration.
// The package owns no runtime, persistence, account access or command execution.
package codeapi

import "time"

// AccessRef names existing host authorization, never credentials. A local
// source uses SpaceID without inventing a platform account. Resolving access,
// checking its current generation and binding a settled Call belong to the host.
type AccessRef struct {
	SpaceID         string `json:"space_id"`
	PlatformID      string `json:"platform_id,omitempty"`
	PlatformVersion uint64 `json:"platform_version,omitempty"`
}

type TaskBinding struct {
	Provider string    `json:"provider"`
	Instance string    `json:"instance"`
	Scope    string    `json:"scope"`
	Access   AccessRef `json:"access"`
}

// RepositoryRef is a code identity. Instance may name local storage rather than
// an HTTP endpoint; task scope and review scope must not supply RepositoryID.
type RepositoryRef struct {
	Provider     string `json:"provider"`
	Instance     string `json:"instance"`
	RepositoryID string `json:"repository_id"`
}

type RepositoryBinding struct {
	Repository RepositoryRef `json:"repository"`
	Kind       string        `json:"kind"` // Existing Workspace kind, independent of provider.
	Access     AccessRef     `json:"access"`
}

type ReviewBinding struct {
	Provider   string        `json:"provider"`
	Instance   string        `json:"instance"`
	Scope      string        `json:"scope"`
	Repository RepositoryRef `json:"repository"`
	Access     AccessRef     `json:"access"`
}

// Bindings is a consumer value, not a new persisted Definition format. Each source
// is resolved independently by normal application composition. Missing sources
// are unsupported; Root.Provider never selects the other two capabilities.
type Bindings struct {
	Task       TaskBinding       `json:"task_binding"`
	Repository RepositoryBinding `json:"repository_binding"`
	Review     ReviewBinding     `json:"review_binding"`
}

// VersionRef identifies an immutable code version. Native ID syntax (including
// Git hashes and Scion ObjectIds) is validated only by the selected adapter.
type VersionRef struct {
	Repository RepositoryRef `json:"repository"`
	ID         string        `json:"id"`
}

type BranchRef struct {
	Repository RepositoryRef `json:"repository"`
	Name       string        `json:"name"`
}

type BranchHead struct {
	Branch  BranchRef  `json:"branch"`
	Version VersionRef `json:"version"`
}

type ReviewRef struct {
	Provider   string        `json:"provider"`
	Instance   string        `json:"instance"`
	Scope      string        `json:"scope"`
	NativeID   string        `json:"native_id"`
	Repository RepositoryRef `json:"repository"`
}

type ReviewState string

const (
	ReviewOpen   ReviewState = "open"
	ReviewClosed ReviewState = "closed"
	ReviewMerged ReviewState = "merged"
)

// Token binds the review candidate, not the independently observed target tip.
// It is opaque and compared for equality, never ordered or interpreted as the
// local Execution.Revision. A synthetic token cannot supply native atomicity.
type ReviewSnapshot struct {
	Review     ReviewRef   `json:"review"`
	Head       VersionRef  `json:"head"`
	Target     BranchHead  `json:"target"`
	Token      string      `json:"token"`
	State      ReviewState `json:"state"`
	ObservedAt time.Time   `json:"observed_at"`
}

// SameVersion checks the inputs a conclusion binds, not its observation time.
// It does not establish freshness, approval, ownership or merge authorization.
func (s ReviewSnapshot) SameVersion(other ReviewSnapshot) bool {
	return s.SameCandidate(other) && s.Target == other.Target
}

// SameCandidate matches an author-version conclusion for the first workflow:
// the exact review/head/token and authorized target branch remain fixed, while
// that branch's tip may advance. Full snapshot/target-input conclusions still
// require SameVersion. Neither comparison authorizes a merge or verifies its
// result; native checks, freshness and independent result acceptance remain due.
func (s ReviewSnapshot) SameCandidate(other ReviewSnapshot) bool {
	return s.Token != "" && s.Review == other.Review && s.Head == other.Head &&
		s.Target.Branch == other.Target.Branch && s.Token == other.Token && s.State == other.State
}
