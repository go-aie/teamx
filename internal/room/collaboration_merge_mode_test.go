package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/platforms"
)

func enableMergeModeClosureFixture(t *testing.T, m *roomManager) {
	t.Helper()
	enableCodeStartupFixture(t, m, nil)
}

func enableCodeStartupFixture(t *testing.T, m *roomManager, repo codeapi.Repository) {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	// These merge-mode scenarios use one final leaf. The shared task fixture
	// includes an external prerequisite used by other scope tests; keep that
	// negative case there and give this valid launch a self-contained graph.
	file, err := m.platforms.Load()
	if err != nil || len(file.Platforms) != 1 || file.Platforms[0].CLIProfile == nil {
		t.Fatal("invalid merge-mode account fixture", err)
	}
	path := filepath.Join(filepath.Dir(file.Platforms[0].CLIProfile.Executable), "ls.json")
	data, err := os.ReadFile(path)
	var scope map[string]any
	if err != nil || json.Unmarshal(data, &scope) != nil {
		t.Fatal("invalid merge-mode scope fixture", err)
	}
	issues, ok := scope["issues"].([]any)
	if !ok || len(issues) != 1 {
		t.Fatal("expected one final leaf")
	}
	issues[0].(map[string]any)["relations"] = []any{}
	data, err = json.Marshal(scope)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	var factories []platforms.Factory
	for _, d := range m.platformCatalog.Definitions() {
		if repo != nil && d.Type.Provider == "scion" {
			repository := *d.CodeRepository
			repository.Bind = func(platforms.WorkspaceHost, codeapi.RepositoryBinding) (codeapi.Repository, error) { return repo, nil }
			d.CodeRepository = &repository
		}
		if d.CodeReviews != nil {
			reviews := *d.CodeReviews
			reviews.Combination = func(context.Context, platforms.SelectionAccess, codeapi.Bindings) (codeapi.ClosureGates, error) {
				return codeapi.ClosureGates{TargetProtection: true, SafeTaskCompletion: true}, nil
			}
			d.CodeReviews = &reviews
		}
		factories = append(factories, func() platforms.Definition { return d })
	}
	m.platformCatalog, err = platforms.NewCatalog(factories...)
	if err != nil {
		t.Fatal(err)
	}
}

func TestCollaborationMergeModeDefaultAndInputConflicts(t *testing.T) {
	parallelFixtureTest(t)
	m, req, _ := scionCodeInput(t)
	for _, mode := range []collaboration.SubtaskMergeMode{"", collaboration.SubtaskMergeLeadReview, collaboration.SubtaskMergeAuto} {
		in := req.collaborationSelection
		in.CodePolicy, in.SubtaskMergeMode = nil, mode
		resolved, err := m.resolveCollaborationDefaults(t.Context(), in, req.Caller, req.ServiceEpoch)
		want := mode
		if want == "" {
			want = collaboration.SubtaskMergeAuto
		}
		if err != nil || resolved.CodePolicy == nil || resolved.CodePolicy.Version != 2 || resolved.CodePolicy.SubtaskMergeMode != want || resolved.CodePolicy.Authorization.MergeFinal {
			t.Fatal(resolved, err)
		}
		advanced := resolved
		advanced.SubtaskMergeMode = want
		if again, err := m.resolveCollaborationDefaults(t.Context(), advanced, req.Caller, req.ServiceEpoch); err != nil || !reflect.DeepEqual(again.CodePolicy, resolved.CodePolicy) {
			t.Fatal("full/short policy disagree", err)
		}
	}
	for _, tc := range []struct {
		name   string
		mutate func(*collaborationSelection)
	}{
		{"unknown", func(in *collaborationSelection) { in.SubtaskMergeMode = "fast" }},
		{"conflict", func(in *collaborationSelection) { in.SubtaskMergeMode = collaboration.SubtaskMergeAuto }},
		{"missing_saved", func(in *collaborationSelection) { p := *in.CodePolicy; p.SubtaskMergeMode = ""; in.CodePolicy = &p }},
		{"branch_only", func(in *collaborationSelection) {
			in.CodePolicy = nil
			in.DeliveryMode = "task_branch"
			in.SubtaskMergeMode = collaboration.SubtaskMergeAuto
		}},
		{"non_code", func(in *collaborationSelection) {
			in.CodePolicy = nil
			in.DeliveryMode = "non_code"
			in.SubtaskMergeMode = collaboration.SubtaskMergeLeadReview
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			in := req.collaborationSelection
			tc.mutate(&in)
			if _, err := m.resolveCollaborationDefaults(t.Context(), in, req.Caller, req.ServiceEpoch); !errors.Is(err, ErrRequest) {
				t.Fatal("invalid input accepted", err)
			}
			if _, err := collaborationCodePreflight(in, req.Caller.ID); !errors.Is(err, ErrRequest) {
				t.Fatal("advanced preflight bypassed validation", err)
			}
		})
	}
}

func TestCollaborationMergeModeAuthenticatedCLIHTTPAndStartup(t *testing.T) {
	parallelFixtureTest(t)
	m, in, dir, env := collaborationSourceCLIFixture(t)
	enableMergeModeClosureFixture(t, m)
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	in.CodePolicy, in.DeliveryMode = nil, "code"
	rooms, operations := len(m.index.Rooms), len(m.index.WorkspaceOperations)
	for _, mode := range []collaboration.SubtaskMergeMode{"", collaboration.SubtaskMergeLeadReview, collaboration.SubtaskMergeAuto} {
		input := in.collaborationSelection
		input.SubtaskMergeMode, input.Source = mode, RoomIdentity{}
		raw, _ := json.Marshal(input)
		var out bytes.Buffer
		if err := runCollaborationCLI(t.Context(), []string{"plan"}, bytes.NewReader(raw), &out, io.Discard, env); err != nil {
			t.Fatal(err)
		}
		var cliPlan collaborationPreviewView
		if err := json.Unmarshal(out.Bytes(), &cliPlan); err != nil || cliPlan.CodePolicy == nil || cliPlan.CodePreflight == nil {
			t.Fatal(err, out.String())
		}
		// Use the authenticated source member from the same CLI identity endpoint.
		client := cliClient{endpoint: env("TEAMX_ENDPOINT"), http: &http.Client{}}
		id, err := client.identity(t.Context(), env("TEAMX_ROOM_ID"), env)
		if err != nil {
			t.Fatal(err)
		}
		w := managerHTTP(m, "/v1/collaboration/plan", collaborationConversationRequest{ServiceInfo: id.ServiceInfo, Caller: id.Caller, Input: input})
		var httpPlan collaborationPreviewView
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &httpPlan) != nil || !reflect.DeepEqual(cliPlan.CodePolicy, httpPlan.CodePolicy) || !reflect.DeepEqual(cliPlan.CodePreflight.Summary, httpPlan.CodePreflight.Summary) {
			t.Fatal("HTTP/CLI policies differ", w.Code, w.Body.String())
		}
		want := mode
		if want == "" {
			want = collaboration.SubtaskMergeAuto
		}
		if cliPlan.CodePolicy.SubtaskMergeMode != want || cliPlan.CodePreflight.Summary.ReviewedExecution == "" {
			t.Fatal(cliPlan)
		}
		if err := cliPlan.CodePreflight.Check(); err != nil {
			t.Fatal("connected merge mode refused", want, err)
		}
	}
	// Public auto launch creates the original confirmation card without workers.
	input := in.collaborationSelection
	input.Source, input.SubtaskMergeMode = RoomIdentity{}, collaboration.SubtaskMergeAuto
	view := launchLinkCLI(t, env, "merge-mode-auto", input)
	m.mu.Lock()
	card, err := m.readCollaborationStartupLocked("merge-mode-auto")
	m.mu.Unlock()
	if err != nil || view.Status != "awaiting_confirmation" || card.Preflight == nil || card.Preflight.Check() != nil || card.Selection.SubtaskMergeMode != collaboration.SubtaskMergeAuto {
		t.Fatal("auto startup unavailable", view, card, err)
	}
	if len(m.index.Rooms) != rooms || len(m.index.WorkspaceOperations) != operations {
		t.Fatal("preview/startup card created execution resources")
	}
	if calls, _ := os.ReadFile(filepath.Join(dir, "calls")); bytes.Contains(calls, []byte("clone")) || bytes.Contains(calls, []byte("land")) {
		t.Fatal(string(calls))
	}
}

func TestCollaborationMergeModeLegacyConfigRecovery(t *testing.T) {
	parallelFixtureTest(t)
	m, in, _ := scionCodeInput(t)
	enableMergeModeClosureFixture(t, m)
	in.OperationScope = []string{"code-workflow"}
	room := createCollaborationRoom(t, m, in)
	c, _ := readManagedRoom(t, m, room)
	m.mu.Lock()
	entry, err := m.workspaceRoom(room.RoomIdentity)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if c.Version != 6 || c.Collaboration.Definition.Version != 4 || c.Collaboration.Definition.CodePolicy.Version != 2 {
		t.Fatal("new format not fenced")
	}
	newConfig, _ := json.Marshal(c)
	// The old decoder can read JSON, but its outer version admission refuses it.
	var oldHeader struct {
		Version int `json:"version"`
	}
	if json.Unmarshal(newConfig, &oldHeader) != nil || oldHeader.Version <= 5 {
		t.Fatal("old build can run new format")
	}
	for _, mutate := range []func(*managedRoomConfig){
		func(c *managedRoomConfig) { c.Version = 4 },
		func(c *managedRoomConfig) { c.Version = 5 },
		func(c *managedRoomConfig) { c.Collaboration.Definition.Version = 3 },
		func(c *managedRoomConfig) { c.Version = 99 },
		func(c *managedRoomConfig) { c.Collaboration.Definition.Version = 2 },
		func(c *managedRoomConfig) {
			c.Collaboration.Definition.CodePolicy.SubtaskMergeMode = ""
			c.Collaboration.Request.CodePolicy.SubtaskMergeMode = ""
		},
	} {
		var bad managedRoomConfig
		if err := json.Unmarshal(newConfig, &bad); err != nil {
			t.Fatal(err)
		}
		mutate(&bad)
		if validateCollaborationConfig(entry, bad) == nil {
			t.Fatal("new policy accepted with a downgraded or corrupt saved format")
		}
	}
	c.Version = 5
	c.Collaboration.Definition.Version = 3
	// The earlier schema predates host-managed commits. A version-only
	// downgrade must fail before checking recovery of a genuine old preset.
	if validateCollaborationConfig(entry, c) == nil {
		t.Fatal("legacy format admitted managed commit")
	}
	c.Collaboration.Definition.ManagedCommit = false
	if err := validateCollaborationConfig(entry, c); err != nil || c.Collaboration.Definition.InitialExecutionVersion() != 4 {
		t.Fatal("legacy Lead finish config", err)
	}
	c.Version = 4
	c.Collaboration.Definition.Version = 2
	c.Collaboration.Definition.CodePolicy.Version = 1
	c.Collaboration.Definition.CodePolicy.SubtaskMergeMode = ""
	c.Collaboration.Request.CodePolicy.Version = 1
	c.Collaboration.Request.CodePolicy.SubtaskMergeMode = ""
	if err := validateCollaborationConfig(entry, c); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(m.roomDir(room.RoomID), "room-config.json")
	if err := m.store.save(path, c, maxPrivateFileBytes); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	in.CodePolicy = nil // Replay original default input after a build upgrade.
	result, err := m.createCollaboration(t.Context(), in)
	if err != nil || result.RoomIdentity != room.RoomIdentity {
		t.Fatal("legacy retry changed policy", result, err)
	}
	after, _ := os.ReadFile(path)
	if !bytes.Equal(before, after) {
		t.Fatal("reading/retrying migrated legacy config")
	}
	in.SubtaskMergeMode = collaboration.SubtaskMergeAuto
	if _, err := m.createCollaboration(t.Context(), in); !errors.Is(err, ErrRequest) {
		t.Fatal("legacy retry changed mode", err)
	}
	var restored managedRoomConfig
	if json.Unmarshal(after, &restored) != nil {
		t.Fatal("bad saved fixture")
	}
	restored.Collaboration.Definition.CodePolicy.SubtaskMergeMode = collaboration.SubtaskMergeAuto
	if validateCollaborationConfig(entry, restored) == nil {
		t.Fatal("auto smuggled into legacy policy")
	}
}
