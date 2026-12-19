package room

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"
)

type refreshTestFacts struct {
	taskapi.TaskFacts
	reads            atomic.Int32
	entered, release chan struct{}
	fail, truncated  bool
}

func (f *refreshTestFacts) ReadScope(ctx context.Context, q taskapi.Scope) (taskapi.Observation, error) {
	f.reads.Add(1)
	if f.entered != nil {
		close(f.entered)
		select {
		case <-f.release:
		case <-ctx.Done():
			return taskapi.Observation{}, ctx.Err()
		}
	}
	if f.fail {
		return taskapi.Observation{}, taskapi.ErrUnavailable
	}
	o, err := f.TaskFacts.ReadScope(ctx, q)
	if f.truncated {
		o.Truncated = true
	}
	return o, err
}

func countRoomScopeReads(t *testing.T, m *roomManager, source *dispatchTestSource) *refreshTestFacts {
	t.Helper()
	facts := &refreshTestFacts{TaskFacts: source}
	factories := []platforms.Factory{}
	for _, def := range m.platformCatalog.Definitions() {
		if def.Type.Provider == source.root.Provider {
			contribution := *def.Collaboration
			contribution.Facts = func(platforms.SelectionAccess, taskapi.TaskRef) (taskapi.TaskFacts, error) { return facts, nil }
			def.Collaboration = &contribution
		}
		factories = append(factories, func() platforms.Definition { return def })
	}
	catalog, err := platforms.NewCatalog(factories...)
	if err != nil {
		t.Fatal(err)
	}
	m.platformCatalog = catalog
	return facts
}

func TestCollaborationRefreshSourceIsReadOnlyAndShared(t *testing.T) {
	m, req, source, _ := dispatchFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
	facts := countRoomScopeReads(t, m, source)
	done := make(chan struct{})
	close(done)
	loop := &collaborationDispatcher{cancel: func() {}, done: done}
	m.collaborationDispatchers = map[RoomIdentity]*collaborationDispatcher{req.RoomIdentity: loop}
	human := collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: req.RoomIdentity, ServiceEpoch: req.ServiceEpoch, Caller: req.Caller}}
	before, err := m.readCollaboration(human.collaborationMemberRequest)
	if err != nil {
		t.Fatal(err)
	}
	unauthorized := human
	unauthorized.Caller = agentCaller("worker", "fake")
	if _, err := m.refreshCollaborationProjection(t.Context(), unauthorized); err == nil || facts.reads.Load() != 0 {
		t.Fatal("unauthorized refresh reached source", err)
	}
	first, err := m.refreshCollaborationProjection(t.Context(), human)
	if err != nil || len(first.Tasks) != 4 {
		t.Fatal(first, err)
	}
	source.mu.Lock()
	source.tasks[1].Title = "Source changed"
	source.mu.Unlock()
	stale, err := m.collaborationProjection(human)
	if err != nil || stale.Tasks[1].Title == "Source changed" || facts.reads.Load() != 1 {
		t.Fatal("ordinary projection unexpectedly queried source", err)
	}
	if w := managerHTTP(m, "/v1/collaboration/refresh", human); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	fresh, err := m.collaborationProjection(human)
	if err != nil || fresh.Tasks[1].Title != "Source changed" {
		t.Fatal(fresh, err)
	}
	after, err := m.readCollaboration(human.collaborationMemberRequest)
	if err != nil || !reflect.DeepEqual(before.Assignments, after.Assignments) || before.Revision != after.Revision || len(source.acquired) != 0 {
		t.Fatal("source refresh changed execution", err)
	}
	facts.fail = true
	if _, err := m.refreshCollaborationProjection(t.Context(), human); !errors.Is(err, taskapi.ErrUnavailable) {
		t.Fatal(err)
	}
	failed, err := m.collaborationProjection(human)
	if err != nil || !failed.Stale || !failed.ObservedAt.Equal(fresh.ObservedAt) {
		t.Fatal("failed refresh lost cached facts or stale signal", failed, err)
	}
	facts.fail = false
	facts.entered, facts.release = make(chan struct{}), make(chan struct{})
	m.mu.Lock()
	d := *before.Scope
	a, _, err := m.resolvePlatformAccountLocked(req.RoomIdentity, d.PlatformID, d.Root.Provider)
	native, _ := m.platformCatalog.TaskSource(d.Root.Provider)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	binding := &collaborationTaskBinding{m: m, definition: d, account: a, source: native}
	readDone := make(chan error, 1)
	go func() {
		_, err := m.observeCollaborationScope(t.Context(), req.RoomIdentity, binding, loop)
		readDone <- err
	}()
	select {
	case <-facts.entered:
	case <-time.After(3 * time.Second):
		t.Fatal("source did not start")
	}
	reads := facts.reads.Load()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := m.refreshCollaborationProjection(ctx, human); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if facts.reads.Load() != reads {
		t.Fatal("refresh started a duplicate source query")
	}
	close(facts.release)
	if err := <-readDone; err != nil {
		t.Fatal(err)
	}
}

// The two account calls overlap, but only a complete observation of the
// original scope can satisfy the second caller. A later read is independent.
func TestCollaborationPairedSubmissionScope(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, c, _, facts := prepareAssignmentRoomFixture(t)
		d := c.Collaboration.Definition
		account, _, err := m.resolvePlatformAccountLocked(c.RoomIdentity, d.PlatformID, d.Root.Provider)
		if err != nil {
			t.Fatal(err)
		}
		control, err := m.loadCollaborationControl(c.RoomIdentity)
		if err != nil {
			t.Fatal(err)
		}
		q := taskapi.Scope{Root: d.Root, Limit: collaboration.MaxTasks}
		for _, mode := range []string{"shared", "failed", "truncated", "control", "cancelled", "different-limit", "generation", "source", "room"} {
			t.Log(mode)
			first := &refreshTestFacts{TaskFacts: facts, entered: make(chan struct{}), release: make(chan struct{}), fail: mode == "failed"}
			second := &refreshTestFacts{TaskFacts: facts}
			a := collaborationTaskBinding{m: m, definition: d, account: account, catalog: m.platformCatalog}
			b := a
			a.source.Facts = func(platforms.SelectionAccess, taskapi.TaskRef) (taskapi.TaskFacts, error) { return first, nil }
			b.source.Facts = func(platforms.SelectionAccess, taskapi.TaskRef) (taskapi.TaskFacts, error) { return second, nil }
			pair := &submissionScope{room: c.RoomIdentity, revision: control.Revision}
			ctx := context.WithValue(t.Context(), submissionScopeKey{}, pair)
			if mode == "control" {
				pair.revision++
			}
			if mode == "room" {
				pair.room.RoomInstance = "other"
			}
			if mode == "source" {
				b.catalog = &platforms.Catalog{}
			}
			if mode == "truncated" {
				first.truncated = true
			}
			done := make(chan error, 1)
			go func() { _, err := a.ReadScope(ctx, q); done <- err }()
			synctest.Wait()
			if first.reads.Load() != 1 {
				t.Fatal("missing original scope read")
			}
			other := q
			if mode == "different-limit" {
				other.Limit--
			}
			if mode == "generation" {
				b.account.Generation += "new"
			}
			wait, cancel := context.WithCancel(ctx)

			joined := make(chan error, 1)
			go func() { _, err := b.ReadScope(wait, other); joined <- err }()
			synctest.Wait()
			if mode == "cancelled" {
				cancel()
				synctest.Wait()
			}
			close(first.release)
			if err := <-done; (err != nil) != (mode == "failed") {
				t.Fatal(err)
			}
			err := <-joined
			cancel()
			want := int32(1)
			switch mode {
			case "shared":
				want = 0
			case "cancelled":
				if !errors.Is(err, context.Canceled) || second.reads.Load() != 0 {
					t.Fatal(err)
				}
				continue
			case "generation":
				if !errors.Is(err, ErrConflict) || second.reads.Load() != 0 {
					t.Fatal(err)
				}
				continue
			}
			if err != nil || second.reads.Load() != want {
				t.Fatal(err, second.reads.Load())
			}
			if _, err := b.ReadScope(ctx, q); err != nil || second.reads.Load() != want+1 {
				t.Fatal("reused a finished read", err)
			}
		}
	})
}
