package room

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// Real Chromium and the actual embedded application/HTTP stores. Only the
// native accounts and model runtime are controlled fixtures.
func TestAccountExtensionBrowserAndCandidateCLI(t *testing.T) {
	if os.Getenv("TEAMX_ACCOUNT_BROWSER") != "1" {
		t.Skip("optional Chromium account extension acceptance")
	}
	candidate := os.Getenv("TEAMX_ACCOUNT_CLI")
	if candidate == "" {
		t.Fatal("TEAMX_ACCOUNT_CLI must name the built controlled candidate")
	}
	t.Setenv("USER", humanCaller.ID)
	for _, width := range []int{1440, 390} {
		t.Run(stringWidth(width), func(t *testing.T) {
			f := newAccountExtensionFixture(t, "controlled", nil)
			server := browserTestServer(t, f.m)
			defer server.Close()
			f.m.config.endpoint = server.URL
			ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
			defer cancel()
			args, _ := json.Marshal(struct {
				Width   int           `json:"width"`
				Members []MemberState `json:"members"`
				Output  string        `json:"output"`
			}{width, f.members, os.Getenv("TEAMX_ACCOUNT_OUTPUT")})
			out, err := exec.CommandContext(ctx, "node", "testdata/account_platform_browser.mjs", server.URL, string(args)).CombinedOutput()
			if err != nil {
				t.Fatalf("browser: %v\n%s", err, out)
			}
			t.Log(string(out))
			file, err := f.m.platforms.Load()
			if err != nil || len(file.Platforms) != 2 {
				t.Fatal(file, err)
			}
			for i, c := range file.Platforms {
				var stdout, stderr bytes.Buffer
				token, revoke, err := f.m.config.access.issueExecution(executionBinding{ServiceInfo: f.svc.info, Caller: agentCaller(f.members[i].AgentID, f.members[i].MembershipID)})
				if err != nil {
					t.Fatal(err)
				}
				defer revoke()
				command := exec.CommandContext(ctx, candidate, "tools", "run", c.ToolEntryID, "read", "--limit", "2")
				for _, value := range os.Environ() {
					key, _, _ := strings.Cut(value, "=")
					if !privateRoomAccessEnv(key) {
						command.Env = append(command.Env, value)
					}
				}
				command.Env = append(command.Env, "TEAMX_EXECUTION_TOKEN="+token)
				env := cliToolEnv(server.URL, f.svc, f.members[i])
				for _, key := range []string{"TEAMX_ENDPOINT", "TEAMX_ROOM_ID", "TEAMX_ROOM_INSTANCE", "TEAMX_SERVICE_EPOCH", "TEAMX_AGENT_ID", "TEAMX_MEMBERSHIP_ID"} {
					command.Env = append(command.Env, key+"="+env(key))
				}
				command.Stdout, command.Stderr = &stdout, &stderr
				if err := command.Run(); err != nil || !strings.Contains(stdout.String(), c.CLIProfile.Profile+"/one") {
					t.Fatal(err, stdout.String(), stderr.String())
				}
			}
		})
	}
}
func stringWidth(width int) string {
	if width < 640 {
		return "phone"
	}
	return "desktop"
}

func TestNotificationExtensionBrowser(t *testing.T) {
	if os.Getenv("TEAMX_NOTIFICATION_EXTENSION_BROWSER") != "1" {
		t.Skip("optional Chromium notification extension acceptance")
	}
	t.Setenv("USER", humanCaller.ID)
	for _, width := range []int{1440, 390} {
		t.Run(stringWidth(width), func(t *testing.T) {
			f := newAccountExtensionFixture(t, "controlled", nil)
			if err := f.m.startPlatformNotifications(); err != nil {
				t.Fatal(err)
			}
			server := browserTestServer(t, f.m)
			defer server.Close()
			f.m.config.endpoint = server.URL
			ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
			defer cancel()
			args, _ := json.Marshal(struct {
				Width         int           `json:"width"`
				Members       []MemberState `json:"members"`
				Output        string        `json:"output"`
				Notifications bool          `json:"notifications"`
			}{width, f.members, os.Getenv("TEAMX_ACCOUNT_OUTPUT"), true})
			out, err := exec.CommandContext(ctx, "node", "testdata/account_platform_browser.mjs", server.URL, string(args)).CombinedOutput()
			if err != nil {
				t.Fatalf("browser: %v\n%s", err, out)
			}
			t.Log(string(out))
			f.m.mu.Lock()
			states := f.m.notifications.StatesLocked(f.room.RoomIdentity)
			f.m.mu.Unlock()
			if len(states) != 2 {
				t.Fatal("browser did not create both subscriptions", len(states))
			}
			for _, state := range states {
				key := state.Metadata().Key
				waitAccountNotification(t, func() bool { s := f.notificationState(t, key.SubscriptionID); return s.Cursor == 1 && s.Pending == nil })
				s := f.notificationState(t, key.SubscriptionID)
				p := inboxRoutingPreview(t, f.svc, subscriptionMember(s.Metadata()))
				if p.SnapshotSeq != 1 {
					t.Fatal("browser source did not reach durable Inbox", p)
				}
			}
		})
	}
}
