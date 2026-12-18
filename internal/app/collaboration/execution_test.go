package collaboration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/identity"
)

type executionSource struct {
	d                         Definition
	acquired                  atomic.Int32
	renewed                   atomic.Int32
	transitioned              atomic.Int32
	lastAction                atomic.Value
	acquireErr, transitionErr error
	scope                     func(int) error
	reads                     atomic.Int32
	expires                   time.Duration
	inspect                   func(taskapi.InspectRequest) (taskapi.ClaimResult, error)
	renew                     func(taskapi.RenewRequest) (taskapi.ClaimResult, error)
}

func (s *executionSource) ReadScope(ctx context.Context, q taskapi.Scope) (taskapi.Observation, error) {
	n := s.reads.Add(1)
	if s.scope != nil {
		if e := s.scope(int(n)); e != nil {
			return taskapi.Observation{}, e
		}
	}
	root := taskapi.Task{Ref: s.d.Root, State: taskapi.Open, Kind: "epic"}
	leaf := taskapi.Task{Ref: s.d.Integration, State: taskapi.Open, Kind: "task", Parent: &s.d.Root}
	return taskapi.Observation{Root: s.d.Root, Tasks: []taskapi.Task{root, leaf}, ObservedAt: time.Now()}, nil
}
func (s *executionSource) Ready(ctx context.Context, q taskapi.Scope) (taskapi.Observation, error) {
	return taskapi.Observation{Root: s.d.Root, Tasks: []taskapi.Task{{Ref: s.d.Integration, State: taskapi.Open, Kind: "task"}}, ObservedAt: time.Now()}, nil
}
func (s *executionSource) result() taskapi.ClaimResult {
	return taskapi.ClaimResult{Task: s.d.Integration, ClaimRef: "private-reference", Ownership: taskapi.Owned, ExpiresAt: time.Now().Add(s.expires), ObservedAt: time.Now()}
}
func (s *executionSource) Acquire(context.Context, taskapi.AcquireRequest) (taskapi.ClaimResult, error) {
	s.acquired.Add(1)
	return s.result(), s.acquireErr
}
func (s *executionSource) Inspect(_ context.Context, req taskapi.InspectRequest) (taskapi.ClaimResult, error) {
	if s.inspect != nil {
		return s.inspect(req)
	}
	return s.result(), nil
}
func (s *executionSource) Renew(_ context.Context, req taskapi.RenewRequest) (taskapi.ClaimResult, error) {
	s.renewed.Add(1)
	if s.renew != nil {
		return s.renew(req)
	}
	v := s.result()
	v.ExpiresAt = time.Now().Add(5 * time.Minute)
	return v, nil
}
func (s *executionSource) Transition(_ context.Context, q taskapi.TransitionRequest) (taskapi.ClaimResult, error) {
	s.transitioned.Add(1)
	s.lastAction.Store(q.Action)
	v := s.result()
	v.Ownership = taskapi.Released
	if q.Action == taskapi.CloseCompleted {
		v.Fact = &taskapi.Task{Ref: s.d.Integration, State: taskapi.Completed}
	}
	return v, s.transitionErr
}
func (s *executionSource) VerifyVersion(context.Context, taskapi.TaskRef, string) error { return nil }
func (s *executionSource) VerifyDelivery(_ context.Context, _ taskapi.TaskRef, d taskapi.Delivery) (taskapi.DeliveryVerification, error) {
	return taskapi.DeliveryVerification{Base: d.Base, Commit: d.Commit, ObservedAt: time.Now()}, nil
}
func executionFixture(t *testing.T, s *executionSource, h ExecutionHost) *Runner {
	t.Helper()
	room := identity.RoomIdentity{RoomID: "room", RoomInstance: "instance"}
	root := taskapi.TaskRef{Provider: "source", Instance: "https://example.test", Scope: "repo", NativeID: "1"}
	leaf := root
	leaf.NativeID = "2"
	d := Definition{ID: "collaboration", Source: room, SourceSeq: 1, Root: root, Integration: leaf, Tasks: []taskapi.TaskRef{root, leaf}, PlatformID: "account", PlatformVersion: 1, Lead: identity.MemberIdentity{RoomIdentity: room, AgentID: "lead", MembershipID: "lead-member"}, MaxParallelWorkers: 3, BranchScope: []string{"task/*"}, OperationScope: []string{"publish-task-branch"}}
	s.d = d
	if s.expires == 0 {
		s.expires = 5 * time.Minute
	}
	a := Assignment{ID: "assignment", Task: leaf, Worker: identity.MemberIdentity{RoomIdentity: room, AgentID: "worker", MembershipID: "worker-member"}, Phase: "prepared", PrepareID: "prepare", Preset: "role"}
	if h.Save == nil {
		h.Save = func(Execution) error { return nil }
	}
	if h.Handoff == nil {
		h.Handoff = func(context.Context, Execution) (uint64, error) { return 1, nil }
	}
	if h.Start == nil {
		h.Start = func(context.Context) error { return nil }
	}
	if h.Settle == nil {
		h.Settle = func(context.Context) error { return nil }
	}
	r, e := NewRunner(d, Execution{Version: 1, Assignment: a, StartID: "start", Phase: "reserved", Baseline: "base"}, s, s, s, h)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = r.Close(ctx)
	})
	return r
}
func TestExecutionAttentionAfterInputRetries(t *testing.T) {
	var notices atomic.Int32
	r := executionFixture(t, &executionSource{}, ExecutionHost{Attention: func(context.Context, Execution) error { notices.Add(1); return nil }})
	if err := r.Begin(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.TurnFinished(1, "work", true)
	if v := r.Snapshot(); v.WorkID != "work" || v.Turn != 1 || v.Phase != "running" || notices.Load() != 0 {
		t.Fatal(v.View())
	}
	r.TurnFinished(2, "work", false)
	if v := r.Snapshot(); v.Phase != "needs_attention" || notices.Load() != 1 {
		t.Fatal(v.View())
	}
}

func TestExecutionUnknownAcquireAndTransitionNeverReplay(t *testing.T) {
	t.Run("acquire", func(t *testing.T) {
		s := &executionSource{acquireErr: taskapi.ErrOutcomeUnknown}
		var started atomic.Int32
		r := executionFixture(t, s, ExecutionHost{Start: func(context.Context) error { started.Add(1); return nil }})
		if e := r.Begin(t.Context()); !errors.Is(e, taskapi.ErrOutcomeUnknown) {
			t.Fatal(e)
		}
		if e := r.Begin(t.Context()); !errors.Is(e, taskapi.ErrConflict) {
			t.Fatal(e)
		}
		if s.acquired.Load() != 1 || started.Load() != 0 || r.Snapshot().Phase != "claim_unknown" {
			t.Fatal(r.Snapshot().View())
		}
	})
	t.Run("close", func(t *testing.T) {
		s := &executionSource{transitionErr: taskapi.ErrOutcomeUnknown}
		r := executionFixture(t, s, ExecutionHost{})
		if e := r.Begin(t.Context()); e != nil {
			t.Fatal(e)
		}
		d := taskapi.Delivery{Base: "base", Branch: "task/one", Commit: "exact", Changes: []string{"file"}, VerificationRefs: []string{"saved validation"}}
		if e := r.Deliver(t.Context(), "deliver", d); e != nil {
			t.Fatal(e)
		}
		acceptanceID := saveExecutionAcceptance(t, r, "human")
		for range 2 {
			if e := r.Finish(t.Context(), "finish", "human", taskapi.CloseCompleted, "deliver", acceptanceID); !errors.Is(e, taskapi.ErrOutcomeUnknown) {
				t.Fatal(e)
			}
		}
		if e := r.Stop(t.Context()); !errors.Is(e, taskapi.ErrOutcomeUnknown) {
			t.Fatal(e)
		}
		if s.transitioned.Load() != 1 {
			t.Fatal("uncertain mutation replayed", s.transitioned.Load())
		}
	})
}
func TestExecutionRenewalDoesNotWaitForSlowScope(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	s := &executionSource{expires: 90 * time.Second, scope: func(n int) error {
		if n > 2 {
			once.Do(func() { close(entered) })
			<-release
		}
		return nil
	}}
	r := executionFixture(t, s, ExecutionHost{})
	if e := r.Begin(t.Context()); e != nil {
		t.Fatal(e)
	}
	r.refresh <- struct{}{}
	<-entered
	defer close(release)
	deadline := time.After(3 * time.Second)
	for s.renewed.Load() == 0 {
		select {
		case <-deadline:
			t.Fatal("scope refresh starved native lease")
		case <-time.After(10 * time.Millisecond):
		}
	}
	if !r.Admitted() {
		t.Fatal("valid lease unexpectedly lost")
	}
}
func TestExecutionPersistsIntentAndRevokesAfterSaveFailure(t *testing.T) {
	s := &executionSource{}
	var fail atomic.Bool
	var settled atomic.Bool
	r := executionFixture(t, s, ExecutionHost{Save: func(e Execution) error {
		if fail.Load() {
			return errors.New("disk failure")
		}
		return nil
	}, Settle: func(context.Context) error { settled.Store(true); return nil }})
	if e := r.Begin(t.Context()); e != nil {
		t.Fatal(e)
	}
	fail.Store(true)
	if e := r.Stop(t.Context()); e == nil {
		t.Fatal("save failure ignored")
	}
	if !settled.Load() || r.Admitted() || s.transitioned.Load() != 0 {
		t.Fatal("uncertain intent bypassed settlement or issued mutation")
	}
}
func TestExecutionPostClaimScopeFailureNeverStartsWorker(t *testing.T) {
	s := &executionSource{scope: func(n int) error {
		if n == 2 {
			return taskapi.ErrUnavailable
		}
		return nil
	}}
	var started atomic.Bool
	r := executionFixture(t, s, ExecutionHost{Start: func(context.Context) error { started.Store(true); return nil }})
	if e := r.Begin(t.Context()); e == nil {
		t.Fatal("stale graph accepted")
	}
	if started.Load() || r.Admitted() {
		t.Fatal("worker started from pre-claim readiness")
	}
	if e := r.Stop(t.Context()); e != nil {
		t.Fatal(e)
	}
	if s.acquired.Load() != 1 || s.transitioned.Load() != 1 || r.Snapshot().Phase != "released" {
		t.Fatal(r.Snapshot().View())
	}
}

func TestExecutionDeliveryEmptyArraysSurviveReceiptReplay(t *testing.T) {
	s := &executionSource{}
	r := executionFixture(t, s, ExecutionHost{})
	if err := r.Begin(t.Context()); err != nil {
		t.Fatal(err)
	}
	d := taskapi.Delivery{Base: "base", Commit: "version", Branch: "task/one", Changes: []string{"file"}, VerificationRefs: []string{"saved test"}, Dependencies: []taskapi.DependencyVersion{}, Unverified: []string{}}
	if err := r.Deliver(t.Context(), "delivery-empty-arrays", d); err != nil {
		t.Fatal(err)
	}
	r.mu.Lock()
	data, err := json.Marshal(r.record)
	if err == nil {
		err = json.Unmarshal(data, &r.record)
	}
	r.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err = r.Deliver(t.Context(), "delivery-empty-arrays", d); err != nil {
		t.Fatal("same delivery changed after persistence", err)
	}
	d.Dependencies = []taskapi.DependencyVersion{{Task: s.d.Integration, Commit: "other"}}
	if err = r.Deliver(t.Context(), "delivery-empty-arrays", d); !errors.Is(err, taskapi.ErrConflict) {
		t.Fatal("changed dependency accepted", err)
	}
}

func TestExecutionClosePreservesRestoredTerminalSettlement(t *testing.T) {
	for _, phase := range []string{"completed", "released", "rejected"} {
		for _, settled := range []bool{false, true} {
			t.Run(phase+fmt.Sprint("/settled=", settled), func(t *testing.T) {
				var settlements, writes, closedWork atomic.Int32
				source := &executionSource{}
				r := executionFixture(t, source, ExecutionHost{CloseWork: func(context.Context, bool) error { closedWork.Add(1); return nil }, Settle: func(context.Context) error { settlements.Add(1); return nil }, Save: func(Execution) error { writes.Add(1); return nil }})
				r.mu.Lock()
				r.record.Phase = phase
				r.record.LocalSettled = settled
				r.mu.Unlock()
				if err := r.Close(t.Context()); err != nil {
					t.Fatal(err)
				}
				expected := int32(1)
				if settled {
					expected = 0
				}
				if settlements.Load() != expected || writes.Load() != expected || closedWork.Load() != 1 || !r.closed.Load() || source.transitioned.Load() != 0 {
					t.Fatal("terminal settlement changed", settlements.Load(), writes.Load(), source.transitioned.Load())
				}
			})
		}
	}
}
