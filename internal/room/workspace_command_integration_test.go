//go:build integration || e2e

package room

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/execution/command"
)

func restrictedWorkspaceFixture(t *testing.T) (*roomManager, roomSummary, managedPlatform, string) {
	t.Helper()
	m, room, c, dir := scionWorkspaceManager(t)
	root := filepath.Join(m.store.dir, "platform-tmp")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	root, _ = filepath.EvalSymlinks(root)
	m.config.hostTools.restricted = true
	m.config.environment = append(m.config.environment, "TEAMX_SCION_BIN="+c.CLIProfile.Executable)
	m.config.platformTempRoot = root
	m.config.commandExecution = func(ctx context.Context, r command.Request) command.Result {
		var diagnostic bytes.Buffer
		r.Stderr = &diagnostic
		result := scionFixtureCommand(ctx, r)
		if result.Failure != "" || result.ExitCode != 0 {
			t.Logf("fixture %v: %+v diagnostic=%s", r.Args, result, diagnostic.String())
		}
		return result
	}
	m.config.workspaceCommands = func(path string) command.Run {
		return func(ctx context.Context, r command.Request) command.Result {
			if r.Directory != path || len(r.Args) == 0 || r.Args[0] != "clone" {
				t.Error("unexpected member authority", r.Directory, r.Args)
			}
			info, err := os.Stat(path)
			if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
				t.Error("clone target not prebuilt", err)
			}
			for _, grant := range r.WritePaths {
				if grant != path && !privatePreparationDirectory(root, grant) {
					t.Error("shared parent granted", grant)
				}
			}
			return scionFixtureCommand(ctx, r)
		}
	}
	return m, room, c, dir
}

func TestScionRestrictedWorkspacePreparationRetryAndRestart(t *testing.T) {
	m, room, c, dir := restrictedWorkspaceFixture(t)
	if err := os.WriteFile(filepath.Join(dir, "mode"), []byte("partial"), 0600); err != nil {
		t.Fatal(err)
	}
	req := scionWorkspaceRequest(m, room, c)
	applyWorkspace(t, m, req)
	op := awaitWorkspace(t, m)
	if op.Status != "failed" || op.ConfigCommitted || op.Preparation != nil {
		t.Fatal(op)
	}
	first := filepath.Join(m.roomDir(room.RoomID), op.Members[0].Workspace)
	second := filepath.Join(m.roomDir(room.RoomID), op.Members[1].Workspace)
	if _, err := os.Stat(second + ".clone-pending"); err != nil {
		t.Fatal("failure marker lost", err)
	}
	if err := os.WriteFile(filepath.Join(first, "keep"), []byte("first member"), 0600); err != nil {
		t.Fatal(err)
	}
	root, config := m.store.dir, m.config
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	m = testManager(t, root, managerTestProfiles(t))
	m.config = config
	m.factory = controlledActivationFactory(nil, nil)
	status := queryWorkspace(t, m, room, req.OperationID)
	if status.Operation.Status != "failed" || status.Version != 1 {
		t.Fatal("restart adopted failed workspace", status)
	}
	retryWorkspaceHTTP(t, m, room, req.OperationID)
	if again := awaitWorkspace(t, m); again.Status != "failed" {
		t.Fatal("uninspected failure replayed", again)
	}
	if err := os.Remove(second + ".clone-pending"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "mode"), []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	retryWorkspaceHTTP(t, m, room, req.OperationID)
	op = awaitWorkspace(t, m)
	if op.Status != "completed" || op.Preparation != nil {
		t.Fatal(op)
	}
	saved, _ := readManagedRoom(t, m, room)
	// Local revisit stays offline and preserves each member's dirty copy.
	scionWriteCredential(t, m, c.CLIProfile.Profile, "bob")
	if _, err := m.ensureWorkspaces(context.Background(), saved, false); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(first, "keep"))
	if string(data) != "first member" {
		t.Fatal("member copy replaced")
	}
	for i, member := range saved.Members {
		if err := os.WriteFile(filepath.Join(m.roomDir(room.RoomID), member.Workspace, "identity"), []byte(strings.Repeat("x", i+1)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := os.ReadDir(config.platformTempRoot)
	if err != nil || len(entries) != 0 || m.platformCalls.Len() != 0 {
		t.Fatal("resources retained", entries, err)
	}
}
