package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

func collaborationFixture(t *testing.T, public int, timeout ...time.Duration) (*roomHarness, *inputSession) {
	t.Helper()
	return collaborationHistoryFixture(t, historyRoom(public, "public discussion"), timeout...)
}

func collaborationHistoryFixture(t *testing.T, state RoomSnapshot, timeout ...time.Duration) (*roomHarness, *inputSession) {
	t.Helper()
	state.Version = collaborationRoomVersion
	state.InputLog = &roomLogRoot{Version: 1}
	state.Members[0].Participation = ParticipationWorker
	for _, name := range []string{"B", "lead"} {
		p := ParticipationWorker
		if name == "lead" {
			p = ParticipationLead
		}
		state.Members = append(state.Members, MemberState{AgentID: name, MembershipID: "generation-" + name, Runner: state.Members[0].Runner, Participation: p})
	}
	budget := 10 * time.Second
	if len(timeout) > 0 {
		budget = timeout[0]
	}
	h := newRoomHarnessWithTimeout(t, state, nil, budget)
	id := h.memberID("A", "generation-A")
	a := AgentSnapshot{Version: formatVersion, MemberIdentity: id, InputStateRef: "input-state.json", TurnNumber: 1, Turn: &TurnRecord{Number: 1, Status: "running", SnapshotSeq: state.LatestSeq}}
	if err := h.store.SaveAgent(a); err != nil {
		t.Fatal(err)
	}
	svc := &service{unifiedInputs: true, inputAdapters: storageAdapters(), store: h.store, info: ServiceInfo{RoomIdentity: h.id, ServiceEpoch: "fixture"}, room: h.addr}
	return h, collaborationSession(t, h, svc, id)
}

func collaborationSession(t *testing.T, h *roomHarness, svc *service, id MemberIdentity) *inputSession {
	t.Helper()
	svc.room, svc.store = h.addr, h.store
	p, err := h.store.openPlatformInputStorage(id, storageAdapters())
	if err != nil {
		t.Fatal(err)
	}
	s, err := newInputSession(h.ctx, svc, p, "fixture-session", 1, false, func(ctx context.Context) error { return ctx.Err() })
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func directedRequest(h *roomHarness, caller Caller, id, text, target string) AppendDirectedMessage {
	return AppendDirectedMessage{RoomIdentity: h.id, Caller: caller, ClientMessageID: id, Text: text, Directed: RoomDirected{Category: "message", Targets: []string{target}, SourceRef: "assignment/original"}}
}

func TestCollaborationDirectedFormalDeliveryAndProofRecovery(t *testing.T) {
	h, s := collaborationFixture(t, 2)
	id := s.storage.id
	req := directedRequest(h, agentCaller("B", "generation-B"), "handoff", "private handoff", "generation-A")
	receipt := roomCall[PostReceipt](t, h, req)
	foreign := directedRequest(h, humanCaller, "other-task", "B only", "generation-B")
	roomCall[PostReceipt](t, h, foreign)
	counts := h.list(t)
	if counts.Members[0].UnreadCount != 1 || counts.Members[1].UnreadCount != 1 || counts.Members[2].UnreadCount != 2 {
		t.Fatal(counts)
	}
	c, err := s.catalog(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	dir, _, err := c.Directory()
	if err != nil || len(dir.Streams) != 1 || dir.Streams[0].Pending != 1 || !strings.Contains(dir.Streams[0].Hint, "定向协作") || strings.Contains(dir.Streams[0].Hint, "人类") {
		t.Fatal(dir, err)
	}
	// Output is produced, but the framework's durable result receipt is lost.
	readInputStream(t, s, "directed-page", roomStreamRef(id), 20, false)
	state, err := s.storage.repository.State(s.execution)
	if err != nil || len(state.Attempts) != 1 {
		t.Fatal(state, err)
	}
	page := state.Attempts[0]
	if len(page.Entries) != 1 || page.Entries[0].Seq != receipt.Seq || page.Through != 4 || h.list(t).Members[0].ReadThrough != 0 {
		t.Fatal(page)
	}
	// Pause/resume is execution state, not historical eligibility. A fresh public
	// message and service restart cannot change this already delivered scan.
	roomCall[PostReceipt](t, h, h.post(humanCaller, "late-public", "additional public discussion"))
	if err := h.store.saveScheduling(memberScheduling{Version: formatVersion, MemberIdentity: id, Enabled: false}); err != nil {
		t.Fatal(err)
	}
	h.reload(t, true)
	native := roomCall[ReadConfirmation](t, h, ConfirmInputRead{MemberIdentity: id, Attempt: page})
	if native.ReadThrough != 4 || native.UnreadCount != 0 {
		t.Fatal(native)
	}
	h.reload(t, true)
	s = collaborationSession(t, h, s.service, id)
	view := readInputStream(t, s, "directed-page", roomStreamRef(id), 20, true)
	encoded, _ := json.Marshal(view)
	if len(view.Entries) != 1 || !bytes.Contains(encoded, []byte("private handoff")) || !bytes.Contains(encoded, []byte(`"id":"B"`)) || !bytes.Contains(encoded, []byte(`"directed"`)) {
		t.Fatal(string(encoded))
	}
	if again := roomCall[PostReceipt](t, h, req); again != receipt {
		t.Fatal("retry appended", again, receipt)
	}
	raw, err := s.historyCall(h.ctx, "body", "history_read", json.RawMessage(`{"stream_ref":"`+roomStreamRef(id)+`"}`))
	if err != nil || bytes.Contains(raw, []byte("B only")) || !bytes.Contains(raw, []byte("public discussion")) || !bytes.Contains(raw, []byte("private handoff")) {
		t.Fatal(string(raw), err)
	}
	before := h.list(t).Members[0].ReadThrough
	if before != 4 {
		t.Fatal("History consumed", before)
	}
	// The real body DTO retains context without exposing routing identities.
	if bytes.Contains(encoded, []byte("target_memberships")) {
		t.Fatal(string(encoded))
	}

}

func TestCollaborationHistoryPreviewAndSendBoundaries(t *testing.T) {
	h, s := collaborationFixture(t, 2)
	a, b, lead := agentCaller("A", "generation-A"), agentCaller("B", "generation-B"), agentCaller("lead", "generation-lead")
	req := directedRequest(h, b, "private", "only A and B", "generation-A")
	receipt := roomCall[PostReceipt](t, h, req)
	roomCall[PostReceipt](t, h, directedRequest(h, humanCaller, "human-target", "human update", "generation-A"))
	for i := range 25 {
		roomCall[PostReceipt](t, h, h.post(humanCaller, string(rune('a'+i)), "new public discussion"))
	}
	for _, tc := range []struct {
		caller  Caller
		private bool
	}{{a, true}, {b, true}, {lead, false}, {humanCaller, true}} {
		page := roomCall[ReadPage](t, h, ReadMessages{RoomIdentity: h.id, Caller: tc.caller, Mode: ReadAll})
		found := false
		for _, m := range page.Messages {
			if m.Seq == receipt.Seq {
				found = true
			}
		}
		if found != tc.private {
			t.Fatal(tc, page)
		}
	}
	preview := roomCall[ReadPage](t, h, ReadMessages{RoomIdentity: h.id, Caller: a, Mode: ReadLatest, Latest: 2, SubscriptionPreview: true})
	if len(preview.Messages) != 2 || preview.Messages[0].Seq != receipt.Seq || preview.ScannedThrough != 29 {
		t.Fatal(preview)
	}
	for _, m := range preview.Messages {
		if m.ordinary() {
			t.Fatal("public text in worker preview", m)
		}
	}
	roomError[PostReceipt](t, h, h.post(a, "public-worker", "worker cannot publish"), ErrIdentity)
	bypass := h.post(a, "outbox-bypass", "worker cannot publish")
	bypass.FollowupNotice = true
	roomError[PostReceipt](t, h, bypass, ErrIdentity)
	roomCall[PostReceipt](t, h, h.post(lead, "lead-summary", "public summary"))
	roomError[MemberInfo](t, h, RemoveMember{MemberIdentity: s.storage.id}, ErrConflict)
	roomError[MemberInfo](t, h, AddMember{MemberIdentity: h.memberID("C", "generation-C"), Runner: RunnerConfig{Kind: "dsh", Profile: "fixture-ignore"}, Target: h.target}, ErrConflict)
	// The history directory's metadata index must apply author and target checks
	// before selecting records, including when the body is not decoded yet.
	raw, err := s.historyCall(h.ctx, "history", "history_read", json.RawMessage(`{"stream_ref":"`+roomStreamRef(s.storage.id)+`","limit":100}`))
	if err != nil || !bytes.Contains(raw, []byte("only A and B")) {
		t.Fatal(string(raw), err)
	}
	hidden := directedRequest(h, b, "B-self", "B private", "generation-B")
	private := roomCall[PostReceipt](t, h, hidden)
	guessed := directedRequest(h, a, "guess", "guess reference", "generation-B")
	guessed.ReplyTo = private.Seq
	roomError[PostReceipt](t, h, guessed, ErrIdentity)
	leadID := h.memberID("lead", "generation-lead")
	if err := h.store.SaveAgent(AgentSnapshot{Version: formatVersion, MemberIdentity: leadID, InputStateRef: "input-state.json", TurnNumber: 1, Turn: &TurnRecord{Number: 1, Status: "running", SnapshotSeq: h.list(t).LatestSeq}}); err != nil {
		t.Fatal(err)
	}
	leadSession := collaborationSession(t, h, s.service, leadID)
	leaderHistory, err := leadSession.historyCall(h.ctx, "leader-history", "history_read", json.RawMessage(`{"stream_ref":"`+roomStreamRef(leadID)+`","limit":100}`))
	if err != nil || bytes.Contains(leaderHistory, []byte("only A and B")) || bytes.Contains(leaderHistory, []byte("human update")) || bytes.Contains(leaderHistory, []byte("B private")) {
		t.Fatal(string(leaderHistory), err)
	}
	// Human directed input is pending for A but is excluded from running checks.
	access, _, _ := accessFixture(t)
	token, revoke, err := access.issueInputBinding(s)
	if err != nil {
		t.Fatal(err)
	}
	defer revoke()
	if update := queryRunningInput(t, access, token, "0"); update.Status != "unchanged" {
		t.Fatal(update)
	}
}

func TestCollaborationDirectedPublicationValidationAndClear(t *testing.T) {
	h, s := collaborationFixture(t, 0)
	req := directedRequest(h, humanCaller, "stable", "saved once", "generation-A")
	receipt := roomCall[PostReceipt](t, h, req)
	for _, mutate := range []func(*AppendDirectedMessage){
		func(q *AppendDirectedMessage) { q.Text = "changed" },
		func(q *AppendDirectedMessage) { q.Directed.Targets = []string{"generation-B"} },
		func(q *AppendDirectedMessage) { q.Directed.SourceRef = "assignment/new" },
		func(q *AppendDirectedMessage) { q.ReplyTo = 1 },
	} {
		changed := req
		changed.Directed = cloneRoomDirected(req.Directed)
		mutate(&changed)
		roomError[PostReceipt](t, h, changed, ErrConflict)
	}
	for _, mutate := range []func(*AppendDirectedMessage){
		func(q *AppendDirectedMessage) { q.Directed.Targets = nil },
		func(q *AppendDirectedMessage) { q.Directed.Targets = []string{"generation-A", "generation-A"} },
		func(q *AppendDirectedMessage) { q.Directed.Category = "anything" },
		func(q *AppendDirectedMessage) { q.Caller = Caller{Author: Author{Kind: "system", ID: "fake"}} },
	} {
		changed := req
		changed.ClientMessageID = "invalid"
		changed.Directed = cloneRoomDirected(req.Directed)
		mutate(&changed)
		roomError[PostReceipt](t, h, changed, ErrInvalid)
	}
	absent := req
	absent.ClientMessageID = "missing-target"
	absent.Directed.Targets = []string{"generation-A-new"}
	roomError[PostReceipt](t, h, absent, ErrIdentity)
	roomError[ClearReceipt](t, h, ClearMessages{RoomIdentity: h.id, Caller: humanCaller, ThroughSeq: receipt.Seq}, ErrBusy)
	page := roomCall[ReadPage](t, h, ReadMessages{RoomIdentity: h.id, Caller: agentCallerIdentity(s.storage.id), Mode: ReadUnread})
	roomCall[ReadConfirmation](t, h, h.confirm(agentCallerIdentity(s.storage.id), page.ReadReceipt))
	roomCall[ClearReceipt](t, h, ClearMessages{RoomIdentity: h.id, Caller: humanCaller, ThroughSeq: receipt.Seq})
	h.reload(t, true)
	if got := roomCall[PostReceipt](t, h, req); got != receipt {
		t.Fatal(got, receipt)
	}
	saved, err := h.store.LoadRoom()
	if err != nil || len(saved.Messages) != 0 || len(saved.DirectedReceipts) != 1 {
		t.Fatal(saved, err)
	}
	// Replays use original identity/receipt even after retirement; a new request
	// to the old membership must fail rather than redirect to the same name.
	saved.Members[0].MembershipID = "generation-A-new"
	saved.Revision++
	delete(saved.ReadProofs, "generation-A")
	if err := h.store.SaveRoom(saved); err != nil {
		t.Fatal(err)
	}
	h.reload(t, false)
	if got := roomCall[PostReceipt](t, h, req); got != receipt {
		t.Fatal(got)
	}
	fresh := req
	fresh.ClientMessageID = "fresh"
	roomError[PostReceipt](t, h, fresh, ErrIdentity)
}

func TestCollaborationVersionsAndImmutableParticipation(t *testing.T) {
	h, _ := collaborationFixture(t, 0)
	saved, err := h.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	for _, mutate := range []func(*RoomSnapshot){
		func(s *RoomSnapshot) { s.Version = formatVersion },
		func(s *RoomSnapshot) { s.IsDirect = true },
		func(s *RoomSnapshot) { s.Members[0].Participation = ParticipationLead },
		func(s *RoomSnapshot) { s.Members[2].Participation = ParticipationWorker },
		func(s *RoomSnapshot) { s.Version = 99 },
	} {
		bad := saved
		bad.Members = append([]MemberState(nil), saved.Members...)
		mutate(&bad)
		if err := bad.validate(); err == nil {
			t.Fatal("invalid collaboration accepted", bad)
		}
	}
	downgrade := saved
	downgrade.Version, downgrade.InputLog = formatVersion, nil
	downgrade.Members = append([]MemberState(nil), saved.Members...)
	for i := range downgrade.Members {
		downgrade.Members[i].Participation = ParticipationConversation
	}
	if err := h.store.SaveRoom(downgrade); !errors.Is(err, ErrVersion) {
		t.Fatal("collaboration downgraded to ordinary room", err)
	}
	changed := saved
	changed.Members = append([]MemberState(nil), saved.Members...)
	changed.Members[0].Participation, changed.Members[2].Participation = ParticipationLead, ParticipationWorker
	changed.Revision++
	if err := h.store.SaveRoom(changed); !errors.Is(err, ErrConflict) {
		t.Fatal("membership policy changed", err)
	}
	cfg := managedRoomConfig{Version: collaborationConfigVersion, RoomIdentity: h.id, Members: []managedMember{}}
	for _, member := range saved.Members {
		cfg.Members = append(cfg.Members, managedMember{MemberState: member})
	}
	if err := checkManagedSnapshotIdentity(cfg, saved); err != nil {
		t.Fatal(err)
	}
	cfg.Members[0].Participation = ParticipationLead
	if err := checkManagedSnapshotIdentity(cfg, saved); !errors.Is(err, ErrIdentity) {
		t.Fatal(err)
	}
	old := emptyRoom()
	old.Members = append([]MemberState(nil), saved.Members...)
	if err := old.validate(); !errors.Is(err, ErrVersion) {
		t.Fatal("legacy snapshot acquired collaboration semantics", err)
	}
	// Old operation results remain a separate contract; Agent authors cannot
	// acquire that system publication route by attaching a directed body.
	event := RoomMessage{Type: "event", Seq: 1, Author: Author{Kind: "agent", ID: "A"}, Event: &RoomEvent{ID: "fake", Kind: "result", OperationID: "op", ResultVersion: 1, ResultRef: "result/op", Actor: Author{Kind: "agent", ID: "A"}}}
	if err := validateRoomEvent(event); err == nil {
		t.Fatal("operation event author contract relaxed")
	}

}

func TestCollaborationManagedConfigurationVersion(t *testing.T) {
	m := testManager(t, t.TempDir(), managerTestProfiles(t))
	entry, err := m.prepare(roomSelection{TeamID: "software-development", CreateID: "collaboration-config"})
	if err != nil {
		t.Fatal(err)
	}
	init := entry.Initialization
	init.Config.Version = collaborationConfigVersion
	for i := range init.Config.Members {
		init.Config.Members[i].Participation = ParticipationWorker
	}
	init.Config.Members[0].Participation = ParticipationLead
	if err := validateInitialization(entry, *init, m.platformCatalog); err != nil {
		t.Fatal(err)
	}
	if err := m.initialize(entry); err != nil {
		t.Fatal(err)
	}
	saved, err := readPublishedRoom(m.roomDir(entry.RoomID), entry.RoomIdentity)
	if err != nil || saved.Version != collaborationRoomVersion || saved.InputLog == nil {
		t.Fatal(saved, err)
	}
	if err := validateManagedSnapshot(init.Config, saved); err != nil {
		t.Fatal(err)
	}
	init.Config.Version = managedConfigVersion
	if err := validateInitialization(entry, *init, m.platformCatalog); !errors.Is(err, ErrVersion) {
		t.Fatal("old config accepted collaboration", err)
	}
}

func TestCollaborationRecoveryPreviewAndEmptyMaterialScan(t *testing.T) {
	h, s := collaborationFixture(t, 30)
	// A scan with no subscribed message must advance over the public suffix,
	// instead of retrying the same hidden range until preparation times out.
	saveMaterialTurn(t, s.service, s.storage.id, 30, 0)
	materials, err := s.service.prepareRoomMaterials(h.ctx, materialInput(s.storage.id, 30, 0), 1, false)
	if err != nil || len(materials.notes) != 0 || len(materials.groups) != 0 {
		t.Fatal(materials, err)
	}
	receipt := roomCall[PostReceipt](t, h, directedRequest(h, humanCaller, "recovery", "saved directed request", "generation-A"))
	for i := range 25 {
		roomCall[PostReceipt](t, h, h.post(humanCaller, string(rune('a'+i)), "unrelated public text"))
	}
	end := h.list(t).LatestSeq
	saveMaterialTurn(t, s.service, s.storage.id, end, 0)
	recovery, err := s.service.prepareDSHRecoveryContext(h.ctx, materialInput(s.storage.id, end, 0), 1)
	if err != nil || recovery.room == nil || len(recovery.room.Messages) != 1 || recovery.room.Messages[0].Seq != receipt.Seq {
		t.Fatal(recovery, err)
	}
	if h.list(t).Members[0].ReadThrough != 0 {
		t.Fatal("preview consumed")
	}
}

func TestCollaborationDirectedCommitFailureRecovery(t *testing.T) {
	for _, boundary := range []string{"before_root", "after_root"} {
		t.Run(boundary, func(t *testing.T) {
			h, _ := collaborationFixture(t, 0)
			original := h.store.ops
			if boundary == "before_root" {
				h.store.ops.createTemp = func(dir, pattern string) (snapshotFile, error) {
					if pattern == ".snapshot-*" {
						return nil, errors.New("injected before publication")
					}
					return original.createTemp(dir, pattern)
				}
			} else {
				h.store.ops.syncDir = func(dir string) error {
					if dir == h.store.dir {
						return errors.New("injected after publication")
					}
					return original.syncDir(dir)
				}
			}
			req := directedRequest(h, humanCaller, "stable-fault", "single committed body", "generation-A")
			if _, err := h.addr.Call[PostReceipt](h.ctx, req); err == nil {
				t.Fatal("fault not injected")
			}
			h.store.ops = original
			h.reload(t, true)
			first := roomCall[PostReceipt](t, h, req)
			second := roomCall[PostReceipt](t, h, req)
			saved, err := h.store.LoadRoom()
			if err != nil || first != second || first.Seq != 1 || len(saved.Messages) != 1 || len(saved.DirectedReceipts) != 1 {
				t.Fatal(first, second, saved, err)
			}
		})
	}
}

func seedDirectedMessage(state *RoomSnapshot, i int, target string) {
	if state.DirectedReceipts == nil {
		state.DirectedReceipts = make(map[string]roomEventReceipt)
	}
	m := &state.Messages[i]
	m.Type, m.Text = "directed", "unrelated task coordination"
	m.Directed = &RoomDirected{Category: "message", Targets: []string{target}, SourceRef: "assignment/original"}
	state.DirectedReceipts[directedMessageKey(*m)] = roomEventReceipt{Seq: m.Seq, Digest: directedMessageDigest(*m)}
}

func TestCollaborationUnrelatedTrafficDoesNotBecomeReadableInput(t *testing.T) {
	// Seed the long hidden prefix in one commit, then append live traffic
	// for both members through the same Room and input session.
	state := historyRoom(2+99, "public discussion")
	for i := 2; i < len(state.Messages); i++ {
		seedDirectedMessage(&state, i, "generation-B")
	}
	h, s := collaborationHistoryFixture(t, state)
	roomCall[PostReceipt](t, h, directedRequest(h, humanCaller, "B-update", "unrelated task coordination", "generation-B"))
	directory, err := s.catalog(h.ctx)
	if err != nil {
		t.Fatal(err)
	}
	rows, _, err := directory.Directory()
	if err != nil || len(rows.Streams) != 0 {
		t.Fatal("hidden traffic created worker input", rows, err)
	}
	status, err := s.service.inputStatus(h.ctx, s.storage.id)
	if err != nil || status.Ready || status.Pending != 0 {
		t.Fatal("hidden traffic made a worker runnable", status, err)
	}
	req := directedRequest(h, humanCaller, "A-update", "relevant task update", "generation-A")
	receipt := roomCall[PostReceipt](t, h, req)
	body := readInputStream(t, s, "actual-read", roomStreamRef(s.storage.id), 20, true)
	if receipt.Seq != 103 || len(body.Entries) != 1 || h.list(t).Members[0].ReadThrough != receipt.Seq {
		t.Fatal(body)
	}
}
