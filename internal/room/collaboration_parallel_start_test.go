package room

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"
)

type parallelStartBackend struct {
	*codeInputBackend
	entered chan codeapi.PrepareRequest
	release chan struct{}
	epic    codeapi.BranchRef
}

func (b *parallelStartBackend) Acquire(_ context.Context, q taskapi.AcquireRequest) (taskapi.AuthorityObservation, error) {
	return (&codeInputBackend{task: q.Task}).grant(), nil
}
func (b *parallelStartBackend) Observe(_ context.Context, q taskapi.InspectRequest) (taskapi.AuthorityObservation, error) {
	return (&codeInputBackend{task: q.Task}).grant(), nil
}
func (b *parallelStartBackend) Transition(ctx context.Context, q taskapi.AuthorityTransition) (taskapi.AuthorityObservation, error) {
	return (&codeInputBackend{task: q.Task}).Transition(ctx, q)
}
func (b *parallelStartBackend) Prepare(ctx context.Context, q codeapi.PrepareRequest) (codeapi.Preparation, error) {
	if q.Branch != b.epic {
		b.entered <- q
		select {
		case <-b.release:
		case <-ctx.Done():
			return codeapi.Preparation{}, ctx.Err()
		}
	}
	return b.codeInputBackend.Prepare(ctx, q)
}

func TestCollaborationDispatchParallelCodePreparation(t *testing.T) {
	parallelFixtureTest(t)
	m, in, _ := scionCodeInput(t)
	in.MaxParallelWorkers = 2
	in.OperationScope = []string{"code-workflow"}
	root := in.Root
	a, b := root, root
	a.NativeID, b.NativeID = "3", "4"
	facts := &dispatchTestSource{root: root, tasks: []taskapi.Task{
		{Ref: root, Kind: "epic", State: taskapi.Open},
		{Ref: a, Kind: "code", Parent: &root, State: taskapi.Open},
		{Ref: b, Kind: "code", Parent: &root, State: taskapi.Open},
		{Ref: in.Integration, Kind: "code", Parent: &root, State: taskapi.Open, Relations: []taskapi.Relation{{Kind: "blocked_by", Target: &a, State: taskapi.Open}, {Kind: "blocked_by", Target: &b, State: taskapi.Open}}},
	}}
	backend := &parallelStartBackend{codeInputBackend: &codeInputBackend{base: "original-target-head"}, entered: make(chan codeapi.PrepareRequest, 3), release: make(chan struct{}), epic: in.CodePolicy.Epic}
	release := sync.OnceFunc(func() { close(backend.release) })
	defer release()
	var factories []platforms.Factory
	for _, d := range m.platformCatalog.Definitions() {
		if d.Type.Provider == "scion" {
			tasks := *d.Collaboration
			tasks.Facts = func(platforms.SelectionAccess, taskapi.TaskRef) (taskapi.TaskFacts, error) { return facts, nil }
			tasks.Authority = func(platforms.SelectionAccess, taskapi.TaskRef, taskapi.PrivateClaims) (taskapi.Authority, error) {
				return backend, nil
			}
			d.Collaboration = &tasks
			reviews := *d.CodeReviews
			reviews.Combination = func(context.Context, platforms.SelectionAccess, codeapi.Bindings) (codeapi.ClosureGates, error) {
				return codeapi.ClosureGates{TargetProtection: true, SafeTaskCompletion: true}, nil
			}
			d.CodeReviews = &reviews
			repo := *d.CodeRepository
			repo.Bind = func(platforms.WorkspaceHost, codeapi.RepositoryBinding) (codeapi.Repository, error) {
				return backend, nil
			}
			d.CodeRepository = &repo
		}
		factories = append(factories, func() platforms.Definition { return d })
	}
	var err error
	m.platformCatalog, err = platforms.NewCatalog(factories...)
	if err != nil {
		t.Fatal(err)
	}
	room := createCollaborationRoom(t, m, in)
	workspace, version, err := m.collaborationPolicyWorkspace(in.collaborationSelection)
	if err != nil {
		t.Fatal(err)
	}
	applyWorkspace(t, m, workspaceApplyRequest{ServiceEpoch: m.epoch, Caller: in.Caller, RoomIdentity: room.RoomIdentity, OperationID: collaborationLaunchWorkspaceID(in.CreateID), ExpectedVersion: 1, PlatformVersion: version, Target: workspace})
	if op := awaitWorkspace(t, m); op.Status != "completed" {
		t.Fatal(op)
	}
	req := collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: room.RoomIdentity, ServiceEpoch: m.epoch}, Caller: in.Caller, OperationID: in.CreateID}
	if _, err := m.prepareCollaborationLeadWithEpic(t.Context(), req); err != nil {
		t.Fatal(err)
	}
	started := make(chan MemberIdentity, 4)
	m.factory = controlledActivationFactory(func(id MemberIdentity, ctx context.Context) error {
		started <- id
		<-ctx.Done()
		return ctx.Err()
	}, nil)
	dispatchControl(t, m, req, "dispatch", "enable-ready", 0)
	var first codeapi.PrepareRequest
	for range 2 {
		select {
		case q := <-backend.entered:
			if first.Branch == q.Branch || first.RequestID == q.RequestID || first.Directory == q.Directory {
				t.Fatal("shared preparation identity")
			}
			first = q
		case <-time.After(8 * time.Second):
			m.mu.Lock()
			loop := m.collaborationDispatchers[room.RoomIdentity]
			j, _ := m.loadCollaborationJournal(room.RoomIdentity)
			defer m.mu.Unlock()
			t.Fatalf("missing concurrent preparations: assignments=%d error=%s", len(j.Assignments), loop.Error)
		}
	}

	m.mu.Lock()
	_, rt := m.runtimeServiceLocked(req.RoomIdentity)
	done := rt.operationDone
	j, err := m.loadCollaborationJournal(req.RoomIdentity)
	count := len(rt.startingWorkers)
	m.mu.Unlock()
	if err != nil || len(j.Assignments) != 2 || count != 2 {
		t.Fatal("expected two independent starts", count, err)
	}
	for _, a := range j.Assignments {
		if !strings.Contains(a.Member.Instructions, managedWorkerInstructions) || strings.Contains(a.Member.Instructions, "tools list") || strings.Contains(a.Member.Instructions, "tools skill") || a.WorkspacePreparation == nil || len(a.WorkspacePreparation.ToolEnv) != 0 {
			t.Fatal("managed worker received conflicting platform access or lost its delivery instructions")
		}
	}
	release()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("parallel start did not settle")
	}

	pending := map[MemberIdentity]bool{j.Assignments[0].Worker: true, j.Assignments[1].Worker: true}
	deadline := time.After(8 * time.Second)
	for len(pending) > 0 {
		select {
		case id := <-started:
			delete(pending, id)
		case <-deadline:
			for _, a := range j.Assignments {
				e, loadErr := m.loadCollaborationExecution(req.RoomIdentity, a.ID)
				t.Log(a.Task.NativeID, e.Phase, e.Error, loadErr)
			}
			t.Fatal("missing worker handoff", len(pending))
		}
	}
}
