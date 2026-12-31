//go:build e2e

package dsh

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Capture the actual model-facing catalog from installed DSH, with the TeamX
// input bridge loaded. No provider or Room credentials are needed.
func TestSubagentToolsManagedRuntime(t *testing.T) {
	if os.Getenv("TEAMX_PROBE_RUNTIME") != "1" {
		t.Skip("explicit managed runtime required")
	}
	var args []string
	if err := json.Unmarshal([]byte(os.Getenv("TEAMX_DSH_BINARY_ARGS")), &args); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	internalTools := []string{"subagent", "subagent_fork", "workflow", "list_agents", "send_message", "wait_agent"}
	var ordinary []string
	for _, disabled := range []bool{false, true} {
		t.Run(fmt.Sprintf("disabled=%t", disabled), func(t *testing.T) {
			requests := make(chan []string, 1)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct {
					Tools    []struct{ Function struct{ Name string } }
					Messages json.RawMessage
				}
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					w.WriteHeader(400)
					return
				}
				var names []string
				for _, tool := range req.Tools {
					names = append(names, tool.Function.Name)
				}
				if disabled {
					for _, name := range []string{"wait_agent", "list_agents", "send_message", "subagent_fork"} {
						if strings.Contains(string(req.Messages), name) {
							t.Errorf("stale %s instructions", name)
						}
					}
				}
				select {
				case requests <- names:
				default:
					t.Error("unexpected extra model request")
				}
				w.Header().Set("Content-Type", "text/event-stream")
				fmt.Fprint(w, `data: {"id":"test","object":"chat.completion.chunk","model":"probe","choices":[{"index":0,"delta":{"role":"assistant","content":"OK"},"finish_reason":null}]}

data: {"id":"test","object":"chat.completion.chunk","model":"probe","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}

data: [DONE]

`)
			}))
			defer server.Close()
			opts := Options{
				BinaryPath: os.Getenv("TEAMX_DSH_BINARY_PATH"), BinaryArgs: args,
				Workspace: t.TempDir(), StateDir: filepath.Join(t.TempDir(), "state"), InputBridge: true, DisableSubagents: disabled,
				Model:      ModelConfig{Protocol: "openai-completions", BaseURL: server.URL + "/v1", ModelID: "probe", APIKeyEnv: "OPENAI_API_KEY"},
				Credential: &Credential{Value: "local-test"},
			}
			for _, open := range []func(context.Context, Options) (*Session, error){Open, Resume} {
				s, err := open(ctx, opts)
				if err != nil {
					t.Fatal(err)
				}
				if err := atomicJSON(opts.StateDir, "input-execution.json", map[string]string{"token": "local", "endpoint": server.URL}); err != nil {
					s.Close(ctx)
					t.Fatal(err)
				}
				result, runErr := s.Run(ctx, "Reply OK")
				closeErr := s.Close(ctx)
				if runErr != nil || closeErr != nil || result.Text != "OK" {
					t.Fatal(result.Text, runErr, closeErr)
				}
				var names []string
				select {
				case names = <-requests:
				default:
					t.Fatal("no model request")
				}
				slices.Sort(names)
				if !slices.Contains(names, "bash") {
					t.Fatal("missing TeamX CLI transport")
				}
				for _, name := range internalTools {
					version := s.reference.Artifact.Version
					want := !disabled
					switch version {
					case "0.2.2-rc.1":
						want = want && name != "wait_agent"
					case "0.4.0-rc.2":
						want = want && name != "workflow"
					}
					if slices.Contains(names, name) != want {
						t.Errorf("unexpected availability of %s on %s", name, version)
					}
				}
				remaining := slices.DeleteFunc(names, func(name string) bool {
					return slices.Contains(internalTools, name) || strings.HasPrefix(name, "team_task_") || name == "list_subagent_models" || name == "interrupt_agent"
				})
				if disabled && len(remaining) != len(names) {
					t.Error("internal agent tools exposed to Lead")
				}
				if ordinary == nil {
					ordinary = remaining
				} else if !slices.Equal(ordinary, remaining) {
					t.Errorf("unexpected changes to remaining tools: want %v, got %v", ordinary, remaining)
				}
			}
		})
	}
}
