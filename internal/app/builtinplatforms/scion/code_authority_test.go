package scion

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	native "github.com/go-aie/teamx/internal/platform/scion"
)

type codeClaimDisk struct {
	dir     string
	failAck bool
}

func (s *codeClaimDisk) Load(_ context.Context, ref taskapi.ClaimRef) ([]byte, error) {
	return os.ReadFile(filepath.Join(s.dir, string(ref)))
}
func (s *codeClaimDisk) Save(_ context.Context, ref taskapi.ClaimRef, data []byte) error {
	var v privateTaskClaim
	_ = json.Unmarshal(data, &v)
	if s.failAck && v.Code != nil && v.Code.Completion != nil && v.Code.Completion.Ack != nil {
		return errors.New("injected acknowledgement persistence failure")
	}
	return os.WriteFile(filepath.Join(s.dir, string(ref)), data, 0600)
}

type codeAuthorityFixture struct {
	t                          *testing.T
	a                          *retainedClaimAuthority
	store                      *codeClaimDisk
	q                          taskapi.CompletionRequest
	issue                      native.TaskIssue
	timeline                   []map[string]any
	lease                      native.TaskClaim
	writes, renews, issueReads int
	renewArgs                  []string
	landed, lose               bool
	forbidPostCloseRead        bool
	renewError, inspectError   error
}

func codeAuthorityTest(t *testing.T) *codeAuthorityFixture {
	t.Helper()
	f := &codeAuthorityFixture{t: t, store: &codeClaimDisk{dir: t.TempDir()}}
	r := codeapi.RepositoryRef{Provider: "scion", Instance: "https://scion.invalid", RepositoryID: "fixture/repo"}
	task := taskapi.TaskRef{Provider: r.Provider, Instance: r.Instance, Scope: r.RepositoryID, NativeID: "7"}
	now := time.Now().UnixMilli()
	rels := []native.TaskRelation{}
	f.lease = native.TaskClaim{Repo: task.Scope, Number: 7, RunID: "private-original-run", FencingToken: 11, Claimed: now - 1000, Heartbeat: now, Expires: now + 300000}
	f.issue = native.TaskIssue{Schema: "scion.cli.issue/v1", Repo: task.Scope, Number: 7, Title: "Change", State: "open", Kind: "task", Created: now - 2000, Updated: now - 2000, Relations: &rels, Claim: &f.lease}
	f.timeline = []map[string]any{{"kind": "created", "actor": "author", "detail": "", "created_at_ms": f.issue.Created}}
	snapshot := codeapi.ReviewSnapshot{Review: codeapi.ReviewRef{Provider: r.Provider, Instance: r.Instance, Scope: r.RepositoryID, NativeID: "23", Repository: r}, Head: codeapi.VersionRef{Repository: r, ID: "c1" + strings.Repeat("b", 64)}, Target: codeapi.BranchHead{Branch: codeapi.BranchRef{Repository: r, Name: "epic"}, Version: codeapi.VersionRef{Repository: r, ID: "c1" + strings.Repeat("a", 64)}}, Token: "1", State: codeapi.ReviewOpen, ObservedAt: time.Now().UTC()}
	result := codeapi.VersionRef{Repository: r, ID: "c1" + strings.Repeat("c", 64)}
	f.q = taskapi.CompletionRequest{Task: task, RequestID: "complete-one", ClaimRef: "original-claim", Merge: codeapi.MergeResult{RequestID: "merge-one", State: codeapi.MergeApplied, Snapshot: snapshot, AuthorHead: snapshot.Head, TargetBefore: snapshot.Target.Version, Result: &result, ObservedAt: time.Now().UTC()}}
	query := native.QueryScope{}
	query.Binding.Account.Provider, query.Binding.Account.Instance = r.Provider, r.Instance
	facts, err := NewTaskFacts(r.RepositoryID, func(ctx context.Context, _ native.QueryScope, args ...string) ([]byte, error) {
		return f.run(ctx, args...)
	}, query, f.rest)
	if err != nil {
		t.Fatal(err)
	}
	f.a = &retainedClaimAuthority{claims: &taskClaims{facts: facts, store: f.store}, subject: "author", execute: f.run}
	v := privateTaskClaim{Task: task, Lease: f.lease.Lease(), Code: &privateCodeClaim{Protocol: "retained-claim/v1", Subject: "author", Stage: "editing"}}
	if err := f.a.save(t.Context(), f.q.ClaimRef, v); err != nil {
		t.Fatal(err)
	}
	return f
}
func (f *codeAuthorityFixture) run(_ context.Context, args ...string) ([]byte, error) {
	f.t.Helper()
	if len(args) < 5 || args[0] != "--json" || args[2] != f.q.Task.Scope {
		f.t.Fatal("wrong account execution", args)
	}
	var out any
	switch args[3] + " " + args[4] {
	case "review show":
		if f.issue.State == "closed" && f.forbidPostCloseRead {
			f.t.Fatal("post-close read in write turn")
		}
		state, result := "open", ""
		if f.landed {
			state, result = "landed", f.q.Merge.Result.ID
		}
		out = map[string]any{"schema": "scion.cli.review/v1", "repo": f.q.Task.Scope, "number": 23, "head": f.q.Merge.AuthorHead.ID, "target": "epic", "revision": 1, "state": state, "landed": result}
	case "issue show":
		b, _ := json.Marshal(f.issue)
		var v map[string]any
		_ = json.Unmarshal(b, &v)
		v["timeline"] = f.timeline
		out = v
	case "issue claim":
		if len(args) < 6 || args[5] != "heartbeat" {
			f.t.Fatal("unexpected claim mutation", args)
		}
		f.renews++
		f.renewArgs = append([]string(nil), args...)
		if f.renewError != nil {
			return nil, f.renewError
		}
		c := f.lease
		c.Schema = "scion.cli.issue-claim/v1"
		i := f.issue
		c.Issue = &i
		out = c
	default:
		f.t.Fatal("unexpected native mutation", args)
	}
	return json.Marshal(out)
}
func (f *codeAuthorityFixture) rest(_ context.Context, method, path string, _ url.Values, body []byte) (native.TaskHTTPResponse, error) {
	f.t.Helper()
	if method == "GET" {
		f.issueReads++
	}
	if method == "GET" && f.inspectError != nil {
		return native.TaskHTTPResponse{}, f.inspectError
	}
	if !strings.HasSuffix(path, "/7") {
		f.t.Fatal(path)
	}
	if method == "PATCH" {
		f.writes++
		var q map[string]string
		_ = json.Unmarshal(body, &q)
		if q["runId"] != f.lease.RunID || q["fencingToken"] != "11" {
			f.t.Fatal("close lost original private fence")
		}
		f.issue.State, f.issue.CloseReason, f.issue.ClosedBy = "closed", "completed", "author"
		f.issue.Closed = time.Now().UnixMilli()
		f.issue.Updated = f.issue.Closed
		f.issue.Claim = nil
		f.timeline = append(f.timeline, map[string]any{"kind": "closed", "actor": "author", "detail": "completed", "created_at_ms": f.issue.Closed})
		if f.lose {
			return native.TaskHTTPResponse{}, errors.New("injected lost close response")
		}
	} else if method != "GET" {
		f.t.Fatal(method)
	}
	i := f.issue
	out := map[string]any{"repo": i.Repo, "number": "7", "title": i.Title, "kind": i.Kind, "state": "ISSUE_STATE_OPEN", "createdAtMs": strconv.FormatInt(i.Created, 10), "updatedAtMs": strconv.FormatInt(i.Updated, 10), "relations": []any{}}
	if i.State == "closed" {
		out["state"] = "ISSUE_STATE_CLOSED"
		out["closeReason"] = i.CloseReason
		out["closedAtMs"] = strconv.FormatInt(i.Closed, 10)
		out["closedBy"] = i.ClosedBy
	}
	if i.Claim != nil {
		c := *i.Claim
		out["claim"] = map[string]any{"repo": c.Repo, "number": "7", "runId": c.RunID, "fencingToken": strconv.FormatUint(c.FencingToken, 10), "claimedAtMs": strconv.FormatInt(c.Claimed, 10), "heartbeatAtMs": strconv.FormatInt(c.Heartbeat, 10), "leaseExpiresAtMs": strconv.FormatInt(c.Expires, 10)}
	}
	if s := i.Submission; s != nil {
		out["submission"] = map[string]any{"repo": s.Repo, "number": "7", "runId": s.RunID, "fencingToken": strconv.FormatUint(s.FencingToken, 10), "review": strconv.FormatInt(s.Review, 10), "revision": strconv.FormatInt(s.Revision, 10), "head": s.Head, "phase": s.Phase, "submittedAtMs": strconv.FormatInt(s.Submitted, 10), "deadlineAtMs": strconv.FormatInt(s.Deadline, 10)}
	}
	b, _ := json.Marshal(map[string]any{"issue": out})
	return native.TaskHTTPResponse{Status: 200, Data: b}, nil
}
func (f *codeAuthorityFixture) enter() {
	f.t.Helper()
	q := taskapi.AuthorityTransition{Task: f.q.Task, ClaimRef: f.q.ClaimRef, RequestID: "enter-one", Action: taskapi.EnterReview, Review: &f.q.Merge.Snapshot}
	o, err := f.a.Transition(f.t.Context(), q)
	if err != nil || !o.Allows(taskapi.MergeReview, time.Now()) || o.Allows(taskapi.EditCode, time.Now()) {
		f.t.Fatal(o, err)
	}
}
func TestHandoffUsesOneFreshLeaseRead(t *testing.T) {
	f := codeAuthorityTest(t)
	f.enter()
	if f.issueReads != 1 {
		t.Fatalf("handoff read issue %d times", f.issueReads)
	}
}

func TestRetainedClaimReviewAndOriginalRework(t *testing.T) {
	f := codeAuthorityTest(t)
	f.enter()
	if _, err := f.a.Maintain(t.Context(), taskapi.RenewRequest{Task: f.q.Task, ClaimRef: f.q.ClaimRef, Checkpoint: taskapi.Checkpoint{Stage: "review"}}); err != nil {
		t.Fatal(err)
	}
	q := taskapi.AuthorityTransition{Task: f.q.Task, ClaimRef: f.q.ClaimRef, RequestID: "rework-one", Action: taskapi.ResumeEditing, Review: &f.q.Merge.Snapshot}
	o, err := f.a.Transition(t.Context(), q)
	if err != nil || !o.Allows(taskapi.EditCode, time.Now()) || o.Allows(taskapi.MergeReview, time.Now()) || f.renews != 1 || f.writes != 0 {
		t.Fatal(o, err)
	}
	q.RequestID = "not-the-original"
	if _, err := f.a.InspectTransition(t.Context(), q); !errors.Is(err, taskapi.ErrOutcomeUnknown) {
		t.Fatal(err)
	}
}

func TestRetainedClaimTransitionReceiptSurvivesEndedResponsibility(t *testing.T) {
	f := codeAuthorityTest(t)
	f.enter()
	f.issue.Claim = nil
	q := taskapi.AuthorityTransition{Task: f.q.Task, ClaimRef: f.q.ClaimRef, RequestID: "enter-one", Action: taskapi.EnterReview, Review: &f.q.Merge.Snapshot}
	o, err := f.a.InspectTransition(t.Context(), q)
	if err != nil || o.Responsibility != taskapi.ResponsibilityEnded || o.Allows(taskapi.MergeReview, time.Now()) || f.writes != 0 || f.renews != 0 {
		t.Fatal("confirmed receipt confused with current authority", o, err)
	}
	changed := *q.Review
	changed.Head.ID = strings.Repeat("e", 64)
	q.Review = &changed
	if _, err := f.a.InspectTransition(t.Context(), q); !errors.Is(err, taskapi.ErrOutcomeUnknown) {
		t.Fatal("different candidate borrowed original receipt", err)
	}
}

func TestRetainedClaimMaintenanceKeepsCodeReferencesLocal(t *testing.T) {
	f := codeAuthorityTest(t)
	q := taskapi.RenewRequest{Task: f.q.Task, ClaimRef: f.q.ClaimRef, Checkpoint: taskapi.Checkpoint{Stage: "impl", Progress: "Local work before publication", Branch: "local/task", Commit: "unpublished-or-other-repository-version"}}
	o, err := f.a.Maintain(t.Context(), q)
	if err != nil || !o.Allows(taskapi.EditCode, time.Now()) || f.renews != 1 || f.writes != 0 {
		t.Fatal("local progress interrupted original authority", o, err)
	}
	args := strings.Join(f.renewArgs, "\n")
	for _, want := range []string{"--stage=impl", "--progress=Local work before publication", "--branch=\n", "--commit="} {
		if !strings.Contains(args, want) {
			t.Fatal("native progress checkpoint changed", f.renewArgs)
		}
	}
	if strings.Contains(args, q.Checkpoint.Branch) || strings.Contains(args, q.Checkpoint.Commit) || q.Checkpoint.Branch != "local/task" || q.Checkpoint.Commit != "unpublished-or-other-repository-version" {
		t.Fatal("code reference leaked or caller report changed")
	}
}

func TestRetainedClaimMaintenanceFailureStages(t *testing.T) {
	for _, stage := range []string{"authority_load", "heartbeat", "authority_observe"} {
		t.Run(stage, func(t *testing.T) {
			f := codeAuthorityTest(t)
			switch stage {
			case "authority_load":
				f.a.subject = "other"
			case "heartbeat":
				f.renewError = errors.New("PRIVATE_NATIVE_ERROR")
			case "authority_observe":
				f.inspectError = errors.Join(native.ErrTaskUnavailable, errors.New("PRIVATE_NATIVE_ERROR"))
			}
			_, err := f.a.Maintain(t.Context(), taskapi.RenewRequest{Task: f.q.Task, ClaimRef: f.q.ClaimRef})
			var failure *codeapi.OperationError
			if !errors.As(err, &failure) || failure.Stage != stage || strings.Contains(err.Error(), "PRIVATE") {
				t.Fatal("maintenance failure stage lost or native text exposed", err)
			}
			if stage == "heartbeat" && (!errors.Is(err, taskapi.ErrOutcomeUnknown) || failure.Reason != "outcome_unknown") {
				t.Fatal("lost heartbeat response was not kept unknown", err)
			}
			if stage == "authority_observe" && !errors.Is(err, taskapi.ErrUnavailable) {
				t.Fatal("read availability classification lost", err)
			}
			if stage == "authority_load" && f.renews != 0 || stage != "authority_load" && f.renews != 1 {
				t.Fatal("maintenance was replayed", f.renews)
			}
		})
	}
}
func TestRetainedClaimCompletionReceiptSurvivesReconstruction(t *testing.T) {
	f := codeAuthorityTest(t)
	f.enter()
	f.landed = true
	f.forbidPostCloseRead = true
	start, err := taskapi.BeginCompletion(t.Context(), f.a, f.q)
	if err != nil || !start.Acknowledged || start.Observation.RequestID != "" || f.writes != 1 {
		t.Fatal(start, err, f.writes)
	}
	// A replacement account cannot consume the old acknowledgement.
	replaced := *f.a
	replaced.account.Generation = "changed-generation"
	if _, err := replaced.InspectCompletion(t.Context(), f.q); !errors.Is(err, taskapi.ErrUnsupported) || f.writes != 1 {
		t.Fatal("old completion crossed account generations", err, f.writes)
	}
	f.forbidPostCloseRead = false
	copy := *f.a
	f.a = &copy
	f.a.execute = func(context.Context, ...string) ([]byte, error) { return nil, context.DeadlineExceeded }
	if _, err := f.a.InspectCompletion(t.Context(), f.q); !errors.Is(err, context.DeadlineExceeded) || !errors.Is(err, taskapi.ErrOutcomeUnknown) {
		t.Fatal("inspection timeout lost its classification", err)
	}
	f.a.execute = f.run
	o, err := f.a.InspectCompletion(t.Context(), f.q)
	if err != nil || o.RequestID != f.q.RequestID || o.Fact.State != taskapi.Completed || f.writes != 1 {
		t.Fatal(o, err, f.writes)
	}
	for range 2 {
		if _, err := f.a.Complete(t.Context(), f.q); err != nil {
			t.Fatal(err)
		}
	}
	if f.writes != 1 {
		t.Fatal("completion repeated")
	}
	wrong := f.q
	wrong.Merge.RequestID = "other-merge"
	if _, err := f.a.InspectCompletion(t.Context(), wrong); !errors.Is(err, taskapi.ErrOutcomeUnknown) {
		t.Fatal(err)
	}
	// Even a same-millisecond reopen/reclose cannot reuse the original receipt.
	f.timeline = append(f.timeline, map[string]any{"kind": "reopened", "actor": "author", "created_at_ms": f.issue.Closed}, map[string]any{"kind": "closed", "actor": "author", "detail": "completed", "created_at_ms": f.issue.Closed})
	if _, err := f.a.InspectCompletion(t.Context(), f.q); !errors.Is(err, taskapi.ErrOutcomeUnknown) {
		t.Fatal("reopen lifecycle was accepted", err)
	}
}
func TestRetainedClaimUnknownCloseNeverReplays(t *testing.T) {
	for _, stage := range []string{"response", "ack-save"} {
		t.Run(stage, func(t *testing.T) {
			f := codeAuthorityTest(t)
			f.enter()
			f.landed = true
			f.lose = stage == "response"
			f.store.failAck = stage == "ack-save"
			if _, err := f.a.Complete(t.Context(), f.q); !errors.Is(err, taskapi.ErrOutcomeUnknown) {
				t.Fatal(err)
			}
			f.lose = false
			f.store.failAck = false
			for range 2 {
				if _, err := f.a.Complete(t.Context(), f.q); !errors.Is(err, taskapi.ErrOutcomeUnknown) {
					t.Fatal(err)
				}
			}
			if _, err := f.a.Observe(t.Context(), taskapi.InspectRequest{Task: f.q.Task, ClaimRef: f.q.ClaimRef}); !errors.Is(err, taskapi.ErrOutcomeUnknown) {
				t.Fatal("external closure hid unresolved completion", err)
			}
			if f.writes != 1 {
				t.Fatal("unknown close replayed", f.writes)
			}
		})
	}
}
func TestRetainedClaimLegacyAndDifferentSubjectStayClosed(t *testing.T) {
	f := codeAuthorityTest(t)
	copy := *f.a
	copy.subject = "other"
	if _, err := copy.Observe(t.Context(), taskapi.InspectRequest{Task: f.q.Task, ClaimRef: f.q.ClaimRef}); !errors.Is(err, taskapi.ErrUnsupported) {
		t.Fatal(err)
	}
	if err := f.a.claims.save(t.Context(), f.q.Task, f.q.ClaimRef, f.lease.Lease()); err != nil {
		t.Fatal(err)
	}
	if _, err := f.a.Observe(t.Context(), taskapi.InspectRequest{Task: f.q.Task, ClaimRef: f.q.ClaimRef}); !errors.Is(err, taskapi.ErrUnsupported) {
		t.Fatal("old claim upgraded implicitly", err)
	}
}

func TestRetainedClaimLosesAdmissionBeforeCloseOnLifecycleConflict(t *testing.T) {
	for _, mode := range []string{"expired", "taken-over", "externally-closed", "reopened", "different-account-generation"} {
		t.Run(mode, func(t *testing.T) {
			f := codeAuthorityTest(t)
			f.enter()
			f.landed = true
			switch mode {
			case "expired":
				f.lease.Expires = time.Now().Add(-time.Second).UnixMilli()
			case "taken-over":
				copy := f.lease
				copy.RunID = "another-run"
				copy.FencingToken++
				f.issue.Claim = &copy
			case "externally-closed":
				f.issue.State = "closed"
				f.issue.CloseReason = "completed" // Native external close can retain a claim.
			case "reopened":
				f.issue.Claim = nil
			case "different-account-generation":
				f.a.account.Generation = "changed-generation"
			}
			if o, err := f.a.Observe(t.Context(), taskapi.InspectRequest{Task: f.q.Task, ClaimRef: f.q.ClaimRef}); err == nil && (o.Allows(taskapi.EditCode, time.Now()) || o.Allows(taskapi.MergeReview, time.Now())) {
				t.Fatal("stale responsibility admitted", mode)
			}
			if _, err := f.a.Complete(t.Context(), f.q); err == nil || f.writes != 0 {
				t.Fatal("stale close reached native boundary", mode, err)
			}
		})
	}
}

func TestRetainedClaimObservesInactiveResponsibilityForStop(t *testing.T) {
	for _, state := range []string{"open", "completed", "not_planned", "unknown-close"} {
		for _, mode := range []string{"expired", "absent", "held", "taken-over", "expired-takeover", "submission"} {
			t.Run(state+"/"+mode, func(t *testing.T) {
				f := codeAuthorityTest(t)
				f.enter()
				wantState := taskapi.Open
				if state != "open" {
					f.issue.State, f.issue.CloseReason = "closed", state
					wantState = taskState("closed", state)
				}
				switch mode {
				case "expired":
					f.lease.Expires = time.Now().Add(-time.Second).UnixMilli()
					f.lease.Heartbeat, f.lease.Claimed = f.lease.Expires-1000, f.lease.Expires-2000
				case "absent":
					f.issue.Claim = nil
				case "taken-over", "expired-takeover":
					c := f.lease
					c.RunID, c.FencingToken = "another-run", c.FencingToken+1
					if mode == "expired-takeover" {
						c.Expires = time.Now().Add(-time.Second).UnixMilli()
						c.Heartbeat, c.Claimed = c.Expires-1000, c.Expires-2000
					}
					f.issue.Claim = &c
				case "submission":
					// A bounded handoff remains responsibility, even without a claim.
					f.issue.Claim = nil
					f.issue.Submission = &native.TaskSubmission{Repo: f.lease.Repo, Number: f.lease.Number, RunID: f.lease.RunID, FencingToken: f.lease.FencingToken, Review: 23, Revision: 1, Head: f.q.Merge.AuthorHead.ID, Phase: "awaiting_review", Submitted: time.Now().UnixMilli(), Deadline: time.Now().Add(time.Minute).UnixMilli()}
				}
				o, err := f.a.Observe(t.Context(), taskapi.InspectRequest{Task: f.q.Task, ClaimRef: f.q.ClaimRef})
				if err != nil {
					t.Fatal(err)
				}
				ended := mode == "expired" || mode == "absent"
				if (o.Responsibility == taskapi.ResponsibilityEnded) != ended || o.Task != f.q.Task || o.ClaimRef != f.q.ClaimRef || f.writes != 0 || f.renews != 0 {
					t.Fatal(mode, o)
				}
				if o.Fact == nil || o.Fact.State != wantState || o.Fact.CloseReason != f.issue.CloseReason {
					t.Fatal("responsibility observation changed task facts", o)
				}
				if ended && len(o.Allowed) != 0 {
					t.Fatal("ended responsibility retained write authority", o)
				}
			})
		}
	}
}

func TestRetainedClaimAbsentEnterReview(t *testing.T) {
	f := codeAuthorityTest(t)
	q := taskapi.AuthorityTransition{Task: f.q.Task, ClaimRef: f.q.ClaimRef, RequestID: "enter-one", Action: taskapi.EnterReview, Review: &f.q.Merge.Snapshot}
	check := func(want error) {
		t.Helper()
		if _, err := f.a.InspectTransition(t.Context(), q); !errors.Is(err, want) {
			t.Fatalf("inspect %s: got %v, want %v", q.Action, err, want)
		}
	}
	check(codeapi.ErrNotApplied)
	q.Action = taskapi.ReleaseResponsibility
	check(taskapi.ErrOutcomeUnknown)
	q.Action = taskapi.ResumeEditing
	check(taskapi.ErrOutcomeUnknown)
	q.Action = taskapi.EnterReview
	execute := f.a.execute
	f.a.execute = func(context.Context, ...string) ([]byte, error) { return nil, context.DeadlineExceeded }
	if _, err := f.a.Transition(t.Context(), q); !errors.Is(err, codeapi.ErrNotApplied) || !errors.Is(err, taskapi.ErrUnavailable) {
		t.Fatal(err)
	}
	check(codeapi.ErrNotApplied)
	f.a.execute = execute
	f.enter()
	q.RequestID = "different"
	check(taskapi.ErrOutcomeUnknown)
	q.Action = taskapi.ResumeEditing
	if _, err := f.a.Transition(t.Context(), q); err != nil {
		t.Fatal(err)
	}
	q.Action = taskapi.EnterReview
	check(taskapi.ErrOutcomeUnknown)
	q.RequestID = "new-delivery"
	check(codeapi.ErrNotApplied)
	if f.writes != 0 || f.renews != 0 {
		t.Fatal("unexpected native mutation")
	}
}

func TestRetainedClaimMissingAcquireReceipt(t *testing.T) {
	f := codeAuthorityTest(t)
	q := taskapi.InspectRequest{Task: f.q.Task, AcquireRequestID: "lost-start"}
	if _, err := f.a.Observe(t.Context(), q); !errors.Is(err, taskapi.ErrOutcomeUnknown) {
		t.Fatal("live claim without original receipt", err)
	}
	f.issue.Claim = nil
	f.inspectError = context.DeadlineExceeded
	if _, err := f.a.Observe(t.Context(), q); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("failed read lost its deadline", err)
	}
	f.inspectError = nil
	o, err := f.a.Observe(t.Context(), q)
	if err != nil || o.Responsibility != taskapi.ResponsibilityEnded || o.ClaimRef != "" || len(o.Allowed) != 0 || o.Fact == nil || o.Fact.Ref != q.Task || o.Fact.Claimed || f.writes != 0 || f.renews != 0 {
		t.Fatal(o, err)
	}
	reads := f.issueReads
	q.ClaimRef = "lost-start"
	if _, err := f.a.Observe(t.Context(), q); err == nil {
		t.Fatal("missing known lease treated as lost acquire response")
	}
	q.ClaimRef = ""
	if err := f.store.Save(t.Context(), "lost-start", []byte("corrupt")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.a.Observe(t.Context(), q); err == nil || f.issueReads != reads {
		t.Fatal("invalid receipt bypassed", err)
	}
}
