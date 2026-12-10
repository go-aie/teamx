//go:build linux && integration

package room

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/execution/command"
)

func TestScionWorkspaceSRTPreparation(t *testing.T) { scionCommandAcceptance(t, false, true) }

func scionWorkspaceSRTWorkflow(t *testing.T, m *roomManager, room roomSummary, c managedPlatform, fixture string) {
	write := func(name, value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(fixture, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("workspace-nonempty", "1")
	write("fail-clone", "1")
	req := scionWorkspaceRequest(m, room, c)
	req.Target.Repository.URL = c.URL + "/user/fixture/repo"
	req.Target.Binding.Project = "user/fixture/repo"
	start := time.Now()
	applyWorkspace(t, m, req)
	op := awaitWorkspace(t, m)
	t.Logf("R21 initial failed preparation ms=%d", time.Since(start).Milliseconds())
	if op.Status != "failed" || op.Preparation != nil || op.ConfigCommitted {
		t.Fatal(op)
	}
	first := filepath.Join(m.roomDir(room.RoomID), op.Members[0].Workspace)
	marker := first + ".clone-pending"
	if _, err := os.Stat(marker); err != nil {
		t.Fatal("failure marker lost", err)
	}
	// Reopen durable ownership: failed preparation is never automatically replayed.
	root, config := m.store.dir, m.config
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	m = testManager(t, root, managerTestProfiles(t))
	m.config = config
	m.factory = controlledActivationFactory(nil, nil)
	if got := queryWorkspace(t, m, room, req.OperationID); got.Operation.Status != "failed" || got.Version != 1 {
		t.Fatal(got)
	}
	if err := os.Remove(filepath.Join(fixture, "fail-clone")); err != nil {
		t.Fatal(err)
	}
	retryWorkspaceHTTP(t, m, room, req.OperationID)
	if op = awaitWorkspace(t, m); op.Status != "failed" {
		t.Fatal("marker replayed", op)
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	_ = os.Remove(filepath.Join(fixture, "clone-started"))
	write("delay-clone-ms", "3000")
	retryWorkspaceHTTP(t, m, room, req.OperationID)
	deadline := time.Now().Add(20 * time.Second)
	var private string
	for time.Now().Before(deadline) {
		if _, err := os.Stat(filepath.Join(fixture, "clone-started")); err == nil {
			m.mu.Lock()
			current := cloneWorkspaceOperation(m.index.WorkspaceOperations[len(m.index.WorkspaceOperations)-1])
			m.mu.Unlock()
			if p := current.Preparation; p != nil && p.Command != nil && p.Phase == "running" {
				if !p.valid() || p.Command.BootID == "" || p.Command.StartTime == "" {
					t.Fatal("untrusted process record", p)
				}
				private = p.PrivateDirectory
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	if private == "" {
		t.Fatal("clone did not publish trusted running identity")
	}
	visible := queryWorkspace(t, m, room, req.OperationID)
	if p := visible.Operation.Preparation; p != nil && (p.Command != nil || p.PrivateDirectory != "") {
		t.Fatal("public response exposed private recovery material")
	}
	if _, err := os.Stat(filepath.Join(private, "scion-credentials.json")); err != nil {
		t.Fatal("snapshot missing during clone", err)
	}
	m.mu.Lock()
	m.runtimes[room.RoomIdentity].operationCancel()
	m.mu.Unlock()
	op = awaitWorkspace(t, m)
	if op.Status != "failed" || op.Preparation != nil || op.ConfigCommitted {
		t.Fatal("cancel did not settle", op)
	}
	if _, err := os.Stat(private); !os.IsNotExist(err) {
		t.Fatal("private material retained", err)
	}
	if err := os.Remove(marker); err != nil {
		t.Fatal(err)
	}
	write("delay-clone-ms", "0")
	start = time.Now()
	retryWorkspaceHTTP(t, m, room, req.OperationID)
	op = awaitWorkspace(t, m)
	t.Logf("R21 successful preparation members=%d ms=%d timings=%v", len(op.Members), time.Since(start).Milliseconds(), op.Timings)
	if op.Status != "completed" || op.Preparation != nil {
		m.mu.Lock()
		diagnostic := m.runtimes[room.RoomIdentity].err
		m.mu.Unlock()
		t.Fatal(op, diagnostic)
	}
	saved, _ := readManagedRoom(t, m, room)
	for i, member := range saved.Members {
		target := filepath.Join(m.roomDir(room.RoomID), member.Workspace)
		var state struct{ Endpoint, Repo, Base string }
		raw, err := os.ReadFile(filepath.Join(target, ".scion/state.json"))
		if err != nil || json.Unmarshal(raw, &state) != nil || state.Endpoint != c.URL || state.Repo != "user/fixture/repo" || state.Base != "c1"+strings.Repeat("a", 64) {
			t.Fatal("inexact clone identity", state, err)
		}
		data, err := os.ReadFile(filepath.Join(target, "README.md"))
		if err != nil || string(data) != "R2.1 fixture baseline\n" {
			t.Fatal("nonempty checkout failed", err, string(data))
		}
		if err := os.WriteFile(filepath.Join(target, "private-member"), []byte(member.MembershipID), 0600); err != nil {
			t.Fatal(err)
		}
		out, err := m.platformWorkspaceExecute(room.RoomIdentity, *saved.Workspace, nil)(t.Context(), target, nil, "scion", "--json", "status")
		if err != nil || !strings.Contains(string(out), "scion.cli.status/v1") {
			t.Fatal("working copy command", i, err, string(out))
		}
	}
	if len(saved.Members) < 2 {
		t.Fatal("member isolation requires two members")
	}
	private, err := os.MkdirTemp(config.platformTempRoot, "teamx-scion-workspace-")
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(m.roomDir(room.RoomID), saved.Members[0].Workspace)
	other := filepath.Join(m.roomDir(room.RoomID), saved.Members[1].Workspace, "private-member")
	profile := filepath.Join(m.store.dir, "scion-profiles", c.CLIProfile.Profile, "credentials.json")
	workload := os.Getenv("TEAMX_COMMAND_TEST_WORKLOAD")
	if workload == "" {
		workload = filepath.Join(config.platformBinDir, "r21-workload")
	}
	probe := m.config.workspaceCommands(target)(t.Context(), command.Request{Executable: workload, Args: []string{"boundary", other, profile, filepath.Join(m.roomDir(room.RoomID), "room-config.json")}, Directory: target, WritePaths: []string{target, private}, Environment: []string{"HOME=" + private, "TMPDIR=" + private}})
	if !probe.Settled || probe.Failure != "" || probe.ExitCode != 0 {
		t.Fatal("member filesystem boundary", probe)
	}
	if err := os.RemoveAll(private); err != nil {
		t.Fatal(err)
	}
	start = time.Now()
	if _, err := m.ensureWorkspaces(context.Background(), saved, false); err != nil {
		t.Fatal("revisit", err)
	}
	t.Logf("R21 offline local revisit ms=%d", time.Since(start).Milliseconds())
	entries, err := os.ReadDir(config.platformTempRoot)
	if err != nil || len(entries) != 0 || m.platformCalls.Len() != 0 {
		t.Fatal("resources retained", entries, err)
	}
}
