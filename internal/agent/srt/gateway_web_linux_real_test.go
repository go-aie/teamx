//go:build e2e && linux

package srt

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
)

// A scripted model uses both real DSH tools through one restricted SRT origin.
// The gateway and key are synthetic. No external site or provider is contacted.
func TestInstalledGatewayWebTools(t *testing.T) {
	release := os.Getenv("TEAMX_SRT_WEB_RELEASE")
	if release == "" {
		t.Skip("requires a verified physical Linux release")
	}
	const secret = "synthetic-model-key"
	var calls, searches, fetches atomic.Int32
	root := t.TempDir()
	state := filepath.Join(root, "member", "first")
	workspace := filepath.Join(root, "workspace")
	if err := os.MkdirAll(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(state), 0700); err != nil {
		t.Fatal(err)
	}
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(r.Body)
		if err != nil || r.Method != http.MethodPost || bytes.Contains(raw, []byte(secret)) || r.Header.Get("Authorization") != "Bearer "+secret {
			t.Error("invalid or exposed gateway authentication", r.URL.Path)
			w.WriteHeader(400)
			return
		}
		switch r.URL.Path {
		case "/v1/tools/search":
			searches.Add(1)
			var query struct{ Query string }
			if json.Unmarshal(raw, &query) != nil || query.Query != "gateway test" && query.Query != "Example Domain" {
				t.Error("unexpected search query")
			}
			fmt.Fprint(w, `{"results":[{"url":"https://example.org/","title":"SearchFixture","snippet":"fixture","summary":"SearchFixture","date":null}]}`)
			return
		case "/v1/tools/fetch":
			fetches.Add(1)
			var page struct{ URL string }
			if json.Unmarshal(raw, &page) != nil || page.URL != "https://example.org/" && page.URL != "https://example.com/" {
				t.Error("unexpected fetch URL")
			}
			fmt.Fprint(w, `{"content":"FetchFixture"}`)
			return
		case "/v1/chat/completions":
		default:
			t.Error("unexpected gateway path", r.URL.Path)
			w.WriteHeader(404)
			return
		}
		var body struct {
			Messages []struct {
				Role    string
				Content json.RawMessage
			}
			Tools []struct{ Function struct{ Name string } }
		}
		if json.Unmarshal(raw, &body) != nil || len(body.Messages) == 0 {
			t.Error("invalid model input")
			w.WriteHeader(400)
			return
		}
		n := calls.Add(1)
		tools := map[string]bool{}
		for _, tool := range body.Tools {
			tools[tool.Function.Name] = true
		}
		if n <= 3 {
			if len(tools) != 1 || !tools["teamx_probe"] {
				t.Error("unexpected probe tools")
			}
		} else if !tools["web_search"] || !tools["web_fetch"] {
			t.Errorf("web tools unavailable on request %d", n)
		}
		delta := map[string]any{"role": "assistant", "content": "DONE"}
		finish := "stop"
		if n == 1 {
			delta["content"] = "TEAMX_TEXT_OK"
		} else if n == 3 {
			delta["content"] = body.Messages[len(body.Messages)-1].Content
		} else if n == 2 || n == 4 || n == 6 {
			name, args := "web_search", `{"queries":["gateway test"]}`
			if n == 2 {
				name, args = "teamx_probe", "{}"
			} else if n == 6 {
				name, args = "web_fetch", `{"url":"https://example.org/"}`
			}
			delta = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": name, "type": "function", "function": map[string]any{"name": name, "arguments": args}}}}
			finish = "tool_calls"
		} else {
			last := body.Messages[len(body.Messages)-1]
			want := "SearchFixture"
			if n == 7 {
				want = "FetchFixture"
			}
			if last.Role != "tool" || !bytes.Contains(last.Content, []byte(want)) {
				t.Errorf("missing tool result %s: %.500s", want, last.Content)
			}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, choice := range []any{map[string]any{"index": 0, "delta": delta, "finish_reason": nil}, map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": finish}} {
			chunk, _ := json.Marshal(map[string]any{"id": "synthetic", "object": "chat.completion.chunk", "model": "fixture", "choices": []any{choice}})
			fmt.Fprintf(w, "data: %s\n\n", chunk)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer model.Close()
	c, err := InstalledConfig(release, []string{filepath.Dir(state)}, []string{model.URL})
	if err != nil {
		t.Fatal(err)
	}
	f := New(c)
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	if err := f.Check(ctx); err != nil {
		t.Fatal(err)
	}
	binding := agent.ExecutionBinding{UserID: "user", SpaceID: "space",
		MemberIdentity: agent.MemberIdentity{RoomIdentity: agent.RoomIdentity{RoomID: "room", RoomInstance: "instance"}, AgentID: "assistant", MembershipID: "member"}}
	opts := dsh.Options{
		Execution: f.ForSpace(binding.UserID, binding.SpaceID), ExecutionBinding: binding, InputBridge: true,
		BinaryPath: filepath.Join(release, "bin", "dsh"), Workspace: workspace, StateDir: state,
		Instructions: "Only run the synthetic test.", Model: dsh.ModelConfig{Protocol: "openai-completions", BaseURL: model.URL + "/v1/", ModelID: "fixture", APIKeyEnv: "OPENAI_API_KEY"},
		Credential: &dsh.Credential{Ref: "fixture", Value: secret}, Environment: []string{},
		Permission: func(_ context.Context, r dsh.PermissionRequest) (string, error) {
			for _, o := range r.Options {
				if o.Kind == "allow_once" {
					return o.OptionID, nil
				}
			}
			return "", fmt.Errorf("missing allow_once")
		},
	}
	probe, err := dsh.Probe(ctx, opts)
	if err != nil {
		t.Fatal("model validation", err)
	}
	opts.Model.WebTools = probe.Web.Enabled()
	if !opts.Model.WebTools.Search || !opts.Model.WebTools.Fetch || searches.Load() != 1 || fetches.Load() != 1 {
		t.Fatal("gateway detection failed", opts.Model.WebTools, searches.Load(), fetches.Load())
	}
	for _, open := range []func(context.Context, dsh.Options) (*dsh.Session, error){dsh.Open, dsh.Resume} {
		opts.ExecutionBinding.Generation = filepath.Base(opts.StateDir)
		s, err := open(ctx, opts)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dsh.InputBindingPath(opts.StateDir, opts.Execution), []byte(`{"token":"fixture","endpoint":"http://fixture.invalid"}`), 0600); err != nil {
			s.Close(ctx)
			t.Fatal(err)
		}
		result, runErr := s.Run(ctx, "Check the fixture.")
		closeErr := s.Close(ctx)
		if runErr != nil || closeErr != nil || !strings.Contains(result.Text, "DONE") {
			t.Fatal("model round", runErr, closeErr)
		}
	}
	if calls.Load() != 7 || searches.Load() != 2 || fetches.Load() != 2 {
		t.Fatal("unexpected request counts", calls.Load(), searches.Load(), fetches.Load())
	}
}
