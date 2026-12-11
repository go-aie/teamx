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
	"slices"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/platforms"
)

func enableMergeModeClosureFixture(t *testing.T, m *roomManager) {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	var factories []platforms.Factory
	for _, d := range m.platformCatalog.Definitions() {
		if d.CodeReviews != nil {
			reviews := *d.CodeReviews
			reviews.Combination = func(context.Context, platforms.SelectionAccess, codeapi.Bindings) (codeapi.ClosureGates, error) {
				return codeapi.ClosureGates{TargetProtection: true, SafeTaskCompletion: true}, nil
			}
			d.CodeReviews = &reviews
		}
		factories = append(factories, func() platforms.Definition { return d })
	}
	var err error
	m.platformCatalog, err = platforms.NewCatalog(factories...)
	if err != nil {
		t.Fatal(err)
	}
}

func TestCollaborationMergeModeDefaultAndInputConflicts(t *testing.T) {
	m, req, _ := scionCodeInput(t)
	for _, mode := range []collaboration.SubtaskMergeMode{"", collaboration.SubtaskMergeLeadReview, collaboration.SubtaskMergeAuto} {
		in := req.collaborationSelection
		in.CodePolicy, in.SubtaskMergeMode = nil, mode
		resolved, err := m.resolveCollaborationDefaults(t.Context(), in, req.Caller, req.ServiceEpoch)
		want := mode
		if want == "" {
			want = collaboration.SubtaskMergeLeadReview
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

func TestCollaborationMergeModeAuthenticatedCLIHTTPAndLaunchGate(t *testing.T) {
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
			want = collaboration.SubtaskMergeLeadReview
		}
		if cliPlan.CodePolicy.SubtaskMergeMode != want {
			t.Fatal(cliPlan)
		}
		if mode == collaboration.SubtaskMergeAuto {
			if !slices.Equal(cliPlan.CodePreflight.Missing, []string{"automatic_subtask_merge_unavailable"}) {
				t.Fatal(cliPlan.CodePreflight)
			}
			for range 2 {
				out.Reset()
				err := runCollaborationCLI(t.Context(), []string{"launch", "--id", "merge-mode-auto"}, bytes.NewReader(launchImmediateSelection(t, input)), &out, io.Discard, env)
				if err == nil || !strings.Contains(err.Error(), "automatic_subtask_merge_unavailable") || !strings.Contains(err.Error(), "not_applied") {
					t.Fatal(err)
				}
			}
			in.SubtaskMergeMode = mode
			w := managerHTTP(m, "/v1/collaboration/create", in)
			if w.Code != 409 || !strings.Contains(w.Body.String(), "automatic_subtask_merge_unavailable") {
				t.Fatal(w.Code, w.Body.String())
			}
		}
	}
	if len(m.index.Rooms) != rooms || len(m.index.WorkspaceOperations) != operations {
		t.Fatal("preview/refusal created execution resources")
	}
	if calls, _ := os.ReadFile(filepath.Join(dir, "calls")); bytes.Contains(calls, []byte("clone")) || bytes.Contains(calls, []byte("land")) {
		t.Fatal(string(calls))
	}
}

func TestCollaborationMergeModeLegacyConfigRecovery(t *testing.T) {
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
	if c.Version != 5 || c.Collaboration.Definition.Version != 3 || c.Collaboration.Definition.CodePolicy.Version != 2 {
		t.Fatal("new format not fenced")
	}
	newConfig, _ := json.Marshal(c)
	// The old decoder can read JSON, but its outer version admission refuses it.
	var oldHeader struct {
		Version int `json:"version"`
	}
	if json.Unmarshal(newConfig, &oldHeader) != nil || oldHeader.Version <= 4 {
		t.Fatal("old build can run new format")
	}
	for _, mutate := range []func(*managedRoomConfig){
		func(c *managedRoomConfig) { c.Version = 4 },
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
