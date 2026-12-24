package scion

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	native "github.com/go-aie/teamx/internal/platform/scion"
)

func TestCodeReviewConfirmationRetriesOnlyReads(t *testing.T) {
	for _, stage := range []string{"op-status", "show", "branch"} {
		t.Run(stage, func(t *testing.T) {
			f := newNativeReviewFixture(t)
			run := f.a.execute
			attempts := 0
			f.a.execute = func(ctx context.Context, args ...string) ([]byte, error) {
				if f.writes == 1 && (stage == "branch" && args[3] == "branch" || stage != "branch" && args[3] == "review" && args[4] == stage) {
					attempts++
					if attempts < 3 {
						return nil, native.ErrTaskUnavailable
					}
				}
				return run(ctx, args...)
			}
			s, err := f.a.Create(t.Context(), f.q)
			if err != nil || attempts != 3 || f.writes != 1 || s.Head != f.q.Publication.Head.Version {
				t.Fatal(s, err, attempts, f.writes)
			}
		})
	}
}

func TestCodeReviewConfirmationPreservesSafeFailure(t *testing.T) {
	for _, mode := range []string{"permission", "cancelled", "invalid-response", "unavailable"} {
		t.Run(mode, func(t *testing.T) {
			f := newNativeReviewFixture(t)
			run := f.a.execute
			attempts := 0
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			f.a.execute = func(ctx context.Context, args ...string) ([]byte, error) {
				if f.writes == 1 && args[3] == "review" && args[4] == "op-status" {
					attempts++
					switch mode {
					case "permission":
						return nil, &native.TaskFailure{Kind: native.ErrTaskPermission}
					case "cancelled":
						cancel()
						return nil, errors.New("private error")
					case "invalid-response":
						return []byte("private invalid response"), nil
					default:
						return nil, native.ErrTaskUnavailable
					}
				}
				return run(ctx, args...)
			}
			_, err := f.a.Create(ctx, f.q)
			var failure *codeapi.OperationError
			if !errors.As(err, &failure) || failure.Stage != "op_status" || strings.Contains(err.Error(), "private") || f.writes != 1 {
				t.Fatal(err, f.writes)
			}
			want := 1
			if mode == "unavailable" {
				want = 3
			}
			if attempts != want || mode == "permission" && !errors.Is(err, taskapi.ErrPermissionDenied) || mode == "cancelled" && !errors.Is(err, context.Canceled) {
				t.Fatal(err, attempts)
			}
		})
	}
}

type nativeReviewFixture struct {
	t                        *testing.T
	a                        *scionReviews
	q                        codeapi.ReviewWrite
	head, target             string
	revision                 int64
	writes                   int
	lost, unknown, truncated bool
	requests                 map[string]map[string]any
	args                     []string
	mutateStatus             func(map[string]any)
}

func newNativeReviewFixture(t *testing.T) *nativeReviewFixture {
	t.Helper()
	r := codeapi.RepositoryRef{Provider: "scion", Instance: "https://scion.invalid", RepositoryID: "code/independent"}
	head := "c1" + strings.Repeat("b", 64)
	f := &nativeReviewFixture{t: t, head: head, target: "epics/one", requests: map[string]map[string]any{}}
	f.q = codeapi.ReviewWrite{RequestID: "original-create", Publication: codeapi.Publication{RequestID: "original-publication", Head: codeapi.BranchHead{Branch: codeapi.BranchRef{Repository: r, Name: "tasks/one"}, Version: codeapi.VersionRef{Repository: r, ID: head}}, ObservedAt: time.Now().UTC()}, Target: codeapi.BranchRef{Repository: r, Name: f.target}, Title: "Actual change", Body: "Actual checks"}
	f.a = &scionReviews{binding: codeapi.ReviewBinding{Provider: "scion", Instance: r.Instance, Scope: r.RepositoryID, Repository: r}, execute: f.run, fence: func(context.Context) (native.TaskLease, error) {
		return native.TaskLease{Repo: r.RepositoryID, Number: 7, RunID: "private-run", FencingToken: 11}, nil
	}}
	return f
}
func (f *nativeReviewFixture) run(_ context.Context, args ...string) ([]byte, error) {
	f.t.Helper()
	if len(args) < 5 || args[0] != "--json" || args[1] != "--repo" || args[2] != f.a.binding.Scope {
		f.t.Fatal("wrong selected executor", args)
	}
	command := args[3:]
	var out any
	switch command[0] {
	case "branch":
		out = map[string]any{"schema": "scion.cli.branches/v1", "repo": f.a.binding.Scope, "branches": []map[string]string{{"name": "tasks/one", "changeset": f.head}, {"name": f.target, "changeset": "c1" + strings.Repeat("a", 64)}}, "truncated": f.truncated}
	case "review":
		switch command[1] {
		case "create", "push":
			f.writes++
			f.args = append([]string(nil), command...)
			value := func(flag string) string {
				for i, s := range command {
					if s == flag && i+1 < len(command) {
						return command[i+1]
					}
				}
				return ""
			}
			if value("--request-id") == "" || value("--issue") != "7" || !strings.Contains(strings.Join(command, " "), "--run-id=private-run --fencing-token=11") {
				f.t.Fatal("native write lost request/fence")
			}
			operation := "create_review"
			if command[1] == "push" {
				operation = "push_revision"
				f.head = command[3]
			}
			if command[1] == "create" || command[3] != value("--expected-head") {
				f.revision++
			}
			f.requests[value("--request-id")] = map[string]any{"schema": "scion.cli.review-write-status/v1", "repo": f.a.binding.Scope, "request_id": value("--request-id"), "operation": operation, "state": "succeeded", "head": f.head, "review_number": 23, "revision": f.revision}
			if f.lost {
				return nil, errors.New("private native error must not escape")
			}
			out = map[string]string{"ignored": "write response is not a trusted snapshot"}
		case "show":
			out = map[string]any{"schema": "scion.cli.review/v1", "repo": f.a.binding.Scope, "number": 23, "head": f.head, "target": f.target, "revision": f.revision, "state": "open"}
		case "op-status":
			v := f.requests[command[2]]
			if v == nil || f.unknown {
				v = map[string]any{"schema": "scion.cli.review-write-status/v1", "repo": f.a.binding.Scope, "request_id": command[2], "state": "unknown"}
			}
			copy := map[string]any{}
			for k, x := range v {
				copy[k] = x
			}
			if f.mutateStatus != nil {
				f.mutateStatus(copy)
			}
			out = copy
		default:
			f.t.Fatal("unexpected review command", command)
		}
	default:
		f.t.Fatal("unexpected native command", command)
	}
	return json.Marshal(out)
}
func TestCodeReviewLostCreateResponse(t *testing.T) {
	for _, mode := range []string{"confirmed", "wrong_request", "wrong_target", "unknown", "cancelled", "denied"} {
		t.Run(mode, func(t *testing.T) {
			f := newNativeReviewFixture(t)
			f.lost = true
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			reads := 0
			f.a.execute = func(ctx context.Context, args ...string) ([]byte, error) {
				if f.writes > 0 {
					reads++
					if reads == 1 && !reflect.DeepEqual(args[3:], []string{"review", "op-status", f.q.RequestID}) {
						t.Fatal(args)
					}
				}
				data, err := f.run(ctx, args...)
				if args[4] == "create" {
					switch mode {
					case "wrong_request":
						f.mutateStatus = func(v map[string]any) { v["request_id"] = "other" }
					case "wrong_target":
						f.target = "other"
					case "unknown":
						f.unknown = true
					case "cancelled":
						cancel()
					case "denied":
						return nil, taskapi.ErrPermissionDenied
					}
				}
				return data, err
			}
			s, err := f.a.Create(ctx, f.q)
			if f.writes != 1 || (reads == 0) != (mode == "cancelled" || mode == "denied") {
				t.Fatalf("writes=%d reads=%d", f.writes, reads)
			}
			if mode == "confirmed" {
				if err != nil || s.Token != "1" || s.Target.Branch != f.q.Target || s.Head != f.q.Publication.Head.Version {
					t.Fatal(s, err)
				}
			} else if !errors.Is(err, codeapi.ErrOutcomeUnknown) || strings.Contains(err.Error(), "private") {
				t.Fatal(err)
			}
		})
	}
}

func TestCodeReviewCandidateBranchTips(t *testing.T) {
	f := newNativeReviewFixture(t)
	f.revision = 1
	lists := 0
	f.a.execute = func(ctx context.Context, args ...string) ([]byte, error) {
		if args[3] == "branch" {
			lists++
			// A new publication can precede the corresponding Review update.
			return f.run(ctx, args...)
		}
		old := f.head
		f.head = "c1" + strings.Repeat("c", 64)
		defer func() { f.head = old }()
		return f.run(ctx, args...)
	}
	source := f.q.Publication.Head.Branch
	read := func() (codeapi.ReviewCandidate, error) {
		return f.a.ReadCandidate(t.Context(), f.a.ref("23"), source)
	}
	pair, err := read()
	if err != nil || lists != 1 || pair.Source.Head != f.q.Publication.Head || pair.Review.Snapshot.Head.ID != "c1"+strings.Repeat("c", 64) || pair.Review.Snapshot.Target.Branch != f.q.Target || pair.Source.ObservedAt.IsZero() {
		t.Fatal(pair, lists, err)
	}
	f.truncated = true
	if _, err := read(); !errors.Is(err, taskapi.ErrInvalidResponse) {
		t.Fatal("accepted partial list", err)
	}
	f.truncated = false
	source.Name = "missing"
	if _, err := read(); !errors.Is(err, codeapi.ErrConflict) {
		t.Fatal("accepted missing source", err)
	}
	source = f.q.Publication.Head.Branch
	source.Repository.RepositoryID = "other/repo"
	if _, err := read(); !errors.Is(err, codeapi.ErrInvalid) || lists != 3 {
		t.Fatal("read unrelated repository", err, lists)
	}
}

func TestCodeReviewNativeCreateUpdateAndReadonlyRecovery(t *testing.T) {
	f := newNativeReviewFixture(t)
	f.lost, f.unknown = true, true
	if _, err := f.a.Create(t.Context(), f.q); !errors.Is(err, codeapi.ErrOutcomeUnknown) || strings.Contains(err.Error(), "private") {
		t.Fatal(err)
	}
	f.lost, f.unknown = false, false
	s, err := f.a.InspectWrite(t.Context(), f.q)
	if err != nil {
		t.Fatal(err)
	}
	expected := []string{"review", "create", f.q.Publication.Head.Version.ID, "--target", "epics/one", "--title", f.q.Title, "--description", f.q.Body, "--request-id", "original-create", "--issue", "7", "--run-id=private-run", "--fencing-token=11"}
	if !reflect.DeepEqual(f.args, expected) || f.writes != 1 || s.Token != "1" || s.Head != f.q.Publication.Head.Version || s.Target.Branch != f.q.Target {
		t.Fatal(f.args, s)
	}
	f.q.Existing = &s
	f.q.RequestID = "original-update"
	f.q.Publication.RequestID = "publication-two"
	f.q.Publication.Head.Version.ID = "c1" + strings.Repeat("c", 64)
	f.head = f.q.Publication.Head.Version.ID
	// Review head remains old until push; native branch read observes the new
	// publication, while show still names the old Review head.
	original := f.a.execute
	shows := 0
	f.a.execute = func(ctx context.Context, args ...string) ([]byte, error) {
		if len(args) > 4 && args[3] == "review" && args[4] == "show" && f.revision == 1 {
			shows++
			if shows == 1 {
				return nil, context.DeadlineExceeded
			}
			b, e := original(ctx, args...)
			var v map[string]any
			_ = json.Unmarshal(b, &v)
			v["head"] = s.Head.ID
			b, _ = json.Marshal(v)
			return b, e
		}
		return original(ctx, args...)
	}
	updated, err := f.a.Update(t.Context(), f.q)
	if err != nil {
		t.Fatal(err)
	}
	expected = []string{"review", "push", "23", f.q.Publication.Head.Version.ID, "--expected-revision", "1", "--expected-head", s.Head.ID, "--request-id", "original-update", "--issue", "7", "--run-id=private-run", "--fencing-token=11"}
	if shows != 2 || f.writes != 2 || !reflect.DeepEqual(expected, f.args) || updated.Review != s.Review || updated.Token != "2" {
		t.Fatal(f.args, updated)
	}
	if _, err = f.a.InspectWrite(t.Context(), f.q); err != nil || f.writes != 2 {
		t.Fatal(err)
	}
	if _, err = f.a.Merge(t.Context(), codeapi.MergeRequest{}); !errors.Is(err, codeapi.ErrUnsupported) {
		t.Fatal("target gate relaxed", err)
	}
	if _, err = f.a.InspectMerge(t.Context(), codeapi.MergeRequest{}); !errors.Is(err, codeapi.ErrUnsupported) || f.writes != 2 {
		t.Fatal("unproven native merge recovery/write enabled", err)
	}
}
func TestCodeReviewNativeSupplementalVerification(t *testing.T) {
	f := newNativeReviewFixture(t)
	s, err := f.a.Create(t.Context(), f.q)
	if err != nil {
		t.Fatal(err)
	}
	f.q.Existing = &s
	f.q.RequestID = "supplemental-check"
	f.q.Publication.RequestID = "publication-two"
	got, err := f.a.Update(t.Context(), f.q)
	if err != nil || !got.SameCandidate(s) {
		t.Fatal(got, err)
	}
	if got, err = f.a.InspectWrite(t.Context(), f.q); err != nil || !got.SameCandidate(s) {
		t.Fatal(got, err)
	}
	f.mutateStatus = func(v map[string]any) { delete(v, "revision") }
	if _, err = f.a.InspectWrite(t.Context(), f.q); err == nil {
		t.Fatal("accepted unchanged revision without a matching receipt")
	}
	f.mutateStatus = nil
	f.revision++
	if _, err = f.a.InspectWrite(t.Context(), f.q); err == nil || f.writes != 2 {
		t.Fatal("accepted later revision or repeated a write", err, f.writes)
	}
}

func TestCodeReviewNativeRecoveryRejectsAmbiguousOrDriftedFacts(t *testing.T) {
	for _, mode := range []string{"unknown", "request", "operation", "repo", "head", "review", "target", "later-revision", "truncated"} {
		t.Run(mode, func(t *testing.T) {
			f := newNativeReviewFixture(t)
			s, err := f.a.Create(t.Context(), f.q)
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "unknown":
				f.unknown = true
			case "target":
				f.target = "other"
			case "later-revision":
				f.revision = 2
			case "truncated":
				f.truncated = true
			default:
				f.mutateStatus = func(v map[string]any) {
					switch mode {
					case "request":
						v["request_id"] = "other"
					case "operation":
						v["operation"] = "push_revision"
					case "repo":
						v["repo"] = "other"
					case "head":
						v["head"] = "c1" + strings.Repeat("c", 64)
					case "review":
						v["review_number"] = 24
					}
				}
			}
			if _, err = f.a.InspectWrite(t.Context(), f.q); err == nil {
				t.Fatal("ambiguous intent or snapshot accepted", s)
			}
			if f.writes != 1 {
				t.Fatal("inspection wrote")
			}
		})
	}
}
func TestCodeReviewNativePrewriteRejections(t *testing.T) {
	for _, mode := range []string{"wrong-publication", "target", "foreign-repo", "missing-fence", "lost-fence", "invalid-token", "stale-version", "update-source", "update-truncated"} {
		t.Run(mode, func(t *testing.T) {
			f := newNativeReviewFixture(t)
			switch mode {
			case "wrong-publication":
				f.q.Publication.Head.Version.ID = "c1" + strings.Repeat("c", 64)
			case "target":
				f.q.Target = f.q.Publication.Head.Branch
			case "foreign-repo":
				f.q.Target.Repository.RepositoryID = "other"
			case "missing-fence":
				f.a.fence = nil
			case "lost-fence":
				f.a.fence = func(context.Context) (native.TaskLease, error) {
					return native.TaskLease{}, errors.New("ownership rejected")
				}
			case "invalid-token", "stale-version", "update-source", "update-truncated":
				s, err := f.a.Create(t.Context(), f.q)
				if err != nil {
					t.Fatal(err)
				}
				f.q.Existing = &s
				switch mode {
				case "invalid-token":
					f.q.Existing.Token = "old-token"
				case "stale-version":
					f.q.Existing.Token = "2"
				case "update-source":
					f.q.Publication.Head.Version.ID = "c1" + strings.Repeat("d", 64)
				case "update-truncated":
					f.truncated = true
				}
				f.writes = 0
			}
			var err error
			if f.q.Existing == nil {
				_, err = f.a.Create(t.Context(), f.q)
			} else {
				_, err = f.a.Update(t.Context(), f.q)
			}
			if err == nil || !errors.Is(err, codeapi.ErrNotApplied) || f.writes != 0 {
				t.Fatal(err, f.writes)
			}
		})
	}
}

func TestCodeReviewNativePrewriteReads(t *testing.T) {
	for _, mode := range []string{"timeout", "unavailable", "fence-drift", "mixed"} {
		t.Run(mode, func(t *testing.T) {
			f := newNativeReviewFixture(t)
			run, fence := f.a.execute, f.a.fence
			reads := 0
			f.a.execute = func(ctx context.Context, args ...string) ([]byte, error) {
				if f.writes == 0 && args[3] == "branch" {
					reads++
					if mode == "timeout" && reads == 1 {
						return nil, context.DeadlineExceeded
					}
					if mode == "unavailable" || mode == "mixed" && reads > 1 {
						return nil, taskapi.ErrUnavailable
					}
				}
				return run(ctx, args...)
			}
			f.a.fence = func(ctx context.Context) (native.TaskLease, error) {
				if (mode == "fence-drift" || mode == "mixed") && reads == 1 {
					f.head = "c1" + strings.Repeat("d", 64)
					return native.TaskLease{}, taskapi.ErrUnavailable
				}
				return fence(ctx)
			}
			s, err := f.a.Create(t.Context(), f.q)
			switch mode {
			case "timeout":
				if err != nil || reads != 2 || f.writes != 1 || s.Head != f.q.Publication.Head.Version {
					t.Fatal(err, reads, f.writes)
				}
			case "unavailable", "mixed":
				var op *codeapi.OperationError
				if !errors.Is(err, codeapi.ErrNotApplied) || !errors.As(err, &op) || !op.ReadRetriesExhausted || reads != 3 || f.writes != 0 {
					t.Fatal(err, reads, f.writes)
				}
			case "fence-drift":
				if !errors.Is(err, codeapi.ErrNotApplied) || !errors.Is(err, codeapi.ErrConflict) || reads != 2 || f.writes != 0 {
					t.Fatal(err, reads, f.writes)
				}
			}
		})
	}
}

type branchExit struct {
	error
	code int
}

func (e branchExit) ExitCode() int { return e.code }
func (branchExit) ExitOutput() []byte {
	return []byte(`{"schema":"scion.cli.error/v1","reason":"PERMISSION_DENIED","exit_code":5}`)
}

func TestScionBranchReadBudget(t *testing.T) {
	for _, entry := range []string{"repository", "review"} {
		for _, tc := range []struct {
			name, reason string
			calls        int
		}{
			{"profile-timeout", "timeout", 2}, {"identity", "permission_denied", 1}, {"once", "", 2}, {"timeout", "timeout", 2}, {"cancel", "cancelled", 1}, {"expired", "timeout", 0},
			{"permission", "permission_denied", 1}, {"lost", "ownership_lost", 1}, {"invalid", "invalid_response", 1},
			{"credential", "permission_denied", 1}, {"truncated", "truncated", 1}, {"unknown", "unclassified", 1}, {"output", "output_limit", 1},
		} {
			t.Run(entry+"/"+tc.name, func(t *testing.T) {
				f := newNativeReviewFixture(t)
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				if tc.name == "expired" {
					var stop context.CancelFunc
					ctx, stop = context.WithTimeout(ctx, 0)
					defer stop()
				}
				calls := 0
				f.a.execute = func(ctx context.Context, args ...string) ([]byte, error) {
					calls++
					switch tc.name {
					case "once":
						if calls == 1 {
							if entry == "repository" {
								return nil, branchExit{errors.New("private"), 4}
							}
							return nil, accountProcess().Error(4, nil, nil)
						}
					case "timeout":
						return nil, context.DeadlineExceeded
					case "cancel":
						cancel()
					case "permission":
						return nil, branchExit{errors.New("private"), 5}
					case "profile-timeout":
						return nil, accountProcess().Error(0, nil, errors.New("timeout"))
					case "identity":
						return nil, accountProcess().Error(0, nil, errors.New("identity_mismatch"))
					case "credential":
						return nil, accountProcess().Error(0, nil, errors.New("credential_rejected"))
					case "lost":
						return nil, native.ErrTaskOwnershipLost
					case "invalid":
						return []byte("private"), nil
					case "truncated":
						f.truncated = true
					case "unknown":
						return nil, errors.New("private")
					case "output":
						return nil, notificationQueryError("output_limit")
					}
					return f.run(ctx, args...)
				}
				read := f.a.branches
				if entry == "repository" {
					a := scionPreparation{binding: codeapi.RepositoryBinding{Repository: f.a.binding.Repository}, run: func(ctx context.Context, _ string, args ...string) ([]byte, error) { return f.a.execute(ctx, args...) }}
					read = a.branches
				}
				tips, err := read(ctx)
				var op *codeapi.OperationError
				if calls != tc.calls {
					t.Fatal(calls, err)
				}
				if tc.reason == "" {
					if err != nil || tips["tasks/one"] != f.head {
						t.Fatal(tips, err)
					}
					return
				}
				if !errors.As(err, &op) || op.Reason != tc.reason || strings.Contains(err.Error(), "private") || errors.Is(err, codeapi.ErrConflict) || op.ReadRetriesExhausted != (tc.calls == 2) {
					t.Fatal(calls, err)
				}
			})
		}
	}
}

func TestPreparedReviewDiff(t *testing.T) {
	for _, mode := range []string{"empty", "mismatch", "changed"} {
		t.Run(mode, func(t *testing.T) {
			f := newNativeReviewFixture(t)
			f.q.Publication.PreparedFrom = "original-preparation"
			f.a.managed = &scionManagedReviews{r: f.a, operations: codeOperationMemory{}}
			// Stop at the next gate. Only a matching nonempty diff may reach it.
			reached := false
			f.a.managed.access.Execute = func(context.Context, ...string) ([]byte, error) {
				reached = true
				return nil, taskapi.ErrPermissionDenied
			}
			f.a.execute = func(ctx context.Context, args ...string) ([]byte, error) {
				if args[3] != "diff" {
					return f.run(ctx, args...)
				}
				from := "c1" + strings.Repeat("a", 64)
				if !reflect.DeepEqual(args[3:], []string{"diff", from, f.head, "--name-only"}) {
					t.Fatal(args)
				}
				d := scionDelta{Schema: "scion.cli.diff/v1", From: from, To: f.head, Files: []scionDeltaFile{}}
				if mode != "empty" {
					d.Files = append(d.Files, scionDeltaFile{Path: "real", Status: "A"})
				}
				if mode == "mismatch" {
					d.From = f.head
				}
				return json.Marshal(d)
			}
			_, err := f.a.Create(t.Context(), f.q)
			if !errors.Is(err, codeapi.ErrNotApplied) || f.writes != 0 || reached != (mode == "changed") || mode == "empty" && !strings.Contains(err.Error(), "no_target_diff") {
				t.Fatal(err, reached)
			}
		})
	}
}

func TestIndependentReviewIntent(t *testing.T) {
	f := newNativeReviewFixture(t)
	store := codeOperationMemory{}
	a := scionManagedReviews{r: f.a, operations: store}
	a.access.Account.Identity.ID.Value = "author"
	id, err := a.reviewID(f.q, true)
	if err != nil || id == "" || id == f.q.RequestID {
		t.Fatal(id, err)
	}
	restored := a
	if got, err := restored.reviewID(f.q, false); err != nil || got != id {
		t.Fatal("lost native ID", err)
	}
	if _, err := restored.reviewID(f.q, true); !errors.Is(err, codeapi.ErrOutcomeUnknown) {
		t.Fatal("duplicate create", err)
	}
	changed := f.q
	changed.Body += " edited"
	if _, err := restored.reviewID(changed, false); err == nil {
		t.Fatal("changed request")
	}
	restored.access.Account.Identity.ID.Value = "other"
	if _, err := restored.reviewID(f.q, false); err == nil {
		t.Fatal("changed subject")
	}
}
