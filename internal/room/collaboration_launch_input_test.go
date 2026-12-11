package room

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func launchLinkInput(in collaborationCreateRequest) map[string]any {
	return map[string]any{"source_seq": in.SourceSeq, "task_url": in.Root.Instance + "/" + in.Root.Scope + "/issues/" + in.Root.NativeID, "delivery_mode": "task_branch"}
}

func launchLinkCLI(t *testing.T, env func(string) string, id string, input any) collaborationLaunchView {
	t.Helper()
	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := runCollaborationCLI(t.Context(), []string{"launch", "--id", id}, bytes.NewReader(body), &out, io.Discard, env); err != nil {
		t.Fatal(err, out.String())
	}
	var view collaborationLaunchView
	if err := json.Unmarshal(out.Bytes(), &view); err != nil {
		t.Fatal(err, out.String())
	}
	return view
}

func TestCollaborationLaunchLinkWithoutPlanAndReplay(t *testing.T) {
	m, in, _, env := collaborationSourceCLIFixture(t)
	input := launchLinkInput(in)
	first := launchLinkCLI(t, env, "link-only-launch", input)
	if first.Status != "dispatch_enabled" || first.Room == nil || first.RoomLink == "" || !strings.Contains(first.NextAction, "then finish") {
		t.Fatal(first)
	}
	m.mu.Lock()
	entry, _ := m.workspaceRoom(first.Room.RoomIdentity)
	config, err := m.readWorkspaceRoomConfig(entry)
	count, operations := len(m.index.Rooms), len(m.index.WorkspaceOperations)
	m.mu.Unlock()
	if err != nil || config.Collaboration.Request.Root != in.Root || config.Collaboration.Request.Integration != in.Integration || config.Collaboration.Request.PlatformID != in.PlatformID {
		t.Fatal("Go did not derive the exact authorized input", err)
	}
	again := launchLinkCLI(t, env, "link-only-launch", input)
	m.mu.Lock()
	defer m.mu.Unlock()
	if again.Room == nil || again.Room.RoomIdentity != first.Room.RoomIdentity || len(m.index.Rooms) != count || len(m.index.WorkspaceOperations) != operations {
		t.Fatal("lost response created replacement resources", again)
	}
}

func TestCollaborationLaunchMissingLinkHasNoExecutionEffects(t *testing.T) {
	m, in, _, env := collaborationSourceCLIFixture(t)
	before := len(m.index.Rooms)
	v := launchLinkCLI(t, env, "missing-link", map[string]any{"source_seq": in.SourceSeq})
	if v.Status != "needs_input" || len(v.Missing) != 1 || v.Missing[0] != "task_url" || v.Room != nil || v.Effects.Room != "not_started" || len(m.index.Rooms) != before || len(m.index.WorkspaceOperations) != 0 {
		t.Fatal(v)
	}
}

func TestCollaborationLaunchLinkMismatchAndBlockedRepository(t *testing.T) {
	for _, mode := range []string{"mismatch", "empty"} {
		t.Run(mode, func(t *testing.T) {
			m, in, dir, env := collaborationSourceCLIFixture(t)
			input := launchLinkInput(in)
			if mode == "mismatch" {
				root := in.Root
				root.NativeID = "999"
				input["root"] = root
			} else if err := os.WriteFile(filepath.Join(dir, "mode"), []byte("empty"), 0600); err != nil {
				t.Fatal(err)
			}
			before := len(m.index.Rooms)
			body, _ := json.Marshal(input)
			var out bytes.Buffer
			err := runCollaborationCLI(t.Context(), []string{"launch", "--id", "invalid-link-launch"}, bytes.NewReader(body), &out, io.Discard, env)
			if err == nil || mode == "empty" && !strings.Contains(err.Error(), "repository_empty") || len(m.index.Rooms) != before || len(m.index.WorkspaceOperations) != 0 {
				t.Fatal("invalid startup created execution resources", err, out.String())
			}
		})
	}
}

func TestCollaborationLaunchAccountCardAndContinuation(t *testing.T) {
	m, in, _, env := collaborationSourceCLIFixture(t)
	m.mu.Lock()
	file, err := m.readPlatforms()
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	account := file.Platforms[0]
	second := platformTestSave(t, m, managedPlatformRequest{ServiceEpoch: m.epoch, Caller: humanCaller, ID: strings.Repeat("e", 32), Name: "Another Scion account", Provider: account.Provider, URL: account.URL, CLIProfile: account.CLIProfile})
	_ = verifyScion(t, m, second)
	input := launchLinkInput(in)
	before := len(m.index.Rooms)
	v := launchLinkCLI(t, env, "account-choice-launch", input)
	if v.Status != "needs_input" || v.Selection == nil || v.Selection.Status != "waiting" || len(m.index.Rooms) != before || len(m.index.WorkspaceOperations) != 0 {
		t.Fatal("ambiguous account did not use an isolated choice", v)
	}
	again := launchLinkCLI(t, env, "account-choice-launch", input)
	if again.Selection == nil || *again.Selection != *v.Selection {
		t.Fatal("replay replaced account card", again)
	}
	input["platform_id"] = in.PlatformID
	if explicit := launchLinkCLI(t, env, "account-choice-launch", input); explicit.Status != "needs_input" || explicit.Selection == nil || *explicit.Selection != *v.Selection {
		t.Fatal("explicit input bypassed pending account choice", explicit)
	}
	delete(input, "platform_id")
	recovered := launchStatusCLI(t, env, "--id", "account-choice-launch")
	if recovered.Selection == nil || *recovered.Selection != *v.Selection {
		t.Fatal("lost account response cannot be recovered", recovered)
	}
	m.mu.Lock()
	source, _ := m.runtimeServiceLocked(in.Source)
	m.mu.Unlock()
	selection := platformSelectionRequest{ServiceInfo: source.info, Caller: humanCaller, OperationID: v.Selection.OperationID}
	selection.Version = 1
	selection.Draft = &platformSelectionDraft{PlatformID: in.PlatformID, PlatformVersion: in.PlatformVersion}
	updated := selectionCall(t, m, "update", selection, true)
	selection.Version, selection.Draft = updated.Version, nil
	selected := selectionCall(t, m, "submit", selection, true)
	if selected.Status != "completed" || len(m.index.Rooms) != before {
		t.Fatal("account selection started business work")
	}
	started := launchLinkCLI(t, env, "account-choice-launch", input)
	if started.Status != "dispatch_enabled" || started.Room == nil {
		t.Fatal("same launch did not consume original selection", started)
	}
}

func TestCollaborationLaunchConfirmationUsesCompactCard(t *testing.T) {
	m, in, _, env := collaborationSourceCLIFixture(t)
	// Explicit confirmation uses the same existing card even when Go can derive
	// a unique integration. The full policy/task bodies stay in the browser API.
	input := launchLinkInput(in)
	input["confirm_start"] = true
	before := len(m.index.Rooms)
	view := launchLinkCLI(t, env, "link-confirmation", input)
	if view.Status != "awaiting_confirmation" || view.Selection == nil || view.Startup != nil || len(m.index.Rooms) != before {
		t.Fatal(view)
	}
	m.mu.Lock()
	card, err := m.readCollaborationStartupLocked("link-confirmation")
	m.mu.Unlock()
	if err != nil || card.Selection.Integration != in.Integration || len(card.Tasks) == 0 || card.SourceAuthor != humanCaller.Author {
		t.Fatal("compact result lost original card evidence", err)
	}
	card.Tasks[0].Body = strings.Repeat("Long task body. ", 6000)
	m.mu.Lock()
	err = m.saveCollaborationStartupLocked(card)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	again := launchLinkCLI(t, env, "link-confirmation", input)
	if again.Selection == nil || *again.Selection != *view.Selection {
		t.Fatal("replay replaced startup card")
	}
	compact, _ := json.Marshal(again)
	if len(compact) > 2000 || bytes.Contains(compact, []byte("Long task body")) {
		t.Fatal("source receipt included the card's large diagnostic data")
	}
	// Omitting/changing the confirmation cannot bypass the pending human choice.
	input["confirm_start"] = false
	body, _ := json.Marshal(input)
	var out bytes.Buffer
	if err := runCollaborationCLI(t.Context(), []string{"launch", "--id", "link-confirmation"}, bytes.NewReader(body), &out, io.Discard, env); err == nil {
		t.Fatal("pending confirmation bypassed")
	}
	if len(m.index.Rooms) != before {
		t.Fatal("bypassed confirmation created a Room")
	}
	confirmed, err := m.controlCollaborationStartup(t.Context(), collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: humanCaller,
		OperationID: card.ID, Version: card.Version, DeliveryMode: "task_branch", Integration: card.Selection.Integration}, "startup-confirm")
	if err != nil {
		t.Fatal(err)
	}
	done := confirmed.(collaborationStartup)
	if done.Status != "completed" || done.Launch == nil || done.Launch.Control == nil {
		t.Fatal("card did not complete the original launch", done)
	}
	input["confirm_start"] = true
	replayed := launchLinkCLI(t, env, "link-confirmation", input)
	if replayed.Status != "dispatch_enabled" || replayed.Room == nil || replayed.Room.RoomIdentity != done.Launch.Room.RoomIdentity {
		t.Fatal("original input no longer recovers the confirmed card", replayed)
	}
	_, err = m.controlCollaboration(collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: replayed.Room.RoomIdentity, ServiceEpoch: m.epoch}, Caller: humanCaller,
		OperationID: "pause-confirmed-launch", Action: "pause_dispatch", ExpectedRevision: replayed.Control.Revision})
	if err != nil {
		t.Fatal(err)
	}
	paused := launchLinkCLI(t, env, "link-confirmation", input)
	if paused.Status != "dispatch_paused" || len(m.index.Rooms) != before+1 {
		t.Fatal("card replay hid or undid later human control", paused)
	}
}

func TestCollaborationLaunchIntegrationIDMustBeInOriginalScope(t *testing.T) {
	for _, id := range []string{"2", "999"} {
		t.Run(id, func(t *testing.T) {
			m, in, _, env := collaborationSourceCLIFixture(t)
			input := launchLinkInput(in)
			input["integration_id"] = id
			before := len(m.index.Rooms)
			body, _ := json.Marshal(input)
			var out bytes.Buffer
			err := runCollaborationCLI(t.Context(), []string{"launch", "--id", "integration-id-launch"}, bytes.NewReader(body), &out, io.Discard, env)
			if id == "2" {
				var view collaborationLaunchView
				if err != nil || json.Unmarshal(out.Bytes(), &view) != nil || view.Status != "dispatch_enabled" {
					t.Fatal(err, out.String())
				}
			} else if err == nil || len(m.index.Rooms) != before || len(m.index.WorkspaceOperations) != 0 {
				t.Fatal("integration outside the original Epic was admitted", err)
			}
		})
	}
}

func TestCollaborationLaunchCancelledAccountChoiceCannotBeBypassed(t *testing.T) {
	m, in, _, env := collaborationSourceCLIFixture(t)
	m.mu.Lock()
	file, err := m.readPlatforms()
	source, _ := m.runtimeServiceLocked(in.Source)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	account := file.Platforms[0]
	second := platformTestSave(t, m, managedPlatformRequest{ServiceEpoch: m.epoch, Caller: humanCaller, ID: strings.Repeat("e", 32), Name: "Another account", Provider: account.Provider, URL: account.URL, CLIProfile: account.CLIProfile})
	_ = verifyScion(t, m, second)
	input := launchLinkInput(in)
	before := len(m.index.Rooms)
	v := launchLinkCLI(t, env, "cancelled-account-launch", input)
	if v.Selection == nil {
		t.Fatal(v)
	}
	selectionCall(t, m, "cancel", platformSelectionRequest{ServiceInfo: source.info, Caller: humanCaller, OperationID: v.Selection.OperationID, Version: 1}, true)
	input["platform_id"] = in.PlatformID
	again := launchLinkCLI(t, env, "cancelled-account-launch", input)
	if again.Status != "startup_cancelled" || len(m.index.Rooms) != before || len(m.index.WorkspaceOperations) != 0 {
		t.Fatal("explicit input bypassed account cancellation", again)
	}
}

func TestCollaborationLaunchTaskURLCannotChangeInstanceOrScope(t *testing.T) {
	m, in, _, _ := collaborationSourceCLIFixture(t)
	for _, link := range []string{in.Root.Instance + "/other/repository/issues/1", "https://another.invalid/fixture/repo/issues/1", in.Root.Instance + "/fixture/repo/issues/1?token=x"} {
		if _, err := m.collaborationLaunchTaskURL(link, in.Root); err == nil {
			t.Fatal("mismatched link accepted")
		}
	}
	if _, err := m.collaborationLaunchTaskURL("not-a-link", taskapi.TaskRef{}); !errors.Is(err, ErrRequest) {
		t.Fatal(err)
	}
}

func TestCollaborationLaunchAmbiguousIntegrationNeedsHumanChoice(t *testing.T) {
	m, in, dir, env := collaborationSourceCLIFixture(t)
	file := filepath.Join(dir, "ls.json")
	var scope struct {
		Issues     []map[string]any `json:"issues"`
		TotalCount string           `json:"totalCount"`
	}
	data, err := os.ReadFile(file)
	if err != nil || json.Unmarshal(data, &scope) != nil || len(scope.Issues) == 0 {
		t.Fatal("invalid task fixture", err)
	}
	other := map[string]any{}
	for k, v := range scope.Issues[0] {
		other[k] = v
	}
	other["number"], other["title"] = "4", "Another final task"
	scope.Issues = append(scope.Issues, other)
	scope.TotalCount = "2"
	data, _ = json.Marshal(scope)
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	before := len(m.index.Rooms)
	v := launchLinkCLI(t, env, "ambiguous-integration", launchLinkInput(in))
	if v.Status != "awaiting_confirmation" || len(v.Missing) != 1 || v.Missing[0] != "integration" || v.Selection == nil || len(m.index.Rooms) != before || len(m.index.WorkspaceOperations) != 0 {
		t.Fatal("ambiguous integration was guessed", v)
	}
}
