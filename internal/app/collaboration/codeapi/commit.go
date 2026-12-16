package codeapi

import "context"

// Changes describe the entire pending delta against Parent. Digest covers
// native contents and modes, including paths outside the requested scope.
type Changes struct {
	Excluded int          `json:"excluded,omitempty"`
	Parent   string       `json:"parent"`
	Files    []FileChange `json:"files"`
	Digest   string       `json:"digest,omitempty"`
}
type FileChange struct {
	Path string `json:"path"`
	Kind string `json:"kind"`
}
type CommitRequest struct {
	Preparation                        PrepareRequest
	Changes                            Changes
	ID, Message, AgentID, MembershipID string
}

// InspectCommit must never create a commit, even with an unchanged parent.
type Committer interface {
	Changes(context.Context, PrepareRequest) (Changes, error)
	Commit(context.Context, CommitRequest) (string, error)
	InspectCommit(context.Context, CommitRequest) (string, error)
}
