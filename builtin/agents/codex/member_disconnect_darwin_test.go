//go:build e2e && darwin

package codex

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
)

// Forward opaque TCP streams to the same local HTTPS proxy. Cutting this
// relay affects only the temporary App Servers, never the system settings.
func candidateRelay(t *testing.T, ctx context.Context) func() (*atomic.Int64, bool) {
	t.Helper()
	var addr string
	for _, v := range systemProxy(ctx, false) {
		if raw, ok := strings.CutPrefix(v, "https_proxy="); ok {
			u, e := url.Parse(raw)
			if e == nil && net.ParseIP(u.Hostname()).IsLoopback() {
				addr = u.Host
			}
		}
	}
	if addr == "" {
		t.Fatal("requires a manual loopback HTTPS proxy")
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	proxy := "http://" + l.Addr().String()
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
		t.Setenv(key, proxy)
	}
	t.Setenv("NO_PROXY", "localhost,127.0.0.1")
	t.Setenv("no_proxy", "localhost,127.0.0.1")
	relay, stop := context.WithCancel(ctx)
	var mu sync.Mutex
	var streams sync.WaitGroup
	var blocked atomic.Int64
	var connected atomic.Bool
	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			in, e := l.Accept()
			if e != nil {
				return
			}
			mu.Lock()
			if relay.Err() != nil {
				mu.Unlock()
				blocked.Add(1)
				in.Close()
				continue
			}
			streams.Go(func() {
				defer in.Close()
				out, e := new(net.Dialer).DialContext(relay, "tcp", addr)
				if e != nil {
					return
				}
				defer out.Close()
				connected.Store(true)
				unblock := context.AfterFunc(relay, func() { in.Close(); out.Close() })
				defer unblock()
				streams.Go(func() { io.Copy(out, in); out.Close() })
				io.Copy(in, out)
			})
			mu.Unlock()
		}
	}()
	cut := func() {
		mu.Lock()
		stop()
		mu.Unlock()
		streams.Wait()
	}
	t.Cleanup(func() { l.Close(); <-done; cut() })
	return func() (*atomic.Int64, bool) {
		cut()
		return &blocked, connected.Load()
	}
}

// A successful account/read must not be interpreted as online validation.
// Count connection attempts only, including any background discovery.
func TestMemberCandidateOffline(t *testing.T) {
	w, ctx := candidateWorker(t)
	cut := candidateRelay(t, ctx)
	check := func(s *server) error {
		var r struct{ Account struct{ Type string } }
		start := time.Now()
		err := s.call("account/read", object{"refreshToken": false}, &r)
		t.Logf("read_us=%d logged_in=%t err=%v", time.Since(start).Microseconds(), r.Account.Type == "chatgpt", err)
		if err != nil {
			return err
		}
		if r.Account.Type != "chatgpt" {
			return ErrLogin
		}
		return nil
	}
	var blocked *atomic.Int64
	err := w.withServer(ctx, func(s *server) error {
		if err := check(s); err != nil {
			return err
		}
		var connected bool
		blocked, connected = cut()
		if !connected {
			return errors.New("no proxied connections")
		}
		err := check(s)
		t.Logf("reuse_blocked=%d", blocked.Load())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	before := blocked.Load()
	if err := w.withServer(ctx, check); err != nil {
		t.Fatal(err)
	}
	attempts := blocked.Load() - before
	t.Logf("fresh_blocked=%d", attempts)
	if attempts == 0 {
		t.Fatal("fresh server did not exercise the blocked proxy")
	}
}

// Exercise RunPage through its own checkpoint and process lifecycle. Only
// the host callbacks are local. Never edit the host's actual credentials.
func TestMemberConfirmedRecovery(t *testing.T) {
	w, ctx := probeWorker(t, "TEAMX_R0C3_PROBE", "Acknowledge the code privately with OK. Only after host confirmation, use send once with the exact code and no other text. Do not use any other tools.")
	expired := filepath.Join(t.TempDir(), "expired.json")
	if err := os.WriteFile(expired, []byte(`{"auth_mode":"chatgpt","tokens":{"account_id":"fixture","access_token":"header.eyJleHAiOjF9.signature"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	code, call := rand.Text()[:7], rand.Text()
	body := "The code is " + code + "."
	reads, confirms, sends := 0, 0, 0
	w.send = func(_ context.Context, id, text string) (string, error) {
		sends++
		if text != code || id == "" {
			t.Error("unexpected send")
			return "", errProof
		}
		return "Published.", nil
	}
	f := w.factory
	l := agent.Launch{Workspace: w.v.Workspace, StateDir: w.dir, ExecutionBinding: w.v.Binding, Instructions: w.v.Instructions}
	page := &agent.RoomPage{Call: call, Read: func(context.Context) (agent.PageContent, error) {
		reads++
		return agent.PageContent{Body: body}, nil
	}, Confirm: func(_ context.Context, id, text string) error {
		if id != call || text != body {
			return errProof
		}
		confirms++
		w.auth = expired
		return nil
	}}
	prompt := []agent.ContentBlock{{Type: "text", Text: "Publish the code from the confirmed input."}}
	closeAndCheck := func(t *testing.T) state {
		t.Helper()
		if err := w.Close(ctx); err != nil {
			t.Fatal(err)
		}
		v, err := settledState(l.StateDir)
		if err != nil || v.Thread == "" || v.Turn == "" || v.Binding != l.ExecutionBinding || v.Call != call || v.BodySHA256 != hashText(body) || reads != 1 || confirms != 1 {
			t.Fatal("lost proof or unsettled operation", err)
		}
		return v
	}
	if _, err := w.RunPage(ctx, prompt, page); !errors.Is(err, ErrLogin) {
		t.Fatal("expected expired login", err)
	}
	first := closeAndCheck(t)
	if !first.PendingWork || first.Ready || sends != 0 {
		t.Fatal("unexpected work after expiration")
	}
	reopen := func(t *testing.T) {
		t.Helper()
		c, err := f.Open(ctx, l, true)
		if err != nil {
			t.Fatal(err)
		}
		w = c.(*worker)
		current := w
		t.Cleanup(func() {
			if err := current.Close(context.Background()); err != nil {
				t.Error(err)
			}
		})
	}
	if !t.Run("offline", func(t *testing.T) {
		reopen(t)
		cut := candidateRelay(t, ctx)
		// The relay must be cut before the new work process starts.
		blocked, connected := cut()
		if connected {
			t.Fatal("proxy was connected before offline work")
		}
		// Bound only the interrupted operation. The parent still has to
		// validate settlement and explicitly continue on the original thread.
		offline, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		var stats SendStats
		var attached bool
		var prior int64
		w.measure = func(phase string, d time.Duration) {
			MeasurePhase(phase, d)
			if phase == "thread" {
				attached = true
				prior = blocked.Load()
			}
		}
		w.observeTurn = func(m packet, id, turn string) {
			stats.observe(m, id, turn)
			if m.Method == "error" && blocked.Load() > prior {
				cancel()
			}
		}
		_, err := w.RunPrompt(offline, prompt)
		v := closeAndCheck(t)
		t.Logf("offline pending=%t ready=%t blocked=%d after_resume=%d err=%v", v.PendingWork, v.Ready, blocked.Load(), blocked.Load()-prior, err)
		stats.Report()
		interrupted := errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, errModelConnection)
		if !interrupted || ctx.Err() != nil || !attached || blocked.Load() <= prior || sends != 0 || stats.Invalid || stats.Steps != 0 || stats.Updates != 0 || v.Thread != first.Thread || v.Turn != first.Turn || !v.Ready || v.PendingWork {
			t.Fatal("unverified failure boundary")
		}
	}) {
		return
	}
	reopen(t)
	// The only publication endpoint recorded zero calls. Issue a fresh
	// continuation after checking the original durable input, never a new page.
	if err := w.withServer(ctx, func(s *server) error {
		th, err := candidateHistory(s, first.Thread)
		if err != nil {
			return err
		}
		for i, turn := range th.Turns {
			if turn.ID == first.Turn {
				th.Turns = th.Turns[:i+1]
				return th.verify(first.Thread, first.Turn, call, body)
			}
		}
		return errProof
	}); err != nil {
		t.Fatal(err)
	}
	result, err := w.RunPrompt(ctx, []agent.ContentBlock{{Type: "text", Text: "The interrupted attempt did not publish. Continue and publish the confirmed code once."}})
	if err != nil || result.StopReason != "end_turn" {
		t.Fatal("resume failed", err)
	}
	v := closeAndCheck(t)
	if v.Thread != first.Thread || v.Turn != first.Turn || !v.Ready || v.PendingWork || sends != 1 {
		t.Fatal("lost or duplicate work")
	}
	t.Logf("reads=%d confirms=%d sends=%d", reads, confirms, sends)
}

// Cut only the trial's relay after proof, leaving the original server alive.
func TestMemberTrialOffline(t *testing.T) {
	w, ctx := probeWorker(t, "TEAMX_R0C4_PROBE", "Publish exactly OK using send.")
	cut := candidateRelay(t, ctx)
	trial, cancel := context.WithCancel(ctx)
	defer cancel()
	var blocked *atomic.Int64
	var prior int64
	var attached, connected bool
	var stats SendStats
	sends := 0
	w.send = func(context.Context, string, string) (string, error) {
		sends++
		return "", errProof
	}
	w.measure = func(name string, d time.Duration) {
		MeasurePhase(name, d)
		if blocked != nil && name == "thread" {
			attached, prior = true, blocked.Load()
		}
	}
	w.observeTurn = func(m packet, id, turn string) {
		stats.observe(m, id, turn)
		if m.Method == "error" && attached && blocked.Load() > prior {
			cancel()
		}
	}
	page := &agent.RoomPage{Call: rand.Text(), Read: func(context.Context) (agent.PageContent, error) {
		return agent.PageContent{Body: "Reply OK."}, nil
	}}
	page.Confirm = func(_ context.Context, id, body string) error {
		if id != page.Call || body != "Reply OK." {
			return errProof
		}
		blocked, connected = cut()
		return nil
	}
	w.inject, w.reuse = true, true
	_, err := w.RunPage(trial, []agent.ContentBlock{{Type: "text", Text: "Publish once."}}, page)
	if !connected || !attached || ctx.Err() != nil || (!errors.Is(err, context.Canceled) && !errors.Is(err, errModelConnection)) {
		t.Fatal("unverified offline attempt", err)
	}
	if err := w.Close(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := AuditMemberPage(w.dir, w.v.Binding, page.Call, "Reply OK.", true); err != nil {
		t.Fatal("lost original proof after failed work", err)
	}
	v, err := settledState(w.dir)
	stats.Report()
	t.Logf("blocked after resume=%d sends=%d", blocked.Load()-prior, sends)
	if err != nil || blocked.Load() <= prior || sends != 0 || stats.Invalid || stats.Steps != 0 || stats.Updates != 0 || v.Call != page.Call || v.BodySHA256 != hashText("Reply OK.") || v.Turn != "" || !v.Ready || v.PendingWork {
		t.Fatal("unexpected side effects or missing proof", err)
	}
}
