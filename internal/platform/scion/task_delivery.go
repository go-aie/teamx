package scion

import (
	"context"
	"encoding/json"
	"strconv"
)

type TaskDeliveryVersion struct {
	Base, Commit, ReviewID, Phase string
	Revision                      int64
}

func VerifyTaskVersion(ctx context.Context, execute func(context.Context, ...string) ([]byte, error), repo, id string) error {
	if execute == nil || !validRepository(repo) || !validObjectID(id) {
		return ErrTaskRequest
	}
	ctx, cancel := context.WithTimeout(ctx, TaskQueryTimeout)
	defer cancel()
	b, e := execute(ctx, "--json", "--repo", repo, "rev-parse", id)
	var v struct{ Schema, ID string }
	if e != nil || len(b) > MaxNotificationOutput {
		return ErrTaskUnavailable
	}
	if json.Unmarshal(b, &v) != nil || v.Schema != "scion.cli.rev-parse/v1" || v.ID != id {
		return ErrTaskResponse
	}
	return nil
}

// VerifyTaskDelivery performs bounded, read-only remote revision checks through
// the same pinned account executor. No working copy, checkout or publication.
func VerifyTaskDelivery(ctx context.Context, execute func(context.Context, ...string) ([]byte, error), repo, base, branch, commit, reviewID string) (TaskDeliveryVersion, error) {
	result := TaskDeliveryVersion{Base: base, Commit: commit, ReviewID: reviewID}
	if execute == nil || !validRepository(repo) || !validObjectID(base) || !validObjectID(commit) || branch == "" || len(branch) > 1024 {
		return result, ErrTaskRequest
	}
	ctx, cancel := context.WithTimeout(ctx, TaskQueryTimeout)
	defer cancel()
	run := func(args ...string) ([]byte, error) {
		b, e := execute(ctx, append([]string{"--json", "--repo", repo}, args...)...)
		if e != nil || len(b) > MaxNotificationOutput {
			return nil, ErrTaskUnavailable
		}
		return b, nil
	}
	for _, id := range []string{base, commit} {
		b, e := run("rev-parse", id)
		if e != nil {
			return result, e
		}
		var v struct{ Schema, ID string }
		if json.Unmarshal(b, &v) != nil || v.Schema != "scion.cli.rev-parse/v1" || v.ID != id {
			return result, ErrTaskResponse
		}
	}
	b, e := run("branch", "ls")
	if e != nil {
		return result, e
	}
	var branches struct {
		Schema, Repo string
		Branches     []struct{ Name, Changeset string }
	}
	if json.Unmarshal(b, &branches) != nil || branches.Schema != "scion.cli.branches/v1" || branches.Repo != repo {
		return result, ErrTaskResponse
	}
	found := false
	for _, v := range branches.Branches {
		if v.Name == branch && v.Changeset == commit {
			found = true
		}
	}
	if !found {
		return result, ErrTaskRequest
	}
	if reviewID != "" {
		n, e := strconv.ParseInt(reviewID, 10, 64)
		if e != nil || n <= 0 || strconv.FormatInt(n, 10) != reviewID {
			return result, ErrTaskRequest
		}
		b, e = run("review", "show", reviewID)
		if e != nil {
			return result, e
		}
		var v struct {
			Schema, Repo, Head, State string
			Number, Revision          int64
		}
		if json.Unmarshal(b, &v) != nil || v.Schema != "scion.cli.review/v1" || v.Repo != repo || v.Number != n || v.Head != commit || v.Revision <= 0 || v.State != "open" {
			return result, ErrTaskResponse
		}
		result.Revision, result.Phase = v.Revision, v.State
	}
	return result, nil
}
