package claude

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os/exec"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/go-aie/teamx/internal/membertools"
	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"
)

func environment(home string) []string {
	return []string{"HOME=" + home, "PATH=/usr/bin:/bin", "TMPDIR=" + home, "CLAUDE_CONFIG_DIR=" + filepath.Join(home, "config"), "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1", "CLAUDE_CODE_DISABLE_AUTOUPDATER=1"}
}

// Each CLI process gets its own unguessable loopback endpoint. The
// page receiver is local only. The Inbox receiver has its own restricted MCP set.
func (s *session) run(ctx context.Context, id, prompt string, bodies []string, resume bool) error {
	if err := s.check(); err != nil {
		return err
	}
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	route := "/" + rand.Text()
	base := "http://" + listener.Addr().String() + route
	args := []string{"-p", "--bare", "--setting-sources", "", "--strict-mcp-config", "--disable-slash-commands", "--tools", "", "--permission-mode", "dontAsk", "--system-prompt", s.instructions, "--model", Model, "--input-format", "stream-json", "--output-format", "stream-json", "--verbose"}
	if !resume {
		args = append(args, "--session-id", s.Thread)
	} else {
		args = append(args, "--resume", s.Thread)
	}
	mux := http.NewServeMux()
	if bodies == nil {
		mux.HandleFunc("POST "+route+"/v1/messages", acknowledge)
	} else {
		mux.HandleFunc("POST "+route+"/v1/messages", func(w http.ResponseWriter, r *http.Request) {
			if s.localAck != nil && s.localAck.Load() {
				acknowledge(w, r)
				return
			}
			if err := s.forward(ctx, w, r, bodies); err != nil {
				cancel(err)
				w.WriteHeader(403)
			}
		})
		if len(s.Tools) > 0 {
			mux.Handle("POST "+route+"/mcp", s.tools(ctx, id, cancel))
			config, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{membertools.MCPServer: map[string]string{"type": "http", "url": base + "/mcp"}}})
			args = append(args, "--mcp-config", string(config), "--allowedTools")
			for _, d := range s.Tools {
				args = append(args, membertools.MCPPrefix+d.Name)
			}
		}
	}
	srv := http.Server{Handler: mux, ReadTimeout: 15 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	go srv.Serve(listener)
	input, _ := json.Marshal(map[string]any{"type": "user", "session_id": s.Thread, "uuid": id, "message": map[string]string{"role": "user", "content": prompt}})
	cmd := exec.CommandContext(ctx, s.binary, args...)
	cmd.Dir = s.Workspace
	cmd.Env = append(environment(s.home), "ANTHROPIC_API_KEY=local", "ANTHROPIC_BASE_URL="+base)
	cmd.Stdin = bytes.NewReader(append(input, '\n'))
	err = runProcess(cmd)
	cause := context.Cause(ctx)
	cancel(nil)
	// Join gateway and MCP handlers before writing any exit receipt.
	if e := srv.Shutdown(context.Background()); e != nil {
		return errors.Join(err, ErrPending)
	}
	if err != nil || cause != nil {
		return errors.Join(err, cause)
	}
	rows, _, err := s.history()
	if err != nil || !slices.ContainsFunc(rows, func(r record) bool { return r.UUID == id && r.text() == prompt }) {
		return errProof
	}
	last := rows[len(rows)-1]
	expected := Model
	if s.localAck != nil && s.localAck.Load() {
		expected = "local-receipt"
	}
	if last.Type != "assistant" || bodies != nil && last.Message.Model != expected {
		return errWork
	}
	return nil
}

func acknowledge(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	for _, event := range []string{
		`{"type":"message_start","message":{"id":"msg_` + rand.Text() + `","type":"message","role":"assistant","model":"local-receipt","content":[],"usage":{"input_tokens":0,"output_tokens":0}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"OK"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":0}}`,
		`{"type":"message_stop"}`,
	} {
		var e struct{ Type string }
		json.Unmarshal([]byte(event), &e)
		fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.Type, event)
	}
}

// Refuse compaction, missing tools and provider/model substitution. Verify
// the actual resumed request, not just the native checkpoint on disk.
func (s *session) validRequest(data []byte, bodies []string) bool {
	var req struct {
		Model    string
		Tools    []struct{ Name string }
		Messages []struct {
			Role    string
			Content json.RawMessage
		}
	}
	if json.Unmarshal(data, &req) != nil || req.Model != Model || len(req.Tools) != len(s.Tools) || len(bodies) == 0 {
		return false
	}
	for _, d := range s.Tools {
		if !slices.ContainsFunc(req.Tools, func(t struct{ Name string }) bool { return t.Name == membertools.MCPPrefix+d.Name }) {
			return false
		}
	}
	var rows []record
	for _, m := range req.Messages {
		row := record{Type: m.Role}
		row.Message.Content = m.Content
		rows = append(rows, row)
	}
	results, err := s.inboxResults(rows, false)
	if err != nil {
		return false
	}
	n := 0
	for _, m := range req.Messages {
		if m.Role != "user" {
			continue
		}
		var text string
		if json.Unmarshal(m.Content, &text) == nil {
			if n < len(bodies) && text == bodies[n] && (n >= len(s.Pages) || s.Pages[n].Read == nil) {
				n++
			}
			continue
		}
		var parts []block
		if json.Unmarshal(m.Content, &parts) != nil {
			return false
		}
		for _, b := range parts {
			if n < len(bodies) && n < len(s.Pages) && s.Pages[n].Read != nil {
				if b.Type == "tool_result" && b.ToolID == s.Pages[n].Read.ID && results[b.ToolID] == bodies[n] {
					n++
				}
			} else if n < len(bodies) && b.Type == "text" && b.Text == bodies[n] {
				n++
			}
		}
	}
	return n == len(bodies)
}
func (s *session) forward(ctx context.Context, w http.ResponseWriter, r *http.Request, bodies []string) error {
	data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<20))
	if err != nil || !s.validRequest(data, bodies) {
		return errProof
	}
	if err = s.Authorize(ctx); err != nil {
		return err
	}
	token, err := s.token()
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(r.Context(), "POST", gateway, bytes.NewReader(data))
	if err != nil {
		return errWork
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Anthropic-Version", "2023-06-01")
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		return errWork
	}
	defer res.Body.Close()
	if res.StatusCode == 401 || res.StatusCode == 403 {
		return ErrLogin
	}
	if res.StatusCode != 200 {
		return fmt.Errorf("OpenCSG HTTP %d", res.StatusCode)
	}
	w.Header().Set("Content-Type", res.Header.Get("Content-Type"))
	if _, err = io.Copy(w, res.Body); err != nil {
		return errWork
	}
	return nil
}

func (s *session) tools(ctx context.Context, work string, cancel context.CancelCauseFunc) http.Handler {
	m := server.NewMCPServer(membertools.MCPServer, "1", server.WithToolCapabilities(false))
	var mu sync.Mutex
	used := map[string]bool{}
	for _, d := range s.Tools {
		m.AddTool(mcp.NewToolWithRawSchema(d.Name, d.Description, json.RawMessage(d.Schema)), func(_ context.Context, q mcp.CallToolRequest) (*mcp.CallToolResult, error) {
			mu.Lock()
			defer mu.Unlock()
			args, err := json.Marshal(q.GetArguments())
			if err != nil || len(args) > 128<<10 || q.Params.Name != d.Name {
				return mcp.NewToolResultError("Invalid arguments"), nil
			}
			if s.localAck != nil && s.localAck.Load() {
				return mcp.NewToolResultError(extraRead), nil
			}
			id, err := s.callID(ctx, work, d.Name, args)
			if err != nil || used[id] || ctx.Err() != nil || s.check() != nil {
				cancel(errProof)
				return nil, errProof
			}
			used[id] = true
			out, err := s.Call(ctx, id, d.Name, string(args))
			if errors.Is(err, membertools.ErrChannel) {
				cancel(err)
				return nil, membertools.ErrChannel
			}
			if err != nil {
				return mcp.NewToolResultError(err.Error()), nil
			}
			return mcp.NewToolResultText(out), nil
		})
	}
	return server.NewStreamableHTTPServer(m, server.WithStateLess(true), server.WithDisableStreaming(true), server.WithMaxRequestBodyBytes(256<<10))
}

func (s *session) callID(ctx context.Context, work, name string, args []byte) (string, error) {
	// The CLI can start MCP before its buffered JSONL write is visible.
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		rows, _, err := s.history()
		if err == nil {
			id, err := pendingCall(rows, work, name, args)
			if !errors.Is(err, errNotFlushed) {
				return id, err
			}
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
	return "", errProof
}
