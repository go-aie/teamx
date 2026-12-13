//go:build darwin || linux

package local

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/computer"
	"github.com/go-aie/teamx/internal/computer/browser"
	"github.com/go-aie/teamx/internal/persistence"
)

func TestComputerCombinedLeaseAndFailure(t *testing.T) {
	for _, mode := range []string{"web-first", "desktop-first", "deny", "unknown", "stop", "desktop-deny"} {
		t.Run(mode, func(t *testing.T) {
			dir, err := os.MkdirTemp("/tmp", "combined-")
			if err != nil {
				t.Fatal(err)
			}
			defer os.RemoveAll(dir)
			inst := browser.Installation{Dir: dir, Hosts: filepath.Join(dir, "profile"), Binary: "/usr/bin/true"}
			if err := inst.Install(); err != nil {
				t.Fatal(err)
			}
			root := t.TempDir()
			var confirms atomic.Int32
			desktop := device(t, root, func(context.Context, computer.Binding, computer.Scope, string) bool {
				confirms.Add(1)
				return mode != "desktop-deny"
			})
			web := &Device{root: root, contract: browser.Contract(), worktab: &inst, writer: persistence.NewWriter(persistence.DefaultOperations())}
			combined, err := Combine(desktop, web)
			if err != nil {
				t.Fatal(err)
			}
			turn := begin(t, combined, "space")
			desktopCall := func(id string) error { q := call(turn, "ok"); q.ID = id; _, e := turn.Call(t.Context(), q); return e }
			if mode == "desktop-first" || mode == "stop" {
				if err := desktopCall("first"); err != nil {
					t.Fatal(err)
				}
			}
			result := make(chan error, 1)
			q := computer.Call{Scope: turn.scope, ID: "open", Tool: "browser_open", Arguments: json.RawMessage(`{"url":"https://example.org/search"}`), ContractDigest: combined.contract.Digest}
			go func() { _, e := turn.Call(t.Context(), q); result <- e }()
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			var conn net.Conn
			for ctx.Err() == nil {
				conn, err = net.Dial("unix", filepath.Join(dir, "service.sock"))
				if err == nil {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if err != nil {
				t.Fatal(err)
			}
			defer conn.Close()
			_ = conn.SetDeadline(time.Now().Add(10 * time.Second))
			in, out := json.NewDecoder(conn), json.NewEncoder(conn)
			var req map[string]any
			if err = in.Decode(&req); err != nil {
				t.Fatal(err)
			}
			if mode == "deny" {
				conn.Close()
			} else {
				if err = out.Encode(map[string]any{"event": "ready", "worktab": "2", "grant": strings.Repeat("a", 36), "site": req["site"], "write": true}); err != nil {
					t.Fatal(err)
				}
				if err = in.Decode(&req); err != nil {
					t.Fatal(err)
				}
				if mode == "unknown" {
					conn.Close()
				} else if err = out.Encode(map[string]any{"seq": 1, "ok": true}); err != nil {
					t.Fatal(err)
				}
			}
			err = <-result
			if mode == "deny" || mode == "unknown" {
				if err == nil {
					t.Fatal("browser failure accepted")
				}
				if e := turn.Stop(ctx); e != nil {
					t.Fatal(e)
				}
				if err = desktopCall("fallback"); !computer.Is(err, computer.Stale) {
					t.Fatal("desktop fallback", err)
				}
				if confirms.Load() != 0 {
					t.Fatal("desktop confirmation on web failure")
				}
				if mode == "unknown" {
					if !combined.Status(nil).Unknown {
						t.Fatal("unknown result lost shared recovery barrier")
					}
					if err = combined.Recover(func() bool { return true }); err != nil {
						t.Fatal(err)
					}
					fresh := begin(t, combined, "space")
					if _, err = fresh.Call(ctx, q); !computer.Is(err, computer.Unknown) {
						t.Fatal("browser replay after shared recovery", err)
					}
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			expected := int32(0)
			if mode == "desktop-first" || mode == "stop" {
				expected = 1
			}
			if confirms.Load() != expected {
				t.Fatal("web triggered desktop consent")
			}
			other := begin(t, desktop, "other-space")
			if _, err = other.Call(t.Context(), call(other, "ok")); !computer.Is(err, computer.Busy) {
				t.Fatal("shared lease escaped", err)
			}
			if mode == "stop" {
				if err = EmergencyStop(root); err != nil {
					t.Fatal(err)
				}
			} else {
				err = desktopCall("desktop")
				if mode == "desktop-deny" {
					if !computer.Is(err, computer.Disabled) {
						t.Fatal(err)
					}
				} else {
					if err != nil {
						t.Fatal("same-turn desktop reacquired lock", err)
					}
					if confirms.Load() != 1 {
						t.Fatal("duplicate desktop confirmation")
					}
					if err = desktopCall("desktop-again"); err != nil {
						t.Fatal(err)
					}
					if confirms.Load() != 1 {
						t.Fatal("reconfirmed desktop")
					}
				}
			}
			if err = turn.Stop(ctx); err != nil {
				t.Fatal(err)
			}
			if err = desktopCall("late"); !computer.Is(err, computer.Stale) {
				t.Fatal("late desktop", err)
			}
			q.ID = "late-web"
			if _, err = turn.Call(ctx, q); !computer.Is(err, computer.Stale) {
				t.Fatal("late browser", err)
			}
			if combined.Status(nil).Unknown {
				t.Fatal("completed task left unknown barrier")
			}
		})
	}
}

func TestComputerCombinedDesktopWithoutExtension(t *testing.T) {
	root := t.TempDir()
	desktop := device(t, root, yes)
	inst := browser.Installation{Dir: filepath.Join(t.TempDir(), "absent")}
	web := &Device{root: root, contract: browser.Contract(), worktab: &inst}
	combined, err := Combine(desktop, web)
	if err != nil {
		t.Fatal(err)
	}
	turn := begin(t, combined, "space")
	if _, err = turn.Call(t.Context(), call(turn, "ok")); err != nil {
		t.Fatal("desktop required Chrome", err)
	}
	q := computer.Call{Scope: turn.scope, ID: "no-extension", Tool: "browser_open", Arguments: json.RawMessage(`{"url":"https://example.org"}`), ContractDigest: combined.contract.Digest}
	if _, err = turn.Call(t.Context(), q); !computer.Is(err, computer.Disabled) {
		t.Fatal(err)
	}
	if err = turn.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err = turn.Call(t.Context(), call(turn, "fallback")); !computer.Is(err, computer.Stale) {
		t.Fatal("failed browser resumed CUA", err)
	}
}
