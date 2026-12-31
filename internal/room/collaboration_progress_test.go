package room

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// Saved native fixtures + real Room, journal and original member transactions.
// No Runner or model is started: the API must explain the saved facts unaided.
func TestCollaborationProgressEightTasksReadOnly(t *testing.T) {
	parallelFixtureTest(t)
	m, create, dir := collaborationMembersFixture(t)
	issues := []map[string]any{}
	for i := 2; i <= 9; i++ {
		task := map[string]any{"repo": "fixture/repo", "number": fmt.Sprint(i), "title": fmt.Sprintf("Task %d", i), "body": "fixture", "state": "ISSUE_STATE_OPEN", "createdAtMs": "100", "updatedAtMs": "200", "kind": "task", "parentNumber": "1", "relations": []any{}}
		if i > 2 {
			task["relations"] = []any{map[string]any{"kind": "blocked_by", "repo": "fixture/repo", "number": "2", "state": "ISSUE_STATE_OPEN"}}
		}
		issues = append(issues, task)
	}
	data, _ := json.Marshal(map[string]any{"issues": issues, "totalCount": "8"})
	if err := os.WriteFile(filepath.Join(dir, "ls.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	room := createCollaborationRoom(t, m, create)
	prepare := collaborationMemberTestRequest(m, room, "progress-prepare-old")
	prepare.ExpectedRevision, prepare.Task, prepare.Preset = 1, create.Integration, "developer"
	v := collaborationMemberOperation(t, m, "prepare", prepare)
	old := v.Assignments[0]
	delivery := taskapi.Delivery{Base: "exact-base", Commit: "same-commit", VerificationRefs: []string{"author test log"}}
	e := collaboration.Execution{Version: 1, StartID: "saved-old-start", Revision: 1, Assignment: old, Phase: "released", LocalSettled: true, StopRequested: true, Error: "historical_failure", DeliveryID: "old-delivery", Delivery: &delivery}
	if err := m.saveCollaborationExecution(room.RoomIdentity, e); err != nil {
		t.Fatal(err)
	}
	retire := collaborationMemberTestRequest(m, room, "progress-retire-old")
	retire.AssignmentID, retire.ExpectedRevision = old.ID, v.Revision
	v = collaborationMemberOperation(t, m, "retire", retire)
	prepare.OperationID, prepare.ExpectedRevision = "progress-prepare-current", v.Revision
	v = collaborationMemberOperation(t, m, "prepare", prepare)
	current := v.Assignments[1]
	e.Assignment, e.StartID, e.Phase, e.DeliveryID = current, "saved-current-start", "delivery_ready", "current-delivery"
	e.Error, e.StopRequested, e.LocalSettled = "", false, false
	e.Verification = &taskapi.DeliveryVerification{Base: delivery.Base, Commit: delivery.Commit}
	if err := m.saveCollaborationExecution(room.RoomIdentity, e); err != nil {
		t.Fatal(err)
	}
	base, err := m.readCollaboration(collaborationMemberTestRequest(m, room, ""))
	if err != nil {
		t.Fatal(err)
	}
	scope := *base.Scope
	m.mu.Lock()
	observation := taskapi.Observation{Root: scope.Root, ObservedAt: time.Now().UTC(), Tasks: []taskapi.Task{{Ref: scope.Root, Kind: "epic", State: taskapi.Open}}}
	for _, ref := range scope.Tasks {
		if ref == scope.Root {
			continue
		}
		task := taskapi.Task{Ref: ref, Kind: "task", Parent: &scope.Root, State: taskapi.Open, NativeState: "developing"}
		if ref == create.Integration {
			task.Claimed = true
			task.Checkpoint = &taskapi.Checkpoint{Commit: delivery.Commit}
		} else {
			dep := create.Integration
			task.Relations = []taskapi.Relation{{Kind: "blocked_by", Target: &dep, State: taskapi.Open}}
		}
		observation.Tasks = append(observation.Tasks, task)
	}
	done := make(chan struct{})
	close(done)
	m.collaborationDispatchers = map[RoomIdentity]*collaborationDispatcher{room.RoomIdentity: {observation: observation, cancel: func() {}, done: done}}
	m.mu.Unlock()
	// Original files and native read logs are unchanged by all projections.
	paths := []string{m.toolBindingsPath(room.RoomIdentity), m.collaborationJournalPath(room.RoomIdentity), m.collaborationExecutionPath(room.RoomIdentity, current.ID), filepath.Join(dir, "queries")}
	before := map[string][]byte{}
	for _, path := range paths {
		before[path], _ = os.ReadFile(path)
	}
	human := collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: room.RoomIdentity, ServiceEpoch: m.epoch, Caller: humanCaller}}
	w := managerHTTP(m, "/v1/collaboration/view", human)
	var ui collaborationUIView
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &ui) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	sourceRead := human
	sourceRead.TaskSource = &scope.Source
	reduced := managerHTTP(m, "/v1/collaboration/view", sourceRead)
	var tasks conversationTaskView
	if reduced.Code != 200 || json.Unmarshal(reduced.Body.Bytes(), &tasks) != nil || len(tasks.Progress) != len(ui.Progress.Tasks) || len(tasks.Assignments) != 1 || tasks.Assignments[0].ID != current.ID || tasks.Progress[1].Delivery.Commit != delivery.Commit || tasks.Freshness != ui.Progress.Freshness {
		t.Fatal("wrong conversation projection", reduced.Code, reduced.Body.String())
	}
	t.Logf("eight tasks: Room %d bytes, conversation %d bytes", w.Body.Len(), reduced.Body.Len())
	for _, key := range []string{"messages", "questions", "operations", "executions", "code_policy", "prepare_id", "checkpoint", "history"} {
		if bytes.Contains(reduced.Body.Bytes(), []byte(`"`+key+`":`)) {
			t.Fatal("unexpected Room detail", key)
		}
	}
	wrong := scope.Source
	wrong.RoomInstance += "other"
	sourceRead.TaskSource = &wrong
	if bad := managerHTTP(m, "/v1/collaboration/view", sourceRead); bad.Code != 403 {
		t.Fatal("accepted another source instance", bad.Code)
	}
	sourceRead.TaskSource = &scope.Source
	sourceRead.RoomInstance += "other"
	if bad := managerHTTP(m, "/v1/collaboration/view", sourceRead); bad.Code == 200 {
		t.Fatal("accepted another target instance")
	}
	overview, err := m.readCollaborationProgress(t.Context(), room.RoomIdentity)
	if err != nil {
		t.Fatal(err)
	}
	if ui.Progress == nil || ui.Progress.Total != 8 || ui.Progress.Counts["awaiting_acceptance"] != 1 || ui.Progress.Counts["waiting_dependencies"] != 7 || ui.Progress.Occupied != 1 || ui.Progress.Running != 0 {
		t.Fatalf("wrong summary: %+v", ui.Progress)
	}
	p := ui.Progress.Tasks[1]
	if p.AssignmentID != current.ID || p.Attempt != 2 || p.RuntimeState != "unknown" || p.Next.Action != "configure_lead_tool" || p.Delivery.RepeatsAssignmentID != old.ID || p.History[0].Error != "execution_error" || !p.Native.Claimed || p.Native.Checkpoint.Commit != delivery.Commit {
		t.Fatalf("wrong current/history split: %+v", p)
	}
	shared, err := m.readSharedTaskFacts(room.RoomIdentity, observation.ObservedAt)
	if err != nil {
		t.Fatal(err)
	}
	preview, err := shared.preview("live")
	if err != nil {
		t.Fatal(err)
	}
	panel := preview.Panel
	if !reflect.DeepEqual(panel.Counts, ui.Progress.Counts) || panel.Total != ui.Progress.Total ||
		panel.Tasks[1].Assignee == "" || panel.Tasks[1].Assignee == current.Worker.AgentID ||
		panel.Tasks[1].Delivery == nil || !panel.Tasks[1].Delivery.VersionVerified ||
		!reflect.DeepEqual(panel.Tasks[2].BlockedBy, []int{2}) {
		t.Fatalf("shared progress disagrees with saved facts: %+v", panel)
	}
	wire, err := json.Marshal(preview)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"fixture/repo", "same-commit", "author test log", "historical_failure", "native_id", "checkpoint", "claim_ref", current.ID, current.Worker.MembershipID} {
		if bytes.Contains(wire, []byte(private)) {
			t.Fatalf("shared preview exposed %q", private)
		}
	}
	if _, err := m.readSharedTaskFacts(scope.Source, observation.ObservedAt); err != ErrIdentity {
		t.Fatal("source conversation obtained task facts", err)
	}
	// A closed Room after restart has no dispatcher cache. A live reader
	// can use the confirmed text and saved delivery without starting one.
	m.mu.Lock()
	loop := m.collaborationDispatchers[room.RoomIdentity]
	delete(m.collaborationDispatchers, room.RoomIdentity)
	m.mu.Unlock()
	cold, err := m.readSharedTaskFacts(room.RoomIdentity, observation.ObservedAt)
	if err != nil {
		t.Fatal(err)
	}
	unavailable, err := cold.livePanel(preview.live)
	if err != nil || !unavailable.Stale || !unavailable.ObservedAt.IsZero() ||
		unavailable.Unclassified != len(preview.live) || unavailable.Total != 0 ||
		unavailable.Tasks[1].Delivery == nil || unavailable.Tasks[1].Stage != "unknown" {
		t.Fatal("missing observation lost known facts or claimed progress", unavailable, err)
	}
	m.mu.Lock()
	started := m.collaborationDispatchers[room.RoomIdentity] != nil
	m.collaborationDispatchers[room.RoomIdentity] = loop
	m.mu.Unlock()
	if started {
		t.Fatal("shared read started a dispatcher")
	}
	// Runtime inspection times are independent, as are real source/owner versions.
	for i := range ui.Progress.Tasks {
		ui.Progress.Tasks[i].Basis.RuntimeObservedAt = time.Time{}
		overview.Progress.Tasks[i].Basis.RuntimeObservedAt = time.Time{}
	}
	if !reflect.DeepEqual(*ui.Progress, overview.Progress) {
		t.Fatalf("view and overview disagree: %+v / %+v", ui.Progress, overview.Progress)
	}
	for _, path := range paths {
		after, _ := os.ReadFile(path)
		if !bytes.Equal(before[path], after) {
			t.Fatal("read mutated or queried source", path)
		}
	}
	human.Caller = agentCallerIdentity(current.Worker)
	if w = managerHTTP(m, "/v1/collaboration/view", human); w.Code != 403 {
		t.Fatal("worker obtained human projection", w.Code)
	}
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	m.mu.Unlock()
	if svc != nil {
		t.Fatal("projection started a runtime")
	}

	// A corrupted double responsibility remains inspectable, while original
	// member/control writes still reject it instead of choosing the latest one.
	extra := collaborationMemberTestRequest(m, room, "progress-prepare-conflict")
	extra.Task, extra.Preset, extra.ExpectedRevision = scope.Tasks[2], "developer", v.Revision
	collaborationMemberOperation(t, m, "prepare", extra)
	m.mu.Lock()
	j, loadErr := m.loadCollaborationJournal(room.RoomIdentity)
	m.mu.Unlock()
	if loadErr != nil {
		t.Fatal(loadErr)
	}
	j.Assignments[len(j.Assignments)-1].Task = current.Task
	if err := m.saveCollaborationJournal(j); err != nil {
		t.Fatal(err)
	}
	human.Caller = humanCaller
	view, err := m.collaborationProjection(human)
	if err != nil {
		t.Fatal("conflict cannot be inspected", err)
	}
	conflict := view.Progress.Tasks[1]
	if conflict.Stage != "unknown" || conflict.AssignmentID != "" || conflict.Next.Action != "inspect_conflicting_assignments" || len(conflict.History) != 3 {
		t.Fatal("conflicting owner selected", conflict)
	}
	extra.OperationID = "must-not-write-conflicted-journal"
	extra.ExpectedRevision = j.Revision
	journalBefore, _ := os.ReadFile(m.collaborationJournalPath(room.RoomIdentity))
	if w := managerHTTP(m, "/v1/collaboration/prepare", extra); w.Code < 400 {
		t.Fatal("write accepted conflicting responsibilities", w.Code, w.Body.String())
	}
	journalAfter, _ := os.ReadFile(m.collaborationJournalPath(room.RoomIdentity))
	if !bytes.Equal(journalBefore, journalAfter) {
		t.Fatal("rejected write changed conflicting journal")
	}

}

func TestCollaborationProgressTaskReferenceIsolation(t *testing.T) {
	a := taskapi.TaskRef{Provider: "fixture", Instance: "local", Scope: "first", NativeID: "2"}
	b := a
	b.Scope = "second"
	if collaborationTaskSourceRef(a) == collaborationTaskSourceRef(b) {
		t.Fatal("task source reference uses bare number")
	}
	if collaborationLegacyTaskSourceRef(collaboration.Definition{Tasks: []taskapi.TaskRef{a, b}}, a) != "" {
		t.Fatal("ambiguous legacy task reference accepted")
	}
}

func TestCollaborationProgressViewAndLeadOverviewAgree(t *testing.T) {
	parallelFixtureTest(t)
	m, room, start := collaborationWorkerFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		return collaborationConsumeInput(ctx, s, id)
	})
	collaborationExecutionOperation(t, m, "start", start)
	waitCollaborationExecution(t, m, start, "needs_attention")
	delivery := collaborationTestDelivery()
	report := start
	report.OperationID = "progress-delivery"
	report.Delivery = &delivery
	base, err := m.readCollaboration(collaborationMemberTestRequest(m, room, ""))
	if err != nil {
		t.Fatal(err)
	}
	observation := taskapi.Observation{Root: base.Scope.Root, ObservedAt: time.Now().UTC()}
	for _, ref := range base.Scope.Tasks {
		task := taskapi.Task{Ref: ref, Kind: "task", State: taskapi.Open, Claimed: ref == base.Assignments[0].Task}
		if ref == base.Scope.Root {
			task.Kind = "epic"
		}
		observation.Tasks = append(observation.Tasks, task)
	}
	done := make(chan struct{})
	close(done)
	m.mu.Lock()
	m.collaborationDispatchers = map[RoomIdentity]*collaborationDispatcher{room.RoomIdentity: {observation: observation, cancel: func() {}, done: done}}
	m.mu.Unlock()
	// Install the fixed observation before delivery can wake a live dispatcher
	// and refresh the source between the UI and Lead reads.
	collaborationExecutionOperation(t, m, "delivery", report)
	human := collaborationUIRequest{collaborationMemberRequest: collaborationMemberTestRequest(m, room, "")}
	ui, err := m.collaborationProjection(human)
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	m.mu.Unlock()
	p := ui.Progress.Tasks[1]
	if p.Stage != "awaiting_acceptance" || p.RuntimeState != "idle" || p.Next.Owner != "operator" || p.Delivery.Acceptance != "pending" {
		t.Fatalf("idle delivery misreported: %+v", p)
	}
	lead := collaborationConversationRequest{ServiceInfo: svc.info, Caller: agentCallerIdentity(ui.Scope.Lead)}
	w := managerHTTP(m, "/v1/collaboration/overview", lead)
	var overview collaborationProgressView
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &overview) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	// Exercise the paths a Lead reads from the wire, including a non-code task.
	var wire struct {
		Status   string
		Revision uint64
		Scope    struct{ Tasks []taskapi.TaskRef }
		Tasks    []struct {
			Ref  taskapi.TaskRef
			Kind string
		}
		Progress struct {
			Tasks []struct {
				Ref        taskapi.TaskRef `json:"task_ref"`
				Assignment string          `json:"assignment_id"`
				Basis      struct {
					Revision uint64 `json:"execution_revision"`
				}
				Code json.RawMessage
			}
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &wire); err != nil || wire.Status == "" || wire.Revision == 0 ||
		len(wire.Scope.Tasks) == 0 || len(wire.Tasks) == 0 || len(wire.Progress.Tasks) < 2 {
		t.Fatal("incomplete overview", err, w.Body.String())
	}
	row := wire.Progress.Tasks[1]
	if wire.Scope.Tasks[0].NativeID == "" || wire.Tasks[0].Ref.NativeID == "" || wire.Tasks[0].Kind == "" ||
		row.Ref != p.Task || row.Assignment != start.AssignmentID || row.Basis.Revision == 0 || row.Code != nil {
		t.Fatal("unexpected overview fields", w.Body.String())
	}
	help, _ := collaborationHelpText("overview")
	for _, text := range []string{help, collaborationLeadInstructions} {
		for _, field := range []string{"scope.tasks[]", "ref.native_id", "progress.tasks[]", "task_ref.native_id", "basis.execution_revision", "top-level status and revision"} {
			if !strings.Contains(text, field) {
				t.Errorf("missing Lead field guidance for %s", field)
			}
		}
	}

	for i := range ui.Progress.Tasks {
		ui.Progress.Tasks[i].Basis.RuntimeObservedAt = time.Time{}
		overview.Progress.Tasks[i].Basis.RuntimeObservedAt = time.Time{}
	}
	if !reflect.DeepEqual(*ui.Progress, overview.Progress) {
		t.Fatalf("view and overview disagree: %+v / %+v", ui.Progress, overview.Progress)
	}
	// A pre-upgrade task message keeps its original receipt and remains visible.
	legacy := AppendDirectedMessage{RoomIdentity: room.RoomIdentity, Caller: humanCaller, ClientMessageID: "progress-legacy-message", Text: "saved task note", Directed: RoomDirected{Targets: []string{ui.Scope.Lead.MembershipID}, Category: "human_update", SourceRef: "task:" + ui.Scope.Root.NativeID}}
	receipt, err := svc.room.Call[PostReceipt](t.Context(), legacy)
	if err != nil {
		t.Fatal(err)
	}
	replay := collaborationCoordinationRequest{ServiceInfo: start.ServiceInfo, Caller: humanCaller, Task: ui.Scope.Root, OperationID: legacy.ClientMessageID, Target: ui.Scope.Lead.MembershipID, Text: legacy.Text}
	w = managerHTTP(m, "/v1/collaboration/message", replay)
	var replayed PostReceipt
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &replayed) != nil || replayed.Seq != receipt.Seq {
		t.Fatal("legacy receipt not preserved", w.Code, w.Body.String())
	}
	human.Task = ui.Scope.Root
	detail, err := m.collaborationProjection(human)
	if err != nil || len(detail.Messages) != 1 || detail.Messages[0].Seq != receipt.Seq {
		t.Fatal("legacy task message not visible", detail.Messages, err)
	}
	human.AssignmentID = ui.Assignments[0].ID
	human.Task = ui.Assignments[0].Task
	human.Task.Scope = "other-repository"
	if _, err = m.collaborationProjection(human); err == nil {
		t.Fatal("assignment accepted another full task identity")
	}
	lead.Caller = agentCallerIdentity(ui.Assignments[0].Worker)
	if w = managerHTTP(m, "/v1/collaboration/overview", lead); w.Code != 403 {
		t.Fatal("worker obtained lead projection", w.Code)
	}
}

func TestCollaborationProgressLeadCapabilityFactsReadOnly(t *testing.T) {
	parallelFixtureTest(t)
	m, create, _ := collaborationMembersFixture(t)
	room := createCollaborationRoom(t, m, create)
	base, err := m.readCollaboration(collaborationMemberTestRequest(m, room, ""))
	if err != nil {
		t.Fatal(err)
	}
	d := *base.Scope
	platforms, err := m.readPlatforms()
	if err != nil {
		t.Fatal(err)
	}
	generation := ""
	for _, p := range platforms.Platforms {
		if p.ID == d.PlatformID {
			generation = p.Generation
		}
	}
	typ, ok := m.platformCatalog.Types().LookupType(d.Root.Provider)
	if !ok || generation == "" {
		t.Fatal("fixture missing selected account")
	}
	binding := tool.Binding{AgentID: d.Lead.AgentID, MembershipID: d.Lead.MembershipID, Tool: typ.ToolType, PlatformID: d.PlatformID, PlatformGeneration: generation}
	for _, tc := range []struct {
		name, want string
		change     func(*toolBindingsFile)
	}{
		{"configured", "", func(f *toolBindingsFile) { f.Bindings = []tool.Binding{binding} }},
		{"missing", "lead_tool_missing", func(f *toolBindingsFile) {}},
		{"disabled", "lead_tool_disabled", func(f *toolBindingsFile) { f.Disabled = []tool.Binding{binding} }},
		{"old membership", "lead_tool_missing", func(f *toolBindingsFile) {
			b := binding
			b.MembershipID = "old-membership"
			f.Bindings = []tool.Binding{b}
		}},
		{"different account", "lead_tool_account_mismatch", func(f *toolBindingsFile) {
			b := binding
			b.PlatformID = strings.Repeat("0", 32)
			if b.PlatformID == binding.PlatformID {
				b.PlatformID = strings.Repeat("1", 32)
			}
			f.Bindings = []tool.Binding{b}
		}},
		{"different generation", "lead_tool_account_mismatch", func(f *toolBindingsFile) {
			b := binding
			b.PlatformGeneration = strings.Repeat("e", 32)
			f.Bindings = []tool.Binding{b}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := toolBindingsFile{Version: 2, RoomIdentity: room.RoomIdentity, Revision: 1, TargetRevisions: map[string]uint64{}, Bindings: []tool.Binding{}, Disabled: []tool.Binding{}}
			tc.change(&f)
			for _, b := range append(append([]tool.Binding{}, f.Bindings...), f.Disabled...) {
				f.TargetRevisions[toolBindingKey(b)] = 1
			}
			path := m.toolBindingsPath(room.RoomIdentity)
			if err := m.store.save(path, f, 1<<20); err != nil {
				t.Fatal(err)
			}
			before, _ := os.ReadFile(path)
			m.mu.Lock()
			got := m.collaborationLeadToolReasonLocked(d)
			m.mu.Unlock()
			after, _ := os.ReadFile(path)
			if got != tc.want || !bytes.Equal(before, after) {
				t.Fatalf("read changed authorization or classification: %q != %q", got, tc.want)
			}
		})
	}
}
