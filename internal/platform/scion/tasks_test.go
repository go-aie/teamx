package scion

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

func taskFixture(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/tasks/" + name + ".json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestTaskRenewPreservesSafeFailureClassifications(t *testing.T) {
	for _, tc := range []struct {
		name  string
		data  []byte
		cause error
		want  error
	}{
		{"timeout", nil, errors.Join(context.DeadlineExceeded, errors.New("PRIVATE-RUN-TOKEN")), context.DeadlineExceeded},
		{"cancelled", nil, context.Canceled, context.Canceled},
		{"invalid-response", []byte(`{"schema":"unrecognized","private":"PRIVATE-RUN-TOKEN"}`), nil, ErrTaskResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, err := NewTaskClient(func(context.Context, QueryScope, ...string) ([]byte, error) { return tc.data, tc.cause }, QueryScope{}, "fixture/repo")
			if err != nil {
				t.Fatal(err)
			}
			_, err = client.Renew(t.Context(), TaskLease{Repo: "fixture/repo", Number: 2, RunID: "private-run", FencingToken: 7}, TaskCheckpoint{})
			if !errors.Is(err, ErrTaskUnknown) || !errors.Is(err, tc.want) || strings.Contains(err.Error(), "PRIVATE-RUN-TOKEN") {
				t.Fatal(err)
			}
		})
	}
}
func taskFixtureClient(t *testing.T, name string, want []string) *TaskClient {
	t.Helper()
	c, err := NewTaskClient(func(ctx context.Context, q QueryScope, args ...string) ([]byte, error) {
		if !reflect.DeepEqual(args, append([]string{"--json", "--repo", "fixture/repo", "issue"}, want...)) {
			t.Fatalf("argv: %q", args)
		}
		if _, ok := ctx.Deadline(); !ok {
			t.Fatal("missing query deadline")
		}
		return taskFixture(t, name), nil
	}, QueryScope{}, "fixture/repo")
	if err != nil {
		t.Fatal(err)
	}
	return c
}
func TestTaskNativeFixtures(t *testing.T) {
	ctx := t.Context()
	page, err := taskFixtureClient(t, "ready", []string{"ready", "--epic", "1", "--limit", "2"}).Ready(ctx, 1, 2)
	if err != nil || len(page.Issues) != 1 || page.Issues[0].Number != 2 || page.Truncated {
		t.Fatal(page, err)
	}
	_, err = taskFixtureClient(t, "ls", []string{"ls", "--state", "all", "--epic", "1", "--limit", "2"}).Descendants(ctx, 1, 2)
	if err != nil {
		t.Fatal(err)
	}
	claim, err := taskFixtureClient(t, "claim", []string{"claim", "2", "--agent=worker"}).Acquire(ctx, 2, "worker")
	if err != nil || claim.RunID != "fixture-run-private" || claim.FencingToken != 7 || len(claim.PreviousProgress) != 1 || claim.PreviousProgress[0].Commit != "0123456789abcdef" {
		t.Fatal("claim parse", err)
	}
	lease := claim.Lease()
	_, err = taskFixtureClient(t, "heartbeat", append(lease.args("heartbeat"), "--stage=test", "--progress=tests passed", "--branch=task", "--commit=0123456789abcdef")).Renew(ctx, lease, TaskCheckpoint{Stage: "test", Progress: "tests passed", Branch: "task", Commit: "0123456789abcdef"})
	if err != nil {
		t.Fatal(err)
	}
	for _, action := range []TaskTransition{TaskComplete, TaskRelease, TaskSubmit, TaskResume, TaskReleaseSubmission} {
		t.Run(string(action), func(t *testing.T) {
			args := lease.args(string(action))
			review := int64(0)
			if action == TaskSubmit {
				review = 3
				args = append(args, "--review", "3")
			}
			if action == TaskReleaseSubmission {
				args = append(args, "--reason=")
			}
			r, err := taskFixtureClient(t, string(action), args).Transition(ctx, lease, action, review, "")
			if err != nil {
				t.Fatal(err)
			}
			if action == TaskComplete && (r.Issue == nil || r.Issue.State != "open" || r.Issue.CloseReason != "") {
				t.Fatal("ending a claim became task completion")
			}
			if action == TaskRelease && (r.Issue == nil || r.Issue.State != "open") {
				t.Fatal("release became completion")
			}
			if action == TaskSubmit && (r.Submission == nil || r.Issue != nil || r.Submission.Review != 3) {
				t.Fatal("submission flattened")
			}
		})
	}
}

func TestTaskQueryRejectsUntrustedAndIncompleteResponses(t *testing.T) {
	base := taskFixture(t, "ready")
	for _, edit := range []func(map[string]any){
		func(m map[string]any) { m["schema"] = "future" },
		func(m map[string]any) { m["repo"] = "other/repo" },
		func(m map[string]any) { delete(m, "truncated") },
		func(m map[string]any) { delete(m, "issues") },
		func(m map[string]any) { m["issues"] = nil },
		func(m map[string]any) { xs := m["issues"].([]any); m["issues"] = append(xs, xs[0]) },
		func(m map[string]any) { m["issues"].([]any)[0].(map[string]any)["repo"] = "other/repo" },
		func(m map[string]any) { m["issues"].([]any)[0].(map[string]any)["number"] = 1 },
		func(m map[string]any) { m["issues"].([]any)[0].(map[string]any)["state"] = "closed" },
		func(m map[string]any) { m["issues"].([]any)[0].(map[string]any)["kind"] = "epic" },
		func(m map[string]any) { delete(m["issues"].([]any)[0].(map[string]any), "relations") },
	} {
		var m map[string]any
		_ = json.Unmarshal(base, &m)
		edit(m)
		b, _ := json.Marshal(m)
		c, _ := NewTaskClient(func(context.Context, QueryScope, ...string) ([]byte, error) { return b, nil }, QueryScope{}, "fixture/repo")
		if _, err := c.Ready(t.Context(), 1, 2); !errors.Is(err, ErrTaskResponse) {
			t.Fatalf("accepted malformed response: %s (%v)", b, err)
		}
	}
	var m map[string]any
	_ = json.Unmarshal(base, &m)
	m["truncated"] = true
	b, _ := json.Marshal(m)
	c, _ := NewTaskClient(func(context.Context, QueryScope, ...string) ([]byte, error) { return b, nil }, QueryScope{}, "fixture/repo")
	p, err := c.Ready(t.Context(), 1, 1)
	if err != nil || !p.Truncated {
		t.Fatal("truncation lost", err)
	}
}

func TestTaskWritesStayUnknownAndNeverRetry(t *testing.T) {
	for _, raw := range [][]byte{
		nil, []byte(`{`), []byte(`{"schema":"future","run_id":"private"}`),
		taskFixture(t, "error-auth-unclassified"),
		taskFixture(t, "error-permission-unclassified"),
		[]byte(`{"schema":"scion.cli.error/v1","reason":null,"error":"private","exit_code":1}`),
		[]byte(strings.Repeat("x", MaxNotificationOutput+1)),
		[]byte(strings.ReplaceAll(string(taskFixture(t, "claim")), "fixture/repo", "other/repo")),
	} {
		for _, transportErr := range []error{nil, errors.New("private transport detail")} {
			calls := 0
			c, _ := NewTaskClient(func(context.Context, QueryScope, ...string) ([]byte, error) {
				calls++
				return raw, transportErr
			}, QueryScope{}, "fixture/repo")
			_, err := c.Acquire(t.Context(), 2, "worker")
			if !errors.Is(err, ErrTaskUnknown) || strings.Contains(err.Error(), "private") || calls != 1 {
				t.Fatal(err, calls)
			}
			_, err = c.Read(t.Context(), 2)
			if errors.Is(err, ErrTaskUnknown) {
				t.Fatal("read classified as unknown write")
			}
		}
	}
}

func TestTaskVerifiedRejectionsRequireStructuredReason(t *testing.T) {
	for _, tc := range []struct {
		fixture string
		want    error
	}{{"error-already-claimed", ErrTaskConflict}, {"error-claim-lost", ErrTaskOwnershipLost}, {"error-submission-lost", ErrTaskOwnershipLost}} {
		t.Run(tc.fixture, func(t *testing.T) {
			original := taskFixture(t, tc.fixture)
			for _, edit := range []func(map[string]any){
				func(m map[string]any) { m["error"] = "unrelated private diagnostic" },
				func(m map[string]any) { m["reason"] = nil },
				func(m map[string]any) { m["exit_code"] = 4 },
				func(m map[string]any) { m["reason"] = "FUTURE_REASON" },
			} {
				var m map[string]any
				_ = json.Unmarshal(original, &m)
				edit(m)
				b, _ := json.Marshal(m)
				calls := 0
				c, _ := NewTaskClient(func(context.Context, QueryScope, ...string) ([]byte, error) {
					calls++
					return b, errors.New("private native exit diagnostic")
				}, QueryScope{}, "fixture/repo")
				want := ErrTaskUnknown
				if m["reason"] != nil && m["reason"] != "FUTURE_REASON" && m["exit_code"] == float64(1) {
					want = tc.want
				}
				_, err := c.Acquire(t.Context(), 2, "worker")
				if !errors.Is(err, want) || calls != 1 || strings.Contains(err.Error(), "private") {
					t.Fatal("classification used unverified text/status or retried", err, calls)
				}
				if _, err := c.Read(t.Context(), 2); errors.Is(err, ErrTaskConflict) || errors.Is(err, ErrTaskOwnershipLost) {
					t.Fatal("read-only failure acquired mutation semantics", err)
				}
			}
		})
	}
}

func TestTaskRenewAndSubmitRejectMismatchedPrivateHandles(t *testing.T) {
	for _, fixture := range []string{"heartbeat", "submit"} {
		var m map[string]any
		_ = json.Unmarshal(taskFixture(t, fixture), &m)
		if fixture == "heartbeat" {
			m["run_id"] = "different-client"
		} else {
			m["review"] = 99
		}
		b, _ := json.Marshal(m)
		c, _ := NewTaskClient(func(context.Context, QueryScope, ...string) ([]byte, error) { return b, nil }, QueryScope{}, "fixture/repo")
		lease := TaskLease{"fixture/repo", 2, "fixture-run-private", 7}
		var err error
		if fixture == "heartbeat" {
			_, err = c.Renew(t.Context(), lease, TaskCheckpoint{})
		} else {
			_, err = c.Transition(t.Context(), lease, TaskSubmit, 3, "")
		}
		if !errors.Is(err, ErrTaskUnknown) {
			t.Fatal("mismatched lease accepted", err)
		}
	}
}

func TestTaskInspectRequiresPreviouslyKnownLease(t *testing.T) {
	var i map[string]any
	_ = json.Unmarshal(taskFixture(t, "release"), &i)
	var lease TaskClaim
	_ = json.Unmarshal(taskFixture(t, "heartbeat"), &lease)
	i["claim"] = lease
	b, _ := json.Marshal(i)
	c, _ := NewTaskClient(func(context.Context, QueryScope, ...string) ([]byte, error) { return b, nil }, QueryScope{}, "fixture/repo")
	known := lease.Lease()
	other := known
	other.FencingToken++
	for _, tc := range []struct {
		lease *TaskLease
		want  TaskOwnership
	}{{nil, TaskOwnershipUnknown}, {&known, TaskOwned}, {&other, TaskOwnershipLost}} {
		r, err := c.Inspect(t.Context(), 2, tc.lease)
		if err != nil || r.Ownership != tc.want {
			t.Fatal(r.Ownership, err)
		}
	}
}

func TestTaskArgumentsFailBeforeDispatch(t *testing.T) {
	calls := 0
	c, _ := NewTaskClient(func(context.Context, QueryScope, ...string) ([]byte, error) { calls++; return nil, nil }, QueryScope{}, "fixture/repo")
	ctx := t.Context()
	_, _ = c.Ready(ctx, 0, 1)
	_, _ = c.Descendants(ctx, 1, 0)
	_, _ = c.Ready(ctx, 1, MaxTaskLimit+1)
	_, _ = c.Acquire(ctx, 1, "bad\x00label")
	lease := TaskLease{"fixture/repo", 2, "private", 7}
	_, _ = c.Renew(ctx, lease, TaskCheckpoint{Stage: "done"})
	_, _ = c.Renew(ctx, lease, TaskCheckpoint{Branch: "task", Commit: "HEAD"})
	_, _ = c.Transition(ctx, lease, "arbitrary", 0, "")
	_, _ = c.Transition(ctx, lease, TaskSubmit, 0, "")
	_, _ = c.Transition(ctx, lease, TaskRelease, 3, "")
	_, _ = c.Transition(ctx, lease, TaskComplete, 0, "reason")
	foreign := lease
	foreign.Repo = "other/repo"
	_, _ = c.Renew(ctx, foreign, TaskCheckpoint{})
	if calls != 0 {
		t.Fatal("invalid requests dispatched", calls)
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	_, err := c.Acquire(cancelled, 2, "worker")
	if !errors.Is(err, ErrTaskUnavailable) || calls != 0 {
		t.Fatal(err, calls)
	}
}
