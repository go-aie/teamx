package room

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// The selected Catalog, authenticated CLI/HTTP and account subprocess are real;
// remote facts are controlled. Partial Scion adapters must give every entry the
// same complete-workflow refusal, including when bindings resolve successfully.
func TestCodeEntrySelectedScionRefusalAndLegacyPlan(t *testing.T) {
	m, in, dir, env := collaborationSourceCLIFixture(t)
	in.CodePolicy = roomCodePolicy(in)
	in.DeliveryMode = "code"
	p := in.CodePolicy
	a := p.Bindings.Task.Access
	a.SpaceID = m.config.access.space.SpaceID
	repository := codeapi.RepositoryRef{Provider: "scion", Instance: in.Root.Instance, RepositoryID: in.Root.Scope}
	p.Bindings = codeapi.Bindings{
		Task:       codeapi.TaskBinding{Provider: in.Root.Provider, Instance: in.Root.Instance, Scope: in.Root.Scope, Access: a},
		Repository: codeapi.RepositoryBinding{Repository: repository, Kind: "scion", Access: a},
		Review:     codeapi.ReviewBinding{Provider: "scion", Instance: repository.Instance, Scope: repository.RepositoryID, Repository: repository, Access: a},
	}
	p.Target.Repository, p.Epic.Repository = repository, repository
	m.mu.Lock()
	rooms, runtimes, operations := len(m.index.Rooms), len(m.runtimes), len(m.index.WorkspaceOperations)
	m.mu.Unlock()
	preview := managerHTTP(m, "/v1/collaboration/preview", collaborationUIRequest{
		collaborationMemberRequest: collaborationMemberRequest{RoomIdentity: in.Source, ServiceEpoch: in.ServiceEpoch, Caller: in.Caller},
		Root:                       in.Root, Integration: in.Integration, PlatformID: in.PlatformID, PlatformVersion: in.PlatformVersion, CodePolicy: p,
	})
	var expected collaboration.CodePreflight
	if err := json.Unmarshal(preview.Body.Bytes(), &expected); err != nil || preview.Code != http.StatusOK {
		t.Fatal(preview.Code, preview.Body.String(), err)
	}
	if len(expected.Sources) != 3 || len(expected.Steps) != 7 {
		t.Fatal("incomplete workflow preflight", expected)
	}
	for _, source := range expected.Sources {
		if source.Status != "resolved" {
			t.Fatal("did not exercise resolved native bindings", expected)
		}
	}
	for _, missing := range []string{"target_protection_unsupported", "safe_task_completion_unsupported"} {
		if !slices.Contains(expected.Missing, missing) {
			t.Fatal(expected)
		}
	}
	for _, step := range expected.Steps {
		if step.Available {
			t.Fatal("partial adapter exposed a daily workflow", step)
		}
	}
	input := in.collaborationSelection
	input.Source, input.TeamID, input.LeadRole, input.WorkerRoles = RoomIdentity{}, "", "", nil
	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runCollaborationCLI(t.Context(), []string{"plan"}, bytes.NewReader(body), &out, io.Discard, env); err != nil {
		t.Fatal(err, out.String())
	}
	var planned collaboration.CodePreflight
	if err := json.Unmarshal(out.Bytes(), &planned); err != nil || !reflect.DeepEqual(planned.Missing, expected.Missing) || !reflect.DeepEqual(planned.Summary, expected.Summary) || !reflect.DeepEqual(planned.Steps, expected.Steps) {
		t.Fatal("UI/CLI preflight disagree", err, out.String())
	}
	for range 2 {
		out.Reset()
		err := runCollaborationCLI(t.Context(), []string{"launch", "--id", in.CreateID}, bytes.NewReader(launchImmediateSelection(t, input)), &out, io.Discard, env)
		if err == nil {
			t.Fatal("incomplete workflow launched")
		}
		for _, reason := range append([]string{"code_policy_unsupported", "outcome=not_applied"}, expected.Missing...) {
			if !strings.Contains(err.Error(), reason) {
				t.Fatal("launch lost refusal detail", reason, err)
			}
		}
	}
	m.mu.Lock()
	_, _, found, readErr := m.readCollaborationCreate(in.CreateID)
	changed := len(m.index.Rooms) != rooms || len(m.runtimes) != runtimes || len(m.index.WorkspaceOperations) != operations
	m.mu.Unlock()
	if found || readErr != nil || changed {
		t.Fatal("refused launch persisted resources or fell back to legacy", found, readErr, changed)
	}
	if _, err := os.Stat(filepath.Join(dir, "clones")); !os.IsNotExist(err) {
		t.Fatal("refused launch cloned", err)
	}
	calls, err := os.ReadFile(filepath.Join(dir, "calls"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	for _, write := range []string{`"clone"`, `"switch"`, `"land"`, `"claim"`, `"create"`, `"push"`} {
		if strings.Contains(string(calls), write) {
			t.Fatal("refused launch invoked native write", string(calls))
		}
	}
	// A separate ordinary request retains its original plan semantics.
	input.CodePolicy = nil
	input.DeliveryMode = "task_branch"
	body, _ = json.Marshal(input)
	out.Reset()
	if err := runCollaborationCLI(t.Context(), []string{"plan"}, bytes.NewReader(body), &out, io.Discard, env); err != nil {
		t.Fatal("legacy plan regressed", err, out.String())
	}
	var legacy struct {
		Root       taskapi.TaskRef           `json:"root"`
		CodePolicy *collaboration.CodePolicy `json:"code_policy"`
	}
	if err := json.Unmarshal(out.Bytes(), &legacy); err != nil || legacy.CodePolicy != nil || legacy.Root != in.Root {
		t.Fatal("code policy leaked into ordinary plan", err, out.String())
	}
}
