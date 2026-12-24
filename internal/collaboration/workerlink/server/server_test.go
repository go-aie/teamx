package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/go-aie/teamx/internal/collaboration/workerlink"
)

func paired(t *testing.T) (*Proxy, workerlink.Connector) {
	t.Helper()
	scope := workerlink.Scope{Account: "owner", Space: "test", Repository: "repo"}
	p, err := Open(filepath.Join(t.TempDir(), "grant.json"), scope)
	if err != nil {
		t.Fatal(err)
	}
	c := workerlink.Connector{Key: rand.Text(), Session: rand.Text(), Hello: workerlink.Hello{
		Scope: scope, Protocol: workerlink.Protocol, MaxWorkers: 1, Capability: workerlink.Inspect, OS: "darwin", Arch: "arm64", Adapter: "test/v1",
	}}
	if err = p.Allow(workerlink.Fingerprint(c.Key)); err != nil {
		t.Fatal(err)
	}
	return p, c
}

func (p *Proxy) handle(ctx context.Context, id, action string, q workerlink.Request) (workerlink.State, int) {
	return p.handleAt(ctx, "", id, action, q)
}

func TestNegotiation(t *testing.T) {
	p, c := paired(t)
	ts := httptest.NewTLSServer(p)
	defer ts.Close()
	c.Client = ts.Client()
	c.Origin = ts.URL
	for _, tc := range []struct {
		change func(*workerlink.Connector)
		want   error
	}{
		{func(c *workerlink.Connector) { c.Hello.Protocol++ }, workerlink.ErrProtocol},
		{func(c *workerlink.Connector) { c.Hello.MaxWorkers++ }, workerlink.ErrProtocol},
		{func(c *workerlink.Connector) { c.Hello.Capability = "execute" }, workerlink.ErrProtocol},
		{func(c *workerlink.Connector) { c.Key = rand.Text() }, workerlink.ErrAuthorization},
		{func(c *workerlink.Connector) { c.Hello.Scope.Space = "other" }, workerlink.ErrAuthorization},
	} {
		bad := c
		tc.change(&bad)
		if err := bad.Run(t.Context()); !errors.Is(err, tc.want) || p.Status().Online {
			t.Fatalf("got %v, status %+v", err, p.Status())
		}
	}
	p.mu.Lock()
	p.current.Expires = time.Now().Add(-time.Second)
	p.mu.Unlock()
	if err := c.Run(t.Context()); !errors.Is(err, workerlink.ErrAuthorization) {
		t.Fatal(err)
	}
}

func TestLostWakeupAndReconciliation(t *testing.T) {
	p, c := paired(t)
	var waits, probes atomic.Int32
	settled := make(chan struct{})
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == workerlink.Prefix+"wait" {
			switch waits.Add(1) {
			case 1:
				// Return an unchanged timeout despite a durable change during the wait.
				old := p.Status()
				if old.Capacity != 1 {
					t.Error(old)
				}
				if _, err := p.Inspect(); err != nil {
					t.Error(err)
				}
				json.NewEncoder(w).Encode(workerlink.State{Revision: old.Revision})
				return
			case 2:
				close(settled)
			}
		}
		p.ServeHTTP(w, r)
	}))
	defer ts.Close()
	c.Client = ts.Client()
	c.Origin = ts.URL
	c.Probe = func(context.Context, workerlink.State) workerlink.Report {
		if probes.Add(1) == 1 {
			return workerlink.Report{Agent: "test", Version: "1"}
		}
		return workerlink.Report{Agent: "test", Failure: "login"}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	select {
	case <-settled:
	case err := <-done:
		t.Fatal(err)
	}
	s := p.Status()
	if s.Report == nil || s.Report.Failure != "login" || s.Capacity != 0 || probes.Load() != 2 {
		t.Fatal(s)
	}
	if err := p.Revoke(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, workerlink.ErrAuthorization) {
		t.Fatal(err)
	}
	reopened, err := Open(p.path, c.Hello.Scope)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = reopened.Inspect(); !errors.Is(err, workerlink.ErrAuthorization) {
		t.Fatal(err)
	}
}

func TestWaitContract(t *testing.T) {
	p, c := paired(t)
	p.wait = time.Millisecond
	ts := httptest.NewTLSServer(p)
	defer ts.Close()
	c.Client = ts.Client()
	c.Origin = ts.URL
	req := workerlink.Request{Session: c.Session, Hello: &c.Hello}
	state, code := p.handle(t.Context(), workerlink.Fingerprint(c.Key), "connect", req)
	if code != 200 {
		t.Fatal(code)
	}
	if changed, err := c.Wait(t.Context(), state.Revision); changed || err != nil {
		t.Fatal(changed, err)
	}
	if changed, err := c.Wait(t.Context(), "obsolete"); !changed || err != nil {
		t.Fatal(changed, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := c.Wait(ctx, state.Revision); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	old := c.Session
	req.Session = rand.Text()
	id := workerlink.Fingerprint(c.Key)
	if _, code := p.handle(t.Context(), id, "connect", req); code != 200 {
		t.Fatal(code)
	}
	req.Session = old
	req.Report = &workerlink.Report{Agent: "test", Version: "1"}
	req.Revision = p.Status().Revision
	if _, code := p.handle(t.Context(), id, "report", req); code != 409 || p.Status().Report != nil {
		t.Fatal(code)
	}
}

type deviceTransport struct{ p *Proxy }

func (d deviceTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	defer req.Body.Close()
	w := httptest.NewRecorder()
	d.p.ServeDevice(w, req, "")
	return w.Result(), nil
}

func TestPresenceDuringProbe(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, c := paired(t)
		c.Client = &http.Client{Transport: deviceTransport{p}}
		c.Origin = "https://example.org"
		calls := 0
		c.Probe = func(ctx context.Context, _ workerlink.State) workerlink.Report {
			calls++
			if calls == 1 {
				time.Sleep(36 * time.Second)
			} else {
				<-ctx.Done()
			}
			return workerlink.Report{Agent: "test", Version: "1"}
		}
		done := make(chan error, 1)
		go func() { done <- c.Run(t.Context()) }()
		time.Sleep(25 * time.Second)
		if s := p.Status(); !s.Online || s.Report != nil || s.Capacity != 0 {
			t.Fatal(s)
		}
		time.Sleep(12 * time.Second)
		if s := p.Status(); s.Capacity != 1 || calls != 1 {
			t.Fatal(s, calls)
		}
		if _, err := p.Inspect(); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if calls != 2 {
			t.Fatal(calls)
		}
		if err := p.Revoke(); err != nil {
			t.Fatal(err)
		}
		if err := <-done; !errors.Is(err, workerlink.ErrAuthorization) || p.Status().Report != nil {
			t.Fatal(err)
		}
	})
}

// A new connection cancels the previous session's outstanding operation.
// Its settlement advances the revision after connect, while the new probe runs.
func TestRecheckAfterSettlement(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, c := paired(t)
		c.Hello.Scope.Execution = true
		p.current.Scope = c.Hello.Scope
		c.Hello.Adapter = "codex/v1"
		c.Hello.Capability = workerlink.Execute
		c.Hello.Host = "owner@mac"
		id := workerlink.Fingerprint(c.Key)
		s, code := p.handle(t.Context(), id, "connect", workerlink.Request{Session: c.Session, Hello: &c.Hello})
		if code != 200 {
			t.Fatal(code)
		}
		_, code = p.handle(t.Context(), id, "report", workerlink.Request{Session: c.Session, Revision: s.Revision, Report: &workerlink.Report{Agent: "codex", Version: "1"}})
		if code != 200 {
			t.Fatal(code)
		}
		go func() { _, _ = p.Run(t.Context(), id, workerlink.Job{ID: rand.Text(), Assignment: "a"}, nil) }()
		synctest.Wait()
		if p.Status().Capacity != 0 {
			t.Fatal("missing job")
		}
		current := p.Status().Revision
		if v, code := p.handle(t.Context(), id, "recheck", workerlink.Request{Session: c.Session, Revision: current}); code != 200 || !v.Recorded || v.Revision != current {
			t.Fatal("invalidated a busy device")
		}
		c.Session = rand.Text()
		c.Origin = "https://example.org"
		c.Client = &http.Client{Transport: deviceTransport{p}}
		var changed atomic.Bool
		c.NeedsProbe = changed.Load
		c.Probe = func(ctx context.Context, _ workerlink.State) workerlink.Report {
			if changed.Swap(false) {
				return workerlink.Report{Agent: "codex", Version: "2"}
			}
			time.Sleep(7 * time.Second)
			return workerlink.Report{Agent: "codex", Failure: "login"}
		}
		done := make(chan error, 1)
		go func() { done <- c.Run(t.Context()) }()
		time.Sleep(18 * time.Second)
		if status := p.Status(); !status.Online || status.Report == nil || status.Report.Failure != "login" || status.Capacity != 0 {
			t.Fatal(status)
		}
		changed.Store(true)
		time.Sleep(10 * time.Second)
		if status := p.Status(); status.Capacity != 1 || status.Report.Version != "2" {
			t.Fatal(status)
		}
		if err := p.Revoke(); err != nil {
			t.Fatal(err)
		}
		if err := <-done; !errors.Is(err, workerlink.ErrAuthorization) {
			t.Fatal(err)
		}
	})
}
