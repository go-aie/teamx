package room

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/platforms"
)

type codeLaunchRepository struct {
	codeapi.Repository
	writes, reads int
	request       *codeapi.PrepareRequest
	unknown       bool
}

func (r *codeLaunchRepository) ReadBranch(_ context.Context, b codeapi.BranchRef) (codeapi.BranchObservation, error) {
	return codeapi.BranchObservation{Head: codeapi.BranchHead{Branch: b, Version: codeapi.VersionRef{Repository: b.Repository, ID: "original-target-head"}}, ObservedAt: time.Now().UTC()}, nil
}
func (r *codeLaunchRepository) Prepare(ctx context.Context, q codeapi.PrepareRequest) (codeapi.Preparation, error) {
	r.writes++
	r.request = &q
	return codeapi.Preparation{}, codeapi.ErrOutcomeUnknown
}
func (r *codeLaunchRepository) InspectPreparation(_ context.Context, q codeapi.PrepareRequest) (codeapi.Preparation, error) {
	r.reads++
	if r.unknown || r.request == nil || !reflect.DeepEqual(*r.request, q) {
		return codeapi.Preparation{}, codeapi.ErrOutcomeUnknown
	}
	return codeapi.Preparation{RequestID: q.RequestID, Branch: q.Branch, Base: q.Base, ObservedAt: time.Now().UTC()}, nil
}
func TestCodeEntryEpicUnknownRecoveryAndHumanControls(t *testing.T) {
	m, in, dir := scionCodeInput(t)
	// The generic Scion fixture contains a cross-repository prerequisite.
	// This launch needs a self-contained, single-leaf scope.
	path := filepath.Join(dir, "ls.json")
	var scope struct {
		Issues     []map[string]any `json:"issues"`
		TotalCount string           `json:"totalCount"`
	}
	data, readErr := os.ReadFile(path)
	if readErr != nil || json.Unmarshal(data, &scope) != nil || len(scope.Issues) != 1 {
		t.Fatal("invalid scope fixture", readErr)
	}
	scope.Issues[0]["relations"] = []any{}
	data, _ = json.Marshal(scope)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	in.OperationScope = []string{"code-workflow"}
	repo := &codeLaunchRepository{unknown: true}
	var factories []platforms.Factory
	for _, d := range m.platformCatalog.Definitions() {
		if d.Type.Provider == "scion" {
			reviews := *d.CodeReviews
			reviews.Combination = func(context.Context, platforms.SelectionAccess, codeapi.Bindings) (codeapi.ClosureGates, error) {
				return codeapi.ClosureGates{TargetProtection: true, SafeTaskCompletion: true}, nil
			}
			d.CodeReviews = &reviews
			repository := *d.CodeRepository
			repository.Bind = func(platforms.WorkspaceHost, codeapi.RepositoryBinding) (codeapi.Repository, error) { return repo, nil }
			d.CodeRepository = &repository
		}
		factories = append(factories, func() platforms.Definition { return d })
	}
	var err error
	m.platformCatalog, err = platforms.NewCatalog(factories...)
	if err != nil {
		t.Fatal(err)
	}
	report, err := m.inspectCollaborationCode(t.Context(), in.collaborationSelection, in.Caller, in.ServiceEpoch)
	if err != nil || report.Check() != nil {
		t.Fatal(report, err)
	}
	room := createCollaborationRoom(t, m, in)
	c, _ := readManagedRoom(t, m, room)
	if c.Version != codeCollaborationConfigVersion || c.Collaboration.Definition.Version != collaboration.CodeDefinitionVersion || c.Collaboration.Definition.PlatformID != "" || c.Collaboration.Definition.PlatformVersion != 0 {
		t.Fatal("new format did not isolate old builds")
	}
	workspace, version, err := m.collaborationPolicyWorkspace(in.collaborationSelection)
	if err != nil {
		t.Fatal(err)
	}
	applyWorkspace(t, m, workspaceApplyRequest{ServiceEpoch: m.epoch, Caller: in.Caller, RoomIdentity: room.RoomIdentity, OperationID: collaborationLaunchWorkspaceID(in.CreateID), ExpectedVersion: 1, PlatformVersion: version, Target: workspace})
	if op := awaitWorkspace(t, m); op.Status != "completed" {
		t.Fatal(op)
	}
	req := collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: room.RoomIdentity, ServiceEpoch: m.epoch}, Caller: in.Caller, OperationID: in.CreateID}
	dispatch := req
	dispatch.Action = "dispatch"
	dispatch.OperationID = "early-dispatch"
	dispatch.ExpectedRevision = 1
	dispatch.Preset = "developer"
	if _, err := m.controlCollaboration(dispatch); err == nil {
		t.Fatal("dispatch preceded confirmed Epic")
	}
	forged := req
	forged.Caller = agentCallerIdentity(c.Collaboration.Definition.Lead)
	if _, err := m.prepareCollaborationLeadWithEpic(t.Context(), forged); err == nil || repo.writes != 0 {
		t.Fatal("unauthorized startup wrote")
	}
	if _, err := m.prepareCollaborationLeadWithEpic(t.Context(), req); err == nil || repo.writes != 1 {
		t.Fatal("lost preparation response was not retained", err)
	}
	m.mu.Lock()
	saved, err := m.loadCollaborationControl(room.RoomIdentity)
	m.mu.Unlock()
	if err != nil || saved.EpicPreparation == nil || saved.EpicPreparation.State != "unknown" || saved.LeadPreparation != nil || saved.DispatchEnabled {
		t.Fatal("unknown startup admitted later writes", saved, err)
	}
	// Reconstruction uses persisted original intent; even repeated uncertainty
	// cannot call Prepare again or choose a fresh branch/target head.
	if _, err := m.prepareCollaborationLeadWithEpic(t.Context(), req); err == nil || repo.writes != 1 || repo.reads != 1 {
		t.Fatal("unknown startup replayed", err)
	}
	pause := req
	pause.OperationID = "pause-startup"
	pause.Action = "pause_dispatch"
	pause.ExpectedRevision = saved.Revision + 1
	control, err := m.controlCollaboration(pause)
	if err != nil {
		t.Fatal(err)
	}
	repo.unknown = false
	if _, err := m.prepareCollaborationLeadWithEpic(t.Context(), req); !errors.Is(err, ErrBusy) || repo.reads != 1 {
		t.Fatal("startup replay lifted human pause", err)
	}
	resume := req
	resume.OperationID = "continue-startup"
	resume.Action = "continue_dispatch"
	resume.ExpectedRevision = control.Revision
	if _, err := m.controlCollaboration(resume); err != nil {
		t.Fatal(err)
	}
	if _, err := m.prepareCollaborationLeadWithEpic(t.Context(), req); err != nil || repo.writes != 1 || repo.reads != 2 {
		t.Fatal("original inspection failed", err)
	}
	m.mu.Lock()
	settled, err := m.loadCollaborationControl(room.RoomIdentity)
	m.mu.Unlock()
	if err != nil || settled.EpicPreparation.State != "prepared" || settled.LeadPreparation == nil || settled.DispatchEnabled {
		t.Fatal("recovered startup receipt", settled, err)
	}
	if _, err := m.prepareCollaborationLeadWithEpic(t.Context(), req); err != nil || repo.writes != 1 || repo.reads != 2 {
		t.Fatal("completed startup repeated I/O", err)
	}
}
