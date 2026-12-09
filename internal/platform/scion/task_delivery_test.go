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
