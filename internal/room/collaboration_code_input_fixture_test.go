package room

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// Only platform facts are controlled. The existing Room/member/access fixture,
// public Runner constructor and production CLI/HTTP owners remain in use.
// This backend is never registered as a provider or used by daily services.
type codeInputBackend struct {
	codeapi.Repository
	codeapi.Reviews
	taskapi.Authority
	mu                 sync.Mutex
	task               taskapi.TaskRef
	base, commit       string
	branch             codeapi.BranchRef
	review             codeapi.ReviewSnapshot
	published, created int
	submissionReady    bool
}

func (b *codeInputBackend) grant() taskapi.AuthorityObservation {
	now := time.Now().UTC()
	return taskapi.AuthorityObservation{Task: b.task, ClaimRef: "fixture-original-authority", Responsibility: taskapi.ResponsibilityHeld, Allowed: []taskapi.AuthorityAction{taskapi.EditCode, taskapi.ReleaseResponsibility}, ObservedAt: now, ValidUntil: now.Add(time.Minute), Maintenance: taskapi.AuthorityMaintenance{Kind: taskapi.ObserveAuthority, DueAt: now.Add(30 * time.Second)}}
}
func (b *codeInputBackend) Acquire(context.Context, taskapi.AcquireRequest) (taskapi.AuthorityObservation, error) {
	return b.grant(), nil
}
func (b *codeInputBackend) Observe(context.Context, taskapi.InspectRequest) (taskapi.AuthorityObservation, error) {
	return b.grant(), nil
}
func (b *codeInputBackend) Transition(context.Context, taskapi.AuthorityTransition) (taskapi.AuthorityObservation, error) {
	g := b.grant()
	g.Responsibility = taskapi.ResponsibilityEnded
	return g, nil
}
func (b *codeInputBackend) ReadBranch(_ context.Context, q codeapi.BranchRef) (codeapi.BranchObservation, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	head := b.base
	if q == b.branch && b.published > 0 {
		head = b.commit
	}
	return codeapi.BranchObservation{Head: codeapi.BranchHead{Branch: q, Version: codeapi.VersionRef{Repository: q.Repository, ID: head}}, ObservedAt: time.Now().UTC()}, nil
}
func (b *codeInputBackend) Prepare(_ context.Context, q codeapi.PrepareRequest) (codeapi.Preparation, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.branch = q.Branch
	return codeapi.Preparation{RequestID: q.RequestID, Branch: q.Branch, Base: q.Base, Required: q.Required, ObservedAt: time.Now().UTC()}, nil
}
func (b *codeInputBackend) Publish(_ context.Context, q codeapi.PublishRequest) (codeapi.Publication, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if q.ExpectedHead.ID != b.commit || q.Branch != b.branch {
		return codeapi.Publication{}, codeapi.ErrNotApplied
	}
	b.published++
	return codeapi.Publication{RequestID: q.RequestID, Head: codeapi.BranchHead{Branch: q.Branch, Version: q.ExpectedHead}, ObservedAt: time.Now().UTC()}, nil
}
func (b *codeInputBackend) Create(_ context.Context, q codeapi.ReviewWrite) (codeapi.ReviewSnapshot, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.created++
	r := q.Target.Repository
	b.review = codeapi.ReviewSnapshot{Review: codeapi.ReviewRef{Provider: "independent-reviews", Instance: "reviews", Scope: "review-space", Repository: r, NativeID: "fixture-native-review"}, Head: q.Publication.Head.Version, Target: codeapi.BranchHead{Branch: q.Target, Version: codeapi.VersionRef{Repository: r, ID: b.base}}, Token: "fixture-exact-candidate", State: codeapi.ReviewOpen, ObservedAt: time.Now().UTC()}
	return b.review, nil
}
func (b *codeInputBackend) Read(context.Context, codeapi.ReviewRef) (codeapi.ReviewObservation, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.review
	s.ObservedAt = time.Now().UTC()
	return codeapi.ReviewObservation{Snapshot: s}, nil
}

func collaborationCodeInputFixture(t *testing.T) (*roomManager, *service, collaborationExecutionRequest, *codeInputBackend) {
	return collaborationCodeInputFixtureVersion(t, 1)
}
func collaborationCodeInputFixtureVersion(t *testing.T, version int) (*roomManager, *service, collaborationExecutionRequest, *codeInputBackend) {
	t.Helper()
	m, _, req, _ := collaborationExecutionFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		return collaborationConsumeInput(ctx, s, id)
	}, nil)
	collaborationExecutionOperation(t, m, "start", req)
	waitCollaborationExecution(t, m, req, "needs_attention")
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	entry, _ := m.workspaceRoom(req.RoomIdentity)
	c, err := m.readWorkspaceRoomConfig(entry)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	old := svc.collaborationExecution(req.AssignmentID)
	e := old.Snapshot()
	previous := svc.target(e.Assignment.Worker.MembershipID)
	if err = old.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Keep the service's first Runner immutable. Install a separate isolated
	// execution through its existing synchronized map, as dispatch does.
	e.Assignment.ID = strings.Repeat("c", 32)
	if version == 4 || version == 5 {
		e.Assignment.ID, err = newOpaqueID()
		if err != nil {
			t.Fatal(err)
		}
	}
	d := c.Collaboration.Definition
	p := roomCodePolicy(collaborationCreateRequest{Caller: humanCaller, collaborationSelection: collaborationSelection{Source: d.Source, SourceSeq: d.SourceSeq, Root: d.Root, PlatformID: d.PlatformID, PlatformVersion: d.PlatformVersion}})
	d.Version, d.CodePolicy, d.PlatformID, d.PlatformVersion = collaboration.LeadFinishDefinitionVersion, p, "", 0
	if version == 5 {
		d.Version = collaboration.CodeDefinitionVersion
	}
	d.BranchScope, d.OperationScope = []string{p.TaskBranchPrefix + "*"}, []string{"code-workflow"}
	facts := &dispatchTestSource{root: d.Root}
	for _, ref := range d.Tasks {
		kind := "code"
		if ref == d.Root {
			kind = "epic"
		}
		facts.tasks = append(facts.tasks, taskapi.Task{Ref: ref, Kind: kind, State: taskapi.Open})
	}
	b := &codeInputBackend{task: e.Assignment.Task, base: "c1" + strings.Repeat("a", 64), commit: "c1" + strings.Repeat("b", 64)}
	services := &collaboration.CodeServices{Bindings: p.Bindings, Facts: facts, Authority: b, Repository: b, Reviews: b, Directory: t.TempDir(), BindingID: "fixture-original-binding", MergeCommit: true, Closure: codeapi.ClosureGates{TargetProtection: true, SafeTaskCompletion: true}, ManagedWrites: true, Merges: &collaboration.MergeCoordinator{}}
	host := collaboration.ExecutionHost{SharedFacts: true, Code: services,
		CheckDeliverySubmission: func(context.Context, collaboration.Execution) error {
			b.mu.Lock()
			defer b.mu.Unlock()
			if !b.submissionReady {
				return ErrBusy
			}
			return nil
		},
		Save:    func(e collaboration.Execution) error { return m.saveCollaborationExecution(req.RoomIdentity, e) },
		Handoff: func(context.Context, collaboration.Execution) (uint64, error) { return 17, nil },
		Start:   func(context.Context) error { return nil }, Settle: func(context.Context) error { return nil }}
	runner, err := collaboration.NewRunner(d, collaboration.Execution{Version: version, Assignment: e.Assignment, StartID: "compact-fixture-start", Phase: "reserved"}, facts, nil, nil, host)
	if err != nil {
		t.Fatal(err)
	}
	svc.addCollaborationExecution(runner)
	if err = m.attachCollaborationMember(req.RoomIdentity, req.AssignmentID, svc, previous); err != nil {
		t.Fatal(err)
	}
	if err = runner.Begin(t.Context()); err != nil {
		t.Fatal(err)
	}
	req.ServiceInfo, req.Caller, req.AssignmentID = svc.info, agentCallerIdentity(e.Assignment.Worker), e.Assignment.ID
	return m, svc, req, b
}

func (b *codeInputBackend) InspectWorkspace(_ context.Context, q codeapi.PrepareRequest) (codeapi.VersionObservation, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if q.Branch != b.branch {
		return codeapi.VersionObservation{}, codeapi.ErrConflict
	}
	return codeapi.VersionObservation{Version: codeapi.VersionRef{Repository: q.Branch.Repository, ID: b.commit}, ObservedAt: time.Now().UTC()}, nil
}
