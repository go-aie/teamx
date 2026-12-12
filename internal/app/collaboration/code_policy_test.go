package collaboration

import (
	"encoding/json"
	"errors"
	"reflect"
	"slices"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/identity"
)

func codePolicyFixture() (Definition, CodeCapabilities) {
	source := identity.RoomIdentity{RoomID: "source", RoomInstance: "generation"}
	repo := codeapi.RepositoryRef{Provider: "git", Instance: "local-store", RepositoryID: "repository"}
	access := codeapi.AccessRef{SpaceID: "space"}
	root := taskapi.TaskRef{Provider: "tasks", Instance: "task-store", Scope: "epic-scope", NativeID: "epic"}
	bindings := codeapi.Bindings{Task: codeapi.TaskBinding{Provider: root.Provider, Instance: root.Instance, Scope: root.Scope, Access: access},
		Repository: codeapi.RepositoryBinding{Repository: repo, Kind: "git", Access: access},
		Review:     codeapi.ReviewBinding{Provider: "reviews", Instance: "review-store", Scope: "review-space", Repository: repo, Access: access}}
	p := &CodePolicy{Version: CodePolicyVersion, SubtaskMergeMode: SubtaskMergeLeadReview, Bindings: bindings, Target: codeapi.BranchRef{Repository: repo, Name: "main"}, Epic: codeapi.BranchRef{Repository: repo, Name: "epics/unique"}, TaskBranchPrefix: "tasks/unique/", Strategy: codeapi.MergeCommit,
		Authorization: CodeAuthorization{Source: source, SourceSeq: 7, HumanID: "human", CreateEpic: true, MergeEpic: true}}
	d := Definition{Version: LeadFinishDefinitionVersion, CodePolicy: p, ID: "launch", Source: source, SourceSeq: 7, Root: root, Integration: root, Tasks: []taskapi.TaskRef{root}, Lead: identity.MemberIdentity{RoomIdentity: source, AgentID: "lead", MembershipID: "member"}, MaxParallelWorkers: 3, BranchScope: []string{"tasks/unique/*"}, OperationScope: []string{"code-workflow"}}
	return d, CodeCapabilities{Bindings: bindings, TaskAuthority: true, Repository: true, Reviews: true, MergeCommit: true, Closure: codeapi.ClosureGates{TargetProtection: true, SafeTaskCompletion: true}, ManagedWrites: true}
}
func TestCodePolicyIndependentBindingsAndFormat(t *testing.T) {
	d, c := codePolicyFixture()
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	if err := d.CodePolicy.Preflight(c).Check(); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(d)
	var restored Definition
	if err := json.Unmarshal(data, &restored); err != nil || !reflect.DeepEqual(d, restored) {
		t.Fatal(err, string(data))
	}
	for _, mutate := range []func(*Definition){
		func(d *Definition) { d.Version = 0 }, func(d *Definition) { d.Version = 99 },
		func(d *Definition) { d.CodePolicy.Version = 99 }, func(d *Definition) { d.CodePolicy.Bindings.Task.Scope = "repository" },
		func(d *Definition) { d.CodePolicy.Bindings.Review.Repository.RepositoryID = "other" },
		func(d *Definition) { d.CodePolicy.Bindings.Repository.Access.SpaceID = "foreign" },
		func(d *Definition) { d.CodePolicy.Authorization.SourceSeq++ },
		func(d *Definition) { d.CodePolicy.Strategy = "squash" },
		func(d *Definition) { d.CodePolicy.Epic = d.CodePolicy.Target },
		func(d *Definition) { d.CodePolicy.TaskBranchPrefix = "main" },
	} {
		d, _ := codePolicyFixture()
		mutate(&d)
		if d.Validate() == nil {
			t.Fatalf("accepted invalid policy: %+v", d)
		}
	}
	// Simulate an older decoder dropping the new fields: its required account
	// fields remain empty, so even an old Validate cannot admit this format.
	legacy := d
	legacy.CodePolicy = nil
	legacy.Version = 0
	if legacy.Validate() == nil {
		t.Fatal("new record readable as runnable legacy definition")
	}
	// Legacy JSON has no policy/version and gains neither review nor merge grants.
	d.CodePolicy = nil
	d.Version = 0
	d.PlatformID = "account"
	d.PlatformVersion = 1
	if err := d.Validate(); err != nil {
		t.Fatal(err)
	}
	data, _ = json.Marshal(d)
	restored = Definition{}
	if err := json.Unmarshal(data, &restored); err != nil || restored.CodePolicy != nil || restored.Validate() != nil {
		t.Fatal(err)
	}
	d.Version = LeadFinishDefinitionVersion
	if d.Validate() == nil {
		t.Fatal("new version without policy accepted")
	}
}
func TestCodePreflightMissingRequirements(t *testing.T) {
	d, all := codePolicyFixture()
	for _, tc := range []struct {
		reason string
		remove func(*CodeCapabilities)
	}{
		{"task_binding_unresolved", func(c *CodeCapabilities) { c.Bindings.Task.Access.PlatformID = "other" }},
		{"repository_binding_unresolved", func(c *CodeCapabilities) { c.Bindings.Repository.Repository.RepositoryID = "other" }},
		{"review_binding_unresolved", func(c *CodeCapabilities) { c.Bindings.Review.Scope = "other" }},
		{"task_authority_unsupported", func(c *CodeCapabilities) { c.TaskAuthority = false }},
		{"repository_workflow_unsupported", func(c *CodeCapabilities) { c.Repository = false }},
		{"review_workflow_unsupported", func(c *CodeCapabilities) { c.Reviews = false }},
		{"merge_commit_unsupported", func(c *CodeCapabilities) { c.MergeCommit = false }},
		{"target_protection_unsupported", func(c *CodeCapabilities) { c.Closure.TargetProtection = false }},
		{"safe_task_completion_unsupported", func(c *CodeCapabilities) { c.Closure.SafeTaskCompletion = false }},
		{"managed_code_workflow_unavailable", func(c *CodeCapabilities) { c.ManagedWrites = false }},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			c := all
			tc.remove(&c)
			r := d.CodePolicy.Preflight(c)
			if !reflect.DeepEqual(r.Missing, []string{tc.reason}) || !errors.Is(r.Check(), codeapi.ErrUnsupported) {
				t.Fatal(r)
			}
		})
	}
	all.Closure = codeapi.ClosureGates{}
	r := d.CodePolicy.Preflight(all)
	if !slices.Equal(r.Missing, []string{"target_protection_unsupported", "safe_task_completion_unsupported"}) {
		t.Fatal(r)
	}
	if !r.Summary.FinalAuthorizationRequired || r.Summary.DeploymentIncluded || !r.Summary.MandatoryReview || !r.Summary.IndependentVerification {
		t.Fatal(r)
	}
	d.CodePolicy.Authorization.MergeFinal = true
	if d.CodePolicy.Preflight(all).Summary.FinalAuthorizationRequired {
		t.Fatal("lost existing final grant")
	}
	// An authorization can never supply native protection or host implementation.
	d.CodePolicy.Authorization.CreateEpic = false
	if !slices.Contains(d.CodePolicy.Preflight(all).Missing, "epic_creation_not_authorized") {
		t.Fatal("missing creation grant accepted")
	}
}
func TestCodePolicyCannotUseLegacyRunner(t *testing.T) {
	d, _ := codePolicyFixture()
	_, err := NewRunner(d, Execution{}, nil, nil, nil, ExecutionHost{})
	if !errors.Is(err, codeapi.ErrUnsupported) {
		t.Fatal(err)
	}
}

func TestCodeServicesCannotEnableUnwiredRunner(t *testing.T) {
	d, all := codePolicyFixture()
	services := CodeServices{Bindings: all.Bindings, Closure: all.Closure, MergeCommit: true}
	if services.Capabilities().ManagedWrites {
		t.Fatal("service interfaces enabled durable steps")
	}
	_, err := NewRunner(d, Execution{}, nil, nil, nil, ExecutionHost{Code: &services})
	var refusal *CodePolicyUnsupported
	if !errors.As(err, &refusal) || !slices.Contains(refusal.Preflight.Missing, "managed_code_workflow_unavailable") {
		t.Fatal(err)
	}
}
