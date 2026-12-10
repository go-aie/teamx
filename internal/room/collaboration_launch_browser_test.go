//go:build e2e

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestCollaborationLaunchBrowser(t *testing.T) {
	out := os.Getenv("TEAMX_COLLABORATION_LAUNCH_BROWSER_OUTPUT")
	if out == "" {
		t.Skip("opt-in Chromium launch/recovery acceptance")
	}
	if !filepath.IsAbs(out) {
		t.Fatal("fresh absolute browser output required")
	}
	if err := os.Mkdir(out, 0700); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"ok", "empty"} {
		t.Run(mode, func(t *testing.T) {
			m, existing, _, dir := collaborationExecutionFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, nil)
			var source RoomIdentity
			for _, e := range m.index.Rooms {
				if !e.Selection.Collaboration {
					source = e.RoomIdentity
				}
			}
			m.defaultRuntime = m.teams["software-development"].Runtime
			m.teams = map[string]teamDefinition{}
			m.publishRoomsCatalogLocked()
			// The execution fixture has its own branch listing. Explicitly make that
			// listing empty while leaving the nonempty default_branch metadata intact.
			bin := filepath.Join(dir, "scn")
			data, err := os.ReadFile(bin)
			if err != nil {
				t.Fatal(err)
			}
			data = bytes.Replace(data, []byte("if args[-2:]==['branch','ls']:\n"), []byte("if args[-2:]==['branch','ls']:\n if open(root+'/mode').read()=='empty':\n  print(json.dumps(dict(schema='scion.cli.branches/v1',repo='fixture/repo',branches=[])));sys.exit()\n"), 1)
			if err := os.WriteFile(bin, data, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "mode"), []byte(mode), 0600); err != nil {
				t.Fatal(err)
			}
			server := browserTestServer(t, m)
			request := collaborationBrowserLaunchRequest(t, m, source, existing.RoomIdentity, "协作链路验收 "+mode, "browser-conversation-launch-"+mode)
			if mode == "empty" {
				m.mu.Lock()
				before := len(m.index.Rooms)
				m.mu.Unlock()
				clones, _ := os.ReadFile(filepath.Join(dir, "clones"))
				claims, _ := os.ReadFile(filepath.Join(dir, "task-calls"))
				_, launchErr := m.collaborationConversation(t.Context(), request, "launch")
				var blocked *collaborationRepositoryPreflightError
				if !errors.As(launchErr, &blocked) {
					t.Fatal("empty repository did not block launch", launchErr)
				}
				m.mu.Lock()
				after := len(m.index.Rooms)
				m.mu.Unlock()
				afterClones, _ := os.ReadFile(filepath.Join(dir, "clones"))
				afterClaims, _ := os.ReadFile(filepath.Join(dir, "task-calls"))
				if before != after || !bytes.Equal(clones, afterClones) || !bytes.Equal(claims, afterClaims) {
					t.Fatal("blocked launch created effects")
				}
				// Only the test explicitly establishes the synthetic baseline.
				if err := os.WriteFile(filepath.Join(dir, "mode"), []byte("ok"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			fixture := collaborationBrowserLaunched(t, m, request)
			fixture["empty_checked"] = mode == "empty"
			raw, _ := json.Marshal(fixture)
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
			defer cancel()
			cmd := exec.CommandContext(ctx, "node", "testdata/collaboration_launch_browser.cjs", server.URL, string(raw), dir, filepath.Join(out, mode), mode)
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("browser: %v\n%s", err, output)
			} else {
				t.Log(string(output))
			}
		})
	}
}
