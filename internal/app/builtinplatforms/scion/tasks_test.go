package scion

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/scion"
)

func TestTaskLinkResolutionStaysWithSelectedInstance(t *testing.T) {
	source := taskSource()
	ref := taskapi.TaskRef{Provider: "scion", Instance: "https://scion.example.invalid", Scope: "org/group/repo", NativeID: "42"}
	got, err := source.ResolveTaskURL(ref.Instance, source.TaskURL(ref))
	if err != nil || got != ref {
		t.Fatal("native link roundtrip lost nested repository identity", got, err)
	}
	for _, link := range []string{
		"https://other.invalid/org/repo/issues/42",
		"http://scion.example.invalid/org/repo/issues/42",
		"https://user@scion.example.invalid/org/repo/issues/42",
		"https://scion.example.invalid/org/repo/issues/42?account=other",
		"https://scion.example.invalid/org/../repo/issues/42",
		"https://scion.example.invalid/org/repo/issues/0",
	} {
		if _, err := source.ResolveTaskURL(ref.Instance, link); err == nil {
			t.Fatal("invalid or cross-account link accepted", link)
		}
	}
}

func TestTaskFailureAdapterRetainsSafeRenewalDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		name    string
		failure *scion.TaskFailure
		want    error
	}{
		{"timeout", &scion.TaskFailure{Kind: scion.ErrTaskUnknown, TimedOut: true}, context.DeadlineExceeded},
		{"cancelled", &scion.TaskFailure{Kind: scion.ErrTaskUnknown, Canceled: true}, context.Canceled},
		{"invalid-response", &scion.TaskFailure{Kind: scion.ErrTaskUnknown, InvalidResponse: true}, taskapi.ErrInvalidResponse},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := taskError(tc.failure)
			if !errors.Is(err, taskapi.ErrOutcomeUnknown) || !errors.Is(err, tc.want) {
				t.Fatal(err)
			}
		})
	}
}

func TestTaskErrorKeepsVerifiedClaimRejections(t *testing.T) {
	for _, tc := range []struct{ native, want error }{
		{scion.ErrTaskConflict, taskapi.ErrConflict},
		{scion.ErrTaskOwnershipLost, taskapi.ErrOwnershipLost},
		{scion.ErrTaskUnknown, taskapi.ErrOutcomeUnknown},
		{scion.ErrTaskPermission, taskapi.ErrPermissionDenied},
	} {
		if got := taskError(tc.native); !errors.Is(got, tc.want) {
			t.Fatal("native rejection lost its application meaning", got)
		}
	}
}

func TestTaskScopeReadFailureBudget(t *testing.T) {
	query := scion.QueryScope{}
	query.Binding.Account.Provider = "scion"
	query.Binding.Account.Instance = "https://scion.example.invalid"
	root := taskapi.TaskRef{Provider: "scion", Instance: query.Binding.Account.Instance, Scope: "fixture/repo", NativeID: "1"}
	// Exercise the actual profile error boundary without sleeping for the CLI budget.
	_, profile, _ := verificationProfile(t, root.Instance)
	expired, cancel := context.WithTimeout(t.Context(), 0)
	defer cancel()
	timeout := scion.VerifySnapshot(expired, root.Instance, *profile, platform.AccountIdentity{}, "", scion.Definition(os.Args[0]))
	for _, tc := range []struct {
		name          string
		status        int
		failure, want error
	}{
		{"profile-timeout", 0, taskExecutionError(timeout), context.DeadlineExceeded},
		{"identity", 0, taskExecutionError(notificationQueryError("identity_mismatch")), taskapi.ErrPermissionDenied},
		{"denied", 403, nil, taskapi.ErrPermissionDenied},
		{"unavailable", 503, nil, taskapi.ErrUnavailable},
		{"invalid", 200, nil, taskapi.ErrInvalidResponse},
		{"timeout", 0, context.DeadlineExceeded, context.DeadlineExceeded},
		{"cancelled", 0, context.Canceled, context.Canceled},
		{"unknown", 0, errors.New("private"), errUnclassified},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			a, err := NewTaskFacts(root.Scope, func(context.Context, scion.QueryScope, ...string) ([]byte, error) {
				t.Fatal("unexpected CLI")
				return nil, nil
			}, query, func(ctx context.Context, _ string, _ string, _ url.Values, _ []byte) (scion.TaskHTTPResponse, error) {
				calls++
				if _, ok := ctx.Deadline(); !ok {
					t.Fatal("missing deadline")
				}
				return scion.TaskHTTPResponse{Status: tc.status, Data: []byte("private")}, tc.failure
			})
			if err != nil {
				t.Fatal(err)
			}
			_, err = a.ReadScope(t.Context(), taskapi.Scope{Root: root, Limit: 2})
			if !errors.Is(err, tc.want) || calls != 1 || strings.Contains(err.Error(), "private") || errors.Is(err, taskapi.ErrUnavailable) != (tc.want == taskapi.ErrUnavailable || tc.want == context.DeadlineExceeded) {
				t.Fatal(err, calls)
			}
		})
	}
}

func TestTaskFactsBoundedIdentityAndProjection(t *testing.T) {
	fixture := func(name string) []byte {
		t.Helper()
		b, err := os.ReadFile("../../../platform/scion/testdata/tasks/" + name + ".json")
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	calls := 0
	query := scion.QueryScope{}
	query.Binding.Account.Provider = "scion"
	query.Binding.Account.Instance = "https://scion.example.invalid"
	a, err := NewTaskFacts("fixture/repo", func(_ context.Context, q scion.QueryScope, args ...string) ([]byte, error) {
		t.Fatal("facts unexpectedly fell back to incomplete CLI JSON")
		return nil, nil
	}, query, func(_ context.Context, method, path string, q url.Values, body []byte) (scion.TaskHTTPResponse, error) {
		if method != "GET" || len(body) != 0 {
			t.Fatal("fact query became a mutation")
		}
		calls++
		if strings.HasSuffix(path, "/1") {
			return scion.TaskHTTPResponse{Status: 200, Data: fixture("rest-show")}, nil
		}
		return scion.TaskHTTPResponse{Status: 200, Data: fixture("rest-list")}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	root := taskapi.TaskRef{Provider: "scion", Instance: "https://scion.example.invalid", Scope: "fixture/repo", NativeID: "1"}
	scope := taskapi.Scope{Root: root, Limit: 1}
	r, err := a.ReadScope(t.Context(), scope)
	if err != nil || len(r.Tasks) != 1 || !r.Truncated || r.ObservedAt.IsZero() {
		t.Fatal(r, err)
	}
	scope.Limit = 2
	r, err = a.ReadScope(t.Context(), scope)
	if err != nil || len(r.Tasks) != 2 || r.Truncated || r.Tasks[1].Parent == nil || *r.Tasks[1].Parent != root || len(r.Tasks[1].Relations) != 1 {
		t.Fatal(r, err)
	}
	dependency := r.Tasks[1].Relations[0]
	if dependency.Kind != "blocked_by" || dependency.Target == nil || dependency.Target.Scope != "other/repo" || dependency.Target.NativeID != "3" || dependency.UnresolvedTargetID != "" || dependency.State != taskapi.Completed {
		t.Fatal("dependency lost its authoritative repository identity", dependency)
	}
	before := calls
	for _, ref := range []taskapi.TaskRef{
		{Provider: "other", Instance: root.Instance, Scope: root.Scope, NativeID: "1"},
		{Provider: "scion", Instance: "https://other.invalid", Scope: root.Scope, NativeID: "1"},
		{Provider: "scion", Instance: root.Instance, Scope: "other/repo", NativeID: "1"},
		{Provider: "scion", Instance: root.Instance, Scope: root.Scope, NativeID: "01"},
		{Provider: "scion", Instance: root.Instance, Scope: root.Scope, NativeID: "-1"},
	} {
		if _, err := a.Ready(t.Context(), taskapi.Scope{Root: ref, Limit: 2}); !errors.Is(err, taskapi.ErrInvalid) {
			t.Fatal(ref, err)
		}
	}
	if calls != before {
		t.Fatal("invalid identity dispatched")
	}
	if _, err := NewTaskFacts("fixture/repo", func(context.Context, scion.QueryScope, ...string) ([]byte, error) {
		t.Fatal("constructor performed I/O")
		return nil, nil
	}, scion.QueryScope{}, nil); !errors.Is(err, taskapi.ErrInvalid) {
		t.Fatal("missing account admitted", err)
	}
	// Native private values must never enter the application facts projection.
	var i scion.TaskIssue
	_ = json.Unmarshal(fixture("release"), &i)
	var claim scion.TaskClaim
	_ = json.Unmarshal(fixture("heartbeat"), &claim)
	i.Claim = &claim
	var submission scion.TaskSubmission
	_ = json.Unmarshal(fixture("submit"), &submission)
	i.Submission = &submission
	fact := a.fact(i)
	b, _ := json.Marshal(fact)
	for _, private := range []string{"run_id", "RunID", "FencingToken", "fencing_token", claim.RunID, submission.RunID} {
		if strings.Contains(string(b), private) {
			t.Fatal("private lease data leaked")
		}
	}
	if !fact.Claimed || fact.Handoff == nil || fact.Handoff.ReviewID != "3" || fact.State != taskapi.Open {
		t.Fatal("handoff incorrectly became completion")
	}
	i.State = "closed"
	i.CloseReason = "not_planned"
	if a.fact(i).State != taskapi.NotPlanned {
		t.Fatal("not-planned became completed")
	}
	i.CloseReason = "future_reason"
	if a.fact(i).State != taskapi.ClosedUnknown {
		t.Fatal("unknown close reason became completed")
	}
	i.State = "open"
	i.CloseReason = "completed"
	if a.fact(i).State != taskapi.Open {
		t.Fatal("reopened task remained complete")
	}
}
