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

// A scripted model requests one shell tool. Supply the synthetic card answer
// during that step and check the next request in the same ACP turn. No search
// is dispatched and no provider credentials or existing TeamX home are used.
func TestInstalledMemberSearchCredential(t *testing.T) {
	release := os.Getenv("TEAMX_SRT_CREDENTIAL_RELEASE")
	if release == "" {
		t.Skip("requires a verified physical Linux release")
	}
	const secret = "synthetic-search-key-only"
	var current atomic.Pointer[dsh.Session]
	var calls atomic.Int32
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
		var body struct {
			Messages []struct {
				Role    string
				Content json.RawMessage
			}
			Tools []struct{ Function struct{ Name string } }
		}
		if err != nil || json.Unmarshal(raw, &body) != nil || bytes.Contains(raw, []byte(secret)) || r.Header.Get("Authorization") != "Bearer synthetic-model-key" {
			t.Error("invalid or exposed model input")
			w.WriteHeader(400)
			return
		}
		n := calls.Add(1)
		search := false
		for _, tool := range body.Tools {
			search = search || tool.Function.Name == "web_search"
		}
		if search != (n > 1) {
			t.Errorf("request %d: web_search=%t", n, search)
		}
		delta := map[string]any{"role": "assistant", "content": "DONE"}
		finish := "stop"
		if n == 1 {
			info, err := current.Load().Credential(r.Context(), "DEEPSEEK_API_KEY", secret)
			if err != nil || !info.Configured {
				t.Error("card submission", err)
			}
			args, _ := json.Marshal(map[string]string{"description": "Check fixture isolation", "command": fmt.Sprintf("test -z \"$DEEPSEEK_API_KEY\" && test ! -r %q && printf ISOLA && echo TED", filepath.Join(root, "member", "member-search-key"))})
			delta = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": "check", "type": "function", "function": map[string]any{"name": "bash", "arguments": string(args)}}}}
			finish = "tool_calls"
		}
		if n == 2 {
			isolated := false
			for _, msg := range body.Messages {
				if msg.Role == "tool" && bytes.Contains(msg.Content, []byte("ISOLATED")) {
					isolated = true
				}
			}
			if !isolated {
				t.Error("missing isolation result")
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
	f, err := New(c).WithNetwork(NetworkConfig{Policy: "public"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	if err := f.Check(ctx); err != nil {
		t.Fatal(err)
	}
	binding := agent.ExecutionBinding{UserID: "user", SpaceID: "space", Direct: true,
		MemberIdentity: agent.MemberIdentity{RoomIdentity: agent.RoomIdentity{RoomID: "room", RoomInstance: "instance"}, AgentID: "assistant", MembershipID: "member"}}
	opts := dsh.Options{
		Execution: f.ForSpace(binding.UserID, binding.SpaceID), ExecutionBinding: binding, InputBridge: true,
		BinaryPath: filepath.Join(release, "bin", "dsh"), Workspace: workspace, StateDir: state,
		Instructions: "Only run the synthetic test.", Model: dsh.ModelConfig{Protocol: "openai-completions", BaseURL: model.URL + "/v1", ModelID: "fixture", APIKeyEnv: "OPENAI_API_KEY"},
		Credential: &dsh.Credential{Ref: "fixture", Value: "synthetic-model-key"}, Environment: []string{},
		Permission: func(_ context.Context, r dsh.PermissionRequest) (string, error) {
			for _, o := range r.Options {
				if o.Kind == "allow_once" {
					return o.OptionID, nil
				}
			}
			return "", fmt.Errorf("missing allow_once")
		},
	}
	run := func(open func(context.Context, dsh.Options) (*dsh.Session, error), configured bool) {
		t.Helper()
		opts.ExecutionBinding.Generation = filepath.Base(opts.StateDir)
		s, err := open(ctx, opts)
		if err != nil {
			t.Fatal(err)
		}
		current.Store(s)
		defer func() {
			if err := s.Close(ctx); err != nil {
				t.Error(err)
			}
		}()
		info, err := s.Credential(ctx, "DEEPSEEK_API_KEY", "")
		if err != nil || info.Configured != configured {
			t.Fatal("unexpected credential readiness", info.Configured, err)
		}
		if err := os.WriteFile(dsh.InputBindingPath(opts.StateDir, opts.Execution), []byte(`{"token":"fixture","endpoint":"http://fixture.invalid"}`), 0600); err != nil {
			t.Fatal(err)
		}
		result, err := s.Run(ctx, "Check the fixture.")
		if err != nil || !strings.Contains(result.Text, "DONE") {
			t.Fatal("model round", err)
		}
	}
	run(dsh.Open, false)
	run(dsh.Resume, true)
	opts.StateDir = filepath.Join(root, "member", "second")
	run(dsh.Open, true)
	if data, err := os.ReadFile(filepath.Join(root, "member", "member-search-key")); err != nil || string(data) != secret {
		t.Fatal("missing member credential")
	}
	if calls.Load() != 4 {
		t.Fatal("unexpected model requests", calls.Load())
	}
}
