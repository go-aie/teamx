package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
)

func executing(t *testing.T, limit int, exec link.Executor) (*Proxy, *link.Connector) {
	t.Helper()
	p, c := paired(t)
	c.Hello.Scope.Execution = true
	c.Hello.MaxWorkers = limit
	p.current.Scope = c.Hello.Scope
	c.Hello.Adapter = "codex/v1"
	c.Hello.Capability = link.Execute
	c.Hello.Host = "owner@mac"
	c.Probe = func(context.Context) link.Report { return link.Report{Agent: "codex", Version: "0.178.0"} }
	c.Execute = exec
	origin := httptest.NewTLSServer(p)
	t.Cleanup(origin.Close)
	u, _ := url.Parse(origin.URL)
	proxy := httputil.NewSingleHostReverseProxy(u)
	proxy.Transport = origin.Client().Transport
	proxy.ModifyResponse = func(r *http.Response) error {
		if r.Request.URL.Path == link.Prefix+"operation" && r.StatusCode == 200 && r.Request.Header.Get("Drop") == "once" {
			return io.ErrUnexpectedEOF
		}
		return nil
	}
	var dropped, droppedActivity atomic.Bool
	ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == link.Prefix+"operation" {
			raw, _ := io.ReadAll(r.Body)
			r.Body.Close()
			r.Body = io.NopCloser(bytes.NewReader(raw))
			var e link.Event
			_ = json.Unmarshal(raw, &e)
			if e.Kind == "cli" && dropped.CompareAndSwap(false, true) || e.Kind == "activity" && droppedActivity.CompareAndSwap(false, true) {
				r.Header.Set("Drop", "once")
			}
		}
		proxy.ServeHTTP(w, r)
	}))
	c.Client = ts.Client()
	c.Origin = ts.URL
	ctx, stop := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx) }()
	t.Cleanup(func() { stop(); <-done; ts.Close() })
	deadline := time.Now().Add(5 * time.Second)
	for p.Status().Capacity != limit {
		if time.Now().After(deadline) {
			t.Fatal("connection unavailable")
		}
		time.Sleep(time.Millisecond)
	}
	return p, &c
}

func TestExecuteLostResponse(t *testing.T) {
	var calls atomic.Int32
	p, _ := executing(t, 1, func(ctx context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
		if _, err := send(ctx, link.Event{Kind: "activity"}); err == nil {
			return agent.TurnResult{}, errors.New("lost activity response was retried")
		}
		v, e := send(ctx, link.Event{Kind: "cli", Args: []string{"message"}})
		return agent.TurnResult{Text: v.Output}, e
	})
	id := rand.Text()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	result, e := p.Run(ctx, p.Status().Device, link.Job{ID: id}, func(ctx context.Context, e link.Event) (link.Reply, error) {
		if e.Kind == "activity" {
			return link.Reply{}, nil
		}
		// A lost response must still replay the business receipt.
		if calls.Add(1) == 1 {
			return link.Reply{Output: "saved"}, nil
		}
		return link.Reply{}, errors.New("duplicate")
	})
	if e != nil || result.Text != "saved" || calls.Load() != 1 || !p.Status().Completed(id, "") {
		t.Fatal(e, result.Text, calls.Load())
	}
}
func TestExecuteCancellation(t *testing.T) {
	started, stopping := make(chan struct{}), make(chan struct{})
	joining, finishJoin := context.WithCancel(t.Context())
	defer finishJoin()
	p, _ := executing(t, 1, func(ctx context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
		close(started)
		<-ctx.Done()
		close(stopping)
		<-joining.Done()
		return agent.TurnResult{}, ctx.Err()
	})
	id := rand.Text()
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	done := make(chan error, 1)
	go func() { _, err := p.Run(ctx, p.Status().Device, link.Job{ID: id}, nil); done <- err }()
	select {
	case <-started:
	case <-time.After(4 * time.Second):
		t.Fatal("no dispatch")
	}
	if p.Status().Capacity != 0 {
		t.Fatal("double allocation")
	}
	if _, err := p.Run(ctx, p.Status().Device, link.Job{ID: rand.Text()}, nil); err == nil {
		t.Fatal("duplicate admitted")
	}
	start := time.Now()
	stop()
	if !errors.Is(<-done, context.Canceled) {
		t.Fatal("cancel lost")
	}
	select {
	case <-stopping:
		t.Logf("cancel to executor notification %s", time.Since(start))
	case <-time.After(4 * time.Second):
		t.Fatal("control blocked")
	}
	// The executor has observed cancellation but is still joining its tools.
	if status := p.Status(); !status.Pending(id) || status.Capacity != 0 {
		t.Fatal("released the last slot before executor exit")
	}
	if _, err := p.Run(t.Context(), p.Status().Device, link.Job{ID: rand.Text()}, nil); err == nil {
		t.Fatal("replacement admitted while stopping")
	}
	finishJoin()
	deadline := time.Now().Add(3 * time.Second)
	for !p.Status().Completed(id, "") {
		if time.Now().After(deadline) {
			t.Fatal("join not recorded")
		}
		time.Sleep(time.Millisecond)
	}
	if p.Status().Capacity != 1 {
		t.Fatal("slot not restored after executor exit")
	}
}

// A replacement session may reconcile an existing receipt, never acquire
// the previous session's live CLI or turn. Reopening loses the callbacks.
func TestPendingAfterReplacementAndRestart(t *testing.T) {
	p, c := paired(t)
	scope := c.Hello.Scope
	scope.Execution = true
	p.current.Scope = scope
	id := link.Fingerprint(c.Key)
	h := link.Hello{Protocol: link.Protocol, MaxWorkers: 1, Scope: scope, Host: "owner@mac", Capability: link.Execute, OS: "darwin", Arch: "arm64", Adapter: "codex/v1"}
	connect := func(session string) link.State {
		s, code := p.handle(t.Context(), id, "connect", link.Request{Session: session, Hello: &h})
		if code != 200 {
			t.Fatal(code)
		}
		return s
	}
	old := c.Session
	s := connect(old)
	if _, code := p.handle(t.Context(), id, "report", link.Request{Session: old, Revision: s.Revision, Report: &link.Report{Agent: "codex", Version: "0.178.0"}}); code != 200 {
		t.Fatal(code)
	}
	job := link.Job{ID: rand.Text()}
	done := make(chan error, 1)
	var writes atomic.Int32
	original := p
	go func() {
		_, err := original.Run(t.Context(), id, job, func(ctx context.Context, e link.Event) (link.Reply, error) { writes.Add(1); return link.Reply{}, nil })
		done <- err
	}()
	state, code := p.handle(t.Context(), id, "wait", link.Request{Session: old, Revision: s.Revision})
	if code != 200 || len(state.Turns) != 1 || state.Turns[0] != (link.Turn{ID: job.ID}) {
		t.Fatal(state, code)
	}
	call := func(session string, e link.Event) int {
		e.Operation = job.ID
		b, _ := json.Marshal(e)
		req := httptest.NewRequest("POST", "https://worker"+link.Prefix+"operation", bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+c.Key)
		req.Header.Set("X-Worker-Session", session)
		w := httptest.NewRecorder()
		p.ServeHTTP(w, req)
		return w.Code
	}
	if got := call(old, link.Event{ID: rand.Text(), Kind: "claim"}); got != 200 {
		t.Fatal(got)
	}
	event := link.Event{ID: rand.Text(), Kind: "cli", Input: "one"}
	if call(old, event) != 200 || call(old, event) != 200 {
		t.Fatal("missing receipt")
	}
	event.Input = "two"
	if call(old, event) != 409 || writes.Load() != 1 {
		t.Fatal("changed request repeated a write")
	}
	next := rand.Text()
	if s = connect(next); len(s.Turns) != 1 || s.Turns[0] != (link.Turn{ID: job.ID, Reconcile: true}) {
		t.Fatal("replacement acquired operation")
	}
	if err := <-done; !errors.Is(err, link.ErrAuthorization) {
		t.Fatal(err)
	}
	var err error
	p, err = Open(p.path, scope)
	if err != nil {
		t.Fatal(err)
	}
	if p.Status().Online || !p.Status().Pending(job.ID) || call(old, event) != 401 || call(next, event) != 409 {
		t.Fatal("orphaned write admitted")
	}
	start := time.Now()
	if s = connect(next); len(s.Turns) != 1 || s.Turns[0] != (link.Turn{ID: job.ID, Reconcile: true}) {
		t.Fatal("pending lost on reopen")
	}
	finish := link.Event{ID: rand.Text(), Kind: "finish"}
	if call(next, finish) != 200 || call(next, finish) != 200 || !p.Status().Completed(job.ID, job.Assignment) {
		t.Fatal("lost completion")
	}
	t.Logf("reconnect through duplicate finish %s", time.Since(start))
	finish.Result.Text = "changed"
	if call(next, finish) != 409 {
		t.Fatal("receipt overwritten")
	}
	if err = p.Revoke(); err != nil || call(next, event) != 401 {
		t.Fatal("revoked device admitted")
	}
}

func TestRevokedWhileUploading(t *testing.T) {
	started, joined := make(chan struct{}), make(chan struct{})
	p, _ := executing(t, 1, func(ctx context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
		defer close(joined)
		_, err := send(ctx, link.Event{Kind: "upload", Delta: &link.Delta{Put: link.Tree{"large": {Data: make([]byte, 1<<20)}}}})
		return agent.TurnResult{}, err
	})
	done := make(chan error, 1)
	id := rand.Text()
	go func() {
		_, err := p.Run(t.Context(), p.Status().Device, link.Job{ID: id}, func(ctx context.Context, e link.Event) (link.Reply, error) {
			if e.Kind != "upload" || len(e.Delta.Put["large"].Data) != 1<<20 {
				t.Error("upload corrupted")
			}
			close(started)
			<-ctx.Done()
			return link.Reply{}, ctx.Err()
		})
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("no upload")
	}
	if err := p.Revoke(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if !errors.Is(err, link.ErrAuthorization) {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("control waited for upload")
	}
	select {
	case <-joined:
	case <-time.After(3 * time.Second):
		t.Fatal("executor did not stop")
	}
	if s := p.Status(); !s.Pending(id) || s.Authorized || s.Capacity != 0 {
		t.Fatal("revocation settled unconfirmed work")
	}
	restored, err := Open(p.path, p.Status().Scope)
	if err != nil {
		t.Fatal(err)
	}
	s := restored.Status()
	if !s.Revoked || !s.Pending(id) || s.LastSync.IsZero() || restored.Renew(s.Expires, time.Now().Add(GrantDuration)) == nil {
		t.Fatal("reopened revoked work changed")
	}
}

func TestParallelCancellationAndRecovery(t *testing.T) {
	ctx, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	ready := make(chan string, 2)
	resume := make(chan struct{})
	p, c := executing(t, 2, func(use context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
		ready <- j.Assignment
		select {
		case <-use.Done():
			return agent.TurnResult{}, use.Err()
		case <-resume:
		}
		v, e := send(use, link.Event{Kind: "upload", Input: j.Assignment})
		return agent.TurnResult{Text: v.Output}, e
	})
	device := p.Status().Device
	start := func(use context.Context, j link.Job) <-chan error {
		done := make(chan error, 1)
		go func() {
			result, err := p.Run(use, device, j, func(_ context.Context, e link.Event) (link.Reply, error) {
				if e.Operation != j.ID || e.Input != j.Assignment {
					return link.Reply{}, link.ErrProtocol
				}
				return link.Reply{Output: j.Assignment}, nil
			})
			if err == nil && result.Text != j.Assignment {
				err = link.ErrProtocol
			}
			done <- err
		}()
		select {
		case got := <-ready:
			if got != j.Assignment {
				t.Fatal("binding", got)
			}
		case err := <-done:
			t.Fatal("not started", err)
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
		return done
	}
	first, cancel := context.WithCancel(ctx)
	defer cancel()
	a, b := link.Job{ID: rand.Text(), Assignment: "a"}, link.Job{ID: rand.Text(), Assignment: "b"}
	da := start(first, a)
	if _, err := p.Run(ctx, device, link.Job{ID: rand.Text(), Assignment: "a"}, nil); !errors.Is(err, link.ErrUnsettled) {
		t.Fatal("shared active workspace", err)
	}
	db := start(ctx, b)
	if _, err := p.Run(ctx, device, link.Job{ID: rand.Text(), Assignment: "c"}, nil); err == nil {
		t.Fatal("capacity")
	}
	// Reopen a copy of the two claimed records without touching live callbacks.
	data, err := os.ReadFile(p.path)
	copyPath := filepath.Join(t.TempDir(), "copy.json")
	if err != nil || os.WriteFile(copyPath, data, 0600) != nil {
		t.Fatal("copy grant", err)
	}
	reopened, err := Open(copyPath, c.Hello.Scope)
	if err != nil {
		t.Fatal(err)
	}
	h := c.Hello
	h.MaxWorkers = 1
	state, code := reopened.handle(ctx, device, "connect", link.Request{Session: rand.Text(), Hello: &h})
	if code != 200 || len(state.Turns) != 2 || !state.Turns[0].Reconcile || !state.Turns[1].Reconcile || reopened.Status().Capacity != 0 {
		t.Fatal("lowered limit lost pending obligations", state)
	}
	if err = p.Retire(device, a.Assignment); !errors.Is(err, link.ErrUnsettled) {
		t.Fatal("premature release", err)
	}
	cancel()
	if !errors.Is(<-da, context.Canceled) || p.WaitSettled(ctx, a.ID) != nil || !p.Status().Pending(b.ID) {
		t.Fatal("cancellation crossed assignments")
	}
	close(resume)
	if err = <-db; err != nil {
		t.Fatal("peer delivery", err)
	}
	again, err := Open(p.path, c.Hello.Scope)
	if err != nil || !again.Status().Completed(a.ID, a.Assignment) || !again.Status().Completed(b.ID, b.Assignment) {
		t.Fatal("missing independent receipts", err)
	}
	if again.Status().Completed(a.ID, b.Assignment) {
		t.Fatal("cross-assignment settlement")
	}
	for range 2 {
		if err = again.Retire(device, a.Assignment); err != nil {
			t.Fatal(err)
		}
	}
	if again.Status().Completed(a.ID, a.Assignment) || !again.Status().Completed(b.ID, b.Assignment) {
		t.Fatal("peer receipt lost")
	}
}

func TestExecutionTargets(t *testing.T) {
	h := link.Hello{Protocol: link.Protocol, Scope: link.Scope{Execution: true}, Host: "owner@mac", Capability: link.Execute, Adapter: "codex/v1"}
	for _, tc := range []struct {
		os, arch string
		limit    int
		want     bool
	}{
		{"darwin", "amd64", 1, true}, {"darwin", "amd64", 2, true}, {"darwin", "arm64", link.MaxWorkers, true},
		{"linux", "amd64", 1, true}, {"linux", "amd64", 2, true},
		{"linux", "arm64", 1, true}, {"linux", "arm64", 2, true}, {"linux", "other", 1, false},
		{"linux", "amd64", link.MaxWorkers + 1, false}, {"windows", "arm64", 1, false}, {"darwin", "other", 1, false},
	} {
		h.OS, h.Arch, h.MaxWorkers = tc.os, tc.arch, tc.limit
		if ValidHello(h) != tc.want {
			t.Errorf("unexpected admission for %+v", tc)
		}
	}
}

func TestRemoteCodexMemberGrant(t *testing.T) {
	b := agent.ExecutionBinding{UserID: "owner", SpaceID: "space", MemberIdentity: agent.MemberIdentity{RoomIdentity: agent.RoomIdentity{RoomID: "dm", RoomInstance: "one"}, AgentID: "A", MembershipID: "member"}, Generation: "g"}
	s := link.Scope{Account: b.UserID, Space: b.SpaceID, Execution: true, Member: link.MemberKey(b)}
	j := link.Job{Member: s.Member, Binding: b, Call: rand.Text(), Instructions: "DM"}
	old := link.Scope{Account: s.Account, Space: s.Space, Execution: true, PerCollaboration: true}
	h := link.Hello{Protocol: link.Protocol, Scope: s, Host: "device", OS: "darwin", Arch: "arm64", Adapter: "codex/v1", Capability: link.MemberCapability, MaxWorkers: 1}
	if old.AllowsJob(j) || s.AllowsRepository("repo") || s.AllowsJob(link.Job{Assignment: "x"}) || ValidHello(h) != s.Valid() || s.AllowsJob(j) != s.Valid() {
		t.Fatal("mixed grant or capability")
	}
	h.Capability = link.Execute
	if ValidHello(h) {
		t.Fatal("member grant accepted with old collaboration capability")
	}
	for _, mutate := range []func(*link.Job){
		func(j *link.Job) { j.Binding.SpaceID = "other" },
		func(j *link.Job) { j.Binding.RoomInstance = "other" },
		func(j *link.Job) { j.Binding.MembershipID = "other" },
		func(j *link.Job) { j.Binding.Generation = "other" },
		func(j *link.Job) { j.Parent = "mixed" },
		func(j *link.Job) { j.Assignment = "mixed" },
		func(j *link.Job) { j.SourceDigest = "mixed" },
	} {
		bad := j
		mutate(&bad)
		if s.AllowsJob(bad) {
			t.Fatal("wrong member or mixed job admitted")
		}
	}
}
