package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/localtasks"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func TestCollaborationLeadPreparationAndExplicitRepair(t *testing.T) {
	parallelFixtureTest(t)
	m, room, start, dir := collaborationExecutionFixture(t, nil, nil)
	c, _ := readManagedRoom(t, m, room)
	d := c.Collaboration.Definition
	entry, _ := m.workspaceRoom(room.RoomIdentity)
	req := start
	req.OperationID = entry.CreateID
	before, _ := os.ReadFile(filepath.Join(dir, "task-calls"))
	prepared, err := m.prepareCollaborationLead(req)
	if err != nil || prepared.LeadPreparation == nil {
		t.Fatal(prepared, err)
	}
	m.mu.Lock()
	f, err := m.readToolBindingsLocked(room.RoomIdentity)
	reason := m.collaborationLeadToolReasonLocked(d)
	m.mu.Unlock()
	if err != nil || reason != "" || len(f.Bindings) != 1 || f.Bindings[0].MembershipID != d.Lead.MembershipID {
		t.Fatal(f, reason, err)
	}
	after, _ := os.ReadFile(filepath.Join(dir, "task-calls"))
	if !bytes.Equal(before, after) {
		t.Fatal("lead preparation acquired worker claim")
	}
	again, err := m.prepareCollaborationLead(req)
	if err != nil || !reflect.DeepEqual(prepared, again) {
		t.Fatal("preparation replay", again, err)
	}
	execution := collaborationExecutionOperation(t, m, "start", start)
	calls, err := os.ReadFile(filepath.Join(dir, "task-calls"))
	if err != nil || !bytes.Contains(calls, []byte(`"claim"`)) {
		t.Fatal("worker start did not record a claim", err)
	}
	if execution.Assignment.Worker == d.Lead {
		t.Fatal("lead became worker")
	}
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	binding := tool.Binding{AgentID: d.Lead.AgentID, MembershipID: d.Lead.MembershipID, Tool: "scion", PlatformID: d.PlatformID}
	revision := f.TargetRevisions[toolBindingKey(binding)]
	f, _, err = m.changeToolBindingLocked(t.Context(), toolBindingChange{ServiceEpoch: m.epoch, RoomIdentity: room.RoomIdentity, Caller: humanCaller, ExpectedBindingRevision: &revision, Binding: binding, Enabled: false})
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = m.prepareCollaborationLead(req); err == nil {
		t.Fatal("replay restored revoked binding")
	}
	old, err := os.ReadFile(m.toolBindingsPath(room.RoomIdentity))
	if err != nil {
		t.Fatal(err)
	}
	// Reads retain the actual gap and never repair it.
	v, err := m.collaborationProjection(collaborationUIRequest{collaborationMemberRequest: collaborationMemberTestRequest(m, room, "")})
	if err != nil {
		t.Fatal(err)
	}
	_ = v
	latest, _ := os.ReadFile(m.toolBindingsPath(room.RoomIdentity))
	if !bytes.Equal(old, latest) {
		t.Fatal("projection changed tools")
	}
	// Existing explicit member tool writer repairs the old Room and wakes only Lead.
	revision = f.TargetRevisions[toolBindingKey(binding)]
	m.mu.Lock()
	_, _, err = m.changeToolBindingLocked(t.Context(), toolBindingChange{ServiceEpoch: m.epoch, RoomIdentity: room.RoomIdentity, Caller: humanCaller, ExpectedBindingRevision: &revision, Binding: binding, Enabled: true, PlatformVersion: d.PlatformVersion})
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	state, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	events := 0
	for _, msg := range state.Messages {
		if msg.Event != nil && msg.Event.Kind == "collaboration_lead_tool_ready" {
			events++
			if !reflect.DeepEqual(msg.Event.Targets, []string{d.Lead.MembershipID}) {
				t.Fatal(msg)
			}
		}
	}
	if events != 2 {
		t.Fatal("expected initial enable and explicit repair events", events)
	}
	m.mu.Lock()
	err = m.notifyCollaborationLeadToolLocked(t.Context(), room.RoomIdentity)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	repeated, _ := svc.store.LoadRoom()
	if repeated.LatestSeq != state.LatestSeq {
		t.Fatal("tool event repeated")
	}
}

func TestCollaborationLeadPreparationBlockersNoClaim(t *testing.T) {
	parallelFixtureTest(t)
	for _, kind := range []string{"disabled", "generation", "account", "version", "membership", "paused"} {
		t.Run(kind, func(t *testing.T) {
			m, room, create, dir := collaborationExecutionRoom(t)
			c, _ := readManagedRoom(t, m, room)
			d := c.Collaboration.Definition
			// Lead preparation validates the saved repository and account, but
			// does not use a worker checkout or a prepared assignment.
			w := collaborationWorkspace(create.Root, create.PlatformID)
			w.Repository.Branch = "main"
			setTestEffectiveWorkspace(t, m, room, w, c.WorkspaceVersion+1)
			req := collaborationExecutionRequest{
				ServiceInfo: ServiceInfo{RoomIdentity: room.RoomIdentity, ServiceEpoch: m.epoch},
				Caller:      humanCaller, OperationID: create.CreateID,
			}
			b := tool.Binding{AgentID: d.Lead.AgentID, MembershipID: d.Lead.MembershipID, Tool: "scion", PlatformID: d.PlatformID}
			var wantReason string
			switch kind {
			case "paused":
				dispatchControl(t, m, req, "pause_dispatch", "hold-before-lead", 0)
			case "membership":
				req.Caller = agentCallerIdentity(d.Lead)
			case "disabled":
				m.mu.Lock()
				_, _, err := m.changeToolBindingLocked(t.Context(), toolBindingChange{ServiceEpoch: m.epoch, RoomIdentity: room.RoomIdentity, Caller: humanCaller, ExpectedBindingRevision: new(uint64), Binding: b, Enabled: false})
				m.mu.Unlock()
				if err != nil {
					t.Fatal(err)
				}
				wantReason = "lead_tool_disabled"
			case "version":
				m.mu.Lock()
				platforms, err := m.readPlatforms()
				if err == nil {
					platforms.Platforms[0].Version++
					err = m.store.save(m.platformsPathForTest(), platforms, maxPrivateFileBytes)
				}
				m.mu.Unlock()
				if err != nil {
					t.Fatal(err)
				}
				wantReason = "lead_tool_missing"
			case "generation", "account":
				// Keep the binding structurally valid and stale in just one field.
				if kind == "generation" {
					b.PlatformGeneration = "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee"
				} else {
					b.PlatformID = "ffffffffffffffffffffffffffffffff"
					b.PlatformGeneration = w.Binding.PlatformGeneration
				}
				m.mu.Lock()
				f, err := m.readToolBindingsLocked(room.RoomIdentity)
				if err == nil {
					f.Bindings = append(f.Bindings, b)
					f.Revision++
					f.TargetRevisions[toolBindingKey(b)] = f.Revision
					err = m.store.save(m.toolBindingsPath(room.RoomIdentity), f, 1<<20)
				}
				m.mu.Unlock()
				if err != nil {
					t.Fatal(err)
				}
				wantReason = "lead_tool_account_mismatch"
			}
			bindings := func() []byte {
				t.Helper()
				data, err := os.ReadFile(m.toolBindingsPath(room.RoomIdentity))
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
				return data
			}
			before := bindings()
			v, err := m.prepareCollaborationLead(req)
			if kind == "paused" {
				if err != nil || !v.DispatchPaused {
					t.Fatal(v, err)
				}
			} else if kind == "membership" {
				if !errors.Is(err, ErrIdentity) {
					t.Fatal("expected caller rejection", err)
				}
			} else {
				var diag *requestDiagnostic
				if !errors.As(err, &diag) || diag.Reason != wantReason || !errors.Is(err, ErrConflict) {
					t.Fatal("expected", wantReason, "got", err)
				}
			}
			if !reflect.DeepEqual(before, bindings()) {
				t.Fatal("blocked preparation changed tools")
			}
			data, err := os.ReadFile(filepath.Join(dir, "task-calls"))
			if err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(data, []byte(`"claim"`)) {
				t.Fatal("blocked preparation acquired claim", string(data))
			}
		})
	}
}

func TestCollaborationLeadOriginalQuestionAndReply(t *testing.T) {
	parallelFixtureTest(t)
	type saved struct {
		unit followupUnit
		err  error
	}
	ready := make(chan saved, 1)
	var manager *roomManager
	var assignment string
	m, room, start := collaborationWorkerFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		if id != s.collaborationRun.Lead() {
			<-ctx.Done()
			return ctx.Err()
		}
		agent, err := s.store.LoadAgent(id)
		if err != nil {
			ready <- saved{err: err}
			return err
		}
		value, err := manager.coordinateCollaboration(ctx, collaborationCoordinationRequest{ServiceInfo: s.info, Caller: agentCallerIdentity(id), AssignmentID: assignment, Text: "Please enable the selected platform tool for the lead to verify this delivery.", TurnNumber: agent.TurnNumber}, "question")
		if err != nil {
			ready <- saved{err: err}
			return err
		}
		ready <- saved{unit: value.(followupUnit)}
		<-ctx.Done()
		return ctx.Err()
	}, true)
	manager = m
	assignment = start.AssignmentID
	run := collaborationExecutionOperation(t, m, "start", start)
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	m.mu.Unlock()
	if _, err := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: room.RoomIdentity, Caller: humanCaller, ClientMessageID: "ask-lead-decision", Text: "Inspect this Assignment and report the exact configuration needed."}); err != nil {
		t.Fatal(err)
	}
	var original saved
	select {
	case original = <-ready:
	case <-time.After(10 * time.Second):
		t.Fatal("lead did not save question")
	}
	if original.err != nil {
		t.Fatal(original.err)
	}
	lead := svc.collaborationRun.Lead()
	req := collaborationCoordinationRequest{ServiceInfo: start.ServiceInfo, Caller: humanCaller, AssignmentID: assignment, QuestionOwner: &lead, ObjectRef: original.unit.ObjectRef, UnitRef: original.unit.Ref, QuestionRef: original.unit.Questions[0].Ref}
	viewReq := collaborationUIRequest{collaborationMemberRequest: collaborationMemberTestRequest(m, room, "")}
	v, err := m.collaborationProjection(viewReq)
	if err != nil || v.Progress.PendingAnswers != 0 {
		t.Fatal("private question counted", v.Progress, err)
	}
	invalidTurn := collaborationCoordinationRequest{ServiceInfo: svc.info, Caller: agentCallerIdentity(lead), AssignmentID: assignment, QuestionOwner: &lead, TurnNumber: original.unit.TurnNumber + 1, Text: "invalid turn question"}
	if _, err := m.coordinateCollaboration(t.Context(), invalidTurn, "question"); err == nil {
		t.Fatal("stale lead turn created question")
	}
	publish := req
	publish.ServiceInfo, publish.Caller = svc.info, agentCallerIdentity(lead)
	publish.ObjectRef, publish.UnitRef, publish.QuestionOwner = "", "", nil
	read, err := m.coordinateCollaboration(t.Context(), publish, "question_read")
	if err != nil || read.(followupQuestion).Ref != req.QuestionRef {
		t.Fatal("unpublished Lead question compact read", read, err)
	}
	e := collaboration.Execution{Assignment: run.Assignment}
	e.Assignment.Task.Provider, e.Assignment.Task.NativeID = "builtin", localtasks.IntegrationID
	verdict := collaborationExecutionRequest{Caller: publish.Caller, Acceptance: &collaboration.AcceptanceInput{Decision: "accepted"}}
	var diagnostic *requestDiagnostic
	if err := svc.store.checkIntegrationAcceptance(e, lead, verdict); !errors.As(err, &diagnostic) || diagnostic.Reason != "answer_pending" {
		t.Fatal("unpublished Lead question", err)
	}
	e.Assignment.ID = "another-assignment"
	if err := svc.store.checkIntegrationAcceptance(e, lead, verdict); err != nil {
		t.Fatal("unrelated question", err)
	}
	pub, err := m.coordinateCollaboration(t.Context(), publish, "publish_question")
	if err != nil {
		t.Fatal(err)
	}
	receipt := pub.(PostReceipt)
	replay, err := m.coordinateCollaboration(t.Context(), req, "publish_question")
	if err != nil || replay.(PostReceipt).Seq != receipt.Seq {
		t.Fatal(replay, err)
	}
	v, err = m.collaborationProjection(viewReq)
	if err != nil || len(v.Questions) != 1 || v.Questions[0].QuestionOwner != lead || v.Progress.PendingAnswers != 1 {
		t.Fatal(v.Questions, v.Progress, err)
	}
	bad := req
	bad.QuestionOwner = &run.Assignment.Worker
	if _, err = m.coordinateCollaboration(t.Context(), bad, "question_read"); err == nil {
		t.Fatal("wrong owner accepted")
	}
	bad = req
	bad.Caller = agentCallerIdentity(run.Assignment.Worker)
	bad.ServiceInfo = svc.info
	bad.ObjectRef, bad.UnitRef, bad.QuestionOwner = "", "", nil
	if _, err = m.coordinateCollaboration(t.Context(), bad, "question_read"); !errors.Is(err, ErrIdentity) {
		t.Fatal("worker read lead matter", err)
	}
	paused := dispatchControl(t, m, start, "pause", "pause-lead-question", 0)
	_ = paused
	answer, err := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: room.RoomIdentity, Caller: humanCaller, ClientMessageID: "lead-question-answer", Text: "The operator will repair the exact binding.", ReplyTo: receipt.Seq})
	if err != nil {
		t.Fatal(err)
	}
	req.SourceSeq = answer.Seq
	value, err := m.coordinateCollaboration(t.Context(), req, "reply")
	if err != nil {
		t.Fatal(err)
	}
	question := value.(followupQuestion)
	if len(question.Answers) != 1 || question.Answers[0].Message.Author != humanCaller.Author || question.Answers[0].Message.ReplyTo != receipt.Seq {
		t.Fatal(question)
	}
	before, _ := svc.store.LoadRoom()
	if err = svc.syncAllCollaborationAnswers(t.Context()); err != nil {
		t.Fatal(err)
	}
	after, _ := svc.store.LoadRoom()
	if after.LatestSeq != before.LatestSeq {
		t.Fatal("answer repeated")
	}
	found := false
	for _, msg := range after.Messages {
		if msg.Seq == receipt.Seq && (msg.Author.ID != lead.AgentID || msg.AuthorMembershipID != lead.MembershipID) {
			t.Fatal("lost lead author", msg)
		}
		if msg.Directed != nil && msg.Directed.SourceRef == req.QuestionRef {
			found = true
			if !reflect.DeepEqual(msg.Directed.Targets, []string{lead.MembershipID}) {
				t.Fatal("lead answer woke worker", msg)
			}
		}
	}
	if !found {
		t.Fatal("answer not delivered")
	}
	v, err = m.collaborationProjection(viewReq)
	if err != nil || v.Progress.PendingAnswers != 0 {
		t.Fatal(v.Progress, err)
	}
	late, err := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: room.RoomIdentity, Caller: humanCaller, ClientMessageID: "late-lead-answer", Text: "This still belongs to the original lead question.", ReplyTo: receipt.Seq})
	if err != nil {
		t.Fatal(err)
	}
	if err = m.close(); err != nil {
		t.Fatal(err)
	}
	restored := testManagerWithCatalog(t, m.store.dir, nil, m.platformCatalog)
	restored.factory, restored.config, restored.platformHTTP = m.factory, m.config, m.platformHTTP
	restored.config.access, _, _ = accessFixture(t)
	svc = openRoomOK(t, restored, room, "lead-question-restart")
	svc.store.mu.Lock()
	recovered, recoverErr := svc.store.loadUnitLocked(lead, req.ObjectRef, req.UnitRef)
	svc.store.mu.Unlock()
	if recoverErr != nil || len(recovered.Questions[0].Answers) != 2 {
		t.Fatal("startup did not recover saved lead answer", recovered, recoverErr)
	}
	m = restored
	stop := start
	stop.ServiceEpoch = restored.epoch
	stop.OperationID, stop.Action, stop.ExpectedRevision = "retire-lead-question-worker", "stop_task", paused.Revision
	if _, err = m.controlCollaboration(stop); err != nil {
		t.Fatal("retire worker", err)
	}
	late, err = svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: room.RoomIdentity, Caller: humanCaller, ClientMessageID: "after-retirement-lead-answer", Text: "This answer belongs to the lead after worker retirement.", ReplyTo: receipt.Seq})
	if err != nil {
		t.Fatal(err)
	}
	req.ServiceEpoch = restored.epoch
	req.SourceSeq = late.Seq
	value, err = m.coordinateCollaboration(t.Context(), req, "reply")
	if err != nil || len(value.(followupQuestion).Answers) != 3 {
		t.Fatal("late lead answer lost", value, err)
	}
	// Saved question and real answer remain data, never a tool authorization.
	raw, _ := json.Marshal(v.Questions)
	if !bytes.Contains(raw, []byte(`"question_owner"`)) {
		t.Fatal(string(raw))
	}
	m.mu.Lock()
	reason := m.collaborationLeadToolReasonLocked(*v.Scope)
	m.mu.Unlock()
	if reason != "lead_tool_missing" {
		t.Fatal(reason)
	}
}

func TestCollaborationLeadLaunchBlockedStatusAndSameIDRecovery(t *testing.T) {
	parallelFixtureTest(t)
	m, in, dir, env := collaborationSourceCLIFixture(t)
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	room := createCollaborationRoom(t, m, in)
	c, _ := readManagedRoom(t, m, room)
	d := c.Collaboration.Definition
	binding := tool.Binding{AgentID: d.Lead.AgentID, MembershipID: d.Lead.MembershipID, Tool: "scion", PlatformID: d.PlatformID}
	m.mu.Lock()
	f, _, err := m.changeToolBindingLocked(t.Context(), toolBindingChange{ServiceEpoch: m.epoch, RoomIdentity: room.RoomIdentity, Caller: humanCaller, ExpectedBindingRevision: new(uint64), Binding: binding, Enabled: false})
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	in.Source = RoomIdentity{}
	body, _ := json.Marshal(in.collaborationSelection)
	var out bytes.Buffer
	if err = runCollaborationCLI(t.Context(), []string{"launch", "--id", in.CreateID}, bytes.NewReader(body), &out, os.Stderr, env); err == nil {
		t.Fatal("launch ignored disabled lead")
	}
	v := launchStatusCLI(t, env, "--id", in.CreateID)
	if v.Status != "lead_preparation_blocked" || v.Lead == nil || v.Lead.Blocker != "lead_tool_disabled" || v.Lead.Member != d.Lead || v.Room.RoomIdentity != room.RoomIdentity || v.Effects.Dispatch != "not_started" {
		t.Fatal(v)
	}
	roots := []string{m.roomDir(room.RoomID), m.platformsPathForTest(), filepath.Join(m.store.dir, "rooms.json"), dir}
	before := launchStatusFiles(t, roots...)
	for range 2 {
		got := launchStatusCLI(t, env, "--id", in.CreateID)
		if got.Lead.Blocker != "lead_tool_disabled" {
			t.Fatal(got)
		}
	}
	if !reflect.DeepEqual(before, launchStatusFiles(t, roots...)) {
		t.Fatal("launch-status changed saved or native state")
	}
	m.mu.Lock()
	j, err := m.loadCollaborationJournal(room.RoomIdentity)
	m.mu.Unlock()
	if err != nil || len(j.Assignments) != 0 {
		t.Fatal("blocked launch allocated worker", j, err)
	}
	// Repair through the existing member binding owner, then resume the original intent.
	revision := f.TargetRevisions[toolBindingKey(binding)]
	m.mu.Lock()
	_, _, err = m.changeToolBindingLocked(t.Context(), toolBindingChange{ServiceEpoch: m.epoch, RoomIdentity: room.RoomIdentity, Caller: humanCaller, ExpectedBindingRevision: &revision, Binding: binding, Enabled: true, PlatformVersion: d.PlatformVersion})
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err = runCollaborationCLI(t.Context(), []string{"launch", "--id", in.CreateID}, bytes.NewReader(body), &out, os.Stderr, env); err != nil {
		t.Fatal(err)
	}
	v = launchStatusCLI(t, env, "--id", in.CreateID)
	if v.Status != "dispatch_enabled" || !v.Lead.Prepared || v.Lead.Status != "ready" || v.Room.RoomIdentity != room.RoomIdentity {
		t.Fatal(v)
	}
	// A successful launch replay reports later withdrawal without restoring it.
	m.mu.Lock()
	f, _ = m.readToolBindingsLocked(room.RoomIdentity)
	revision = f.TargetRevisions[toolBindingKey(binding)]
	_, _, err = m.changeToolBindingLocked(t.Context(), toolBindingChange{ServiceEpoch: m.epoch, RoomIdentity: room.RoomIdentity, Caller: humanCaller, ExpectedBindingRevision: &revision, Binding: binding, Enabled: false})
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	before = launchStatusFiles(t, m.toolBindingsPath(room.RoomIdentity))
	out.Reset()
	if err = runCollaborationCLI(t.Context(), []string{"launch", "--id", in.CreateID}, bytes.NewReader(body), &out, os.Stderr, env); err != nil {
		t.Fatal(err)
	}
	v = launchStatusCLI(t, env, "--id", in.CreateID)
	if v.Lead.Blocker != "lead_tool_disabled" || !v.Lead.Prepared || !reflect.DeepEqual(before, launchStatusFiles(t, m.toolBindingsPath(room.RoomIdentity))) {
		t.Fatal("launch replay restored withdrawal", v)
	}
}

func TestCollaborationLeadExplicitToolRepairWakesLead(t *testing.T) {
	parallelFixtureTest(t)
	woke := make(chan MemberIdentity, 4)
	m, room, start := collaborationWorkerFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		if id == s.collaborationRun.Lead() {
			if err := collaborationConsumeInput(ctx, s, id); err != nil {
				return err
			}
			woke <- id
			return nil
		}
		<-ctx.Done()
		return ctx.Err()
	}, true)
	collaborationExecutionOperation(t, m, "start", start)
	c, _ := readManagedRoom(t, m, room)
	d := c.Collaboration.Definition
	m.mu.Lock()
	b := tool.Binding{AgentID: d.Lead.AgentID, MembershipID: d.Lead.MembershipID, Tool: "scion", PlatformID: d.PlatformID}
	f, _, err := m.changeToolBindingLocked(t.Context(), toolBindingChange{ServiceEpoch: m.epoch, RoomIdentity: room.RoomIdentity, Caller: humanCaller, ExpectedBindingRevision: new(uint64), Binding: b, Enabled: true, PlatformVersion: d.PlatformVersion})
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	select {
	case id := <-woke:
		if id != d.Lead {
			t.Fatal(id)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("explicit tool repair did not wake lead without another human message")
	}
	// An identical enable has no second configuration event or new input.
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	m.mu.Unlock()
	before, _ := svc.store.LoadRoom()
	revision := f.TargetRevisions[toolBindingKey(b)]
	m.mu.Lock()
	_, _, err = m.changeToolBindingLocked(t.Context(), toolBindingChange{ServiceEpoch: m.epoch, RoomIdentity: room.RoomIdentity, Caller: humanCaller, ExpectedBindingRevision: &revision, Binding: b, Enabled: true, PlatformVersion: d.PlatformVersion})
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	after, _ := svc.store.LoadRoom()
	if after.LatestSeq != before.LatestSeq {
		t.Fatal("identical enable repeated the event")
	}
}
