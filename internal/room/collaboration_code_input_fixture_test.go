package room

import (
	"context"
	"path/filepath"
	"reflect"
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
	publicationRequest codeapi.PublishRequest
	reviewRequest      codeapi.ReviewWrite
	submissionReady    bool
	failAfter          string
}

func (b *codeInputBackend) grant() taskapi.AuthorityObservation {
	now := time.Now().UTC()
	return taskapi.AuthorityObservation{Task: b.task, ClaimRef: "fixture-original-authority", Responsibility: taskapi.ResponsibilityHeld, Allowed: []taskapi.AuthorityAction{taskapi.EditCode, taskapi.ReleaseResponsibility}, ObservedAt: now, ValidUntil: now.Add(time.Minute), Maintenance: taskapi.AuthorityMaintenance{Kind: taskapi.ObserveAuthority, DueAt: now.Add(30 * time.Second)}}
}
func (b *codeInputBackend) Acquire(context.Context, taskapi.AcquireRequest) (taskapi.AuthorityObservation, error) {
	return b.grant(), nil
}
func (b *codeInputBackend) Observe(context.Context, taskapi.InspectRequest) (taskapi.AuthorityObservation, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.failAfter == "review" && b.created > 0 || b.failAfter == "publication" && b.published > 0 {
		return taskapi.AuthorityObservation{}, taskapi.ErrUnavailable
	}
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
	b.publicationRequest = q
	return codeapi.Publication{RequestID: q.RequestID, Head: codeapi.BranchHead{Branch: q.Branch, Version: q.ExpectedHead}, ObservedAt: time.Now().UTC()}, nil
}
func (b *codeInputBackend) InspectPublication(_ context.Context, q codeapi.PublishRequest) (codeapi.Publication, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if q != b.publicationRequest || q.ExpectedHead.ID != b.commit || b.published == 0 {
		return codeapi.Publication{}, codeapi.ErrConflict
	}
	return codeapi.Publication{RequestID: q.RequestID, Head: codeapi.BranchHead{Branch: q.Branch, Version: q.ExpectedHead}, ObservedAt: time.Now().UTC()}, nil
}
func (b *codeInputBackend) Create(_ context.Context, q codeapi.ReviewWrite) (codeapi.ReviewSnapshot, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.created++
	b.reviewRequest = q
	r := q.Target.Repository
	b.review = codeapi.ReviewSnapshot{Review: codeapi.ReviewRef{Provider: "independent-reviews", Instance: "reviews", Scope: "review-space", Repository: r, NativeID: "fixture-native-review"}, Head: q.Publication.Head.Version, Target: codeapi.BranchHead{Branch: q.Target, Version: codeapi.VersionRef{Repository: r, ID: b.base}}, Token: "fixture-exact-candidate", State: codeapi.ReviewOpen, ObservedAt: time.Now().UTC()}
	return b.review, nil
}
func (b *codeInputBackend) InspectWrite(_ context.Context, q codeapi.ReviewWrite) (codeapi.ReviewSnapshot, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.created == 0 || !reflect.DeepEqual(b.reviewRequest, q) {
		return codeapi.ReviewSnapshot{}, codeapi.ErrConflict
	}
	s := b.review
	s.ObservedAt = time.Now().UTC()
	return s, nil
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
	return submissionRoomFixture(t, version, "")
}
func submissionRoomFixture(t *testing.T, version int, managedDir string) (*roomManager, *service, collaborationExecutionRequest, *codeInputBackend) {
	t.Helper()
	m, c, assignment, facts := prepareAssignmentRoomFixture(t)
	d := c.Collaboration.Definition
	p := roomCodePolicy(collaborationCreateRequest{Caller: humanCaller, collaborationSelection: collaborationSelection{Source: d.Source, SourceSeq: d.SourceSeq, Root: d.Root, PlatformID: d.PlatformID, PlatformVersion: d.PlatformVersion}})
	d.Version, d.CodePolicy, d.PlatformID, d.PlatformVersion = collaboration.LeadFinishDefinitionVersion, p, "", 0
	if version == 5 {
		d.Version = collaboration.CodeDefinitionVersion
	}
	d.BranchScope, d.OperationScope = []string{p.TaskBranchPrefix + "*"}, []string{"code-workflow"}
	d.ManagedCommit = managedDir != ""
	facts.setCodeTasks(d)
	runner, b := submissionRunner(t, m, d, assignment, facts, version, managedDir)
	c.Version = leadFinishConfigVersion
	if version == 5 {
		c.Version = codeCollaborationConfigVersion
	}
	c.Collaboration.Definition = d
	c.Collaboration.Request.CodePolicy = p
	c.Collaboration.Request.DeliveryMode = "code"
	c.Collaboration.Request.SubtaskMergeMode = p.SubtaskMergeMode
	c.Collaboration.Request.BranchScope, c.Collaboration.Request.OperationScope = d.BranchScope, d.OperationScope
	svc := startRunnerRoomFixture(t, m, c, runner)
	req := collaborationExecutionRequest{ServiceInfo: svc.info, Caller: agentCallerIdentity(assignment.Worker), AssignmentID: assignment.ID}
	return m, svc, req, b
}

// Configure the same task source for Room observations and the Runner before
// starting either. Code tests may add parallel and integration tasks.
func (facts *dispatchTestSource) setCodeTasks(d collaboration.Definition) {
	facts.tasks = nil
	for _, ref := range d.Tasks {
		kind := "code"
		if ref == d.Root {
			kind = "epic"
		}
		facts.tasks = append(facts.tasks, taskapi.Task{Ref: ref, Kind: kind, State: taskapi.Open})
	}
}

// Prepare real Room/member identities and the journal without starting an
// execution. Code tests use the default local workspace; native Scion clone
// and legacy task execution remain covered by their own fixtures.
func prepareCodeRoomMembers(t *testing.T) (*roomManager, roomSummary, collaboration.Assignment, string) {
	t.Helper()
	m, create, dir := collaborationMembersFixture(t)
	room := createCollaborationRoom(t, m, create)
	return m, room, prepareFixtureAssignment(t, m, room, create).Assignments[0], dir
}

func prepareFixtureAssignment(t *testing.T, m *roomManager, room roomSummary, create collaborationCreateRequest) collaborationView {
	t.Helper()
	prepare := collaborationMemberTestRequest(m, room, "prepare-execution")
	prepare.Task, prepare.Preset, prepare.ExpectedRevision = create.Integration, "developer", 1
	return collaborationMemberOperation(t, m, "prepare", prepare)
}

func prepareAssignmentRoomFixture(t *testing.T) (*roomManager, managedRoomConfig, collaboration.Assignment, *dispatchTestSource) {
	t.Helper()
	m, create, facts := assignmentRoomSource(t)
	room := createCollaborationRoom(t, m, create)
	assignment := prepareFixtureAssignment(t, m, room, create).Assignments[0]
	m.mu.Lock()
	entry, err := m.workspaceRoom(room.RoomIdentity)
	var c managedRoomConfig
	if err == nil {
		c, err = m.readWorkspaceRoomConfig(entry)
	}
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	return m, c, assignment, facts
}

// Exercise the Runner and its durable records without scheduling a model turn.
func assignmentFixtureHost(m *roomManager, room RoomIdentity) collaboration.ExecutionHost {
	return collaboration.ExecutionHost{
		SharedFacts: true,
		Save:        func(e collaboration.Execution) error { return m.saveCollaborationExecution(room, e) },
		Handoff:     func(context.Context, collaboration.Execution) (uint64, error) { return 17, nil },
		Start:       func(context.Context) error { return nil },
		Settle:      func(context.Context) error { return nil },
	}
}

// The final config and Runner are fixed before the service and its actors
// start. Keep the production Store, access, profile and roster validation;
// only the platform responses and model component are controlled.
func startRunnerRoomFixture(t *testing.T, m *roomManager, c managedRoomConfig, runner *collaboration.Runner) *service {
	t.Helper()
	t.Cleanup(func() { _ = runner.Close(context.Background()) })
	if err := m.store.save(filepath.Join(m.roomDir(c.RoomID), "room-config.json"), c, maxPrivateFileBytes); err != nil {
		t.Fatal(err)
	}
	disableFixtureLead(t, m, c)
	access, _, _ := accessFixture(t)
	m.config.access = access
	m.factory = func(dir, id string, config serviceConfig) (*service, error) {
		var svc *service
		factory := controlledActivationFactory(func(id MemberIdentity, ctx context.Context) error {
			return collaborationConsumeInput(ctx, svc, id)
		}, nil)
		var err error
		svc, err = factory(dir, id, config)
		return svc, err
	}
	config, err := m.workspaceActivationConfig(c.RoomIdentity, "", runner)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := m.factory(m.roomDir(c.RoomID), c.RoomID, config)
	if err != nil {
		t.Fatal(err)
	}
	m.bindPlatformReferences(svc)
	m.mu.Lock()
	m.setRuntimeServiceLocked(c.RoomIdentity, svc)
	m.runtimes[c.RoomIdentity].status = "ready"
	m.mu.Unlock()
	svc.addCollaborationExecution(runner)
	if err := runner.Begin(t.Context()); err != nil {
		t.Fatal(err)
	}
	return svc
}

func (b *codeInputBackend) InspectWorkspace(_ context.Context, q codeapi.PrepareRequest) (codeapi.VersionObservation, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if q.Branch != b.branch || b.failAfter == "delivery" && b.created > 0 {
		return codeapi.VersionObservation{}, codeapi.ErrConflict
	}
	return codeapi.VersionObservation{Version: codeapi.VersionRef{Repository: q.Branch.Repository, ID: b.commit}, ObservedAt: time.Now().UTC()}, nil
}

func submissionRunner(t *testing.T, m *roomManager, d collaboration.Definition, assignment collaboration.Assignment, facts *dispatchTestSource, version int, managedDir string) (*collaboration.Runner, *codeInputBackend) {
	t.Helper()
	p := d.CodePolicy
	b := &codeInputBackend{task: assignment.Task, base: "c1" + strings.Repeat("a", 64), commit: "c1" + strings.Repeat("b", 64)}
	services := &collaboration.CodeServices{Bindings: p.Bindings, Facts: facts, Authority: b, Repository: b, Reviews: b, Directory: t.TempDir(), BindingID: "fixture-original-binding", MergeCommit: true, Closure: codeapi.ClosureGates{TargetProtection: true, SafeTaskCompletion: true}, ManagedWrites: true, Merges: &collaboration.MergeCoordinator{}}
	if d.ManagedCommit {
		services.Directory = managedDir
		repo := &submissionRepository{codeInputBackend: b}
		services.Repository, services.Reviews = repo, repo
	}
	host := assignmentFixtureHost(m, assignment.Worker.RoomIdentity)
	host.Code = services
	if d.ManagedCommit {
		host.TechnicalReady = func(_ context.Context, e collaboration.Execution, _ collaboration.TechnicalRequest) (uint64, error) {
			return 17 + uint64(len(e.TechnicalRequests)), nil
		}
	}
	host.CheckDeliverySubmission = func(context.Context, collaboration.Execution) error {
		b.mu.Lock()
		defer b.mu.Unlock()
		if !b.submissionReady {
			return errSubmissionWaiting
		}
		return nil
	}
	runner, err := collaboration.NewRunner(d, collaboration.Execution{ManagedCommit: d.ManagedCommit, Initiator: p.Authorization.HumanID, Version: version, Assignment: assignment, StartID: "compact-fixture-start", Phase: "reserved"}, facts, nil, nil, host)
	if err != nil {
		t.Fatal(err)
	}
	return runner, b
}
