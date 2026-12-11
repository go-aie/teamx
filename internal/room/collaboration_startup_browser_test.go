package room

import (
	"encoding/json"
	"os"
	"os/exec"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration"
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
			fixture, _ := json.Marshal(map[string]any{"room": in.Source, "operation_id": card.ID, "variant": variant})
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
