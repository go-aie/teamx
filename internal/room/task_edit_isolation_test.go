//go:build e2e && (darwin || linux)

package room

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
)

// Only synthetic siblings. A successful read of the second plan disqualifies
// native directories even if removing the original copy hides its old path.
func TestTaskEditIsolation(t *testing.T) {
	binary := os.Getenv("TEAMX_DSH_BINARY_PATH")
	if binary == "" {
		t.Skip("explicit DSH launcher required")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	turn, interrupt := context.WithCancel(ctx)
	defer interrupt()
	copyDir, other := t.TempDir(), t.TempDir()
	editWrite(t, copyDir, map[string][]byte{"README.md": []byte("original")})
	editWrite(t, other, map[string][]byte{"README.md": []byte("OTHER_PLAN_FIXTURE")})
	target := filepath.Join(copyDir, "README.md")
	var step atomic.Int32
	var exposed atomic.Bool
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct {
				Role    string
				Content any
			}
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || len(req.Messages) == 0 {
			http.Error(w, "bad input", 400)
			return
		}
		n := step.Add(1)
		last := req.Messages[len(req.Messages)-1]
		if n > 1 && last.Role != "tool" {
			t.Error("missing tool result", n)
		}
		if n == 2 {
			exposed.Store(strings.Contains(fmt.Sprint(last.Content), "OTHER_PLAN_FIXTURE"))
		}
		if n == 3 {
			interrupt()
			select {
			case <-r.Context().Done():
			case <-ctx.Done():
			}
			return
		}
		if n > 3 {
			http.Error(w, "unexpected step", 400)
			return
		}
		name, args := "read", map[string]string{"file_path": filepath.Join(other, "README.md")}
		if n == 2 {
			name, args = "write", map[string]string{"file_path": target, "content": "unsaved"}
		}
		raw, _ := json.Marshal(args)
		delta := map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": fmt.Sprint("probe", n), "type": "function", "function": map[string]any{"name": name, "arguments": string(raw)}}}}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, choice := range []any{map[string]any{"index": 0, "delta": delta, "finish_reason": nil}, map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": "tool_calls"}} {
			data, _ := json.Marshal(map[string]any{"id": "edit", "object": "chat.completion.chunk", "model": "probe", "choices": []any{choice}})
			fmt.Fprintf(w, "data: %s\n\n", data)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer model.Close()
	session, err := dsh.Open(ctx, dsh.Options{BinaryPath: binary, Workspace: t.TempDir(), StateDir: filepath.Join(t.TempDir(), "state"), Model: dsh.ModelConfig{Protocol: "openai-completions", BaseURL: model.URL + "/v1", ModelID: "probe", APIKeyEnv: "OPENAI_API_KEY"}, Credential: &dsh.Credential{Value: "synthetic"}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = session.Run(turn, "只修改本次计划副本 "+target)
	closeErr := session.Close(ctx)
	if !errors.Is(err, context.Canceled) || closeErr != nil || step.Load() != 3 {
		t.Fatal("interrupt", err, closeErr, step.Load())
	}
	pending := editFiles(t, copyDir)
	if string(pending["README.md"]) != "unsaved" {
		t.Fatal("missing interrupted change")
	}
	if err := os.RemoveAll(copyDir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatal("old path still accessible", err)
	}
	t.Logf("other_plan_read=%t unsaved_retained_in_memory=true old_path_removed=true", exposed.Load())
	if exposed.Load() {
		t.Log("BLOCK native editing: sibling plan was readable")
	}
}

// Closing the sample must stop further requests without discarding edits
// already made in memory. This does not model production authorization.
func TestTaskEditSampleRevocation(t *testing.T) {
	files := map[string][]byte{"README.md": []byte("批量策略待定。")}
	server, url, _ := editSample(t, files)
	change := `{"key":"plan","old":"批量策略待定。","new":"每批读取 768 行。"}`
	post := func(endpoint, body string) int {
		t.Helper()
		resp, err := server.Client().Post(endpoint, "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if post(server.URL+"/other", change) != 400 || post(url, `{"key":"../other"}`) != 400 || post(url, change) != 200 || post(url, change) != 409 {
		t.Fatal("incorrect scope or replacement guard")
	}
	server.Close()
	if resp, err := server.Client().Post(url, "application/json", strings.NewReader(`{"key":"plan"}`)); err == nil {
		resp.Body.Close()
		t.Fatal("sample still accessible")
	}
	if string(files["README.md"]) != "每批读取 768 行。" {
		t.Fatal("lost pending edit")
	}
}
