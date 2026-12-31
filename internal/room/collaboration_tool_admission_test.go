package room

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/platform/tool"
)

func TestCollaborationRestrictedDeploymentRejectsBeforeResponsibility(t *testing.T) {
	parallelFixtureTest(t)
	t.Run("create", func(t *testing.T) {
		m, req, dir := collaborationMembersFixture(t)
		m.config.hostTools.restricted = true
		beforeRooms, beforeRuntimes := len(m.index.Rooms), len(m.runtimes)
		before, _ := os.ReadFile(filepath.Join(dir, "queries"))
		w := managerHTTP(m, "/v1/collaboration/create", req)
		if w.Code != 400 || !strings.Contains(w.Body.String(), "managed_repository is not available") {
			t.Fatal("restricted creation admitted", w.Code, w.Body.String())
		}
		after, _ := os.ReadFile(filepath.Join(dir, "queries"))
		if !bytes.Equal(before, after) || len(m.index.Rooms) != beforeRooms || len(m.runtimes) != beforeRuntimes {
			t.Fatal("rejected creation acquired remote work or a Room")
		}
	})
	t.Run("start", func(t *testing.T) {
		m, _, req, _ := collaborationExecutionFixture(t, nil, nil)
		m.config.hostTools.restricted = true
		before, err := os.ReadFile(m.collaborationJournalPath(req.RoomIdentity))
		if err != nil {
			t.Fatal(err)
		}
		w := managerHTTP(m, "/v1/collaboration/start", req)
		if w.Code != 400 || !strings.Contains(w.Body.String(), "managed_repository is not available") {
			t.Fatal("restricted execution admitted", w.Code, w.Body.String())
		}
		after, err := os.ReadFile(m.collaborationJournalPath(req.RoomIdentity))
		if err != nil || !bytes.Equal(before, after) {
			t.Fatal("rejected startup changed assignment responsibility", err)
		}
		if _, err = m.loadCollaborationExecution(req.RoomIdentity, req.AssignmentID); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("rejected startup acquired execution responsibility", err)
		}
	})
}

func TestCollaborationStartPreservesExplicitToolRevocation(t *testing.T) {
	parallelFixtureTest(t)
	m, room, req, _ := collaborationExecutionFixture(t, nil, nil)
	c, _ := readManagedRoom(t, m, room)
	view := collaborationMemberOperation(t, m, "read", collaborationMemberTestRequest(m, room, ""))
	a := view.Assignments[0]
	m.mu.Lock()
	_, _, err := m.changeToolBindingLocked(t.Context(), toolBindingChange{ServiceEpoch: m.epoch, RoomIdentity: req.RoomIdentity, Caller: humanCaller, ExpectedBindingRevision: new(uint64), Binding: tool.Binding{AgentID: a.Worker.AgentID, MembershipID: a.Worker.MembershipID, Tool: "scion", PlatformID: c.Collaboration.Definition.PlatformID}, Enabled: false})
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(m.toolBindingsPath(req.RoomIdentity))
	if err != nil {
		t.Fatal(err)
	}
	w := managerHTTP(m, "/v1/collaboration/start", req)
	if w.Code != 409 {
		t.Fatal("execution restored an explicit revocation", w.Code, w.Body.String())
	}
	after, err := os.ReadFile(m.toolBindingsPath(req.RoomIdentity))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("rejected startup changed saved permission", err)
	}
	if _, err = m.loadCollaborationExecution(req.RoomIdentity, a.ID); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("rejected startup acquired execution responsibility", err)
	}
}
