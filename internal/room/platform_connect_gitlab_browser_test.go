//go:build e2e

package room

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Chromium and TeamX HTTP/CLI are real; GitLab OAuth is simulated. Real remote
// authorization and model continuation have separate operator-driven evidence.
func TestGitLabConnectConversationBrowser(t *testing.T) {
	gitlabConnectConversationBrowser(t, connectFixture, false)
}
func TestDefaultAssistantGitLabConnectConversationBrowser(t *testing.T) {
	gitlabConnectConversationBrowser(t, assistantConnectFixture, false)
}
func TestGitLabConnectFirstApplicationConversationBrowser(t *testing.T) {
	gitlabConnectConversationBrowser(t, assistantConnectFixture, true)
}
func TestGitLabConnectSamePageConversationBrowser(t *testing.T) {
	gitlabConnectConversationBrowser(t, connectFixture, false, true)
}
func gitlabConnectConversationBrowser(t *testing.T, fixture platformConnectionFixture, firstApplication bool, samePage ...bool) {
	if os.Getenv("TEAMX_CONNECT_BROWSER") != "1" {
		t.Skip("optional local Chromium acceptance")
	}
	t.Setenv("USER", humanCaller.ID)
	g, svc, member, req := gitlabConnectFixtureFor(t, fixture)
	origin := req.Input.Origin
	m := g.h.m
	server := browserTestServer(t, m)
	defer server.Close()
	m.config.endpoint = server.URL
	m.mu.Lock()
	file, _ := m.platforms.Load()
	file.OAuthApplications[0].RedirectURI = server.URL + gitlabCallbackPath
	if firstApplication {
		file.OAuthApplications = nil
		req.Input.ApplicationID = ""
		req.Input.Origin = ""
		original := m.platformHTTP
		m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path != "/api/v4/user/applications" {
				return original.RoundTrip(r)
			}
			body := fmt.Sprintf(`[{"id":41,"application_id":"private-client-id","application_name":"TeamX fixture","callback_url":%q,"confidential":true}]`, m.config.endpoint+gitlabCallbackPath)
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
		})
	}
	err := m.store.save(m.platformsPathForTest(), file, 2<<20)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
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
	start := exec.Command(binary, "platforms", "connect", "start", "--provider", "gitlab", "--name", req.Input.Name, "--origin", req.Input.Origin, "--application-id", req.Input.ApplicationID, "--account-username", "tester", "--operation-id", req.OperationID, "--source-seq", "1", "--message", "请在下方卡片授权 **GitLab**，完成后我会继续配置。", "--notify", "inbox")
	start.Env = cliEnv
	if out, err := start.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	browser := exec.CommandContext(ctx, "node", "testdata/platform_connect_gitlab_browser.cjs", server.URL, req.OperationID, req.RoomInstance, origin, fmt.Sprint(firstApplication), fmt.Sprint(len(samePage) > 0 && samePage[0]))
	browser.Env = os.Environ()
	if out, err := browser.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	} else {
		t.Log(string(out))
	}
	var done platformConnectOperation
	response := platformOnboardingHTTP(t, m, "/v1/platforms/connect/status", connectObservation(req), token)
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &done) != nil {
		t.Fatal(response.Code, response.Body.String())
	}
	if done.Status != "completed" || g.posts.Load() != 1 || connectOperationOrigin(done) != origin || firstApplication && done.Input.Origin != "" {
		t.Fatal(done)
	}
	if n := waitConnectDelivery(t, m, done.ID); n.Event.EventType != "operation_completed" {
		t.Fatal(n)
	}
}
