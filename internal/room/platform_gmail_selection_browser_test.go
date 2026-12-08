//go:build integration || e2e

package room

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func runGmailSelectionBrowser(t *testing.T, endpoint string, s platformSelectionView, choose, out string, verify bool) {
	t.Helper()
	in, _ := json.Marshal(map[string]any{"operation_id": s.ID, "room_id": s.RoomID, "room_instance": s.RoomInstance, "choose_id": choose, "verify": verify})
	script, _ := filepath.Abs("../web/tests/gmail_label_selection_browser.mjs")
	ctx, cancel := context.WithTimeout(t.Context(), 70*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", script, endpoint, string(in), out)
	if data, err := cmd.CombinedOutput(); err != nil {
		t.Fatal("Gmail Chromium", err, string(data))
	} else {
		t.Log(string(data))
	}
}
func TestGmailLabelSelectionConversationBrowser(t *testing.T) {
	if os.Getenv("TEAMX_GMAIL_SELECTION_BROWSER") != "1" {
		t.Skip("opt-in local Chromium with controlled Gmail metadata")
	}
	t.Setenv("USER", humanCaller.ID)
	var server *httptest.Server
	m, svc, member, req, _ := gmailSelectionFixture(t, true, func(m *roomManager, svc *service) { server = browserTestServer(t, m) })
	s := selectionCall(t, m, "start", req, false)
	defer server.Close()
	m.config.endpoint = server.URL
	svc.endpoint = server.URL
	out := os.Getenv("TEAMX_GMAIL_SELECTION_OUTPUT")
	if out == "" {
		out = t.TempDir()
	}
	runGmailSelectionBrowser(t, server.URL, s, "opaque-work", out, false)
	completed := selectionCall(t, m, "status", selectionQuery(req, false), false)
	apply := gmailSelectionApplyRequest(t, member, completed)
	w := managerHTTP(m, "/v1/platforms/member/notifications", apply)
	var receipt platformMemberOperation
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &receipt) != nil || receipt.Status != "completed" {
		t.Fatal(w.Code, w.Body.String())
	}
	runGmailSelectionBrowser(t, server.URL, completed, "opaque-work", out, true)
}
