package collaboration

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func TestDispatchNativeOrderAndAdmission(t *testing.T) {
	root := taskapi.TaskRef{Provider: "fixture", Instance: "local", Scope: "repo", NativeID: "root"}
	b, c, d := root, root, root
	b.NativeID = "b"
	c.NativeID = "c"
	d.NativeID = "d"
	def := Definition{Root: root, Tasks: []taskapi.TaskRef{root, b, c, d}}
	scope := taskapi.Observation{Root: root, ObservedAt: time.Now(), Tasks: []taskapi.Task{{Ref: root, Kind: "epic", State: taskapi.Open}, {Ref: b, Parent: &root, State: taskapi.Open}, {Ref: c, Parent: &root, State: taskapi.Open}, {Ref: d, Parent: &root, State: taskapi.Open, Relations: []taskapi.Relation{{Kind: "blocked_by", Target: &b, State: taskapi.Open}}}}}
	ready := taskapi.Observation{Root: root, ObservedAt: time.Now(), Tasks: []taskapi.Task{{Ref: c}, {Ref: b}, {Ref: d}}}
	got, err := Candidates(def, scope, ready, nil, nil, 2)
	if err != nil || len(got) != 2 || got[0].Ref != c || got[1].Ref != b {
		t.Fatal(got, err)
	}
	active := []Assignment{{Task: b, Phase: "retiring"}, {Task: c, Phase: "prepared"}}
	got, err = Candidates(def, scope, ready, active, nil, 1)
	if err != nil || len(got) != 0 {
		t.Fatal("lowering must retain unsettled work", got, err)
	}
	active[0].Phase = "archived"
	got, err = Candidates(def, scope, ready, active, []taskapi.TaskRef{b}, 3)
	if err != nil || len(got) != 0 {
		t.Fatal("ready must not erase task stop", got, err)
	}
	// D depends only on B and need not wait for unrelated C.
	scope.Tasks[1].State = taskapi.Completed
	scope.Tasks[3].Relations[0].State = taskapi.Completed
	ready.Tasks = []taskapi.Task{{Ref: d}}
	got, err = Candidates(def, scope, ready, active, nil, 2)
	if err != nil || len(got) != 1 || got[0].Ref != d {
		t.Fatal(got, err)
	}
	scope.Tasks[3].Relations[0].State = taskapi.NotPlanned
	got, err = Candidates(def, scope, ready, active, nil, 2)
	if err != nil || len(got) != 0 {
		t.Fatal("not planned is not completion", got, err)
	}
	ready.Truncated = true
	if _, err = Candidates(def, scope, ready, active, nil, 2); err == nil {
		t.Fatal("truncated ready accepted")
	}
}
func TestDispatchDependencyVersionsFailClosed(t *testing.T) {
	b := taskapi.TaskRef{Provider: "fixture", Instance: "local", Scope: "repo", NativeID: "b"}
	task := taskapi.Task{Relations: []taskapi.Relation{{Kind: "blocked_by", Target: &b, State: taskapi.Completed}}}
	scope := taskapi.Observation{Tasks: []taskapi.Task{{Ref: b, State: taskapi.Completed}}}
	if _, err := DependencyVersions(Definition{}, task, scope, nil); err == nil {
		t.Fatal("completed alone supplied a version")
	}
	e := Execution{Assignment: Assignment{Task: b}, Phase: "completed", Delivery: &taskapi.Delivery{Commit: "exact-b"}, Verification: &taskapi.DeliveryVerification{Commit: "exact-b"}}
	got, err := DependencyVersions(Definition{}, task, scope, []Execution{e})
	if err != nil || len(got) != 1 || got[0].Commit != "exact-b" {
		t.Fatal(got, err)
	}
	scope.ObservedAt = time.Now()
	scope.Tasks[0].Checkpoint = &taskapi.Checkpoint{Commit: "exact-b"}
	if _, err := DependencyVersions(Definition{CodePolicy: &CodePolicy{}}, task, scope, []Execution{e}); err == nil {
		t.Fatal("legacy proof unlocked code dependency")
	}
	e.Phase = "outcome_unknown"
	if _, err = DependencyVersions(Definition{}, task, scope, []Execution{e}); err == nil {
		t.Fatal("unknown result unlocked successor")
	}
	e.Phase = "submitted"
	if _, err = DependencyVersions(Definition{}, task, scope, []Execution{e}); err == nil {
		t.Fatal("review unlocked successor")
	}
	e.Phase = "completed"
	scope.Tasks[0].Checkpoint = &taskapi.Checkpoint{Commit: "different"}
	if _, err = DependencyVersions(Definition{}, task, scope, []Execution{e}); err == nil {
		t.Fatal("changed version accepted")
	}
	scope.Tasks[0].State = taskapi.Open
	if _, err = DependencyVersions(Definition{}, task, scope, []Execution{e}); err == nil {
		t.Fatal("reopened predecessor accepted")
	}
}

func TestDispatchRechecksControlBeforeClaimAndHandoff(t *testing.T) {
	for _, gate := range []int32{1, 2} {
		t.Run(fmt.Sprint(gate), func(t *testing.T) {
			source := &executionSource{}
			var checks, handoffs, starts atomic.Int32
			runner := executionFixture(t, source, ExecutionHost{
				CheckStart: func(string) error {
					if checks.Add(1) == gate {
						return taskapi.ErrConflict
					}
					return nil
				},
				Handoff: func(context.Context, Execution) (uint64, error) { handoffs.Add(1); return 1, nil },
				Start:   func(context.Context) error { starts.Add(1); return nil },
			})
			if err := runner.Begin(context.Background()); !errors.Is(err, taskapi.ErrConflict) {
				t.Fatal(err)
			}
			if source.acquired.Load() != gate-1 || handoffs.Load() != 0 || starts.Load() != 0 {
				t.Fatal("control change was bypassed", source.acquired.Load(), handoffs.Load(), starts.Load())
			}
		})
	}
}

func TestDispatchFailedCloseRetainsRenewal(t *testing.T) {
	source := &executionSource{expires: 90 * time.Second}
	var fail atomic.Bool
	runner := executionFixture(t, source, ExecutionHost{Settle: func(context.Context) error {
		if fail.Load() {
			return taskapi.ErrUnavailable
		}
		return nil
	}})
	if err := runner.Begin(context.Background()); err != nil {
		t.Fatal(err)
	}
	fail.Store(true)
	if err := runner.Close(context.Background()); !errors.Is(err, taskapi.ErrUnavailable) {
		t.Fatal(err)
	}
	if source.transitioned.Load() != 0 {
		t.Fatal("failed settlement released native claim")
	}
	deadline := time.Now().Add(3 * time.Second)
	for source.renewed.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if source.renewed.Load() == 0 {
		t.Fatal("failed close stopped original renewal")
	}
	fail.Store(false)
	if err := runner.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if source.transitioned.Load() != 1 {
		t.Fatal("retry did not settle original claim")
	}
}

func TestNeedsReady(t *testing.T) {
	root := taskapi.TaskRef{NativeID: "root"}
	a, b := taskapi.TaskRef{NativeID: "a"}, taskapi.TaskRef{NativeID: "b"}
	d := Definition{Root: root, Tasks: []taskapi.TaskRef{root, a, b}}
	scope := taskapi.Observation{Root: root, ObservedAt: time.Now(), Tasks: []taskapi.Task{
		{Ref: root, Kind: "epic", State: taskapi.Open},
		{Ref: a, State: taskapi.Open},
		{Ref: b, State: taskapi.Open, Relations: []taskapi.Relation{{Kind: "blocked_by", Target: &a, State: taskapi.Open}}},
	}}
	assignments := []Assignment{{ID: "reserved", Task: a, Phase: "prepared"}}
	runs := []Execution{{Assignment: assignments[0]}}
	check := func(want bool, wantErr error) {
		t.Helper()
		got, err := NeedsReady(d, scope, assignments, runs)
		if got != want || !errors.Is(err, wantErr) {
			t.Fatalf("need ready=%t err=%v, want %t %v", got, err, want, wantErr)
		}
	}
	check(false, nil)
	runs[0].Assignment.ID = "previous"
	check(true, nil)
	runs[0].Assignment.ID = "reserved"
	rel := &scope.Tasks[2].Relations[0]
	rel.Target = nil
	check(true, nil)
	rel.Target = &a
	rel.State = taskapi.Completed
	check(true, nil)
	rel.State = taskapi.Open
	assignments[0].Phase = "archived"
	check(true, nil)
	scope.Tasks[1].State = taskapi.Completed
	check(true, nil)
	rel.State = taskapi.Completed
	check(true, nil)
	scope.Tasks[2].State = taskapi.Completed
	check(false, nil)
	scope.Truncated = true
	check(false, taskapi.ErrUnavailable)
	scope.Truncated = false
	scope.ObservedAt = time.Now().Add(-2 * time.Minute)
	check(false, taskapi.ErrUnavailable)
	scope.ObservedAt = time.Now()
	scope.Tasks[2].Ref = a
	check(false, taskapi.ErrConflict)
}
