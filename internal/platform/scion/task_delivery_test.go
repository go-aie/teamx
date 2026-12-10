package scion

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

func TestTaskDeliveryChecksExactRemoteVersionsAndReview(t *testing.T) {
	base, head := "c1"+strings.Repeat("a", 64), "c1"+strings.Repeat("b", 64)
	calls := 0
	execute := func(_ context.Context, args ...string) ([]byte, error) {
		calls++
		if len(args) < 4 || args[0] != "--json" || args[1] != "--repo" || args[2] != "fixture/repo" {
			t.Fatal(args)
		}
		var v any
		switch args[3] {
		case "rev-parse":
			v = map[string]any{"schema": "scion.cli.rev-parse/v1", "id": args[4]}
		case "branch":
			v = map[string]any{"schema": "scion.cli.branches/v1", "repo": "fixture/repo", "branches": []any{map[string]string{"name": "task/one", "changeset": head}}}
		case "review":
			v = map[string]any{"schema": "scion.cli.review/v1", "repo": "fixture/repo", "number": 9, "head": head, "revision": 3, "state": "open", "run_id": "must-stay-private"}
		default:
			t.Fatal("unexpected mutation", args)
		}
		return json.Marshal(v)
	}
	v, e := VerifyTaskDelivery(t.Context(), execute, "fixture/repo", base, "task/one", head, "9")
	if e != nil || calls != 4 || v.Commit != head || v.Revision != 3 {
		t.Fatal(v, e, calls)
	}
	public, _ := json.Marshal(v)
	if strings.Contains(string(public), "must-stay-private") {
		t.Fatal("native fields leaked")
	}
	if _, e = VerifyTaskDelivery(t.Context(), execute, "fixture/repo", base, "task/one", base, ""); !errors.Is(e, ErrTaskRequest) {
		t.Fatal("branch mismatch accepted", e)
	}
	previous := calls
	if _, e = VerifyTaskDelivery(t.Context(), execute, "fixture/repo", base, "task/one", "HEAD", ""); !errors.Is(e, ErrTaskRequest) || calls != previous {
		t.Fatal("floating version reached native source", e)
	}
}

func TestTaskProcessBusinessFailureSurvivesDiscardedOutput(t *testing.T) {
	data := []byte(`{"schema":"scion.cli.error/v1","exit_code":1,"reason":"ALREADY_CLAIMED","message":"private native diagnostics"}`)
	failure := TaskExecutionError(1, data)
	if !errors.Is(failure, ErrTaskConflict) || strings.Contains(failure.Error(), "private") {
		t.Fatal(failure)
	}
	c, e := NewTaskClient(func(context.Context, QueryScope, ...string) ([]byte, error) { return nil, failure }, QueryScope{}, "fixture/repo")
	if e != nil {
		t.Fatal(e)
	}
	if _, e = c.Acquire(t.Context(), 2, "worker"); !errors.Is(e, ErrTaskConflict) {
		t.Fatal("host discarded the structured rejection", e)
	}
	if e = TaskExecutionError(5, data); e != nil {
		t.Fatal("mismatched actual exit accepted", e)
	}
	if e = TaskExecutionError(1, []byte(`{"schema":"scion.cli.error/v1","exit_code":1,"reason":null,"message":"CLAIM_LOST"}`)); e != nil {
		t.Fatal("diagnostic text became ownership evidence", e)
	}
}

func TestTaskSubmissionLostRetainsOriginalOwnerAndNeverRetries(t *testing.T) {
	data := taskFixture(t, "error-submission-lost")
	for _, discarded := range []bool{false, true} {
		for _, action := range []TaskTransition{TaskResume, TaskReleaseSubmission} {
			t.Run(string(action)+map[bool]string{false: "/native-json", true: "/discarded-output"}[discarded], func(t *testing.T) {
				calls := 0
				lease := TaskLease{"fixture/repo", 2, "original-private-run", 9}
				c, err := NewTaskClient(func(_ context.Context, _ QueryScope, args ...string) ([]byte, error) {
					calls++
					command := strings.Join(args, " ")
					if !strings.Contains(command, "issue claim "+string(action)+" 2") || !strings.Contains(command, "--run-id="+lease.RunID) || !strings.Contains(command, "--fencing-token=9") {
						t.Fatal("lost original submission request", args)
					}
					if discarded {
						return nil, TaskExecutionError(1, data)
					}
					return data, errors.New("private native exit")
				}, QueryScope{}, lease.Repo)
				if err != nil {
					t.Fatal(err)
				}
				result, err := c.Transition(t.Context(), lease, action, 0, "")
				if !errors.Is(err, ErrTaskOwnershipLost) || errors.Is(err, ErrTaskUnknown) || calls != 1 || result.Issue != nil || result.Claim != nil || result.Submission != nil || strings.Contains(err.Error(), "private") {
					t.Fatal("lost submission became unknown, completion, or a replacement write", result, err, calls)
				}
			})
		}
	}
	for _, data := range [][]byte{
		[]byte(`{"schema":"scion.cli.error/v1","exit_code":1,"reason":null,"message":"SUBMISSION_LOST"}`),
		[]byte(`{"schema":"future","exit_code":1,"reason":"SUBMISSION_LOST"}`),
		[]byte(`{"schema":"scion.cli.error/v1","exit_code":4,"reason":"SUBMISSION_LOST"}`),
	} {
		if err := TaskExecutionError(1, data); err != nil {
			t.Fatal("unverified response became ownership evidence", err)
		}
	}
}
