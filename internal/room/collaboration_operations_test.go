package room

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func collaborationOperationsFixture(t *testing.T) (*roomManager, roomSummary, collaborationUIRequest, *dispatchTestSource) {
	t.Helper()
	m, room, q, facts := collaborationReviewDisplayFixture(t)
	m.mu.Lock()
	defer m.mu.Unlock()
	e, err := m.loadCollaborationExecution(room.RoomIdentity, q.AssignmentID)
	if err != nil {
		t.Fatal(err)
	}
	e.Phase, e.LocalSettled = "awaiting_review", true
	e.FinishReceipts = map[string]collaboration.FinishReceipt{"handoff-original": {Action: taskapi.Submit, DeliveryID: e.DeliveryID, Done: true}}
	e.CodeTransitions = []collaboration.CodeTransition{{State: "applied", Request: taskapi.AuthorityTransition{RequestID: "handoff-original", Action: taskapi.EnterReview}}}
	s := *e.Delivery.ReviewSnapshot
	s.ObservedAt = time.Now().UTC()
	e.CodeReviewObservation = &codeapi.ReviewObservation{Snapshot: s, Gates: []codeapi.ReviewGate{{Code: codeapi.NativeApprovalRequired, State: "waiting"}}, BlockReason: codeapi.NativeApprovalRequired}
	if err = m.saveCollaborationExecution(room.RoomIdentity, e); err != nil {
		t.Fatal(err)
	}
	// Original dispatcher cache supplies native facts; no native request is made
	// by either query, and no execution runtime is activated to project a card.
	base, err := m.readCollaborationLocked(room.RoomIdentity)
	if err != nil {
		t.Fatal(err)
	}
	seedOperationScope(m, room.RoomIdentity, *base.Scope)
	return m, room, q, facts
}

func seedOperationScope(m *roomManager, id RoomIdentity, d collaboration.Definition) {
	tasks := []taskapi.Task{}
	for _, ref := range d.Tasks {
		kind := "task"
		if ref == d.Root {
			kind = "epic"
		}
		tasks = append(tasks, taskapi.Task{Ref: ref, Kind: kind, State: taskapi.Open})
	}
	if m.collaborationDispatchers == nil {
		m.collaborationDispatchers = map[RoomIdentity]*collaborationDispatcher{}
	}
	loop := m.collaborationDispatchers[id]
	if loop == nil {
		loop = &collaborationDispatcher{cancel: func() {}, done: make(chan struct{}), wake: make(chan struct{}, 1)}
		close(loop.done)
		m.collaborationDispatchers[id] = loop
	}
	loop.observation = taskapi.Observation{Root: d.Root, ObservedAt: time.Now().UTC(), Tasks: tasks}
}

func TestCollaborationOperationsActualProjectionReadOnly(t *testing.T) {
	parallelFixtureTest(t)
	m, room, q, facts := collaborationOperationsFixture(t)
	paths := []string{m.collaborationExecutionPath(room.RoomIdentity, q.AssignmentID), m.collaborationJournalPath(room.RoomIdentity), m.collaborationControlPath(room.RoomIdentity), filepath.Join(m.roomDir(room.RoomID), "room-config.json")}
	reads := facts.scopeReads.Load()
	before := map[string][]byte{}
	for _, p := range paths {
		before[p], _ = os.ReadFile(p)
	}
	for i := 0; i < 2; i++ {
		w := managerHTTP(m, "/v1/collaboration/view", q)
		var v collaborationUIView
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil {
			t.Fatal(w.Code, w.Body.String())
		}
		if len(v.Operations) != 1 {
			t.Fatalf("operations: %s", w.Body.String())
		}
		op := v.Operations[0]
		if op.Kind != "native_approval" || op.Handler != "platform_account" || op.Status != "pending" || !op.NeedsHuman || op.WriteAvailable || op.HumanID != humanCaller.ID || op.Progress.Next.Action != "await_native_approval" || op.Progress.Code.MergeMode != collaboration.SubtaskMergeLeadReview {
			t.Fatalf("bad projection: %+v", op)
		}
		if op.ReviewRequestID != "review-current" || op.Basis.Review.Token != "current-review-version" || op.Basis.DeliveryID != "delivery-current" || op.Basis.Progress.ExecutionRevision != 1 || len(op.ReviewLinks) != 1 {
			t.Fatal(op)
		}
		if bytes.Contains(w.Body.Bytes(), []byte("claim_ref")) || bytes.Contains(w.Body.Bytes(), []byte("fencing_token")) {
			t.Fatal("private authority leaked")
		}
	}
	if facts.scopeReads.Load() != reads {
		t.Fatal("view queried the task source")
	}
	for _, p := range paths {
		after, _ := os.ReadFile(p)
		if !bytes.Equal(before[p], after) {
			t.Fatal("query wrote", p)
		}
	}
	// An old observation never advertises an actionable approval, and a stopped
	// collaboration does not acquire a new permission through a card.
	m.mu.Lock()
	e, _ := m.loadCollaborationExecution(room.RoomIdentity, q.AssignmentID)
	e.CodeReviewObservation.Snapshot.Token = "expired-candidate"
	_ = m.saveCollaborationExecution(room.RoomIdentity, e)
	m.mu.Unlock()
	v, err := m.collaborationProjection(q)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Operations) != 1 || v.Operations[0].Status != "stale" || v.Operations[0].NeedsHuman {
		t.Fatal(v.Operations)
	}
	m.mu.Lock()
	c, _ := m.loadCollaborationControl(room.RoomIdentity)
	c.Ended = true
	_ = m.saveCollaborationControl(c)
	m.mu.Unlock()
	v, err = m.collaborationProjection(q)
	if err != nil {
		t.Fatal(err)
	}
	if v.Operations[0].Status != "stopped" || v.Operations[0].WriteAvailable {
		t.Fatal(v.Operations)
	}
}

func TestCollaborationOperationsRoomAggregation(t *testing.T) {
	parallelFixtureTest(t)
	m, room, _, r := collaborationOperationActionFixture(t, false)
	m.mu.Lock()
	base, err := m.readCollaborationLocked(room.RoomIdentity)
	if err != nil {
		m.mu.Unlock()
		t.Fatal(err)
	}
	d := *base.Scope
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	info := svc.info
	m.mu.Unlock()
	req := platformConnectInteractionRequest{ServiceInfo: info, Caller: humanCaller}
	w := managerHTTP(m, "/v1/platforms/interactions/list", req)
	var initial struct {
		Operations []collaborationOperationView `json:"collaboration_operations"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &initial) != nil || len(initial.Operations) != 0 {
		t.Fatal("internal Lead input created a human chat card", w.Code, w.Body.String())
	}
	noticeSeq := r.Snapshot().OperationNotices[0].Seq
	reply, err := callRoomWrite[PostReceipt](t.Context(), svc.room, PostMessage{RoomIdentity: room.RoomIdentity, Caller: agentCaller(d.Lead.AgentID, d.Lead.MembershipID), ClientMessageID: "lead-approval-request", ReplyTo: noticeSeq, Text: "请协调有权账号批准任务 #2。"})
	if err != nil {
		t.Fatal(err)
	}

	var first string
	for i := 0; i < 2; i++ {
		w := managerHTTP(m, "/v1/platforms/interactions/list", req)
		var result struct {
			Operations []collaborationOperationView `json:"collaboration_operations"`
		}
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || len(result.Operations) != 1 {
			t.Fatal(w.Code, w.Body.String())
		}
		op := result.Operations[0]
		if op.RoomIdentity != room.RoomIdentity || op.SourceMember == nil || *op.SourceMember != d.Lead || op.SourceRoom != room.RoomIdentity || op.SourceSeq != noticeSeq || op.DisplaySeq != reply.Seq || op.Kind != "native_approval" || op.WriteAvailable {
			t.Fatal(op)
		}
		if i == 0 {
			first = op.ID
		} else if first != op.ID {
			t.Fatal("unstable read identity")
		}
	}
	sourceReq := req
	sourceReq.ServiceInfo = mustSourceService(t, m, d.Source).info
	w = managerHTTP(m, "/v1/platforms/interactions/list", sourceReq)
	var sourceResult struct {
		Operations []collaborationOperationView `json:"collaboration_operations"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &sourceResult) != nil || len(sourceResult.Operations) != 0 {
		t.Fatal("launch conversation received later operations", w.Code, w.Body.String())
	}

	req.Caller = Caller{Author: Author{Kind: "human", ID: "another"}}
	w = managerHTTP(m, "/v1/platforms/interactions/list", req)
	if w.Code == 200 {
		var result struct {
			Operations []collaborationOperationView `json:"collaboration_operations"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &result)
		if len(result.Operations) != 0 {
			t.Fatal("foreign human could see original request", w.Body.String())
		}
	}
	req.Caller = humanCaller
	req.RoomInstance = "removed-source-instance"
	if w := managerHTTP(m, "/v1/platforms/interactions/list", req); w.Code == 200 {
		t.Fatal("old source instance accepted")
	}
}

func TestCollaborationOperationsBrowser(t *testing.T) {
	if os.Getenv("TEAMX_COLLABORATION_OPERATIONS_BROWSER") != "1" {
		t.Skip("opt-in real Room operations projection browser")
	}
	t.Setenv("USER", humanCaller.ID)
	m, room, q, r := collaborationOperationActionFixture(t, false)
	// The original notice is a private Lead input. Only its actual reply
	// carries the human-facing approval link.
	m.mu.Lock()
	base, err := m.readCollaborationLocked(room.RoomIdentity)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	lead := base.Scope.Lead
	notice := r.Snapshot().OperationNotices[0]
	svc := mustSourceService(t, m, room.RoomIdentity)
	reply, err := callRoomWrite[PostReceipt](t.Context(), svc.room, PostMessage{RoomIdentity: room.RoomIdentity, Caller: agentCaller(lead.AgentID, lead.MembershipID), ClientMessageID: "lead-approval-request", ReplyTo: notice.Seq, Text: "请协调有权账号批准任务 #2。"})
	if err != nil {
		t.Fatal(err)
	}
	server := browserTestServer(t, m)
	input, _ := json.Marshal(map[string]any{"room_instance": room.RoomInstance, "assignment_id": q.AssignmentID, "notice_seq": notice.Seq, "host_seq": reply.Seq})
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "testdata/collaboration_operations_browser.cjs", server.URL, string(input))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("browser: %v\n%s", err, out)
	} else {
		t.Log(string(out))
	}
}

func TestCollaborationOperationsFinalAuthorizationAndOriginalReconcile(t *testing.T) {
	parallelFixtureTest(t)
	m, room, q, _ := collaborationOperationsFixture(t)
	m.mu.Lock()
	e, _ := m.loadCollaborationExecution(room.RoomIdentity, q.AssignmentID)
	base, _ := m.readCollaborationLocked(room.RoomIdentity)
	e.CodeReviewObservation.MergeAllowed = true
	e.CodeReviewObservation.Gates = nil
	e.CodeReviewObservation.BlockReason = ""
	a := &e.Acceptances[len(e.Acceptances)-1]
	a.Decision = "accepted"
	a.DeliveryDigest = collaboration.DeliveryDigest(e.Assignment.Task, e.Delivery)
	a.Epoch = e.AcceptanceEpoch
	a.Verifier = &base.Scope.Lead
	for i := range a.Checks {
		a.Checks[i].Result = "passed"
	}
	err := m.saveCollaborationExecution(room.RoomIdentity, e)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	v, err := m.collaborationProjection(q)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Operations) != 1 || v.Operations[0].Kind != "final_authorization" || !v.Operations[0].NeedsHuman || v.Operations[0].Handler != "original_user" || v.Operations[0].AcceptanceID != "acceptance-current" {
		t.Fatalf("final projection: %+v", v.Operations)
	}
	m.mu.Lock()
	e.FinalAuthorization = &collaboration.FinalMergeAuthorization{ID: "original-grant", AssignmentID: e.Assignment.ID, Target: base.Scope.CodePolicy.Target, Source: base.Scope.Source, SourceSeq: base.Scope.SourceSeq + 1, By: humanCaller.ID}
	err = m.saveCollaborationExecution(room.RoomIdentity, e)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	v, err = m.collaborationProjection(q)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Operations) != 1 || v.Operations[0].Status != "resolved" || v.Operations[0].NeedsHuman || v.Progress.Tasks[1].Next.Action == "authorize_final_merge" {
		t.Fatal(v.Operations)
	}
	m.mu.Lock()
	e.FinalAuthorization.AssignmentID = "foreign-assignment"
	err = m.saveCollaborationExecution(room.RoomIdentity, e)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	v, err = m.collaborationProjection(q)
	if err != nil {
		t.Fatal(err)
	}
	if v.Operations[0].Status != "pending" {
		t.Fatal("foreign receipt hid missing authorization", v.Operations)
	}
	m.mu.Lock()
	e.FinalAuthorization.AssignmentID = e.Assignment.ID
	e.CodeReviewObservation.MergeAllowed = false
	e.CodeReviewObservation.BlockReason = codeapi.NativeApprovalRequired
	err = m.saveCollaborationExecution(room.RoomIdentity, e)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	v, err = m.collaborationProjection(q)
	if err != nil || len(v.Operations) != 1 || v.Operations[0].Kind != "native_approval" || !v.Operations[0].NeedsHuman {
		t.Fatal("saved grant hid native approval", err, v.Operations)
	}
	m.mu.Lock()
	e.CodeReviewObservation.MergeAllowed = true
	e.CodeReviewObservation.BlockReason = ""
	e.Phase = "outcome_unknown"
	e.CodeMerges = []collaboration.CodeMerge{{Request: codeapi.MergeRequest{RequestID: "original-merge"}, State: codeapi.MergeUnknown}}
	err = m.saveCollaborationExecution(room.RoomIdentity, e)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	v, err = m.collaborationProjection(q)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Operations) != 1 || v.Operations[0].Kind != "operator_reconcile" || v.Operations[0].Basis.OriginalOperationID != "original-merge" || v.Operations[0].WriteAvailable {
		t.Fatal(v.Operations)
	}
	m.mu.Lock()
	e.Phase = "awaiting_review"
	e.CodeMerges[0].State = codeapi.MergePending
	err = m.saveCollaborationExecution(room.RoomIdentity, e)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	v, err = m.collaborationProjection(q)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Operations) != 0 {
		t.Fatal("normal merge queue became a human item", v.Operations)
	}

}

func TestCollaborationOperationsFrozenAutomaticModeUsesCoreNext(t *testing.T) {
	parallelFixtureTest(t)
	m, room, q, _ := collaborationOperationsFixture(t)
	m.mu.Lock()
	entry, _ := m.workspaceRoom(room.RoomIdentity)
	c, _ := m.readWorkspaceRoomConfig(entry)
	final := c.Collaboration.Definition.Integration
	final.NativeID = "3"
	c.Collaboration.Definition.Integration = final
	c.Collaboration.Definition.Tasks = append(c.Collaboration.Definition.Tasks, final)
	c.Collaboration.Request.Integration = final
	c.Collaboration.Definition.CodePolicy.SubtaskMergeMode = collaboration.SubtaskMergeAuto
	c.Collaboration.Request.CodePolicy.SubtaskMergeMode = collaboration.SubtaskMergeAuto
	c.Collaboration.Request.SubtaskMergeMode = collaboration.SubtaskMergeAuto
	if err := validateCollaborationConfig(entry, c); err != nil {
		m.mu.Unlock()
		t.Fatal(err)
	}
	err := m.store.save(filepath.Join(m.roomDir(room.RoomID), "room-config.json"), c, maxPrivateFileBytes)
	if err != nil {
		m.mu.Unlock()
		t.Fatal(err)
	}
	e, _ := m.loadCollaborationExecution(room.RoomIdentity, q.AssignmentID)
	e.Version = 2
	e.Phase = "delivery_ready"
	e.CodeTransitions = nil
	e.FinishReceipts = nil
	e.Acceptances = nil
	e.LocalSettled = false
	e.Delivery.Unverified = nil
	e.Delivery.AuthorChecks = []taskapi.AuthorCheck{{Commit: e.Delivery.Commit, Description: "synthetic author report", Required: true, Result: "passed", Evidence: []string{"fixture author log"}}}
	e.DeliveryVersions[len(e.DeliveryVersions)-1].Delivery = *e.Delivery
	err = m.saveCollaborationExecution(room.RoomIdentity, e)
	m.collaborationDispatchers[room.RoomIdentity].observation.Tasks = append(m.collaborationDispatchers[room.RoomIdentity].observation.Tasks, taskapi.Task{Ref: final, Kind: "task", State: taskapi.Open})
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	v, err := m.collaborationProjection(q)
	if err != nil {
		t.Fatal(err)
	}
	var p *collaboration.TaskProgress
	for i := range v.Progress.Tasks {
		if v.Progress.Tasks[i].AssignmentID == q.AssignmentID {
			p = &v.Progress.Tasks[i]
		}
	}
	if p == nil || p.Code.MergeMode != collaboration.SubtaskMergeAuto || p.Next.Owner != "service" || p.Next.Action != "automatic_submit" {
		t.Fatalf("not using frozen automatic core next: %+v / %+v", p, v.Operations)
	}
	for _, op := range v.Operations {
		if op.NeedsHuman {
			t.Fatal("automatic handoff became a human item", op)
		}
	}
	if v.Executions[0].DeliveryAccepted || v.Executions[0].CurrentAcceptanceID != "" || v.Executions[0].AcceptedBy != "" {
		t.Fatal("automatic report impersonated independent review")
	}
}

func TestCollaborationOperationsRoomInvalidation(t *testing.T) {
	parallelFixtureTest(t)
	m, room, q, _ := collaborationOperationsFixture(t)
	m.mu.Lock()
	base, _ := m.readCollaborationLocked(room.RoomIdentity)
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	info := svc.info
	m.mu.Unlock()
	source, err := m.updates.subscribe(uiUpdateSession{}, "", info)
	if err != nil {
		t.Fatal(err)
	}
	defer source.close()
	foreign, err := m.updates.subscribe(uiUpdateSession{}, "", ServiceInfo{RoomIdentity: base.Scope.Source, ServiceEpoch: "runtime"})
	if err != nil {
		t.Fatal(err)
	}
	defer foreign.close()
	m.mu.Lock()
	e, _ := m.loadCollaborationExecution(room.RoomIdentity, q.AssignmentID)
	e.Revision++
	err = m.saveCollaborationExecution(room.RoomIdentity, e)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	drain := func(sub *uiUpdateSubscription) int {
		count := 0
		for {
			update, resync, ok := sub.next()
			if !ok {
				return count
			}
			if resync {
				t.Fatal("unexpected resync")
			}
			if update.Topic == "interactions" {
				count++
			}
		}
	}
	if drain(source) != 1 {
		t.Fatal("collaboration operation query was not invalidated")
	}
	if drain(foreign) != 0 {
		t.Fatal("launch conversation operation query invalidated")
	}
	// Original member runtime notifications may arrive independently. Only
	// this read model's invalidation is owned by collaboration mutations.
	if _, err := m.collaborationProjection(q); err != nil {
		t.Fatal(err)
	}
	if drain(source) != 0 {
		t.Fatal("operation query invalidated itself")
	}
}

func TestCollaborationOperationsDeliveryRecoveryWindow(t *testing.T) {
	parallelFixtureTest(t)
	m, room, q, _ := collaborationOperationsFixture(t)
	m.mu.Lock()
	e, err := m.loadCollaborationExecution(room.RoomIdentity, q.AssignmentID)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	e.CodeReviewObservation = nil
	e.Phase, e.Error = "blocked", "code_authority_requires_reconciliation"
	e.PendingID, e.PendingAction = "original-heartbeat", "maintain"
	e.RenewalFailure = &collaboration.RenewalFailure{Stage: "heartbeat", Reason: "outcome_unknown", OutcomeUnknown: true, ObservedAt: time.Now().UTC()}
	e.RecoveryFailure = &codeapi.Failure{Stage: "authority_observe", Reason: "unavailable"}
	for _, stage := range []string{"review", "delivered", "worker", "expired"} {
		if stage == "delivered" {
			e.CodeTransitions, e.FinishReceipts = nil, nil
		}
		if stage == "worker" {
			e.CodeReviews, e.Delivery, e.DeliveryID = nil, nil, ""
			e.DeliveryVersions, e.Acceptances = nil, nil
			e.Claim, e.HandoffSeq = "original", 1
			e.CodePreparation = &collaboration.CodePreparation{State: "prepared", Receipt: &codeapi.Preparation{}}
		}
		expired := stage == "expired"
		started := e.RenewalFailure.ObservedAt
		if expired {
			started = started.Add(-2 * time.Minute)
		}
		e.DeliveryRecovery = &collaboration.DeliveryRecovery{ControlRevision: e.ControlRevision, DeliveryID: e.DeliveryID, AwaitingReview: stage == "review", StartedAt: started}
		m.mu.Lock()
		err = m.saveCollaborationExecution(room.RoomIdentity, e)
		m.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		v, err := m.collaborationProjection(q)
		if err != nil {
			t.Fatal(err)
		}
		g := m.collaborationExecutionView(e).Guidance
		if expired {
			if len(v.Operations) != 1 || v.Operations[0].Kind != "operator_reconcile" || g == nil || g.Owner != "operator" || !strings.Contains(g.Hint, "lease renewal") || g.OperationID != e.PendingID {
				t.Fatal("missing escalation", v.Operations, g)
			}
		} else if len(v.Operations) != 0 || g == nil || g.Owner != "service" || g.Action != "inspect_authority" || g.OperationID != e.PendingID {
			t.Fatal("premature escalation", v.Operations, g)
		}
	}
}
