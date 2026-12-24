//go:build e2e && (darwin || linux)

package room

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/persistence"
)

func probeTurn(t *testing.T, s *inputSession) *remoteTurn {
	b := agent.ExecutionBinding{UserID: humanCaller.ID, SpaceID: "isolated", MemberIdentity: s.storage.id, Generation: s.execution.Generation}
	// readRemote resolves a pending publication against this Room's published segments.
	dir := filepath.Join(s.storage.store.dir, "agents", b.MembershipID, b.Generation)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	s.roomThrough = s.startSeq
	c := &remoteComponent{
		remoteFactory: remoteFactory{member: b.MemberIdentity, input: func() *inputSession { return s }},
		state:         remoteSession{Binding: b, Member: link.MemberOwner(b), Operation: rand.Text(), Request: link.Digest(b), Device: link.Fingerprint("probe"), Host: "probe", Tools: link.MemberTools},
		l:             agent.Launch{StateDir: dir}, writer: persistence.NewWriter(persistence.DefaultOperations()),
	}
	return &remoteTurn{remoteComponent: c, page: s.workerPage()}
}

func (p *claudeProbe) receive(t *testing.T, r *remoteTurn, interrupt bool) {
	if len(p.pages) == 0 {
		// Preserve the original synthetic Room and native records on failure.
		// Neither the gateway configuration nor its credentials belong here.
		room := r.input().storage.store.dir
		t.Cleanup(func() {
			if !t.Failed() {
				return
			}
			dir, err := os.MkdirTemp("", "teamx-a8a-unsettled-")
			if err != nil {
				t.Error(err)
				return
			}
			t.Log("A8a failure evidence", dir)
			if err := errors.Join(os.CopyFS(filepath.Join(dir, "room"), os.DirFS(room)),
				os.CopyFS(filepath.Join(dir, "projects"), os.DirFS(filepath.Join(p.home, "config", "projects")))); err != nil {
				t.Error(err)
			}
		})
	}
	ctx := t.Context()
	call := r.page.Call
	v, err := r.handle(ctx, link.Event{Kind: "page", Operation: r.state.Operation, Call: call})
	if err != nil || v.Page == nil {
		t.Fatal("read", err)
	}
	page := probePage{UUID: probeUUID(), Call: call, Body: v.Page.Body}
	p.pages = append(p.pages, page)
	if err := r.writer.Save(filepath.Join(r.l.StateDir, "native.json"), probeDelivery{p.sid, r.state.Operation, p.pages}, 1<<20); err != nil {
		t.Fatal(err)
	}
	p.run(t, probeStep{prompt: page.Body, uuid: page.UUID, interrupt: interrupt})
}

func (p *claudeProbe) confirm(ctx context.Context, r *remoteTurn) error {
	body, err := p.proof()
	if err != nil {
		return err
	}
	_, err = r.handle(ctx, link.Event{Kind: "proof", Operation: r.state.Operation, Call: p.pages[len(p.pages)-1].Call, Body: body})
	return err
}

func (p *claudeProbe) allowed(ctx context.Context, r *remoteTurn, current agent.ExecutionBinding) error {
	if len(p.pages) == 0 || current != r.state.Binding || !r.confirmed || r.more || r.state.Page == nil || !r.state.Page.Confirmed || r.state.Page.Call != p.pages[len(p.pages)-1].Call {
		return ErrIdentity
	}
	body, err := p.proof()
	if err != nil || link.Fingerprint(body) != r.state.Page.Body {
		return ErrIdentity
	}
	s := r.input()
	if s.storage.id != current.MemberIdentity || s.execution.Generation != current.Generation {
		return ErrIdentity
	}
	if err := s.check(ctx); err != nil {
		return err
	}
	return s.confirmationError()
}

// One launch per confirmed page, even across a lost reply. Never remove
// the marker to obtain a successful retry.
func (p *claudeProbe) release(ctx context.Context, r *remoteTurn, current agent.ExecutionBinding) error {
	if err := p.allowed(ctx, r, current); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(r.l.StateDir, "released-"+r.state.Page.Call), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	return errors.Join(json.NewEncoder(f).Encode(r.state.Operation), f.Sync(), f.Close())
}

func TestClaudeProbePairs(t *testing.T) {
	key := claudeProbeKey(t)
	for i := 1; i <= 3; i++ {
		code, marker := rand.Text()[:8], rand.Text()[:8]
		modes := []string{"native", "room"}
		if i%2 == 0 {
			slices.Reverse(modes)
		}
		for _, mode := range modes {
			t.Run(fmt.Sprintf("%d-%s", i, mode), func(t *testing.T) {
				p := newClaudeProbe(t)
				var h *roomHarness
				var s *inputSession
				for index, q := range []string{"记住代号 " + code + "，只回复代号。", "之前的代号是什么？只回复代号。", "调用一次 read_marker，只回复工具返回的标识。"} {
					start := time.Now()
					step := probeStep{prompt: q, key: key}
					want := code
					if index == 2 {
						want = marker
						step.tool = "read_marker"
						step.invoke = func(_ context.Context, args []byte) (string, error) {
							if string(args) != "{}" {
								return "", ErrRequest
							}
							return marker, nil
						}
					}
					if mode == "room" {
						if index == 0 {
							h, s = newUnifiedReaderFixture(t, historyRoom(1, q), 4*time.Minute)
						} else {
							roomCall[PostReceipt](t, h, h.post(humanCaller, rand.Text(), q))
							s = nextHistoryTurn(t, h, s)
						}
						r := probeTurn(t, s)
						p.receive(t, r, false)
						if err := p.confirm(h.ctx, r); err != nil {
							t.Fatal("proof", err)
						}
						step.prompt = "Answer the latest Room request."
						step.authorize = func(ctx context.Context) error { return p.allowed(ctx, r, r.state.Binding) }
						if err := p.release(h.ctx, r, r.state.Binding); err != nil {
							t.Fatal("work", err)
						}
						if n := h.list(t).Members[0].ReadThrough; n != uint64(index+1) {
							t.Fatal("cursor", n)
						}
					}
					if p.run(t, step) != want {
						t.Fatal("answer mismatch")
					}
					if s != nil {
						if err := finishContinuationTest(h, s, "completed"); err != nil {
							t.Fatal(err)
						}
					}
					t.Log("round", index+1, "elapsed", time.Since(start).Round(time.Millisecond))
					if index == 2 {
						p.checkMarker(t, marker)
					}
				}
			})
		}
	}
}

// Reopen the original Room and the stored operation. Rebuild only the
// confirmation callback. No second Read or CLI delivery is allowed.
func (p *claudeProbe) reopen(t *testing.T, h *roomHarness, r *remoteTurn) *remoteTurn {
	t.Helper()
	old := r.input()
	h.reload(t, true)
	state, err := readRemote(r.l.StateDir)
	if err != nil || state.Operation != r.state.Operation || state.Binding != r.state.Binding || state.Page == nil || *state.Page != *r.state.Page {
		t.Fatal("operation mismatch", err)
	}
	var delivery probeDelivery
	if err = persistence.ReadJSON(filepath.Join(r.l.StateDir, "native.json"), &delivery, 1<<20); err != nil || delivery.Session != p.sid || delivery.Operation != state.Operation || len(delivery.Pages) == 0 || delivery.Pages[len(delivery.Pages)-1].Call != state.Page.Call {
		t.Fatal("wrong native delivery", err)
	}
	p.pages = delivery.Pages
	old.service.store, old.service.room = h.store, h.addr
	storage, err := h.store.openPlatformInputStorage(state.Binding.MemberIdentity, storageAdapters())
	if err != nil {
		t.Fatal(err)
	}
	s, err := newInputSession(h.ctx, old.service, storage, state.Binding.Generation, old.execution.Turn, false, old.validate)
	if err != nil {
		t.Fatal(err)
	}
	saved := state.Page
	original, err := s.readWorkerPage(h.ctx, saved.Call)
	if err != nil || link.Fingerprint(original.Body) != saved.Body || original.More != saved.More {
		t.Fatal("changed saved page", err)
	}
	r.state = state
	r.input = func() *inputSession { return s }
	page := &agent.RoomPage{Call: saved.Call, Confirm: func(ctx context.Context, id, body string) error {
		if id != saved.Call || body != original.Body {
			return ErrIdentity
		}
		digest, e := inputBodyDigest([]byte(body))
		if e != nil {
			return e
		}
		return s.receiveGroupBodies(ctx, id, []string{digest})
	}}
	return &remoteTurn{remoteComponent: r.remoteComponent, requested: true, more: saved.More, page: page}
}

func TestClaudeProbeReceipts(t *testing.T) {
	p := newClaudeProbe(t)
	h, s := unifiedReaderFixtureWithTimeout(t, 21, time.Minute)
	r := probeTurn(t, s)
	p.receive(t, r, true)
	early := func() {
		_, err := r.handle(h.ctx, link.Event{Operation: r.state.Operation, Kind: "cli", Call: "early", Args: []string{"send"}, Input: `{"text":"too early"}`})
		if !errors.Is(err, ErrIdentity) || p.allowed(h.ctx, r, r.state.Binding) == nil || h.list(t).LatestSeq != 21 {
			t.Fatal("work before final proof", err)
		}
	}
	early()
	r = p.reopen(t, h, r)
	original := p.pages[0]
	sid := p.sid
	p.sid = probeUUID()
	if p.confirm(h.ctx, r) == nil {
		t.Fatal("wrong session accepted")
	}
	p.sid = sid
	p.pages[0].UUID = probeUUID()
	if p.confirm(h.ctx, r) == nil {
		t.Fatal("wrong native message accepted")
	}
	p.pages[0] = original
	p.pages[0].Call = rand.Text()
	if p.confirm(h.ctx, r) == nil {
		t.Fatal("wrong call accepted")
	}
	p.pages[0] = original
	if _, err := r.handle(h.ctx, link.Event{Operation: r.state.Operation, Kind: "proof", Call: original.Call, Body: original.Body[:len(original.Body)-1]}); err == nil || h.list(t).Members[0].ReadThrough != 0 {
		t.Fatal("invalid proof consumed input")
	}
	if err := p.confirm(h.ctx, r); err != nil || !r.more || h.list(t).Members[0].ReadThrough != 20 {
		t.Fatal("first page", err)
	}
	early()
	r = probeTurn(t, r.input())
	p.receive(t, r, false)
	early()
	slices.Reverse(p.pages)
	if _, err := p.proof(); err == nil {
		t.Fatal("reordered pages accepted")
	}
	slices.Reverse(p.pages)
	if err := p.confirm(h.ctx, r); err != nil || r.more || h.list(t).Members[0].ReadThrough != 21 {
		t.Fatal("final page", err)
	}
	// Discard the successful response and the live turn, then prove the
	// identical page again from disk, without advancing twice.
	r = p.reopen(t, h, r)
	early()
	if err := p.confirm(h.ctx, r); err != nil || h.list(t).Members[0].ReadThrough != 21 {
		t.Fatal("lost confirmation", err)
	}
	b := r.state.Binding
	if err := p.allowed(h.ctx, r, b); err != nil {
		t.Fatal(err)
	}
	for _, field := range []*string{&b.UserID, &b.SpaceID, &b.MembershipID, &b.Generation} {
		old := *field
		*field = rand.Text()
		if p.allowed(h.ctx, r, b) == nil {
			t.Fatal("changed binding accepted")
		}
		*field = old
	}
	ctx, cancel := context.WithCancel(h.ctx)
	cancel()
	if p.allowed(ctx, r, b) == nil {
		t.Fatal("canceled work admitted")
	}
	r.input().validate = func(context.Context) error { return link.ErrAuthorization }
	if !errors.Is(p.allowed(h.ctx, r, b), link.ErrAuthorization) {
		t.Fatal("revoked work admitted")
	}
	t.Log("before readback=0 first=20 lost proof=21 replay=21 sends=0")
}

func TestClaudeProbeInterruptedSend(t *testing.T) {
	key := claudeProbeKey(t)
	for _, phase := range []string{"work", "published"} {
		t.Run(phase, func(t *testing.T) {
			p := newClaudeProbe(t)
			code := rand.Text()[:8]
			state := historyRoom(21, "本条无需回复。")
			state.InputLog = &roomLogRoot{Version: 1}
			state.Members[0].Runner = groupRunner("A", link.Fingerprint("probe"), "probe")
			state.Messages[0].Text = "本批代号为 " + code + "。"
			state.Messages[20].Text = "调用一次 send，正文只发本批第一条消息中的代号。"
			h := newRoomHarnessWithTimeout(t, state, nil, 2*time.Minute)
			id := h.memberID("A", "generation-A")
			a := AgentSnapshot{Version: formatVersion, MemberIdentity: id, InputStateRef: "input-state.json", TurnNumber: 1, Turn: &TurnRecord{Number: 1, Status: "running", SnapshotSeq: state.LatestSeq}}
			if err := h.store.SaveAgent(a); err != nil {
				t.Fatal(err)
			}
			svc := &service{unifiedInputs: true, inputAdapters: storageAdapters(), store: h.store, info: ServiceInfo{RoomIdentity: h.id, ServiceEpoch: "fixture"}, room: h.addr}
			storage, err := h.store.openPlatformInputStorage(id, svc.inputAdapters)
			if err != nil {
				t.Fatal(err)
			}
			s, err := newInputSession(h.ctx, svc, storage, "fixture-session", 1, false, func(ctx context.Context) error { return ctx.Err() })
			if err != nil {
				t.Fatal(err)
			}
			var r *remoteTurn
			for i := 0; i < 2; i++ {
				r = probeTurn(t, s)
				p.receive(t, r, false)
				if err = p.confirm(h.ctx, r); err != nil || r.more != (i == 0) {
					t.Fatal("proof", err)
				}
			}
			b := r.state.Binding
			authorize := func(ctx context.Context) error { return p.allowed(ctx, r, b) }
			if err = p.release(h.ctx, r, b); err != nil {
				t.Fatal(err)
			}
			start := time.Now()
			intentPath := filepath.Join(r.l.StateDir, "attempt.json")
			invoke := func(ctx context.Context, args []byte) (string, error) {
				var q memberMessage
				if json.Unmarshal(args, &q) != nil || q != (memberMessage{Text: code}) {
					return "", ErrRequest
				}
				call, e := p.pendingSend(ctx, q.Text)
				if e != nil {
					return "", e
				}
				if _, e = p.pendingSend(ctx, q.Text+"wrong"); !errors.Is(e, ErrIdentity) {
					return "", errors.New("accepted wrong tool arguments")
				}
				if e = authorize(ctx); e != nil {
					return "", e
				}
				op := r.state.Operation
				intent := memberPublication{ID: link.Digest([]string{op, call}), Operation: op, Message: q}
				if e = r.writer.Save(intentPath, intent, 4096); e != nil {
					return "", e
				}
				t.Log("operation", op, "tool_use", call)
				if phase == "work" {
					return "", nil
				}
				_, e = r.handle(ctx, link.Event{Operation: op, Kind: "cli", Call: call, Args: []string{"send"}, Input: string(args)})
				if e == nil {
					t.Log("published", time.Since(start).Round(time.Millisecond))
				}
				return "", e
			}
			p.run(t, probeStep{prompt: "Answer the latest Room request.", tool: "send", key: key, authorize: authorize, invoke: invoke, interrupt: true})
			if !errors.Is(p.release(h.ctx, r, b), os.ErrExist) {
				t.Fatal("released page admitted twice")
			}
			h.reload(t, true)
			var intent memberPublication
			if err := persistence.ReadJSON(intentPath, &intent, 4096); err != nil {
				t.Fatal(err)
			}
			saved, err := readRemote(r.l.StateDir)
			if err != nil || saved.Publication != nil || saved.Operation != intent.Operation || saved.Binding != b || saved.Page == nil || !saved.Page.Confirmed {
				t.Fatal("missing original operation", err)
			}
			call, err := p.pendingSend(h.ctx, intent.Message.Text)
			if err != nil || intent.ID != link.Digest([]string{saved.Operation, call}) {
				t.Fatal("changed native call", err)
			}
			snapshot, err := h.store.LoadRoom()
			wrong := intent
			wrong.ID = link.Digest([]string{saved.Operation, "another-call"})
			if wrong.committed(snapshot, id) {
				t.Fatal("another call claimed the publication")
			}
			published := phase == "published"
			wantSeq := uint64(21)
			if published {
				wantSeq++
			}
			if err != nil || intent.Operation == "" || intent.committed(snapshot, id) != published || snapshot.Members[0].ReadThrough != 21 || snapshot.LatestSeq != wantSeq {
				t.Fatal("lost operation or publication", err)
			}
			t.Log("reopened", snapshot.LatestSeq, "cursor", snapshot.Members[0].ReadThrough, "committed", published)
		})
	}
}
