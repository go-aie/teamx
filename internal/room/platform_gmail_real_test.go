//go:build e2e

package room

import (
	"bytes"
	"context"
	"fmt"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"net/http/httptest"

	"encoding/json"
	"errors"
	builtin "github.com/go-aie/teamx/internal/app/builtinplatforms/gmail"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform/gmail"
	"github.com/go-aie/teamx/internal/platform/registry"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"text/template"
	"time"
)

// Operator-driven Google acceptance. No real model is invoked: the source and
// exact member are controlled, and all account/member commits use product APIs.
func TestRealGmailPersonalAuthorization(t *testing.T) {
	root := os.Getenv("TEAMX_GMAIL_ACCEPTANCE_ROOT")
	clientPath := os.Getenv("TEAMX_GMAIL_CLIENT_FILE")
	email := os.Getenv("TEAMX_GMAIL_EXPECTED_EMAIL")
	if root == "" {
		t.Skip("opt-in Gmail browser/REST acceptance")
	}
	if !filepath.IsAbs(root) || root == "/" || email == "" || clientPath == "" {
		t.Fatal("dedicated absolute root, client file and expected email required")
	}
	if e := os.MkdirAll(root, 0700); e != nil {
		t.Fatal(e)
	}
	marker := filepath.Join(root, "gmail-acceptance")
	if b, e := os.ReadFile(marker); os.IsNotExist(e) {
		if e = os.WriteFile(marker, []byte("isolated Gmail personal OAuth\n"), 0600); e != nil {
			t.Fatal(e)
		}
	} else if e != nil || string(b) != "isolated Gmail personal OAuth\n" {
		t.Fatal("unrecognized acceptance root")
	}
	t.Setenv("USER", humanCaller.ID)
	catalog, e := platforms.NewCatalog(builtin.Definition)
	if e != nil {
		t.Fatal(e)
	}
	m := testManagerWithCatalog(t, filepath.Join(root, "data"), managerTestProfiles(t), catalog)
	room := managerCreateWithMembers(t, m, "gmail-personal-acceptance", 1)
	_, snapshot := readManagedRoom(t, m, room)
	svc := eventLiveService(t, &eventHarness{m: m, room: room})
	member := snapshot.Members[0]
	// Actual browser authentication middleware, persisted separately from grants.
	accessConfigPath := filepath.Join(root, "config.toml")
	if _, e = os.Stat(accessConfigPath); os.IsNotExist(e) {
		_, _ = testAccessConfig(t, root)
	}
	c, e := readStartupConfig(accessConfigPath, true, false)
	if e != nil {
		t.Fatal(e)
	}
	access, e := newServerAccess(c, "http://127.0.0.1:8088")
	if e != nil {
		t.Fatal(e)
	}
	access.disabled = true
	bindFixtureAccessSubject(access, humanCaller.ID)
	m.config.access = access
	var auditMu sync.Mutex
	audit := []map[string]any{}
	m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
		allowed := r.Method == "POST" && r.URL.String() == "https://oauth2.googleapis.com/token" || r.Method == "GET" && (r.URL.Host == "gmail.googleapis.com" || r.URL.String() == "https://www.googleapis.com/oauth2/v3/certs")
		if !allowed {
			return nil, errors.New("request outside Gmail acceptance scope")
		}
		response, err := http.DefaultTransport.RoundTrip(r)
		row := map[string]any{"host": r.URL.Host, "method": r.Method}
		if response != nil {
			row["status"] = response.StatusCode
			if r.URL.Host == "oauth2.googleapis.com" || response.StatusCode != 200 {
				b, e := io.ReadAll(io.LimitReader(response.Body, 256<<10))
				_ = response.Body.Close()
				if e != nil {
					return nil, e
				}
				response.Body = io.NopCloser(bytes.NewReader(b))
				var body struct {
					Scope string          `json:"scope"`
					Error json.RawMessage `json:"error"`
				}
				if json.Unmarshal(b, &body) == nil {
					if body.Scope != "" {
						row["granted_scopes"] = strings.Fields(body.Scope)
					}
					var failure struct {
						Code   int    `json:"code"`
						Status string `json:"status"`
						Errors []struct {
							Reason string `json:"reason"`
						} `json:"errors"`
					}
					if json.Unmarshal(body.Error, &failure) == nil {
						row["error_status"] = failure.Status
						reasons := []string{}
						for _, v := range failure.Errors {
							reasons = append(reasons, v.Reason)
						}
						row["error_reasons"] = reasons
					}
				}
			}
		}
		auditMu.Lock()
		audit = append(audit, row)
		auditMu.Unlock()
		return response, err
	})
	// Use the same selected contribution template as the actual build recipe.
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
	assets := map[string]string{"/ui/features/gmail-settings.mjs": "../web/assets/features/gmail-settings.mjs", "/ui/features/interaction-cards/gmail.mjs": "../web/assets/features/interaction-cards/gmail.mjs", "/ui/styles/gmail.css": "../web/assets/styles/gmail.css"}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ui/platform-contributions.mjs" {
			w.Header().Set("Content-Type", "text/javascript")
			_, _ = w.Write(contributions.Bytes())
			return
		}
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
	listener, e := net.Listen("tcp", "127.0.0.1:18093")
	if e != nil {
		t.Fatal(e)
	}
	endpoint := "http://" + listener.Addr().String()
	access.internal = endpoint
	access.public = endpoint
	access.activeListen = listener.Addr().String()
	m.config.endpoint = endpoint
	httpServer := &http.Server{Handler: router, ReadHeaderTimeout: 5 * time.Second}
	served := make(chan error, 1)
	go func() { served <- httpServer.Serve(listener) }()
	defer func() { _ = httpServer.Close(); <-served }()
	source, e := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: room.RoomIdentity, Caller: humanCaller, ClientMessageID: "gmail-acceptance-source", Text: "连接 Gmail 并为当前成员启用只读工具，仅验收 INBOX 一页三封元数据"})
	if e != nil {
		t.Fatal(e)
	}
	id, _ := newOpaqueID()
	req := platformConnectRequest{ServiceInfo: svc.info, Caller: agentCaller(member.AgentID, member.MembershipID), OperationID: id, SourceSeq: source.Seq, Input: &platformConnectInput{Provider: "gmail", Name: "Gmail", AccountUsername: email}}
	token, revoke, e := access.issueExecution(executionBinding{ServiceInfo: svc.info, Caller: req.Caller})
	if e != nil {
		t.Fatal(e)
	}
	defer revoke()
	response := platformOnboardingHTTP(t, m, "/v1/platforms/connect/start", req, token)
	var op platformConnectOperation
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &op) != nil {
		t.Fatal("normal connect start failed", response.Code, response.Body.String())
	}
	clientJSON, e := os.ReadFile(clientPath)
	if e != nil {
		t.Fatal("cannot read explicitly selected client file")
	}
	control := platformConnectInteractionRequest{ServiceInfo: svc.info, Caller: humanCaller, OperationID: op.ID, Version: op.Version, ClientJSON: json.RawMessage(clientJSON)}
	body, _ := json.Marshal(control)
	r, e := http.NewRequest("POST", endpoint+"/v1/platforms/interactions/native-application", bytes.NewReader(body))
	if e != nil {
		t.Fatal(e)
	}
	r.Header.Set("Origin", endpoint)
	r.Header.Set("Content-Type", "application/json")
	res, e := http.DefaultClient.Do(r)
	if e != nil {
		t.Fatal(e)
	}
	res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatal("application configuration failed", res.StatusCode)
	}
	// Safe report: counts and lifecycle only, never token, subject, email or content.
	report := map[string]any{"status": "waiting_for_human_authorization", "endpoint": endpoint, "operation_id": op.ID, "room_id": room.RoomID, "room_instance": room.RoomInstance, "real_google": true, "real_model": false, "metadata_limit": 3}
	save := func() {
		auditMu.Lock()
		report["requests"] = append([]map[string]any(nil), audit...)
		auditMu.Unlock()
		b, _ := json.MarshalIndent(report, "", "  ")
		if e := os.WriteFile(filepath.Join(root, "report.json"), append(b, '\n'), 0600); e != nil {
			t.Fatal(e)
		}
	}
	save()
	t.Log("GMAIL_BROWSER_READY", endpoint)
	deadline := time.Now().Add(15 * time.Minute)
	for time.Now().Before(deadline) {
		time.Sleep(time.Second)
		m.mu.Lock()
		current, e := m.readPlatformConnectLocked(op.ID)
		m.mu.Unlock()
		if e != nil {
			t.Fatal(e)
		}
		if current.Native.ChildOperationID != "" {
			op.ID = current.Native.ChildOperationID
			continue
		}
		if current.Status == "failed" {
			report["status"] = "authorization_failed"
			report["error_code"] = current.ErrorCode
			save()
			t.Log("Google authorization failed", current.ErrorCode)
			continue
		}
		if current.Status != "completed" {
			continue
		}
		m.mu.Lock()
		f, e := m.platforms.Load()
		m.mu.Unlock()
		if e != nil {
			t.Fatal(e)
		}
		record := f.Platforms[0]
		raw := json.RawMessage(`{"operation":"metadata","limit":3}`)
		page, e := m.readToolMessages(t.Context(), toolsRequest{ServiceInfo: svc.info, Caller: req.Caller, Tool: record.ToolEntryID}, platformtools.MessageReadRequest{Messages: &raw})
		if e != nil {
			t.Fatal("real metadata read failed", e)
		}
		var result gmail.MetadataPage
		if json.Unmarshal(page, &result) != nil || !strings.EqualFold(result.Email, email) || result.Count > 3 {
			t.Fatal("real metadata contract mismatch")
		}
		report["metadata_count"] = result.Count
		report["complete"] = result.Complete
		report["member_tool_enabled"] = true
		report["body_read"] = false
		account, _, e := registry.ResolveAccessAccount(f, record)
		if e != nil {
			t.Fatal(e)
		}
		// Explicit protocol refresh through the same private Begin/Complete owner;
		// automatic expiration/coalescing has independent controlled host coverage.
		m.mu.Lock()
		ticket, e := m.platforms.BeginOAuthRefresh(account.Authorization)
		m.mu.Unlock()
		if e != nil {
			t.Fatal(e)
		}
		material, e := gmail.Refresh(t.Context(), ticket.Application, ticket.RefreshToken, strings.Fields(ticket.Evidence.Scopes), m.platformHTTP)
		outcome := gmail.RefreshOutcome(e)
		m.mu.Lock()
		commitErr := m.platforms.CompleteOAuthRefresh(ticket, material, outcome)
		m.mu.Unlock()
		if e != nil || commitErr != nil {
			t.Fatal("real refresh failed", e, commitErr)
		}
		report["real_protocol_refresh"] = true
		report["status"] = "google_and_metadata_passed"
		save()
		t.Log("GMAIL_REAL_METADATA_AND_REFRESH_PASSED")
		// Give browser assertions an opportunity to inspect completion before exit.
		for time.Now().Before(deadline) {
			if _, e := os.Stat(filepath.Join(root, "stop")); e == nil {
				return
			}
			time.Sleep(time.Second)
		}
		return
	}
	report["status"] = "pending_human_authorization"
	save()
	t.Fatal("human authorization not completed within bounded acceptance")
}

func TestRealGmailPersonalReopen(t *testing.T) {
	root := os.Getenv("TEAMX_GMAIL_REOPEN_ROOT")
	if root == "" {
		t.Skip("opt-in persistent Gmail reopen")
	}
	if !filepath.IsAbs(root) || root == "/" {
		t.Fatal("isolated absolute root required")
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
		t.Fatal("successful previous receipt required")
	}
	t.Setenv("USER", humanCaller.ID)
	catalog, e := platforms.NewCatalog(builtin.Definition)
	if e != nil {
		t.Fatal(e)
	}
	m := testManagerWithCatalog(t, filepath.Join(root, "data"), managerTestProfiles(t), catalog)
	c, e := readStartupConfig(filepath.Join(root, "config.toml"), true, false)
	if e != nil {
		t.Fatal(e)
	}
	access, e := newServerAccess(c, "http://127.0.0.1:18093")
	if e != nil {
		t.Fatal(e)
	}
	access.disabled = true
	bindFixtureAccessSubject(access, humanCaller.ID)
	m.config.access = access
	m.config.endpoint = "http://127.0.0.1:18093"
	owner := RoomIdentity{RoomID: previous.RoomID, RoomInstance: previous.RoomInstance}
	room := roomSummary{RoomIdentity: owner}
	svc := eventLiveService(t, &eventHarness{m: m, room: room})
	snapshot, e := svc.store.LoadRoom()
	if e != nil {
		t.Fatal(e)
	}
	m.mu.Lock()
	f, e := m.platforms.Load()
	if e != nil {
		t.Fatal(e)
	}
	record := f.Platforms[0]
	account, _, e := registry.ResolveAccessAccount(f, record)
	m.mu.Unlock()
	if e != nil {
		t.Fatal(e)
	}
	member := snapshot.Members[0]
	m.mu.Lock()
	view, e := m.platformMemberViewLocked(t.Context(), platformMemberRequest{ServiceInfo: svc.info, Caller: agentCaller(member.AgentID, member.MembershipID), Input: &platformMemberInput{PlatformID: record.ID, PlatformVersion: record.Version}})
	m.mu.Unlock()
	if e != nil || !view.ToolEnabled {
		t.Fatal("reopened member binding unavailable", e)
	}
	useCtx, credential, finish, e := m.acquireAccountAccess(t.Context(), owner, account, 30*time.Second)
	if e != nil {
		t.Fatal(e)
	}
	// Reopen reads only the mailbox profile. It does not repeat the authorized
	// metadata page or increase the original mailbox-content read bound.
	email, readErr := gmail.Profile(useCtx, m.platformHTTP, credential.Token)
	finishErr := finish()
	if readErr != nil || finishErr != nil || !strings.EqualFold(email, account.Username) {
		t.Fatal("reopened native access failed", readErr, finishErr)
	}
	if os.Getenv("TEAMX_GMAIL_AGENT_REAL") == "1" {
		cfg, entry, credential := inputAcceptanceModel(t)
		id := MemberIdentity{RoomIdentity: owner, AgentID: member.AgentID, MembershipID: member.MembershipID}
		server := httptest.NewServer(access.wrap(m))
		defer server.Close()
		m.config.endpoint = server.URL
		access.internal = server.URL
		access.public = server.URL
		access.activeListen = strings.TrimPrefix(server.URL, "http://")
		token, revoke, e := access.issueExecution(executionBinding{ServiceInfo: svc.info, Caller: agentCallerIdentity(id)})
		if e != nil {
			t.Fatal(e)
		}
		defer revoke()
		source, e := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: owner, Caller: humanCaller, ClientMessageID: "gmail-real-agent-reuse", Text: "复用已经连接的 Gmail，为我当前这位助理启用只读工具。只核对工具帮助，不要再次读取邮件。"})
		if e != nil {
			t.Fatal(e)
		}
		operation, _ := newOpaqueID()
		work := filepath.Join(root, "agent-check")
		if e = os.MkdirAll(work, 0700); e != nil {
			t.Fatal(e)
		}
		cli := productionFixtureCLI(t)
		instructions := unifiedAgentGuide() + "\n" + `You are checking the user's explicit Gmail connection request. Use only the TeamX CLI through $TEAMX_CLI. First read platforms skill and platforms list. Reuse the existing exact Gmail connection at its observed version with platforms connect start. Do not request OAuth again, create an application, inspect files or environment, or make direct HTTP requests. After completion use tools list to discover the exact Gmail entry and tools run ENTRY --help. Do not read any mailbox data, enable notifications, or perform writes to Google. Respond privately with GMAIL_AGENT_READY after verifying all requested local settings.`
		opts := dsh.Options{BinaryPath: cfg.Runtime.DSH.BinaryPath, BinaryArgs: cfg.Runtime.DSH.BinaryArgs, Artifact: cfg.Runtime.DSH.Artifact, Workspace: work, StateDir: filepath.Join(work, "runtime"), Instructions: instructions, Model: entry.materialize(), Credential: credential, ExecutionToken: token, Limits: dsh.Limits{TurnTimeout: 3 * time.Minute}, ToolEnv: map[string]string{"TEAMX_CLI": cli, "TEAMX_ENDPOINT": server.URL, "TEAMX_ROOM_ID": id.RoomID, "TEAMX_ROOM_INSTANCE": id.RoomInstance, "TEAMX_SERVICE_EPOCH": svc.info.ServiceEpoch, "TEAMX_AGENT_ID": id.AgentID, "TEAMX_MEMBERSHIP_ID": id.MembershipID}}
		ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
		defer cancel()
		session, e := dsh.Open(ctx, opts)
		if session != nil {
			defer func() {
				stop, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				if e := session.Close(stop); e != nil {
					t.Error(e)
				}
			}()
		}
		if e != nil {
			t.Fatal(e)
		}
		result, e := session.Run(ctx, fmt.Sprintf("The original human request has source_seq=%d. Use this exact connection operation ID: %s. Process the persisted request under the instructions, then verify the exact entry's help. Do not read email.", source.Seq, operation))
		if e != nil {
			t.Fatal("real Gmail Agent check failed", e)
		}
		m.mu.Lock()
		connected, e := m.readPlatformConnectLocked(operation)
		m.mu.Unlock()
		if e != nil || connected.Status != "completed" || connected.Native.Attempt != 0 || connected.Account != account.Identity || !strings.Contains(result.Text, "GMAIL_AGENT_READY") {
			t.Fatal("real Agent did not complete normal reuse and discovery", e)
		}
		evidence := map[string]any{"status": "passed", "real_dsh": true, "real_model": true, "normal_connect_reuse": true, "same_account": true, "metadata_read": false, "scope": "connect, tools discovery and help"}
		b, _ := json.MarshalIndent(evidence, "", "  ")
		if e = os.WriteFile(filepath.Join(root, "agent-report.json"), append(b, '\n'), 0600); e != nil {
			t.Fatal(e)
		}
	}
	report := map[string]any{"status": "passed", "fresh_process": true, "private_snapshot_reopened": true, "same_account_and_binding": true, "profile_read": true, "metadata_read": false, "token_export": false}
	b, _ = json.MarshalIndent(report, "", "  ")
	if e = os.WriteFile(filepath.Join(root, "reopen-report.json"), append(b, '\n'), 0600); e != nil {
		t.Fatal(e)
	}
}
