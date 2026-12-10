package room

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// This incremental browser scenario covers only the toolbar, progress row,
// picker and task-copy changes, without rerunning the full collaboration flow.
func TestCollaborationUIRefinementBrowser(t *testing.T) {
	if os.Getenv("TEAMX_COLLABORATION_UI_BROWSER") != "1" {
		t.Skip("optional Chromium collaboration refinement acceptance")
	}
	m, req, facts, _ := dispatchFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
	facts.mu.Lock()
	for i := range facts.tasks {
		facts.tasks[i].Title = []string{"团队协作看板", "后端实现", "前端实现", "验收测试与发布"}[i]
	}
	dependency := facts.tasks[2].Ref
	facts.tasks[3].Relations = append(facts.tasks[3].Relations, taskapi.Relation{Kind: "blocked_by", Target: &dependency, State: taskapi.Open})
	facts.mu.Unlock()
	m.defaultRuntime = m.teams["software-development"].Runtime
	direct := createDirectConversation(t, m, directSelection("refinement-private"))
	openRoomOK(t, m, direct, "refinement-open-private")
	server := browserTestServer(t, m)
	dispatchControl(t, m, req, "dispatch", "refinement-dispatch", 0)
	waitDispatch(t, m, req, func(j collaborationJournal) bool { return len(j.Assignments) == 2 })
	raw, _ := json.Marshal(map[string]any{"room": req.RoomIdentity, "direct": direct.RoomIdentity})
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "testdata/collaboration_ui_refinement_browser.cjs", server.URL, string(raw))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("refinement Chromium: %v\n%s", err, out)
	} else {
		t.Log(string(out))
	}
}
