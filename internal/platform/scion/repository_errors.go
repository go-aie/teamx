package scion

import (
	"context"
	"errors"
	"os/exec"
	"strings"
)

// RepositoryError retains verification evidence without exposing native output.
// Its cause remains available to errors.Is/As; diagnostic text is always local.
type RepositoryError struct {
	Reason string
	cause  error
	branch string
	stage  string
}

func repositoryReadFailure(stage string, err error) *RepositoryError {
	reason := "repository_read_failed"
	var exit interface {
		ExitCode() int
		ExitOutput() []byte
	}
	switch {
	case errors.Is(err, context.Canceled):
		reason = "repository_read_cancelled"
	case errors.Is(err, exec.ErrNotFound):
		reason = "cli_unavailable"
	case errors.As(err, &exit) && NativeErrorCode(exit.ExitCode(), exit.ExitOutput()) == "permission_denied":
		reason = "permission_denied"
	case errors.Is(err, context.DeadlineExceeded):
		reason = "repository_read_timeout"
	}
	return &RepositoryError{Reason: reason, cause: err, stage: stage}
}

func (e *RepositoryError) Error() string { return "Scion repository verification: " + e.Reason }
func (e *RepositoryError) Unwrap() error { return e.cause }

func (e *RepositoryError) WorkspaceDiagnostic() (field, message, hint, kind, reason string) {
	field, kind, reason = "repository", "failed", e.Reason
	hint = "Inspect this exact account and repository; do not infer an empty repository from a failed read."
	switch e.Reason {
	case "repository_empty":
		kind, message = "conflict", "The repository has no branches and cannot provide a Workspace baseline."
		hint = "Establish a usable baseline under explicit human authorization before retrying the original operation ID and input. Do not initialize the repository automatically."
	case "branch_not_found":
		field, kind, message = "repository.branch", "conflict", "The requested or default branch was not found in the complete branch list."
		// A default branch is remote data. Disclose only a bounded safe label.
		if safeRepositoryBranchLabel(e.branch) {
			message = "Branch '" + e.branch + "' was not found in the complete branch list."
		}
		hint = "Check the requested branch; do not substitute another branch automatically."
	case "branch_without_changeset":
		field, kind, message = "repository.branch", "conflict", "The branch has no valid changeset for a Workspace baseline."
	case "repository_identity_changed":
		kind, message = "conflict", "The repository identity does not match the selected scope."
	case "repository_unavailable":
		kind, message = "conflict", "The repository is archived or deleted."
	case "permission_denied":
		kind, message = "identity", "The selected account does not have permission to read this repository."
	case "repository_invalid_response":
		message = "Repository verification returned an invalid response or unsupported schema."
	case "repository_read_incomplete":
		message = "The branch list is incomplete; a Workspace baseline cannot be verified."
	case "repository_read_timeout":
		message = "Repository verification timed out during " + e.stage + " (including account verification)."
		hint = "Check Scion connectivity and the selected account before retrying verification."
	case "repository_read_cancelled":
		message = "Repository verification was cancelled."
	case "cli_unavailable":
		message = "The pinned repository CLI or its dependencies are unavailable."
	default:
		reason, message = "repository_read_failed", "Repository verification could not read the repository or branches."
	}
	return
}

func safeRepositoryBranchLabel(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	for _, part := range strings.Split(value, "/") {
		if part == "" || part == "." || part == ".." || strings.HasPrefix(part, "-") {
			return false
		}
		for _, r := range part {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-", r)) {
				return false
			}
		}
	}
	return true
}
