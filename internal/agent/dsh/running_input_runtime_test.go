//go:build e2e

package dsh

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
)

// Adds only an isolated test plugin to the normal TeamX-generated ACP profile.
type runningInputProbeExecution struct {
	nativeExecution
	plugin, llmModule string
}

func (f runningInputProbeExecution) Start(ctx context.Context, r agent.ExecutionRequest, failed func(error)) (agent.Execution, error) {
	if len(r.Args) > 0 && r.Args[len(r.Args)-1] == "acp" {
		path := filepath.Join(r.StateDir, "home", "cordis.patch.yml")
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var patches []map[string]any
		if err := json.Unmarshal(data, &patches); err != nil {
			return nil, err
		}
		plugin := filepath.Join(r.StateDir, "hook_probe.mjs")
		data, err = os.ReadFile(f.plugin)
		if err != nil {
			return nil, err
		}
		if err := os.WriteFile(plugin, data, 0600); err != nil {
			return nil, err
		}
		patches = append(patches,
			map[string]any{"id": "acp", "inject": []string{"acpAppStartup", "teamxRunningInputProbeReady"}},
			map[string]any{"insert": []map[string]any{{"id": "running-input-probe", "name": plugin, "config": map[string]any{
				"llmModule": f.llmModule, "runtimeSessionPath": filepath.Join(r.StateDir, "control", "runtime-session.json"), "trace": filepath.Join(r.StateDir, "hooks.jsonl"),
			}}}},
		)
		if err := atomicJSON(filepath.Dir(path), filepath.Base(path), patches); err != nil {
			return nil, err
		}
	}
	return f.nativeExecution.Start(ctx, r, failed)
}

// Real installed DSH/ACP, a deterministic HTTP model and durable Session logs.
// Opt in through scripts/agent_running_input_probe/run.mjs; no model credentials.
func TestRunningInputInstalledRuntime(t *testing.T) {
	if os.Getenv("TEAMX_RUNNING_INPUT_PROBE") != "1" {
		t.Skip("explicit installed-runtime L0 fixture required")
	}
	root := os.Getenv("TEAMX_RUNNING_INPUT_OUTPUT")
	if !filepath.IsAbs(root) {
		t.Fatal("new absolute evidence directory required")
	}
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	report := map[string]any{"status": "failed", "real_model": false, "production_bridge": false}
	defer func() {
		if err := atomicJSON(root, "report.json", report); err != nil {
			t.Error(err)
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	secondRequest, release := make(chan struct{}), make(chan struct{})
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer synthetic-l0-key" {
			w.WriteHeader(403)
			return
		}
		var request map[string]any
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&request) != nil {
			w.WriteHeader(400)
			return
		}
		n := requests.Add(1)
		if err := atomicJSON(root, fmt.Sprintf("model-request-%d.json", n), request); err != nil {
			t.Error(err)
		}
		encoded, _ := json.Marshal(request["messages"])
		if !strings.Contains(string(encoded), "TEAMX_L0_ORIGINAL_PROMPT") || !strings.Contains(string(encoded), "TEAMX_L0_PRE_STEP") || strings.Contains(string(encoded), "TEAMX_L0_REMOVE_ME") {
			t.Error("pre-step admission/removal failed")
		}
		if n == 1 && strings.Contains(string(encoded), "TEAMX_L0_TURN_STOPPING") {
			t.Error("stopping message arrived too early")
		}
		if n == 2 {
			if !strings.Contains(string(encoded), "TEAMX_L0_TURN_STOPPING") {
				t.Error("stopping message absent from next request")
			}
			close(secondRequest)
			select {
			case <-release:
			case <-ctx.Done():
				return
			}
		}
		if n > 2 {
			t.Error("extra model request/notification loop")
			w.WriteHeader(400)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, choice := range []any{
			map[string]any{"index": 0, "delta": map[string]any{"role": "assistant", "content": fmt.Sprintf("L0_RESPONSE_%d", n)}, "finish_reason": nil},
			map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "stop"},
		} {
			data, _ := json.Marshal(map[string]any{"id": fmt.Sprintf("l0-%d", n), "object": "chat.completion.chunk", "model": "l0-probe", "choices": []any{choice}})
			fmt.Fprintf(w, "data: %s\n\n", data)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()
	// Cancel handlers before server.Close on a failed assertion.
	defer cancel()
	workspace := filepath.Join(root, "workspace")
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	var args []string
	if err := json.Unmarshal([]byte(os.Getenv("TEAMX_DSH_BINARY_ARGS")), &args); err != nil {
		t.Fatal(err)
	}
	opts := Options{BinaryPath: os.Getenv("TEAMX_DSH_BINARY_PATH"), BinaryArgs: args,
		Workspace: workspace, StateDir: filepath.Join(root, "state"),
		Execution:  runningInputProbeExecution{plugin: os.Getenv("TEAMX_RUNNING_INPUT_PLUGIN"), llmModule: os.Getenv("TEAMX_RUNNING_INPUT_LLM_MODULE")},
		Model:      ModelConfig{Protocol: "openai-completions", BaseURL: server.URL + "/v1", ModelID: "l0-probe", APIKeyEnv: "OPENAI_API_KEY"},
		Credential: &Credential{Ref: "l0-synthetic", Value: "synthetic-l0-key"},
		Limits:     Limits{HandshakeTimeout: 30 * time.Second, TurnTimeout: 30 * time.Second}}
	session, err := Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	runtimeSessionPath := filepath.Join(opts.StateDir, "control", "runtime-session.json")
	defer func() {
		closeCtx, stop := context.WithTimeout(context.Background(), 15*time.Second)
		defer stop()
		if err := session.Close(closeCtx); err != nil {
			t.Error(err)
		}
		if err := os.Remove(runtimeSessionPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Error(err)
		}
	}()
	control := filepath.Join(opts.StateDir, "control")
	if err := os.Mkdir(control, 0700); err != nil {
		t.Fatal(err)
	}
	// This fixture stands in for the L1 adapter publication, after session/new.
	if err := atomicJSON(control, "runtime-session.json", map[string]any{"version": 1, "session_id": session.id}); err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		result TurnResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() { result, err := session.Run(ctx, "TEAMX_L0_ORIGINAL_PROMPT"); done <- outcome{result, err} }()
	select {
	case <-secondRequest:
	case result := <-done:
		t.Fatalf("ACP prompt ended before injected step: %v; %s", result.err, result.result.Text)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	select {
	case result := <-done:
		t.Fatalf("ACP prompt no longer in flight: %+v", result)
	default:
	}
	if _, err := session.Run(ctx, "MUST_NOT_START_ANOTHER_PROMPT"); !errors.Is(err, ErrBusy) {
		t.Fatal("single execution protection changed", err)
	}
	close(release)
	select {
	case result := <-done:
		if result.err != nil || !strings.Contains(result.result.Text, "L0_RESPONSE_2") {
			t.Fatal(result.result.Text, result.err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := session.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(runtimeSessionPath); err != nil {
		t.Fatal("runtime metadata cleanup after settlement", err)
	}
	var starts, ends, pre, stopping int
	var sessionLogs []string
	err = filepath.WalkDir(filepath.Join(opts.StateDir, "home", "sessions"), func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(path, ".jsonl.zstd") {
			return nil
		}
		// The fixed alpha.4 installation writes standard Zstd JSONL. Decode the
		// actual persisted log with the same pinned Node's public zlib API.
		data, err := exec.CommandContext(ctx, opts.BinaryPath, "--input-type=module", "-e",
			`import fs from 'node:fs'; import {zstdDecompressSync} from 'node:zlib'; process.stdout.write(zstdDecompressSync(fs.readFileSync(process.argv[1])));`, path).Output()
		if err != nil {
			return err
		}
		scanner := bufio.NewScanner(strings.NewReader(string(data)))
		scanner.Buffer(make([]byte, 4096), 2<<20)
		for scanner.Scan() {
			var event struct {
				Type string          `json:"type"`
				Data json.RawMessage `json:"data"`
			}
			if err := json.Unmarshal(scanner.Bytes(), &event); err != nil {
				return err
			}
			switch event.Type {
			case "turn/start":
				starts++
			case "turn/end":
				ends++
			case "user/message":
				var message struct {
					Source struct {
						Kind string `json:"kind"`
					} `json:"source"`
				}
				if err := json.Unmarshal(event.Data, &message); err != nil {
					return err
				}
				if message.Source.Kind == "teamx-input-update" {
					if strings.Contains(string(event.Data), "TEAMX_L0_PRE_STEP") {
						pre++
					}
					if strings.Contains(string(event.Data), "TEAMX_L0_TURN_STOPPING") {
						stopping++
					}
				}
			}
		}
		sessionLogs = append(sessionLogs, path)
		return scanner.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(sessionLogs) != 1 || starts != 1 || ends != 1 || pre != 1 || stopping != 1 || requests.Load() != 2 {
		t.Fatalf("durable evidence: turns=%d/%d pre=%d stopping=%d requests=%d logs=%v", starts, ends, pre, stopping, requests.Load(), sessionLogs)
	}
	report["status"], report["dsh_artifact"], report["agent_info"] = "passed", session.reference.Artifact, session.reference.AgentInfo
	report["model_requests"], report["turn_starts"], report["turn_ends"] = requests.Load(), starts, ends
	report["pre_step_logged"], report["stopping_logged"], report["original_prompt_in_flight"], report["busy_protection"] = pre, stopping, true, true
	report["session_logs"] = sessionLogs
	report["root_session_id"], report["runtime_metadata_removed"] = session.id, true
}
