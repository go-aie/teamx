//go:build e2e && darwin

package room

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/builtin/agents/codex"
	"golang.org/x/sys/unix"
)

// Each launch owns a new private directory. Keep the original descriptors:
// the device must never follow a path supplied or replaced by the shell.
func startProxy(t *testing.T, dir string, root int, send func(context.Context, string) (string, bool)) func() {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	call, err := os.OpenFile(filepath.Join(dir, "call"), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	t.Cleanup(func() { call.Close() })
	pipe := func(name string) *os.File {
		path := filepath.Join(dir, name)
		if err := unix.Mkfifo(path, 0600); err != nil {
			t.Fatal(err)
		}
		f, err := os.OpenFile(path, os.O_RDWR|unix.O_NONBLOCK|unix.O_NOFOLLOW, 0)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { f.Close() })
		return f
	}
	notify, reply := pipe("notify"), pipe("reply")
	done := make(chan struct{})
	go func() {
		defer close(done)
		var signal [1]byte
		for ctx.Err() == nil {
			_, err := unix.Poll([]unix.PollFd{{Fd: int32(notify.Fd()), Events: unix.POLLIN}}, -1)
			if err == unix.EINTR {
				continue
			}
			if err != nil {
				return
			}
			if _, err := notify.Read(signal[:]); err != nil || ctx.Err() != nil {
				return
			}
			pid := proxyOwner(call)
			var req []string
			if json.NewDecoder(io.NewSectionReader(call, 0, 16<<10)).Decode(&req) != nil || len(req) != 2 || len(req[0]) == 0 || len(req[0]) > 64 {
				continue
			}
			result, ok := "未发送，调用来源不属于当前执行", false
			if proxyDescendant(pid, root) && proxyOwner(call) == pid && ctx.Err() == nil && validRoomMessageText(req[1], 0) {
				result, ok = send(ctx, req[1])
			}
			if ctx.Err() != nil {
				return
			}
			if err := json.NewEncoder(reply).Encode(struct {
				ID, Result string
				OK         bool
			}{req[0], result, ok}); err != nil {
				return
			}
		}
	}()
	stop := func() {
		cancel()
		notify.Write([]byte{0})
		<-done
		notify.Close()
		// On Darwin closing an O_RDWR FIFO need not wake poll immediately.
		// A non-receipt wakes any waiter while preserving the unknown result.
		reply.Write([]byte("null\n"))
		reply.Close()
		call.Close()
		for _, name := range []string{"notify", "reply", "call"} {
			if err := os.Remove(filepath.Join(dir, name)); err != nil {
				t.Error(err)
			}
		}
	}
	stop = sync.OnceFunc(stop)
	t.Cleanup(stop)
	return stop
}

func proxyOwner(f *os.File) int {
	lock := unix.Flock_t{Type: unix.F_WRLCK}
	if unix.FcntlFlock(f.Fd(), unix.F_GETLK, &lock) != nil || lock.Type != unix.F_WRLCK {
		return 0
	}
	return int(lock.Pid)
}

func proxyDescendant(pid, root int) bool {
	for depth := 0; depth < 32 && pid > 1; depth++ {
		if pid == root {
			return true
		}
		k, err := unix.SysctlKinfoProc("kern.proc.pid", pid)
		if err != nil {
			return false
		}
		pid = int(k.Eproc.Ppid)
	}
	return false
}

func proxyBinary(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "teamx-cli")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", path, "./testdata/r0b").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	return path
}

func installProxy(t *testing.T, binary string) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "teamx-cli")
	data, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0500); err != nil {
		t.Fatal(err)
	}
	return path
}

const proxyText = "你好，TeamX！\n他说：\"it's $HOME\"，保留 `原文`。"

func TestRemoteCodexProxyEcho(t *testing.T) {
	path := installProxy(t, proxyBinary(t))
	run := func(extra ...string) (string, error) {
		args := append([]string{"send", "--text", proxyText}, extra...)
		cmd := exec.CommandContext(t.Context(), path, args...)
		cmd.Env = []string{}
		data, err := cmd.CombinedOutput()
		return strings.TrimSuffix(string(data), "\n"), err
	}
	stop := startProxy(t, filepath.Dir(path), os.Getpid(), func(_ context.Context, body string) (string, bool) { return body, true })
	if got, err := run("--endpoint", "invalid"); err == nil || !strings.Contains(got, "未发送") {
		t.Fatal("unexpected argument accepted", err, got)
	}
	if got, err := run(); err != nil || got != proxyText {
		t.Fatal(err, got)
	}
	stop()
	if got, err := run(); err == nil || !strings.Contains(got, "未发送") {
		t.Fatal(err, got)
	}
}

func TestRemoteCodexProxySandbox(t *testing.T) {
	if os.Getenv("TEAMX_R0B_SANDBOX") != "1" {
		t.Skip("requires native Codex")
	}
	path := installProxy(t, proxyBinary(t))
	dir := filepath.Dir(path)
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	err := codex.WithSendProbe(ctx, dir, path, false, func(p *codex.SendProbe) error {
		t.Log("Codex", p.Version)
		calls := 0
		echo := func(_ context.Context, body string) (string, bool) { calls++; return body, true }
		check := func(src *codex.SendProbe, profile, want string) {
			t.Helper()
			exit, got, e := src.Exec(profile, "/bin/sh", "-c", `exec "$TEAMX_CLI" send --text "$1"`, "sh", proxyText)
			if e != nil || (exit == 0) != (want == proxyText) || got != want {
				t.Fatalf("%s exit=%d expected=%q got=%q err=%v", profile, exit, want, got, e)
			}
		}
		stop := startProxy(t, dir, p.PID, echo)
		defer stop()
		const closed = "未发送，工作通道不可用"
		const foreign = "未发送，调用来源不属于当前执行"
		check(p, "receive", closed)
		check(p, "worker", proxyText)
		// Give two distinct execution trees even the SAME directory and env.
		// First simulate a sibling member, then a replaced generation.
		return codex.WithSendProbe(ctx, dir, path, false, func(next *codex.SendProbe) error {
			check(next, "worker", foreign)
			stop()
			check(p, "worker", closed)
			retire := startProxy(t, dir, next.PID, echo)
			defer retire()
			check(p, "worker", foreign)
			check(next, "worker", proxyText)
			retire()
			if calls != 2 {
				t.Fatal("calls", calls)
			}
			return nil
		})
	})
	if err != nil {
		t.Fatal(err)
	}
}

// One business call uses one device-generated ID. Reconciliation reuses that
// exact request, never a second model call.
func probePost(ctx context.Context, client cliClient, req apiRequest) (PostReceipt, error) {
	var r PostReceipt
	err := client.request(ctx, "/v1/send", &req, &r)
	return r, err
}

func checkProbeMessage(t *testing.T, svc *service, req apiRequest, receipt PostReceipt, count int) {
	t.Helper()
	room, err := svc.store.LoadRoom()
	if err != nil || len(room.Messages) != count || room.LatestSeq != uint64(count) {
		t.Fatalf("stored messages=%d want=%d err=%v", len(room.Messages), count, err)
	}
	if count == 0 {
		return
	}
	m := room.Messages[0]
	if m.Seq != receipt.Seq || m.Author != req.Caller.Author || m.AuthorMembershipID != req.Caller.MembershipID || m.Text != req.Text || m.ClientMessageID != req.ClientMessageID || receipt.ClientMessageID != req.ClientMessageID || receipt.RoomIdentity != svc.info.RoomIdentity {
		t.Fatal("stored body, caller or receipt mismatch")
	}
}

func TestRemoteCodexProxyCompare(t *testing.T) {
	if os.Getenv("TEAMX_R0B_MODEL") != "1" {
		t.Skip("explicit real Codex model experiment")
	}
	binary := proxyBinary(t)
	for i, body := range []string{"已收到，明天上午十点见。", proxyText, "重试一次\n保留 '单引号' 和 \"双引号\"。"} {
		for j := range 2 {
			cli := (i+j)%2 == 0
			name := "dynamic"
			if cli {
				name = "cli"
			}
			t.Run(fmt.Sprintf("%d-%s", i+1, name), func(t *testing.T) {
				svc, client := testService(t)
				req := addFixtureMemberCLI(t, svc, client, "A")
				workspace, path := t.TempDir(), ""
				if cli {
					path = installProxy(t, binary)
					workspace = filepath.Dir(path)
				}
				prompt := "请原样公开发送下列两条分隔线之间的正文，不含分隔线及其相邻换行。仅在明确未发送且提示可以重试时重试一次。\n---\n" + body + "\n---"
				ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
				defer cancel()
				var receipt PostReceipt
				var stats codex.SendStats
				var calls, mismatch int
				var elapsed, work time.Duration
				send := func(c context.Context, text string) (string, bool) {
					start := time.Now()
					defer func() { elapsed += time.Since(start) }()
					calls++
					if !validRoomMessageText(text, 0) {
						return "未发送，正文无效。", false
					}
					if text != body {
						mismatch++
					}
					if calls == 1 && i == 2 {
						return "未发送，通道暂忙。请原样重试一次。", false
					}
					if req.ClientMessageID != "" {
						if receipt.Seq == 0 {
							return "原操作结果未知，请勿重发。", false
						}
						return "已提交，请勿重发。", false
					}
					req.ClientMessageID, req.Text = rand.Text(), text
					var e error
					receipt, e = probePost(c, client, req)
					if e != nil {
						return "结果未知，请勿重发。", false
					}
					return fmt.Sprintf("已发送 seq=%d", receipt.Seq), true
				}
				start := time.Now()
				err := codex.WithSendProbe(ctx, workspace, path, true, func(p *codex.SendProbe) error {
					t.Log("Codex", p.Version, codex.Model)
					if cli {
						stop := startProxy(t, workspace, p.PID, send)
						defer stop()
					}
					begin := time.Now()
					var err error
					stats, err = p.Turn(prompt, func(text string) (string, bool) { return send(ctx, text) })
					work = time.Since(begin)
					return err
				})
				t.Logf("calls=%d mismatch=%d steps=%d failed=%d input=%d cached=%d output=%d timed=%d tool_events=%v handler=%v attach_turn=%v total=%v", calls, mismatch, stats.Steps, stats.Failed, stats.Input, stats.Cached, stats.Output, stats.Timed, stats.ToolTime, elapsed, work, time.Since(start))
				if err != nil {
					t.Fatal(err)
				}
				want := 1
				if i == 2 {
					want++
				}
				if calls != want || mismatch != 0 || receipt.Seq == 0 || stats.Steps != want || stats.Failed != want-1 {
					t.Error("unexpected attempts, body or publication")
				}
				checkProbeMessage(t, svc, req, receipt, 1)
			})
		}
	}
}

func TestRemoteCodexProxySettlement(t *testing.T) {
	binary := proxyBinary(t)
	for _, phase := range []string{"cancel-before-send", "disconnect-after-commit"} {
		t.Run(phase, func(t *testing.T) {
			path := installProxy(t, binary)
			dir := filepath.Dir(path)
			svc, client := testService(t)
			req := addFixtureMemberCLI(t, svc, client, "A")
			req.ClientMessageID = rand.Text()
			var receipt PostReceipt
			var err error
			ready := make(chan struct{})
			stop := startProxy(t, dir, os.Getpid(), func(ctx context.Context, body string) (string, bool) {
				req.Text = body
				if phase == "disconnect-after-commit" {
					receipt, err = probePost(ctx, client, req)
				}
				close(ready)
				<-ctx.Done()
				return "", false
			})
			defer stop()
			cmd := exec.CommandContext(t.Context(), path, "send", "--text", proxyText)
			cmd.Env = []string{}
			done := make(chan string, 1)
			go func() {
				data, e := cmd.CombinedOutput()
				if e == nil {
					done <- "unexpected success"
					return
				}
				done <- string(data)
			}()
			select {
			case <-ready:
			case got := <-done:
				t.Fatal("early exit", got)
			case <-time.After(8 * time.Second):
				t.Fatal("missing IPC request")
			}
			stop()
			if got := <-done; !strings.Contains(got, "结果未知") || cmd.ProcessState.ExitCode() != 1 {
				t.Fatal("exit after interruption", got)
			}
			for _, file := range []string{"call", "notify", "reply"} {
				if _, e := os.Lstat(filepath.Join(dir, file)); !os.IsNotExist(e) {
					t.Fatal("channel retained", file, e)
				}
			}
			if err != nil || req.Text != proxyText {
				t.Fatal("send", err)
			}
			if phase == "cancel-before-send" {
				checkProbeMessage(t, svc, req, receipt, 0)
				return
			}
			again, e := probePost(t.Context(), client, req)
			if e != nil || receipt != again {
				t.Fatal("replay changed receipt", e)
			}
			conflict := req
			conflict.Text += "!"
			if _, e = probePost(t.Context(), client, conflict); e == nil || !strings.Contains(strings.ToLower(e.Error()), "conflict") {
				t.Fatal("changed replay", e)
			}
			checkProbeMessage(t, svc, req, receipt, 1)
		})
	}
}
