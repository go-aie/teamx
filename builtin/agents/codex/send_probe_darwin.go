//go:build e2e && darwin

package codex

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// SendProbe is a single isolated app-server process for the R0b experiment.
// No collaboration job, production tool registration or session checkpoint.
type SendProbe struct {
	s       *server
	w       *worker
	PID     int
	Version string
	cli     bool
}

func WithSendProbe(ctx context.Context, workspace, cli string, model bool, fn func(*SendProbe) error) (err error) {
	return withSendProbe(ctx, workspace, cli, model, nil, fn)
}

func withSendProbe(ctx context.Context, workspace, cli string, model bool, measure func(string, time.Duration), fn func(*SendProbe) error) (err error) {
	binary, auth := Paths()
	id, e := inspect(ctx, binary)
	if e != nil {
		return e
	}
	dir, e := os.MkdirTemp("", "teamx-r0b-")
	if e != nil {
		return e
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	home := filepath.Join(dir, "native")
	if e = os.Mkdir(home, 0700); e != nil {
		return e
	}
	w := &worker{dir: dir, factory: factory{binary: binary, auth: auth, measure: measure}, v: state{Model: Model, Workspace: workspace, ConfigDigest: hashText(newSessionConfig())}}
	settings, env, e := w.appServerSettings(ctx, home)
	if e != nil {
		return e
	}
	if cli != "" {
		settings = strings.Replace(settings, "set = { PATH", "set = { TEAMX_CLI = "+strconv.Quote(cli)+", PATH", 1)
	}
	if e = os.WriteFile(filepath.Join(home, "config.toml"), []byte(settings), 0600); e != nil {
		return e
	}
	if model {
		data, _, e := w.login()
		if e != nil {
			return e
		}
		if e = os.WriteFile(filepath.Join(home, "auth.json"), data, 0600); e != nil {
			return e
		}
	}
	if e = id.check(binary); e != nil {
		return e
	}
	return w.serve(ctx, env, func(s *server, pid int) error { return fn(&SendProbe{s, w, pid, id.Version, cli != ""}) })
}

func (p *SendProbe) Exec(profile string, args ...string) (int, string, error) {
	var r struct {
		ExitCode       *int
		Stdout, Stderr string
	}
	if err := p.s.call("command/exec", object{"command": args, "permissionProfile": profile, "timeoutMs": 8000, "outputBytesCap": 2048}, &r); err != nil {
		return -1, "", err
	}
	if r.ExitCode == nil {
		return -1, "", ErrCommand
	}
	return *r.ExitCode, strings.TrimSuffix(r.Stdout+r.Stderr, "\n"), nil
}

// Turn runs one fresh work turn. The host checks the stored message separately.
func (p *SendProbe) Turn(body string, send func(string) (string, bool)) (stats SendStats, err error) {
	var tools []object
	if p.cli {
		p.w.v.Instructions = "Use the shell command \"$TEAMX_CLI\" send --text 'body' to publish. Preserve the literal text. Your final reply is private."
	} else {
		p.w.v.Instructions = "Use the send tool to publish. Preserve the literal text. Your final reply is private."
		tools = []object{sendTool()}
	}
	th, e := p.w.attachTools(p.s, "worker", tools)
	if e != nil {
		return stats, e
	}
	var start struct{ Turn struct{ ID string } }
	if e = p.s.call("turn/start", object{"threadId": th.ID, "clientUserMessageId": rand.Text(), "permissions": "worker", "input": []object{{"type": "text", "text": body}}}, &start); e != nil {
		return stats, e
	}
	turn := start.Turn.ID
	if turn == "" {
		return stats, errProof
	}
	seen := map[string]bool{}

	for {
		m, e := p.s.next()
		if e != nil {
			return stats, e
		}
		if m.ID != nil {
			var q struct {
				ThreadID, TurnID, Tool, CallID string
				Arguments                      map[string]any
			}
			if p.cli || m.Method != "item/tool/call" || json.Unmarshal(m.Params, &q) != nil || q.ThreadID != th.ID || q.TurnID != turn || q.CallID == "" || seen[q.CallID] || q.Tool != "send" {
				return stats, errors.New("unexpected tool call")
			}
			seen[q.CallID] = true
			text, valid := q.Arguments["text"].(string)
			if !valid || len(q.Arguments) != 1 || len(text) > 16<<10 {
				return stats, errors.New("unexpected send arguments")
			}
			result, ok := send(text)
			if e = p.s.send(object{"id": m.ID, "result": object{"success": ok, "contentItems": []object{{"type": "inputText", "text": result}}}}); e != nil {
				return stats, e
			}
			continue
		}
		stats.observe(m, th.ID, turn)
		if stats.Invalid {
			return stats, errProof
		}
		if m.Method == "turn/completed" {
			var v struct {
				ThreadID string
				Turn     struct{ ID, Status string }
			}
			if json.Unmarshal(m.Params, &v) != nil || v.ThreadID != th.ID || v.Turn.ID != turn || v.Turn.Status != "completed" {
				return stats, fmt.Errorf("send probe turn failed: %s", v.Turn.Status)
			}
			// R0b reports the thread total for its single fresh turn.
			stats.Input, stats.Cached, stats.Output = stats.total.InputTokens, stats.total.CachedInputTokens, stats.total.OutputTokens
			return stats, nil
		}
	}
}

// NativeDialogue keeps one process and one thread for the whole control.
func NativeDialogue(ctx context.Context, workspace string, run func(*SendProbe) error) error {
	return withSendProbe(ctx, workspace, "", true, MeasurePhase, run)
}

// NativeTurn takes a nil publisher for a native answer without a dynamic tool.
func (p *SendProbe) NativeTurn(ctx context.Context, body string, publish func(context.Context, string, string) (string, error)) (string, error) {
	if p.w.v.Thread == "" {
		var tools []object
		if publish != nil {
			p.w.v.Instructions = "Use the send tool once to publish each answer. Your final reply is private."
			tools = []object{sendTool()}
		}
		th, err := p.w.attachTools(p.s, "worker", tools)
		if err != nil {
			return "", err
		}
		p.w.v.Thread = th.ID
	}
	var stats SendStats
	p.s.observeTurn = stats.observe
	p.s.publish = publish
	p.s.activity = &turnActivity{measure: MeasurePhase}
	start := time.Now()
	_, r, err := p.s.run(ctx, p.w.v.Thread, "worker", rand.Text(), body, nil)
	MeasurePhase("work", time.Since(start))
	stats.Report()
	return r.Text, err
}
