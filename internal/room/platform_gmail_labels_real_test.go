//go:build e2e

package room

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"

	builtin "github.com/go-aie/teamx/internal/app/builtinplatforms/gmail"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/gmail"
)

// Reopens an explicitly selected isolated G1a acceptance tree under its normal
// directory lock. No credential copies, login, mail reads or remote writes.
func TestRealGmailLabels(t *testing.T) {
	root, out := os.Getenv("TEAMX_GMAIL_LABELS_ROOT"), os.Getenv("TEAMX_GMAIL_LABELS_REPORT")
	if root == "" {
		t.Skip("explicit isolated Gmail acceptance tree required")
	}
	if !filepath.IsAbs(root) || !filepath.IsAbs(out) {
		t.Fatal("absolute isolated paths required")
	}
	raw, err := os.ReadFile(filepath.Join(root, "report.json"))
	if err != nil {
		t.Fatal(err)
	}
	var previous struct {
		Status       string `json:"status"`
		RoomID       string `json:"room_id"`
		RoomInstance string `json:"room_instance"`
	}
	if json.Unmarshal(raw, &previous) != nil || previous.Status != "google_and_metadata_passed" {
		t.Fatal("G1a acceptance receipt required")
	}
	t.Setenv("USER", humanCaller.ID)
	catalog, err := platforms.NewCatalog(builtin.Definition)
	if err != nil {
		t.Fatal(err)
	}
	m := testManagerWithCatalog(t, filepath.Join(root, "data"), managerTestProfiles(t), catalog)
	owner := RoomIdentity{RoomID: previous.RoomID, RoomInstance: previous.RoomInstance}
	svc := eventLiveService(t, &eventHarness{m: m, room: roomSummary{RoomIdentity: owner}})
	snapshot, err := svc.store.LoadRoom()
	if err != nil || len(snapshot.Members) == 0 {
		t.Fatal("saved member required", err)
	}
	member := snapshot.Members[0]
	m.mu.Lock()
	f, err := m.platforms.Load()
	m.mu.Unlock()
	if err != nil || len(f.Platforms) != 1 || f.Platforms[0].Provider != "gmail" {
		t.Fatal("single verified Gmail connection required", err)
	}
	p := f.Platforms[0]
	var reads, refreshes atomic.Int32
	m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
		allowed := r.Method == "GET" && r.URL.Host == "gmail.googleapis.com" && r.URL.Path == "/gmail/v1/users/me/labels" && len(r.URL.Query()) == 1 && r.URL.Query().Get("fields") == gmail.LabelFields && reads.Add(1) <= 4
		if r.Method == "POST" && r.URL.String() == "https://oauth2.googleapis.com/token" {
			allowed = refreshes.Add(1) <= 1
		}
		if !allowed {
			return nil, errors.New("outside labels-only acceptance scope")
		}
		return http.DefaultTransport.RoundTrip(r)
	})
	w := managerHTTP(m, "/v1/platform/gmail/gmail-labels", map[string]any{"service_epoch": m.epoch, "room_id": owner.RoomID, "room_instance": owner.RoomInstance, "caller": humanCaller, "platform_id": p.ID, "platform_version": p.Version})
	var human struct {
		Labels   []gmail.Label `json:"labels"`
		Complete bool          `json:"complete"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &human) != nil || !human.Complete || len(human.Labels) == 0 {
		t.Fatal("real human label query failed", w.Code)
	}
	client, endpoint := toolPipeServer(t, m)
	command, _ := catalog.QueryCommand("gmail-labels")
	var stdout, stderr bytes.Buffer
	if err = runAccountQueryCLI(t.Context(), []string{"--platform-id", p.ID, "--platform-version", strconv.FormatUint(p.Version, 10)}, &stdout, &stderr, cliToolEnv(endpoint, svc, member), client, command); err != nil {
		t.Fatal("real member CLI labels query failed", err)
	}
	var agent struct {
		Labels   []gmail.Label `json:"labels"`
		Complete bool          `json:"complete"`
	}
	if json.Unmarshal(stdout.Bytes(), &agent) != nil || !agent.Complete || len(agent.Labels) == 0 {
		t.Fatal("invalid real CLI directory")
	}
	// Persist counts and scope only, never names, IDs, mailbox identity or tokens.
	report, _ := json.MarshalIndent(map[string]any{"status": "passed", "real_google": true, "human_http": true, "member_cli": true, "human_label_count": len(human.Labels), "member_label_count": len(agent.Labels), "labels_gets": reads.Load(), "token_refreshes": refreshes.Load(), "mail_read": false, "remote_writes": false, "service_restarted": false}, "", "  ")
	if err = os.MkdirAll(filepath.Dir(out), 0700); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(out, append(report, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
}
