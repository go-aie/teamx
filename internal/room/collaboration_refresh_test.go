package room

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"
)

type refreshTestFacts struct {
	taskapi.TaskFacts
	reads            atomic.Int32
	entered, release chan struct{}
	fail             bool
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
	return f.TaskFacts.ReadScope(ctx, q)
}

func TestCollaborationRefreshSourceIsReadOnlyAndShared(t *testing.T) {
	m, req, source, _ := dispatchFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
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
