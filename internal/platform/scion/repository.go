package scion

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"

	"github.com/go-aie/teamx/internal/platform"
)

// VerifyRepository verifies native canonical identity and a nonempty existing branch.
// Run must pin and verify the selected account and isolate its environment.
// A missing branch (including a bounded/truncated response) is never cloned.
func VerifyRepository(ctx context.Context, run platform.Execute, name, branch string) (string, error) {
	facts, err := InspectRepository(ctx, run, name, branch)
	return facts.Branch, err
}

// RepositoryBaseline contains only verified native facts, never credentials or output.
type RepositoryBaseline struct {
	Branch, Changeset string
}

// InspectRepository is the bounded read shared by planning and Workspace checks.
func InspectRepository(ctx context.Context, run platform.Execute, name, branch string) (RepositoryBaseline, error) {
	// Each pinned read includes account verification. Allow one extra read
	// across both stages, within the caller's original deadline.
	retried := false
	fail := func(reason string) (RepositoryBaseline, error) {
		return RepositoryBaseline{}, &RepositoryError{Reason: reason, branch: branch}
	}
	read := func(stage string, args ...string) ([]byte, error) {
		for {
			if err := ctx.Err(); err != nil {
				return nil, repositoryReadFailure(stage, err)
			}
			attempt, cancel := context.WithTimeout(ctx, TaskQueryTimeout)
			out, err := run(attempt, "", nil, "scion", args...)
			if err == nil {
				err = attempt.Err()
			}
			cancel()
			if err == nil {
				return out, nil
			}
			failure := repositoryReadFailure(stage, err)
			if failure.Reason != "repository_read_timeout" || ctx.Err() != nil || retried {
				return nil, failure
			}
			retried = true
			slog.InfoContext(ctx, "retrying Scion repository read after timeout", "stage", stage)
		}
	}
	out, err := read("repo info", "--json", "repo", "info", name)
	var repo struct {
		Schema, Name  string
		DefaultBranch string `json:"default_branch"`
		DeletedAt     *int64 `json:"deleted_at_ms"`
		Archived      bool
	}
	if err != nil {
		return RepositoryBaseline{}, err
	}
	if len(out) > 64<<10 || json.Unmarshal(out, &repo) != nil || repo.Schema != "scion.cli.repo/v1" {
		return fail("repository_invalid_response")
	}
	if repo.Name != name {
		return fail("repository_identity_changed")
	}
	if repo.DeletedAt != nil || repo.Archived {
		return fail("repository_unavailable")
	}
	if branch == "" {
		branch = repo.DefaultBranch
	}
	out, err = read("branch ls", "--json", "--repo", name, "branch", "ls")
	if err != nil {
		return RepositoryBaseline{}, err
	}
	var list struct {
		Schema, Repo string
		Branches     *[]struct{ Name, Changeset string }
		Truncated    bool
	}
	if len(out) > 64<<10 || json.Unmarshal(out, &list) != nil || list.Schema != "scion.cli.branches/v1" || list.Branches == nil {
		return fail("repository_invalid_response")
	}
	if list.Repo != name {
		return fail("repository_identity_changed")
	}
	if list.Truncated {
		return fail("repository_read_incomplete")
	}
	if len(*list.Branches) == 0 {
		return fail("repository_empty")
	}
	for _, ref := range *list.Branches {
		if branch != "" && ref.Name == branch {
			if !validObjectID(ref.Changeset) {
				return fail("branch_without_changeset")
			}
			return RepositoryBaseline{Branch: branch, Changeset: ref.Changeset}, nil
		}
	}
	return fail("branch_not_found")
}

func validObjectID(value string) bool {
	if len(value) != 66 || !strings.HasPrefix(value, "c1") {
		return false
	}
	for _, c := range value[2:] {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
