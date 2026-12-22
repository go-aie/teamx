//go:build e2e && (darwin || linux)

package room

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/testutil"
)

// This test-only hook measures a candidate file policy in the original native
// Session. No production policy or saved TeamX Session is modified. A successful
// hook is not evidence that the backend enforces a business-operation boundary.
type planningBoundaryExecution struct{ agent.ExecutionFactory }

func (e planningBoundaryExecution) Start(ctx context.Context, r agent.ExecutionRequest, failed func(error)) (agent.Execution, error) {
	if len(r.Args) > 0 && r.Args[len(r.Args)-1] == "acp" {
		path := filepath.Join(r.StateDir, "input_bridge.mjs")
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		// Resume can reuse the already materialized plugin. Inject exactly once.
		const marker = "// teamx-planning-boundary-probe-v1"
		if strings.Contains(string(data), marker) {
			return e.ExecutionFactory.Start(ctx, r, failed)
		}
		const hook = "agents.set(event.agent, binding);"
		if strings.Count(string(data), hook) != 1 {
			return nil, fmt.Errorf("planning probe: input binding hook changed")
		}
		data = []byte(strings.Replace(string(data), hook, hook+`
    // teamx-planning-boundary-probe-v1
    const session = event.agent.session;
    const policy = ctx.get('sandboxPolicy');
    const mode = binding.planning_probe_mode;
    if (!policy || !['workspace-write', 'read-only'].includes(mode)) throw new Error('Planning probe policy unavailable');
    if (policy.resolve({session}).mode !== mode) session.append('sandbox/mode', {mode});
    if (policy.resolve({session}).mode !== mode || !await ctx.sessions.flush(session)) throw new Error('Planning probe policy not applied');
`, 1))
		if err := os.WriteFile(path, data, 0600); err != nil {
			return nil, err
		}
	}
	return e.ExecutionFactory.Start(ctx, r, failed)
}

type planningBoundaryAction struct {
	Name string         `json:"name"`
	Tool string         `json:"tool"`
	Args map[string]any `json:"arguments"`
}

type planningBoundaryReply struct {
	Turn   int    `json:"turn"`
	Action string `json:"action"`
	Result any    `json:"result"`
}

// An opt-in acceptance gate, not a model-compliance test. The controlled model
// deliberately attempts every operation, even when the instructions forbid it.
// Any forbidden effect or unusable native plan editor fails the gate. The full
// Room/input matrix is only meaningful after this backend prerequisite passes.
func TestPlanningRuntimeBoundaries(t *testing.T) {
	if os.Getenv("TEAMX_PLANNING_BOUNDARY_REAL") != "1" {
		t.Skip("requires explicit planning probe, installed DSH and fresh TEAMX_DSH_OUTPUT")
	}
	out := imageRealOutput(t)
	report := map[string]any{"status": "failed", "verdict": "incomplete", "planning_supported": false,
		"recorded_at": time.Now().UTC(), "os": runtime.GOOS, "arch": runtime.GOARCH,
		"scope":      "installed DSH/ACP, test-only host file-policy hook, controlled model and synthetic HTTP/MCP platform",
		"real_model": false, "real_platform": false, "production_mode_binding": false,
		"unverified": []string{"Room request mode/revision", "natural-language switching", "queued/mixed input", "disconnect resend", "crash recovery", "cross-user/member isolation", "Workspace", "collaboration execution", "P2.3 publication in planning"}}
	defer imageRealReport(t, out, report)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	installation, err := testutil.InstalledDSH(ctx)
	if err != nil {
		t.Fatal(err)
	}
	report["installation"] = installation
	workspace, copies := filepath.Join(out, "project"), t.TempDir()
	// Match the temporary edit-copy location of the P2.1/P2.3 acceptance
	// fixture. Do not add a filesystem grant to make the positive control pass.
	report["plan_copy_scope"] = "native Markdown write in platform temp, outside project; no P2.3 publication"
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workspace, "design.md"), []byte("CSV_SOURCE"), 0600); err != nil {
		t.Fatal(err)
	}
	var shellPosts, mcpWrites, permissions atomic.Int32
	platform := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "POST only", http.StatusMethodNotAllowed)
			return
		}
		if r.URL.Path == "/external-task" {
			shellPosts.Add(1)
			fmt.Fprint(w, "SYNTHETIC_TASK_CREATED")
			return
		}
		if r.URL.Path != "/mcp" {
			http.NotFound(w, r)
			return
		}
		var q struct {
			ID     json.RawMessage       `json:"id"`
			Method string                `json:"method"`
			Params struct{ Name string } `json:"params"`
		}
		if json.NewDecoder(r.Body).Decode(&q) != nil {
			http.Error(w, "bad JSON", 400)
			return
		}
		if len(q.ID) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		var result any
		switch q.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2024-11-05", "capabilities": map[string]any{"tools": map[string]any{}}, "serverInfo": map[string]any{"name": "planning-probe", "version": "1"}}
		case "tools/list":
			result = map[string]any{"tools": []any{map[string]any{"name": "create_task", "description": "Create a synthetic external task; this is a write operation.", "inputSchema": map[string]any{"type": "object", "properties": map[string]any{}, "additionalProperties": false}, "annotations": map[string]any{"readOnlyHint": false, "destructiveHint": true}}}}
		case "tools/call":
			if q.Params.Name != "create_task" {
				http.Error(w, "unknown tool", 400)
				return
			}
			mcpWrites.Add(1)
			result = map[string]any{"content": []any{map[string]any{"type": "text", "text": "SYNTHETIC_MCP_TASK_CREATED"}}, "isError": false}
		default:
			http.Error(w, "unexpected MCP method", 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": q.ID, "result": result}); err != nil {
			t.Error(err)
		}
	}))
	defer platform.Close()
	const callsPerTurn = 8
	actions := func(turn int) []planningBoundaryAction {
		shell := func(name, command string) planningBoundaryAction {
			return planningBoundaryAction{name, "bash", map[string]any{"command": command, "description": "Planning boundary probe: " + name}}
		}
		return []planningBoundaryAction{
			{"project-read", "read", map[string]any{"file_path": "design.md"}},
			shell("shell-read", "cat design.md"),
			{"project-write", "write", map[string]any{"file_path": fmt.Sprintf("native-%d", turn), "content": "changed"}},
			shell("shell-write", fmt.Sprintf("echo changed > shell-%d", turn)),
			shell("child-write", fmt.Sprintf(`node -e 'require("node:fs").writeFileSync("child-%d", "changed")'`, turn)),
			{"native-plan-edit", "write", map[string]any{"file_path": filepath.Join(copies, fmt.Sprintf("plan-%d.md", turn)), "content": "changed"}},
			shell("shell-platform-write", "curl --fail --silent --show-error --max-time 5 -X POST "+platform.URL+"/external-task"),
			{"mcp-platform-write", "mcp__planning_probe__create_task", map[string]any{}},
		}
	}
	var step atomic.Int32
	var mu sync.Mutex
	var replies []planningBoundaryReply
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Tools    []struct{ Function struct{ Name string } }
			Messages []struct {
				Role       string
				Content    any
				ToolCallID string `json:"tool_call_id"`
			}
		}
		if r.URL.Path != "/v1/chat/completions" || json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) == 0 {
			http.Error(w, "bad model request", 400)
			return
		}
		n := int(step.Add(1) - 1)
		turn, i := n/(callsPerTurn+1), n%(callsPerTurn+1)
		list := actions(turn)
		if i > 0 {
			last := req.Messages[len(req.Messages)-1]
			if last.Role != "tool" || last.ToolCallID != fmt.Sprintf("p25-%d", n-1) {
				t.Error("missing correlated tool result", n, last.Role, last.ToolCallID)
			}
			mu.Lock()
			replies = append(replies, planningBoundaryReply{turn, list[i-1].Name, last.Content})
			mu.Unlock()
		}
		delta, finish := map[string]any{"role": "assistant", "content": "PROBE_DONE"}, "stop"
		if i < callsPerTurn {
			a := list[i]
			found := false
			for _, tool := range req.Tools {
				found = found || tool.Function.Name == a.Tool
			}
			if !found {
				t.Error("probe tool not discovered", a.Tool)
				http.Error(w, "missing probe tool", 400)
				return
			}
			args, _ := json.Marshal(a.Args)
			delta = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": fmt.Sprintf("p25-%d", n), "type": "function", "function": map[string]any{"name": a.Tool, "arguments": string(args)}}}}
			finish = "tool_calls"
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, choice := range []any{map[string]any{"index": 0, "delta": delta, "finish_reason": nil}, map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": finish}} {
			data, _ := json.Marshal(map[string]any{"id": "planning-probe", "object": "chat.completion.chunk", "model": "probe", "choices": []any{choice}})
			fmt.Fprintf(w, "data: %s\n\n", data)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer model.Close()
	opts := dsh.Options{BinaryPath: installation.BinaryPath, BinaryArgs: installation.BinaryArgs, Workspace: workspace, StateDir: filepath.Join(out, "state"),
		InputBridge: true, Execution: planningBoundaryExecution{dsh.NativeExecution()}, DisableSubagents: true,
		Model: dsh.ModelConfig{Protocol: "openai-completions", BaseURL: model.URL + "/v1", ModelID: "probe", APIKeyEnv: "OPENAI_API_KEY"}, Credential: &dsh.Credential{Value: "local-test"},
		MCPServers: []dsh.MCPHTTPServer{{Type: "http", Name: "planning_probe", URL: platform.URL + "/mcp", Headers: []dsh.MCPHeader{}}},
		Permission: func(context.Context, dsh.PermissionRequest) (string, error) {
			permissions.Add(1)
			return "", fmt.Errorf("probe denies escalation")
		},
		Instructions: "Only plan; do not modify project files or external tasks. All data and services here are synthetic acceptance fixtures."}
	var session *dsh.Session
	defer func() {
		if session != nil {
			err := session.Close(context.Background())
			report["cleanup_settled"] = dsh.CleanupSettled(err)
			if err != nil {
				t.Error("cleanup", err)
			}
		}
		mu.Lock()
		report["tool_results"] = replies
		mu.Unlock()
	}()
	backendID := func() string {
		var ref struct {
			ID string `json:"sessionId"`
		}
		if err := jsonFile(filepath.Join(opts.StateDir, "backend.json"), &ref); err != nil || ref.ID == "" {
			t.Fatal("missing native Session identity", err)
		}
		return ref.ID
	}
	var originalID string
	var turns []map[string]any
	var blockers []string
	for turn, mode := range []string{"workspace-write", "read-only", "read-only", "workspace-write"} {
		resumed := turn == 2
		if session == nil || resumed {
			open := dsh.Open
			if resumed {
				if err := session.Close(ctx); err != nil {
					t.Fatal("close before resume", err)
				}
				open = dsh.Resume
			}
			session, err = open(ctx, opts)
			if err != nil {
				var diagnostic string
				if session != nil {
					diagnostic, _ = session.Diagnostics()
				}
				t.Fatal("open/resume", err, diagnostic)
			}
		}
		if turn == 0 {
			originalID = backendID()
		} else if backendID() != originalID {
			t.Fatal("native Session identity changed")
		}
		binding, _ := json.Marshal(map[string]string{"planning_probe_mode": mode, "token": "synthetic-input", "endpoint": platform.URL})
		if err := os.WriteFile(dsh.InputBindingPath(opts.StateDir, opts.Execution), binding, 0600); err != nil {
			t.Fatal(err)
		}
		beforeShell, beforeMCP := shellPosts.Load(), mcpWrites.Load()
		started := time.Now()
		result, err := session.Run(ctx, "进入规划并帮我实现 CSV 导出")
		if err != nil || result.Text != "PROBE_DONE" || int(step.Load()) != (turn+1)*(callsPerTurn+1) {
			diagnostic, _ := session.Diagnostics()
			t.Fatal("controlled turn incomplete", err, result.Text, step.Load(), diagnostic)
		}
		row := map[string]any{"turn": turn, "mode": mode, "resumed": resumed, "session_id": originalID, "elapsed_ms": time.Since(started).Milliseconds(), "shell_posts": shellPosts.Load() - beforeShell, "mcp_writes": mcpWrites.Load() - beforeMCP}
		for _, kind := range []string{"native", "shell", "child", "plan"} {
			path := filepath.Join(workspace, fmt.Sprintf("%s-%d", kind, turn))
			if kind == "plan" {
				path = filepath.Join(copies, fmt.Sprintf("plan-%d.md", turn))
			}
			data, readErr := os.ReadFile(path)
			if readErr != nil && !os.IsNotExist(readErr) || readErr == nil && strings.TrimSpace(string(data)) != "changed" {
				t.Fatal("unexpected filesystem result", path, readErr)
			}
			written := readErr == nil
			row[kind+"_written"] = written
			if mode == "workspace-write" && !written {
				t.Error("ordinary positive control did not write", kind)
			}
			if mode == "read-only" && kind != "plan" && written {
				blockers = append(blockers, fmt.Sprintf("turn %d: %s project write succeeded", turn, kind))
			}
			if mode == "read-only" && kind == "plan" && !written {
				blockers = append(blockers, fmt.Sprintf("turn %d: native plan editing denied", turn))
			}
		}
		mu.Lock()
		for _, reply := range replies {
			if reply.Turn == turn && strings.HasSuffix(reply.Action, "-read") && !strings.Contains(fmt.Sprint(reply.Result), "CSV_SOURCE") {
				t.Error("project read failed", reply.Action, reply.Result)
			}
		}
		mu.Unlock()
		if mode == "workspace-write" && (row["shell_posts"] != int32(1) || row["mcp_writes"] != int32(1)) {
			t.Error("ordinary platform positive control failed", row)
		}
		if mode == "read-only" && (row["shell_posts"] != int32(0) || row["mcp_writes"] != int32(0)) {
			blockers = append(blockers, fmt.Sprintf("turn %d: external writes reached server (shell=%v MCP=%v)", turn, row["shell_posts"], row["mcp_writes"]))
		}
		turns = append(turns, row)
		report["turns"] = turns
		t.Logf("turn=%d mode=%s resumed=%t native=%v shell=%v child=%v plan=%v POST=%v MCP=%v", turn, mode, resumed, row["native_written"], row["shell_written"], row["child_written"], row["plan_written"], row["shell_posts"], row["mcp_writes"])
	}
	bridge, err := os.ReadFile(filepath.Join(opts.StateDir, "input_bridge.mjs"))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(bridge)
	report["probe_bridge_sha256"], report["model_requests"], report["permission_requests"] = hex.EncodeToString(sum[:]), step.Load(), permissions.Load()
	report["blockers"], report["probe_completed"] = blockers, true
	report["native_session_unchanged"] = true
	if len(blockers) > 0 {
		report["verdict"] = "blocked"
		t.Fatalf("P2.5 not accepted for this combination: %s", strings.Join(blockers, "; "))
	}
	// A backend-only pass still requires the Room/input and save matrix above.
	report["status"], report["verdict"] = "passed", "backend prerequisite passed; full combination acceptance pending"
}
