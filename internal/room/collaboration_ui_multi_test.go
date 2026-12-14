package room

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func TestCollaborationUIMultiProjection(t *testing.T) {
	started := make(chan struct{}, 2)
	m, req, f, refs := dispatchFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error {
		started <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	})
	dispatchControl(t, m, req, "dispatch", "ui-dispatch", 0)
	// The fake component confirms its input handoff before entering run.
	// A running turn alone does not prove that receipt has settled; wait for
	// both workers so fast projection checks cannot cancel a pending page.
	for range 2 {
		select {
		case <-started:
		case <-time.After(12 * time.Second):
			t.Fatal("worker handoffs did not settle before projection checks")
		}
	}
	waitDispatch(t, m, req, func(j collaborationJournal) bool {
		if len(j.Assignments) != 2 {
			return false
		}
		svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
		if svc == nil {
			return false
		}
		for _, a := range j.Assignments {
			execution, err := m.loadCollaborationExecution(req.RoomIdentity, a.ID)
			if err != nil || execution.HandoffSeq == 0 {
				return false
			}
			agent, err := svc.store.LoadAgent(a.Worker)
			if err != nil || agent.Turn == nil || agent.Turn.Status != "running" {
				return false
			}
		}
		return true
	})
	q := collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: req.RoomIdentity, ServiceEpoch: m.epoch, Caller: humanCaller, Task: refs[2]}}
	v, err := m.collaborationProjection(q)
	if err != nil || v.Stale || len(v.Tasks) != 4 || len(v.Tasks[3].Relations) != 1 || v.Tasks[3].Relations[0].Target.NativeID != "2" {
		t.Fatal(v, err)
	}
	// The browser shares the dispatcher's scope read. A new provider fact cannot
	// leak into the UI before the service observes it, and partial/stale data
	// must never establish whole-collaboration completion.
	f.mu.Lock()
	f.tasks[3].State = taskapi.Completed
	f.mu.Unlock()
	v, err = m.collaborationProjection(q)
	if err != nil || v.Tasks[3].State == taskapi.Completed {
		t.Fatal("projection queried source independently", v, err)
	}
	m.mu.Lock()
	d := m.collaborationDispatchers[req.RoomIdentity]
	d.observation.ObservedAt = time.Now().Add(-time.Minute)
	m.mu.Unlock()
	v, err = m.collaborationProjection(q)
	if err != nil || !v.Stale {
		t.Fatal(v, err)
	}
	// Task-scoped human updates go only to the explicitly selected lead even
	// before an Assignment exists. Neither a bad target nor a new task is valid.
	msg := collaborationCoordinationRequest{ServiceInfo: req.ServiceInfo, Caller: humanCaller, Task: refs[2], OperationID: "unassigned-ui-message", Target: v.Scope.Lead.MembershipID, Text: "集成任务补充"}
	first := managerHTTP(m, "/v1/collaboration/message", msg)
	for i := 0; first.Code == 409 && strings.Contains(first.Body.String(), "busy") && i < 50; i++ {
		time.Sleep(20 * time.Millisecond)
		first = managerHTTP(m, "/v1/collaboration/message", msg)
	}
	again := managerHTTP(m, "/v1/collaboration/message", msg)
	if first.Code != 200 || again.Body.String() != first.Body.String() {
		t.Fatal(first.Code, first.Body.String(), again.Body.String())
	}
	v, err = m.collaborationProjection(q)
	if err != nil || len(v.Messages) != 1 || v.Messages[0].Text != msg.Text || v.Messages[0].Targets[0] != msg.Target {
		t.Fatal(v.Messages, err)
	}
	msg.OperationID = "wrong-ui-target"
	msg.Target = "foreign-membership"
	if w := managerHTTP(m, "/v1/collaboration/message", msg); w.Code != 403 {
		t.Fatal(w.Code, w.Body.String())
	}
	msg.Task.NativeID = "outside-scope"
	msg.Target = v.Scope.Lead.MembershipID
	if w := managerHTTP(m, "/v1/collaboration/message", msg); w.Code != 403 {
		t.Fatal(w.Code, w.Body.String())
	}
	// A normal lead publication must invalidate the public timeline as well
	// as collaboration data, using the same subscribed service epoch.
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	m.mu.Unlock()
	sub, err := m.updates.subscribe(uiUpdateSession{}, "", svc.info)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.close()
	if svc.updates != m.updates {
		t.Fatal("runtime does not use the manager update hub")
	}
	_, err = svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: req.RoomIdentity, Caller: agentCallerIdentity(v.Scope.Lead), ClientMessageID: "ui-lead-publication", Text: "A traceable lead summary"})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for {
		update, _, ok := sub.next()
		if !ok {
			break
		}
		found = found || update.Topic == "messages"
	}
	if !found {
		t.Fatal("lead publication did not invalidate messages")
	}
}

func TestCollaborationUIMultiBrowser(t *testing.T) {
	if os.Getenv("TEAMX_COLLABORATION_UI_BROWSER") != "1" {
		t.Skip("optional actual Chromium acceptance")
	}
	var manager *roomManager
	failures := make(chan error, 32)
	m, existing, f, _ := dispatchFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		manager.mu.Lock()
		j, err := manager.loadCollaborationJournal(id.RoomIdentity)
		manager.mu.Unlock()
		if err != nil {
			failures <- err
			return err
		}
		for _, a := range j.Assignments {
			if a.Worker != id || a.Task.NativeID != "3" {
				continue
			}
			agent, err := s.store.LoadAgent(id)
			if err != nil {
				failures <- err
				return err
			}
			if err = s.store.initReferenceFollowups(id); err != nil {
				failures <- err
				return err
			}
			u, err := s.store.ensureAssignmentFollowup(id, a.ID, agent.TurnNumber)
			if err != nil {
				failures <- err
				return err
			}
			if len(u.Questions) > 0 {
				break
			}
			value, err := manager.coordinateCollaboration(ctx, collaborationCoordinationRequest{ServiceInfo: s.info, Caller: agentCallerIdentity(id), AssignmentID: a.ID, Text: "权限不足时，隐藏按钮还是保留并提示？", TurnNumber: agent.TurnNumber}, "question")
			if err != nil {
				failures <- err
				return err
			}
			u = value.(followupUnit)
			_, err = manager.coordinateCollaboration(ctx, collaborationCoordinationRequest{ServiceInfo: ServiceInfo{RoomIdentity: id.RoomIdentity, ServiceEpoch: manager.epoch}, Caller: humanCaller, AssignmentID: a.ID, ObjectRef: u.ObjectRef, UnitRef: u.Ref, QuestionRef: u.Questions[0].Ref}, "publish_question")
			if err != nil {
				failures <- err
				return err
			}
			manager.mu.Lock()
			entry, _ := manager.workspaceRoom(id.RoomIdentity)
			config, _ := manager.readWorkspaceRoomConfig(entry)
			manager.mu.Unlock()
			lead := config.Collaboration.Definition.Lead
			if _, err = s.control(ctx, apiRequest{AgentID: lead.AgentID, MembershipID: lead.MembershipID, Cancel: true}, "pause"); err != nil {
				failures <- err
				return err
			}
		}
		<-ctx.Done()
		time.Sleep(400 * time.Millisecond)
		return ctx.Err()
	})
	manager = m
	// A fixed example Epic with two parallel development tasks and one final
	// integration task. All task transitions/claims use the original Runner.
	f.mu.Lock()
	f.tasks[0].Title = "权限管理开发"
	f.tasks[1].Title = "后端实现"
	f.tasks[1].Body = "实现接口并覆盖权限检查"
	f.tasks[1].Kind = "task"
	f.tasks[2].Title = "前端实现"
	f.tasks[2].Body = "实现按钮与权限提示"
	f.tasks[2].Kind = "task"
	f.tasks[3].Title = "集成验证"
	f.tasks[3].Body = "采用准确版本并执行集成检查"
	f.tasks[3].Kind = "task"
	f.tasks[3].Relations = append(f.tasks[3].Relations, taskapi.Relation{Kind: "blocked_by", Target: &f.tasks[2].Ref, State: taskapi.Open})
	f.mu.Unlock()
	m.defaultRuntime = m.teams["software-development"].Runtime
	m.teams = map[string]teamDefinition{}
	m.publishRoomsCatalogLocked()
	var source RoomIdentity
	for _, r := range m.index.Rooms {
		if !r.Selection.Collaboration {
			source = r.RoomIdentity
		}
	}
	// The controlled lead component emits one public summary through the
	// original Room owner once actual fixture executions and native facts have
	// completed. This is model-output evidence, not a production summary loop.
	leadCtx, stopLead := context.WithCancel(t.Context())
	leadDone := make(chan struct{})
	t.Cleanup(func() { stopLead(); <-leadDone })
	go func() {
		defer close(leadDone)
		ticker := time.NewTicker(100 * time.Millisecond)
		defer ticker.Stop()
		lastStatus := ""
		for {
			select {
			case <-leadCtx.Done():
				return
			case <-ticker.C:
			}
			m.mu.Lock()
			var selected RoomIdentity
			for _, entry := range m.index.Rooms {
				if entry.Name == "C4b 多任务浏览器" {
					selected = entry.RoomIdentity
				}
			}
			if selected.RoomInstance == "" {
				m.mu.Unlock()
				continue
			}
			entry, err := m.workspaceRoom(selected)
			var config managedRoomConfig
			if err == nil {
				config, err = m.readWorkspaceRoomConfig(entry)
			}
			j, journalErr := m.loadCollaborationJournal(selected)
			var final string
			if err == nil && journalErr == nil {
				for _, a := range j.Assignments {
					if a.Task != config.Collaboration.Definition.Integration {
						continue
					}
					e, loadErr := m.loadCollaborationExecution(selected, a.ID)
					if loadErr == nil && e.Phase == "completed" && e.LocalSettled && e.Verification != nil {
						final = e.Delivery.Commit
					}
				}
			}
			svc, _ := m.runtimeServiceLocked(selected)
			status := fmt.Sprintf("room=%s assignments=%d final=%s svc=%t config_error=%v journal_error=%v", selected.RoomID, len(j.Assignments), final, svc != nil, err, journalErr)
			if status != lastStatus {
				t.Log("controlled lead:", status)
				lastStatus = status
			}
			m.mu.Unlock()
			if final == "" || svc == nil {
				continue
			}
			f.mu.Lock()
			complete := true
			for _, task := range f.tasks {
				if task.Kind != "epic" && task.State != taskapi.Completed {
					complete = false
				}
			}
			f.mu.Unlock()
			if final != "" {
				t.Log("controlled lead final ready; native complete:", complete)
			}
			if !complete {
				continue
			}
			_, err = svc.room.Call[PostReceipt](leadCtx, PostMessage{RoomIdentity: selected, Caller: agentCallerIdentity(config.Collaboration.Definition.Lead), ClientMessageID: "c4b-final-summary", Text: "协作集成交付完成，供你评估。集成任务 https://scion.invalid/fixture/repo/issues/4\n准确版本：" + final + "\n验证记录：fixture: go test ./component-4 — exit 0\n目标分支合入／部署未执行。"})
			t.Log("controlled lead publication:", err)
			if err != nil && leadCtx.Err() == nil {
				failures <- err
			}
			return
		}
	}()
	server := browserTestServer(t, m)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	raw, _ := json.Marshal(collaborationBrowserLaunchFixture(t, m, source, existing.RoomIdentity, "C4b 多任务浏览器", "c4b-conversation-launch", "4"))
	cmd := exec.CommandContext(ctx, "node", "testdata/collaboration_ui_multi_browser.cjs", server.URL, string(raw))
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if dir := os.Getenv("TEAMX_COLLABORATION_SCREENSHOTS_DIR"); dir != "" {
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		log, err := os.OpenFile(filepath.Join(dir, "browser-live.log"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			t.Fatal(err)
		}
		defer log.Close()
		cmd.Stdout, cmd.Stderr = io.MultiWriter(&out, log), io.MultiWriter(&out, log)
	}
	err := cmd.Run()
	if err != nil {
		select {
		case failure := <-failures:
			t.Log("model fixture:", failure)
		default:
		}
		t.Fatalf("Chromium: %v\n%s", err, out.String())
	}
	select {
	case failure := <-failures:
		t.Fatal(failure)
	default:
	}
	// Independent server-side evidence: ten original identities retained, one
	// human answer and no repeated public question from internal update traffic.
	m.mu.Lock()
	var room RoomIdentity
	for _, r := range m.index.Rooms {
		if r.Name == "C4b 多任务浏览器" {
			room = r.RoomIdentity
		}
	}
	j, loadErr := m.loadCollaborationJournal(room)
	state, stateErr := readPublishedRoom(m.roomDir(room.RoomID), room)
	m.mu.Unlock()
	if loadErr != nil || stateErr != nil || len(j.Assignments) < 10 {
		t.Fatal(loadErr, stateErr, len(j.Assignments))
	}
	seen := map[string]bool{}
	for _, a := range j.Assignments {
		if seen[a.Worker.MembershipID] {
			t.Fatal("reused identity")
		}
		seen[a.Worker.MembershipID] = true
	}
	asks, answers, summaries := 0, 0, 0
	for _, msg := range state.Messages {
		if msg.Directed != nil || msg.Event != nil {
			continue
		}
		if strings.Contains(msg.Text, "权限不足时，隐藏按钮") {
			asks++
		}
		if msg.ClientMessageID == "c4b-final-summary" {
			summaries++
		}
		if msg.Text == "保留按钮并提示" {
			answers++
		}
	}
	if asks != 1 || answers != 1 || summaries != 1 {
		t.Fatal(fmt.Sprintf("public questions=%d answers=%d summaries=%d", asks, answers, summaries))
	}
	if output := os.Getenv("TEAMX_COLLABORATION_SCREENSHOTS_DIR"); output != "" {
		v, err := m.collaborationProjection(collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: room, ServiceEpoch: m.epoch, Caller: humanCaller}})
		if err != nil {
			t.Fatal(err)
		}
		report := struct {
			Scenario          string              `json:"scenario"`
			Source            string              `json:"source"`
			Model             string              `json:"model"`
			View              collaborationUIView `json:"view"`
			PublicQuestions   int                 `json:"public_questions"`
			PublicAnswers     int                 `json:"public_answers"`
			PublicSummaries   int                 `json:"public_summaries"`
			CheckpointUpdates int                 `json:"checkpoint_updates"`
		}{"C4b Chromium + HTTP + original managed owners", "deterministic taskapi fixture", "controlled Backend factory", v, asks, answers, summaries, 100}
		raw, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err = os.MkdirAll(output, 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(output, "multi-report.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Log(out.String())
}
