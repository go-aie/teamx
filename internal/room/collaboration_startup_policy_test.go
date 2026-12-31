package room

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func TestCollaborationDefaultCodePolicyCannotFallBack(t *testing.T) {
	parallelFixtureTest(t)
	m, in, dir := scionCodeInput(t)
	in.CodePolicy = nil
	in.DeliveryMode = ""
	before := len(m.index.Rooms)
	resolved, err := m.resolveCollaborationDefaults(t.Context(), in.collaborationSelection, in.Caller, in.ServiceEpoch)
	if err != nil {
		t.Fatal(err)
	}
	p := resolved.CodePolicy
	if p == nil || resolved.DeliveryMode != "code" || p.Target.Name != "main" || p.Epic.Name == p.Target.Name || p.Authorization.MergeFinal || !p.Authorization.CreateEpic || !p.Authorization.MergeEpic || len(resolved.OperationScope) != 0 || len(resolved.BranchScope) != 0 {
		t.Fatal(resolved)
	}
	if p.Bindings.Task.Scope != in.Root.Scope || p.Bindings.Repository.Repository != p.Target.Repository || p.Bindings.Review.Repository != p.Target.Repository {
		t.Fatal(p)
	}
	again, err := m.resolveCollaborationDefaults(t.Context(), in.collaborationSelection, in.Caller, in.ServiceEpoch)
	if err != nil || !reflect.DeepEqual(resolved, again) {
		t.Fatal("unstable defaults", err)
	}
	wrongTarget := in.collaborationSelection
	wrongTarget.TargetBranch = "different-target"
	if _, err := m.resolveCollaborationDefaults(t.Context(), wrongTarget, in.Caller, in.ServiceEpoch); err == nil {
		t.Fatal("explicit target silently replaced by repository default")
	}
	_, err = m.createCollaboration(t.Context(), in)
	var unsupported *collaboration.CodePolicyUnsupported
	if !errors.As(err, &unsupported) || !unsupported.Preflight.Summary.MandatoryReview || !unsupported.Preflight.Summary.FinalAuthorizationRequired {
		t.Fatal("default launch bypassed full code gates", err)
	}
	if len(m.index.Rooms) != before || len(m.index.WorkspaceOperations) != 0 {
		t.Fatal("rejection wrote startup resources")
	}
	if calls, _ := os.ReadFile(filepath.Join(dir, "calls")); bytes.Contains(calls, []byte("clone")) || bytes.Contains(calls, []byte("land")) {
		t.Fatal(string(calls))
	}
	for _, mode := range []string{"task_branch", "non_code"} {
		in.DeliveryMode = mode
		ordinary, err := m.resolveCollaborationDefaults(t.Context(), in.collaborationSelection, in.Caller, in.ServiceEpoch)
		if err != nil || ordinary.CodePolicy != nil {
			t.Fatal(mode, err)
		}
	}
}

func TestCollaborationDefaultCodePolicyAuthenticatedCLI(t *testing.T) {
	parallelFixtureTest(t)
	m, in, _, env := collaborationSourceCLIFixture(t)
	in.DeliveryMode = ""
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	in.Source = RoomIdentity{}
	raw, _ := json.Marshal(in.collaborationSelection)
	var out bytes.Buffer
	if err := runCollaborationCLI(t.Context(), []string{"plan"}, bytes.NewReader(raw), &out, io.Discard, env); err != nil {
		t.Fatal(err)
	}
	var plan collaborationPreviewView
	if err := json.Unmarshal(out.Bytes(), &plan); err != nil || plan.CodePolicy == nil || plan.CodePreflight == nil || plan.DeliveryMode != "code" || plan.CodePolicy.Authorization.MergeFinal {
		t.Fatal(err, out.String())
	}
	before := len(m.index.Rooms)
	out.Reset()
	if err := runCollaborationCLI(t.Context(), []string{"launch", "--id", "default-code-cli"}, bytes.NewReader(launchImmediateSelection(t, in.collaborationSelection)), &out, io.Discard, env); err == nil {
		t.Fatal("CLI launched an unsupported code workflow")
	}
	if len(m.index.Rooms) != before {
		t.Fatal("CLI silently launched ordinary collaboration")
	}
	// The actual source Agent can request a human card even when complete code
	// capability is unavailable; omission of integration starts no worker.
	in.ConfirmStart = true
	in.Integration = taskapi.TaskRef{}
	raw, _ = json.Marshal(in.collaborationSelection)
	for range 2 {
		out.Reset()
		if err := runCollaborationCLI(t.Context(), []string{"launch", "--id", "confirm-code-cli"}, bytes.NewReader(raw), &out, io.Discard, env); err != nil {
			t.Fatal(err)
		}
		var card collaborationLaunchView
		if err := json.Unmarshal(out.Bytes(), &card); err != nil || card.Status != "awaiting_confirmation" || card.Selection == nil || card.Selection.OperationID != "confirm-code-cli" || card.Startup != nil {
			t.Fatal(err, out.String())
		}
	}
	out.Reset()
	if err := runCollaborationCLI(t.Context(), []string{"launch-status", "--id", "confirm-code-cli"}, nil, &out, io.Discard, env); err != nil {
		t.Fatal(err)
	}
	var status collaborationLaunchView
	if err := json.Unmarshal(out.Bytes(), &status); err != nil || status.Status != "awaiting_confirmation" || status.Selection == nil || status.Selection.OperationID != "confirm-code-cli" || status.Room != nil {
		t.Fatal("lost card receipt cannot be recovered read-only", err, out.String())
	}
	out.Reset()
	if err := runCollaborationCLI(t.Context(), []string{"launch-status", "--source-seq", fmt.Sprint(in.SourceSeq)}, nil, &out, io.Discard, env); err != nil {
		t.Fatal(err)
	}
	var matches collaborationLaunchMatches
	if err := json.Unmarshal(out.Bytes(), &matches); err != nil || len(matches.Launches) != 1 || matches.Launches[0].LaunchID != "confirm-code-cli" {
		t.Fatal(err, out.String())
	}
	source := RoomIdentity{RoomID: env("TEAMX_ROOM_ID"), RoomInstance: env("TEAMX_ROOM_INSTANCE")}
	listed := managerHTTP(m, "/v1/platforms/interactions/list", platformConnectInteractionRequest{ServiceInfo: ServiceInfo{RoomIdentity: source, ServiceEpoch: env("TEAMX_SERVICE_EPOCH")}, Caller: humanCaller})
	var list struct {
		Collaborations []collaborationStartup `json:"collaborations"`
	}
	if listed.Code != 200 || json.Unmarshal(listed.Body.Bytes(), &list) != nil || len(list.Collaborations) != 1 {
		t.Fatal(listed.Code, listed.Body.String())
	}
	if len(m.index.Rooms) != before {
		t.Fatal("source confirmation created execution resources")
	}
}

func startupPolicyFixture(t *testing.T, setup ...func(*testing.T, *roomManager)) (*roomManager, collaborationCreateRequest, collaborationStartup) {
	t.Helper()
	m, in, _, _ := collaborationSourceCLIFixture(t)
	for _, prepare := range setup {
		prepare(t, m)
	}
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	in.DeliveryMode = ""
	in.Integration = taskapi.TaskRef{}
	in.ConfirmStart = true
	value, err := m.controlCollaborationStartup(t.Context(), collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: in.Caller, OperationID: in.CreateID, Input: &in.collaborationSelection}, "startup")
	if err != nil {
		t.Fatal(err)
	}
	return m, in, value.(collaborationStartup)
}

func TestCollaborationStartupCardPersistsAndCannotBeBypassed(t *testing.T) {
	t.Setenv("TEAMX_INTERNAL_WORKER", "")
	m, in, card := startupPolicyFixture(t)
	before := len(m.index.Rooms)
	if card.Status != "waiting" || card.Selection.CodePolicy != nil || card.Selection.DeliveryMode != "code" || card.Selection.Integration.NativeID != "2" || card.Selection.TargetBranch != "main" || card.Preflight == nil || len(card.Preflight.Missing) == 0 {
		t.Fatal(card)
	}
	m.mu.Lock()
	saved, err := m.readCollaborationStartupLocked(card.ID)
	cards, listErr := m.collaborationStartupsLocked(in.Source, in.Caller.ID)
	m.mu.Unlock()
	if err != nil || listErr != nil || !reflect.DeepEqual(saved, card) || len(cards) != 1 {
		t.Fatal(err, listErr, cards)
	}
	// Waiting-card reads and repeated preparation reserve no execution resources.
	value, err := m.controlCollaborationStartup(t.Context(), collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: in.Caller, OperationID: in.CreateID, Input: &in.collaborationSelection}, "startup")
	if err != nil || value.(collaborationStartup).Version != card.Version {
		t.Fatal(err, value)
	}
	mismatched := card.Initial
	mismatched.SourceSeq++
	if _, err := m.launchCollaborationFromSource(t.Context(), collaborationConversationRequest{ServiceInfo: ServiceInfo{RoomIdentity: card.RoomIdentity, ServiceEpoch: m.epoch}, OperationID: card.ID, Input: mismatched}, in.Caller, m.epoch); !errors.Is(err, ErrIdentity) {
		t.Fatal("startup ID transferred to a different source message", err)
	}
	in.ConfirmStart = false
	for _, id := range []string{in.CreateID, "different-launch-id"} {
		in.CreateID = id
		if _, err := m.createCollaboration(t.Context(), in); err == nil {
			t.Fatal("card bypass", id)
		}
	}
	req := collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: card.RoomIdentity, ServiceEpoch: m.epoch}, Caller: in.Caller, OperationID: card.ID, Version: card.Version, DeliveryMode: "code", TargetBranch: "main", Integration: card.Selection.Integration, MaxParallelWorkers: 3}
	// Enabling the installation later cannot add a choice to this old card.
	t.Setenv("TEAMX_INTERNAL_WORKER", "codex")
	changed := req
	changed.WorkerBackend, changed.MaxParallelWorkers = "codex", 1
	if _, err := m.controlCollaborationStartup(t.Context(), changed, "startup-confirm"); !errors.Is(err, ErrRequest) {
		t.Fatal("old card acquired Codex", err)
	}
	_, err = m.controlCollaborationStartup(t.Context(), req, "startup-confirm")
	var unsupported *collaboration.CodePolicyUnsupported
	if !errors.As(err, &unsupported) {
		t.Fatal("missing gates did not block confirmation", err)
	}
	foreign := req
	foreign.Caller.ID = "someone-else"
	if w := managerHTTP(m, "/v1/collaboration/startup-confirm", foreign); w.Code == http.StatusOK {
		t.Fatal("foreign confirmation succeeded")
	}
	if len(m.index.Rooms) != before || len(m.index.WorkspaceOperations) != 0 {
		t.Fatal("waiting/refused card created resources")
	}
	// A second card ID cannot fork the same source intent.
	input := card.Initial
	if _, err := m.controlCollaborationStartup(t.Context(), collaborationStartupRequest{ServiceInfo: req.ServiceInfo, Caller: req.Caller, OperationID: "second-card", Input: &input}, "startup"); err == nil {
		t.Fatal("duplicate startup card admitted")
	}
	req.Version++
	if _, err := m.controlCollaborationStartup(t.Context(), req, "startup-cancel"); !errors.Is(err, ErrConflict) {
		t.Fatal("stale control admitted", err)
	}
	req.Version = card.Version
	value, err = m.controlCollaborationStartup(t.Context(), req, "startup-cancel")
	if err != nil || value.(collaborationStartup).Status != "cancelled" {
		t.Fatal(err, value)
	}
	if _, err := m.createCollaboration(t.Context(), in); err == nil {
		t.Fatal("cancelled intent relaunched")
	}
}

func TestCollaborationStartupCardExplicitBranchLaunchReusesOriginalOwner(t *testing.T) {
	parallelFixtureTest(t)
	m, in, card := startupPolicyFixture(t)
	req := collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: in.Caller, OperationID: card.ID, Version: card.Version, DeliveryMode: "task_branch", Integration: card.Selection.Integration, MaxParallelWorkers: 1}
	value, err := m.controlCollaborationStartup(t.Context(), req, "startup-confirm")
	if err != nil {
		t.Fatal(err)
	}
	done := value.(collaborationStartup)
	if done.Status != "completed" || done.Launch == nil || done.Launch.Status != "dispatch_enabled" {
		t.Fatal(done)
	}
	m.mu.Lock()
	_, config, found, err := m.readCollaborationCreate(card.ID)
	m.mu.Unlock()
	if err != nil || !found || config.Collaboration.Definition.CodePolicy != nil || config.Collaboration.Request.DeliveryMode != "task_branch" {
		t.Fatal("explicit choice not frozen", err)
	}
	before := len(m.index.Rooms)
	req.Version = done.Version
	if _, err := m.controlCollaborationStartup(t.Context(), req, "startup-confirm"); err != nil {
		t.Fatal(err)
	}
	if len(m.index.Rooms) != before {
		t.Fatal("duplicate click created a new Room")
	}
}
