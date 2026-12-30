package room

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

func launchLinkInput(in collaborationCreateRequest) map[string]any {
	return map[string]any{"source_seq": in.SourceSeq, "task_url": in.Root.Instance + "/" + in.Root.Scope + "/issues/" + in.Root.NativeID, "delivery_mode": "task_branch"}
}

func launchImmediateLinkInput(in collaborationCreateRequest) map[string]any {
	input := launchLinkInput(in)
	input["start_immediately"] = true
	return input
}

// Execution/recovery fixtures explicitly opt into immediate startup; ordinary
// requests exercise the default card through launchLinkInput instead.
func launchImmediateSelection(t *testing.T, input collaborationSelection) []byte {
	t.Helper()
	body, err := json.Marshal(struct {
		collaborationSelection
		StartImmediately bool `json:"start_immediately"`
	}{input, true})
	if err != nil {
		t.Fatal(err)
	}
	return body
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
	parallelFixtureTest(t)
	m, in, _, env := collaborationSourceCLIFixture(t)
	input := launchImmediateLinkInput(in)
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
	// The new default cannot add a card when recovering an accepted launch,
	// including a caller that no longer sends the transport-only immediate flag.
	delete(input, "start_immediately")
	again := launchLinkCLI(t, env, "link-only-launch", input)
	m.mu.Lock()
	defer m.mu.Unlock()
	if again.Room == nil || again.Room.RoomIdentity != first.Room.RoomIdentity || len(m.index.Rooms) != count || len(m.index.WorkspaceOperations) != operations {
		t.Fatal("lost response created replacement resources", again)
	}
}

func TestCollaborationLaunchMissingLinkHasNoExecutionEffects(t *testing.T) {
	parallelFixtureTest(t)
	m, in, _, env := collaborationSourceCLIFixture(t)
	before := len(m.index.Rooms)
	draft := launchLinkCLI(t, env, "missing-source", map[string]any{"source_seq": in.SourceSeq})
	if draft.Status != "needs_input" || len(draft.Missing) != 1 || draft.Missing[0] != "task_set" || !strings.Contains(draft.NextAction, "repository_url") || draft.Room != nil || draft.Effects.Room != "not_started" {
		t.Fatal(draft)
	}
	v := launchLinkCLI(t, env, "missing-link", map[string]any{"source_seq": in.SourceSeq, "platform_id": in.PlatformID, "platform_version": in.PlatformVersion})
	if v.Status != "needs_input" || len(v.Missing) != 1 || v.Missing[0] != "task_url" || v.Room != nil || v.Effects.Room != "not_started" || len(m.index.Rooms) != before || len(m.index.WorkspaceOperations) != 0 {
		t.Fatal(v)
	}
}

func TestCollaborationLaunchLinkMismatchAndBlockedRepository(t *testing.T) {
	parallelFixtureTest(t)
	for _, mode := range []string{"mismatch", "two-sources", "empty"} {
		t.Run(mode, func(t *testing.T) {
			m, in, dir, env := collaborationSourceCLIFixture(t)
			input := launchImmediateLinkInput(in)
			if mode == "mismatch" {
				root := in.Root
				root.NativeID = "999"
				input["root"] = root
			} else if mode == "two-sources" {
				delete(input, "delivery_mode")
				input["task_set"] = strings.Repeat("a", 64)
			} else if err := os.WriteFile(filepath.Join(dir, "mode"), []byte("empty"), 0600); err != nil {
				t.Fatal(err)
			}
			before := len(m.index.Rooms)
			body, _ := json.Marshal(input)
			var out bytes.Buffer
			err := runCollaborationCLI(t.Context(), []string{"launch", "--id", "invalid-link-launch"}, bytes.NewReader(body), &out, io.Discard, env)
			if mode == "two-sources" && (err == nil || !strings.Contains(err.Error(), "task_set")) {
				t.Fatal("expected task source conflict", err)
			}
			if err == nil || mode == "empty" && !strings.Contains(err.Error(), "repository_empty") || len(m.index.Rooms) != before || len(m.index.WorkspaceOperations) != 0 {
				t.Fatal("invalid startup created execution resources", err, out.String())
			}
		})
	}
}

func TestCollaborationLaunchAccountCardAndContinuation(t *testing.T) {
	parallelFixtureTest(t)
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
	ready := launchLinkCLI(t, env, "account-choice-launch", input)
	if ready.Status != "awaiting_confirmation" || ready.Selection == nil || len(m.index.Rooms) != before || len(m.index.WorkspaceOperations) != 0 {
		t.Fatal("account choice skipped startup confirmation", ready)
	}
	m.mu.Lock()
	card, err := m.readCollaborationStartupLocked("account-choice-launch")
	m.mu.Unlock()
	if err != nil || card.Selection.PlatformID != in.PlatformID {
		t.Fatal("startup lost selected account", err)
	}
	value, err := m.controlCollaborationStartup(t.Context(), collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: humanCaller, OperationID: card.ID, Version: card.Version,
		DeliveryMode: "task_branch", Integration: card.Selection.Integration}, "startup-confirm")
	if err != nil || value.(collaborationStartup).Status != "completed" {
		t.Fatal("confirmed account choice did not start original launch", err)
	}
}

func TestCollaborationLaunchConfirmationDefaultsAndCancellation(t *testing.T) {
	parallelFixtureTest(t)
	for _, variant := range []string{"minimal", "explicit_false", "forced_confirmation"} {
		t.Run(variant, func(t *testing.T) {
			m, in, dir, env := collaborationSourceCLIFixture(t)
			input := launchLinkInput(in)
			if variant == "explicit_false" {
				input["start_immediately"] = false
				input["confirm_start"] = false
			} else if variant == "forced_confirmation" {
				input["start_immediately"] = true
				input["confirm_start"] = true
			}
			rooms := len(m.index.Rooms)
			view := launchLinkCLI(t, env, "default-startup", input)
			if view.Status != "awaiting_confirmation" || view.Selection == nil || view.Room != nil || len(m.index.Rooms) != rooms || len(m.index.WorkspaceOperations) != 0 {
				t.Fatal("default/forced confirmation created execution resources", view)
			}
			m.mu.Lock()
			card, err := m.readCollaborationStartupLocked("default-startup")
			m.mu.Unlock()
			if err != nil || card.Selection.Integration != in.Integration {
				t.Fatal("default card lost derived integration", err)
			}
			_, err = m.controlCollaborationStartup(t.Context(), collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: humanCaller,
				OperationID: card.ID, Version: card.Version}, "startup-cancel")
			if err != nil {
				t.Fatal(err)
			}
			input["start_immediately"] = true
			if cancelled := launchLinkCLI(t, env, card.ID, input); cancelled.Status != "startup_cancelled" {
				t.Fatal("immediate startup bypassed cancellation", cancelled)
			}
			body, _ := json.Marshal(input)
			var out bytes.Buffer
			if err := runCollaborationCLI(t.Context(), []string{"launch", "--id", "replacement-startup"}, bytes.NewReader(body), &out, io.Discard, env); err == nil || !strings.Contains(err.Error(), "startup_confirmation_required") {
				t.Fatal("replacement ID bypassed cancelled card", err, out.String())
			}
			if len(m.index.Rooms) != rooms || len(m.index.WorkspaceOperations) != 0 {
				t.Fatal("cancellation created execution resources")
			}
			if _, err := os.Stat(filepath.Join(dir, "clones")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("waiting/cancelled startup cloned a repository", err)
			}
		})
	}
}

type startupResponseProbe struct {
	*httptest.ResponseRecorder
	deadline time.Time
}

func (w *startupResponseProbe) SetWriteDeadline(d time.Time) error {
	w.deadline = d
	return nil
}

func (w *startupResponseProbe) FlushError() error { return os.ErrDeadlineExceeded }

func TestCollaborationConfirmationLogsBufferedWriteFailure(t *testing.T) {
	var log bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	// Missing identity rejects the request before any storage or launch work.
	m := &roomManager{}
	for _, action := range []string{"startup-cancel", "startup-confirm"} {
		w := &startupResponseProbe{ResponseRecorder: httptest.NewRecorder()}
		r := httptest.NewRequest(http.MethodPost, "/v1/collaboration/"+action, strings.NewReader(`{"operation_id":"original"}`))
		start := time.Now()
		m.serveCollaboration(&spaceResponseWriter{ResponseWriter: w}, r)
		if action == "startup-cancel" {
			if !w.deadline.IsZero() || log.Len() != 0 {
				t.Fatal("ordinary request changed its deadline or flushed early")
			}
			continue
		}
		if w.deadline.Before(start.Add(95 * time.Second)) {
			t.Fatal("confirmation deadline does not cover the browser wait")
		}
		var record map[string]any
		if json.Unmarshal(log.Bytes(), &record) != nil || record["path"] != r.URL.Path || record["operation_id"] != "original" ||
			record["status"] != "error" || record["duration_ms"] == nil || record["error"] != os.ErrDeadlineExceeded.Error() {
			t.Fatal("missing confirmation write diagnostic", log.String())
		}
	}
}

func TestCollaborationLaunchDefaultConfirmationUsesCompactCard(t *testing.T) {
	parallelFixtureTest(t)
	m, in, dir, env := collaborationSourceCLIFixture(t)
	// The persisted card and the platform must agree at confirmation.
	path := filepath.Join(dir, "show.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data = bytes.Replace(data, []byte("Synthetic task body"), bytes.Repeat([]byte("Long task body. "), 6000), 1)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	// Complete input still waits for the human by default. Full policy/task
	// bodies stay in the browser API; Go derives the unique integration.
	input := launchLinkInput(in)
	input["integration_id"] = in.Integration.NativeID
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
	if !strings.Contains(card.Tasks[0].Body, "Long task body") {
		t.Fatal("large task body missing from card")
	}
	again := launchLinkCLI(t, env, "link-confirmation", input)
	if again.Selection == nil || *again.Selection != *view.Selection {
		t.Fatal("replay replaced startup card")
	}
	compact, _ := json.Marshal(again)
	if len(compact) > 2000 || bytes.Contains(compact, []byte("Long task body")) {
		t.Fatal("source receipt included the card's large diagnostic data")
	}
	// An explicit immediate flag cannot bypass an already pending human card.
	input["start_immediately"] = true
	if pending := launchLinkCLI(t, env, "link-confirmation", input); pending.Status != "awaiting_confirmation" || pending.Selection == nil || *pending.Selection != *view.Selection {
		t.Fatal("pending confirmation bypassed", pending)
	}
	if len(m.index.Rooms) != before {
		t.Fatal("bypassed confirmation created a Room")
	}
	// Expire the ordinary server deadline immediately, without sleeping through
	// a real preflight. Confirmation must still deliver the original receipt.
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.serveCollaboration(&spaceResponseWriter{ResponseWriter: w}, r)
	}))
	server.Config.WriteTimeout = time.Nanosecond
	server.Start()
	defer server.Close()
	body, err := json.Marshal(collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: humanCaller,
		OperationID: card.ID, Version: card.Version, DeliveryMode: "task_branch", Integration: card.Selection.Integration})
	if err != nil {
		t.Fatal(err)
	}
	resp, err := server.Client().Post(server.URL+"/v1/collaboration/startup-confirm", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var done collaborationStartup
	if err := json.NewDecoder(resp.Body).Decode(&done); err != nil || resp.StatusCode != http.StatusOK {
		t.Fatal(resp.Status, err)
	}
	if done.Status != "completed" || done.Launch == nil || done.Launch.Control == nil {
		t.Fatal("card did not complete the original launch", done)
	}
	delete(input, "start_immediately")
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
	parallelFixtureTest(t)
	for _, id := range []string{"2", "999"} {
		t.Run(id, func(t *testing.T) {
			m, in, _, env := collaborationSourceCLIFixture(t)
			input := launchImmediateLinkInput(in)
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
	parallelFixtureTest(t)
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
	parallelFixtureTest(t)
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
	parallelFixtureTest(t)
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
	v := launchLinkCLI(t, env, "ambiguous-integration", launchImmediateLinkInput(in))
	if v.Status != "awaiting_confirmation" || len(v.Missing) != 1 || v.Missing[0] != "integration" || v.Selection == nil || len(m.index.Rooms) != before || len(m.index.WorkspaceOperations) != 0 {
		t.Fatal("ambiguous integration was guessed", v)
	}
}

func TestCollaborationFinalScopeStartupRechecksGraph(t *testing.T) {
	parallelFixtureTest(t)
	m, in, dir, env := collaborationSourceCLIFixture(t)
	input := launchLinkInput(in)
	input["delivery_mode"] = "code"
	input["integration_id"] = in.Integration.NativeID
	before := len(m.index.Rooms)
	launchLinkCLI(t, env, "graph-confirmation", input)
	m.mu.Lock()
	card, err := m.readCollaborationStartupLocked("graph-confirmation")
	m.mu.Unlock()
	if err != nil || card.Preflight == nil || !strings.Contains(strings.Join(card.Preflight.Missing, " "), "#3") {
		t.Fatal("missing cross-scope task", err, card.Preflight)
	}
	path := filepath.Join(dir, "ls.json")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data = bytes.ReplaceAll(data, []byte(`"number": "3"`), []byte(`"number": "9"`))
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	_, err = m.controlCollaborationStartup(t.Context(), collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: in.Source, ServiceEpoch: m.epoch}, Caller: humanCaller, OperationID: card.ID, Version: card.Version, DeliveryMode: "code", SubtaskMergeMode: card.Selection.SubtaskMergeMode, TargetBranch: card.Selection.TargetBranch, Integration: in.Integration}, "startup-confirm")
	if err == nil || !strings.Contains(err.Error(), "#9") || len(m.index.Rooms) != before {
		t.Fatal("confirmation did not recheck current scope", err)
	}
}
