//go:build darwin || linux

package local

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/computer"
	"github.com/go-aie/teamx/internal/computer/browser"
	"github.com/go-aie/teamx/internal/computer/browser/registration"
	"github.com/go-aie/teamx/internal/persistence"
)

func TestComputerBrowserReceipts(t *testing.T) {
	if root := os.Getenv("TEAMX_TEST_BROWSER_BUSY_ROOT"); root != "" {
		d := &Device{root: root}
		if s := d.Status(nil); s.Reason != "busy" {
			t.Fatal("desktop lock escaped across processes", s)
		}
		return
	}
	for _, mode := range []string{"update", "reload", "old-worker", "invalid", "timeout", "deny", "stop", "disconnect", "unknown", "readonly", "locked", "navigate", "escalate"} {
		t.Run(mode, func(t *testing.T) {
			dir, err := os.MkdirTemp("/tmp", "worktab-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(dir)
			inst := browser.Installation{Dir: dir, Hosts: filepath.Join(dir, "profile"), Binary: "/usr/bin/true"}
			if err = inst.Install(); err != nil || !inst.Installed() {
				t.Fatal(err)
			}
			d := &Device{root: t.TempDir(), contract: browser.Contract(), worktab: &inst, writer: persistence.NewWriter(persistence.DefaultOperations()), monitor: func(*Turn) bool { return mode != "locked" }}
			turn := begin(t, d, "space")
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			q := computer.Call{Scope: turn.scope, ID: "open", Tool: "browser_open", Arguments: json.RawMessage(`{"url":"https://example.org/search"}`), ContractDigest: d.contract.Digest}
			if mode == "locked" {
				if _, err = turn.Call(ctx, q); !computer.Is(err, computer.Unavailable) {
					t.Fatal(err)
				}
				return
			}
			var prompts []bool
			ctx = browser.WithPrompt(ctx, func(pending bool) { prompts = append(prompts, pending) })
			if mode == "update" || mode == "reload" {
				check := func() error {
					_, err := turn.Call(ctx, q)
					if !computer.Is(err, computer.ContractMismatch) || !strings.Contains(err.Error(), "chrome://extensions") || len(prompts) != 0 {
						t.Fatal(err, prompts)
					}
					if _, err := os.Lstat(filepath.Join(dir, "service.sock")); !os.IsNotExist(err) {
						t.Fatal("unexpected listener", err)
					}
					return nil
				}
				if mode == "update" {
					if err := os.WriteFile(filepath.Join(dir, "extension", "manifest.json"), []byte(`{"version":"0.6.3"}`), 0600); err != nil {
						t.Fatal(err)
					}
					if inst.BrowserIssue() != "browser_update" {
						t.Fatal(inst.BrowserIssue())
					}
					_ = check()
				} else if err := registration.Hold(dir, registration.Presence, check); err != nil {
					t.Fatal(err)
				}
				return
			}
			if mode == "invalid" {
				q.Arguments = json.RawMessage(`{"url":"invalid"}`)
				if _, err = turn.Call(ctx, q); err == nil || err == browser.ErrAuthorizationClosed || len(prompts) > 0 {
					t.Fatal(err, prompts)
				}
				return
			}
			if mode == "timeout" {
				short, end := context.WithTimeout(ctx, 300*time.Millisecond)
				defer end()
				_, err = turn.Call(short, q)
				if err != browser.ErrAuthorizationClosed || !strings.Contains(err.Error(), "No page opened") || len(prompts) != 2 || !prompts[0] || prompts[1] {
					t.Fatalf("timeout: %v, prompts %v", err, prompts)
				}
				if _, err := os.Lstat(filepath.Join(dir, "service.sock")); !os.IsNotExist(err) {
					t.Fatalf("listener survived timeout: %v", err)
				}
				return
			}
			results := make(chan error, 1)
			go func() { _, err := turn.Call(ctx, q); results <- err }()
			var conn net.Conn
			for ctx.Err() == nil {
				conn, err = net.Dial("unix", filepath.Join(dir, "service.sock"))
				if err == nil {
					break
				}
				time.Sleep(time.Millisecond * 10)
			}
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
			in, out := json.NewDecoder(conn), json.NewEncoder(conn)
			var req map[string]any
			if in.Decode(&req) != nil || req["site"] != "https://example.org" || !strings.Contains(req["request"].(string), "space") {
				t.Fatal(req)
			}
			if mode == "deny" {
				conn.Close()
				if err = <-results; err != browser.ErrAuthorizationClosed || len(prompts) != 2 || !prompts[0] || prompts[1] {
					t.Fatal(err)
				}
				return
			}
			if mode == "old-worker" {
				if err = out.Encode(map[string]any{"event": "ready", "grant": strings.Repeat("a", 36), "site": req["site"]}); err != nil {
					t.Fatal(err)
				}
				if err = <-results; !computer.Is(err, computer.ContractMismatch) || !strings.Contains(err.Error(), "reload TeamX") {
					t.Fatal(err)
				}
				if in.Decode(&req) == nil {
					t.Fatal("command sent to outdated worker", req)
				}
				return
			}
			if err = out.Encode(map[string]any{"event": "ready", "worktab": "2", "grant": strings.Repeat("a", 36), "site": req["site"], "write": mode != "readonly" && mode != "escalate"}); err != nil {
				t.Fatal(err)
			}
			if in.Decode(&req) != nil || req["op"] != "open" {
				t.Fatal(req)
			}
			if err = out.Encode(map[string]any{"seq": 1, "ok": true}); err != nil {
				t.Fatal(err)
			}
			if err = <-results; err != nil {
				t.Fatal(err)
			}
			if len(prompts) != 2 || !prompts[0] || prompts[1] {
				t.Fatalf("prompts %v", prompts)
			}
			if _, err = turn.Call(ctx, q); !computer.Is(err, computer.Stale) {
				t.Fatal(err)
			}
			other := q
			other.ID = "other-space"
			if _, err = begin(t, d, "other").Call(ctx, other); !computer.Is(err, computer.Busy) {
				t.Fatal(err)
			}
			if s := d.Status(nil); s.Reason != "busy" {
				t.Fatal(s)
			}
			q.Tool, q.ID, q.Arguments = "browser_input", "write", json.RawMessage(`{"ref":"a","text":"private"}`)
			switch mode {
			case "navigate", "escalate":
				if mode == "navigate" {
					for i, tool := range []string{"browser_read", "browser_open"} {
						q.ID, q.Tool, q.Arguments = tool, tool, json.RawMessage(`{}`)
						if tool == "browser_open" {
							q.Arguments = json.RawMessage(`{"url":"https://example.org/results?q=Go"}`)
						}
						go func() {
							raw, err := turn.Call(ctx, q)
							if tool == "browser_read" && !strings.Contains(string(raw), "No supported controls") {
								t.Errorf("missing guidance: %s", raw)
							}
							results <- err
						}()
						if in.Decode(&req) != nil || req["op"] != strings.TrimPrefix(tool, "browser_") {
							t.Fatal(req)
						}
						if err = out.Encode(map[string]any{"seq": i + 2, "ok": true, "controls": []any{}}); err != nil {
							t.Fatal(err)
						}
						if err = <-results; err != nil {
							t.Fatal(err)
						}
					}
				}
				q.Tool, q.ID = "browser_open", "refuse"
				q.Arguments = json.RawMessage(`{"url":"https://example.org:8443/"}`)
				if mode == "escalate" {
					q.Arguments = json.RawMessage(`{"url":"https://example.org/results","access":"write"}`)
				}
				if _, err = turn.Call(ctx, q); !computer.Is(err, computer.Disabled) || len(prompts) != 2 {
					t.Fatal(err, prompts)
				}
			case "readonly":
				if _, err = turn.Call(ctx, q); !computer.Is(err, computer.Disabled) {
					t.Fatal(err)
				}
			case "stop":
				exe, err := os.Executable()
				if err != nil {
					t.Fatal(err)
				}
				cmd := exec.CommandContext(ctx, exe, "-test.run=^TestComputerBrowserReceipts$")
				cmd.Env = append(os.Environ(), "TEAMX_TEST_BROWSER_BUSY_ROOT="+d.root)
				if data, err := cmd.CombinedOutput(); err != nil {
					t.Fatal(err, string(data))
				}
				if err = EmergencyStop(d.root); err != nil {
					t.Fatal(err)
				}
			case "disconnect":
				conn.Close()
			case "unknown":
				go func() { _, err := turn.Call(ctx, q); results <- err }()
				if in.Decode(&req) != nil || req["op"] != "input" {
					t.Fatal(req)
				}
				conn.Close()
				if err = <-results; !computer.Is(err, computer.Unknown) {
					t.Fatal(err)
				}
			}
			if mode == "readonly" {
				turn.cancel()
			}
			select {
			case <-turn.done:
			case <-ctx.Done():
				t.Fatal("lease not released")
			}
			if _, err = turn.Call(ctx, q); !computer.Is(err, computer.Stale) {
				t.Fatal(err)
			}
			if mode == "unknown" {
				if !d.Status(nil).Unknown || d.Recover(func() bool { return true }) != nil {
					t.Fatal("review barrier")
				}
				if _, err = begin(t, d, "space").Call(ctx, q); !computer.Is(err, computer.Unknown) {
					t.Fatal("replay", err)
				}
			}
		})
	}
}
