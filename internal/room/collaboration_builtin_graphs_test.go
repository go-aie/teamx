//go:build integration

package room

import (
	"encoding/json"
	"maps"
	"os"
	"slices"
	"testing"

	"github.com/go-aie/teamx/internal/app/localtasks"
)

// P2.4f v3 task identities and direct dependencies. Use synthetic content
// and keep the original graphs, including unrelated terminal tasks.
func TestBuiltinPlanGraphStartup(t *testing.T) {
	data, err := os.ReadFile("testdata/builtin_plan_graphs.json")
	if err != nil {
		t.Fatal(err)
	}
	var graphs map[string]map[string][]string
	if err = json.Unmarshal(data, &graphs); err != nil || len(graphs) != 5 {
		t.Fatal("missing graphs", err)
	}
	for _, name := range slices.Sorted(maps.Keys(graphs)) {
		t.Run(name, func(t *testing.T) {
			m, in, _, code := builtinRoomFixture(t)
			plan := localtasks.Plan{Document: localtasks.Document{Title: "CSV"}}
			graph := graphs[name]
			for _, id := range slices.Sorted(maps.Keys(graph)) {
				plan.Tasks = append(plan.Tasks, localtasks.PlanTask{Key: id, DependsOn: graph[id], Document: localtasks.Document{Title: id, Body: id}})
			}
			svc := mustSourceService(t, m, in.Source)
			q := taskSetRequest{ServiceInfo: svc.info, Caller: in.Caller, Action: "create", Change: localtasks.Change{Operation: "draft"}}
			switch name {
			case "natural-1-v3": // Manual form
				q.Plan = &plan
			case "natural-2-v3": // ZIP import
				pkg, err := plan.Package()
				if err != nil {
					t.Fatal(err)
				}
				q.ZIP, err = pkg.ZIP()
				if err != nil {
					t.Fatal(err)
				}
			default:
				q.Caller = agentCaller(code.env("TEAMX_AGENT_ID"), code.env("TEAMX_MEMBERSHIP_ID"))
				q.Plan = &plan
				q.SourceSeq = in.SourceSeq
			}
			var draft localtasks.Summary
			w := managerHTTP(m, taskSetsPath, q)
			if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &draft) != nil || draft.Count != len(graph) {
				t.Fatal("draft", w.Code, w.Body.String())
			}
			input := collaborationSelection{SourceSeq: in.SourceSeq, TaskSet: draft.ID, TaskVersion: draft.Version, RepositoryURL: in.Root.Instance + "/" + in.Root.Scope, TargetBranch: "main"}
			req := collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: in.Caller, OperationID: in.CreateID, Input: &input}
			post := func(action string) collaborationStartup {
				t.Helper()
				w := managerHTTP(m, "/v1/collaboration/"+action, req)
				var card collaborationStartup
				if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &card) != nil {
					t.Fatal(action, w.Code, w.Body.String())
				}
				return card
			}
			card := post("startup")
			expected := localtasks.IntegrationID
			if name == "natural-3-v3" {
				expected = "release"
			}
			if card.Selection.Integration.NativeID != expected || card.Status != "waiting" {
				t.Fatal("wrong preview", card.Selection.Integration)
			}
			req.Input = nil
			req.Version = card.Version
			req.TargetBranch = "main"
			receipt := post("startup-confirm")
			if receipt.Launch == nil || receipt.Launch.Room == nil {
				t.Fatal("not started", receipt.Status)
			}
			id := receipt.Launch.Room.RoomIdentity
			waitDispatch(t, m, collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: id, ServiceEpoch: m.epoch}, Caller: in.Caller}, func(j collaborationJournal) bool { return len(j.Assignments) > 0 })
			v, err := m.conversationTasks(t.Context(), collaborationUIRequest{TaskSource: &in.Source, collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: id, Caller: in.Caller, ServiceEpoch: m.epoch}})
			if err != nil || v.Publication == nil || v.Publication.Digest != draft.Digest || v.Total != len(graph) {
				t.Fatal("progress", v.Total, err)
			}
			t.Log("dispatched", v.Total, "plan tasks, final", expected)
		})
	}
}
