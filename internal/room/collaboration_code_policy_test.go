package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

func roomCodePolicy(in collaborationCreateRequest) *collaboration.CodePolicy {
	repo := codeapi.RepositoryRef{Provider: "git", Instance: "local-store", RepositoryID: "code-repo"}
	a := codeapi.AccessRef{SpaceID: "test-space"}
	taskAccess := a
	taskAccess.PlatformID = in.PlatformID
	taskAccess.PlatformVersion = in.PlatformVersion
	return &collaboration.CodePolicy{Version: collaboration.CodePolicyVersion, SubtaskMergeMode: collaboration.SubtaskMergeLeadReview, Bindings: codeapi.Bindings{
		Task:       codeapi.TaskBinding{Provider: in.Root.Provider, Instance: in.Root.Instance, Scope: in.Root.Scope, Access: taskAccess},
		Repository: codeapi.RepositoryBinding{Repository: repo, Kind: "git", Access: a},
		Review:     codeapi.ReviewBinding{Provider: "independent-reviews", Instance: "reviews", Scope: "review-space", Repository: repo, Access: a}},
		Target: codeapi.BranchRef{Repository: repo, Name: "main"}, Epic: codeapi.BranchRef{Repository: repo, Name: "epics/launch"}, TaskBranchPrefix: "tasks/launch/", Strategy: codeapi.MergeCommit,
		Authorization: collaboration.CodeAuthorization{Source: in.Source, SourceSeq: in.SourceSeq, HumanID: in.Caller.ID, CreateEpic: true, MergeEpic: true}}
}
func TestCodePolicyLaunchRefusesBeforeEffects(t *testing.T) {
	m, in, _ := collaborationMembersFixture(t)
	in.CodePolicy = roomCodePolicy(in)
	in.DeliveryMode = "code"
	m.mu.Lock()
	rooms, runtimes := len(m.index.Rooms), len(m.runtimes)
	m.mu.Unlock()
	report, err := collaborationCodePreflight(in.collaborationSelection, in.Caller.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = m.createCollaboration(context.Background(), in)
	var unsupported *collaboration.CodePolicyUnsupported
	if !errors.As(err, &unsupported) || !errors.Is(err, codeapi.ErrUnsupported) || !reflect.DeepEqual(unsupported.Preflight.Summary, report.Summary) || len(unsupported.Preflight.Sources) != 3 {
		t.Fatal(err)
	}
	for _, reason := range []string{"target_protection_unsupported", "safe_task_completion_unsupported", "managed_code_workflow_unavailable"} {
		if !slices.Contains(report.Missing, reason) {
			t.Fatal(report)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if len(m.index.Rooms) != rooms || len(m.runtimes) != runtimes {
		t.Fatal("rejected launch created resources")
	}
	if _, _, found, err := m.readCollaborationCreate(in.CreateID); err != nil || found {
		t.Fatal(found, err)
	}
}
func TestCodePolicyRejectsForgedAuthorizationAndLegacyConfig(t *testing.T) {
	m, in, _ := collaborationMembersFixture(t)
	in.CodePolicy = roomCodePolicy(in)
	in.DeliveryMode = "code"
	in.CodePolicy.Authorization.HumanID = "another-human"
	if _, err := m.createCollaboration(t.Context(), in); !errors.Is(err, ErrIdentity) {
		t.Fatal(err)
	}
	in.CodePolicy.Authorization.HumanID = in.Caller.ID
	in.CodePolicy.Version++
	if _, err := m.createCollaboration(t.Context(), in); !errors.Is(err, ErrRequest) {
		t.Fatal(err)
	}
	if err := validateCollaborationConfig(roomIndexEntry{}, managedRoomConfig{Collaboration: &managedCollaboration{Definition: collaboration.Definition{Version: collaboration.CodeDefinitionVersion}}}); !errors.Is(err, ErrVersion) {
		t.Fatal(err)
	}
}

func TestCodePolicyHTTPRefusalIsStructured(t *testing.T) {
	in := collaborationCreateRequest{Caller: humanCaller, collaborationSelection: collaborationSelection{Source: RoomIdentity{RoomID: "source", RoomInstance: "instance"}, SourceSeq: 1, PlatformID: "account", PlatformVersion: 1}}
	in.Root.Provider, in.Root.Instance, in.Root.Scope, in.Root.NativeID = "tasks", "task-store", "scope", "epic"
	in.CodePolicy = roomCodePolicy(in)
	in.DeliveryMode = "code"
	report, err := collaborationCodePreflight(in.collaborationSelection, in.Caller.ID)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	writeAPIError(w, report.Check())
	var out struct {
		Code      string                      `json:"code"`
		Outcome   string                      `json:"outcome"`
		Preflight collaboration.CodePreflight `json:"code_preflight"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil || w.Code != 409 || out.Code != "code_policy_unsupported" || out.Outcome != "not_applied" || !reflect.DeepEqual(out.Preflight, report) {
		t.Fatal(w.Code, w.Body.String(), err)
	}
}

func TestCodePolicyConversationPlanAndLaunch(t *testing.T) {
	m, in, _, env := collaborationSourceCLIFixture(t)
	in.CodePolicy = roomCodePolicy(in)
	in.DeliveryMode = "code"
	input := in.collaborationSelection
	input.Source = RoomIdentity{}
	input.TeamID, input.LeadRole, input.WorkerRoles = "", "", nil
	data, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runCollaborationCLI(t.Context(), []string{"plan"}, bytes.NewReader(data), &out, io.Discard, env); err != nil {
		t.Fatal(err, out.String())
	}
	var plan collaboration.CodePreflight
	if err := json.Unmarshal(out.Bytes(), &plan); err != nil || !slices.Contains(plan.Missing, "target_protection_unsupported") || !slices.Contains(plan.Missing, "safe_task_completion_unsupported") {
		t.Fatal(err, out.String())
	}
	out.Reset()
	err = runCollaborationCLI(t.Context(), []string{"launch", "--id", in.CreateID}, bytes.NewReader(launchImmediateSelection(t, input)), &out, io.Discard, env)
	if err == nil {
		t.Fatal("unsupported launch succeeded")
	}
	for _, expected := range []string{"code_policy_unsupported", "code_preflight=", "outcome=not_applied", "target_protection_unsupported", "safe_task_completion_unsupported"} {
		if !strings.Contains(err.Error(), expected) {
			t.Fatalf("CLI lost %s: %v", expected, err)
		}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, _, found, err := m.readCollaborationCreate(in.CreateID); found || err != nil {
		t.Fatal(found, err)
	}
}
