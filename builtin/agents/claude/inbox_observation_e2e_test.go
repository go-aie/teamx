//go:build e2e && (darwin || linux)

package claude

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/inputstream"
)

// Collect the receiver's own stream-json without changing --bare, MCP,
// local termination, or the native proof and authorization checks.
func TestClaudeInboxObservation(t *testing.T) {
	binary := os.Getenv("TEAMX_A8A_CLAUDE")
	if binary == "" {
		t.Skip("requires Claude Code " + Version)
	}
	root := t.TempDir()
	token, wrapper := filepath.Join(root, "token"), filepath.Join(root, "capture")
	if err := os.WriteFile(token, []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Check(t.Context(), binary, token, false); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(binary, filepath.Join(root, "claude")); err != nil {
		t.Fatal(err)
	}
	const script = `#!/bin/sh
if [ "$1" = "--version" ]; then exec "${0%/*}/claude" "$@"; fi
case "$HOME" in
  */replay) set -- "$@" --replay-user-messages ;;
  */long-high) export MAX_MCP_OUTPUT_TOKENS=50000 ;;
esac
exec "${0%/*}/claude" "$@" > "$HOME/stream.jsonl"
`
	if err := os.WriteFile(wrapper, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	runtime, err := Check(t.Context(), wrapper, token, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"read", "siblings", "direct", "replay", "plain", "long", "long-high", "long-compact"} {
		t.Run(mode, func(t *testing.T) {
			direct := mode == "direct" || mode == "replay"
			var requests, reads atomic.Int32
			old := http.DefaultTransport
			defer func() { http.DefaultTransport = old }()
			id := "toolu_" + rand.Text()
			http.DefaultTransport = localGateway(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() != gateway || r.Header.Get("Authorization") != "Bearer fixture" || requests.Add(1) != 1 || direct {
					return nil, errWork
				}
				return inboxReply(id, mode == "siblings"), nil
			})
			revoked := errors.New("revoked after confirmation")
			var confirmed bool
			f := Factory{Runtime: runtime, Request: digest(rand.Text()), Authorize: func(context.Context) error {
				if !confirmed {
					t.Error("early release")
				}
				return revoked
			}, Call: func(context.Context, string, string, string) (string, error) {
				t.Error("work tool")
				return "", errWork
			}}
			l := agent.Launch{StateDir: filepath.Join(root, mode), Workspace: t.TempDir(), Instructions: "Read privately.", TurnTimeout: 30 * time.Second}
			c, err := f.Open(t.Context(), l, false)
			if err != nil {
				t.Fatal(err)
			}
			s := c.(*session)
			expectFile := mode == "long" || mode == "long-high"
			var padding string
			if expectFile || mode == "long-compact" {
				padding = strings.Repeat("<>", 3000)
			} else if mode == "plain" {
				padding = strings.Repeat("x", 6000)
			}
			var encoded strings.Builder
			encoder := json.NewEncoder(&encoded)
			encoder.SetEscapeHTML(mode != "long-compact")
			if err := encoder.Encode(padding + "撤回，不要回复。" + padding); err != nil {
				t.Fatal(err)
			}
			body := `{"entries":[{"seq":2,"text":` + strings.TrimSuffix(encoded.String(), "\n") + `}],"remaining_entries":0}`
			call := rand.Text()
			read := func(context.Context) (agent.PageContent, error) {
				reads.Add(1)
				return agent.PageContent{Body: body}, nil
			}
			p := &agent.RoomPage{Call: call, Read: read, Confirm: func(_ context.Context, got, text string) error {
				if confirmed || got != call || text != body || s.History == "" {
					return errProof
				}
				confirmed = true
				return nil
			}}
			if !direct {
				p.Inbox = &agent.RoomInbox{Directory: "room", Call: func(ctx context.Context, name, args string) (agent.PageContent, error) {
					if name == "inbox_authorize" {
						return agent.PageContent{}, nil
					}
					q, err := inputstream.DecodeStreamRead([]byte(args))
					if name != "inbox_read" || err != nil || q.Stream != "room" {
						return agent.PageContent{}, errProof
					}
					return read(ctx)
				}}
			}
			_, err = s.RunPage(t.Context(), nil, p)
			if s.Released || reads.Load() != 1 || len(s.Pages) != 1 || s.Pages[0].Call != call || s.Pages[0].Body != digest(body) {
				t.Fatal("lost receiver binding or released work", err)
			}
			if expectFile {
				if !errors.Is(err, errProof) || confirmed || s.History != "" {
					t.Fatal("accepted file reference as complete page", err)
				}
			} else if !errors.Is(err, revoked) || !errors.Is(err, ErrWorkPending) || !confirmed {
				t.Fatal("expected confirmation followed by revocation", err)
			}
			stream, err := os.Open(filepath.Join(l.StateDir, "stream.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			defer stream.Close()
			var messages []record
			var replay, ended, rawMatch bool
			lines := bufio.NewScanner(stream)
			lines.Buffer(nil, 1<<20)
			for lines.Scan() {
				var e struct {
					record
					Thread   string          `json:"session_id"`
					Parent   string          `json:"parent_tool_use_id"`
					Raw      json.RawMessage `json:"tool_use_result"`
					IsReplay bool
				}
				if json.Unmarshal(lines.Bytes(), &e) != nil || e.Thread != s.Thread || e.Parent != "" || ended {
					t.Fatal("foreign or malformed stream event")
				}
				switch e.Type {
				case "assistant", "user":
					if e.IsReplay {
						if replay || e.UUID != s.Pages[0].UUID || e.text() != body {
							t.Fatal("wrong replay")
						}
						replay = true
					}
					if e.Type == "user" && !direct {
						var result []block
						if json.Unmarshal(e.Message.Content, &result) != nil || len(result) != 1 || result[0].Type != "tool_result" {
							t.Fatal("invalid stream result")
						}
						if result[0].ToolID == id {
							if rawMatch || result[0].IsError || (block{Content: e.Raw}).resultText() != body {
								t.Fatal("missing or duplicate raw MCP result")
							}
							rawMatch = true
							if expectFile && !strings.HasPrefix(result[0].resultText(), "<persisted-output>") {
								t.Fatal("expected a persisted output reference")
							}
						}
					}
					messages = append(messages, e.record)
				case "result":
					ended = true
				}
			}
			if lines.Err() != nil || !ended || replay != (mode == "replay") {
				t.Fatal("incomplete receiver output", lines.Err())
			}
			if direct {
				if requests.Load() != 0 || mode == "direct" && len(messages) != 1 {
					t.Fatal("unexpected direct echo or external request")
				}
				t.Logf("direct replay=%t", replay)
				return
			}
			if !rawMatch || requests.Load() != 1 || s.Pages[0].Read == nil || s.Pages[0].Read.ID != id {
				t.Fatal("unbound receiver echo")
			}
			// stdout carries the native tool ID but no original prompt UUID.
			// Verify the echo against the callback binding, without JSONL.
			results, err := s.inboxResults(messages, false)
			if expectFile {
				if !errors.Is(err, errProof) {
					t.Fatal("file reference substituted for original body")
				}
				t.Logf("raw_bytes=%d inline=false confirmed=false", len(body))
				return
			}
			if err != nil || results[id] != body || len(results) != 1 {
				t.Fatal("missing receiver echo", err)
			}
			if mode == "siblings" {
				var rejected []block
				if len(messages) != 5 || json.Unmarshal(messages[3].Message.Content, &rejected) != nil ||
					len(rejected) != 1 || rejected[0].ToolID != id+"_other" || !rejected[0].IsError {
					t.Fatal("missing sibling rejection")
				}
			}
			t.Logf("echo_bytes=%d messages=%d reads=%d", len(results[id]), len(messages), reads.Load())
		})
	}
}

func inboxReply(id string, sibling bool) *http.Response {
	args := []string{`{"stream_ref":"room"}`}
	if sibling {
		args = append(args, `{"stream_ref":"other"}`)
	}
	return toolReply(id, "inbox_read", args...)
}

func toolReply(id, name string, args ...string) *http.Response {
	var stream strings.Builder
	send := func(event string) {
		var kind struct{ Type string }
		json.Unmarshal([]byte(event), &kind)
		fmt.Fprintf(&stream, "event: %s\ndata: %s\n\n", kind.Type, event)
	}
	send(`{"type":"message_start","message":{"id":"msg_` + rand.Text() + `","type":"message","role":"assistant","model":"` + Model + `","content":[],"usage":{"input_tokens":0,"output_tokens":0}}}`)
	for i, arg := range args {
		send(fmt.Sprintf(`{"type":"content_block_start","index":%d,"content_block":{"type":"tool_use","id":"%s","name":"mcp__teamx__%s","input":{}}}`, i, id, name))
		send(fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"input_json_delta","partial_json":%q}}`, i, arg))
		send(fmt.Sprintf(`{"type":"content_block_stop","index":%d}`, i))
		id += "_other"
	}
	send(`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":0}}`)
	send(`{"type":"message_stop"}`)
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(stream.String()))}
}
