//go:build e2e

package room

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Real Chromium, actual TeamX HTTP/CLI, synthetic official CLI. This does not
// stand in for authorization against Feishu or a real model/Agent turn.
func TestPlatformConnectConversationBrowser(t *testing.T) {
	platformConnectionBrowser(t, false)
}

func TestDefaultAssistantPlatformConnectionBrowser(t *testing.T) {
	platformConnectionBrowser(t, true)
}

func TestPlatformConnectSamePageConversationBrowser(t *testing.T) {
	platformConnectionBrowser(t, false, true)
}
func platformConnectionBrowser(t *testing.T, assistant bool, samePage ...bool) {
	t.Helper()
	if os.Getenv("TEAMX_CONNECT_BROWSER") != "1" {
		t.Skip("optional local Chromium acceptance")
	}
	t.Setenv("USER", humanCaller.ID)
	fixture := connectFixture
	if assistant {
		fixture = assistantConnectFixture
	}
	m, svc, member, req := fixture(t)
	var other roomSummary
	if assistant {
		other = createDirectConversation(t, m, directSelection("connect-other"))
	} else {
		other = managerCreate(t, m, "connect-other")
	}
	m.mu.Lock()
	for i := range m.index.Rooms {
		if m.index.Rooms[i].RoomInstance == req.RoomInstance {
			m.index.Rooms[i].Name = "Connect origin"
		}
		if m.index.Rooms[i].RoomInstance == other.RoomInstance {
			m.index.Rooms[i].Name = "Connect other"
		}
	}
	m.mu.Unlock()
	eventLiveService(t, &eventHarness{m: m, room: other})
	bin, dir := roomSetupFixture(t, "block")
	t.Setenv("PATH", filepath.Dir(bin)+string(os.PathListSeparator)+os.Getenv("PATH"))
	server := browserTestServer(t, m)
	defer server.Close()
	m.config.endpoint = server.URL
	binary := productionFixtureCLI(t)
	env := cliToolEnv(server.URL, svc, member)
	token, revoke, tokenErr := m.config.access.issueExecution(executionBinding{ServiceInfo: svc.info, Caller: req.Caller})
	if tokenErr != nil {
		t.Fatal(tokenErr)
	}
	defer revoke()
	cliEnv := append(os.Environ(), "TEAMX_EXECUTION_TOKEN="+token)
	for _, key := range []string{"TEAMX_ENDPOINT", "TEAMX_ROOM_ID", "TEAMX_ROOM_INSTANCE", "TEAMX_SERVICE_EPOCH", "TEAMX_AGENT_ID", "TEAMX_MEMBERSHIP_ID"} {
		cliEnv = append(cliEnv, key+"="+env(key))
	}
	// The standalone binary serves its embedded workflow with no source checkout,
	// saved connection or tool binding in this temporary data directory.
	skill := exec.Command(binary, "platforms", "skill")
	skill.Dir, skill.Env = t.TempDir(), cliEnv
	if out, err := skill.CombinedOutput(); err != nil || !strings.Contains(string(out), "Connect platforms") {
		t.Fatal("standalone Skill discovery", err)
	}
	start := exec.Command(binary, "platforms", "connect", "start", "--provider", "lark", "--name", req.Input.Name, "--operation-id", req.OperationID, "--source-seq", "1", "--message", "请在下方卡片连接 **飞书**，完成后我会继续配置。")
	start.Env = cliEnv
	if out, err := start.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	// A genuine CLI waiter is running throughout browser configuration/authorization.
	waitCtx, stopWait := context.WithCancel(context.Background())
	defer stopWait()
	wait := exec.CommandContext(waitCtx, binary, "platforms", "connect", "wait", "--operation-id", req.OperationID, "--timeout", "2m")
	wait.Env = cliEnv
	if err := wait.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { stopWait(); _ = wait.Wait() }()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	browser := exec.CommandContext(ctx, "node", "testdata/platform_connect_browser.cjs", server.URL, dir, req.OperationID, req.RoomInstance, other.RoomInstance, fmt.Sprint(len(samePage) > 0 && samePage[0]))
	browser.Env = os.Environ()
	out, err := browser.CombinedOutput()
	if err != nil {
		t.Fatalf("browser: %v\n%s", err, out)
	}
	t.Log(strings.TrimSpace(string(out)))
	var done platformConnectOperation
	response := platformOnboardingHTTP(t, m, "/v1/platforms/connect/status", connectObservation(req), token)
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &done) != nil {
		t.Fatal(response.Code, response.Body.String())
	}
	if done.Status != "completed" || done.Connection.Status != "connected" {
		t.Fatal(done)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "calls"))
	if strings.Count(string(calls), `"init", "--new"`) != 1 {
		t.Fatal("repeated application setup")
	}
	m.mu.Lock()
	bindings, err := m.readToolBindingsLocked(req.RoomIdentity)
	m.mu.Unlock()
	if err != nil || len(bindings.Bindings) != 0 {
		t.Fatal("connection enabled platform tools", err)
	}
}
