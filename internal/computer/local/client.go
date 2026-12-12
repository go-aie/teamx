//go:build darwin || linux

// Package local owns the per-login desktop lease and one disposable CUA
// connection per approved TeamX turn.
package local

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/go-aie/teamx/internal/computer"
)

const revision = "2025-11-25"
const reference = "cua_get_api_reference"
const sessionConsent = "Allow for this session"

type object = map[string]any

var protocol = errors.New("invalid or unavailable CUA response")

type client struct {
	cmd      *exec.Cmd
	reader   io.ReadCloser
	in       io.WriteCloser
	out      *bufio.Scanner
	writes   sync.Mutex
	seq      int
	contract computer.Contract
}

func start(ctx context.Context, binary, root string) (*client, error) {
	home, work, tmp := filepath.Join(root, "home"), filepath.Join(root, "work"), filepath.Join(root, "tmp")
	profile := filepath.Join(home, "profiles", "cua-mcp")
	for _, p := range []string{profile, work, tmp} {
		if err := os.MkdirAll(p, 0700); err != nil {
			return nil, err
		}
	}
	if err := os.WriteFile(filepath.Join(profile, "package.json"), []byte(`{"name":"dsh-profile-cua-mcp","private":true,"dependencies":{},"dsh":{"profile":{"bundles":["@deepseek-ai/dsh-cua-mcp"]}}}`), 0600); err != nil {
		return nil, err
	}
	cmd := exec.Command(binary, "--profile", "cua-mcp")
	cmd.Dir = work
	cmd.Env = []string{"HOME=" + home, "DSH_HOME=" + home, "TMPDIR=" + tmp, "PATH=/usr/bin:/bin", "DSH_CUA_WORKSPACE=" + work, "DSH_PERMISSION_MODE=workspace-write", "DSH_CUA_CONSENT=elicit"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		return nil, err
	}
	c := &client{cmd: cmd, reader: out, in: in, out: bufio.NewScanner(out)}
	c.out.Buffer(nil, computer.ResponseLimit)
	raw, err := c.request(ctx, "initialize", object{"protocolVersion": revision, "capabilities": object{"elicitation": object{"form": object{}}}, "clientInfo": object{"name": "teamx", "version": "1"}}, nil)
	var init struct{ ProtocolVersion string }
	if err != nil || json.Unmarshal(raw, &init) != nil || init.ProtocolVersion != revision || c.send(object{"method": "notifications/initialized"}) != nil {
		return c, protocol
	}
	raw, err = c.request(ctx, "tools/list", object{}, nil)
	var list struct {
		Tools      []json.RawMessage
		NextCursor string
	}
	if err != nil || json.Unmarshal(raw, &list) != nil || len(list.Tools) != 3 || list.NextCursor != "" {
		return c, protocol
	}
	var tools []computer.Tool
	for _, d := range list.Tools {
		var t struct{ Name string }
		if json.Unmarshal(d, &t) != nil || !slices.Contains([]string{reference, "cua_run_code", "cua_reset"}, t.Name) {
			return c, protocol
		}
		tools = append(tools, computer.Tool{Name: t.Name, NativeName: t.Name, ReadOnly: t.Name == reference, RequiresImages: t.Name == "cua_run_code", Definition: d})
	}
	c.contract, err = computer.NewContract("local", map[string]string{"mcp": revision}, tools)
	return c, err
}

func (c *client) send(msg object) error {
	c.writes.Lock()
	defer c.writes.Unlock()
	msg["jsonrpc"] = "2.0"
	return json.NewEncoder(c.in).Encode(msg)
}

// Each connection has one outstanding request. Cancellation interrupts both a
// blocked writer and reader. A cancelled transport is never reused.
func (c *client) request(ctx context.Context, method string, params object, ask func(string) bool) (json.RawMessage, error) {
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	c.seq++
	id := c.seq
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		// Try protocol cancellation first, then EOF and a bounded group kill.
		timer := time.AfterFunc(300*time.Millisecond, func() {
			_ = syscall.Kill(-c.cmd.Process.Pid, syscall.SIGKILL)
			_ = c.reader.Close()
		})
		defer timer.Stop()
		if c.writes.TryLock() {
			_ = json.NewEncoder(c.in).Encode(object{"jsonrpc": "2.0", "method": "notifications/cancelled", "params": object{"requestId": id}})
			c.writes.Unlock()
		}
		_ = c.in.Close()
		_ = c.reader.Close()
	})
	defer func() {
		if !stop() {
			<-done
		}
	}()
	if c.send(object{"id": id, "method": method, "params": params}) != nil {
		return nil, protocol
	}
	for n := 0; n < 64 && c.out.Scan(); n++ {
		var m struct {
			JSONRPC, Method   string
			ID, Result, Error json.RawMessage
			Params            struct {
				Mode, Message   string
				RequestedSchema struct {
					Properties struct{ Decision struct{ Enum []string } }
				}
			}
		}
		if ctx.Err() != nil || json.Unmarshal(c.out.Bytes(), &m) != nil || m.JSONRPC != "2.0" || m.Error != nil {
			return nil, protocol
		}
		if m.Method == "" {
			if string(m.ID) != strconv.Itoa(id) || len(m.Result) == 0 || m.Result[0] != '{' {
				return nil, protocol
			}
			return m.Result, nil
		}
		if len(m.ID) == 0 && strings.HasPrefix(m.Method, "notifications/") {
			continue
		}
		if len(m.ID) == 0 || len(m.ID) > 256 || m.Result != nil {
			return nil, protocol
		}
		result := object{}
		switch m.Method {
		case "ping":
		case "elicitation/create":
			p := m.Params
			if ask == nil || p.Message == "" || len(p.Message) > 2048 || (p.Mode != "" && p.Mode != "form") || !slices.Contains(p.RequestedSchema.Properties.Decision.Enum, sessionConsent) || !ask(p.Message) || ctx.Err() != nil {
				_ = c.send(object{"id": m.ID, "result": object{"action": "decline"}})
				return nil, protocol
			}
			result = object{"action": "accept", "content": object{"decision": sessionConsent}}
		default:
			return nil, protocol
		}
		if c.send(object{"id": m.ID, "result": result}) != nil {
			return nil, protocol
		}
	}
	return nil, protocol
}
func (c *client) call(ctx context.Context, name string, args any, ask func(string) bool) (json.RawMessage, error) {
	raw, err := c.request(ctx, "tools/call", object{"name": name, "arguments": args}, ask)
	var result struct {
		Content []json.RawMessage
		IsError bool
	}
	if err != nil || len(raw) > computer.ResponseLimit-1024 || json.Unmarshal(raw, &result) != nil || result.Content == nil {
		return nil, protocol
	}
	return raw, nil
}
func (c *client) readiness(ctx context.Context) string {
	raw, err := c.call(ctx, "cua_run_code", object{"description": "TeamX desktop readiness", "timeoutMs": 5000, "code": `{ const c = await cua.getCapabilities(); inspect(JSON.stringify({permissions:c.permissions, locked:c.sessionLocked})) }`}, nil)
	var res struct {
		IsError bool
		Content []struct{ Text string }
	}
	var caps struct {
		Locked      *bool
		Permissions struct{ Accessibility, ScreenRecording bool }
	}
	if err != nil || json.Unmarshal(raw, &res) != nil || res.IsError || len(res.Content) != 1 || json.Unmarshal([]byte(res.Content[0].Text), &caps) != nil || caps.Locked == nil {
		return "device_unavailable"
	}
	if *caps.Locked {
		return "locked"
	}
	if !caps.Permissions.Accessibility {
		return "accessibility"
	}
	if !caps.Permissions.ScreenRecording {
		return "screen_recording"
	}
	return ""
}
func (c *client) close() bool {
	if c == nil {
		return true
	}
	_ = c.in.Close()
	done := make(chan struct{})
	go func() { _ = c.cmd.Wait(); close(done) }()
	pid := -c.cmd.Process.Pid
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		_ = syscall.Kill(pid, syscall.SIGKILL)
		<-done
	}
	if syscall.Kill(pid, 0) != syscall.ESRCH {
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
	for i := 0; i < 50; i++ {
		if syscall.Kill(pid, 0) == syscall.ESRCH {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}
