package room

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// Real manager, original Execution owner, public core constructor and disk.
// Only platform facts and the author/Lead records are synthetic.
func collaborationOperationActionFixture(t *testing.T, final bool, publish ...bool) (*roomManager, roomSummary, collaborationUIRequest, *collaboration.Runner) {
	t.Helper()
	m, room, q, _ := collaborationOperationsFixture(t)
	m.mu.Lock()
	base, _ := m.readCollaborationLocked(room.RoomIdentity)
	e, _ := m.loadCollaborationExecution(room.RoomIdentity, q.AssignmentID)
	d := *base.Scope
	// Fixtures before M1a used Version 1. New executions use the actual v2
	// action basis, which is checked by the public Runner constructor.
	e.Version = 2
	e.ControlRevision = 1
	a := &e.Acceptances[len(e.Acceptances)-1]
	a.Decision = "accepted"
	a.DeliveryDigest = collaboration.DeliveryDigest(e.Assignment.Task, e.Delivery)
	a.Epoch = e.AcceptanceEpoch
	a.Verifier = &d.Lead
	for i := range a.Checks {
		a.Checks[i].Result = "passed"
	}
	basis := collaboration.CodeActionBasis{Kind: "reviewed", Actor: "verifier", DeliveryID: e.DeliveryID, DeliveryDigest: a.DeliveryDigest, AcceptanceID: a.ID, Epoch: e.AcceptanceEpoch}
	f := e.FinishReceipts["handoff-original"]
	f.By = "original-lead"
	f.AcceptanceID = a.ID
	f.Basis = basis
	e.FinishReceipts["handoff-original"] = f
	e.CodeTransitions[0].Basis = basis
	if final {
		e.CodeReviewObservation.MergeAllowed = true
		e.CodeReviewObservation.Gates = nil
		e.CodeReviewObservation.BlockReason = ""
	}
	// Keep unrelated tasks from being dispatched by the fixture's loop.
	control, _ := m.loadCollaborationControl(room.RoomIdentity)
	control.DispatchEnabled = false
	_ = m.saveCollaborationControl(control)
	m.mu.Unlock()
	var err error
	// The collaboration Room accepts durable notices and human confirmations.
	source := mustSourceService(t, m, room.RoomIdentity)
	if err = source.close(t.Context()); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.config.unifiedInputs = true
	m.mu.Unlock()
	eventLiveService(t, &eventHarness{m: m, room: room})
	r := installOperationActionRunner(t, m, room.RoomIdentity, d, e)
	if len(publish) > 0 && !publish[0] {
		return m, room, q, r
	}
	if err = m.syncCollaborationOperations(t.Context(), room.RoomIdentity); err != nil {
		t.Fatal("sync notices", err)
	}
	return m, room, q, r
}
func installOperationActionRunner(t *testing.T, m *roomManager, id RoomIdentity, d collaboration.Definition, e collaboration.Execution, reviews ...codeapi.Reviews) *collaboration.Runner {
	t.Helper()
	facts := &dispatchTestSource{root: d.Root}
	for _, ref := range d.Tasks {
		kind := "code"
		if ref == d.Root {
			kind = "epic"
		}
		facts.tasks = append(facts.tasks, taskapi.Task{Ref: ref, Kind: kind, State: taskapi.Open})
	}
	b := &codeInputBackend{task: e.Assignment.Task, review: e.CodeReviewObservation.Snapshot}
	services := &collaboration.CodeServices{Bindings: d.CodePolicy.Bindings, Facts: facts, Authority: b, Repository: b, Reviews: b, Directory: t.TempDir(), BindingID: "notice-fixture", MergeCommit: true, Closure: codeapi.ClosureGates{TargetProtection: true, SafeTaskCompletion: true}, ManagedWrites: true, Merges: &collaboration.MergeCoordinator{}}
	if len(reviews) > 0 {
		services.Reviews = reviews[0]
	}
	host := collaboration.ExecutionHost{SharedFacts: true, Code: services, Save: func(e collaboration.Execution) error { return m.saveCollaborationRunnerExecution(id, e) }, Handoff: func(context.Context, collaboration.Execution) (uint64, error) { return 17, nil }, Start: func(context.Context) error { return nil }, Settle: func(context.Context) error { return nil }}
	r, err := collaboration.NewRunner(d, e, facts, nil, nil, host)
	if err != nil {
		t.Fatal("runner", err, e.ValidateFormat(), d.Validate())
	}
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(id)
	m.mu.Unlock()
	svc.addCollaborationExecution(r)
	t.Cleanup(func() { _ = r.Close(context.Background()) })
	if err = m.saveCollaborationExecution(id, e); err != nil {
		t.Fatal(err)
	}

	return r
}
func operationRequest(t *testing.T, m *roomManager, q collaborationUIRequest, action string) collaborationOperationRequest {
	t.Helper()
	v, err := m.collaborationProjection(q)
	if err != nil || len(v.Operations) == 0 {
		t.Fatal(err, v.Operations)
	}
	op := v.Operations[0]
	return collaborationOperationRequest{ServiceInfo: ServiceInfo{RoomIdentity: op.SourceRoom, ServiceEpoch: m.epoch}, Caller: humanCaller, Collaboration: op.RoomIdentity, AssignmentID: op.AssignmentID, OperationID: op.ID, NoticeKey: op.NoticeKey, NoticeSeq: op.NoticeSeq, ActionID: "action-" + action, Action: action, Basis: op.Basis}
}
func TestCollaborationOperationNoticePublicationRecovery(t *testing.T) {
	parallelFixtureTest(t)
	m, room, _, r := collaborationOperationActionFixture(t, false)
	e := r.Snapshot()
	if len(e.OperationNotices) != 1 || e.OperationNotices[0].Seq == 0 || e.Version != 3 {
		t.Fatal(e)
	}
	n := e.OperationNotices[0]
	state, err := readPublishedRoom(m.roomDir(n.Source.RoomID), n.Source)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, msg := range state.Messages {
		if msg.Event != nil && msg.Event.ID == n.Key {
			found++
			if len(msg.Mentions) != 0 || strings.HasPrefix(msg.Text, "@") {
				t.Fatal(msg)
			}
		}
	}
	if found != 1 {
		t.Fatal("notification count", found)
	}
	// Simulate the cross-file gap: original message is durable, local seq absent.
	saved := e
	saved.OperationNotices[0].Seq = 0
	if err = m.saveCollaborationExecution(room.RoomIdentity, saved); err != nil {
		t.Fatal(err)
	}
	// Restore the original Execution from its saved cross-file gap.
	m.mu.Lock()
	base, _ := m.readCollaborationLocked(room.RoomIdentity)
	m.mu.Unlock()
	if err = r.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	r = installOperationActionRunner(t, m, room.RoomIdentity, *base.Scope, saved)
	// Same immutable Room event can always be retried, independent of live text.
	receipt, err := callRoomWrite[PostReceipt](t.Context(), mustSourceService(t, m, n.Source).room, AppendRoomEvent{RoomIdentity: n.Source, Event: RoomEvent{ID: n.Key, Kind: "collaboration_operation_pending", OperationID: n.Key, ResultVersion: 1, ResultRef: "assignment:" + e.Assignment.ID, Actor: Author{Kind: "system", ID: "collaboration"}}, Summary: n.Text, CreatedAt: n.CreatedAt})
	if err != nil || receipt.Seq != n.Seq {
		t.Fatal(receipt, err)
	}
	if err = m.syncCollaborationOperations(t.Context(), room.RoomIdentity); err != nil {
		t.Fatal(err)
	}
	state, _ = readPublishedRoom(m.roomDir(n.Source.RoomID), n.Source)
	count := 0
	for _, msg := range state.Messages {
		if msg.Event != nil && msg.Event.ID == n.Key {
			count++
		}
	}
	if count != 1 {
		t.Fatal("duplicate notification", count)
	}
	// A later native approval must not strand a committed notice's local seq,
	// or cause the obsolete approval request to be published again.
	saved = r.Snapshot()
	saved.OperationNotices[0].Seq = 0
	saved.CodeReviewObservation.Gates = nil
	saved.CodeReviewObservation.BlockReason = ""
	if err = r.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	r = installOperationActionRunner(t, m, room.RoomIdentity, *base.Scope, saved)
	if err = m.syncCollaborationOperations(t.Context(), room.RoomIdentity); err != nil {
		t.Fatal(err)
	}
	if r.Snapshot().OperationNotices[0].Seq != n.Seq {
		t.Fatal("resolved notice lost its original committed receipt")
	}
}
func mustSourceService(t *testing.T, m *roomManager, id RoomIdentity) *service {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	s, _ := m.runtimeServiceLocked(id)
	if s == nil {
		t.Fatal("missing source service")
	}
	return s
}

func TestCollaborationOperationFinalAuthorizationAndIdempotency(t *testing.T) {
	parallelFixtureTest(t)
	m, room, q, r := collaborationOperationActionFixture(t, true)
	req := operationRequest(t, m, q, "authorize_final")
	for _, mutate := range []func(*collaborationOperationRequest){
		func(q *collaborationOperationRequest) {
			q.Caller = Caller{Author: Author{Kind: "human", ID: "another"}}
		},
		func(q *collaborationOperationRequest) { q.Caller = agentCaller("lead", "member") },
		func(q *collaborationOperationRequest) { q.RoomInstance = "foreign-source" },
		func(q *collaborationOperationRequest) { q.Collaboration.RoomInstance = "foreign-collaboration" },
		func(q *collaborationOperationRequest) { q.NoticeSeq++ },
		func(q *collaborationOperationRequest) { q.Basis.DeliveryDigest = "new-digest" },
		func(q *collaborationOperationRequest) { q.Basis.Progress.ExecutionRevision++ },
	} {
		bad := req
		mutate(&bad)
		if w := managerHTTP(m, "/v1/collaboration/operation", bad); w.Code == 200 {
			t.Fatal("invalid request accepted", bad, w.Body.String())
		}
	}
	for i := 0; i < 2; i++ {
		if w := managerHTTP(m, "/v1/collaboration/operation", req); w.Code != 200 {
			t.Fatal("authorize", w.Code, w.Body.String())
		}
	}
	e := r.Snapshot()
	if e.FinalAuthorization == nil || e.FinalAuthorization.ID != req.ActionID || e.FinalAuthorization.By != humanCaller.ID || len(e.NoticeActions) != 1 || !e.NoticeActions[0].Done {
		t.Fatal(e)
	}
	if len(e.CodeMerges) != 0 || e.BusinessCompleted() {
		t.Fatal("authorization performed merge or completion")
	}
	if err := m.syncCollaborationOperations(t.Context(), room.RoomIdentity); err != nil {
		t.Fatal(err)
	}
	state, _ := readPublishedRoom(m.roomDir(room.RoomID), room.RoomIdentity)
	events := 0
	var group uint64
	for _, msg := range state.Messages {
		if msg.Event != nil && msg.Event.Kind == "collaboration_attention_required" && msg.Event.SourceSeq == req.NoticeSeq {
			group = msg.Seq
		}
		if msg.Event != nil && msg.Event.ID == req.ActionID+"-authorized" {
			events++
		}
	}
	if events != 1 {
		t.Fatal("Lead wake count", events)
	}
	svc := mustSourceService(t, m, room.RoomIdentity)
	lead := agentCallerIdentity(*e.Acceptances[len(e.Acceptances)-1].Verifier)
	for _, seq := range []uint64{req.NoticeSeq, group} {
		post := PostMessage{RoomIdentity: room.RoomIdentity, Caller: lead, ClientMessageID: fmt.Sprintf("late-%d", seq), ReplyTo: seq, Text: "@" + humanCaller.ID + " 请确认是否授权合入。"}
		if _, err := callRoomWrite[PostReceipt](t.Context(), svc.room, post); err == nil || !strings.Contains(err.Error(), "already confirmed") {
			t.Fatal("late authorization reminder", seq, err)
		}
	}
	v, err := m.collaborationProjection(q)
	if err != nil || v.Operations[0].Status != "resolved" || v.Operations[0].NeedsHuman || v.Operations[0].Unavailable != "" {
		t.Fatal(v.Operations, err)
	}
	// Frozen target authorization survives a later candidate; no second grant.
	retry := req
	retry.ActionID = "different-action"
	if w := managerHTTP(m, "/v1/collaboration/operation", retry); w.Code == 200 {
		t.Fatal("repeated authorization", w.Body.String())
	}
	saved, err := m.loadCollaborationExecution(room.RoomIdentity, req.AssignmentID)
	if err != nil || saved.FinalAuthorization.ID != req.ActionID || saved.ValidateFormat() != nil {
		t.Fatal(saved, err)
	}
}

func TestCollaborationOperationDeferAndSavedIntentRecovery(t *testing.T) {
	parallelFixtureTest(t)
	m, room, q, r := collaborationOperationActionFixture(t, true)
	req := operationRequest(t, m, q, "defer")
	if w := managerHTTP(m, "/v1/collaboration/operation", req); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	e := r.Snapshot()
	if !e.OperationNotices[0].Deferred || e.FinalAuthorization != nil {
		t.Fatal(e)
	}
	v, _ := m.collaborationProjection(q)
	if !v.Operations[0].NeedsHuman || !v.Operations[0].Deferred {
		t.Fatal(v.Operations)
	}
	// Source publication is durable before authorization. Resume the saved action
	// without inventing a new ID/body, as the dispatch loop does after restart.
	req = operationRequest(t, m, q, "authorize_final")
	b, _ := json.Marshal(req.Basis)
	a := collaboration.NoticeAction{CreatedAt: time.Now().UTC(), ID: req.ActionID, NoticeKey: req.NoticeKey, Action: req.Action, Text: "我授权本次协作的最终集成任务 #2 合入 main。", Basis: string(b), Revision: req.Basis.Progress.ExecutionRevision, ControlRevision: e.ControlRevision}
	if err := r.SaveNoticeAction(a); err != nil {
		t.Fatal(err)
	}
	if err := m.resumeCollaborationNoticeAction(t.Context(), room.RoomIdentity, r, a); err != nil {
		t.Fatal(err)
	}
	if err := m.resumeCollaborationNoticeAction(t.Context(), room.RoomIdentity, r, a); err != nil {
		t.Fatal("lost response replay", err)
	}
	if r.Snapshot().FinalAuthorization == nil {
		t.Fatal("saved intent not resumed")
	}
}

func TestCollaborationOperationActionBrowser(t *testing.T) {
	if os.Getenv("TEAMX_COLLABORATION_ACTION_BROWSER") != "1" {
		t.Skip("opt-in browser with original authorization owner")
	}
	t.Setenv("USER", humanCaller.ID)
	for _, width := range []int{1440, 390} {
		t.Run(fmt.Sprint(width), func(t *testing.T) {
			for _, presentation := range []string{"pending", "lead", "fallback", "approval"} {
				t.Run(presentation, func(t *testing.T) {
					m, room, q, r := collaborationOperationActionFixture(t, presentation != "approval")
					req := operationRequest(t, m, q, "authorize_final")
					hostSeq := req.NoticeSeq
					svc := mustSourceService(t, m, room.RoomIdentity)
					m.mu.Lock()
					base, _ := m.readCollaborationLocked(room.RoomIdentity)
					m.mu.Unlock()
					if presentation == "lead" || presentation == "approval" {
						d := *base.Scope
						text := "@" + humanCaller.ID + " 最终变更已核验，请确认是否合入 main。"
						if presentation == "approval" {
							text = "@" + humanCaller.ID + " 任务 #2 等待平台批准，请协调有权限的账号处理。"
						}
						receipt, err := callRoomWrite[PostReceipt](t.Context(), svc.room, PostMessage{RoomIdentity: room.RoomIdentity, Caller: agentCaller(d.Lead.AgentID, d.Lead.MembershipID), ClientMessageID: "lead-final-request", ReplyTo: req.NoticeSeq, Text: text})
						if err != nil {
							t.Fatal(err)
						}
						hostSeq = receipt.Seq
					}
					if presentation == "fallback" {
						n := r.Snapshot().OperationNotices[0]
						if err := notifyCollaborationAttention(t.Context(), svc, *base.Scope, []collaboration.OperationNotice{n}, n.CreatedAt.Add(3*time.Minute)); err != nil {
							t.Fatal(err)
						}
						state, err := svc.store.LoadRoom()
						if err != nil {
							t.Fatal(err)
						}
						for _, msg := range state.Messages {
							if msg.Event != nil && msg.Event.Kind == "collaboration_attention_fallback" {
								hostSeq = msg.Seq
							}
						}
					}
					server := browserTestServer(t, m)
					input, _ := json.Marshal(map[string]any{"notice_seq": req.NoticeSeq, "host_seq": hostSeq, "presentation": presentation, "room_instance": room.RoomInstance, "width": width})
					ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
					defer cancel()
					cmd := exec.CommandContext(ctx, "node", "testdata/collaboration_operation_actions_browser.cjs", server.URL, string(input))
					if out, err := cmd.CombinedOutput(); err != nil {
						t.Fatalf("browser: %v\n%s", err, out)
					} else {
						t.Log(string(out))
					}
				})
			}
		})
	}
}

func TestCollaborationOperationSourceIntentAndGrantWakeRecovery(t *testing.T) {
	parallelFixtureTest(t)
	m, room, q, r := collaborationOperationActionFixture(t, true)
	req := operationRequest(t, m, q, "authorize_final")
	b, _ := json.Marshal(req.Basis)
	a := collaboration.NoticeAction{CreatedAt: time.Now().UTC(), ID: req.ActionID, NoticeKey: req.NoticeKey, Action: req.Action, Text: "我授权本次协作的最终集成任务 #2 合入 main。", Basis: string(b), Revision: req.Basis.Progress.ExecutionRevision, ControlRevision: r.Snapshot().ControlRevision}
	if err := r.SaveNoticeAction(a); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	control, _ := m.loadCollaborationControl(room.RoomIdentity)
	control.Paused = true
	control.Revision++
	err := m.saveCollaborationControl(control)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	// The source action is durable, but the original save fence refuses a grant
	// after pause. A later explicit continue permits this same saved intent.
	if err = m.resumeCollaborationNoticeAction(t.Context(), room.RoomIdentity, r, a); err == nil {
		t.Fatal("grant crossed pause")
	}
	e := r.Snapshot()
	if e.FinalAuthorization != nil || len(e.NoticeActions) != 1 || e.NoticeActions[0].SourceSeq == 0 {
		t.Fatal(e)
	}
	sourceSeq := e.NoticeActions[0].SourceSeq
	m.mu.Lock()
	base, _ := m.readCollaborationLocked(room.RoomIdentity)
	m.mu.Unlock()
	if err = r.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	r = installOperationActionRunner(t, m, room.RoomIdentity, *base.Scope, e)
	m.mu.Lock()
	control.Paused = false
	control.Revision++
	err = m.saveCollaborationControl(control)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err = m.syncCollaborationOperations(t.Context(), room.RoomIdentity); err != nil {
		t.Fatal(err)
	}
	e = r.Snapshot()
	if e.FinalAuthorization == nil || e.FinalAuthorization.SourceSeq != sourceSeq || !e.NoticeActions[0].Done {
		t.Fatal(e)
	}
	// Drop only the local action completion marker, preserving the actual grant.
	// Original event receipts prevent another source action or Lead wake.
	e.NoticeActions[0].Done = false
	if err = r.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	r = installOperationActionRunner(t, m, room.RoomIdentity, *base.Scope, e)
	if err = m.syncCollaborationOperations(t.Context(), room.RoomIdentity); err != nil {
		t.Fatal(err)
	}
	source, _ := readPublishedRoom(m.roomDir(req.RoomID), req.RoomIdentity)
	count := 0
	for _, msg := range source.Messages {
		if msg.Event != nil && msg.Event.ID == req.ActionID {
			count++
		}
	}
	if count != 1 {
		t.Fatal("source action repeated", count)
	}
	target, _ := readPublishedRoom(m.roomDir(room.RoomID), room.RoomIdentity)
	count = 0
	for _, msg := range target.Messages {
		if msg.Event != nil && msg.Event.ID == req.ActionID+"-authorized" {
			count++
		}
	}
	if count != 1 {
		t.Fatal("Lead wake repeated", count)
	}
}

type noticeApprovalReview struct {
	codeapi.Reviews
	snapshot codeapi.ReviewSnapshot
	approved atomic.Bool
	reads    atomic.Int32
}

func (v *noticeApprovalReview) Read(context.Context, codeapi.ReviewRef) (codeapi.ReviewObservation, error) {
	v.reads.Add(1)
	s := v.snapshot
	s.ObservedAt = time.Now().UTC()
	o := codeapi.ReviewObservation{Snapshot: s, MergeAllowed: v.approved.Load()}
	if !o.MergeAllowed {
		o.BlockReason = codeapi.NativeApprovalRequired
		o.Gates = []codeapi.ReviewGate{{Code: codeapi.NativeApprovalRequired, State: "waiting"}}
	}
	return o, nil
}

func TestCollaborationOperationApprovalRefreshWakesStrictLead(t *testing.T) {
	parallelFixtureTest(t)
	m, room, q, r := collaborationOperationActionFixture(t, false)
	e := r.Snapshot()
	notice := e.OperationNotices[0]
	// The Lead has handed off but has not yet saved its post-handoff conclusion.
	e.Acceptances[len(e.Acceptances)-1].Decision = "ready_for_review"
	m.mu.Lock()
	base, _ := m.readCollaborationLocked(room.RoomIdentity)
	m.mu.Unlock()
	if err := r.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	reviews := &noticeApprovalReview{snapshot: e.CodeReviewObservation.Snapshot}
	r = installOperationActionRunner(t, m, room.RoomIdentity, *base.Scope, e, reviews)
	// Querying the card never polls the platform, including after approval.
	reviews.approved.Store(true)
	if _, err := m.collaborationProjection(q); err != nil || reviews.reads.Load() != 0 {
		t.Fatal("projection acquired platform I/O", err)
	}
	m.mu.Lock()
	c, _ := m.loadCollaborationControl(room.RoomIdentity)
	c.Paused = true
	err := m.saveCollaborationControl(c)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if err = m.advanceCollaborationCode(t.Context(), room.RoomIdentity, nil); err != nil || reviews.reads.Load() != 0 {
		t.Fatal("paused dispatcher inspected platform", err)
	}
	m.mu.Lock()
	c.Paused = false
	err = m.saveCollaborationControl(c)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = m.advanceCollaborationCode(t.Context(), room.RoomIdentity, nil); err != nil {
			t.Fatal(err)
		}
		if err = m.syncCollaborationOperations(t.Context(), room.RoomIdentity); err != nil {
			t.Fatal(err)
		}
	}
	v, err := m.collaborationProjection(q)
	if err != nil || len(v.Operations) != 1 || v.Operations[0].Status != "resolved" || v.Operations[0].Progress.Next.Owner != "lead" {
		t.Fatal("approval did not resolve from fresh original facts", err, v.Operations)
	}
	saved := r.Snapshot()
	if len(saved.CodeMerges) != 0 || saved.Acceptances[len(saved.Acceptances)-1].Decision != "ready_for_review" || !saved.CodeReviewObservation.MergeAllowed {
		t.Fatal("refresh changed the technical conclusion or merged", saved)
	}
	state, err := readPublishedRoom(m.roomDir(room.RoomID), room.RoomIdentity)
	if err != nil {
		t.Fatal(err)
	}
	wakes := 0
	for _, msg := range state.Messages {
		if msg.Event != nil && msg.Event.ID == notice.Key+"-resolved" {
			wakes++
			if len(msg.Event.Targets) != 1 || msg.Event.Targets[0] != base.Scope.Lead.MembershipID {
				t.Fatal("woke wrong owner", msg.Event)
			}
		}
	}
	if wakes != 1 {
		t.Fatal("approval wake must be durable and deduplicated", wakes)
	}
}

func TestCollaborationOperationFinalGuidanceFollowsTechnicalConclusion(t *testing.T) {
	parallelFixtureTest(t)
	m, room, _, r := collaborationOperationActionFixture(t, true)
	m.mu.Lock()
	base, _ := m.readCollaborationLocked(room.RoomIdentity)
	c, _ := m.loadCollaborationControl(room.RoomIdentity)
	m.mu.Unlock()
	e := r.Snapshot()
	d := *base.Scope
	policy := *d.CodePolicy
	policy.SubtaskMergeMode = collaboration.SubtaskMergeAuto
	d.CodePolicy = &policy
	pending := e
	pending.Delivery, pending.Acceptances, pending.CodeReviews, pending.CodeTransitions = nil, nil, nil, nil
	pending.Phase = "running"
	beforeDelivery := localCollaborationExecutionGuidance(pending, pending.View(), c, d)
	if beforeDelivery == nil || beforeDelivery.Owner != "worker" || !strings.Contains(beforeDelivery.Hint, "formal final delivery") {
		t.Fatal("automatic final preparation must wait for the worker rather than test the Epic baseline", beforeDelivery)
	}
	pending.Phase = "needs_attention"
	if g := localCollaborationExecutionGuidance(pending, pending.View(), c, d); g != nil && g.Owner == "worker" {
		t.Fatal("a recorded final-worker failure must not look like normal delivery waiting", g)
	}
	e.Acceptances[len(e.Acceptances)-1].Decision = "ready_for_review"
	transitions := e.CodeTransitions
	e.CodeTransitions = nil
	e.Phase, e.LocalSettled = "delivery_ready", false
	g := localCollaborationExecutionGuidance(e, e.View(), c, *base.Scope)
	if g == nil || g.Owner != "lead" || !strings.Contains(g.Hint, "action=submit") || !strings.Contains(g.Hint, "does not require final-target authorization") {
		t.Fatal("must hand off before waiting for authorization", g)
	}
	e.CodeTransitions = transitions
	e.Phase, e.LocalSettled = "awaiting_review", true
	g = localCollaborationExecutionGuidance(e, e.View(), c, *base.Scope)
	if g == nil || g.Owner != "lead" || !strings.Contains(g.Hint, "save an accepted author conclusion") {
		t.Fatal("must save conclusion before waiting for card", g)
	}
	e.Acceptances[len(e.Acceptances)-1].Decision = "accepted"
	g = localCollaborationExecutionGuidance(e, e.View(), c, *base.Scope)
	if g == nil || g.Owner != "operator" || !strings.Contains(g.Hint, "authorization card") {
		t.Fatal("accepted author conclusion must lead to final authorization", g)
	}
}

type noticeUnknownReview struct {
	codeapi.Reviews
	reads, writes atomic.Int32
	id            string
}

func (v *noticeUnknownReview) InspectMerge(_ context.Context, q codeapi.MergeRequest) (codeapi.MergeResult, error) {
	v.reads.Add(1)
	v.id = q.RequestID
	return codeapi.MergeResult{}, codeapi.ErrOutcomeUnknown
}
func (v *noticeUnknownReview) Merge(context.Context, codeapi.MergeRequest) (codeapi.MergeResult, error) {
	v.writes.Add(1)
	return codeapi.MergeResult{}, codeapi.ErrNotApplied
}
func unknownMergeFixture(t *testing.T, backend codeapi.Reviews, paused bool) (*roomManager, roomSummary, collaborationUIRequest, *collaboration.Runner, collaboration.Definition) {
	t.Helper()
	m, room, q, r := collaborationOperationActionFixture(t, true)
	e := r.Snapshot()
	m.mu.Lock()
	base, _ := m.readCollaborationLocked(room.RoomIdentity)
	m.mu.Unlock()
	f := e.FinishReceipts["handoff-original"]
	e.CodeMerges = []collaboration.CodeMerge{{Assignment: e.Assignment, Bindings: base.Scope.CodePolicy.Bindings, BindingID: "notice-fixture", By: f.By, Revision: e.Revision, Input: collaboration.MergeInput{DeliveryID: e.DeliveryID, AcceptanceID: f.AcceptanceID}, Basis: f.Basis, Request: codeapi.MergeRequest{RequestID: "original-unknown-merge", Expected: *e.Delivery.ReviewSnapshot, Strategy: codeapi.MergeCommit}, State: codeapi.MergeUnknown}}
	e.CodeMerges[0].Request.Expected.Target.Branch = base.Scope.CodePolicy.Target
	if err := r.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	e.Paused = paused
	r = installOperationActionRunner(t, m, room.RoomIdentity, *base.Scope, e, backend)
	return m, room, q, r, *base.Scope
}

type slowMergeObserver struct {
	noticeUnknownReview
	windows []time.Duration
}

func (v *slowMergeObserver) InspectMerge(ctx context.Context, q codeapi.MergeRequest) (codeapi.MergeResult, error) {
	deadline, _ := ctx.Deadline()
	v.windows = append(v.windows, time.Until(deadline))
	result, err := v.noticeUnknownReview.InspectMerge(ctx, q)
	if len(v.windows) == 1 {
		<-ctx.Done()
		return result, ctx.Err()
	}
	return result, err
}

func TestCollaborationAutomaticMergeObservationWhilePaused(t *testing.T) {
	parallelFixtureTest(t)
	backend := &slowMergeObserver{}
	_, _, _, r, _ := unknownMergeFixture(t, backend, true)
	d := &collaborationDispatcher{}
	for range 2 {
		d.observeCollaborationMerges(t.Context(), []*collaboration.Runner{r})
		if !r.Snapshot().Paused || backend.id != "original-unknown-merge" || backend.writes.Load() != 0 {
			t.Fatal("observation changed pause or replayed a merge", backend.id, backend.writes.Load())
		}
	}
	if w := backend.windows; len(w) != 2 || w[0] <= 0 || w[0] > 2*time.Second || w[1] <= 2*time.Second || w[1] > 5*time.Second {
		t.Fatal("unexpected observation windows", w)
	}
}

func TestCollaborationOperationReconcileUsesOriginalReadOnlyRequest(t *testing.T) {
	parallelFixtureTest(t)
	backend := &noticeUnknownReview{}
	m, room, q, r, scope := unknownMergeFixture(t, backend, false)
	if err := m.syncCollaborationOperations(t.Context(), room.RoomIdentity); err != nil {
		t.Fatal(err)
	}
	v, err := m.collaborationProjection(q)
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range v.Operations {
		if op.Kind == "operator_reconcile" && (op.NoticeSeq != 0 || op.NeedsHuman) {
			t.Fatal("recoverable merge immediately interrupted the human", op)
		}
	}
	// Advance only the notification clock: the exact native request is still
	// unknown after the bounded service observation and needs operator repair.
	if err := m.syncCollaborationExecutionOperations(t.Context(), room.RoomIdentity, mustSourceService(t, m, room.RoomIdentity), scope, v.Operations, r, time.Now().Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	req := operationRequest(t, m, q, "reconcile")
	if req.Basis.OriginalOperationID != "original-unknown-merge" {
		t.Fatal(req)
	}
	for range 2 {
		w := managerHTTP(m, "/v1/collaboration/operation", req)
		if w.Code == 200 {
			t.Fatal("unknown result reported success", w.Body.String())
		}
		t.Log(w.Code, w.Body.String())
	}
	if backend.reads.Load() < 2 || backend.writes.Load() != 0 || backend.id != "original-unknown-merge" {
		t.Fatal("original request was replaced or replayed", backend.reads.Load(), backend.writes.Load(), backend.id)
	}
	if e := r.Snapshot(); len(e.NoticeActions) != 1 || e.NoticeActions[0].Done || e.BusinessCompleted() {
		t.Fatal(e)
	}
	v, err = m.collaborationProjection(q)
	if err != nil {
		t.Fatal(err)
	}
	for _, op := range v.Operations {
		if op.Kind == "operator_reconcile" && op.Status == "resolved" {
			t.Fatal("notification marked an unknown write resolved")
		}
	}
}

func TestCollaborationFinalScopeReminder(t *testing.T) {
	parallelFixtureTest(t)
	m, room, _, r := collaborationOperationActionFixture(t, true)
	id := room.RoomIdentity
	m.mu.Lock()
	facts, in, svc, err := m.collaborationProgressInputLocked(id)
	control, ce := m.loadCollaborationControl(id)
	m.mu.Unlock()
	if err != nil || ce != nil {
		t.Fatal(err, ce)
	}
	original := r.Snapshot()
	notice := original.OperationNotices[0]
	now := time.Now().UTC()
	e := r.Snapshot()
	e.Phase, e.Error = "blocked", "task_facts_require_reconciliation"
	e.ScopeFailure = &collaboration.ScopeFailure{Failure: codeapi.Failure{Stage: "scope_read", Reason: "unavailable"}, ObservedAt: now, ResumePhase: "awaiting_review", ControlRevision: e.ControlRevision}
	e.HandoffSeq = 1
	e.CodePreparation = &collaboration.CodePreparation{State: "prepared", Receipt: &codeapi.Preparation{}}
	project := func(e collaboration.Execution, at time.Time, sourceError string) []collaborationOperationView {
		in.Now, in.SourceError = at, sourceError
		in.Executions = []collaboration.Execution{e}
		facts.Executions = []collaboration.ExecutionView{e.View()}
		return m.collaborationOperationViews(facts.collaborationView, collaboration.ProjectProgress(in), control)
	}
	checking := project(e, now, "scope_observation_failed")
	if len(checking) != 1 || checking[0].NoticeSeq != notice.Seq || checking[0].WriteAvailable || checking[0].NeedsHuman || checking[0].Progress.Stage != "checking_authority" {
		t.Fatalf("checking: %+v", checking)
	}
	restored := project(original, now, "")
	if len(restored) != 1 || restored[0].NoticeSeq != notice.Seq || !restored[0].WriteAvailable {
		t.Fatalf("restored: %+v", restored)
	}
	denied := e
	denied.ScopeFailure = &collaboration.ScopeFailure{Failure: codeapi.Failure{Stage: "task_read", Reason: "permission_denied"}, ObservedAt: now}
	views := project(denied, now, "scope_observation_failed")
	guide := localCollaborationExecutionGuidance(denied, denied.View(), control, in.Definition)
	if len(views) != 2 || views[0].Kind != "operator_reconcile" || !views[0].NeedsHuman || views[0].WriteAvailable || guide == nil || guide.Owner != "operator" || guide.Action != "reconcile" || !strings.Contains(guide.Hint, "original account") {
		t.Fatal(guide, views)
	}
	later := now.Add(2 * time.Minute)
	expired := project(e, later, "scope_observation_failed")
	if len(expired) != 2 || expired[0].Kind != "operator_reconcile" || !expired[0].NeedsHuman || expired[0].WriteAvailable {
		t.Fatalf("expired: %+v", expired)
	}
	for range 2 {
		if err := m.syncCollaborationExecutionOperations(t.Context(), id, svc, in.Definition, expired, r, later); err != nil {
			t.Fatal(err)
		}
	}
	notices := r.Snapshot().OperationNotices
	if len(notices) != 2 || !strings.Contains(notices[1].Text, "任务状态未能确认") {
		t.Fatal(notices)
	}
	if err := publishCollaborationAttention(t.Context(), svc, in.Definition, notices[1:], "fallback", later); err != nil {
		t.Fatal(err)
	}
	state, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	msg := state.Messages[len(state.Messages)-1]
	if !strings.Contains(msg.Text, "核对执行权") || strings.Contains(msg.Text, "原操作结果") {
		t.Fatal(msg.Text)
	}
}
