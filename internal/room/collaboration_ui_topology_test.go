package room

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestCollaborationUITopologyBrowser(t *testing.T) {
	testCollaborationGraphBrowser(t, "testdata/collaboration_ui_topology_browser.cjs")
}

func TestCollaborationUICancelledTasksBrowser(t *testing.T) {
	testCollaborationGraphBrowser(t, "testdata/collaboration_cancelled_browser.cjs")
}

func testCollaborationGraphBrowser(t *testing.T, script string) {
	t.Helper()
	if os.Getenv("TEAMX_COLLABORATION_UI_BROWSER") != "1" {
		t.Skip("optional Chromium topology acceptance")
	}
	m, req, facts, _ := dispatchFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error { <-ctx.Done(); return ctx.Err() })
	facts.mu.Lock()
	for i := range facts.tasks {
		facts.tasks[i].Title = []string{"协作依赖范围", "后端实现", "前端实现", "集成验证"}[i]
	}
	facts.mu.Unlock()
	m.defaultRuntime = m.teams["software-development"].Runtime
	server := browserTestServer(t, m)
	dispatchControl(t, m, req, "dispatch", "p4-dispatch", 0)
	waitDispatch(t, m, req, func(j collaborationJournal) bool { return len(j.Assignments) == 2 })
	raw, _ := json.Marshal(req.RoomIdentity)
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", script, server.URL, string(raw))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("P4 Chromium: %v\n%s", err, out)
	} else {
		t.Log(string(out))
	}
}
