//go:build e2e && (darwin || linux)

package room

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

const probeModel = "deepseek-v4.1-flash-1017"
const probeVersion = "2.1.132"
const probeGuide = "Answer the user's request exactly. When given Room pages, use their messages in order. Use only the supplied tool when requested."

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
	if err != nil || m.ModelID != probeModel || m.BaseURL != "https://opencsg.com/aigateway/v1" {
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

func probeUUID() string {
	var b [16]byte
	rand.Read(b[:])
	b[6], b[8] = b[6]&15|64, b[8]&63|128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

type claudeProbe struct {
	started                bool
	home, dir, sid, binary string
	pages                  []probePage
}
type probePage struct{ UUID, Call, Body string }
type probeDelivery struct {
	Session, Operation string
	Pages              []probePage
}

func newClaudeProbe(t *testing.T) *claudeProbe {
	binary := os.Getenv("TEAMX_A8A_CLAUDE")
	if binary == "" {
		t.Skip("requires isolated Claude Code probe")
	}
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil || !filepath.IsAbs(binary) {
		t.Fatal("expected absolute CLI path", err)
	}
	p := &claudeProbe{home: home, dir: filepath.Join(home, "empty"), sid: probeUUID(), binary: binary}
	if err = os.Mkdir(p.dir, 0700); err != nil {
		t.Fatal(err)
	}
	t.Log("session", p.sid)
	return p
}

type probeRecord struct {
	Type, SessionID, UUID, Version, Cwd, ParentUUID string
	IsSidechain                                     bool
	Message                                         struct {
		Role, Model string
		Content     json.RawMessage
	}
}
type probeBlock struct {
	Type, ID, Name string
	ToolID         string `json:"tool_use_id"`
	IsError        bool   `json:"is_error"`
	Input, Content json.RawMessage
}

// Only native user records count. Queue entries and CLI stdout are not
// receipts. Keep the original Call out of the prompt by binding a fresh UUID.
func (p *claudeProbe) history() ([]probeRecord, error) {
	files, err := filepath.Glob(filepath.Join(p.home, "config", "projects", "*", p.sid+".jsonl"))
	if err != nil || len(files) != 1 {
		return nil, ErrIdentity
	}
	data, err := os.ReadFile(files[0])
	if err != nil || !bytes.HasSuffix(data, []byte("\n")) {
		return nil, ErrIdentity
	}
	var records []probeRecord
	for line := range bytes.Lines(data) {
		var r probeRecord
		if json.Unmarshal(line, &r) != nil || r.SessionID != p.sid {
			return nil, ErrIdentity
		}
		if r.Type == "queue-operation" || r.Type == "last-prompt" {
			continue
		}
		if r.Cwd != p.dir || r.Version != probeVersion || r.IsSidechain || r.UUID == "" || r.Type != r.Message.Role || (r.Type != "user" && r.Type != "assistant") {
			return nil, fmt.Errorf("invalid native record %q cwd=%t", r.Type, r.Cwd == p.dir)
		}
		if (len(records) == 0 && r.ParentUUID != "") || (len(records) > 0 && r.ParentUUID != records[len(records)-1].UUID) {
			return nil, fmt.Errorf("broken chain at %s %d", r.Type, len(records))
		}
		records = append(records, r)
	}
	return records, nil
}

func (p *claudeProbe) proof() (string, error) {
	records, err := p.history()
	if err != nil {
		return "", err
	}
	seen := 0
	var text string
	for _, r := range records {
		i := slices.IndexFunc(p.pages, func(v probePage) bool { return v.UUID == r.UUID })
		if i < 0 {
			continue
		}
		if i != seen || r.Type != "user" || json.Unmarshal(r.Message.Content, &text) != nil || text != p.pages[i].Body {
			return "", ErrIdentity
		}
		seen++
	}
	if seen == 0 || seen != len(p.pages) {
		return "", ErrIdentity
	}
	return text, nil
}

type probeStep struct {
	prompt, uuid, tool, key string
	// Only the local, tool-free receipt process can run without an upstream.
	authorize func(context.Context) error
	invoke    func(context.Context, []byte) (string, error)
	interrupt bool
}

// The stand-in only terminates a receipt turn. It has no model, tools or
// forwarding route. Its fixed reply is never used to prove delivery.
func probeAck(w http.ResponseWriter) {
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

func (p *claudeProbe) command(t *testing.T, ctx context.Context, step probeStep, endpoint string) *exec.Cmd {
	args := []string{
		"-p", "--bare", "--setting-sources", "", "--strict-mcp-config", "--disable-slash-commands",
		"--tools", "", "--permission-mode", "dontAsk", "--system-prompt", probeGuide, "--model", probeModel,
		"--input-format", "stream-json", "--output-format", "stream-json", "--verbose",
	}
	if p.started {
		if _, err := p.history(); err != nil {
			t.Fatal(err)
		}
		args = append(args, "--resume", p.sid)
	} else {
		args = append(args, "--session-id", p.sid)
		p.started = true
	}
	if step.tool != "" {
		python, err := exec.LookPath("python3")
		if err != nil {
			t.Fatal(err)
		}
		script, err := filepath.Abs("testdata/claude_probe.py")
		if err != nil {
			t.Fatal(err)
		}
		config, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{"probe": map[string]any{"command": python, "args": []string{script, endpoint + "/tool", step.tool}}}})
		args = append(args, "--mcp-config", string(config), "--allowedTools", "mcp__probe__"+step.tool)
	}
	input, _ := json.Marshal(map[string]any{"type": "user", "session_id": p.sid, "uuid": step.uuid, "message": map[string]string{"role": "user", "content": step.prompt}})
	cmd := exec.CommandContext(ctx, p.binary, args...)
	cmd.Dir = p.dir
	cmd.Env = []string{
		"HOME=" + p.home, "PATH=/usr/bin:/bin", "TMPDIR=" + p.home,
		"CLAUDE_CONFIG_DIR=" + filepath.Join(p.home, "config"), "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1",
		"ANTHROPIC_API_KEY=local", "ANTHROPIC_BASE_URL=" + endpoint,
	}
	cmd.Stdin = bytes.NewReader(append(input, '\n'))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = 3 * time.Second
	return cmd
}

func (p *claudeProbe) validRequest(data []byte, step probeStep) bool {
	var body struct {
		Model    string
		Tools    []struct{ Name string }
		Messages []struct {
			Role    string
			Content json.RawMessage
		}
	}
	if json.Unmarshal(data, &body) != nil ||
		body.Model != probeModel ||
		(step.tool == "" && len(body.Tools) != 0) ||
		(step.tool != "" && (len(body.Tools) != 1 || body.Tools[0].Name != "mcp__probe__"+step.tool)) {
		return false
	}
	// Fail closed if resume dropped, truncated or reordered any received page.
	n := 0
	for _, m := range body.Messages {
		var text string
		if m.Role == "user" && json.Unmarshal(m.Content, &text) == nil && n < len(p.pages) && text == p.pages[n].Body {
			n++
			continue
		}
		var blocks []struct{ Type, Text string }
		json.Unmarshal(m.Content, &blocks)
		for _, b := range blocks {
			if m.Role == "user" && b.Type == "text" && n < len(p.pages) && b.Text == p.pages[n].Body {
				n++
			}
		}
	}
	return n == len(p.pages)
}

func (p *claudeProbe) run(t *testing.T, step probeStep) string {
	t.Helper()
	if step.key == "" && step.tool != "" || step.key != "" && len(p.pages) > 0 && step.authorize == nil {
		t.Fatal("invalid receipt or work permissions")
	}
	start := time.Now()
	ctx, cancel := context.WithTimeout(t.Context(), 55*time.Second)
	defer cancel()
	var mu sync.Mutex
	requests, calls, child := 0, 0, 0
	route := "/" + rand.Text()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "HEAD" {
			return
		}
		mu.Lock()
		defer mu.Unlock()
		reject := func(reason any) { t.Error("probe refused", reason); w.WriteHeader(400) }
		data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 2<<20))
		if err != nil || r.Method != "POST" || !strings.HasPrefix(r.URL.Path, route+"/") {
			reject("unexpected request")
			return
		}
		if step.authorize != nil {
			if err = step.authorize(ctx); err != nil {
				reject(err)
				return
			}
		}
		if r.URL.Path == route+"/tool" {
			calls++
			child, err = strconv.Atoi(r.Header.Get("X-Probe-Pid"))
			if err != nil || child <= 1 || syscall.Kill(child, 0) != nil {
				reject("missing live MCP child")
				return
			}
			if step.invoke == nil || calls != 1 || step.key == "" || requests != 1 {
				reject("unexpected tool")
				return
			}
			output, e := step.invoke(ctx, data)
			if e != nil {
				reject(e)
				return
			}
			if step.interrupt {
				cancel()
				panic(http.ErrAbortHandler)
			}
			io.WriteString(w, output)
			return
		}
		requests++
		if r.URL.Path != route+"/v1/messages" || requests > 1+calls || !p.validRequest(data, step) {
			reject("unexpected model request, tools or Room context")
			return
		}
		if step.key == "" {
			if step.interrupt {
				// Wait for the first native write, without inspecting the contents.
				// Kill the CLI while it still waits for a response, before proof.
				for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
					files, _ := filepath.Glob(filepath.Join(p.home, "config", "projects", "*", p.sid+".jsonl"))
					if len(files) == 1 {
						if info, e := os.Stat(files[0]); e == nil && info.Size() > 0 {
							cancel()
							panic(http.ErrAbortHandler)
						}
					}
					time.Sleep(10 * time.Millisecond)
				}
				reject("no native write before interruption")
				return
			}
			probeAck(w)
			return
		}
		req, _ := http.NewRequestWithContext(ctx, "POST", "https://opencsg.com/aigateway/v1/messages", bytes.NewReader(data))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Anthropic-Version", "2023-06-01")
		req.Header.Set("Authorization", "Bearer "+step.key)
		resp, e := http.DefaultTransport.RoundTrip(req)
		if e != nil {
			reject("gateway transport")
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != 200 {
			reject(resp.StatusCode)
			return
		}
		w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
		io.Copy(w, resp.Body)
	}))
	defer server.Close()
	if step.uuid == "" {
		step.uuid = probeUUID()
	}
	cmd := p.command(t, ctx, step, server.URL+route)
	out, err := cmd.Output()
	server.Close()
	if cmd.ProcessState == nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(3 * time.Second); !errors.Is(syscall.Kill(-cmd.Process.Pid, 0), syscall.ESRCH) || child > 1 && !errors.Is(syscall.Kill(child, 0), syscall.ESRCH); {
		if time.Now().After(deadline) {
			t.Fatal("unsettled CLI process group")
		}
		time.Sleep(10 * time.Millisecond)
	}
	type cliResult struct {
		Type, Result string
		Session      string `json:"session_id"`
		Turns        int    `json:"num_turns"`
		Usage        struct {
			In     int `json:"input_tokens"`
			Out    int `json:"output_tokens"`
			Cached int `json:"cache_read_input_tokens"`
		}
	}
	var result cliResult
	for line := range bytes.Lines(out) {
		result = cliResult{}
		if json.Unmarshal(line, &result) != nil || result.Session != p.sid {
			t.Fatal("wrong native output")
		}
	}
	t.Logf("exit=%s elapsed=%v requests=%d upstream=%t tools=%d turns=%d tokens=%+v", cmd.ProcessState, time.Since(start).Round(time.Millisecond), requests, step.key != "", calls, result.Turns, result.Usage)
	if step.interrupt {
		if (calls != 1 && step.key != "") || !errors.Is(ctx.Err(), context.Canceled) || cmd.ProcessState.Exited() {
			t.Fatal("missed interruption")
		}
		return ""
	}
	if err != nil || result.Type != "result" || requests != 1+calls || (step.tool != "" && calls != 1) {
		t.Fatal("unexpected CLI outcome", err)
	}
	records, e := p.history()
	if e != nil || len(records) == 0 {
		t.Fatal("missing completed session", e)
	}
	last := records[len(records)-1]
	if step.key != "" && last.Message.Model != probeModel {
		t.Fatal("returned model", last.Message.Model)
	}
	if !slices.ContainsFunc(records, func(r probeRecord) bool {
		var text string
		return r.UUID == step.uuid && r.Type == "user" && json.Unmarshal(r.Message.Content, &text) == nil && text == step.prompt
	}) {
		t.Fatal("missing native input")
	}
	return result.Result
}

func (p *claudeProbe) checkMarker(t *testing.T, want string) {
	records, err := p.history()
	if err != nil {
		t.Fatal("history", err)
	}
	use := ""
	matches := 0
	for _, r := range records {
		var blocks []probeBlock
		if json.Unmarshal(r.Message.Content, &blocks) != nil {
			continue
		}
		for _, b := range blocks {
			switch b.Type {
			case "tool_use":
				if use != "" || b.Name != "mcp__probe__read_marker" || b.ID == "" || r.Type != "assistant" {
					t.Fatal("wrong tool")
				}
				use = b.ID
			case "tool_result":
				var text string
				var parts []struct{ Type, Text string }
				match := json.Unmarshal(b.Content, &text) == nil && text == want ||
					json.Unmarshal(b.Content, &parts) == nil && len(parts) == 1 && parts[0].Type == "text" && parts[0].Text == want
				if use == "" || b.ToolID != use || r.Type != "user" || b.IsError || !match {
					t.Fatal("wrong tool result")
				}
				matches++
			}
		}
	}
	if matches != 1 {
		t.Fatal("missing native marker result")
	}
	t.Log("tool_use/result", use)
}

// A stdio JSON-RPC ID is not a native tool_use ID. This experiment permits
// only one send. Match its arguments on the current assistant record before
// accepting it, even when the CLI has not flushed the record at tool entry.
func (p *claudeProbe) pendingSend(ctx context.Context, text string) (string, error) {
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
		rows, err := p.history()
		if err == nil && len(rows) > 0 {
			last := rows[len(rows)-1]
			var blocks []probeBlock
			if last.Type == "assistant" && last.Message.Model == probeModel && json.Unmarshal(last.Message.Content, &blocks) == nil {
				id := ""
				for _, b := range blocks {
					if b.Type != "tool_use" {
						continue
					}
					var q memberMessage
					if id != "" || b.Name != "mcp__probe__send" || b.ID == "" || json.Unmarshal(b.Input, &q) != nil || q != (memberMessage{Text: text}) {
						return "", ErrIdentity
					}
					id = b.ID
				}
				if id != "" {
					return id, nil
				}
			}
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
	return "", errors.New("missing native tool call before send")
}
