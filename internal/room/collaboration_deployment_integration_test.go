//go:build integration || e2e

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/execution/command"
)

// Deterministic selected-platform fixture; real Linux SRT is tested separately.
func candidateCollaborationFixture(t *testing.T, m *roomManager) {
	t.Helper()
	m.config.hostTools.restricted = true
	m.config.execution = dsh.NativeExecution()
	m.config.ownerUserID = "candidate-owner"
	connections, err := m.readPlatforms()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range connections.Platforms {
		if c.Provider == "scion" {
			m.config.environment = append(m.config.environment, "TEAMX_SCION_BIN="+c.CLIProfile.Executable)
		}
	}
	m.config.platformTempRoot = filepath.Join(m.store.dir, "platform-tmp")
	if err := os.MkdirAll(m.config.platformTempRoot, 0700); err != nil {
		t.Fatal(err)
	}
	m.config.platformTempRoot, err = filepath.EvalSymlinks(m.config.platformTempRoot)
	if err != nil {
		t.Fatal(err)
	}
	m.config.commandExecution = scionFixtureCommand
	m.config.workspaceCommands = func(string) command.Run { return scionFixtureCommand }
}

func TestCollaborationCandidateRejectsMissingCapabilityBeforeResponsibility(t *testing.T) {
	m, create, dir := collaborationMembersFixture(t)
	candidateCollaborationFixture(t, m)
	config := m.config
	for name, remove := range map[string]func(){
		"agent":             func() { m.config.execution = nil },
		"account command":   func() { m.config.commandExecution = nil },
		"workspace command": func() { m.config.workspaceCommands = nil },
		"private root":      func() { m.config.platformTempRoot = "" },
		"owner":             func() { m.config.ownerUserID = "" },
	} {
		t.Run(name, func(t *testing.T) {
			m.config = config
			remove()
			before, _ := os.ReadFile(filepath.Join(dir, "queries"))
			rooms := len(m.index.Rooms)
			w := managerHTTP(m, "/v1/collaboration/create", create)
			after, _ := os.ReadFile(filepath.Join(dir, "queries"))
			if w.Code != 400 || !bytes.Equal(before, after) || len(m.index.Rooms) != rooms {
				t.Fatal("missing capability acquired responsibility", w.Code, w.Body.String())
			}
		})
	}
	m.config = config
	if m.collaborationProviderAvailable("git") || m.collaborationProviderAvailable("missing") {
		t.Fatal("candidate admitted an unselected provider")
	}
}

func TestCollaborationCandidatePreparesOnlyPendingMember(t *testing.T) {
	m, create, _ := collaborationMembersFixture(t)
	candidateCollaborationFixture(t, m)
	options, err := m.collaborationOptions(collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{ServiceEpoch: m.epoch, Caller: humanCaller}})
	if err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(options)
	var projection struct {
		Restricted bool              `json:"restricted"`
		Accounts   []managedPlatform `json:"accounts"`
	}
	if err := json.Unmarshal(data, &projection); err != nil || projection.Restricted || len(projection.Accounts) != 1 || projection.Accounts[0].ID != create.PlatformID {
		t.Fatal("original UI options disagree with candidate admission", string(data), err)
	}
	r := createCollaborationRoom(t, m, create)
	// The initial Workspace still uses its original operation owner.
	workspace := scionWorkspaceRequest(m, r, managedPlatform{ID: create.PlatformID, Version: create.PlatformVersion, URL: "https://scion.invalid"})
	workspace.Target.Repository.URL = "https://scion.invalid/fixture/repo"
	workspace.Target.Binding.Project = "fixture/repo"
	applyWorkspace(t, m, workspace)
	if op := awaitWorkspace(t, m); op.Status != "completed" {
		t.Fatal(op.Status, op.ErrorCode)
	}
	req := collaborationExecutionRequest{ServiceInfo: ServiceInfo{ServiceEpoch: m.epoch, RoomIdentity: r.RoomIdentity}, Caller: create.Caller, OperationID: create.CreateID}
	commands := m.config.workspaceCommands
	m.config.workspaceCommands = nil
	if control, err := m.prepareCollaborationLead(req); err == nil || control.LeadPreparation != nil {
		t.Fatal("lead preparation admitted without isolated workspace commands", control, err)
	}
	m.config.workspaceCommands = commands
	if control, err := m.prepareCollaborationLead(req); err != nil || control.LeadPreparation == nil {
		t.Fatal("lead preparation failed with complete deployment", control, err)
	}
	saved, _ := readManagedRoom(t, m, r)
	lead := filepath.Join(m.roomDir(r.RoomID), saved.Members[0].Workspace)
	if err := os.WriteFile(filepath.Join(lead, "dirty-companion"), []byte("keep"), 0600); err != nil {
		t.Fatal(err)
	}
	clones := 0
	m.config.workspaceCommands = func(path string) command.Run {
		return func(ctx context.Context, req command.Request) command.Result {
			if !command.Observed(ctx) {
				t.Error("dynamic preparation lost its original durable tracker")
			}
			if req.Directory != path || path == lead || !m.workspaceCommandDirectory(r.RoomIdentity, path) || !m.workspaceCommandDirectory(r.RoomIdentity, lead) || m.workspaceCommandDirectory(r.RoomIdentity, filepath.Dir(path)) {
				t.Error("pending transaction widened member authority")
			}
			if len(req.Args) > 0 && req.Args[0] == "clone" {
				clones++
			}
			return scionFixtureCommand(ctx, req)
		}
	}
	p := collaborationMemberTestRequest(m, r, "candidate-prepare")
	p.Task, p.Preset, p.ExpectedRevision = create.Integration, "developer", 1
	v := collaborationMemberOperation(t, m, "prepare", p)
	if len(v.Assignments) != 1 || v.Assignments[0].Phase != "prepared" || clones != 1 {
		t.Fatal("new worker not independently prepared", v, clones)
	}
	if data, err := os.ReadFile(filepath.Join(lead, "dirty-companion")); err != nil || string(data) != "keep" {
		t.Fatal("companion changed", err)
	}
	j, err := m.loadCollaborationJournal(r.RoomIdentity)
	if err != nil || j.Pending != nil || j.Assignments[0].WorkspacePreparation == nil {
		t.Fatal("preparation owner or receipt lost", err)
	}
	// Restore requires the same member command capability as preparation.
	m.config.workspaceCommands = nil
	if _, _, err := m.assembleCollaborationExecution(collaborationExecutionRequest{}, collaboration.Execution{}, saved, collaborationMemberRecord{}, nil); err == nil {
		t.Fatal("restore bypassed deployment capability")
	}
}
