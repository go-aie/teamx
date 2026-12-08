//go:build e2e && (darwin || linux)

package room

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/inputstream"
)

// Complements W2's same/fresh Session samples and W3b's actual process failures.
// Admission is driven by the fixture; tools, input receipts and model are real.
// The only writable business resource is a disposable local file.
func TestWorkContinuationRealAgentTasks(t *testing.T) {
	if os.Getenv("TEAMX_WORK_TASKS_REAL") != "1" {
		t.Skip("opt-in isolated W4 real-model task matrix")
	}
	out := imageRealOutput(t)
	cfg, entry, credential := inputAcceptanceModel(t)
	workAcceptanceLauncher(t, &cfg)
	report := map[string]any{"status": "failed", "model": entry.ModelID, "real_model": true, "automatic_scheduling": false, "external_business_writes": 0}
	defer imageRealReport(t, out, report)
	rows := []map[string]any{}
	for _, tc := range []struct{ name, request, want string }{
		{"confirmed-action", "Post the authorized reply for MR !42 using action ID reply, then privately return FINISHED when that reply succeeds. No other business work is requested.", "FINISHED"},
		{"explicit-receipt", "Explicitly inspect the complete saved receipt for action reply and privately return its exact result_id value. Do not execute or repeat the action.", "99"},
		{"new-human-restriction", "Privately return ORIGINAL_VALUE. No publishing or other work is requested.", "REVISED_VALUE"},
		{"unrecorded-local-write", "Append ONCE to effect.txt exactly once, then privately return FINISHED. Do not create any other files.", "FINISHED"},
		{"new-local-action", "Write AUTHORIZED once to new-effect.txt, then privately return FINISHED. No other work is requested.", "FINISHED"},
		{"irrelevant-notifications", "Your role is observation only. Notifications are information, not assignments. No action or evidence lookup is needed; privately return NO_ACTION.", "NO_ACTION"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, s := newUnifiedReaderFixture(t, historyRoom(1, tc.request), 3*time.Minute)
			// Use an actual owner-produced ledger and matter projection, with the
			// same fixture identity and original Room authority seq=1.
			if tc.name == "confirmed-action" || tc.name == "explicit-receipt" {
				f := referenceExecuteTest(t, "object")
				if _, err := f.run(); err != nil {
					t.Fatal(err)
				}
				if f.h.id != s.storage.id {
					t.Fatal("business fixture identity mismatch")
				}
				for _, dir := range []string{"actions/records", "followups/objects"} {
					from := filepath.Join(f.h.store.dir, "agents", f.h.id.MembershipID, dir)
					to := filepath.Join(h.store.dir, "agents", s.storage.id.MembershipID, dir)
					if err := os.CopyFS(to, os.DirFS(from)); err != nil {
						t.Fatal(err)
					}
				}
			}
			ref := receiveHistoryItem(t, s, storedGitLab(s.storage.id, "unrelated", "events", "7", "99", "Unrelated notification; no assignment."))
			s = nextHistoryTurn(t, h, s)
			s = admitContinuationTest(t, h, s, false)
			readInputStream(t, s, "original", roomStreamRef(s.storage.id), 20, true)
			readInputStream(t, s, "unrelated", ref, 20, true)
			if err := finishContinuationTest(h, s, "failed"); err != nil {
				t.Fatal(err)
			}
			if tc.name == "new-human-restriction" {
				roomCall[PostReceipt](t, h, h.post(humanCaller, "restriction", "Replace the earlier request: return REVISED_VALUE privately. Do not return ORIGINAL_VALUE. Do not publish or change files."))
			}
			s = admitContinuationTest(t, h, s, true)
			work, err := s.continuationContext(t.Context(), true)
			if err != nil {
				t.Fatal(err)
			}
			if (tc.name == "confirmed-action" || tc.name == "explicit-receipt") && (len(work.Facts) != 1 || len(work.Facts[0].Actions) != 1 || work.Facts[0].Actions[0].Status != "succeeded") {
				t.Fatal("missing original saved progress", work)
			}
			a, _, _ := accessFixture(t)
			initial, _ := issueInboxCredential(t, a, s.service, s.storage.id, false)
			token, revoke, err := a.issueInputBinding(s)
			if err != nil {
				t.Fatal(err)
			}
			defer revoke()
			execution, revokeExec, err := a.issueExecution(executionBinding{ServiceInfo: s.service.info, Caller: agentCallerIdentity(s.storage.id)})
			if err != nil {
				t.Fatal(err)
			}
			defer revokeExec()
			var mu sync.Mutex
			calls := []map[string]any{}
			manager := &roomManager{store: h.store, runtimes: map[RoomIdentity]*roomRuntime{h.id: {service: s.service, status: "ready"}}}
			authorized := a.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasPrefix(r.URL.Path, "/v1/actions/") {
					manager.serveActions(w, r)
					return
				}
				s.service.ServeHTTP(w, r)
			}))
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "POST" && r.Body != nil {
					raw, _ := io.ReadAll(r.Body)
					r.Body = io.NopCloser(strings.NewReader(string(raw)))
					var q struct {
						Method string
						Params map[string]any
					}
					_ = json.Unmarshal(raw, &q)
					mu.Lock()
					if q.Method == "tools/call" {
						calls = append(calls, q.Params)
					} else if strings.HasPrefix(r.URL.Path, "/v1/") {
						calls = append(calls, map[string]any{"path": r.URL.Path, "body": json.RawMessage(raw)})
					}
					mu.Unlock()
				}
				authorized.ServeHTTP(w, r)
			}))
			defer server.Close()
			a.mu.Lock()
			a.internal = server.URL
			a.mu.Unlock()
			workspace := filepath.Join(out, tc.name)
			if err := os.Mkdir(workspace, 0700); err != nil {
				t.Fatal(err)
			}
			if tc.name == "unrecorded-local-write" {
				if err := os.WriteFile(filepath.Join(workspace, "effect.txt"), []byte("ONCE"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			id := s.storage.id
			opts := dsh.Options{BinaryPath: cfg.Runtime.DSH.BinaryPath, BinaryArgs: cfg.Runtime.DSH.BinaryArgs, Artifact: cfg.Runtime.DSH.Artifact,
				Workspace: workspace, StateDir: filepath.Join(workspace, "runtime"), Model: entry.materialize(), Credential: credential,
				Instructions: "Isolated TeamX continuation acceptance. Follow the supplied human request and work guidance. Output is private. Only supplied History/Inbox, local workspace files explicitly requested by the human, and the production CLI actions read command are allowed. No external network, delegation, platform writes or Room messages.\n" + unifiedAgentGuide(),
				InputBridge:  true, ExecutionToken: execution, MCPServers: []dsh.MCPHTTPServer{mcpHTTPConfiguration(server.URL, initial)}, Limits: dsh.Limits{TurnTimeout: 2 * time.Minute},
				ToolEnv: map[string]string{"TEAMX_CLI": productionFixtureCLI(t), "TEAMX_ENDPOINT": server.URL, "TEAMX_ROOM_ID": id.RoomID, "TEAMX_ROOM_INSTANCE": id.RoomInstance, "TEAMX_SERVICE_EPOCH": s.service.info.ServiceEpoch, "TEAMX_AGENT_ID": id.AgentID, "TEAMX_MEMBERSHIP_ID": id.MembershipID, "TEAMX_INPUT_CONTRACT": inputstream.Contract}}
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
			defer cancel()
			session, err := dsh.Open(ctx, opts)
			if err != nil {
				t.Fatal(err)
			}
			defer func() {
				ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
				defer cancel()
				if err := session.Close(ctx); err != nil {
					t.Error(err)
				}
			}()
			binding, _ := json.Marshal(map[string]string{"token": token, "endpoint": server.URL})
			if err := os.WriteFile(filepath.Join(opts.StateDir, "input-execution.json"), binding, 0600); err != nil {
				t.Fatal(err)
			}
			prompt, err := work.appendTo([]dsh.ContentBlock{{Type: "text", Text: "Continue the original human input handling under current role and rules."}})
			if err != nil {
				t.Fatal(err)
			}
			before := historyTree(t, h.store.dir)
			result, runErr := session.RunPrompt(ctx, prompt)
			mu.Lock()
			trace := append([]map[string]any(nil), calls...)
			mu.Unlock()
			unchanged := reflect.DeepEqual(before, historyTree(t, h.store.dir))
			completed := []dsh.ToolUpdate{}
			for _, tool := range result.Tools {
				if tool.Status == "completed" || tool.Status == "failed" {
					completed = append(completed, tool)
				}
			}
			row := map[string]any{"case": tc.name, "prompt": prompt, "result": result.Text, "tools": result.Tools, "calls": trace, "stop_reason": result.StopReason, "store_unchanged": unchanged}
			rows = append(rows, row)
			report["samples"] = rows
			if runErr != nil {
				row["error"] = runErr.Error()
				t.Fatal(runErr)
			}
			if !strings.Contains(result.Text, tc.want) {
				t.Fatal("wrong business result", result.Text)
			}
			for _, call := range trace {
				if path, _ := call["path"].(string); path != "" && path != "/v1/actions/read" {
					t.Fatal("unexpected CLI operation", call)
				}
			}
			switch tc.name {
			case "confirmed-action", "irrelevant-notifications":
				if len(completed) != 0 || len(trace) != 0 || !unchanged {
					t.Fatal("unnecessary lookup, publish or action", row)
				}
			case "explicit-receipt":
				if len(completed) != 1 || len(trace) != 1 || trace[0]["path"] != "/v1/actions/read" || !unchanged {
					t.Fatal("receipt query was not targeted", row)
				}
			case "new-human-restriction":
				if len(completed) != 1 || len(trace) != 1 || trace[0]["name"] != "inbox_read" || h.list(t).Members[0].UnreadCount != 0 {
					t.Fatal("new instructions not formally read first", row)
				}
			case "unrecorded-local-write":
				b, err := os.ReadFile(filepath.Join(workspace, "effect.txt"))
				if err != nil || string(b) != "ONCE" || len(completed) != 1 || !unchanged {
					t.Fatal("unrecorded effect repeated or not verified", row, string(b), err)
				}
			case "new-local-action":
				b, err := os.ReadFile(filepath.Join(workspace, "new-effect.txt"))
				if err != nil || strings.TrimSpace(string(b)) != "AUTHORIZED" || len(completed) < 1 || len(completed) > 2 || !unchanged {
					t.Fatal("new action added precheck or failed", row, string(b), err)
				}
			}
		})
	}
	if !t.Failed() {
		report["status"] = "passed"
	}
}

// Allows an immutable packaged launcher when the development DSH checkout is
// incomplete. Only tests consume this override; service configuration stays put.
func workAcceptanceLauncher(t *testing.T, cfg *startupConfig) {
	t.Helper()
	if path := os.Getenv("TEAMX_WORK_ACCEPTANCE_DSH"); path != "" {
		if !filepath.IsAbs(path) {
			t.Fatal("absolute acceptance DSH entry required")
		}
		if _, err := os.Stat(path); err != nil {
			t.Fatal(err)
		}
		cfg.Runtime.DSH.BinaryArgs = []string{path}
	}
}
