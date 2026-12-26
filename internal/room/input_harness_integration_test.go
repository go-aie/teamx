//go:build integration || e2e

package room

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/mark3labs/mcp-go/mcp"
)

// The test assembly supplies a local transport instead of a WorkerLink device.
// The receiver only gets an execution binding, the restricted page and send.
// Room retains the turn leases, authority, formal result and terminal checkpoint.
type harnessHost struct {
	*sessionHost
	target receiptTarget
	dir    string
}

func (h *harnessHost) PrepareOpen(ctx context.Context) (agent.Launch, error) {
	l, err := h.sessionHost.PrepareOpen(ctx)
	h.dir = l.StateDir
	return agent.Launch{ExecutionBinding: l.ExecutionBinding, StateDir: h.dir}, err
}

func (h *harnessHost) PrepareTurn(ctx context.Context, input agent.Input, c agent.TurnCapabilities) (*agent.PreparedTurn, error) {
	turn, err := h.sessionHost.PrepareTurn(ctx, input, c)
	if err != nil {
		return nil, err
	}
	s := h.input
	h.target = receiptTarget{Member: s.storage.id, Execution: s.execution, Work: s.inputWorkID()}
	if input.UnreadCount == 0 {
		return turn, nil
	}
	turn.RoomPage, err = harnessInbox(ctx, s)
	if err != nil {
		turn.Close()
		return nil, err
	}
	return turn, nil
}

func harnessInbox(ctx context.Context, s *inputSession) (*agent.RoomPage, error) {
	dir, err := s.pendingDirectory(ctx)
	if err != nil {
		return nil, err
	}
	page := &agent.RoomPage{Call: rand.Text()}
	page.Inbox = &agent.RoomInbox{Directory: dir, Call: func(ctx context.Context, name, args string) (agent.PageContent, error) {
		if name != "inbox_read" || page.Confirm != nil {
			return agent.PageContent{}, ErrRequest
		}
		q, err := inputstream.DecodeStreamRead([]byte(args))
		if err != nil {
			return agent.PageContent{}, err
		}
		bound := s.workerStreamPage(page.Call, q)
		content, err := bound.Read(ctx)
		if err == nil {
			page.Confirm = bound.Confirm
		}
		return content, err
	}}
	return page, nil
}

func harnessSend(ctx context.Context, s *inputSession, text string) error {
	if err := s.check(ctx); err != nil {
		return err
	}
	if err := s.confirmationError(); err != nil {
		return err
	}
	_, err := s.service.postMessage(ctx, PostMessage{RoomIdentity: s.storage.id.RoomIdentity, Caller: agentCallerIdentity(s.storage.id), ClientMessageID: rand.Text(), Text: text, ReplyTo: s.startSeq})
	return err
}

// Only this Room-side wiring knows how to reach the current Host. The
// selected factory below has no access to the Room or to any native adapter.
type harnessAssembly struct{ harnessFactory }

func (a harnessAssembly) OpenSession(ctx context.Context, host agent.Host, resume bool) (*agent.Session, error) {
	h := &harnessHost{sessionHost: host.(*sessionHost)}
	f := a.harnessFactory
	f.target = func() receiptTarget { return h.target }
	f.send = func(ctx context.Context, text string) error { return harnessSend(ctx, h.input, text) }
	f.reopen = func(ctx context.Context) error { return reopenHarnessReceipt(ctx, h.input, h.dir) }
	return f.OpenSession(ctx, h, resume)
}

type harnessDriver struct {
	opens, exits atomic.Int32
	frames       chan harnessFrame
	answers      chan harnessReply
	beforeWork   func(context.Context) error
}

type harnessFactory struct {
	*harnessDriver
	target func() receiptTarget
	send   func(context.Context, string) error
	reopen func(context.Context) error
}

func (f harnessFactory) OpenSession(ctx context.Context, host agent.Host, resume bool) (*agent.Session, error) {
	return agent.OpenSession(ctx, f, host, resume)
}

func (harnessFactory) Reference(c agent.Checkpoints, id agent.MemberIdentity, path string) (agent.Reference, bool, error) {
	return agent.SessionReference(c, id, path)
}
func (harnessFactory) CheckResume(string) error             { return errors.ErrUnsupported }
func (harnessFactory) CheckResumeConfig(agent.Launch) error { return errors.ErrUnsupported }
func (harnessFactory) CheckReset(string) error              { return errors.ErrUnsupported }
func (harnessFactory) InspectRuntime(context.Context, agent.Launch) (agent.RuntimeIdentity, error) {
	return agent.RuntimeIdentity{}, errors.ErrUnsupported
}
func (f harnessFactory) Open(_ context.Context, l agent.Launch, resume bool) (agent.Component, error) {
	if resume || f.target == nil || f.send == nil || f.reopen == nil || l.ExecutionBinding.Generation == "" {
		return nil, errors.ErrUnsupported
	}
	f.opens.Add(1)
	return &harnessComponent{harnessFactory: f, binding: l.ExecutionBinding, dir: l.StateDir}, nil
}

type harnessComponent struct {
	harnessFactory
	binding agent.ExecutionBinding
	dir     string
	used    bool
}

func (*harnessComponent) SupportsImages() bool          { return false }
func (c *harnessComponent) Close(context.Context) error { c.exits.Add(1); return nil }

func (c *harnessComponent) begin() (receiptTarget, error) {
	target := c.target()
	if c.used || target.Member != c.binding.MemberIdentity || target.Execution.Generation != c.binding.Generation || target.Execution.Turn == 0 || target.Work == "" {
		return receiptTarget{}, ErrIdentity
	}
	c.used = true
	return target, nil
}

func (c *harnessComponent) RunPage(ctx context.Context, _ []agent.ContentBlock, p *agent.RoomPage) (agent.TurnResult, error) {
	var result agent.TurnResult
	target, err := c.begin()
	if err != nil {
		return result, err
	}
	frame, err := readHarnessPage(ctx, p, target)
	if err != nil {
		return result, err
	}
	answer, lost := c.receive(ctx, frame, c.dir)
	if lost != nil {
		// Join the receiver before rechecking. Even a match cannot
		// release work on the terminated execution.
		if ctx.Err() == nil {
			lost = errors.Join(lost, c.reopen(ctx))
		}
		return result, lost
	}
	if err := confirmHarnessReceipt(ctx, p, c.dir, frame); err != nil {
		return result, err
	}
	if c.beforeWork != nil {
		if err := c.beforeWork(ctx); err != nil {
			return result, err
		}
	}
	if answer != "" {
		err = c.send(ctx, answer)
	}
	return agent.TurnResult{StopReason: "end_turn"}, err
}

func readHarnessPage(ctx context.Context, p *agent.RoomPage, target receiptTarget) (receiverInput, error) {
	var d inputstream.Directory
	if p.Inbox == nil || p.Call == "" || json.Unmarshal([]byte(p.Inbox.Directory), &d) != nil || !onlyRoomPending(d) {
		return receiverInput{}, ErrRequest
	}
	args, err := json.Marshal(inputstream.StreamReadRequest{Stream: d.Streams[0].Ref})
	if err != nil {
		return receiverInput{}, err
	}
	content, err := p.Inbox.Call(ctx, "inbox_read", string(args))
	if err != nil {
		return receiverInput{}, err
	}
	if content.More || content.Body == "" {
		return receiverInput{}, ErrRequest
	}
	target.NativeCall = p.Call
	return receiverInput{Target: target, Result: *mcp.NewToolResultText(content.Body)}, nil

}

// Rebuild the receipt check from the coordinator, without the original
// component, outbound frame or Confirm closure. BindCall reuses the saved
// result. No new bytes are sent to the receiver.
func reopenHarnessReceipt(ctx context.Context, s *inputSession, dir string) error {
	state, err := s.inputState(ctx)
	if err != nil {
		return err
	}
	if len(state.Attempts) != 1 || len(state.Calls) != 1 {
		return ErrIdentity
	}
	a := state.Attempts[0]
	q := a.Request
	if a.Execution != s.execution || a.Kind != "room" || state.Calls[q.ID].Request != q || !a.ReceiptRequired || a.Phase != "awaiting_confirmation" && a.Phase != "settled" {
		return ErrIdentity
	}
	page := s.workerStreamPage(q.ID, inputstream.StreamReadRequest{Stream: q.Stream, Limit: q.Limit})
	content, err := page.Read(ctx)
	if err != nil {
		return err
	}
	target := receiptTarget{s.storage.id, s.execution, s.inputWorkID(), q.ID}
	return confirmHarnessReceipt(ctx, page, dir, receiverInput{Target: target, Result: *mcp.NewToolResultText(content.Body)})
}

func confirmHarnessReceipt(ctx context.Context, p *agent.RoomPage, dir string, in receiverInput) error {
	var r receiverRecord
	if err := readSnapshot(filepath.Join(dir, "receipt.json"), &r, 4096); err != nil {
		return err
	}
	if r.Target != in.Target || r.Target.NativeCall != p.Call || r.Route != (receiptRoute{}) || r.Stage != "accepted" {
		return ErrIdentity
	}
	raw, err := json.Marshal(in.Result.Content)
	if err != nil || inputstream.Digest(raw) != r.Digest {
		return ErrRequest
	}
	return p.Confirm(ctx, r.Target.NativeCall, mcp.GetTextFromContent(in.Result.Content[0]))
}

func (c *harnessComponent) RunPrompt(ctx context.Context, blocks []agent.ContentBlock) (agent.TurnResult, error) {
	if _, err := c.begin(); err != nil {
		return agent.TurnResult{}, err
	}
	// The script knows only the confirmed request in this launch's prompt.
	var work struct {
		Preview []struct{ Text string } `json:"saved_request_preview"`
	}
	if len(blocks) == 0 || json.Unmarshal([]byte(strings.TrimPrefix(blocks[len(blocks)-1].Text, workRecoveryGuide())), &work) != nil || len(work.Preview) != 1 {
		return agent.TurnResult{}, ErrRequest
	}
	answer, ok := strings.CutPrefix(work.Preview[0].Text, "请只回复代号 ")
	if !ok || answer == "" {
		return agent.TurnResult{}, ErrRequest
	}
	return agent.TurnResult{StopReason: "end_turn"}, c.send(ctx, answer)
}

func TestInputReceiptMinimalHarness(t *testing.T) {
	parallelFixtureTest(t)
	t.Run("reopen-store", testReopenedHarnessReceipt)
	for _, mode := range []string{"accepted", "before", "after", "wrong-call", "missing-text", "revoke", "cancel", "late"} {
		t.Run(mode, func(t *testing.T) { runMinimalHarness(t, mode) })
	}
}

// The scheduler cases keep the Room alive across receiver exit. Also
// discard the Room, Store and all per-turn handlers before checking proof.
func testReopenedHarnessReceipt(t *testing.T) {
	state := historyRoom(1, "请只回复代号 "+rand.Text()[:8])
	state.IsDirect = true
	h, s := newUnifiedReaderFixture(t, state, 10*time.Second)
	s = admitContinuationTest(t, h, s, false)
	page, err := harnessInbox(h.ctx, s)
	if err != nil {
		t.Fatal(err)
	}
	frame, err := readHarnessPage(h.ctx, page, receiptTarget{Member: s.storage.id, Execution: s.execution, Work: s.inputWorkID()})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	interruptInputReceiver(t, dir, mustJSON(t, frame), "after")
	s = reopenReceiptTurn(t, h, s)
	if !errors.Is(s.confirmationError(), inputstream.ErrBusy) || h.list(t).Members[0].ReadThrough != 0 {
		t.Fatal("consumed without proof")
	}
	if err := reopenHarnessReceipt(h.ctx, s, dir); err != nil {
		t.Fatal(err)
	}
	rev := h.list(t).Revision
	if err := reopenHarnessReceipt(h.ctx, s, dir); err != nil {
		t.Fatal(err)
	}
	st, err := s.inputState(h.ctx)
	if err != nil || len(st.Attempts) != 1 || !st.Attempts[0].Received || st.Attempts[0].Request.ID != frame.Target.NativeCall || h.list(t).Revision != rev || h.list(t).Members[0].ReadThrough != 1 {
		t.Fatal("wrong settlement", st, err)
	}
}

type harnessFrame struct {
	frame receiverInput
	dir   string
}
type harnessReply struct {
	answer string
	err    error
}

// The test goroutine drives the independent D2 receiver, including its
// process exits. The adapter only observes the answer or a lost response.
func (d *harnessDriver) receive(ctx context.Context, in receiverInput, dir string) (string, error) {
	select {
	case d.frames <- harnessFrame{in, dir}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	select {
	case r := <-d.answers:
		return r.answer, r.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func runMinimalHarness(t *testing.T, mode string) {
	code := rand.Text()[:8]
	request := "请只回复代号 " + code
	state := historyRoom(1, request)
	state.IsDirect = true
	if mode == "late" {
		state.Messages[0].Text = "请保持静默，不要回复。"
	}
	driver := &harnessDriver{frames: make(chan harnessFrame), answers: make(chan harnessReply, 1)}
	confirmed, cancelled, exit := make(chan struct{}), make(chan struct{}), make(chan struct{})
	release := sync.OnceFunc(func() { close(exit) })
	defer release()
	signal := sync.OnceFunc(func() { close(confirmed) })
	if mode == "revoke" || mode == "cancel" || mode == "late" {
		driver.beforeWork = func(ctx context.Context) error {
			signal()
			if mode == "cancel" {
				<-ctx.Done()
				close(cancelled)
			}
			<-exit
			return ctx.Err()
		}
	}
	resources := newExecutionResources(executionResourceLimits{Sessions: 1})
	f := continuationSchedulerState(t, state, func(f *continuationSchedulerFixture, m *MemberAgent, b *dshBackend) {
		continuationRecoveryConfig(f, m, b)
		m.SessionMaxTurns = 1
		b.isDirect, f.svc.isDirect = true, true
		b.open, b.factory = nil, harnessAssembly{harnessFactory{harnessDriver: driver}}
		b.profile.managedModel = true // No provider credential for the in-process script.
		b.ownerUserID, b.executionResources = b.access.space.OwnerUserID, resources
	})
	ctx := f.h.ctx
	receive := func() harnessFrame {
		select {
		case v := <-driver.frames:
			return v
		case <-ctx.Done():
			t.Fatal("no active read", inspectMember(t, context.Background(), f.addr, f.id))
			return harnessFrame{}
		}
	}
	first := receive()
	active, ok := f.h.store.activeSessions.Load(f.id)
	if !ok {
		t.Fatal("missing active execution")
	}
	s := active.(*dshSession).input
	st, err := s.inputState(ctx)
	if err != nil || len(st.Attempts) != 1 || len(st.Calls) != 1 ||
		st.Attempts[0].Request.ID != first.frame.Target.NativeCall || st.Attempts[0].Received ||
		st.Attempts[0].Phase != "awaiting_confirmation" || f.h.list(t).Members[0].ReadThrough != 0 {
		t.Fatal("expected one pending page", st, err)
	}
	original := st.Attempts[0]
	if err := harnessSend(ctx, s, "premature"); !errors.Is(err, inputstream.ErrBusy) {
		t.Fatal("pending delivery did not block work", err)
	}
	driver.deliver(t, first, mode, code)
	if mode == "cancel" || mode == "revoke" || mode == "late" {
		select {
		case <-confirmed:
		case <-ctx.Done():
			t.Fatal("no confirmation")
		}
		if f.h.list(t).Members[0].ReadThrough != 1 {
			t.Fatal("action before confirmation")
		}
		if mode == "late" {
			roomCall[PostReceipt](t, f.h, f.h.post(humanCaller, "late", request))
			list := f.h.list(t)
			if list.Members[0].ReadThrough != 1 || list.Members[0].UnreadCount != 1 || !inspectMember(t, ctx, f.addr, f.id).Active {
				t.Fatal("late input did not remain unread", list)
			}
		} else if mode == "revoke" {
			active.(*dshSession).revoke()
		} else {
			status := inspectMember(t, ctx, f.addr, f.id)
			controlMember(t, f.h, f.addr, f.id, "pause", *status.Notification, false, true)
			select {
			case <-cancelled:
			case <-ctx.Done():
				t.Fatal("cancel not delivered")
			}
			if !inspectMember(t, ctx, f.addr, f.id).Active || driver.exits.Load() != 0 {
				t.Fatal("cancel treated as exit")
			}
			if free, err := resources.acquireSession("other", "other"); !errors.Is(err, ErrBusy) {
				if free != nil {
					free()
				}
				t.Fatal("capacity not held until exit", err)
			}
		}
		release()
	}
	through := uint64(1)
	if mode == "late" {
		second := receive()
		if second.frame.Target.Execution.Turn != 2 || second.frame.Target.Work == first.frame.Target.Work || second.frame.Target.NativeCall == first.frame.Target.NativeCall || f.h.list(t).Members[0].ReadThrough != 1 {
			t.Fatal("late input used original execution")
		}
		driver.deliver(t, second, "accepted", code)
		through = 2
	}
	done := f.settled(t, through)
	w := f.savedWork(t)
	if w.Closure == nil && (len(w.Pages) != 1 || w.Pages[0].ID != original.ID || w.WorkID != first.frame.Target.Work) {
		t.Fatal("original page lost", w)
	}
	switch mode {
	case "before", "wrong-call", "missing-text":
		list := f.h.list(t)
		if w.Closure != nil || w.Pages[0].Evidence != nil || !errors.Is(f.svc.checkSessionRecovery(f.id), inputstream.ErrBusy) ||
			list.Members[0].ReadThrough != 0 || list.LatestSeq != 1 || done.Agent.Turn.Status != "failed" {
			t.Fatal("unverified input released", w, done)
		}
	case "revoke", "cancel":
		if f.h.list(t).LatestSeq != 1 || w.Closure != nil || w.Pages[0].Evidence == nil ||
			mode == "revoke" && (done.Agent.Turn.Status != "failed" || !strings.Contains(done.Agent.Turn.Error, ErrClosing.Error())) ||
			mode == "cancel" && (done.Agent.Turn.Status != "interrupted" || done.Agent.Turn.EndKind != "cancelled") {
			t.Fatal("invalid operation result", done.Agent.Turn)
		}
	case "after", "accepted", "late":
		if mode == "after" {
			if w.Closure != nil || done.Agent.Turn.Status != "failed" || !strings.Contains(done.Agent.Turn.Error, context.DeadlineExceeded.Error()) || f.h.list(t).LatestSeq != 1 {
				t.Fatal("lost receipt reply released work", w)
			}
			e := w.Pages[0].Evidence
			if e == nil || !e.Received || e.Proof != original.Proof() || e.ResultDigest != original.ResultDigest || f.h.list(t).Members[0].ReadThrough != 1 {
				t.Fatal("wrong evidence", w)
			}
			f.advanceToWorkRetry(t, done)
			done = f.settled(t, 2)
		}
		if done.WorkContinuation != nil || mode != "accepted" && (done.Rotation == nil || done.Rotation.Status != "completed" || driver.opens.Load() != 2 || driver.exits.Load() != 1 || s.check(ctx) == nil) {
			t.Fatal("old execution still usable", done)
		}
		if mode == "after" {
			closed := f.savedWork(t)
			if closed.WorkID != w.WorkID || closed.CurrentExecution.Generation == w.CurrentExecution.Generation ||
				closed.AutoResumeAttempts != 1 || closed.Origin.Execution != original.Execution || closed.CurrentExecution.Turn != 2 {
				t.Fatal("wrong continuation", closed)
			}
			current, ok, err := s.storage.repository.CurrentState()
			if err != nil || !ok || current.Execution != closed.CurrentExecution || len(current.Calls) != 0 || len(current.Attempts) != 0 {
				t.Fatal("repeated delivery", current, err)
			}
		}
		checkHarnessPublication(t, f, original, code, through)
	}
	terminal := f.savedWork(t)
	if err := f.h.rt.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.h.rt = nil
	if !reflect.DeepEqual(f.savedWork(t), terminal) {
		t.Fatal("shutdown changed Work")
	}
	if driver.opens.Load() != int32(done.Agent.TurnNumber) || driver.opens.Load() != driver.exits.Load() || resources.sessions != 0 {
		t.Fatal("session leak")
	}
	t.Logf("opens=%d exits=%d work=%s call=%s turn=%s", driver.opens.Load(), driver.exits.Load(), w.WorkID, original.Request.ID, done.Agent.Turn.Status)
}

func (driver *harnessDriver) deliver(t *testing.T, first harnessFrame, mode, code string) {
	t.Helper()
	wire := mustJSON(t, first.frame)
	switch mode {
	case "before", "after":
		driver.answers <- harnessReply{err: interruptInputReceiver(t, first.dir, wire, mode)}
	case "wrong-call", "missing-text":
		_, answer := runInputReceiver(t, first.dir, wire, "accept", func(in *receiverInput) {
			if mode == "wrong-call" {
				in.Target.NativeCall = rand.Text()
			} else {
				in.Result.Content[0] = mcp.NewTextContent(strings.Replace(mcp.GetTextFromContent(in.Result.Content[0]), code, "", 1))
			}
		})
		driver.answers <- harnessReply{answer: answer}
	default:
		_, answer := runInputReceiver(t, first.dir, wire, "accept", nil)
		driver.answers <- harnessReply{answer: answer}
	}
}

func checkHarnessPublication(t *testing.T, f *continuationSchedulerFixture, original inputstream.ReadAttempt, code string, through uint64) {
	t.Helper()
	closed := f.savedWork(t)
	if closed.Closure == nil || closed.Closure.EndKind != "end_turn" || closed.Closure.Execution != closed.CurrentExecution {
		t.Fatal("unfinished work", closed)
	}
	room, err := f.h.store.LoadRoom()
	if err != nil || room.LatestSeq != through+1 || room.Members[0].ReadThrough != through ||
		through == 1 && room.ReadProofs[f.id.MembershipID].Confirmation.ReadReceipt != original.Proof() ||
		room.Messages[through].Text != code || room.Messages[through].ReplyTo != through || room.Messages[through].AuthorMembershipID != f.id.MembershipID {
		t.Fatal("publication", room.Messages, err)
	}
}
