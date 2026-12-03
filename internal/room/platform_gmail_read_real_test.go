//go:build e2e

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"text/template"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
	builtin "github.com/go-aie/teamx/internal/app/builtinplatforms/gmail"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/gmail"
)

// Explicitly opt in to the agreed bound: two INBOX ID pages of one, one message
// body, and its thread. Uses the existing normal G1a authorization, not a copy
// of tokens or manufactured bindings. Reports never contain mailbox content.
func TestRealGmailPersonalReadTools(t *testing.T) {
	root := os.Getenv("TEAMX_GMAIL_READ_ROOT")
	out := os.Getenv("TEAMX_GMAIL_READ_REPORT")
	if root == "" {
		t.Skip("opt-in bounded real Gmail body acceptance")
	}
	if !filepath.IsAbs(root) || !filepath.IsAbs(out) || os.Getenv("TEAMX_GMAIL_READ_CONSENT") != "inbox-two-pages-one-message-and-thread" {
		t.Fatal("explicit scope and absolute evidence paths required")
	}
	b, e := os.ReadFile(filepath.Join(root, "report.json"))
	if e != nil {
		t.Fatal(e)
	}
	var previous struct {
		Status       string `json:"status"`
		RoomID       string `json:"room_id"`
		RoomInstance string `json:"room_instance"`
	}
	if json.Unmarshal(b, &previous) != nil || previous.Status != "google_and_metadata_passed" {
		t.Fatal("normal G1a authorization receipt required")
	}
	if e = os.MkdirAll(out, 0700); e != nil {
		t.Fatal(e)
	}
	if os.Getenv("TEAMX_GMAIL_READ_BROWSER") == "1" {
		if e = os.Remove(filepath.Join(out, "browser-done")); e != nil && !os.IsNotExist(e) {
			t.Fatal(e)
		}
	}
	t.Setenv("USER", humanCaller.ID)
	catalog, e := platforms.NewCatalog(builtin.Definition)
	if e != nil {
		t.Fatal(e)
	}
	m := testManagerWithCatalog(t, filepath.Join(root, "data"), managerTestProfiles(t), catalog)
	cfg, e := readStartupConfig(filepath.Join(root, "config.toml"), true, false)
	if e != nil {
		t.Fatal(e)
	}
	access, e := newServerAccess(cfg, "http://127.0.0.1:18094")
	if e != nil {
		t.Fatal(e)
	}
	access.disabled = true
	bindFixtureAccessSubject(access, humanCaller.ID)
	m.config.access = access
	owner := RoomIdentity{RoomID: previous.RoomID, RoomInstance: previous.RoomInstance}
	svc := eventLiveService(t, &eventHarness{m: m, room: roomSummary{RoomIdentity: owner}})
	snapshot, e := svc.store.LoadRoom()
	if e != nil {
		t.Fatal(e)
	}
	member := snapshot.Members[0]
	m.mu.Lock()
	f, e := m.platforms.Load()
	m.mu.Unlock()
	if e != nil {
		t.Fatal(e)
	}
	record := f.Platforms[0]
	var auditMu sync.Mutex
	audit := []map[string]any{}
	searches, reads, threads := 0, 0, 0
	messageID, threadID := "", ""
	m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
		auditMu.Lock()
		defer auditMu.Unlock()
		allowed := r.Method == "POST" && r.URL.String() == "https://oauth2.googleapis.com/token"
		if r.Method == "GET" && r.URL.Host == "gmail.googleapis.com" {
			switch r.URL.Path {
			case "/gmail/v1/users/me/profile":
				allowed = true
			case "/gmail/v1/users/me/messages":
				searches++
				allowed = searches <= 2 && r.URL.Query().Get("maxResults") == "1" && r.URL.Query().Get("q") == "in:inbox"
			default:
				if messageID != "" && r.URL.Path == "/gmail/v1/users/me/messages/"+messageID {
					reads++
					allowed = reads <= 1 && r.URL.Query().Get("format") == "full"
				}
				if threadID != "" && r.URL.Path == "/gmail/v1/users/me/threads/"+threadID {
					threads++
					allowed = threads <= 1 && r.URL.Query().Get("format") == "full"
				}
			}
		}
		if !allowed {
			return nil, errors.New("outside agreed Gmail acceptance scope")
		}
		response, e := http.DefaultTransport.RoundTrip(r)
		row := map[string]any{"method": r.Method, "host": r.URL.Host}
		if response != nil {
			row["status"] = response.StatusCode
		}
		audit = append(audit, row)
		return response, e
	})
	execution, revokeExecution, e := access.issueExecution(executionBinding{ServiceInfo: svc.info, Caller: agentCaller(member.AgentID, member.MembershipID)})
	if e != nil {
		t.Fatal(e)
	}
	defer revokeExecution()
	toolServer := httptest.NewServer(access.wrap(m))
	defer toolServer.Close()
	client, endpoint := toolServer.Client(), toolServer.URL
	m.config.endpoint = endpoint
	access.internal = endpoint
	access.public = endpoint
	access.activeListen = strings.TrimPrefix(endpoint, "http://")
	env := cliToolEnv(endpoint, svc, member)
	authenticatedEnv := func(key string) string {
		if key == "TEAMX_EXECUTION_TOKEN" {
			return execution
		}
		return env(key)
	}
	run := func(args ...string) []byte {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if e := runToolsWithClient(t.Context(), args, strings.NewReader(""), &stdout, &stderr, authenticatedEnv, client); e != nil {
			t.Fatal("real exact-entry tool failed", args[0], e)
		}
		return stdout.Bytes()
	}
	report := map[string]any{}
	if os.Getenv("TEAMX_GMAIL_READ_REUSE_RECEIPT") == "1" {
		saved, e := os.ReadFile(filepath.Join(out, "report.json"))
		if e != nil || json.Unmarshal(saved, &report) != nil || report["status"] != "passed" {
			t.Fatal("successful bounded read receipt required")
		}
	} else {
		run("list")
		help := run("run", record.ToolEntryID, "--help")
		skill := run("skill", record.ToolEntryID)
		if !bytes.Contains(help, []byte("message read")) || !bytes.Contains(skill, []byte("snapshot_changed")) {
			t.Fatal("missing tools guidance")
		}
		b = run("run", record.ToolEntryID, "search", "--query", "in:inbox", "--limit", "1", "--json")
		var first gmail.SearchPage
		if json.Unmarshal(b, &first) != nil || first.Count != 1 || first.Next == "" {
			t.Fatal("two-page acceptance needs at least two INBOX messages")
		}
		auditMu.Lock()
		messageID = first.Messages[0].ID
		threadID = first.Messages[0].ThreadID
		auditMu.Unlock()
		b = run("run", record.ToolEntryID, "search", "--query", "in:inbox", "--limit", "1", "--cursor", first.Next, "--json")
		var second gmail.SearchPage
		if json.Unmarshal(b, &second) != nil || second.Count != 1 || second.Messages[0].ID == messageID {
			t.Fatal("real pagination failed")
		}
		b = run("run", record.ToolEntryID, "message", "read", "--id", messageID, "--json")
		var mail gmail.MessagePage
		if json.Unmarshal(b, &mail) != nil || mail.Count != 1 || mail.Messages[0].ID != messageID || mail.Messages[0].Body == "" {
			t.Fatal("real message body failed")
		}
		b = run("run", record.ToolEntryID, "thread", "read", "--id", threadID, "--limit", "25", "--json")
		var thread gmail.MessagePage
		if json.Unmarshal(b, &thread) != nil || thread.Count < 1 {
			t.Fatal("real thread body failed")
		}
		found := false
		for _, m := range thread.Messages {
			if m.ID == messageID && m.Body == mail.Messages[0].Body {
				found = true
			}
		}
		if !found {
			t.Fatal("thread and message mismatch")
		}
		report = map[string]any{"status": "passed", "real_google": true, "exact_member_entry": true, "same_bound_account": first.Account == mail.Account && mail.Account == thread.Account, "search_pages": 2, "page_size": 1, "message_count": mail.Count, "message_complete": mail.Complete, "body_bytes": len(mail.Messages[0].Body), "thread_count": thread.Count, "thread_complete": thread.Complete, "attachments_read": false, "notifications": false, "writes": false, "account_limit": "one personal Google account"}
	}
	// Actual selected Gmail UI, served by the reopened isolated product manager.
	raw, e := os.ReadFile("../web/platform-contributions.mjs.tmpl")
	if e != nil {
		t.Fatal(e)
	}
	tmpl, e := template.New("selected").Parse(string(raw))
	if e != nil {
		t.Fatal(e)
	}
	var contributions bytes.Buffer
	if e = tmpl.Execute(&contributions, struct{ Selected map[string]bool }{map[string]bool{"gmail": true}}); e != nil {
		t.Fatal(e)
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ui/platform-contributions.mjs" {
			w.Header().Set("Content-Type", "text/javascript")
			_, _ = w.Write(contributions.Bytes())
			return
		}
		assets := map[string]string{"/ui/features/gmail-settings.mjs": "../web/assets/features/gmail-settings.mjs", "/ui/features/interaction-cards/gmail.mjs": "../web/assets/features/interaction-cards/gmail.mjs", "/ui/styles/gmail.css": "../web/assets/styles/gmail.css"}
		if name := assets[r.URL.Path]; name != "" {
			http.ServeFile(w, r, name)
			return
		}
		m.ServeHTTP(w, r)
	})
	router := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/s/") {
			id, suffix, ok := strings.Cut(strings.TrimPrefix(r.URL.Path, "/s/"), "/")
			if !ok || id != access.space.SpaceID {
				http.NotFound(w, r)
				return
			}
			copy := *r.URL
			copy.Path = "/" + suffix
			r = r.Clone(r.Context())
			r.URL = &copy
			w = &spaceResponseWriter{ResponseWriter: w, prefix: spaceRoute(id)}
		}
		access.wrap(handler).ServeHTTP(w, r)
	})
	server := httptest.NewServer(router)
	defer server.Close()
	m.config.endpoint = server.URL
	access.internal = server.URL
	access.public = server.URL
	access.activeListen = strings.TrimPrefix(server.URL, "http://")
	report["endpoint"] = server.URL
	report["room_id"] = owner.RoomID
	report["room_instance"] = owner.RoomInstance
	save := func() {
		t.Helper()
		auditMu.Lock()
		if os.Getenv("TEAMX_GMAIL_READ_REUSE_RECEIPT") == "1" {
			report["reopen_http"] = audit
		} else {
			report["http"] = audit
		}
		b, _ := json.MarshalIndent(report, "", "  ")
		auditMu.Unlock()
		if e := os.WriteFile(filepath.Join(out, "report.json"), append(b, '\n'), 0600); e != nil {
			t.Fatal(e)
		}
	}
	save()
	if os.Getenv("TEAMX_GMAIL_READ_REUSE_RECEIPT") != "1" {
		receipt, e := os.ReadFile(filepath.Join(out, "report.json"))
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(out, "read-report.json"), receipt, 0600); e != nil {
			t.Fatal(e)
		}
	}
	if os.Getenv("TEAMX_GMAIL_READ_AGENT") == "1" {
		modelCfg, model, credential := inputAcceptanceModel(t)
		id := MemberIdentity{RoomIdentity: owner, AgentID: member.AgentID, MembershipID: member.MembershipID}
		token, revoke, e := access.issueExecution(executionBinding{ServiceInfo: svc.info, Caller: agentCallerIdentity(id)})
		if e != nil {
			t.Fatal(e)
		}
		defer revoke()
		work := filepath.Join(out, "agent")
		if e = os.MkdirAll(work, 0700); e != nil {
			t.Fatal(e)
		}
		instructions := unifiedAgentGuide() + `\nUse only $TEAMX_CLI. Discover the exact Gmail entry, read its tool Skill and help. Do not read mailbox data, change settings or connect again. Explain to the user in Chinese how to search, read one message, continue a thread, recover an expired cursor and recover expired account authorization. Notifications and all writes remain unavailable. Finish with GMAIL_READ_GUIDE_OK.`
		opts := dsh.Options{BinaryPath: modelCfg.Runtime.DSH.BinaryPath, BinaryArgs: modelCfg.Runtime.DSH.BinaryArgs, Artifact: modelCfg.Runtime.DSH.Artifact, Workspace: work, StateDir: filepath.Join(work, "runtime"), Instructions: instructions, Model: model.materialize(), Credential: credential, ExecutionToken: token, Limits: dsh.Limits{TurnTimeout: 3 * time.Minute}, ToolEnv: map[string]string{"TEAMX_CLI": productionFixtureCLI(t), "TEAMX_ENDPOINT": server.URL, "TEAMX_ROOM_ID": owner.RoomID, "TEAMX_ROOM_INSTANCE": owner.RoomInstance, "TEAMX_SERVICE_EPOCH": svc.info.ServiceEpoch, "TEAMX_AGENT_ID": id.AgentID, "TEAMX_MEMBERSHIP_ID": id.MembershipID}}
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
		defer cancel()
		session, e := dsh.Open(ctx, opts)
		if e != nil {
			t.Fatal(e)
		}
		result, e := session.Run(ctx, "请查看当前 Gmail 工具的指引，说明搜索、正文读取、分页和失败恢复。不要再次读取邮件或更改设置。")
		stop, stopCancel := context.WithTimeout(context.Background(), 20*time.Second)
		closeErr := session.Close(stop)
		stopCancel()
		if e != nil || closeErr != nil || !strings.Contains(result.Text, "GMAIL_READ_GUIDE_OK") {
			t.Fatal("real Agent guidance failed", e, closeErr)
		}
		if e = os.WriteFile(filepath.Join(out, "agent-response.txt"), []byte(result.Text), 0600); e != nil {
			t.Fatal(e)
		}
		report["real_agent_guidance"] = true
		save()
	}
	if os.Getenv("TEAMX_GMAIL_READ_BROWSER") == "1" {
		fmt.Println("Gmail read UI acceptance ready; report contains isolated endpoint")
		deadline := time.Now().Add(8 * time.Minute)
		for time.Now().Before(deadline) {
			if _, e = os.Stat(filepath.Join(out, "browser-done")); e == nil {
				report["browser_session_stopped"] = true
				save()
				return
			}
			select {
			case <-t.Context().Done():
				t.Fatal(t.Context().Err())
			case <-time.After(250 * time.Millisecond):
			}
		}
		t.Fatal("browser acceptance not finished")
	}
}
