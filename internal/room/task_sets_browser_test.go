//go:build e2e

package room

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/go-aie/teamx/internal/app/localtasks"
	"github.com/go-aie/teamx/internal/app/platforms"
)

func TestTaskSetsBrowser(t *testing.T) {
	if os.Getenv("TEAMX_TASK_SETS_BROWSER") != "1" {
		t.Skip("optional task set Chromium acceptance")
	}
	t.Setenv("USER", humanCaller.ID)
	catalog, err := platforms.NewCatalog()
	if err != nil {
		t.Fatal(err)
	}
	m := testManagerWithCatalog(t, t.TempDir(), managerTestProfiles(t), catalog)
	m.config = serviceConfig{endpoint: "http://127.0.0.1:1", cliPath: os.Args[0], unifiedInputs: true}
	m.factory = controlledActivationFactory(nil, nil)
	source := managerCreateWithMembers(t, m, "draft", 1)
	// Mirror the package paths in the same conversation, with a distinct README.
	saved, _ := readManagedRoom(t, m, source)
	for _, path := range []string{"README.md", "tasks/003-verify.md", "assets/export-flow.png"} {
		data, err := os.ReadFile(filepath.Join("../../docs/examples/export", path))
		if err != nil {
			t.Fatal(err)
		}
		if path == "README.md" {
			data = bytes.Replace(data, []byte("导出筛选结果"), []byte("Workspace 版本"), 1)
		}
		writeFileFixture(t, filepath.Join(m.roomDir(source.RoomID), saved.Members[0].Workspace, path), data)
	}
	svc := openRoomOK(t, m, source, "open")
	managedPost(t, m, svc, "draft-here")
	server := browserTestServer(t, m)
	cmd := exec.CommandContext(t.Context(), "node", "testdata/task_sets_browser.cjs", server.URL, source.RoomInstance)
	caller := agentCallerIdentity(MemberIdentity{RoomIdentity: source.RoomIdentity, AgentID: saved.Members[0].AgentID, MembershipID: saved.Members[0].MembershipID})
	token, release, err := m.config.access.issueExecution(executionBinding{ServiceInfo: svc.info, Caller: caller})
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	req, err := json.Marshal(taskSetRequest{ServiceInfo: svc.info, Caller: caller, Action: "create", SourceSeq: 1})
	if err != nil {
		t.Fatal(err)
	}
	cmd.Env = append(os.Environ(), "TEAMX_EXECUTION_TOKEN="+token, "DRAFT_REQUEST="+string(req))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
}

func TestBuiltinStartupBrowser(t *testing.T) {
	if os.Getenv("TEAMX_TASK_SETS_BROWSER") != "1" {
		t.Skip("optional task set Chromium acceptance")
	}
	t.Setenv("USER", humanCaller.ID)
	m, in, _, code := builtinRoomFixture(t)
	server := browserTestServer(t, m)
	zip := exec.CommandContext(t.Context(), "zip", "-q", "-r", "-", "README.md", "tasks", "assets")
	zip.Dir = "../../docs/examples/export"
	data, err := zip.Output()
	if err != nil {
		t.Fatal(err)
	}
	p, err := localtasks.ParseZIP(data)
	if err != nil {
		t.Fatal(err)
	}
	owner := localtasks.Owner{RoomIdentity: in.Source, Human: in.Caller.ID, Space: m.collaborationSpaceID()}
	origin := localtasks.DraftOrigin{SourceSeq: in.SourceSeq, AgentID: code.env("TEAMX_AGENT_ID"), MembershipID: code.env("TEAMX_MEMBERSHIP_ID")}
	if _, err := m.taskSets.CreateDraft(owner, origin, "export", p); err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "node", "testdata/task_sets_browser.cjs", server.URL, in.Source.RoomInstance, in.Root.Instance+"/"+in.Root.Scope)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Chromium: %v\n%s", err, output)
	} else {
		t.Log(string(output))
	}
}

func TestTaskLinkBrowser(t *testing.T) {
	if os.Getenv("TEAMX_TASK_SETS_BROWSER") != "1" {
		t.Skip("optional task link Chromium acceptance")
	}
	t.Setenv("USER", humanCaller.ID)
	m, req, _ := collaborationMembersFixture(t)
	server := browserTestServer(t, m)
	cmd := exec.CommandContext(t.Context(), "node", "testdata/task_link_browser.cjs", server.URL, req.Source.RoomInstance, req.Root.Instance+"/fixture/repo/issues/1")
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, output)
	}
}

func TestTaskPlanFeedbackBrowser(t *testing.T) {
	if os.Getenv("TEAMX_TASK_SETS_BROWSER") != "1" {
		t.Skip("optional private plan feedback Chromium acceptance")
	}
	t.Setenv("USER", humanCaller.ID)
	catalog, err := platforms.NewCatalog()
	if err != nil {
		t.Fatal(err)
	}
	m := testManagerWithCatalog(t, t.TempDir(), managerTestProfiles(t), catalog)
	m.config = serviceConfig{endpoint: "http://127.0.0.1:1", cliPath: os.Args[0], unifiedInputs: true}
	m.factory = controlledActivationFactory(nil, nil)
	m.defaultRuntime = testTeamDefinition(t).Runtime
	ensureAssistant(t, m)
	source := assistantSummary(t, m)
	server := browserTestServer(t, m)
	svc := openRoomOK(t, m, source, "open")
	state, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	member := state.Members[0]
	if _, err := svc.control(t.Context(), apiRequest{AgentID: member.AgentID, MembershipID: member.MembershipID}, "pause"); err != nil {
		t.Fatal(err)
	}
	caller := agentCaller(member.AgentID, member.MembershipID)
	token, release, err := m.config.access.issueExecution(executionBinding{ServiceInfo: svc.info, Caller: caller})
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	managedPost(t, m, svc, "新建导出计划")
	req, err := json.Marshal(taskSetRequest{ServiceInfo: svc.info, Caller: caller})
	if err != nil {
		t.Fatal(err)
	}
	defer svc.planCopies.begin(t.Context(), 2, 4)()
	cmd := exec.CommandContext(t.Context(), "node", "testdata/task_sets_browser.cjs", server.URL, source.RoomInstance, "feedback")
	cmd.Env = append(os.Environ(), "TEAMX_EXECUTION_TOKEN="+token, "DRAFT_REQUEST="+string(req))
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
