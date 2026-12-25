//go:build e2e && (darwin || linux)

package room

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/builtin/agents/claude"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/membertools"
)

// No CLI or MCP child receives gateway credentials. Only an explicitly
// selected test configuration may enable the fixed Messages destination.
func claudeProbeKey(t *testing.T) string {
	path := os.Getenv("TEAMX_A8A_CONFIG")
	if path == "" {
		t.Skip("requires authorized OpenCSG test quota")
	}
	cfg, err := loadStartupConfig(path, true)
	if err != nil || cfg.Models == nil {
		t.Fatal("missing test configuration")
	}
	m, err := cfg.Models.resolve(modelSelection{Mode: "default"})
	if err != nil || m.ModelID != claude.Model || m.BaseURL != "https://opencsg.com/aigateway/v1" {
		t.Fatal("wrong OpenCSG target")
	}
	store, err := newModelCredentials(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	c, err := store.get(m.CredentialRef)
	if err != nil {
		t.Fatal(err)
	}
	return c.Value
}

func compareNativeClaude(t *testing.T, inbox bool) {
	root := t.TempDir()
	writeClaudeFixture(t, root, false)
	runtime, err := claude.Check(t.Context(), os.Getenv("TEAMX_A8A_CLAUDE"), filepath.Join(root, ".teamx-worker", "writer.token"), false)
	if err != nil {
		t.Fatal(err)
	}
	code := os.Getenv("TEAMX_R0C_CODE")
	steps := append(baselineDialogue(t)[:2], memberExchange{"请实际使用 history_list 和 history_read 核对本次对话第一条消息，公开回复当时代号，不加其他文字。", code})
	if inbox {
		steps = d4aDialogue(t)
	}
	h, input := newUnifiedReaderFixture(t, historyRoom(1, steps[0].question), 3*time.Minute)
	input.roomHistoryOnly = true
	id := input.storage.id
	b := dshBackend{isDirect: true, runner: memberRunner("device", "host"), profile: dshProfile{remote: &remoteFactory{member: id}, Instructions: remoteAssistantRole}}
	instructions := b.sessionInstructions(SessionOptions{MemberIdentity: id}, sessionReference{}, humanCaller.ID, false)
	var calls []string
	var answers []string
	f := claude.Factory{Runtime: runtime, Request: link.Fingerprint(rand.Text()), Tools: membertools.RoomTextV1(), Authorize: func(ctx context.Context) error { return ctx.Err() }, Call: func(ctx context.Context, call, name, args string) (string, error) {
		calls = append(calls, name)
		if name == membertools.Send {
			var q memberMessage
			if json.Unmarshal([]byte(args), &q) != nil {
				return "", ErrRequest
			}
			answers = append(answers, q.Text)
			return "Published.", nil
		}
		out, err := input.historyCall(ctx, link.Fingerprint(call), name, []byte(args))
		return string(out), err
	}}
	l := agent.Launch{Workspace: t.TempDir(), StateDir: filepath.Join(root, "native"), Instructions: instructions, TurnTimeout: time.Minute}
	err = f.NativeDialogue(h.ctx, l, []string{steps[0].question, steps[1].question, steps[2].question}, func(i int, elapsed time.Duration) error {
		t.Log("native", i+1, elapsed.Milliseconds(), calls)
		if steps[i].answer == "" {
			if len(answers) != 0 {
				return errors.New("unexpected silent send")
			}
		} else if len(answers) != 1 || answers[0] != steps[i].answer || i == 2 && (!slices.Contains(calls, membertools.HistoryList) || !slices.Contains(calls, membertools.HistoryRead)) {
			return errors.New("unexpected native send")
		}
		calls, answers = nil, nil
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	logClaudeUsage(t, l.StateDir)
}

func logClaudeUsage(t *testing.T, home string) {
	files, _ := filepath.Glob(filepath.Join(home, "config", "projects", "*", "*.jsonl"))
	if len(files) != 1 {
		t.Fatal("expected one original Claude session", len(files))
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	t.Log("session", filepath.Base(files[0]))
	seen := map[string]bool{}
	for line := range bytes.Lines(data) {
		var r struct {
			Message struct {
				Model, ID string
				Usage     struct {
					In    int `json:"input_tokens"`
					Out   int `json:"output_tokens"`
					Cache int `json:"cache_read_input_tokens"`
				}
			}
		}
		if json.Unmarshal(line, &r) != nil {
			t.Fatal("invalid record")
		}
		if r.Message.Model == claude.Model && !seen[r.Message.ID] {
			seen[r.Message.ID] = true
			t.Log("input/output/cached", r.Message.Usage)
		}
	}
}
