package room

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// Only source/Review/repository responses are controlled. These tests exercise
// the real dispatcher, Runner, durable Store and Room input event deduplication.
type automaticRoomBackend struct {
	*codeInputBackend
	facts                            *dispatchTestSource
	handed, completed, released      bool
	merge                            *codeapi.MergeResult
	transitions, merges, completions atomic.Int32
	readWait                         atomic.Bool
	failVerification                 atomic.Bool
	closeRequest                     taskapi.CompletionRequest
	publicationDelay                 time.Duration
	workspace                        string
	updates                          int
	onRead                           func(context.Context)
	onMerge                          func(context.Context)
	onWrite                          func(string, taskapi.RequestID)
}

func (b *automaticRoomBackend) Create(ctx context.Context, q codeapi.ReviewWrite) (codeapi.ReviewSnapshot, error) {
	if b.onWrite != nil {
		b.onWrite("await_review_create", taskapi.RequestID(q.RequestID))
	}
	return b.codeInputBackend.Create(ctx, q)
}

func (b *automaticRoomBackend) Update(_ context.Context, q codeapi.ReviewWrite) (codeapi.ReviewSnapshot, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if q.Existing == nil || !b.review.SameCandidate(*q.Existing) || b.review.Target.Branch != q.Target {
		return codeapi.ReviewSnapshot{}, codeapi.ErrConflict
	}
	b.updates++
	b.review.Head = q.Publication.Head.Version
	b.review.ObservedAt = time.Now().UTC()
	return b.review, nil
}

func TestCollaborationLiveReviewCreate(t *testing.T) {
	parallelFixtureTest(t)
	m, _, req, r, d, b := codeRoomWorkflowStart(t, collaboration.SubtaskMergeAuto, true)
	observeRoomWrite(t, m, req, r, d, b)
	called := false
	check := b.onWrite
	b.onWrite = func(action string, id taskapi.RequestID) {
		called = true
		check(action, id)
	}
	if err := r.Publish(t.Context(), "publish", r.Worker(), r.Snapshot().Revision, collaboration.PublishInput{ExpectedHead: codeapi.VersionRef{Repository: d.CodePolicy.Epic.Repository, ID: b.commit}}); err != nil {
		t.Fatal(err)
	}
	if err := r.Review(t.Context(), "review", r.Worker(), r.Snapshot().Revision, collaboration.ReviewInput{PublicationID: "publish", Title: "Actual change", Body: "Author evidence"}); err != nil || !called {
		t.Fatal("review create", err)
	}
}

func (b *automaticRoomBackend) Observe(context.Context, taskapi.InspectRequest) (taskapi.AuthorityObservation, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	g := b.grant()
	g.Allowed = append(g.Allowed, taskapi.EnterReview)
	if b.handed {
		g.Allowed = []taskapi.AuthorityAction{taskapi.ResumeEditing, taskapi.MergeReview, taskapi.ReleaseResponsibility}
	}
	if b.completed || b.released {
		g.Responsibility = taskapi.ResponsibilityEnded
	}
	return g, nil
}
func (b *automaticRoomBackend) Transition(ctx context.Context, q taskapi.AuthorityTransition) (taskapi.AuthorityObservation, error) {
	if q.Action == taskapi.EnterReview && b.onWrite != nil {
		b.onWrite("await_transition", q.RequestID)
	}
	b.mu.Lock()
	if q.Action == taskapi.ReleaseResponsibility {
		b.released = true
	} else {
		b.transitions.Add(1)
		b.handed = true
	}
	b.mu.Unlock()
	return b.Observe(ctx, taskapi.InspectRequest{})
}
func (b *automaticRoomBackend) Read(ctx context.Context, q codeapi.ReviewRef) (codeapi.ReviewObservation, error) {
	if b.onRead != nil {
		b.onRead(ctx)
	}
	if b.readWait.Load() {
		<-ctx.Done()
		return codeapi.ReviewObservation{}, ctx.Err()
	}
	o, err := b.codeInputBackend.Read(ctx, q)
	o.MergeAllowed = true
	return o, err
}
func (b *automaticRoomBackend) Merge(ctx context.Context, q codeapi.MergeRequest) (codeapi.MergeResult, error) {
	b.merges.Add(1)
	if b.onMerge != nil {
		b.onMerge(ctx)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	result := codeapi.VersionRef{Repository: q.Expected.Head.Repository, ID: "c1" + strings.Repeat("d", 64)}
	m := codeapi.MergeResult{RequestID: q.RequestID, Snapshot: q.Expected, AuthorHead: q.Expected.Head, TargetBefore: q.Expected.Target.Version, Result: &result, State: codeapi.MergeApplied, ObservedAt: time.Now().UTC()}
	b.merge = &m
	return m, nil
}
func (b *automaticRoomBackend) InspectMerge(_ context.Context, q codeapi.MergeRequest) (codeapi.MergeResult, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.merge == nil || b.merge.RequestID != q.RequestID {
		return codeapi.MergeResult{}, codeapi.ErrOutcomeUnknown
	}
	m := *b.merge
	m.ObservedAt = time.Now().UTC()
	return m, nil
}
func (b *automaticRoomBackend) ReadBranch(ctx context.Context, q codeapi.BranchRef) (codeapi.BranchObservation, error) {
	o, err := b.codeInputBackend.ReadBranch(ctx, q)
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.completed && b.failVerification.Load() {
		return o, taskapi.ErrUnavailable
	}
	if b.merge != nil && b.merge.Snapshot.Target.Branch == q {
		o.Head.Version = *b.merge.Result
	}
	return o, err
}
func (b *automaticRoomBackend) Contains(_ context.Context, q codeapi.ContainmentRequest) (codeapi.Containment, error) {
	return codeapi.Containment{ContainmentRequest: q, Contains: true, ObservedAt: time.Now().UTC()}, nil
}
func (b *automaticRoomBackend) Complete(_ context.Context, q taskapi.CompletionRequest) (taskapi.CompletionObservation, error) {
	if b.onWrite != nil {
		b.onWrite("await_completion", q.RequestID)
	}
	b.completions.Add(1)
	b.mu.Lock()
	b.completed = true
	b.closeRequest = q
	b.mu.Unlock()
	b.facts.mu.Lock()
	for i := range b.facts.tasks {
		if b.facts.tasks[i].Ref == q.Task {
			b.facts.tasks[i].State = taskapi.Completed
		}
	}
	b.facts.mu.Unlock()
	return taskapi.CompletionObservation{RequestID: q.RequestID, Task: q.Task, MergeRequestID: q.Merge.RequestID, Fact: taskapi.Task{Ref: q.Task, Kind: "code", State: taskapi.Completed}, ObservedAt: time.Now().UTC()}, nil
}

func (b *automaticRoomBackend) InspectCompletion(_ context.Context, q taskapi.CompletionRequest) (taskapi.CompletionObservation, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if !b.completed || !reflect.DeepEqual(b.closeRequest, q) {
		return taskapi.CompletionObservation{}, taskapi.ErrConflict
	}
	return taskapi.CompletionObservation{RequestID: q.RequestID, Task: q.Task, MergeRequestID: q.Merge.RequestID, Fact: taskapi.Task{Ref: q.Task, Kind: "code", State: taskapi.Completed}, ObservedAt: time.Now().UTC()}, nil
}

func automaticRoomFixture(t *testing.T) (*roomManager, *service, collaborationExecutionRequest, *collaboration.Runner, collaboration.Definition, *automaticRoomBackend) {
	t.Helper()
	return codeRoomWorkflowFixture(t, collaboration.SubtaskMergeAuto)
}

func codeRoomWorkflowFixture(t *testing.T, mode collaboration.SubtaskMergeMode) (*roomManager, *service, collaborationExecutionRequest, *collaboration.Runner, collaboration.Definition, *automaticRoomBackend) {
	t.Helper()
	return codeRoomWorkflowStart(t, mode, false)
}

func codeRoomWorkflowStart(t *testing.T, mode collaboration.SubtaskMergeMode, submission bool) (*roomManager, *service, collaborationExecutionRequest, *collaboration.Runner, collaboration.Definition, *automaticRoomBackend) {
	t.Helper()
	return codeRoomWorkflow(t, mode, submission, submission && mode == collaboration.SubtaskMergeLeadReview)
}

func codeRoomWorkflow(t *testing.T, mode collaboration.SubtaskMergeMode, submission, managed bool) (*roomManager, *service, collaborationExecutionRequest, *collaboration.Runner, collaboration.Definition, *automaticRoomBackend) {
	t.Helper()
	m, c, assignment, f := prepareAssignmentRoomFixture(t)
	d := c.Collaboration.Definition
	p := roomCodePolicy(collaborationCreateRequest{Caller: humanCaller, collaborationSelection: collaborationSelection{Source: d.Source, SourceSeq: d.SourceSeq, Root: d.Root, PlatformID: d.PlatformID, PlatformVersion: d.PlatformVersion}})
	p.SubtaskMergeMode = mode
	d.Version, d.CodePolicy, d.PlatformID, d.PlatformVersion = collaboration.LeadFinishDefinitionVersion, p, "", 0
	d.BranchScope, d.OperationScope = []string{p.TaskBranchPrefix + "*"}, []string{"code-workflow"}
	version := 2
	if submission {
		version = 4
	}
	if managed || mode == collaboration.SubtaskMergeLeadReview {
		version, d.Version = 5, collaboration.CodeDefinitionVersion
		d.ManagedCommit = managed
	}
	d.Integration = d.Root
	d.Integration.NativeID = "final"
	if !slices.Contains(d.Tasks, d.Integration) {
		d.Tasks = append(d.Tasks, d.Integration)
	}
	parallel := d.Root
	parallel.NativeID = "parallel"
	d.Tasks = append(d.Tasks, parallel)
	f.setCodeTasks(d)
	base := &codeInputBackend{task: assignment.Task, base: "c1" + strings.Repeat("a", 64), commit: "c1" + strings.Repeat("b", 64)}
	b := &automaticRoomBackend{codeInputBackend: base, facts: f}
	code := &collaboration.CodeServices{Bindings: p.Bindings, Facts: f, Authority: b, Repository: b, Reviews: b, Directory: t.TempDir(), BindingID: "auto-room-binding", MergeCommit: true, Closure: codeapi.ClosureGates{TargetProtection: true, SafeTaskCompletion: true}, ManagedWrites: true, Merges: &m.codeMerges}
	if d.ManagedCommit {
		code.Repository = struct {
			*automaticRoomBackend
			codeapi.Committer
		}{b, &submissionRepository{codeInputBackend: base}}
		b.workspace = code.Directory
	}
	var svc *service
	r, err := collaboration.NewRunner(d, collaboration.Execution{ManagedCommit: d.ManagedCommit, Version: version, Assignment: assignment, StartID: strings.Repeat("e", 32), Initiator: humanCaller.ID, Phase: "reserved"}, f, nil, nil, collaboration.ExecutionHost{Code: code, SharedFacts: true,
		Save: func(e collaboration.Execution) error { return m.saveCollaborationExecution(c.RoomIdentity, e) },
		TechnicalReady: func(_ context.Context, e collaboration.Execution, _ collaboration.TechnicalRequest) (uint64, error) {
			return e.HandoffSeq + uint64(len(e.TechnicalRequests)), nil
		},
		Handoff: func(context.Context, collaboration.Execution) (uint64, error) { return 17, nil }, Start: func(context.Context) error { return nil }, Settle: func(context.Context) error { return nil },
		CheckTechnical: func() error {
			m.mu.Lock()
			defer m.mu.Unlock()
			control, err := m.loadCollaborationControl(c.RoomIdentity)
			if err == nil && (control.Paused || control.Ended || control.Pending != "" || slices.Contains(control.Stopped, assignment.Task)) {
				return ErrBusy
			}
			return err
		},
		DeliveryReady: func(ctx context.Context, e collaboration.Execution) error {
			return svc.collaborationDeliveryReady(ctx, d, e, nil)
		},
		Attention: func(ctx context.Context, e collaboration.Execution) error {
			return svc.collaborationExecutionAttention(ctx, d, e)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Install the same frozen Definition and Assignment the dispatcher reads.
	c.Version = leadFinishConfigVersion
	if managed || mode == collaboration.SubtaskMergeLeadReview {
		c.Version = codeCollaborationConfigVersion
	}
	c.Collaboration.Definition = d
	c.Collaboration.Request.CodePolicy = p
	c.Collaboration.Request.SubtaskMergeMode = mode
	c.Collaboration.Request.DeliveryMode = "code"
	c.Collaboration.Request.Integration = d.Integration
	c.Collaboration.Request.BranchScope, c.Collaboration.Request.OperationScope = d.BranchScope, d.OperationScope
	svc = startRunnerRoomFixture(t, m, c, r)
	req := collaborationExecutionRequest{ServiceInfo: svc.info, Caller: agentCallerIdentity(assignment.Worker), AssignmentID: assignment.ID}
	if submission {
		return m, svc, req, r, d, b
	}
	if err = r.Publish(t.Context(), "auto-room-publish", r.Worker(), r.Snapshot().Revision, collaboration.PublishInput{ExpectedHead: codeapi.VersionRef{Repository: p.Epic.Repository, ID: base.commit}}); err != nil {
		t.Fatal(err)
	}
	if err = r.Review(t.Context(), "auto-room-review", r.Worker(), r.Snapshot().Revision, collaboration.ReviewInput{PublicationID: "auto-room-publish", Title: "Actual change", Body: "Author evidence"}); err != nil {
		t.Fatal(err)
	}
	return m, svc, req, r, d, b
}

func deliverAutomaticRoom(t *testing.T, r *collaboration.Runner, b *automaticRoomBackend, failed bool) {
	t.Helper()
	result := "passed"
	if failed {
		result = "failed"
	}
	in := collaboration.DeliveryReferences{PublicationID: "auto-room-publish", ReviewRequestID: "auto-room-review", Commit: b.commit, Changes: []string{"one.txt"}, VerificationRefs: []string{"author check"}, AuthorChecks: []taskapi.AuthorCheck{{Commit: b.commit, Description: "Check actual change", Result: result, Required: true, Evidence: []string{"author test output"}}}}
	if err := r.DeliverReferences(t.Context(), "auto-room-delivery", r.Worker().AgentID, 0, "", in); err != nil {
		t.Fatal(err)
	}
}

func TestCollaborationAutomaticDispatchWithoutNewReservations(t *testing.T) {
	parallelFixtureTest(t)
	m, svc, req, r, d, b := automaticRoomFixture(t)
	deliverAutomaticRoom(t, r, b, false)
	for step, want := range []time.Duration{15 * time.Second, 20 * time.Second, 20 * time.Second} {
		if got := r.CodeStepBudget(r.Snapshot()).Limit; got != want {
			t.Fatalf("step %d budget %s, want %s", step, got, want)
		}
		if err := m.dispatchCollaboration(t.Context(), req.RoomIdentity); err != nil {
			t.Fatal(step, err)
		}
	}
	e := r.Snapshot()
	if !e.BusinessCompleted() || !e.LocalSettled || len(e.Acceptances) != 0 || b.transitions.Load() != 1 || b.merges.Load() != 1 || b.completions.Load() != 1 {
		t.Fatal(e.View())
	}
	scope, _ := b.facts.ReadScope(t.Context(), taskapi.Scope{})
	child := taskapi.Task{Relations: []taskapi.Relation{{Kind: "blocked_by", Target: &e.Assignment.Task, State: taskapi.Completed}}}
	if deps, err := collaboration.CompletedCodeDependencies(d, child, scope, []collaboration.Execution{e}); err != nil || len(deps) != 1 {
		t.Fatal(deps, err)
	}
	state, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	for _, msg := range state.Messages {
		if msg.Event != nil && msg.Event.ResultRef == "assignment:"+req.AssignmentID && (msg.Event.Kind == "delivery_ready" || msg.Event.Kind == "attention_required") {
			t.Fatal("normal auto subtask woke Lead", msg)
		}
	}
}

func TestCollaborationAutomaticFinishNotice(t *testing.T) {
	parallelFixtureTest(t)
	m, _, req, r, d, b := automaticRoomFixture(t)
	deliverAutomaticRoom(t, r, b, false)
	for range 2 {
		if err := r.AdvanceCode(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	b.failVerification.Store(true)
	q := collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: req.RoomIdentity, ServiceEpoch: m.epoch, Caller: humanCaller}}
	// Drive the real dispatch and notification owners one turn at a time.
	m.mu.Lock()
	if m.collaborationDispatchers == nil {
		m.collaborationDispatchers = map[RoomIdentity]*collaborationDispatcher{}
	}
	if m.collaborationDispatchers[req.RoomIdentity] == nil {
		loop := &collaborationDispatcher{cancel: func() {}, done: make(chan struct{}), wake: make(chan struct{}, 1)}
		close(loop.done)
		m.collaborationDispatchers[req.RoomIdentity] = loop
	}
	m.mu.Unlock()
	for i := 1; i <= 4; i++ {
		if err := m.dispatchCollaboration(t.Context(), req.RoomIdentity); (err != nil) != (i <= 3) {
			t.Fatal(i, err)
		}
		if err := m.syncCollaborationOperations(t.Context(), req.RoomIdentity); err != nil {
			t.Fatal(err)
		}
		e := r.Snapshot()
		g := localCollaborationExecutionGuidance(e, e.View(), collaborationControl{}, d)
		if i < 3 {
			if len(e.OperationNotices) != 0 || g.Owner != "service" {
				t.Fatal(i, g, e.OperationNotices)
			}
		} else if len(e.OperationNotices) != 1 || e.OperationNotices[0].Seq == 0 || g.Owner != "operator" || g.OperationID != e.FinishID || !slices.Contains(g.Reasons, "post_merge_verification_failed") {
			t.Fatal(i, g, e.OperationNotices)
		}
	}
	action := operationRequest(t, m, q, "reconcile")
	if action.Basis.OriginalOperationID != r.Snapshot().FinishID {
		t.Fatal("notice lost original finish", action.Basis.OriginalOperationID)
	}
	b.failVerification.Store(false)
	for range 2 {
		if w := managerHTTP(m, "/v1/collaboration/operation", action); w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	view, err := m.collaborationProjection(q)
	if err != nil || len(view.Operations) != 1 || view.Operations[0].Status != "resolved" || !r.Snapshot().BusinessCompleted() || b.merges.Load() != 1 || b.completions.Load() != 1 {
		t.Fatal(err, len(view.Operations), r.Snapshot().Phase)
	}
}

func TestCollaborationAutomaticDeliveryWakesRetainedLoop(t *testing.T) {
	m, _, req, r, d, b := automaticRoomFixture(t)
	observeRoomWrite(t, m, req, r, d, b)
	input := collaboration.DeliveryReferences{PublicationID: "auto-room-publish", ReviewRequestID: "auto-room-review", Commit: b.commit, Changes: []string{"one.txt"}, VerificationRefs: []string{"author output"}, AuthorChecks: []taskapi.AuthorCheck{{Commit: b.commit, Description: "Actual author check", Result: "passed", Required: true, Evidence: []string{"author output"}}}}
	req.OperationID, req.DeliveryReferences = strings.Repeat("d", 32), &input
	if _, err := m.collaborationExecutionOperation(t.Context(), req, "delivery"); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if r.Snapshot().BusinessCompleted() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("delivery and successful steps did not wake retained owner", r.Snapshot().View())
}

func TestCollaborationAutomaticNotificationAndControl(t *testing.T) {
	parallelFixtureTest(t)
	m, svc, req, r, d, b := automaticRoomFixture(t)
	deliverAutomaticRoom(t, r, b, true)
	for range 2 {
		if err := m.dispatchCollaboration(t.Context(), req.RoomIdentity); err != nil {
			t.Fatal(err)
		}
	}
	state, _ := svc.store.LoadRoom()
	count := 0
	for _, msg := range state.Messages {
		if msg.Event != nil && msg.Event.ResultRef == "assignment:"+req.AssignmentID && msg.Event.Kind == "attention_required" {
			count++
		}
	}
	if count != 1 || b.transitions.Load() != 0 {
		t.Fatal("exception delivery not deduplicated", count)
	}
	// Final integration retains its original Lead delivery event.
	e := r.Snapshot()
	final := d
	final.Integration = e.Assignment.Task
	pending := e
	pending.Delivery, pending.DeliveryID = nil, ""
	pending.Initiator, pending.HandoffText = humanCaller.ID, "Prepare the final integration from the saved dependency results."
	for range 2 {
		if _, err := svc.collaborationAssignmentReady(t.Context(), pending); err != nil {
			t.Fatal(err)
		}
	}
	state, _ = svc.store.LoadRoom()
	premature, workerInputs := 0, 0
	for _, msg := range state.Messages {
		if msg.Event != nil && msg.Event.ResultRef == "assignment:"+req.AssignmentID && msg.Event.Kind == "attention_required" {
			premature++
		}
		if msg.Directed != nil && msg.Directed.Category == "assignment_ready" && msg.ClientMessageID == "assignment-"+pending.StartID {
			workerInputs++
			if len(msg.Directed.Targets) != 1 || msg.Directed.Targets[0] != pending.Assignment.Worker.MembershipID {
				t.Fatal("final assignment went to the wrong owner", msg)
			}
		}
	}
	if premature != count || workerInputs != 1 {
		t.Fatal("final preparation must not wake Lead before delivery or duplicate worker input", premature, count, workerInputs)
	}
	for range 2 {
		if err := svc.collaborationDeliveryReady(t.Context(), final, e, nil); err != nil {
			t.Fatal(err)
		}
	}
	state, _ = svc.store.LoadRoom()
	count = 0
	for _, msg := range state.Messages {
		if msg.Event != nil && msg.Event.Kind == "delivery_ready" {
			count++
		}
	}
	if count != 1 {
		t.Fatal("final delivery lost or duplicated", count)
	}
	m.mu.Lock()
	control, _ := m.loadCollaborationControl(req.RoomIdentity)
	control.Paused = true
	err := m.saveCollaborationControl(control)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err = m.dispatchCollaboration(t.Context(), req.RoomIdentity); err != nil {
		t.Fatal(err)
	}
	if b.transitions.Load() != 0 {
		t.Fatal("global pause bypassed")
	}
}

func TestCollaborationAutomaticSlowPeerBudget(t *testing.T) {
	parallelFixtureTest(t)
	synctest.Test(t, testAutomaticSlowPeerBudget)
}

func testAutomaticSlowPeerBudget(t *testing.T) {
	m, svc, req, first, d, slow := automaticRoomFixture(t)
	deliverAutomaticRoom(t, first, slow, false)
	if err := first.AdvanceCode(t.Context()); err != nil {
		t.Fatal(err)
	}
	slow.readWait.Store(true)
	_, b := automaticParallelRunner(t, m, svc, req, first, d, slow)
	start := time.Now()
	err := m.advanceCollaborationCode(t.Context(), req.RoomIdentity, &collaborationDispatcher{})
	if err == nil || time.Since(start) > 8*time.Second {
		t.Fatal("slow task escaped bounded step", err, time.Since(start))
	}
	if b.transitions.Load() != 1 || slow.merges.Load() != 0 {
		t.Fatal("slow peer starved an independent task")
	}
	slow.readWait.Store(false)
}

func TestCollaborationAutomaticDurableHostControls(t *testing.T) {
	parallelFixtureTest(t)
	m, _, req, r, _, b := automaticRoomFixture(t)
	deliverAutomaticRoom(t, r, b, false)
	for _, kind := range []string{"pause", "stop", "pending", "end"} {
		m.mu.Lock()
		c, err := m.loadCollaborationControl(req.RoomIdentity)
		c.Paused, c.Ended, c.Pending, c.Stopped = false, false, "", nil
		switch kind {
		case "pause":
			c.Paused = true
		case "stop":
			c.Stopped = []taskapi.TaskRef{r.Snapshot().Assignment.Task}
		case "pending":
			c.Pending = "original-pending-control"
		case "end":
			c.Ended = true
		}
		if err == nil {
			err = m.saveCollaborationControl(c)
		}
		m.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		if err = m.dispatchCollaboration(t.Context(), req.RoomIdentity); err != nil {
			t.Fatal(kind, err)
		}
		if b.transitions.Load() != 0 || b.merges.Load() != 0 || b.completions.Load() != 0 {
			t.Fatal("durable host control bypassed", kind)
		}
	}
}

func automaticParallelRunner(t *testing.T, m *roomManager, svc *service, req collaborationExecutionRequest, first *collaboration.Runner, d collaboration.Definition, slow *automaticRoomBackend) (*collaboration.Runner, *automaticRoomBackend) {
	t.Helper()
	assignment := first.Snapshot().Assignment
	// Keep the measured pair adjacent in dispatch order. The service retains
	// a closed original mode marker with a random ID; it must not split this pair.
	assignment.ID = first.AssignmentID() + "-parallel"
	assignment.Worker.MembershipID = strings.Repeat("a", 32)
	assignment.Task.NativeID = "parallel"
	b := &automaticRoomBackend{codeInputBackend: &codeInputBackend{task: assignment.Task, base: slow.base, commit: slow.commit}, facts: slow.facts}
	code := &collaboration.CodeServices{Bindings: d.CodePolicy.Bindings, Facts: b.facts, Authority: b, Repository: b, Reviews: b, Directory: t.TempDir(), BindingID: "parallel-auto-binding", MergeCommit: true, Closure: codeapi.ClosureGates{TargetProtection: true, SafeTaskCompletion: true}, ManagedWrites: true, Merges: &m.codeMerges}
	second, err := collaboration.NewRunner(d, collaboration.Execution{Version: first.Snapshot().Version, Assignment: assignment, StartID: strings.Repeat("b", 32), Phase: "reserved"}, b.facts, nil, nil, collaboration.ExecutionHost{Code: code, SharedFacts: true,
		Save:    func(e collaboration.Execution) error { return m.saveCollaborationExecution(req.RoomIdentity, e) },
		Handoff: func(context.Context, collaboration.Execution) (uint64, error) { return 18, nil }, Start: func(context.Context) error { return nil }, Settle: func(context.Context) error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = second.Close(context.Background()) })
	svc.addCollaborationExecution(second)
	if err = second.Begin(t.Context()); err != nil {
		t.Fatal(err)
	}
	if first.Snapshot().Version == 4 {
		return second, b
	}
	if err = second.Publish(t.Context(), "auto-room-publish", second.Worker(), second.Snapshot().Revision, collaboration.PublishInput{ExpectedHead: codeapi.VersionRef{Repository: d.CodePolicy.Epic.Repository, ID: b.commit}}); err != nil {
		t.Fatal(err)
	}
	if err = second.Review(t.Context(), "auto-room-review", second.Worker(), second.Snapshot().Revision, collaboration.ReviewInput{PublicationID: "auto-room-publish", Title: "Parallel change", Body: "Author evidence"}); err != nil {
		t.Fatal(err)
	}
	deliverAutomaticRoom(t, second, b, false)
	return second, b
}

func TestCollaborationAutomaticMergeWindowsRotate(t *testing.T) {
	synctest.Test(t, testAutomaticMergeWindowsRotate)
}

func testAutomaticMergeWindowsRotate(t *testing.T) {
	m, svc, req, first, d, a := automaticRoomFixture(t)
	deliverAutomaticRoom(t, first, a, false)
	second, b := automaticParallelRunner(t, m, svc, req, first, d, a)
	for _, r := range []*collaboration.Runner{first, second} {
		if err := r.AdvanceCode(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	loop := &collaborationDispatcher{}
	tail, cancel := context.WithTimeout(t.Context(), 17*time.Second)
	defer cancel()
	if err := m.advanceCollaborationCode(tail, req.RoomIdentity, loop); err != nil || loop.codeAfter != "" || a.merges.Load() != 0 || b.merges.Load() != 0 {
		t.Fatal("long step started in tail", err, loop.codeAfter, a.merges.Load(), b.merges.Load(), first.CodeStepBudget(first.Snapshot()), second.CodeStepBudget(second.Snapshot()))
	}
	check := func(ctx context.Context, min, max time.Duration, delay time.Duration) {
		deadline, ok := ctx.Deadline()
		if left := time.Until(deadline); !ok || left < min || left > max {
			t.Fatal("wrong step window", left)
		}
		select {
		case <-time.After(delay):
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	for _, backend := range []*automaticRoomBackend{a, b} {
		reads := 0
		backend.onRead = func(ctx context.Context) {
			reads++
			if reads == 1 {
				check(ctx, 4*time.Second, 5*time.Second, 2*time.Second)
			} else {
				check(ctx, 15*time.Second, 20*time.Second, 0)
			}
		}
		backend.onMerge = func(ctx context.Context) { check(ctx, 15*time.Second, 20*time.Second, 12*time.Second) }
	}
	for i, r := range []*collaboration.Runner{first, second} {
		start := time.Now()
		if err := m.advanceCollaborationCode(t.Context(), req.RoomIdentity, loop); err != nil {
			t.Fatal(err)
		}
		if elapsed := time.Since(start); elapsed != 14*time.Second {
			t.Fatal("unexpected refresh and merge duration", i, elapsed)
		}
		if loop.codeAfter != r.AssignmentID() || a.merges.Load() != 1 || b.merges.Load() != int32(i) || a.completions.Load() != 0 || b.completions.Load() != 0 {
			t.Fatal("rotation lost deferred runner", i, loop.codeAfter)
		}
	}

	for _, backend := range []*automaticRoomBackend{a, b} {
		backend.onRead, backend.onMerge = nil, nil
	}
	for range 2 {
		if err := m.advanceCollaborationCode(t.Context(), req.RoomIdentity, loop); err != nil {
			t.Fatal(err)
		}
	}
	if a.completions.Load() != 1 || b.completions.Load() != 1 || !first.Snapshot().BusinessCompleted() || !second.Snapshot().BusinessCompleted() {
		t.Fatal("did not settle both original merges")
	}
}

func (b *automaticRoomBackend) Publish(ctx context.Context, q codeapi.PublishRequest) (codeapi.Publication, error) {
	if b.publicationDelay > 0 {
		select {
		case <-ctx.Done():
			return codeapi.Publication{}, ctx.Err()
		case <-time.After(b.publicationDelay):
		}
	}
	return b.codeInputBackend.Publish(ctx, q)
}

func submitAutomaticChange(t *testing.T, r *collaboration.Runner, commit string) {
	t.Helper()
	input := collaboration.DeliverySubmissionInput{Commit: commit, Changes: []string{"one.txt"}, VerificationRefs: []string{"author check"}, AuthorChecks: []taskapi.AuthorCheck{{Commit: commit, Description: "Check actual change", Result: "passed", Required: true, Evidence: []string{"author test output"}}}}
	input.Review.Title, input.Review.Body = "Actual change", "Author evidence"
	if err := r.SubmitDelivery(t.Context(), "submission", r.Worker(), r.Snapshot().Revision, input); err != nil {
		t.Fatal(err)
	}
}

func TestCollaborationSubmissionContinuation(t *testing.T) {
	parallelFixtureTest(t)
	synctest.Test(t, func(t *testing.T) {
		m, _, req, r, _, b := codeRoomWorkflowStart(t, collaboration.SubtaskMergeAuto, true)
		submitAutomaticChange(t, r, b.commit)
		advance := func() {
			t.Helper()
			if err := m.advanceCollaborationCode(t.Context(), req.RoomIdentity, nil); err != nil {
				t.Fatal(err)
			}
		}
		// A successful but slow publish leaves less than the next minimum.
		b.publicationDelay = 3 * time.Second
		advance()
		if b.published != 1 || b.created != 0 {
			t.Fatal("borrowed time from the next turn")
		}
		// Pause while the Review write is in flight. Keep its receipt, then
		// yield before delivery even though the time budget is sufficient.
		setPause := func(paused bool) {
			m.mu.Lock()
			defer m.mu.Unlock()
			c, err := m.loadCollaborationControl(req.RoomIdentity)
			if err != nil {
				t.Fatal(err)
			}
			c.Paused = paused
			c.Revision++
			if err := m.saveCollaborationControl(c); err != nil {
				t.Fatal(err)
			}
		}
		b.onWrite = func(action string, _ taskapi.RequestID) {
			if action == "await_review_create" {
				setPause(true)
			}
		}
		advance()
		if b.created != 1 || len(r.Snapshot().CodeReviews) != 1 || r.Snapshot().Delivery != nil {
			t.Fatal("lost Review receipt or ignored pause")
		}
		setPause(false)
		advance()
		if r.Snapshot().DeliveryID != "submission" || b.transitions.Load() != 1 || b.merges.Load() != 0 || b.published != 1 || b.created != 1 {
			t.Fatal("expected only delivery and its automatic handoff", r.Snapshot().Phase)
		}
	})
}

func TestCollaborationParallelInitialSubmissions(t *testing.T) {
	parallelFixtureTest(t)
	t.Run("healthy", func(t *testing.T) { testParallelSubmissions(t, false) })
	t.Run("workspace conflict", func(t *testing.T) { testParallelSubmissions(t, true) })
}
func testParallelSubmissions(t *testing.T, blocked bool) {
	synctest.Test(t, func(t *testing.T) {
		m, svc, req, first, d, a := codeRoomWorkflowStart(t, collaboration.SubtaskMergeAuto, true)
		second, b := automaticParallelRunner(t, m, svc, req, first, d, a)
		a.publicationDelay, b.publicationDelay = 12*time.Second, 10*time.Second
		for _, r := range []*collaboration.Runner{first, second} {
			submitAutomaticChange(t, r, a.commit)
		}
		for _, change := range []func(*collaboration.Execution, collaboration.Execution){
			func(b *collaboration.Execution, a collaboration.Execution) {
				b.CodePreparation.Request.Branch = a.CodePreparation.Request.Branch
			},
			func(b *collaboration.Execution, a collaboration.Execution) {
				b.CodePreparation.Request.Directory = a.CodePreparation.Request.Directory
			},
			func(b *collaboration.Execution, a collaboration.Execution) { b.Assignment.Worker = a.Assignment.Worker },
			func(b *collaboration.Execution, a collaboration.Execution) { b.TechnicalID = "rework" },
			func(b *collaboration.Execution, a collaboration.Execution) { b.Phase = "blocked" },
		} {
			x, y := first.Snapshot(), second.Snapshot()
			change(&y, x)
			if independentSubmissions(x, y) {
				t.Fatal("unsafe pair")
			}
		}
		loop := &collaborationDispatcher{}
		start := time.Now()
		for i := range 3 {
			if blocked && i == 2 {
				a.failAfter = "delivery"
			}
			err := m.advanceCollaborationCode(t.Context(), req.RoomIdentity, loop)
			if blocked && i == 2 {
				if !errors.Is(err, codeapi.ErrConflict) {
					t.Fatal(err)
				}
			} else if err != nil {
				t.Fatal(i, err)
			}
			for _, r := range []*collaboration.Runner{first, second} {
				e := r.Snapshot()
				if blocked && i == 2 && r == first {
					if e.Phase != "blocked" || e.Delivery != nil || r.CodeStepBudget(e).Limit != 0 {
						t.Fatal(e.Phase)
					}
					continue
				}
				if len(e.CodePublications) != 1 || (len(e.CodeReviews) == 1) != (i >= 1) || (e.Delivery != nil) != (i == 2) {
					t.Fatal(i, e.Phase, e.Assignment.ID)
				}
			}
		}
		if time.Since(start) != 12*time.Second || a.published != 1 || b.published != 1 || a.created != 1 || b.created != 1 || a.transitions.Load()+b.transitions.Load() != 0 {
			t.Fatal(time.Since(start), a.published, b.published, a.created, b.created)
		}
	})
}

func TestCollaborationMissedDeliveryWake(t *testing.T) {
	parallelFixtureTest(t)
	for _, fail := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			m, _, req, r, _, b := automaticRoomFixture(t)
			facts := countRoomScopeReads(t, m, b.facts)
			b.onWrite = func(action string, _ taskapi.RequestID) {
				if action == "await_completion" {
					facts.fail = fail
				}
			}
			m.mu.Lock()
			m.startCollaborationDispatchLocked(req.RoomIdentity)
			loop := m.collaborationDispatchers[req.RoomIdentity]
			m.mu.Unlock()
			synctest.Wait()
			// Persist the delivery outside the notifying request path.
			deliverAutomaticRoom(t, r, b, false)
			synctest.Wait()
			if b.transitions.Load() != 0 {
				t.Fatal("unexpected delivery signal")
			}
			time.Sleep(10 * time.Second)
			synctest.Wait()
			if !r.Snapshot().BusinessCompleted() || b.transitions.Load() != 1 || b.merges.Load() != 1 || b.completions.Load() != 1 {
				t.Fatal("ticker did not recover original delivery", r.Snapshot().Phase)
			}
			// Startup, handoff, merge and finish each read the full scope.
			// Only a failed final observation needs the pending wake.
			want := int32(4)
			if fail {
				want++
			}
			if facts.reads.Load() != want || (loop.scopeError != "") != fail {
				t.Fatal("unexpected final refresh", facts.reads.Load(), loop.scopeError)
			}
			facts.fail = false
			b.facts.mu.Lock()
			b.facts.tasks[0].Title = "external update"
			b.facts.mu.Unlock()
			time.Sleep(10 * time.Second)
			synctest.Wait()
			if facts.reads.Load() != want+1 || loop.scopeError != "" || loop.observation.Tasks[0].Title != "external update" || b.completions.Load() != 1 {
				t.Fatal("missed external update or repeated completion")
			}
		})
	}
}
