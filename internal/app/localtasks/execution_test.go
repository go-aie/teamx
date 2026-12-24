package localtasks

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/identity"
	"github.com/go-aie/teamx/internal/persistence"
)

func executionStore(t *testing.T) (*Store, Version, Holder) {
	t.Helper()
	s := NewStore(t.TempDir(), persistence.NewWriter(persistence.DefaultOperations()))
	plan := draft("c", "b", "a")
	plan.Tasks[0].DependsOn = []string{"a"}
	p, err := plan.Package()
	if err != nil {
		t.Fatal(err)
	}
	v, err := s.Apply(testOwner(), "create", Change{Operation: "new"}, p)
	if err != nil {
		t.Fatal(err)
	}
	return s, Version{testOwner(), v.ID, v.Version, v.Digest}, Holder{"assignment", identity.MemberIdentity{RoomIdentity: identity.RoomIdentity{RoomID: "work", RoomInstance: "generation"}, AgentID: "worker", MembershipID: "member"}}
}

func TestFrozenScope(t *testing.T) {
	ctx := t.Context()
	s, v, h := executionStore(t)
	q := taskapi.Scope{Root: v.Root(), Limit: 4}
	room := h.Worker.RoomIdentity
	f := s.Facts(v, room)
	if _, err := f.ReadScope(ctx, q); err == nil {
		t.Fatal("unbound execution")
	}
	stale := v
	stale.Version++
	if s.Reserve(stale, "launch") == nil {
		t.Fatal("wrong version")
	}
	if err := s.Reserve(v, "launch"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BoundPackage(v, room); err == nil {
		t.Fatal("reservation alone proved a Room binding")
	}
	if s.Reserve(v, "other") == nil || s.Bind(v, "other", room) == nil {
		t.Fatal("replaced intent")
	}
	if err := s.Bind(v, "launch", room); err != nil {
		t.Fatal(err)
	}
	if s.Bind(v, "launch", room) != nil || s.Reserve(v, "launch") != nil {
		t.Fatal("lost launch response")
	}
	wrongDigest := v
	wrongDigest.Digest = "wrong"
	for _, wrong := range []Version{stale, wrongDigest} {
		if _, err := s.BoundPackage(wrong, room); err == nil {
			t.Fatal("unverified frozen definition")
		}
	}
	room.RoomInstance = "replacement"
	if _, err := s.BoundPackage(v, room); err == nil {
		t.Fatal("verified another Room instance")
	}
	if s.Bind(v, "launch", room) == nil {
		t.Fatal("rebound")
	}
	if _, err := s.Facts(v, room).Ready(ctx, q); err == nil {
		t.Fatal("wrong instance")
	}
	o, err := f.ReadScope(ctx, q)
	if err != nil || len(o.Tasks) != 4 || o.Tasks[0].Kind != "epic" || *o.Tasks[3].Parent != q.Root || *o.Tasks[3].Relations[0].Target != o.Tasks[1].Ref || o.Tasks[3].Relations[0].State != taskapi.Open {
		t.Fatal(o, err)
	}
	ready, err := f.Ready(ctx, q)
	if err != nil || len(ready.Tasks) != 2 || ready.Tasks[0].Ref.NativeID != "a" || ready.Tasks[1].Ref.NativeID != "b" {
		t.Fatal(ready, err)
	}
	q.Limit = 1
	if short, err := f.ReadScope(ctx, q); err != nil || !short.Truncated || len(short.Tasks) != 1 {
		t.Fatal(short, err)
	}
	view, _ := s.Get(v.Owner, v.ID)
	for _, action := range []string{"complete", "cancel", "archive", "update"} {
		if _, err := s.Apply(v.Owner, action, Change{ID: v.ID, Expected: view.Revision, Task: "a", Reason: "stop"}, nil); !errors.Is(err, ErrConflict) {
			t.Fatal(action, err)
		}
	}
	if err := os.Remove(filepath.Join(s.root, v.ID, "versions", v.Digest, "README.md")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.ReadScope(ctx, q); err == nil {
		t.Fatal("missing frozen file")
	}
}

func TestCancelledDependency(t *testing.T) {
	s, v, _ := executionStore(t)
	if _, err := s.Apply(v.Owner, "cancel", Change{ID: v.ID, Expected: 1, Task: "a", Reason: "stop"}, nil); err != nil {
		t.Fatal(err)
	}
	f := s.Facts(v, identity.RoomIdentity{})
	q := taskapi.Scope{Root: v.Root()}
	o, err := f.ReadScope(t.Context(), q)
	if err != nil || o.Tasks[1].State != taskapi.NotPlanned || o.Tasks[3].Relations[0].State != taskapi.NotPlanned {
		t.Fatal(o, err)
	}
	ready, err := f.Ready(t.Context(), q)
	if err != nil || len(ready.Tasks) != 1 || ready.Tasks[0].Ref.NativeID != "b" || s.Reserve(v, "start") == nil {
		t.Fatal(ready, err)
	}
}

func TestAuthorityRecovery(t *testing.T) {
	for _, id := range []string{"a", IntegrationID} {
		t.Run(id, func(t *testing.T) { authorityRecovery(t, id) })
	}
}
func authorityRecovery(t *testing.T, id string) {
	ctx := t.Context()
	s, v, h := executionStore(t)
	if err := s.Reserve(v, "launch"); err != nil {
		t.Fatal(err)
	}
	if err := s.Bind(v, "launch", h.Worker.RoomIdentity); err != nil {
		t.Fatal(err)
	}
	repo := codeapi.RepositoryRef{Provider: "git", Instance: "local", RepositoryID: "repo"}
	target := codeapi.BranchRef{Repository: repo, Name: "main"}
	review := codeapi.ReviewBinding{Provider: "review", Instance: "local", Scope: "scope", Repository: repo, Access: codeapi.AccessRef{SpaceID: v.Owner.Space}}
	ref := v.Root()
	ref.NativeID = "c"
	if _, err := s.Authority(v, ref, h, review, target).Acquire(ctx, taskapi.AcquireRequest{Task: ref, RequestID: "blocked"}); err == nil {
		t.Fatal("claimed blocked task")
	}
	ref.NativeID = id
	facts := func() Facts { return s.Facts(v, h.Worker.RoomIdentity).WithIntegration(ref, 256) }
	authority := func(u Holder) taskapi.Authority { return facts().Authority(ref, u, review, target) }
	if id == IntegrationID {
		q := taskapi.AcquireRequest{Task: ref, RequestID: "unavailable"}
		if _, err := authority(h).Acquire(ctx, q); !errors.Is(err, taskapi.ErrConflict) {
			t.Fatal(err)
		}
		st, p, err := s.pinned(v)
		if err != nil {
			t.Fatal(err)
		}
		st.Results = map[string]Result{}
		for _, task := range p.Tasks {
			st.Results[task.ID] = Result{State: Completed, At: time.Now().UTC()}
		}
		if err := s.saveRun(&st, false); err != nil {
			t.Fatal(err)
		}
		if _, err := s.Authority(v, ref, h, review, target).Acquire(ctx, q); !errors.Is(err, taskapi.ErrInvalid) {
			t.Fatal("unfrozen", err)
		}
	}
	type attempt struct {
		holder  Holder
		request taskapi.AcquireRequest
		grant   taskapi.AuthorityObservation
		err     error
	}
	results := make(chan attempt, 2)
	for _, name := range []string{"first", "second"} {
		u := h
		u.Assignment = name
		go func() {
			q := taskapi.AcquireRequest{Task: ref, RequestID: taskapi.RequestID(name)}
			o, err := authority(u).Acquire(ctx, q)
			results <- attempt{u, q, o, err}
		}()
	}
	win, lose := <-results, <-results
	if win.err != nil {
		win, lose = lose, win
	}
	if win.err != nil || !errors.Is(lose.err, taskapi.ErrConflict) {
		t.Fatal(win, lose)
	}
	h = win.holder
	s = NewStore(filepath.Dir(s.root), persistence.NewWriter(persistence.DefaultOperations()))
	auth := authority(h)
	inspect := taskapi.InspectRequest{Task: ref, AcquireRequestID: win.request.RequestID}
	o, err := auth.Observe(ctx, inspect)
	if err != nil || o.ClaimRef != win.grant.ClaimRef || !o.Allows(taskapi.EditCode, time.Now()) || o.Allows(taskapi.EditCode, o.ValidUntil) || o.Maintenance.Kind != taskapi.ObserveAuthority || !o.Maintenance.DueAt.Before(o.ValidUntil) {
		t.Fatal(o, err)
	}
	wrong := h
	wrong.Worker.MembershipID = "new"
	if _, err := authority(wrong).Observe(ctx, inspect); err == nil {
		t.Fatal("wrong tenure")
	}
	before, _ := s.Get(v.Owner, v.ID)
	if _, err := auth.Maintain(ctx, taskapi.RenewRequest{Task: ref, ClaimRef: o.ClaimRef}); err != nil {
		t.Fatal(err)
	}
	after, _ := s.Get(v.Owner, v.ID)
	if after.Revision != before.Revision || slices.Contains(after.Ready, "a") {
		t.Fatal(after)
	}
	release := taskapi.AuthorityTransition{Task: ref, ClaimRef: o.ClaimRef, RequestID: "release", Action: taskapi.ReleaseResponsibility}
	if _, err := auth.InspectTransition(ctx, release); !errors.Is(err, taskapi.ErrOutcomeUnknown) {
		t.Fatal(err)
	}
	if _, err := auth.Transition(ctx, release); err != nil {
		t.Fatal(err)
	}
	next, err := auth.Acquire(ctx, taskapi.AcquireRequest{Task: ref, RequestID: "again"})
	if err != nil || next.ClaimRef == o.ClaimRef {
		t.Fatal(next, err)
	}
	if old, err := auth.InspectTransition(ctx, release); err != nil || old.Responsibility != taskapi.ResponsibilityEnded || !old.Fact.Claimed {
		t.Fatal(old, err)
	}
	if old, err := auth.Acquire(ctx, win.request); err != nil || old.Responsibility != taskapi.ResponsibilityEnded {
		t.Fatal(old, err)
	}
	release.RequestID = "stale"
	if _, err := auth.Transition(ctx, release); err == nil {
		t.Fatal("old generation released newer claim")
	}

	version := func(id string) codeapi.VersionRef { return codeapi.VersionRef{Repository: repo, ID: id} }
	candidate := codeapi.ReviewSnapshot{Review: codeapi.ReviewRef{Provider: review.Provider, Instance: review.Instance, Scope: review.Scope, Repository: repo, NativeID: "1"}, State: codeapi.ReviewOpen, Head: version("author"), Target: codeapi.BranchHead{Branch: target, Version: version("base")}, Token: "one", ObservedAt: time.Now().UTC()}
	enter := taskapi.AuthorityTransition{Task: ref, ClaimRef: next.ClaimRef, Action: taskapi.EnterReview, Review: &candidate, RequestID: "enter"}
	if grant, err := auth.Transition(ctx, enter); err != nil || !grant.Allows(taskapi.MergeReview, time.Now()) || grant.Fact.Handoff != nil {
		t.Fatal(grant, err)
	}
	s = NewStore(filepath.Dir(s.root), persistence.NewWriter(persistence.DefaultOperations()))
	auth = authority(h)
	if grant, err := auth.InspectTransition(ctx, enter); err != nil || !grant.Allows(taskapi.MergeReview, time.Now()) {
		t.Fatal(grant, err)
	}
	resume := enter
	resume.Action = taskapi.ResumeEditing
	if _, err := auth.Transition(ctx, resume); err == nil {
		t.Fatal("ID reused for another action")
	}
	resume.RequestID = "resume"
	if _, err := auth.Transition(ctx, resume); err != nil {
		t.Fatal(err)
	}
	if grant, err := auth.InspectTransition(ctx, enter); err != nil || !grant.Allows(taskapi.EditCode, time.Now()) {
		t.Fatal(grant, err)
	}
	result := version("merged")
	complete := taskapi.CompletionRequest{Task: ref, ClaimRef: next.ClaimRef, RequestID: "complete", Merge: codeapi.MergeResult{RequestID: "merge", State: codeapi.MergeApplied, AuthorHead: candidate.Head, Snapshot: candidate, TargetBefore: version("base"), Result: &result, ObservedAt: time.Now().UTC()}}
	candidate.Token = "two"
	if _, err := auth.InspectTransition(ctx, enter); err == nil {
		t.Fatal("changed candidate")
	}
	enter.RequestID = "enter-two"
	if _, err := auth.Transition(ctx, enter); err != nil {
		t.Fatal(err)
	}
	if _, err := auth.Complete(ctx, complete); err == nil {
		t.Fatal("old candidate completed")
	}
	complete.Merge.Snapshot = candidate
	// The replacement became visible but its acknowledgement was lost.
	// No consumer may use that completion until the Writer domain recovers.
	ops := persistence.DefaultOperations()
	replace := ops.Rename
	ops.Rename = func(from, to string) error {
		if err := replace(from, to); err != nil {
			return err
		}
		return errors.New("lost replace response")
	}
	s = NewStore(filepath.Dir(s.root), persistence.NewWriter(ops))
	auth = authority(h)
	if _, err := auth.Complete(ctx, complete); !errors.Is(err, taskapi.ErrOutcomeUnknown) {
		t.Fatal(err)
	}
	if _, err := s.Facts(v, h.Worker.RoomIdentity).Ready(ctx, taskapi.Scope{Root: v.Root()}); !errors.Is(err, persistence.ErrCommitUnknown) {
		t.Fatal(err)
	}
	s = NewStore(filepath.Dir(s.root), persistence.NewWriter(persistence.DefaultOperations()))
	auth = authority(h)
	if got, err := auth.InspectCompletion(ctx, complete); err != nil || got.Fact.State != taskapi.Completed {
		t.Fatal(got, err)
	}
	result.ID = "substitute"
	if _, err := auth.InspectCompletion(ctx, complete); err == nil {
		t.Fatal("changed result")
	}
	final, err := s.Get(v.Owner, v.ID)
	if err != nil || final.Digest != v.Digest || final.Version != v.Version {
		t.Fatal(final, err)
	}
	if id == IntegrationID {
		if _, err := auth.Acquire(ctx, taskapi.AcquireRequest{Task: ref, RequestID: "after"}); !errors.Is(err, taskapi.ErrConflict) || final.Done != 3 || len(final.Results) != 3 || len(final.Ready) != 0 {
			t.Fatal(final, err)
		}
	} else if !slices.Equal(final.Ready, []string{"b", "c"}) {
		t.Fatal(final, err)
	}
}

func TestCodeScopeLimits(t *testing.T) {
	root := (Version{Owner: testOwner(), ID: "plan"}).Root()
	for _, tc := range []struct {
		tasks, ends int
		failure     string
	}{
		{1, 1, ""}, {255, 1, ""}, {254, 32, ""}, {33, 33, "33 个终点"}, {255, 2, "257 项"},
	} {
		o := taskapi.Observation{Root: root, Tasks: []taskapi.Task{{Ref: root, Kind: "epic"}}}
		// One chain plus independent tasks gives exactly ends terminals.
		for i := range tc.tasks {
			item := Task{ID: fmt.Sprintf("t%03d", i)}
			if i > 0 && i <= tc.tasks-tc.ends {
				item.DependsOn = []string{o.Tasks[i].Ref.NativeID}
			}
			o.Tasks = append(o.Tasks, snapshot{}.fact(root, item))
		}
		scope, final, err := CodeScope(o, taskapi.TaskRef{}, 256)
		if tc.failure != "" {
			if err == nil || !strings.Contains(err.Error(), tc.failure) || len(scope.Tasks) != 0 {
				t.Fatal(tc, scope, err)
			}
			continue
		}
		if err != nil {
			t.Fatal(tc, err)
		}
		if tc.ends == 1 {
			if len(scope.Tasks) != len(o.Tasks) || final != o.Tasks[tc.tasks].Ref {
				t.Fatal(tc, final)
			}
			continue
		}
		last := scope.Tasks[len(scope.Tasks)-1]
		if len(scope.Tasks) != 256 || last.Ref != final || final.NativeID != IntegrationID || len(last.Relations) != tc.ends {
			t.Fatal(tc, last)
		}
		for i, r := range last.Relations {
			if r.Target == nil || *r.Target != o.Tasks[len(o.Tasks)-tc.ends+i].Ref {
				t.Fatal(tc, i, r)
			}
		}
	}
}
