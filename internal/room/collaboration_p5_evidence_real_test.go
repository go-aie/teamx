//go:build collaboration_real && (darwin || linux)

package room

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/app/collaboration"
)

// Read-only audit: no model starts, remote requests or writes to the Room.
// Assertions on saved acceptance alone cannot prove independent execution.
func TestCollaborationP5LeadEvidenceExisting(t *testing.T) {
	out := os.Getenv("TEAMX_COLLABORATION_EVIDENCE_DIR")
	if out == "" {
		t.Skip("explicit existing P5 evidence directory required")
	}
	if !filepath.IsAbs(out) {
		t.Fatal("absolute evidence path required")
	}
	data, err := os.ReadFile(filepath.Join(out, "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	var report struct {
		Status     string                        `json:"status"`
		Autonomous bool                          `json:"autonomous_lead"`
		Room       RoomIdentity                  `json:"room"`
		Results    []collaboration.ExecutionView `json:"results"`
	}
	if err := json.Unmarshal(data, &report); err != nil {
		t.Fatal(err)
	}
	if report.Status != "passed" || !report.Autonomous || len(report.Results) != 3 {
		t.Fatal("not a successful autonomous three-task run")
	}
	roomDir := filepath.Join(out, "rooms", "rooms", report.Room.RoomID)
	configData, err := os.ReadFile(filepath.Join(roomDir, "room-config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var config managedRoomConfig
	if err := json.Unmarshal(configData, &config); err != nil || config.Collaboration == nil {
		t.Fatal("missing frozen definition", err)
	}
	lead := config.Collaboration.Definition.Lead
	paths, err := filepath.Glob(filepath.Join(roomDir, "agents", lead.MembershipID, "session.json.dsh*", "home", "sessions", "*", "*", "session.v4.jsonl.zstd"))
	if err != nil || len(paths) == 0 {
		t.Fatal("missing original lead session", err)
	}
	var raw []byte
	for _, p := range paths {
		b, err := exec.CommandContext(t.Context(), "zstd", "-dc", p).Output()
		if err != nil {
			t.Fatal(err)
		}
		raw = append(raw, b...)
	}
	type call struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
		ID        string `json:"callId"`
	}
	calls := map[string]call{}
	verified := 0
	actualTests := regexp.MustCompile(`Ran [1-9][0-9]* tests?`)
	for _, line := range bytes.Split(raw, []byte{'\n'}) {
		if len(line) == 0 {
			continue
		}
		var row struct {
			Type string `json:"type"`
			Data struct {
				call
				Message struct {
					ID      string `json:"toolCallId"`
					Content []struct {
						Text string `json:"text"`
					} `json:"content"`
				} `json:"message"`
			} `json:"data"`
		}
		if err := json.Unmarshal(line, &row); err != nil {
			t.Fatal(err)
		}
		if row.Type == "tool/call" {
			calls[row.Data.ID] = row.Data.call
		}
		if row.Type == "tool/result" {
			c := calls[row.Data.Message.ID]
			var arguments struct {
				Command string `json:"command"`
			}
			if json.Unmarshal([]byte(c.Arguments), &arguments) != nil || c.Name != "bash" || !strings.Contains(arguments.Command, "python3 -m unittest") {
				continue
			}
			for _, block := range row.Data.Message.Content {
				if strings.Contains(block.Text, "OK") && actualTests.MatchString(block.Text) && !strings.Contains(block.Text, "FAILED") {
					verified += len(actualTests.FindAllString(block.Text, -1))
				}
			}
		}
	}
	if verified < 3 {
		t.Fatal("missing three actual lead unittest tool results", verified)
	}
	for _, result := range report.Results {
		if result.Phase != "completed" || !result.LocalSettled || result.Delivery == nil || result.CurrentAcceptanceID == "" {
			t.Fatal("incomplete execution")
		}
		found := false
		for _, a := range result.Acceptances {
			if a.ID != result.CurrentAcceptanceID {
				continue
			}
			found = true
			if a.Reviewer != "agent:"+lead.AgentID+"/"+lead.MembershipID || a.DeliveryID != result.DeliveryID || a.DeliveryDigest != result.DeliveryDigest {
				t.Fatal("wrong acceptance owner/version")
			}
		}
		if !found || !bytes.Contains(raw, []byte(result.Delivery.Commit)) {
			t.Fatal("missing exact delivery in actual model session")
		}
	}
	t.Logf("Original lead session SHA-256 %x; %d independent unittest results; three exact lead-owned accepted and settled deliveries", sha256.Sum256(raw), verified)
	// Only an audit artifact is written; the retained Room/report remain unchanged.
	evidence := map[string]any{"status": "passed", "lead": lead, "sessions": len(paths), "unittest_results": verified, "session_sha256": fmt.Sprintf("%x", sha256.Sum256(raw))}
	b, _ := json.MarshalIndent(evidence, "", "  ")
	if err := os.WriteFile(filepath.Join(out, "lead-evidence-audit.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
}
