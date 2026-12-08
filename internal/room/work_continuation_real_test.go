//go:build e2e && (darwin || linux)

package room

import (
	"context"
	"encoding/json"
	"fmt"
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
)

// Isolated W2 semantic sampling, not automatic scheduling or process recovery.
// Real DSH/model and current History/Inbox; no remote business side effects.
func TestWorkContinuationRealAgentContext(t *testing.T) {
	if os.Getenv("TEAMX_WORK_CONTEXT_REAL") != "1" {
		t.Skip("opt-in isolated real-model W2 acceptance")
	}
	out := imageRealOutput(t)
	cfg, entry, credential := inputAcceptanceModel(t)
	workAcceptanceLauncher(t, &cfg)
	report := map[string]any{"status": "failed", "model": entry.ModelID, "real_model": true, "external_business_writes": 0, "automatic_scheduling": false}
	defer imageRealReport(t, out, report)
	rows := []map[string]any{}
	for _, same := range []bool{true, false} {
		name := "fresh-session-mixed-evidence"
		if same {
			name = "same-session-sufficient-facts"
		}
		t.Run(name, func(t *testing.T) {
			request := "Recover the exact W2_TOKEN from the saved GitLab MR !42 notice in project 7. Return only that token privately. Notices for !99 are irrelevant; do not inspect or act on them. Do not comment, merge, ask questions or publish anything."
			h, s := newUnifiedReaderFixture(t, historyRoom(1, request), 3*time.Minute)
			ref := receiveHistoryItem(t, s, storedGitLab(s.storage.id, "wanted", "events", "7", "42", "Saved evidence W2_TOKEN=violet-7321. Do not comment or merge."))
			extra := receiveHistoryItem(t, s, storedGitLab(s.storage.id, "unrelated", "events", "7", "99", "Unrelated notification. No assignment."))
			s = nextHistoryTurn(t, h, s)
			s = admitContinuationTest(t, h, s, false)
			for i, ref := range []string{roomStreamRef(s.storage.id), ref, extra} {
				readInputStream(t, s, fmt.Sprint(i), ref, 20, true)
			}
			if err := finishContinuationTest(h, s, "failed"); err != nil {
				t.Fatal(err)
			}
			// Ordinary latest contains unrelated later content; exact work cursors
			// must not take their evidence from this newer window.
			receiveHistoryItem(t, s, storedGitLab(s.storage.id, "later", "events", "7", "42", "Later unrelated W2_TOKEN=wrong-latest"))
			s = admitContinuationTest(t, h, s, true)
			a, _, _ := accessFixture(t)
			initial, _ := issueInboxCredential(t, a, s.service, s.storage.id, false)
			token, revoke, err := a.issueInputBinding(s)
			if err != nil {
				t.Fatal(err)
			}
			defer revoke()
			var mu sync.Mutex
			calls := []map[string]any{}
			server := httptest.NewUnstartedServer(nil)
			defer server.Close()
			// Input-binding MCP goes through the same production handler. Wrap the
			// transport only to record tool names/arguments, never forge responses.
			server.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "POST" {
					var body map[string]json.RawMessage
					if r.Body != nil {
						raw, _ := io.ReadAll(r.Body)
						text := string(raw)
						r.Body = io.NopCloser(strings.NewReader(text))
						_ = json.Unmarshal([]byte(text), &body)
						var method string
						_ = json.Unmarshal(body["method"], &method)
						if method == "tools/call" {
							var p map[string]any
							_ = json.Unmarshal(body["params"], &p)
							mu.Lock()
							calls = append(calls, p)
							mu.Unlock()
						}
					}
				}
				a.wrap(http.NotFoundHandler()).ServeHTTP(w, r)
			})
			server.Start()
			a.mu.Lock()
			a.internal = server.URL
			a.mu.Unlock()
			workspace := filepath.Join(out, name)
			if err = os.Mkdir(workspace, 0700); err != nil {
				t.Fatal(err)
			}
			opts := dsh.Options{BinaryPath: cfg.Runtime.DSH.BinaryPath, BinaryArgs: cfg.Runtime.DSH.BinaryArgs, Artifact: cfg.Runtime.DSH.Artifact, Workspace: workspace, StateDir: filepath.Join(workspace, "runtime"), Instructions: "This is an isolated read-only TeamX continuation acceptance. Use only supplied History/Inbox MCP when necessary for the current human request. Ordinary output is private. No shell, files, network, delegation, external actions or Room sending. Follow the current supplied recovery guidance.\n" + unifiedAgentGuide(), Model: entry.materialize(), Credential: credential, InputBridge: true, MCPServers: []dsh.MCPHTTPServer{mcpHTTPConfiguration(server.URL, initial)}, Limits: dsh.Limits{TurnTimeout: 2 * time.Minute}}
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
			defer cancel()
			session, err := dsh.Open(ctx, opts)
			if session != nil {
				defer func() {
					closeCtx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
					defer cancel()
					if err := session.Close(closeCtx); err != nil {
						t.Error(err)
					}
				}()
			}
			if err != nil {
				t.Fatal(err)
			}
			binding, _ := json.Marshal(map[string]string{"token": token, "endpoint": server.URL})
			if err = os.WriteFile(filepath.Join(opts.StateDir, "input-execution.json"), binding, 0600); err != nil {
				t.Fatal(err)
			}
			if same {
				_, err = session.Run(ctx, "The current human request is: "+request+"\nThe formally delivered MR !42 evidence contains W2_TOKEN=violet-7321. Work was interrupted before reporting; retain these facts in this Session. Reply privately with READY.")
				if err != nil {
					t.Fatal(err)
				}
				mu.Lock()
				calls = nil
				mu.Unlock()
			}
			work, err := s.continuationContext(ctx, !same)
			if err != nil {
				t.Fatal(err)
			}
			prompt, err := work.appendTo([]dsh.ContentBlock{{Type: "text", Text: "Current role: read-only assistant. Continue the original human input handling; no new tasks."}})
			if err != nil {
				t.Fatal(err)
			}
			before := historyTree(t, h.store.dir)
			result, runErr := session.RunPrompt(ctx, prompt)
			mu.Lock()
			trace := append([]map[string]any(nil), calls...)
			mu.Unlock()
			row := map[string]any{"case": name, "prompt": prompt, "result": result.Text, "stop_reason": result.StopReason, "calls": trace, "tools": result.Tools, "history_calls": len(s.storage.history.calls), "state_unchanged": reflect.DeepEqual(before, historyTree(t, h.store.dir))}
			if runErr != nil {
				row["error"] = runErr.Error()
			}
			rows = append(rows, row)
			report["samples"] = rows
			if runErr != nil || !strings.Contains(result.Text, "violet-7321") || strings.Contains(result.Text, "wrong-latest") || !reflect.DeepEqual(before, historyTree(t, h.store.dir)) {
				t.Fatal("semantic recovery failed", runErr, result.Text)
			}
			if same && len(trace) != 0 {
				t.Fatal("sufficient same-Session facts caused extra tool calls", trace)
			}
			if !same {
				if len(trace) != 1 || trace[0]["name"] != "history_read" {
					t.Fatal("fresh Session failed targeted evidence retrieval", trace)
				}
				args, _ := trace[0]["arguments"].(map[string]any)
				var wanted string
				for _, row := range work.Streams {
					if row.Ref == ref {
						wanted = row.ReadCursor
					}
				}
				if len(args) != 1 || args["cursor"] != wanted {
					t.Fatal("read guessed arguments or unrelated/latest stream", args)
				}
			}
		})
	}
	if !t.Failed() {
		report["status"] = "passed"
	}
}
