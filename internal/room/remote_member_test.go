package room

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/collaboration/workerlink/server"
)

type remoteDM struct {
	m     *roomManager
	svc   *service
	proxy *server.Proxy
	id    MemberIdentity
}

func newRemoteDM(t *testing.T, connect func(*server.Proxy, string, link.Scope)) remoteDM {
	t.Helper()
	scope := link.Scope{Account: humanCaller.ID, Space: "private", Execution: true, Members: true, PerCollaboration: true}
	key := rand.Text()
	device := link.Fingerprint(key)
	p, err := server.Open(filepath.Join(t.TempDir(), "grant.json"), scope)
	if err != nil {
		t.Fatal(err)
	}
	if err = p.Allow(device); err != nil {
		t.Fatal(err)
	}
	connect(p, key, scope)
	m := directTestManager(t, t.TempDir(), testTeamDefinition(t).Runtime)
	a := workerTestAccess(t.TempDir(), scope)
	a.executions = make(map[[32]byte]executionBinding)
	m.config.access, m.config.unifiedInputs = a, true
	m.workers = &spaceWorkers{access: a, devices: map[string]*remoteWorker{device: p}}
	sel := directSelection("remote-dm")
	sel.MemberDevice = device
	room, err := m.create(sel)
	if err != nil {
		t.Fatal(err)
	}
	if again, err := m.create(sel); err != nil || room.RoomIdentity != again.RoomIdentity {
		t.Fatal("lost creation receipt", err)
	}
	if _, err = m.create(directSelection(sel.CreateID)); !errors.Is(err, ErrConflict) {
		t.Fatal("changed runner accepted", err)
	}
	config, state := readManagedRoom(t, m, room)
	member := state.Members[0]
	if config.Members[0].ModelSelection != nil || member.Runner != memberRunner(device, p.Status().Hello.Host) {
		t.Fatal("wrong frozen member")
	}
	svc := openRoomOK(t, m, room, "open-dm")
	id := MemberIdentity{RoomIdentity: room.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}
	if inspectMember(t, t.Context(), svc.target(id.MembershipID), id).Paused {
		t.Fatal("new remote conversation should accept text immediately")
	}
	return remoteDM{m, svc, p, id}
}
func (d remoteDM) post(t *testing.T, question string) PostReceipt {
	t.Helper()
	sent, err := d.svc.postMessage(t.Context(), PostMessage{RoomIdentity: d.id.RoomIdentity, Caller: humanCaller, ClientMessageID: rand.Text(), Text: question})
	if err != nil {
		t.Fatal(err)
	}
	return sent
}
func (d remoteDM) check(t *testing.T, start time.Time, user PostReceipt, want string, timeout time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	for {
		status := inspectMember(t, ctx, d.svc.target(d.id.MembershipID), d.id)
		if !status.Active && status.Error != "" && status.Paused {
			t.Fatal("member paused", status.Error)
		}
		s, err := d.svc.store.LoadRoom()
		if err != nil {
			t.Fatal(err)
		}
		if !status.Active && s.LatestSeq > user.Seq && d.proxy.Status().Capacity == 1 {
			msg := s.Messages[user.Seq]
			if s.LatestSeq != user.Seq+1 || msg.Author.Kind != "agent" || msg.AuthorMembershipID != d.id.MembershipID || msg.Text != want || s.Members[0].ReadThrough < user.Seq || len(s.TaskPlans) != 0 {
				t.Fatal("unexpected publication", msg.Text, s.LatestSeq, s.Members[0].ReadThrough)
			}
			t.Logf("user_seq=%d published_ms=%d settled_ms=%d", user.Seq, msg.CreatedAt.Sub(start).Milliseconds(), time.Since(start).Milliseconds())
			return
		}
		select {
		case <-ctx.Done():
			t.Fatal("waiting for reply", status.Status, status.Error, s.LatestSeq)
		case <-time.After(10 * time.Millisecond):
		}
	}
}
func TestRemoteMemberConversation(t *testing.T) {
	var d remoteDM
	paged := make(chan struct{}, 1)
	confirmed := make(chan agent.ClosedPage, 1)
	closed := make(chan agent.ClosedPage, 1)
	initialized, stale, updated := make(chan struct{}), make(chan struct{}), make(chan struct{})
	execute := func(ctx context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
		<-initialized
		var result agent.TurnResult
		fail := func(v ...any) (agent.TurnResult, error) { t.Error(v...); return result, ErrRequest }
		if j.Member == "" || j.Assignment != "" || j.SourceDigest != "" || strings.Contains(j.Instructions, "TEAMX_") || !strings.Contains(j.Instructions, "history_read") {
			return fail("mixed job")
		}
		tool := func(call, name, input string) link.Reply {
			v, e := send(ctx, link.Event{Kind: "cli", Call: call, Args: []string{name}, Input: input})
			if e != nil {
				t.Error(e)
			}
			return v
		}
		if tool("early", "send", `{"text":"early"}`).Failure == "" {
			return fail("send before proof")
		}
		page, e := send(ctx, link.Event{Kind: "page", Call: j.Call})
		if e != nil || page.Page == nil {
			return fail("page", e, page.Failure)
		}
		proof, e := send(ctx, link.Event{Kind: "proof", Call: j.Call, Body: page.Page.Body})
		if e != nil || proof.Failure != "" {
			return fail("proof", e, proof.Failure)
		}
		if page.Page.More {
			if tool("premature", "send", `{"text":"too soon"}`).Failure == "" {
				return fail("work before final page")
			}
			paged <- struct{}{}
			return result, nil
		}
		if strings.Contains(page.Page.Body, "cancel after proof") {
			confirmed <- agent.ClosedPage{Call: j.Call, BodySHA256: link.Fingerprint(page.Page.Body)}
			<-ctx.Done()
			return result, ctx.Err()
		}
		if strings.Contains(page.Page.Body, "after cancellation") {
			if j.Previous == nil || *j.Previous != <-closed || j.Call == j.Previous.Call {
				return fail("wrong closed page")
			}
		}
		if strings.Contains(page.Page.Body, "obsolete") {
			close(stale)
			select {
			case <-updated:
			case <-ctx.Done():
				return result, ctx.Err()
			}
			if r := tool("stale", "send", `{"text":"stale"}`); !strings.Contains(r.Failure, "not sent") {
				return fail("stale reply", r)
			}
			return agent.TurnResult{StopReason: "end_turn"}, nil
		}
		var history historyDirectory
		listed := tool("list", "history_list", "{}")
		if json.Unmarshal([]byte(listed.Output), &history) != nil || len(history.Streams) != 1 {
			return fail("list", listed.Failure)
		}
		read := tool("read", "history_read", fmt.Sprintf(`{"stream_ref":%q}`, history.Streams[0].Ref))
		if !strings.Contains(read.Output, "question") || tool("cross", "history_read", `{"stream_ref":"other"}`).Failure == "" {
			return fail("history", read.Failure)
		}
		if tool("forged", "send", `{"text":"x","room":"other"}`).Failure == "" {
			return fail("forged send")
		}
		before, err := d.svc.store.LoadRoom()
		if err != nil || before.Members[0].ReadThrough != before.LatestSeq {
			return fail("cursor", err)
		}
		input := `{"text":"answer","reply_to":1}`
		receipt := tool("reply", "send", input)
		if receipt.Output == "" || tool("reply", "send", input) != receipt || tool("reply", "send", `{"text":"changed"}`).Failure == "" {
			return fail("unstable publication", receipt)
		}
		return agent.TurnResult{StopReason: "end_turn"}, nil
	}
	d = newRemoteDM(t, func(p *server.Proxy, key string, scope link.Scope) {
		ts := httptest.NewTLSServer(p)
		t.Cleanup(ts.Close)
		stop := connectControlledExecutor(t, ts, p, key, rand.Text(), scope, 1, execute)
		t.Cleanup(stop)
	})
	close(initialized)
	if err := d.proxy.SetPaused(true, ""); err != nil {
		t.Fatal(err)
	}
	runner := memberRunner(d.proxy.Status().Device, d.proxy.Status().Hello.Host)
	backend := d.svc.memberBackend(runner)
	if err := backend.CheckRun(); err != nil {
		t.Fatal("device must not block restoring an enabled conversation", err)
	}
	changes := 0
	observer := MemberAgent{Backend: backend, Observe: func() { changes++ }}
	observer.observeStatus()
	observer.observeStatus()
	sel := directSelection("unavailable")
	sel.MemberDevice = runner.Device
	if _, err := d.m.create(sel); err == nil {
		t.Fatal("created conversation on a paused device")
	}
	var user PostReceipt
	for range 21 {
		user = d.post(t, "question")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	waiting := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(s MemberStatus) bool { return s.Error != "" })
	if waiting.Notice == nil || waiting.Notice.Code != "device_wait" {
		t.Fatal("device unavailable should be a wait, not a turn failure", waiting)
	}
	if waiting.SessionTurns != nil && waiting.SessionTurns.Total != 0 || waiting.Agent != nil && waiting.Agent.TurnNumber != 0 || waiting.ExecutionID != 0 || waiting.Active || !strings.Contains(waiting.Error, "暂停") {
		t.Fatal("budget consumed", waiting)
	}
	if err := d.proxy.SetPaused(false, d.proxy.Status().Revision); err != nil {
		t.Fatal(err)
	}
	observer.observeStatus()
	if changes != 2 {
		t.Fatalf("expected one initial observation and one device change, got %d", changes)
	}
	d.check(t, time.Now(), user, "answer", 8*time.Second)
	select {
	case <-paged:
	default:
		t.Fatal("did not exercise pagination")
	}
	device := d.proxy.Status().Device
	checkSlot := func(want int, choice string) {
		t.Helper()
		d.m.mu.Lock()
		defer d.m.mu.Unlock()
		if got := d.m.remoteUsage()[device]; got != want {
			t.Fatalf("occupied %d want %d", got, want)
		}
		if got := chooseRemote(d.m.remoteDevices("repo", d.m.workers.hosts())); got != choice {
			t.Fatalf("collaboration chose %q want %q", got, choice)
		}
	}
	d.post(t, "obsolete")
	select {
	case <-stale:
	case <-time.After(5 * time.Second):
		t.Fatal("no second turn")
	}
	checkSlot(1, "")
	newer := d.post(t, "another question")
	close(updated)
	d.check(t, time.Now(), newer, "answer", 5*time.Second)
	checkSlot(0, device)
	d.post(t, "cancel after proof")
	cancelCtx, finish := context.WithTimeout(t.Context(), 6*time.Second)
	defer finish()
	select {
	case receipt := <-confirmed:
		closed <- receipt
	case <-cancelCtx.Done():
		t.Fatal("page was not confirmed")
	}
	target := d.svc.target(d.id.MembershipID)
	active := inspectMember(t, cancelCtx, target, d.id)
	stop := apiRequest{Caller: humanCaller, AgentID: d.id.AgentID, MembershipID: d.id.MembershipID, ExecutionID: active.ExecutionID}
	if _, err := d.svc.control(cancelCtx, stop, "cancel"); err != nil {
		t.Fatal(err)
	}
	waitMember(t, cancelCtx, target, d.id, func(s MemberStatus) bool { return !s.Active })
	d.check(t, time.Now(), d.post(t, "after cancellation"), "answer", 5*time.Second)
	// Settlement and rotation must work without dispatching another job.
	if err := d.proxy.SetPaused(true, ""); err != nil {
		t.Fatal(err)
	}
	req := apiRequest{Caller: humanCaller, AgentID: d.id.AgentID, MembershipID: d.id.MembershipID, OperationID: strings.Repeat("d", 32), FromGeneration: "session.json.dsh", Resume: true}
	rotationCtx, end := context.WithTimeout(t.Context(), 5*time.Second)
	defer end()
	if _, err := d.svc.control(rotationCtx, req, "rotate"); err != nil {
		t.Fatal(err)
	}
	rotated := waitMember(t, rotationCtx, d.svc.target(d.id.MembershipID), d.id, func(s MemberStatus) bool {
		return s.Rotation != nil && (s.Rotation.Status == "completed" || s.Rotation.Status == "failed")
	})
	if rotated.Rotation.Status != "completed" || rotated.Rotation.ToGeneration == req.FromGeneration || rotated.Active {
		t.Fatalf("rotation %+v", rotated.Rotation)
	}
}

// Simulate losing the proof response before the native work gate opened.
// The device still has the original body. A second page would double-consume it.
func TestRemoteMemberProofContinuation(t *testing.T) {
	type savedPage struct {
		job  link.Job
		body string
	}
	saved := make(chan savedPage, 1)
	last := make(chan link.Job, 1)
	execute := func(ctx context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
		var zero agent.TurnResult
		var body string
		if !j.Resume {
			reply, err := send(ctx, link.Event{Kind: "page", Call: j.Call})
			if err != nil || reply.Page == nil {
				t.Error("page", err, reply.Failure)
				return zero, ErrRequest
			}
			body = reply.Page.Body
			saved <- savedPage{j, body}
		} else {
			var old savedPage
			select {
			case old = <-saved:
			default:
				return zero, ErrIdentity
			}
			if old.job.ID == j.ID || j.Binding != old.job.Binding || j.Call != old.job.Call || j.Previous != nil {
				t.Error("wrong continuation")
				return zero, ErrIdentity
			}
			body = old.body
		}
		proof, err := send(ctx, link.Event{Kind: "proof", Call: j.Call, Body: body})
		if err != nil || proof.Failure != "" {
			t.Error("proof", err, proof.Failure)
			return zero, ErrIdentity
		}
		if !j.Resume {
			return zero, link.ErrMemberWorkPending
		}
		sent, err := send(ctx, link.Event{Kind: "cli", Args: []string{"send"}, Call: "once", Input: `{"text":"resumed"}`})
		if err != nil || sent.Failure != "" {
			t.Error("send", err, sent.Failure)
			return zero, ErrRequest
		}
		last <- j
		return agent.TurnResult{StopReason: "end_turn"}, nil
	}
	d := newRemoteDM(t, func(p *server.Proxy, key string, scope link.Scope) {
		ts := httptest.NewTLSServer(p)
		t.Cleanup(ts.Close)
		t.Cleanup(connectControlledExecutor(t, ts, p, key, rand.Text(), scope, 1, execute))
	})
	q := d.post(t, "original")
	resumeRemoteWork(t, d, 10*time.Second)
	d.check(t, time.Now(), q, "resumed", 6*time.Second)
	j := <-last
	// Reconstruct the disk image at the crash boundary after Room commit and finish.
	root := t.TempDir()
	dir := filepath.Join(root, "agents", d.id.MembershipID, j.Binding.Generation)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	state, err := d.svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	if err = d.m.store.save(filepath.Join(root, "room.json"), state, maxRoomFileBytes); err != nil {
		t.Fatal(err)
	}
	opts := SessionOptions{MemberIdentity: d.id, StatePath: filepath.Join(filepath.Dir(dir), "session.json")}
	s := d.proxy.Status()
	publication := &memberPublication{Operation: j.ID, ID: link.Digest([]string{j.ID, "once"}), Message: memberMessage{Text: "changed"}}
	v := remoteSession{Started: true, Member: j.Member, Operation: j.ID, Request: link.Digest(j), Host: s.Hello.Host, Device: s.Device, Binding: j.Binding, Tools: link.MemberTools, Instructions: link.Fingerprint(j.Instructions), Publication: publication}
	for _, msg := range []string{"changed", "resumed"} {
		publication.Message.Text = msg
		if err = d.m.store.save(filepath.Join(dir, "remote.json"), v, 128<<10); err != nil {
			t.Fatal(err)
		}
		if err = d.m.reconcileClosedWorker(opts, j.Binding.Generation); (err == nil) != (msg == "resumed") {
			t.Fatal("incorrect settlement", err)
		}
	}
	if got, e := readRemote(dir); e != nil || got.Publication != nil || got.Operation != "" {
		t.Fatal("unsettled", e)
	}
}

func resumeRemoteWork(t *testing.T, d remoteDM, timeout time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()

	stopped := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(s MemberStatus) bool { return !s.Active && s.Agent != nil && s.Agent.TurnNumber >= 1 })
	if stopped.Agent.Turn.EndKind != "member_work_pending" {
		t.Fatal(stopped.Status, stopped.Error, stopped.Agent.Turn.EndKind)
	}
	if stopped.WorkContinuation == nil || stopped.SessionResetRequired {
		t.Fatal("lost continuation")
	}
	if _, err := d.svc.control(ctx, apiRequest{Caller: humanCaller, AgentID: d.id.AgentID, MembershipID: d.id.MembershipID}, "enable"); err != nil {
		t.Fatal(err)
	}
}
