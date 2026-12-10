package codeapi

type VerificationStage string

const (
	VerifyAuthor VerificationStage = "author"
	VerifyResult VerificationStage = "merge_result"
)

// VerificationSubject is the version binding to attach to the existing
// acceptance owner, not a new verdict/evidence store. The host additionally
// binds delivery ID/digest, independent verifier membership and checks.
// Author checks concern Snapshot.Head; target-input-dependent checks also need
// SameVersion on the full snapshot and expire when that input moves.
// Result checks concern the exact MergeApplied receipt's RequestID and Result.
// Neither a subject nor a reported check proves that a command actually ran.
type VerificationSubject struct {
	Stage          VerificationStage `json:"stage"`
	Snapshot       ReviewSnapshot    `json:"snapshot"`
	Version        VersionRef        `json:"version"`
	MergeRequestID string            `json:"merge_request_id,omitempty"`
}

// SameSubject prevents an author conclusion from becoming result acceptance.
// It checks identity only; freshness, failed/pending checks, external reopen and
// host control/authorization still require the original acceptance gates.
func (s VerificationSubject) SameSubject(other VerificationSubject) bool {
	if s.Stage != other.Stage || s.Version.ID == "" || s.Version != other.Version ||
		s.Version.Repository != s.Snapshot.Review.Repository || s.MergeRequestID != other.MergeRequestID {
		return false
	}
	switch s.Stage {
	case VerifyAuthor:
		return s.MergeRequestID == "" && s.Version == s.Snapshot.Head && s.Snapshot.SameCandidate(other.Snapshot)
	case VerifyResult:
		return s.MergeRequestID != "" && s.Snapshot.SameVersion(other.Snapshot)
	default:
		return false
	}
}
