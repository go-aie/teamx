package room

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
)

func scionCodeInput(t *testing.T) (*roomManager, collaborationCreateRequest, string) {
	t.Helper()
	m, in, dir := collaborationMembersFixture(t)
	access, _, _ := accessFixture(t)
	m.mu.Lock()
	m.config.access = access
	m.mu.Unlock()
	in.CodePolicy = roomCodePolicy(in)
	in.DeliveryMode = "code"
	p := in.CodePolicy
	a := p.Bindings.Task.Access
	a.SpaceID = access.space.SpaceID
	r := codeapi.RepositoryRef{Provider: "scion", Instance: in.Root.Instance, RepositoryID: in.Root.Scope}
	p.Bindings = codeapi.Bindings{Task: codeapi.TaskBinding{Provider: in.Root.Provider, Instance: in.Root.Instance, Scope: in.Root.Scope, Access: a},
		Repository: codeapi.RepositoryBinding{Repository: r, Kind: "scion", Access: a},
		Review:     codeapi.ReviewBinding{Provider: "scion", Instance: r.Instance, Scope: r.RepositoryID, Repository: r, Access: a}}
	p.Target.Repository, p.Epic.Repository = r, r
	return m, in, dir
}
func TestCodeAssemblySelectedScionReadOwnersAndRefusal(t *testing.T) {
	parallelFixtureTest(t)
	m, in, dir := scionCodeInput(t)
	// UI connection capabilities are local facts and use the same completion
	// blockers as exact policy preflight, without starting an account process.
	options, err := m.collaborationOptions(collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{ServiceEpoch: in.ServiceEpoch, Caller: in.Caller}})
	if err != nil {
		t.Fatal(err)
	}
	rawOptions, _ := json.Marshal(options)
	var parsed struct {
		CodeWorkflows []collaborationCodeWorkflowOption `json:"code_workflows"`
	}
	if err := json.Unmarshal(rawOptions, &parsed); err != nil || len(parsed.CodeWorkflows) == 0 {
		t.Fatal(string(rawOptions), err)
	}
	for _, code := range parsed.CodeWorkflows {
		for _, missing := range []string{"target_protection_unsupported", "safe_task_completion_unsupported", "managed_code_workflow_unavailable"} {
			if !slices.Contains(code.Missing, missing) {
				t.Fatal(code)
			}
		}
	}
	if calls, _ := os.ReadFile(filepath.Join(dir, "calls")); len(calls) != 0 {
		t.Fatal("options performed remote I/O", string(calls))
	}
	// Task scope and code repository deliberately differ. Only the selected
	// repository binding may choose the native repository used by Workspace.
	p := in.CodePolicy
	p.Bindings.Repository.Repository.RepositoryID = "code/independent"
	p.Bindings.Review.Repository = p.Bindings.Repository.Repository
	p.Bindings.Review.Scope = "code/independent"
	p.Target.Repository = p.Bindings.Repository.Repository
	p.Epic.Repository = p.Bindings.Repository.Repository
	script, readErr := os.ReadFile(filepath.Join(dir, "scn"))
	if readErr != nil {
		t.Fatal(readErr)
	}
	script = []byte(strings.ReplaceAll(string(script), "'repo':'fixture/repo'", "'repo':args[args.index('--repo')+1]"))
	if err := os.WriteFile(filepath.Join(dir, "scn"), script, 0700); err != nil {
		t.Fatal(err)
	}
	report, err := m.inspectCollaborationCode(t.Context(), in.collaborationSelection, in.Caller, in.ServiceEpoch)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Sources) != 3 {
		t.Fatal(report)
	}
	for _, s := range report.Sources {
		if s.Status != "resolved" {
			t.Fatal(s, report.Missing)
		}
	}
	if report.Sources[0].ObservedAt.IsZero() || report.Sources[1].Head == nil || report.Sources[1].Head.Version.ID != "c1"+strings.Repeat("a", 64) || report.Sources[1].Head.Version.Repository.RepositoryID != "code/independent" {
		t.Fatal(report)
	}
	for _, reason := range []string{"task_binding_unresolved", "repository_binding_unresolved", "review_binding_unresolved"} {
		if slices.Contains(report.Missing, reason) {
			t.Fatal(report)
		}
	}
	for _, reason := range []string{"target_protection_unsupported", "safe_task_completion_unsupported"} {
		if !slices.Contains(report.Missing, reason) {
			t.Fatal(report)
		}
	}
	for _, s := range report.Steps {
		if s.Available {
			t.Fatal("unimplemented step exposed", s)
		}
	}
	_, err = m.createCollaboration(t.Context(), in)
	var refusal *collaboration.CodePolicyUnsupported
	if !errors.As(err, &refusal) {
		t.Fatal(err)
	}
	for _, s := range refusal.Preflight.Sources {
		if s.Status != "resolved" {
			t.Fatal(s)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "clones")); !os.IsNotExist(err) {
		t.Fatal("preflight cloned", err)
	}
	calls, _ := os.ReadFile(filepath.Join(dir, "calls"))
	if strings.Contains(string(calls), "switch") || strings.Contains(string(calls), "land") || strings.Contains(string(calls), "clone") {
		t.Fatal(string(calls))
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if _, _, found, err := m.readCollaborationCreate(in.CreateID); found || err != nil {
		t.Fatal(found, err)
	}
}
func TestCodeAssemblyIndependentAccountVersionAndSpace(t *testing.T) {
	parallelFixtureTest(t)
	for _, mode := range []string{"repository-version", "review-version", "space", "review-instance"} {
		t.Run(mode, func(t *testing.T) {
			m, in, _ := scionCodeInput(t)
			switch mode {
			case "repository-version":
				in.CodePolicy.Bindings.Repository.Access.PlatformVersion++
			case "review-version":
				in.CodePolicy.Bindings.Review.Access.PlatformVersion++
			case "space":
				in.CodePolicy.Bindings.Task.Access.SpaceID = "foreign"
				in.CodePolicy.Bindings.Repository.Access.SpaceID = "foreign"
				in.CodePolicy.Bindings.Review.Access.SpaceID = "foreign"
			case "review-instance":
				in.CodePolicy.Bindings.Review.Instance = "https://other.invalid"
			}
			report, err := m.inspectCollaborationCode(t.Context(), in.collaborationSelection, in.Caller, in.ServiceEpoch)
			if err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "repository-version":
				if report.Sources[0].Status != "resolved" || report.Sources[1].Status != "blocked" || report.Sources[2].Status != "resolved" {
					t.Fatal(report)
				}
			case "review-version", "review-instance":
				if report.Sources[0].Status != "resolved" || report.Sources[1].Status != "resolved" || report.Sources[2].Status != "blocked" {
					t.Fatal(report)
				}
			case "space":
				for _, s := range report.Sources {
					if s.Status != "blocked" {
						t.Fatal(report)
					}
				}
			}
			if report.Check() == nil {
				t.Fatal("invalid binding admitted")
			}
		})
	}
}

func TestCodeAssemblyConfigVersionAndLegacyIsolation(t *testing.T) {
	m, in, _ := collaborationMembersFixture(t)
	room := createCollaborationRoom(t, m, in)
	m.mu.Lock()
	e, err := m.workspaceRoom(room.RoomIdentity)
	if err != nil {
		m.mu.Unlock()
		t.Fatal(err)
	}
	c, err := m.readWorkspaceRoomConfig(e)
	m.mu.Unlock()
	if err != nil || validateCollaborationConfig(e, c) != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(c)
	var restored managedRoomConfig
	if err := json.Unmarshal(data, &restored); err != nil || restored.Collaboration.Definition.CodePolicy != nil || restored.Version != collaborationConfigVersion {
		t.Fatal(err)
	}
	p := roomCodePolicy(in)
	c.Version = codeCollaborationConfigVersion
	c.Collaboration.Request.DeliveryMode = "code"
	c.Collaboration.Request.CodePolicy = p
	c.Collaboration.Definition.CodePolicy = p
	c.Collaboration.Definition.Version = collaboration.CodeDefinitionVersion
	c.Collaboration.Definition.PlatformID = ""
	c.Collaboration.Definition.PlatformVersion = 0
	if err := validateCollaborationConfig(e, c); err != nil {
		t.Fatal(err)
	}
	if err := validateInitialization(e, roomInitialization{Config: c}, m.platformCatalog); err != nil {
		t.Fatal(err)
	}
	c.Version = collaborationConfigVersion
	if !errors.Is(validateCollaborationConfig(e, c), ErrVersion) {
		t.Fatal("code strategy embedded in old format")
	}
	c.Version = codeCollaborationConfigVersion
	c.Collaboration.Request.CodePolicy = nil
	if validateCollaborationConfig(e, c) == nil {
		t.Fatal("request/definition policy mismatch accepted")
	}
	if restored.Collaboration.Definition.CodePolicy != nil || restored.Version != collaborationConfigVersion {
		t.Fatal("legacy record mutated")
	}
}
