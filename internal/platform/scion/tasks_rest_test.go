package scion

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func taskRESTClient(t *testing.T, run TaskHTTPExecute) *TaskClient {
	t.Helper()
	c, err := NewTaskClientWithREST(func(context.Context, QueryScope, ...string) ([]byte, error) {
		t.Fatal("REST facts fell back to incomplete CLI output")
		return nil, nil
	}, QueryScope{}, "fixture/repo", run)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestTaskRESTFactsAndPrivateOwnership(t *testing.T) {
	for _, fixture := range []string{"rest-child", "rest-owned", "rest-submitted"} {
		t.Run(fixture, func(t *testing.T) {
			c := taskRESTClient(t, func(ctx context.Context, method, path string, q url.Values, body []byte) (TaskHTTPResponse, error) {
				if _, ok := ctx.Deadline(); !ok || method != "GET" || path != "/api/v1/repos/fixture/repo/-/issues/2" || len(q) != 0 || len(body) != 0 {
					t.Fatal("unbounded or wrong REST read")
				}
				return TaskHTTPResponse{200, taskFixture(t, fixture)}, nil
			})
			i, err := c.Read(t.Context(), 2)
			if err != nil || len(*i.Relations) != 1 || (*i.Relations)[0].Repo != "other/repo" {
				t.Fatal("native relation scope lost", err)
			}
			unknown, err := c.Inspect(t.Context(), 2, nil)
			if err != nil || unknown.Ownership != TaskOwnershipUnknown {
				t.Fatal("read adopted an unowned private handle", err)
			}
			if fixture == "rest-owned" {
				owned, err := c.Inspect(t.Context(), 2, ptrLease(i.Claim.Lease()))
				if err != nil || owned.Ownership != TaskOwned {
					t.Fatal(err)
				}
			}
			if fixture == "rest-submitted" && (i.Submission == nil || i.Submission.Review != 3 || i.State != "open") {
				t.Fatal("Review handoff became done")
			}
		})
	}
	c := taskRESTClient(t, func(_ context.Context, method, path string, q url.Values, _ []byte) (TaskHTTPResponse, error) {
		if method != "GET" || path != "/api/v1/repos/fixture/repo/-/issues" || q.Get("readyOnly") != "true" || q.Get("epicNumber") != "1" {
			t.Fatal("ready was not delegated to native Hub filter")
		}
		return TaskHTTPResponse{200, taskFixture(t, "rest-list")}, nil
	})
	if page, err := c.Ready(t.Context(), 1, 10); err != nil || len(page.Issues) != 1 || page.Truncated {
		t.Fatal(page, err)
	}
}
func ptrLease(l TaskLease) *TaskLease { return &l }

func TestTaskRESTRejectsIncompleteOrAmbiguousFacts(t *testing.T) {
	for _, edit := range []func(map[string]any){
		func(m map[string]any) { m["issue"].(map[string]any)["repo"] = "wrong/repo" },
		func(m map[string]any) { m["issue"].(map[string]any)["number"] = float64(2) },
		func(m map[string]any) { m["issue"].(map[string]any)["number"] = "02" },
		func(m map[string]any) { m["issue"].(map[string]any)["state"] = "ISSUE_STATE_UNSPECIFIED" },
		func(m map[string]any) { delete(m["issue"].(map[string]any), "state") },
		func(m map[string]any) {
			delete(m["issue"].(map[string]any)["relations"].([]any)[0].(map[string]any), "repo")
		},
		func(m map[string]any) {
			m["issue"].(map[string]any)["relations"].([]any)[0].(map[string]any)["repo"] = "../repo"
		},
		func(m map[string]any) { m["error"] = map[string]any{"code": "INTERNAL"} },
	} {
		var m map[string]any
		_ = json.Unmarshal(taskFixture(t, "rest-child"), &m)
		edit(m)
		b, _ := json.Marshal(m)
		c := taskRESTClient(t, func(context.Context, string, string, url.Values, []byte) (TaskHTTPResponse, error) {
			return TaskHTTPResponse{200, b}, nil
		})
		if _, err := c.Read(t.Context(), 2); !errors.Is(err, ErrTaskResponse) {
			t.Fatal("incomplete fact accepted", err)
		}
	}
}

func TestTaskRESTPaginationAndChanges(t *testing.T) {
	for _, mode := range []string{"complete", "bounded", "total-changed", "duplicate", "cursor-loop", "missing-cursor", "root-in-descendants"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			c := taskRESTClient(t, func(_ context.Context, method, path string, q url.Values, _ []byte) (TaskHTTPResponse, error) {
				calls++
				if method != "GET" || q.Get("state") != "all" || q.Get("epicNumber") != "1" {
					t.Fatal("wrong native scope")
				}
				var page map[string]any
				_ = json.Unmarshal(taskFixture(t, "rest-list"), &page)
				page["totalCount"] = "2"
				if calls == 1 {
					page["nextPageToken"] = "cursor-A"
				} else {
					page["issues"].([]any)[0].(map[string]any)["number"] = "3"
				}
				switch mode {
				case "total-changed":
					if calls == 2 {
						page["totalCount"] = "3"
					}
				case "duplicate":
					if calls == 2 {
						page["issues"].([]any)[0].(map[string]any)["number"] = "2"
					}
				case "cursor-loop":
					page["nextPageToken"] = "cursor-A"
				case "missing-cursor":
					delete(page, "nextPageToken")
				case "root-in-descendants":
					page["issues"].([]any)[0].(map[string]any)["number"] = "1"
				}
				b, _ := json.Marshal(page)
				return TaskHTTPResponse{200, b}, nil
			})
			limit := 10
			if mode == "bounded" {
				limit = 1
			}
			page, err := c.Descendants(t.Context(), 1, limit)
			switch mode {
			case "complete":
				if err != nil || page.Truncated || len(page.Issues) != 2 || calls != 2 {
					t.Fatal(page, err, calls)
				}
			case "bounded", "missing-cursor":
				if err != nil || !page.Truncated || len(page.Issues) != 1 || calls != 1 {
					t.Fatal(page, err, calls)
				}
			default:
				if !errors.Is(err, ErrTaskResponse) {
					t.Fatal("ambiguous pagination accepted", page, err)
				}
			}
		})
	}
}

func TestTaskRESTCloseErrorsAndLostResponseNeverRetry(t *testing.T) {
	lease := TaskLease{"fixture/repo", 2, "private-run", 9}
	for _, tc := range []struct {
		name      string
		status    int
		body      []byte
		transport error
		want      error
	}{
		{"success", 200, taskFixture(t, "rest-closed"), nil, nil},
		{"old-owner", 409, []byte(`{"error":{"code":"ABORTED","reason":"CLAIM_LOST","message":"private detail"}}`), nil, ErrTaskOwnershipLost},
		{"permission", 403, []byte(`{"error":{"code":"PERMISSION_DENIED","message":"private detail"}}`), nil, ErrTaskPermission},
		{"wrong-reason", 409, []byte(`{"error":{"code":"ABORTED","reason":"FUTURE","message":"CLAIM_LOST private detail"}}`), nil, ErrTaskUnknown},
		{"lost-response", 200, taskFixture(t, "rest-closed"), errors.New("private transport"), ErrTaskUnknown},
		{"invalid-response", 200, []byte(`{`), nil, ErrTaskUnknown},
		{"still-open", 200, taskFixture(t, "rest-child"), nil, ErrTaskUnknown},
		{"wrong-identity", 200, taskFixture(t, "rest-show"), nil, ErrTaskUnknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			c := taskRESTClient(t, func(_ context.Context, method, path string, q url.Values, b []byte) (TaskHTTPResponse, error) {
				calls++
				var close taskCloseBody
				if method != "PATCH" || path != "/api/v1/repos/fixture/repo/-/issues/2" || len(q) != 0 || json.Unmarshal(b, &close) != nil || close.RunID != lease.RunID || close.FencingToken != "9" || close.State != "ISSUE_STATE_CLOSED" {
					t.Fatal("close lost its exact private fence")
				}
				return TaskHTTPResponse{tc.status, tc.body}, tc.transport
			})
			r, err := c.Transition(t.Context(), lease, TaskCloseCompleted, 0, "")
			if !errors.Is(err, tc.want) || calls != 1 {
				t.Fatal("outcome changed or mutation retried", err, calls)
			}
			if err != nil && strings.Contains(err.Error(), "private") {
				t.Fatal("diagnostic leaked")
			}
			if err == nil && (r.Issue == nil || r.Issue.CloseReason != "completed") {
				t.Fatal("close lacked task facts")
			}
		})
	}
}

type taskRoundTrip func(*http.Request) (*http.Response, error)

func (f taskRoundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestTaskPreparedHTTPKeepsOriginAndFiniteOperations(t *testing.T) {
	private := t.TempDir()
	credential := filepath.Join(private, "credential.json")
	if err := os.WriteFile(credential, []byte(`{"https://scion.invalid":"selected-token","https://other.invalid":"other-token"}`), 0600); err != nil {
		t.Fatal(err)
	}
	calls := 0
	var failure error
	run, err := TaskHTTPFromPrepared("https://scion.invalid", "fixture/repo", Values("https://scion.invalid", credential), taskRoundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.URL.Scheme != "https" || r.URL.Host != "scion.invalid" || r.Header.Get("Authorization") != "Bearer selected-token" {
			t.Fatal("account or destination changed")
		}
		if failure != nil {
			return nil, failure
		}
		return &http.Response{StatusCode: 302, Header: http.Header{"Location": {"https://other.invalid/steal"}}, Body: io.NopCloser(strings.NewReader("redirect")), Request: r}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	base := taskAPIPath("fixture/repo")
	for _, path := range []string{"https://other.invalid/steal", base + "/../2", base + "/02", taskAPIPath("other/repo") + "/2"} {
		if _, err := run(t.Context(), "GET", path, nil, nil); !errors.Is(err, ErrTaskRequest) {
			t.Fatal("non-scoped request admitted", err)
		}
	}
	if _, err := run(t.Context(), "PATCH", base+"/2", nil, []byte(`{"state":"ISSUE_STATE_CLOSED"}`)); !errors.Is(err, ErrTaskRequest) {
		t.Fatal("unfenced close admitted", err)
	}
	if calls != 0 {
		t.Fatal("invalid requests reached transport")
	}
	if r, err := run(t.Context(), "GET", base+"/2", nil, nil); err != nil || r.Status != 302 || calls != 1 {
		t.Fatal("redirect followed or request failed", r.Status, err, calls)
	}
	for _, tc := range []struct{ cause, want error }{{context.DeadlineExceeded, context.DeadlineExceeded}, {io.EOF, ErrTaskUnavailable}, {errors.New("private"), ErrTaskUnclassified}} {
		failure = tc.cause
		if _, err := run(t.Context(), "GET", base+"/2", nil, nil); !errors.Is(err, tc.want) || strings.Contains(err.Error(), "private") {
			t.Fatal(err)
		}
	}
}
