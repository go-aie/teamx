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
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
)

func executionPair(t *testing.T, limit int, exec link.Executor) (*Proxy, link.Connector) {
	t.Helper()
	p, c := paired(t)
	c.Hello.Scope.Execution = true
	c.Hello.MaxWorkers = limit
	p.current.Scope = c.Hello.Scope
	c.Hello.Adapter = "codex/v1"
	c.Hello.Capability = link.Execute
	c.Hello.Host = "owner@mac"
	c.Probe = func(context.Context, link.State) link.Report { return link.Report{Agent: "codex", Version: "0.178.0"} }
	c.Execute = exec
	return p, c
}

func executing(t *testing.T, limit int, exec link.Executor) (*Proxy, *link.Connector) {
	t.Helper()
	p, c := executionPair(t, limit, exec)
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
			// A surviving local writer has no right to upload on the
			// canceled operation, even while its exit is still pending.
			if _, err := send(ctx, link.Event{Kind: "upload", Input: j.Assignment}); !errors.Is(err, link.ErrAuthorization) {
				t.Errorf("late upload after cancellation: %v", err)
			}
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

// A device may still owe a receipt for an instance it no longer offers.
// Keep that assignment reserved without blocking unrelated work.
func TestReconciliationCapacity(t *testing.T) {
	peer := link.Job{ID: rand.Text(), Assignment: "peer"}
	started, finishPeer := make(chan struct{}), make(chan struct{})
	p, c := executionPair(t, 2, func(ctx context.Context, j link.Job, _ link.Send) (agent.TurnResult, error) {
		if j.ID == peer.ID {
			close(started)
			select {
			case <-finishPeer:
			case <-ctx.Done():
				return agent.TurnResult{}, ctx.Err()
			}
		}
		return agent.TurnResult{Text: j.ID}, nil
	})
	// The next sync may race with the receipt goroutine finishing.
	p.wait = 10 * time.Millisecond
	old := link.Job{ID: rand.Text(), Runtime: "previous", Assignment: "author"}
	p.current.setTurn(old.ID, turn{Claimed: true, Assignment: old.Assignment, Runtime: old.Runtime, Request: link.Digest(old)})

	ts := httptest.NewTLSServer(p)
	defer ts.Close()
	c.Client, c.Origin = ts.Client(), ts.URL
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	recovering, release := make(chan struct{}), make(chan struct{})
	// A repeated sync may ask for the same receipt again.
	notifyRecovery := sync.OnceFunc(func() { close(recovering) })
	c.Recover = func(got link.Turn) (agent.TurnResult, error) {
		want := link.Turn{ID: old.ID, Runtime: old.Runtime, Assignment: old.Assignment, Request: link.Digest(old), Reconcile: true}
		if got != want {
			t.Errorf("wrong reconciliation: %+v", got)
			return agent.TurnResult{}, link.ErrUnsettled
		}
		notifyRecovery()
		select {
		case <-release:
			return agent.TurnResult{}, errors.New("worker_turn_failed")
		case <-ctx.Done():
			return agent.TurnResult{}, link.ErrUnsettled
		}
	}
	done := make(chan error, 1)
	go func() { done <- c.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	select {
	case err := <-done:
		t.Fatal("worker exited", err)
	case <-recovering:
	case <-ctx.Done():
		t.Fatal("missing reconciliation")
	}
	device := p.Status().Device
	if _, err := p.Run(ctx, device, link.Job{ID: rand.Text(), Assignment: old.Assignment}, nil); !errors.Is(err, link.ErrUnsettled) {
		t.Fatal("pending assignment admitted on another instance", err)
	}
	run := func(j link.Job) error {
		result, err := p.Run(ctx, device, j, nil)
		if err == nil && (result.Text != j.ID || !p.Status().Completed(j.ID, j.Assignment)) {
			return link.ErrProtocol
		}
		return err
	}
	peerDone := make(chan error, 1)
	go func() { peerDone <- run(peer) }()
	select {
	case <-started:
	case err := <-peerDone:
		t.Fatal("independent work did not start", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if s := p.Status(); !s.Pending(old.ID) || s.Capacity != 0 {
		t.Fatal("independent work displaced the original reservation")
	}
	close(release)
	if err := p.WaitSettled(ctx, old.ID); err != nil {
		t.Fatal(err)
	}
	if s := p.Status(); !s.Completed(old.ID, old.Assignment) || !s.Pending(peer.ID) || s.Capacity != 1 {
		t.Fatal("wrong settlement")
	}
	// With the peer still running, only the returned slot can take this job.
	if err := run(link.Job{ID: rand.Text(), Assignment: "next"}); err != nil {
		t.Fatal("restored slot unusable", err)
	}
	close(finishPeer)
	if err := <-peerDone; err != nil || p.Status().Capacity != 2 {
		t.Fatal("peer completion", err)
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

func TestRemoteMemberUpgradeAndRecovery(t *testing.T) {
	p, c := paired(t)
	scope := c.Hello.Scope
	scope.Execution = true
	h := link.Hello{Protocol: link.Protocol, Scope: scope, Host: "user@host", OS: "linux", Arch: "amd64", Adapter: "codex/v1", Capability: link.Execute, MaxWorkers: 2}
	b := agent.ExecutionBinding{UserID: scope.Account, SpaceID: scope.Space, MemberIdentity: agent.MemberIdentity{RoomIdentity: agent.RoomIdentity{RoomID: "dm", RoomInstance: "one"}, AgentID: "assistant", MembershipID: "a"}, Generation: "first"}
	j := link.Job{ID: rand.Text(), Member: link.MemberOwner(b), Binding: b, Instructions: "role", Call: rand.Text()}
	legacy, _ := json.Marshal(h)
	if !ValidHello(h) || scope.AllowsJob(j) || bytes.Contains(legacy, []byte("Member")) {
		t.Fatal("legacy grant changed")
	}
	scope.Members = true
	h.Scope = scope
	if ValidHello(h) {
		t.Fatal("member tool capability missing")
	}
	h.MemberTools = link.MemberTools
	if !ValidHello(h) || !scope.AllowsJob(j) || !scope.AllowsRepository(scope.Repository) || scope.AllowsRepository("unrelated") {
		t.Fatal("wrong purpose scope")
	}
	only := scope
	only.Repository = ""
	if !only.AllowsJob(j) || only.AllowsRepository("repo") || only.AllowsJob(link.Job{Assignment: "author"}) {
		t.Fatal("member-only grant changed repository access")
	}
	peer := b
	peer.MembershipID = "other"
	if link.MemberOwner(peer) == j.Member {
		t.Fatal("member key collision")
	}
	peer = b
	peer.RoomInstance = "recreated"
	if link.MemberOwner(peer) == j.Member {
		t.Fatal("Room instance key collision")
	}
	for _, mutate := range []func(*link.Job){
		func(j *link.Job) { j.Assignment = "mixed" }, func(j *link.Job) { j.Parent = "mixed" }, func(j *link.Job) { j.SourceDigest = "mixed" },
		func(j *link.Job) { j.Binding.MembershipID = "peer" }, func(j *link.Job) { j.Binding.SpaceID = "other" }, func(j *link.Job) { j.Binding.Generation = "" }, func(j *link.Job) { j.Binding.Generation = "../other" }, func(j *link.Job) { j.Binding.Probe = true },
		func(j *link.Job) { j.Prompt = []agent.ContentBlock{{Type: "image"}} },
	} {
		bad := j
		mutate(&bad)
		if scope.AllowsJob(bad) {
			t.Fatal("mixed job")
		}
	}
	// A standard web pairing keeps its original scope across Worker upgrades.
	scope = link.Scope{Account: scope.Account, Space: scope.Space, Execution: true, PerCollaboration: true}
	h.Scope = scope
	legacyHello := h
	legacyHello.MemberTools = ""
	if !ValidHello(legacyHello) || legacyHello.ExecutionScope().AllowsJob(j) || !h.ExecutionScope().AllowsJob(j) {
		t.Fatal("text execution requires compatible Worker tools")
	}
	p.current.Scope = scope
	device := link.Fingerprint(c.Key)
	session := c.Session
	connect := func() link.State {
		s, code := p.handle(t.Context(), device, "connect", link.Request{Session: session, Hello: &h})
		if code != 200 {
			t.Fatal(code)
		}
		return s
	}
	s := connect()
	if _, code := p.handle(t.Context(), device, "report", link.Request{Session: session, Revision: s.Revision, Report: &link.Report{Agent: "codex", Version: "test"}}); code != 200 {
		t.Fatal(code)
	}
	if !s.ModelPreferences {
		t.Fatal("server did not advertise model support")
	}
	custom := j
	custom.Model, custom.Effort = "gpt-6.1-terra", "high"
	if link.Digest(custom) == link.Digest(j) {
		t.Fatal("model absent from request digest")
	}
	if _, err := p.RunMember(t.Context(), device, custom, func(context.Context, link.Event) (link.Reply, error) { return link.Reply{}, nil }, func(context.Context) error { return nil }); !errors.Is(err, link.ErrProtocol) {
		t.Fatal("custom model reached old worker", err)
	}
	// A text-only Worker can settle and run its old jobs, never claim
	// the extended registration or receive its new JSON field.
	inbox := j
	inbox.Inbox, inbox.BriefActivity = new("{}"), true
	if !h.ExecutionScope().AllowsJob(inbox) || link.Digest(inbox) == link.Digest(j) {
		t.Fatal("directory absent from member contract")
	}
	if _, err := p.RunMember(t.Context(), device, inbox, func(context.Context, link.Event) (link.Reply, error) { return link.Reply{}, nil }, func(context.Context) error { return nil }); !errors.Is(err, link.ErrAuthorization) {
		t.Fatal("Inbox on old worker", err)
	}
	running := inbox
	running.RunningInput = true
	if !h.ExecutionScope().AllowsJob(running) || link.Digest(running) == link.Digest(inbox) || p.offers(running) {
		t.Fatal("running input must be negotiated per operation")
	}
	running.Inbox = nil
	if !h.ExecutionScope().AllowsJob(running) || p.offers(running) {
		t.Fatal("direct delivery bypassed negotiation")
	}
	running.Tools = link.MemberReadTools
	if h.ExecutionScope().AllowsJob(running) {
		t.Fatal("running input mixed with platform access")
	}
	inbox.Inbox = new(string)
	if h.ExecutionScope().AllowsJob(inbox) {
		t.Fatal("Inbox reproof without original thread")
	}
	inbox.Resume = true
	if !h.ExecutionScope().AllowsJob(inbox) {
		t.Fatal("reproof rejected")
	}
	if _, err := p.RunMember(t.Context(), device, inbox, func(context.Context, link.Event) (link.Reply, error) { return link.Reply{}, nil }, func(context.Context) error { return nil }); !errors.Is(err, link.ErrAuthorization) {
		t.Fatal("reproof on old worker", err)
	}
	inbox.Tools = link.MemberReadTools
	if h.ExecutionScope().AllowsJob(inbox) {
		t.Fatal("mixed member capability")
	}
	read := j
	read.Tools, read.BriefActivity = link.MemberReadTools, true
	if !h.ExecutionScope().AllowsJob(read) || link.Digest(j) == link.Digest(read) {
		t.Fatal("tool set missing from job identity")
	}
	if _, err := p.RunMember(t.Context(), device, read, func(context.Context, link.Event) (link.Reply, error) { return link.Reply{}, nil }, func(context.Context) error { return nil }); !errors.Is(err, link.ErrAuthorization) {
		t.Fatal("read job on old worker", err)
	}
	read.Tools = "unknown"
	if h.ExecutionScope().AllowsJob(read) || h.ExecutionScope().AllowsJob(link.Job{Assignment: "worker", Tools: link.MemberReadTools, BriefActivity: true}) {
		t.Fatal("unknown or mixed tools admitted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	var valid atomic.Bool
	valid.Store(true)
	var calls atomic.Int32
	go func() {
		_, err := p.RunMember(ctx, device, j, func(context.Context, link.Event) (link.Reply, error) {
			calls.Add(1)
			return link.Reply{Output: "private"}, nil
		}, func(context.Context) error {
			if !valid.Load() {
				return link.ErrAuthorization
			}
			return nil
		})
		done <- err
	}()
	s, code := p.handle(t.Context(), device, "wait", link.Request{Session: session, Revision: s.Revision})
	turn := link.Turn{ID: j.ID, Request: link.Digest(j), Member: j.Member, Generation: b.Generation}
	if code != 200 || len(s.Turns) != 1 || s.Turns[0] != turn || p.Status().Capacity != 1 {
		t.Fatal("missing member obligation", s)
	}
	event := func(e link.Event) int {
		e.Operation = j.ID
		if e.ID == "" {
			e.ID = rand.Text()
		}
		data, _ := json.Marshal(e)
		req := httptest.NewRequest("POST", "https://worker"+link.Prefix+"operation", bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+c.Key)
		req.Header.Set("X-Worker-Session", session)
		w := httptest.NewRecorder()
		p.ServeHTTP(w, req)
		return w.Code
	}
	if event(link.Event{Kind: "claim"}) != 200 {
		t.Fatal("claim")
	}
	for _, bad := range []link.Event{{Kind: "source"}, {Kind: "upload"}, {Kind: "observe"}, {Kind: "cli", Args: []string{"submit_delivery"}, Call: "x"}, {Kind: "activity", Result: agent.TurnResult{Thought: "private"}}, {Kind: "finish", Request: turn.Request, Result: agent.TurnResult{Thought: "private"}}, {Kind: "finish", Request: turn.Request, Result: agent.TurnResult{Text: "private"}}} {
		if event(bad) == 200 {
			t.Fatal("accepted", bad.Kind)
		}
	}
	rotated := j
	rotated.ID, rotated.Binding.Generation = rand.Text(), "second"
	if link.MemberOwner(rotated.Binding) != turn.Member {
		t.Fatal("generation changed member owner")
	}
	if _, err := p.RunMember(ctx, device, rotated, func(context.Context, link.Event) (link.Reply, error) { return link.Reply{}, nil }, func(context.Context) error { return nil }); !errors.Is(err, link.ErrUnsettled) {
		t.Fatal("overlapping generation", err)
	}
	cached := link.Event{ID: rand.Text(), Kind: "cli", Call: "read", Args: []string{"history_list"}, Input: "{}"}
	if event(cached) != 200 || event(cached) != 200 || calls.Load() != 1 {
		t.Fatal("receipt")
	}
	changed := cached
	changed.Input = `{"limit":1}`
	if event(changed) != 409 || calls.Load() != 1 {
		t.Fatal("reused event ID with different arguments")
	}
	valid.Store(false)
	if event(cached) == 200 || calls.Load() != 1 {
		t.Fatal("cached body released after withdrawal")
	}
	if err := <-done; !errors.Is(err, link.ErrAuthorization) {
		t.Fatal(err)
	}
	reopened, err := Open(p.path, scope)
	if err != nil {
		t.Fatal(err)
	}
	p = reopened
	session = rand.Text()
	if _, code := p.handle(t.Context(), device, "connect", link.Request{Session: rand.Text(), Hello: &legacyHello}); code != 426 || !p.Status().Pending(j.ID) {
		t.Fatal("old Worker must not inherit pending text work", code)
	}
	turn.Reconcile = true
	s = connect()
	report := link.Report{Agent: "codex", Version: "test", Model: custom.Model, Effort: custom.Effort}
	if _, code := p.handle(t.Context(), device, "report", link.Request{Session: session, Revision: s.Revision, Report: &report}); code != 200 {
		t.Fatal(code)
	}
	wrong := custom
	wrong.Effort = "low"
	if _, err := p.RunMember(t.Context(), device, wrong, func(context.Context, link.Event) (link.Reply, error) { return link.Reply{}, nil }, func(context.Context) error { return nil }); !errors.Is(err, link.ErrAuthorization) {
		t.Fatal("stale selection", err)
	}
	// A configuration error blocks new dispatch but keeps the exact exit obligation.
	session = rand.Text()
	s = connect()
	s, code = p.handle(t.Context(), device, "report", link.Request{Session: session, Revision: s.Revision, Report: &link.Report{Agent: "codex", Failure: "preflight"}})
	if code != 200 || len(s.Turns) != 1 || s.Turns[0] != turn || event(cached) == 200 {
		t.Fatal("replayed application request")
	}
	exit := link.Event{Kind: "finish", Operation: j.ID, Request: link.Fingerprint("wrong"), Result: agent.TurnResult{StopReason: "end_turn"}}
	if event(exit) == 200 || p.Revoke() != nil || p.ImportMemberExit(device, j.Member, exit) == nil {
		t.Fatal("wrong request")
	}
	// Revocation disables dispatch both before and after a local receipt.
	// Only the original turn's settlement can unblock the Room.
	wait, stop := context.WithTimeout(t.Context(), time.Second)
	defer stop()
	if err := p.WaitSettled(wait, j.ID); !errors.Is(err, link.ErrUnsettled) || !p.Status().PendingMembers()[j.Member] {
		t.Fatal("revocation lost the claimed member operation", err)
	}
	exit.Request = turn.Request
	// The device persists the same bounded tool summary it sends on finish.
	exit.Result = link.FinishActivity(agent.TurnResult{
		StopReason: "end_turn",
		Events:     []agent.ActivityEvent{{Seq: 1, Kind: "tool", Tool: &agent.ToolUpdate{Title: "发送消息", Status: "completed", ElapsedMS: 5}}},
	}, true)
	if !exit.ValidMemberEvent() || len(exit.Result.Events) != 1 {
		t.Fatal("invalid device receipt")
	}
	private := exit
	private.Result.Text = "private"
	if p.ImportMemberExit(device, j.Member, private) == nil || !p.Status().Pending(j.ID) {
		t.Fatal("private output accepted as exit evidence")
	}
	if event(exit) == 200 || p.ImportMemberExit(device, "peer", exit) == nil || p.ImportMemberExit(device, j.Member, exit) != nil || p.ImportMemberExit(device, j.Member, exit) != nil {
		t.Fatal("untrusted or lost revocation settlement")
	}
	exit.Result.Events = nil
	if p.ImportMemberExit(device, j.Member, exit) == nil {
		t.Fatal("changed exit receipt accepted")
	}
	status := p.Status()
	if err := p.WaitSettled(wait, j.ID); err != nil || !status.Revoked || status.Authorized || status.Capacity != 0 {
		t.Fatal("local settlement must leave the device revoked", err)
	}
	if !status.CompletedMember(j.ID, j.Member, b.Generation, turn.Request) || status.Completed(j.ID, "") || status.CompletedMember(j.ID, j.Member, "other", turn.Request) || status.Pending(j.ID) {
		t.Fatal("cross-purpose receipt")
	}
}

func TestMemberReadReceiptLimit(t *testing.T) {
	var op operation
	value := link.Reply{Output: string(bytes.Repeat([]byte("<"), 128<<10))}
	if op.boundRead(value) != value || op.readBytes <= len(value.Output) {
		t.Fatal("encoded output not counted")
	}
	large := value
	large.Output += "!"
	if r := op.boundRead(large); r.Output != "" || r.Failure == "" {
		t.Fatal("oversized output delivered")
	}
	op.readBytes = 4 << 20
	if r := op.boundRead(value); r.Output != "" || r.Failure == "" || op.readBytes != 4<<20 {
		t.Fatal("cache budget exceeded")
	}
}

func TestRuntimeReconciliation(t *testing.T) {
	p, c := paired(t)
	scope := c.Hello.Scope
	scope.Execution, scope.PerCollaboration, scope.Repository = true, true, ""
	p.current.Scope = scope
	id := link.Fingerprint(c.Key)
	h := link.Hello{Protocol: link.Protocol, MaxWorkers: 2, Scope: scope, Host: "owner@mac", Capability: link.Execute, OS: "darwin", Arch: "arm64", Adapter: "codex/v1", MemberTools: link.MemberTools}
	connect := func(offer bool) (link.State, int) {
		return p.handle(t.Context(), id, "connect", link.Request{Session: c.Session, Hello: &h, RuntimeList: offer})
	}
	report := func(s link.State, list map[string]link.Report) int {
		_, code := p.handle(t.Context(), id, "report", link.Request{Session: c.Session, Revision: s.Revision, Runtimes: list})
		return code
	}
	r := link.Report{Agent: "codex", Version: "test", Model: "test", Effort: "low"}
	list := map[string]link.Report{"writer": {Agent: link.Claude, Version: "test", Model: "text"}, "a": r, "b": r, "bad": {Agent: "codex", Failure: "login"}, "paused": {Agent: "codex", Failure: "paused"}}
	if s, code := connect(false); code != 200 || s.RuntimeList || report(s, list) != 400 {
		t.Fatal("inventory without offer")
	}
	c.Session = rand.Text()
	s, code := connect(true)
	if !s.MemberCapabilities || !s.ClaudeMembers || report(s, map[string]link.Report{"writer": {Agent: link.Claude, Version: "test", Model: "text", Effort: "low"}}) != 400 {
		t.Fatal("invalid Claude negotiation")
	}
	if code != 200 || !s.RuntimeList || report(s, list) != 200 || p.Status().Capacity != 2 {
		t.Fatal("inventory", code)
	}
	revision := p.Status().Revision
	job := link.Job{ID: rand.Text(), Assignment: "owner", Model: r.Model, Effort: r.Effort, Binding: agent.ExecutionBinding{Generation: "gen"}}
	for _, name := range []string{"", "bad", "paused", "missing", "writer"} {
		job.Runtime = name
		if _, err := p.Run(t.Context(), id, job, nil); !errors.Is(err, link.ErrAuthorization) {
			t.Fatal("fallback", name, err)
		}
	}
	job.Runtime = "a"
	done := make(chan error, 1)
	original := p
	go func() { _, err := original.Run(t.Context(), id, job, nil); done <- err }()
	s, code = p.handle(t.Context(), id, "wait", link.Request{Session: c.Session, Revision: revision})
	if code != 200 || len(s.Turns) != 1 || s.Turns[0].Runtime != "a" || s.Turns[0].Request != link.Digest(job) || !s.Turns[0].ValidOwner(h.ExecutionScope()) {
		t.Fatal(s)
	}
	other := job
	other.Runtime, other.ID = "b", rand.Text()
	if _, err := p.Run(t.Context(), id, other, nil); !errors.Is(err, link.ErrUnsettled) {
		t.Fatal("owner bypass", err)
	}
	event := func(kind, runtime, digest string) int {
		b, _ := json.Marshal(link.Event{ID: rand.Text(), Operation: job.ID, Runtime: runtime, Kind: kind, Request: digest})
		req := httptest.NewRequest("POST", "https://worker"+link.Prefix+"operation", bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+c.Key)
		req.Header.Set("X-Worker-Session", c.Session)
		w := httptest.NewRecorder()
		p.ServeHTTP(w, req)
		return w.Code
	}
	if event("claim", "b", "") != 409 || event("claim", "a", "") != 200 {
		t.Fatal("claim")
	}
	c.Session = rand.Text()
	h.MaxWorkers = 1
	if _, code := connect(false); code != 426 {
		t.Fatal("downgrade", code)
	}
	if _, code := connect(true); code != 200 {
		t.Fatal("replacement", code)
	}
	if err := <-done; !errors.Is(err, link.ErrAuthorization) {
		t.Fatal(err)
	}
	var err error
	p, err = Open(p.path, scope)
	if err != nil {
		t.Fatal(err)
	}
	s, code = connect(true)
	if code != 200 || len(s.Turns) != 1 || !s.Turns[0].Reconcile || report(s, map[string]link.Report{"b": r}) != 200 || p.Status().Capacity != 0 {
		t.Fatal("lost exit after restart", s)
	}
	if event("finish", "b", link.Digest(job)) != 409 || event("finish", "a", link.Digest(other)) != 409 || event("finish", "a", link.Digest(job)) != 200 || p.Status().Capacity != 1 {
		t.Fatal("wrong settlement")
	}

	// During a live member turn the replacement may only return the
	// original exit. It cannot acquire the old job or enable more work.
	s, code = connect(true)
	if code != 200 || report(s, list) != 200 {
		t.Fatal("restore inventory")
	}
	binding := agent.ExecutionBinding{UserID: scope.Account, SpaceID: scope.Space, MemberIdentity: agent.MemberIdentity{RoomIdentity: agent.RoomIdentity{RoomID: "dm", RoomInstance: "one"}, AgentID: "assistant", MembershipID: "a"}, Generation: "g"}
	job = link.Job{ID: rand.Text(), Member: link.MemberOwner(binding), Binding: binding, Call: rand.Text(), Instructions: "role", Runtime: "writer", Backend: link.Claude, Model: "text", BriefActivity: true}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	revision = p.Status().Revision
	go func() {
		_, err := p.RunMember(ctx, id, job, func(context.Context, link.Event) (link.Reply, error) { return link.Reply{}, nil }, func(context.Context) error { return nil })
		done <- err
	}()
	s, code = p.handle(ctx, id, "wait", link.Request{Session: c.Session, Revision: revision})
	if code != 200 || len(s.Turns) != 1 || event("claim", "writer", "") != 200 {
		t.Fatal("member claim", s)
	}
	c.Session = rand.Text()
	s, code = connect(true)
	if code != 200 || len(s.Turns) != 1 || !s.Turns[0].Reconcile || event("claim", "writer", "") == 200 || event("finish", "writer", link.Digest(other)) != 409 || !p.Status().Pending(job.ID) {
		t.Fatal("replacement acquired live work", s)
	}
	if event("finish", "writer", link.Digest(job)) != 200 {
		t.Fatal("lost member exit")
	}
	if err := <-done; err != nil || !p.Status().CompletedMember(job.ID, job.Member, binding.Generation, link.Digest(job)) {
		t.Fatal("original member turn did not settle", err)
	}

	// A successful finish is not a pre-release failure, even on a new
	// connection that offers the recovery capability.
	fresh := job
	fresh.ID, fresh.Call, fresh.Binding.Generation = rand.Text(), rand.Text(), "next"
	fresh.Recovery = &link.MemberRecovery{Operation: job.ID, Request: link.Digest(job), Generation: binding.Generation, Work: rand.Text(), Call: job.Call, ContextDigest: link.Fingerprint("context")}
	if !h.ExecutionScope().AllowsJob(fresh) {
		t.Fatal("invalid recovery fixture")
	}
	reject := func() {
		t.Helper()
		if _, err := p.RunMember(ctx, id, fresh, func(context.Context, link.Event) (link.Reply, error) { return link.Reply{}, nil }, func(context.Context) error { return nil }); !errors.Is(err, link.ErrAuthorization) || !p.Status().CompletedMember(job.ID, job.Member, binding.Generation, link.Digest(job)) {
			t.Fatal("unverified replacement or lost receipt", err)
		}
	}
	s, code = p.handle(ctx, id, "sync", link.Request{Session: c.Session, Hello: &h, RuntimeList: true, MemberOffer: link.MemberOffer{MemberRecovery: true}})
	if code != 200 || report(s, list) != 200 || !p.Status().ForRuntime("writer").MemberInput().Transfer || p.Status().ForRuntime("a").MemberInput().Transfer {
		t.Fatal("recovery negotiation")
	}
	reject()
	p.current.complete(link.Event{Operation: job.ID, Request: link.Digest(job), Failure: link.ErrMemberWorkPending.Error()})
	if err := p.save(p.current); err != nil {
		t.Fatal(err)
	}
	p, err = Open(p.path, scope)
	if err != nil || p.Status().ForRuntime("writer").MemberInput().Transfer || !p.current.Turns[job.ID].matchesExit(job.Member, job.Runtime, *fresh.Recovery) {
		t.Fatal("restart must retain only the exit evidence", err)
	}
	s, code = p.handle(ctx, id, "connect", link.Request{Session: c.Session, Hello: &h, RuntimeList: true, MemberOffer: link.MemberOffer{MemberRecovery: true}})
	if code != 200 || report(s, list) != 200 || !p.Status().ForRuntime("writer").MemberInput().Transfer {
		t.Fatal("recovery renegotiation")
	}
	// After reconnect the old offer must reject both a bound resume
	// and an automatic rotation, even with the exact pending exit.
	fresh.Recovery.PreviousFailure = link.ErrMemberWorkPending.Error()
	fresh.Resume, fresh.Call, fresh.Binding.Generation = true, job.Call, binding.Generation
	reject()
	fresh.Resume, fresh.Call, fresh.Binding.Generation = false, rand.Text(), "next"
	reject()
	fresh.Recovery.PreviousFailure = link.ErrMemberHistoryMissing.Error()
	reject()
	// Neither the single-page recovery offer nor selection alone
	// permits continuing a mixed operation on an older endpoint.
	fresh.Recovery.PreviousFailure = link.ErrMemberWorkPending.Error()
	fresh.Inbox, fresh.Selection = new(string), link.AdvanceRoom
	s, code = p.handle(ctx, id, "sync", link.Request{Session: c.Session, Hello: &h, RuntimeList: true, MemberOffer: link.MemberOffer{MemberRecovery: true, MemberResume: true, MemberInbox: true, MemberSelection: true}})
	if code != 200 || report(s, list) != 200 || !h.ExecutionScope().AllowsJob(fresh) || p.Status().ForRuntime("writer").MemberInput().SelectionRecovery {
		t.Fatal("private negotiation")
	}
	reject()
	codex := fresh
	codex.Runtime, codex.Backend, codex.Model, codex.Effort = "a", "", r.Model, r.Effort
	if h.ExecutionScope().AllowsJob(codex) {
		t.Fatal("fresh Codex inherited Claude selection transfer")
	}
	// The connection offers recovery even for a device with both runtimes.
	// Removing selection must not grant single-page transfer to Codex.
	codex.Inbox, codex.Selection = nil, ""
	if status := p.Status().ForRuntime("writer").MemberInput(); !status.Transfer || !status.BoundResume {
		t.Fatal("missing recovery offer on mixed device")
	}
	if h.ExecutionScope().AllowsJob(codex) {
		t.Fatal("fresh Codex inherited Claude single-page transfer")
	}
	codex.Recovery = nil
	if !h.ExecutionScope().AllowsJob(codex) {
		t.Fatal("ordinary Codex job rejected")
	}
	// One connection, two Codex instances and a Claude member. Restrict
	// each operation independently even when all headers are present.
	offer := link.MemberOffer{MemberInbox: true, MemberSelection: true, SelectionRecovery: true, RunningInput: true}
	syncOffer := func() {
		t.Helper()
		s, code := p.handle(ctx, id, "sync", link.Request{Session: c.Session, Hello: &h, RuntimeList: true, MemberOffer: offer})
		if code != 200 || report(s, list) != 200 {
			t.Fatal("runtime sync", code)
		}
	}
	newer := r
	newer.Capabilities = link.MemberCapabilities{PageRecovery: true, RunningInput: true, PrivateNotifications: true}
	list["a"] = newer
	syncOffer()
	reject() // Selection recovery alone cannot transfer even on Claude.
	offer.MemberRecovery, offer.MemberResume = true, true
	syncOffer()
	status := p.Status()
	writer := status.ForRuntime("writer").MemberInput()
	a, b := status.ForRuntime("a").MemberInput(), status.ForRuntime("b").MemberInput()
	if !writer.CanTransfer(true, true) || writer.RunningInput || !a.RunningInput || b.RunningInput ||
		!a.PrivateNotifications || b.PrivateNotifications || writer.PrivateNotifications ||
		a.Transfer || a.BoundResume || !a.SelectionRecovery || !b.SelectionRecovery || !p.offers(fresh) {
		t.Fatal("cross-runtime input capability", writer, a, b)
	}
	for _, name := range []string{"", "bad", "paused", "missing"} {
		if status.ForRuntime(name).MemberInput() != (link.MemberInput{}) {
			t.Fatal("unavailable runtime inherited offer", name)
		}
	}
	offer.CodexRecovery = true
	syncOffer()
	status = p.Status()
	a, b = status.ForRuntime("a").MemberInput(), status.ForRuntime("b").MemberInput()
	if !a.CanTransfer(false, true) || a.CanTransfer(true, false) || b.Transfer || b.BoundResume {
		t.Fatal("wrong single-page transfer capability", a, b)
	}
	codex.RunningInput = true
	if !p.offers(codex) {
		t.Fatal("verified instance lost running input")
	}
	codex.Runtime = "b"
	if !h.ExecutionScope().AllowsJob(codex) || p.offers(codex) {
		t.Fatal("unverified runtime inherited running input")
	}
	fresh.Inbox, fresh.Selection = nil, ""
	fresh.Recovery.PreviousFailure = ""
	fresh.Recovery.Request = link.Digest("changed")
	reject()
	fresh.Recovery.Request = link.Digest(job)
	if _, code := connect(true); code != 200 || p.Status().ForRuntime("writer").MemberInput().Transfer || p.Status().ForRuntime("a").MemberInput().Transfer {
		t.Fatal("old worker inherited recovery")
	}
	reject()

	// A changed report fences even a repeated claim. Still settle the
	// original operation and leave the other member's receipt intact.
	previous := job
	job = codex
	job.Runtime, job.Binding.MembershipID = "a", "second"
	job.Member = link.MemberOwner(job.Binding)
	syncOffer()
	revision = p.Status().Revision
	go func() {
		_, err := p.RunMember(ctx, id, job, func(context.Context, link.Event) (link.Reply, error) { return link.Reply{}, nil }, func(context.Context) error { return nil })
		done <- err
	}()
	s, code = p.handle(ctx, id, "wait", link.Request{Session: c.Session, Revision: revision})
	if code != 200 || len(s.Turns) != 1 || event("claim", "a", "") != 200 {
		t.Fatal("running input claim", s)
	}
	list["a"] = r
	syncOffer()
	if event("claim", "a", "") != 409 || event("finish", "a", link.Digest(job)) != 200 {
		t.Fatal("invalid execution or settlement after changed report")
	}
	if err := <-done; err != nil || p.Status().Capacity != 1 || !p.Status().CompletedMember(previous.ID, previous.Member, previous.Binding.Generation, link.Digest(previous)) {
		t.Fatal("lost slot or unrelated exit", err)
	}
}

// A revoked managed member can no longer affect the Room once the server
// has joined its handlers. A missing native exit must remain missing.
func TestManagedMemberRevocation(t *testing.T) {
	p, c := paired(t)
	scope := link.Scope{Account: "owner", Space: "test", Execution: true, PerCollaboration: true}
	p.current.Scope = scope
	h := link.Hello{Protocol: link.Protocol, Scope: scope, Host: "device", OS: "linux", Arch: "amd64", Adapter: "codex/v1", Capability: link.Execute, MemberTools: link.MemberTools, MaxWorkers: 1}
	device := link.Fingerprint(c.Key)
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	s, code := p.handle(ctx, device, "connect", link.Request{Session: c.Session, Hello: &h})
	if code != 200 {
		t.Fatal(code)
	}
	s, code = p.handle(ctx, device, "report", link.Request{Session: c.Session, Revision: s.Revision, Report: &link.Report{Agent: "codex", Version: "test"}})
	if code != 200 {
		t.Fatal(code)
	}
	b := agent.ExecutionBinding{UserID: scope.Account, SpaceID: scope.Space, MemberIdentity: agent.MemberIdentity{RoomIdentity: agent.RoomIdentity{RoomID: "dm", RoomInstance: "one"}, AgentID: "A", MembershipID: "a"}, Generation: "first"}
	j := link.Job{ID: rand.Text(), Binding: b, Member: link.MemberOwner(b), Instructions: "role", Call: rand.Text()}
	request := link.Digest(j)
	done := make(chan error, 1)
	go func() {
		_, err := p.RunMember(ctx, device, j, func(context.Context, link.Event) (link.Reply, error) {
			// Revoke inside an accepted callback. The callback still owns the turn.
			if err := p.Revoke(); err != nil {
				t.Error(err)
			}
			if v := p.Status(); !v.PendingMembers()[j.Member] || !v.Pending(j.ID) || v.InterruptedMember(j.ID, j.Member, b.Generation, request) {
				t.Error("released live callback")
			}
			return link.Reply{Output: "private"}, nil
		}, func(context.Context) error { return nil })
		done <- err
	}()
	if state, code := p.handle(ctx, device, "wait", link.Request{Session: c.Session, Revision: s.Revision}); code != 200 || len(state.Turns) != 1 {
		t.Fatal("dispatch", code)
	}
	post := func(p *Proxy, e link.Event) int {
		e.ID, e.Operation = rand.Text(), j.ID
		data, _ := json.Marshal(e)
		req := httptest.NewRequest("POST", "https://worker"+link.Prefix+"operation", bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+c.Key)
		req.Header.Set("X-Worker-Session", c.Session)
		if e.Kind == "claim" {
			req.Header.Set(link.ManagedCodexHeader, link.ManagedCodexMode)
		}
		w := httptest.NewRecorder()
		p.ServeHTTP(w, req)
		return w.Code
	}
	claim := link.Event{Kind: "claim"}
	call := link.Event{Kind: "cli", Call: "list", Args: []string{"history_list"}, Input: "{}"}
	if post(p, claim) != 200 {
		t.Fatal("claim")
	}
	// No live callbacks on restart. Losing connectivity or authorization
	// without a recorded revocation still requires the original receipt.
	offline, err := Open(p.path, scope)
	if err != nil || !offline.Status().Pending(j.ID) {
		t.Fatal("lost offline claim", err)
	}
	offline.current.Expires = time.Now().Add(-time.Second)
	if v := offline.Status(); v.Authorized || !v.Pending(j.ID) || !v.PendingMembers()[j.Member] {
		t.Fatal("expiry released a claimed job")
	}
	if post(p, call) != 401 {
		t.Fatal("released callback response after revocation")
	}
	if err := <-done; !errors.Is(err, link.ErrAuthorization) {
		t.Fatal(err)
	}
	reopened, err := Open(p.path, scope)
	if err != nil {
		t.Fatal(err)
	}
	for _, proxy := range []*Proxy{p, reopened} {
		v := proxy.Status()
		if !v.Revoked || v.Authorized || v.Capacity != 0 || v.Pending(j.ID) || v.PendingMembers()[j.Member] || proxy.WaitSettled(ctx, j.ID) != nil ||
			!v.InterruptedMember(j.ID, j.Member, b.Generation, request) || v.InterruptedMember(j.ID, j.Member, "other", request) || v.InterruptedMember(j.ID, j.Member, b.Generation, "other") ||
			v.CompletedMember(j.ID, j.Member, b.Generation, request) || v.turns[j.ID].Digest != "" {
			t.Fatal("incorrect interruption", v)
		}
		if post(proxy, claim) != 401 || post(proxy, call) != 401 || post(proxy, link.Event{Kind: "finish", Request: request, Result: agent.TurnResult{StopReason: "end_turn"}}) != 401 {
			t.Fatal("old credential accepted")
		}
	}
}

func TestIsolationReceipt(t *testing.T) {
	p, c := executionPair(t, 1, nil)
	id := link.Fingerprint(c.Key)
	claim := turn{Assignment: "author", Claimed: true, ClaimRequest: link.Fingerprint("original"), ClaimGeneration: "previous"}
	op := rand.Text()
	p.current.setTurn(op, claim)
	connect := func() {
		state, code := p.handle(t.Context(), id, "connect", link.Request{Session: c.Session, Hello: &c.Hello})
		if code != 200 {
			t.Fatal(code)
		}
		if _, code = p.handle(t.Context(), id, "report", link.Request{Session: c.Session, Revision: state.Revision, Report: &link.Report{Agent: "codex", Version: "0.178.0"}}); code != 200 {
			t.Fatal(code)
		}
	}
	connect()
	call := func(e link.Event, session string) int {
		b, _ := json.Marshal(e)
		req := httptest.NewRequest("POST", "https://worker"+link.Prefix+"operation", bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+c.Key)
		req.Header.Set("X-Worker-Session", session)
		w := httptest.NewRecorder()
		p.ServeHTTP(w, req)
		return w.Code
	}
	e := link.Event{ID: rand.Text(), Kind: "finish", Operation: op, Failure: "worker_turn_failed", IsolationRequest: link.Fingerprint("changed")}
	if call(e, c.Session) != 409 {
		t.Fatal("changed request")
	}
	e.IsolationRequest = claim.ClaimRequest
	if call(e, rand.Text()) != 401 || p.Status().Capacity != 0 {
		t.Fatal("wrong connection")
	}
	if call(e, c.Session) != 200 || call(e, c.Session) != 200 {
		t.Fatal("isolation was not idempotent")
	}
	var err error
	p, err = Open(p.path, c.Hello.Scope)
	if err != nil {
		t.Fatal(err)
	}
	connect()
	st := p.Status()
	if !st.Isolated(op, claim.Assignment, claim.ClaimGeneration) || st.Completed(op, claim.Assignment) || st.Pending(op) || st.Capacity != 1 {
		t.Fatal("lost quarantine or fabricated exit")
	}
	e.IsolationRequest = ""
	if call(e, c.Session) != 409 {
		t.Fatal("late finish changed isolation")
	}
	j := link.Job{ID: rand.Text(), Assignment: claim.Assignment, Binding: agent.ExecutionBinding{Generation: claim.ClaimGeneration}}
	if _, err = p.Run(t.Context(), id, j, nil); !errors.Is(err, link.ErrUnsettled) {
		t.Fatal("old generation readmitted", err)
	}
}
