//go:build collaboration_real && (darwin || linux)

package room

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/platform/scion"
)

func collaborationRealClaimLoss(t *testing.T, m *roomManager, svc *service, req collaborationExecutionRequest, a collaboration.Assignment, execute func(...string) []byte, report map[string]any) {
	t.Helper()
	m.mu.Lock()
	control, controlErr := m.loadCollaborationControl(req.RoomIdentity)
	j, err := m.loadCollaborationJournal(req.RoomIdentity)
	entry, _ := m.workspaceRoom(req.RoomIdentity)
	c, configErr := m.readWorkspaceRoomConfig(entry)
	m.mu.Unlock()
	if err != nil || configErr != nil || controlErr != nil {
		t.Fatal("claim-loss scope unavailable")
	}
	var directory string
	for _, record := range j.Assignments {
		if record.ID == a.ID {
			directory = resolveMemberWorkspace(m.roomDir(req.RoomID), *c.Workspace, record.Member).Directory
		}
	}
	if directory == "" {
		t.Fatal("original worker directory unavailable")
	}
	deadline := time.Now().Add(3 * time.Minute)
	for {
		if _, err := os.Stat(filepath.Join(directory, "claim-loss-started")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("real model did not start cancellation probe")
		}
		time.Sleep(100 * time.Millisecond)
	}
	run := svc.collaborationExecution(a.ID)
	old := run.Snapshot()
	if !run.Admitted() {
		t.Fatal("worker was not running before real loss")
	}
	raw, err := (collaborationPrivateClaims{m, req.RoomIdentity, a.ID}).Load(t.Context(), old.Claim)
	var private struct {
		Task  taskapi.TaskRef
		Lease scion.TaskLease
	}
	if err != nil || json.Unmarshal(raw, &private) != nil || private.Task != a.Task || private.Lease.RunID == "" {
		t.Fatal("original private claim unavailable")
	}
	execute("--json", "--repo", a.Task.Scope, "issue", "claim", "release", a.Task.NativeID, "--run-id="+private.Lease.RunID, "--fencing-token="+strconv.FormatUint(private.Lease.FencingToken, 10))
	report["claim_invalidated_at"] = time.Now().UTC()
	deadline = time.Now().Add(60 * time.Second)
	for {
		state := run.Snapshot()
		status, err := svc.target(a.Worker.MembershipID).Call[MemberStatus](t.Context(), InspectMember{a.Worker})
		if state.Phase == "blocked" && !run.Admitted() && err == nil && !status.Active {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("claim loss did not revoke and cancel original model", state.View())
		}
		time.Sleep(100 * time.Millisecond)
	}
	// Observe the foreground child by its recorded PID, never by argv/environment.
	pidBytes, err := os.ReadFile(filepath.Join(directory, "claim-loss-started"))
	pid, parseErr := strconv.Atoi(strings.TrimSpace(string(pidBytes)))
	if err != nil || parseErr != nil || pid <= 1 {
		t.Fatal("foreground tool PID missing")
	}
	if out, _ := exec.Command("ps", "-p", strconv.Itoa(pid), "-o", "pid=").Output(); len(strings.TrimSpace(string(out))) != 0 {
		t.Fatal("cancelled foreground tool still exists")
	}
	if _, err := os.Stat(filepath.Join(directory, "claim-loss-late-write")); !os.IsNotExist(err) {
		t.Fatal("cancelled tool produced its late write")
	}
	if control.DispatchEnabled && !control.DispatchPaused {
		// Complete a real post-loss dispatch iteration while automatic dispatch
		// is still enabled. The blocked original must retain its slot/identity.
		deadline = time.Now().Add(30 * time.Second)
		for {
			err := m.dispatchCollaboration(t.Context(), req.RoomIdentity)
			if !errors.Is(err, ErrBusy) {
				if err != nil {
					t.Fatal("post-loss dispatch observation failed", err)
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("post-loss dispatch never settled")
			}
			time.Sleep(100 * time.Millisecond)
		}
		report["automatic_dispatch_during_claim_loss"] = true
	}
	m.mu.Lock()
	_, _, _, toolErr := m.prepareToolLocked(context.Background(), toolsRequest{ServiceInfo: req.ServiceInfo, Caller: agentCallerIdentity(a.Worker), Tool: "scion", Args: []string{"--version"}})
	after, loadErr := m.loadCollaborationJournal(req.RoomIdentity)
	m.mu.Unlock()
	if toolErr == nil || loadErr != nil || len(after.Assignments) != len(j.Assignments) {
		t.Fatal("lost execution admitted another tool or replacement")
	}
	if err := run.Progress(t.Context(), "late-after-loss", taskapi.Checkpoint{Stage: "impl", Progress: "must be rejected"}, ""); err == nil {
		t.Fatal("lost worker accepted a checkpoint")
	}
	report["blocked_execution"] = run.Snapshot().View()
	// Stop only future dispatch after checking the real failure window, so the
	// isolated acceptance does not schedule new business after reconciliation.
	dispatchControl(t, m, req, "pause_dispatch", "hold-after-claim-loss-evidence", 0)
	req.AssignmentID = a.ID
	req.OperationID = "reconcile-real-lost-claim"
	req.ExpectedRevision = run.Snapshot().ControlRevision
	settled := collaborationExecutionOperation(t, m, "reconcile", req)
	if settled.Phase != "released" || !settled.LocalSettled {
		t.Fatal("lost original execution did not settle", settled)
	}
	report["claim_loss_settled"] = settled
	report["no_replacement_before_settlement"] = true
	report["foreground_tool_cancelled"] = true
	report["status"] = "passed"
}
