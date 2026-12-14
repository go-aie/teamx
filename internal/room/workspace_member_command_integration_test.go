//go:build integration || e2e

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/execution/command"
)

func TestScionRestrictedMemberWorkspaceTool(t *testing.T) {
	m, room, c, fixture := restrictedWorkspaceFixture(t)
	// The component executable reports the actual cwd; real SRT is tested separately.
	path := filepath.Join(fixture, "scn")
	data, _ := os.ReadFile(path)
	data = bytes.Replace(data, []byte("assert args[0]=='clone'"), []byte("if args==['--json','status']:print(json.dumps({'cwd':os.getcwd()}));sys.exit()\nassert args[0]=='clone'"), 1)
	if err := os.WriteFile(path, data, 0700); err != nil {
		t.Fatal(err)
	}
	status := queryWorkspace(t, m, room, "")
	if !status.ManagedRepositories || !slices.Equal(status.RepositoryKinds, []string{"scion"}) || status.ScionWorkspaceOffer == nil {
		t.Fatal("candidate product entry missing", status)
	}
	git := scionWorkspaceRequest(m, room, c)
	git.Target.Repository.Kind = "git"
	if w := managerHTTP(m, "/v1/workspace/apply", git); w.Code == 200 {
		t.Fatal("candidate opened Git")
	}
	req := scionWorkspaceRequest(m, room, c)
	applyWorkspace(t, m, req)
	if op := awaitWorkspace(t, m); op.Status != "completed" {
		t.Fatal(op)
	}
	saved, _ := readManagedRoom(t, m, room)
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	client, endpoint := toolPipeServer(t, m)
	var calls []command.Request
	m.config.workspaceCommands = func(dir string) command.Run {
		return func(ctx context.Context, r command.Request) command.Result {
			if r.Directory != dir || !slices.Contains(r.WritePaths, dir) {
				t.Error("member cwd missing", r.Directory)
			}
			for _, grant := range r.WritePaths {
				if grant != dir && filepath.Dir(grant) != m.config.platformTempRoot {
					t.Error("non-member directory granted", grant)
				}
			}
			calls = append(calls, r)
			return scionFixtureCommand(ctx, r)
		}
	}
	run := func(member managedMember, args ...string) (string, error) {
		t.Helper()
		var out, diagnostic bytes.Buffer
		env := cliToolEnv(endpoint, svc, MemberState{AgentID: member.AgentID, MembershipID: member.MembershipID})
		err := runToolsWithClient(t.Context(), append([]string{"run", c.ToolEntryID}, args...), bytes.NewReader(nil), &out, &diagnostic, env, client)
		// The streamed exit packet can reach the client before the HTTP
		// handler finishes its deferred cleanup. Join the original receipts
		// without canceling them before asserting the in-flight table is empty.
		settled, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if waitErr := platforms.WaitCalls(settled, m.platformCalls.Pending(func(call *platformCall) bool { return call.owner == room.RoomIdentity })); waitErr != nil {
			t.Fatal("tool handler did not settle", waitErr)
		}
		return out.String() + diagnostic.String(), err
	}
	if _, err := run(saved.Members[0], "--json", "status"); err == nil {
		t.Fatal("clone implicitly granted tool")
	}
	revision := uint64(0)
	for _, member := range saved.Members {
		f := bindCLITool(t, m, room.RoomIdentity, MemberState{AgentID: member.AgentID, MembershipID: member.MembershipID}, c, "scion", revision)
		revision = f.Revision
		out, err := run(member, "--json", "status")
		var result struct{ Cwd string }
		expected, _ := filepath.EvalSymlinks(filepath.Join(m.roomDir(room.RoomID), member.Workspace))
		if err != nil || json.Unmarshal([]byte(out), &result) != nil || result.Cwd != expected {
			t.Fatal("member tool did not reach its own copy", out, err)
		}
	}
	before := len(calls)
	if out, err := run(saved.Members[0], "--", "status"); err == nil {
		t.Fatal("extra separator was admitted", out)
	} else if message := out + err.Error(); !strings.Contains(message, "without an extra -- separator") || strings.Contains(message, "Outcome may be uncertain") {
		t.Fatal("local argument rejection lost its actionable diagnosis", message)
	}
	for _, args := range [][]string{{"-C", "../other", "status"}, {"clone", "https://scion.invalid/other", "other"}, {"import", "other"}, {"login"}} {
		if out, err := run(saved.Members[0], args...); err == nil {
			t.Fatal("unmanaged command admitted", args, out)
		}
	}
	if len(calls) != before {
		t.Fatal("rejected command reached backend")
	}
	// Metadata changed by a member cannot silently redirect its managed copy.
	statePath := filepath.Join(m.roomDir(room.RoomID), saved.Members[0].Workspace, ".scion/state.json")
	state, _ := os.ReadFile(statePath)
	if err := os.WriteFile(statePath, bytes.ReplaceAll(state, []byte("demo/teamx-demo"), []byte("other/repo")), 0600); err != nil {
		t.Fatal(err)
	}
	if out, err := run(saved.Members[0], "--json", "status"); err == nil || !strings.Contains(out, "isolation") || len(calls) != before {
		t.Fatal("changed repository identity accepted", out, err)
	}
	if m.platformCalls.Len() != 0 {
		t.Fatal("call retained after settled rejection")
	}
	m.config.workspaceCommands = nil
	if out, err := run(saved.Members[1], "status"); err == nil {
		t.Fatal("missing candidate backend fell back to native", out)
	}
	if status := queryWorkspace(t, m, room, ""); status.ManagedRepositories || len(status.RepositoryKinds) != 0 {
		t.Fatal("ordinary restricted deployment advertised repositories")
	}
}
