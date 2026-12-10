//go:build e2e

package room

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestCollaborationDeletionBrowser(t *testing.T) {
	if os.Getenv("TEAMX_COLLABORATION_DELETION_BROWSER") != "1" {
		t.Skip("optional Chromium P2 end/delete acceptance")
	}
	t.Setenv("USER", humanCaller.ID)
	for _, width := range []string{"1440", "390"} {
		t.Run(width, func(t *testing.T) {
			entered, settle := make(chan struct{}), make(chan struct{})
			release := sync.OnceFunc(func() { close(settle) })
			defer release()
			m, room, start, native := collaborationExecutionFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error {
				close(entered)
				<-ctx.Done()
				<-settle
				return ctx.Err()
			}, nil)
			collaborationExecutionOperation(t, m, "start", start)
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				t.Fatal("worker did not start")
			}
			m.mu.Lock()
			e, _ := m.workspaceRoom(room.RoomIdentity)
			c, err := m.readWorkspaceRoomConfig(e)
			m.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			server := browserTestServer(t, m, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/__lifecycle/release" {
					release()
					w.WriteHeader(http.StatusNoContent)
					return
				}
				m.ServeHTTP(w, r)
			}))
			fixture, _ := json.Marshal(map[string]any{"target": room.RoomIdentity, "source": c.Collaboration.Definition.Source})
			ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, "node", "testdata/collaboration_deletion_browser.cjs", server.URL, string(fixture), width)
			output, err := cmd.CombinedOutput()
			if err != nil {
				m.mu.Lock()
				entry, _ := m.workspaceRoom(room.RoomIdentity)
				control, _ := m.loadCollaborationControl(room.RoomIdentity)
				m.mu.Unlock()
				t.Fatalf("Chromium P2: %v\n%s\nentry=%+v control=%+v", err, output, entry.roomSummary, control)
			}
			t.Log(string(output))
			if failed := awaitDeletion(t, m, room); failed != nil {
				t.Fatal(failed)
			}
			d := savedCollaborationDeletion(t, m, room.RoomIdentity)
			if d.DeletedAt.IsZero() {
				t.Fatal("browser lacked final evidence")
			}
			calls, _ := os.ReadFile(filepath.Join(native, "task-calls"))
			if strings.Count(string(calls), `"claim", "release"`) != 1 {
				t.Fatal("browser deletion did not release exactly once", string(calls))
			}
		})
	}
}
