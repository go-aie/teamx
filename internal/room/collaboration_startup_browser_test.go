package room

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"

	"github.com/go-aie/teamx/builtin/agents/codex"
	"github.com/go-aie/teamx/internal/app/collaboration"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
)

func TestCollaborationStartupCardBrowser(t *testing.T) {
	if os.Getenv("TEAMX_COLLABORATION_UI_BROWSER") != "1" {
		t.Skip("optional Chromium startup-card acceptance")
	}
	t.Setenv("USER", humanCaller.ID)
	for _, variant := range []string{"default", "explicit_auto", "legacy"} {
		t.Run(variant, func(t *testing.T) {
			m, in, _, env := collaborationSourceCLIFixture(t)
			in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
			in.DeliveryMode, in.ConfirmStart = "code", true
			if variant == "explicit_auto" {
				in.SubtaskMergeMode = collaboration.SubtaskMergeAuto
			}
			// Enter through the authenticated source CLI without confirm_start;
			// the default must actually create the card rendered by the browser.
			input := launchLinkInput(in)
			input["delivery_mode"] = "code"
			if variant == "explicit_auto" {
				input["subtask_merge_mode"] = "auto"
			}
			view := launchLinkCLI(t, env, in.CreateID, input)
			if view.Status != "awaiting_confirmation" {
				t.Fatal(view)
			}
			m.mu.Lock()
			card, err := m.readCollaborationStartupLocked(in.CreateID)
			m.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			if variant == "legacy" {
				card.Schema, card.Selection.SubtaskMergeMode = 1, ""
				m.mu.Lock()
				err = m.saveCollaborationStartupLocked(card)
				m.mu.Unlock()
				if err != nil {
					t.Fatal(err)
				}
			}
			rooms, workspaces := len(m.index.Rooms), len(m.index.WorkspaceOperations)
			server := browserTestServer(t, m)
			data := map[string]any{"room": in.Source, "operation_id": card.ID, "variant": variant}
			if variant == "default" {
				r, _ := newWorkerRouter(nil)
				a := m.config.access
				m.workers, err = r.attach(a, a.identity.Space.Roots.Data)
				if err != nil {
					t.Fatal(err)
				}
				r.origin = server.URL
				data["worker"] = server.URL + link.Prefix
				data["hello"] = link.Hello{Protocol: link.Protocol, MaxWorkers: 1, Adapter: "codex/v1", OS: "darwin", Arch: "arm64", Host: "user@mac", Capability: link.Execute}
				data["report"] = link.Report{Agent: "codex", Version: "0.179.0", Model: codex.Model, Effort: "high", EffortFromFile: true}
			}
			fixture, _ := json.Marshal(data)
			cmd := exec.CommandContext(t.Context(), "node", "testdata/collaboration_startup_browser.cjs", server.URL, string(fixture))
			if output, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("Chromium: %v\n%s", err, output)
			} else {
				t.Log(string(output))
			}
			m.mu.Lock()
			saved, err := m.readCollaborationStartupLocked(card.ID)
			if err != nil || saved.Status != "cancelled" || saved.Schema != card.Schema || saved.Selection.SubtaskMergeMode != card.Selection.SubtaskMergeMode || len(m.index.Rooms) != rooms || len(m.index.WorkspaceOperations) != workspaces {
				t.Errorf("refused startup changed execution resources or saved selection: %+v, %v", saved, err)
			}
			m.mu.Unlock()
		})
	}
}

func TestCollaborationStartupGuidanceAndNavigationBrowser(t *testing.T) {
	if os.Getenv("TEAMX_COLLABORATION_UI_BROWSER") != "1" {
		t.Skip("optional Chromium startup guidance/navigation acceptance")
	}
	t.Setenv("USER", humanCaller.ID)
	m, existing, _, _ := collaborationExecutionFixture(t, func(_ *service, _ MemberIdentity, ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, nil)
	var sourceID RoomIdentity
	for _, room := range m.index.Rooms {
		if !room.Selection.Collaboration {
			sourceID = room.RoomIdentity
		}
	}
	m.defaultRuntime = m.teams["software-development"].Runtime
	m.teams = map[string]teamDefinition{}
	message := "请确认本次 **协作设置**，然后开始协作。"
	request := collaborationBrowserLaunchRequest(t, m, sourceID, existing.RoomIdentity, "引导导航验收", "startup-guidance-browser")
	request.Message, request.StartImmediately = message, false
	if _, err := m.collaborationConversation(t.Context(), request, "launch"); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	source, _ := m.runtimeServiceLocked(sourceID)
	m.mu.Unlock()
	before, _ := source.store.LoadRoom()
	// The model component is controlled: after the human confirms, prepare and
	// start its real fixture Assignment through the original backend APIs.
	server := browserTestServer(t, m, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/collaboration/startup-confirm" {
			m.ServeHTTP(w, r)
			return
		}
		recorder := httptest.NewRecorder()
		m.ServeHTTP(recorder, r)
		var card collaborationStartup
		if recorder.Code == 200 && json.Unmarshal(recorder.Body.Bytes(), &card) == nil && card.Status == "completed" {
			target := card.Launch.Room.RoomIdentity
			activateBrowserWorker(t, m, target, card.Selection)
		}
		for k, values := range recorder.Header() {
			w.Header()[k] = values
		}
		w.WriteHeader(recorder.Code)
		_, _ = w.Write(recorder.Body.Bytes())
	}))
	fixture, _ := json.Marshal(map[string]any{"room": sourceID, "operation_id": request.OperationID, "message": message})
	cmd := exec.CommandContext(t.Context(), "node", "testdata/collaboration_startup_guidance_browser.cjs", server.URL, string(fixture))
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("Chromium: %v\n%s", err, output)
	} else {
		t.Log(string(output))
	}
	m.mu.Lock()
	saved, err := m.readCollaborationStartupLocked(request.OperationID)
	m.mu.Unlock()
	if err != nil || saved.Status != "completed" || saved.Message != message || saved.Launch == nil || saved.Launch.Room == nil {
		t.Fatal("completed card lost guidance/Room reference", saved, err)
	}
	after, _ := source.store.LoadRoom()
	if before.LatestSeq != after.LatestSeq {
		t.Fatal("startup posted a separate message to the source conversation")
	}
}

func activateBrowserWorker(t *testing.T, m *roomManager, target RoomIdentity, selection collaborationSelection) {
	t.Helper()
	m.mu.Lock()
	loop := m.collaborationDispatchers[target]
	if loop != nil {
		loop.cancel()
	}
	m.mu.Unlock()
	if loop != nil {
		<-loop.done
	}
	m.mu.Lock()
	journal, err := m.loadCollaborationJournal(target)
	m.mu.Unlock()
	if err == nil && len(journal.Assignments) == 0 {
		_, err = m.changeCollaborationMember(collaborationMemberRequest{RoomIdentity: target, ServiceEpoch: m.epoch, Caller: humanCaller, OperationID: "browser-worker-prepare", ExpectedRevision: journal.Revision, Task: selection.Integration, Preset: collaborationWorkerID}, "prepare")
	}
	m.mu.Lock()
	journal, readErr := m.loadCollaborationJournal(target)
	m.mu.Unlock()
	if err == nil && readErr == nil && len(journal.Assignments) == 1 {
		_, err = m.startCollaborationExecution(collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: target, ServiceEpoch: m.epoch}, Caller: humanCaller, AssignmentID: journal.Assignments[0].ID, OperationID: "browser-worker-start", ExpectedRevision: journal.Revision})
	}
	if err != nil || readErr != nil {
		t.Errorf("controlled worker activation: %v %v", err, readErr)
	}
}
