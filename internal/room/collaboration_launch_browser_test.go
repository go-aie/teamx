//go:build e2e

package room

import (
	"bytes"
	"context"
	"encoding/json"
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
			m, _, _, dir := collaborationExecutionFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, nil)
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
			raw, _ := json.Marshal(source)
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
