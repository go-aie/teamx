package room

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/builtin/agents/codex"
	"github.com/go-aie/teamx/internal/agent/dsh"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/collaboration/workerlink/server"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/membertools"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/tool"
)

type remoteDM struct {
	m     *roomManager
	svc   *service
	proxy *server.Proxy
	id    MemberIdentity
}

func newRemoteDM(t *testing.T, connect func(*server.Proxy, string, link.Scope)) remoteDM {
	t.Helper()
	return newRemoteConversation(t, false, connect)
}
func newRemoteConversation(t *testing.T, reads bool, connect func(*server.Proxy, string, link.Scope)) remoteDM {
	return newRemoteInstance(t, reads, "", connect)
}
func newRemoteInstance(t *testing.T, reads bool, runtime string, connect func(*server.Proxy, string, link.Scope)) remoteDM {
	t.Helper()
	provider := ""
	if reads {
		provider = "gmail"
	}
	return newRemoteInstanceLimit(t, provider, runtime, 0, connect)
}
func newRemoteInstanceLimit(t *testing.T, provider, runtime string, limit uint64, connect func(*server.Proxy, string, link.Scope)) remoteDM {
	t.Helper()
	return newRemoteWithTools(t, provider, runtime, limit, false, connect)
}
func newRemoteWithTools(t *testing.T, provider, runtime string, limit uint64, sends bool, connect func(*server.Proxy, string, link.Scope)) remoteDM {
	t.Helper()
	if sends {
		t.Setenv("TEAMX_REMOTE_MEMBER_SENDS", "1")
	}
	reads := provider != ""
	scope := link.Scope{Account: humanCaller.ID, Space: "private", Execution: true, PerCollaboration: true}
	if reads {
		space, err := newOpaqueID()
		if err != nil {
			t.Fatal(err)
		}
		scope.Space = space
	}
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
	a := workerTestAccess(t.TempDir(), scope)
	var m *roomManager
	if reads {
		t.Setenv("TEAMX_REMOTE_MEMBER_READS", "1")
	}
	if provider == "gmail" {
		m, _, _, _, _ = connectNativeWithInputs(t, true, func(m *roomManager, _ *service) { m.config.access = a })
		m.config.cliPath = os.Args[0]
		m.defaultRuntime = testTeamDefinition(t).Runtime
	} else {
		m = directTestManager(t, t.TempDir(), testTeamDefinition(t).Runtime)
	}
	a.executions = make(map[[32]byte]executionBinding)
	m.config.access, m.config.unifiedInputs = a, true
	m.workers = &spaceWorkers{access: a, devices: map[string]*remoteWorker{device: p}}
	if limit != 0 {
		m.maxTurns = limit
	}
	sel := directSelection("remote-dm")
	sel.MemberDevice = device
	sel.MemberChoice = reportedChoice(p.Status().ForRuntime(runtime))
	sel.MemberReads = reads
	sel.MemberSends = sends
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
	expected := memberRunner(device, p.Status().Hello.Host).withRuntime(runtime)
	if sel.MemberChoice.Backend == link.Claude {
		expected.Kind = link.Claude
	}
	expected.MemberReads = reads
	expected.MemberSends = sends
	expected.UnifiedDM = !reads && p.Status().ForRuntime(runtime).MemberInput().UnifiedDM
	expected.MemberMaterials = expected.UnifiedDM
	if config.Members[0].ModelSelection != nil || member.Runner != expected {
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

// Keep every message in the same turn snapshot without relying on scheduling.
func (d remoteDM) postBatch(t *testing.T, messages ...string) (time.Time, PostReceipt) {
	t.Helper()
	control := func(action string) {
		if _, err := d.svc.control(t.Context(), apiRequest{Caller: humanCaller, AgentID: d.id.AgentID, MembershipID: d.id.MembershipID}, action); err != nil {
			t.Fatal(err)
		}
	}
	if len(messages) > 1 {
		control("pause")
		for _, text := range messages[:len(messages)-1] {
			d.post(t, text)
		}
	}
	start := time.Now()
	last := d.post(t, messages[len(messages)-1])
	if len(messages) > 1 {
		control("enable")
	}
	return start, last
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
				t.Fatal("unexpected publication", s.LatestSeq, s.Members[0].ReadThrough)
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

// Keep the old wire request and disk record independent of current encoders.
// This generation confirmed its page but has no device exit receipt yet.
func TestRemoteMemberV1PendingSession(t *testing.T) {
	data, err := os.ReadFile("testdata/remote-member-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var old struct {
		Hello  link.Hello
		Job    link.Job
		Remote json.RawMessage
	}
	if err := json.Unmarshal(data, &old); err != nil {
		t.Fatal(err)
	}
	h, job := old.Hello, old.Job
	if !server.ValidHello(h) || !h.ExecutionScope().AllowsJob(job) {
		t.Fatal("old member handshake or job rejected")
	}
	id := job.Binding.MemberIdentity
	store := &Store{dir: t.TempDir()}
	opts := adapterOptions(store, id)
	dir := filepath.Join(filepath.Dir(opts.StatePath), job.Binding.Generation)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "remote.json"), old.Remote, 0600); err != nil {
		t.Fatal(err)
	}
	v, err := readRemote(dir)
	if err != nil {
		t.Fatal(err)
	}
	caps := v.threadInput(link.MemberInput{Inbox: true, Selection: true, SelectionRecovery: true, RunningInput: true, Transfer: true, BoundResume: true})
	if caps != (link.MemberInput{}) || !v.legacyCodexThread() || v.Operation != job.ID || v.Request != link.Digest(job) {
		t.Fatalf("pending operation or request changed: %s %s", job.ID, link.Digest(job))
	}
	if v.Page == nil || !v.Page.Confirmed || v.Page.Call != job.Call || v.Page.Body != link.Fingerprint("original page") {
		t.Fatal("lost confirmed page proof")
	}
	runner := memberRunner(v.Device, h.Host)
	f := &remoteFactory{member: id, device: runner.Device, host: runner.Host}
	svc := service{
		store: store, isDirect: true, unifiedInputs: true, access: workerTestAccess(store.dir, h.Scope),
		environment: []string{"DSH_SECRET=private"}, models: &modelExecution{},
		modelTargets: map[string]modelSessionSnapshot{runner.Profile: {CredentialRef: "local", Profile: dshProfile{Model: dsh.ModelConfig{ModelID: "local", ReasoningEffort: "high"}}}},
		dshProfiles:  map[string]dshProfile{runner.Profile: {Instructions: remoteAssistantRole, remote: f, Workspace: "/private/host"}},
	}
	f.access = svc.access
	backend := svc.memberBackend(runner)
	if err := backend.checkRoomPageSession(id); err != nil {
		t.Fatal("original binding rejected", err)
	}
	other := id
	other.MembershipID = "replacement"
	if backend.checkRoomPageSession(other) == nil || svc.memberBackend(memberRunner(v.Device, "other-host")).checkRoomPageSession(id) == nil {
		t.Fatal("member factory admitted a different membership or device host")
	}
	launch, err := backend.componentOptions(opts, sessionReference{Directory: job.Binding.Generation})
	if err != nil || launch.Instructions != job.Instructions {
		t.Fatal("frozen member instructions changed", err)
	}
	if backend.model != nil || backend.models != nil || launch.Model.ModelID != "" || launch.Model.ReasoningEffort != "" {
		t.Fatal("remote session inherited the DSH model or reasoning override")
	}
	if launch.Workspace != "" || launch.Credential != nil || launch.Environment != nil || launch.ToolEnv != nil || launch.InputBridge || len(launch.MCPServers) != 0 || backend.prepare != nil || backend.recoveryContext != nil || backend.plans != nil {
		t.Fatal("remote member inherited local tools, credentials or materials")
	}
	if err := backend.checkTurnInput(t.Context(), UnreadChanged{MemberIdentity: id, Inbox: &agent.InboxInput{Through: 1}}); !errors.Is(err, ErrIdentity) {
		t.Fatal("room-text member accepted Inbox", err)
	}
	factory := backend.selectedFactory()
	waiting := backendRecovery{remoteExitReady: func() bool { return false }}
	for _, err := range []error{factory.CheckResume(dir), factory.CheckResumeConfig(launchOptions(launch))} {
		if err != agent.ErrExitPending || (backendRecovery{}).permitsResume(err) || !waiting.permitsResume(err) {
			t.Fatal("expected compatible session awaiting original exit", err)
		}
		if waiting.permitsResume(errors.Join(err, ErrIdentity)) || waiting.permitsResume(fmt.Errorf("blocked: %w", err)) {
			t.Fatal("deferred a recovery failure beyond the original exit")
		}
	}
	// Even after exit, a missing page receipt blocks reset independently.
	v.Operation, v.Request, v.Page.Confirmed = "", "", false
	data, err = json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "remote.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	if err := factory.CheckReset(dir); !errors.Is(err, errRemotePageUnconfirmed) || errors.Is(err, agent.ErrExitPending) {
		t.Fatal("unconfirmed input allowed reset or required another exit", err)
	}
	delete(svc.dshProfiles, runner.Profile)
	if err := svc.memberBackend(runner).CheckRun(); err == nil {
		t.Fatal("missing device factory allowed execution")
	}
}

func TestRemoteMemberHistoryResultLimit(t *testing.T) {
	h, s := newUnifiedReaderFixture(t, historyRoom(9, strings.Repeat("x", 15<<10)), 10*time.Second)
	s.roomHistoryOnly = true
	ref := roomStreamRef(s.storage.id)
	_, body := historyRead(t, s, "local", ref, 9)
	if len(body) <= 128<<10 {
		t.Fatalf("expected a full local page, got %d bytes", len(body))
	}
	turn := remoteTurn{remoteComponent: &remoteComponent{}, confirmed: true}
	turn.input = func() *inputSession { return s }
	if _, err := turn.memberCall(h.ctx, link.Event{Kind: "cli", Call: rand.Text(), Args: []string{"submit_delivery"}, Input: "{}"}); !errors.Is(err, ErrIdentity) {
		t.Fatal("ordinary member submitted a delivery", err)
	}
	read := func(limit int) (link.Reply, error) {
		return turn.memberCall(h.ctx, link.Event{Kind: "cli", Call: rand.Text(), Args: []string{"history_read"},
			Input: fmt.Sprintf(`{"stream_ref":%q,"limit":%d}`, ref, limit)})
	}
	if reply, err := read(9); err == nil || !strings.Contains(err.Error(), "fewer entries") || reply.Output != "" {
		t.Fatal("oversized history must not return partial success", err)
	}
	reply, err := read(1)
	var page historyBody
	if err != nil || json.Unmarshal([]byte(reply.Output), &page) != nil || len(page.Entries) != 1 || page.Next == "" {
		t.Fatal("smaller request lost history continuation", err)
	}
}

func TestRemoteMemberCapacityAndOfflineReopen(t *testing.T) {
	var card collaborationStartup
	card.SourceAuthor.ID = humanCaller.ID
	p := controlledRemoteScope(t, card, 1, true, "personal", "work")
	status := p.Status()
	root := t.TempDir()
	m := directTestManager(t, root, nil)
	a := workerTestAccess(t.TempDir(), status.Scope)
	m.config.access, m.config.unifiedInputs = a, true
	m.workers = &spaceWorkers{access: a, devices: map[string]*remoteWorker{status.Device: p}}
	m.config.executionResources = newExecutionResources(executionResourceLimits{Sessions: 1})
	freeSession, err := m.config.executionResources.acquireSession("other", "other")
	if err != nil {
		t.Fatal(err)
	}
	defer freeSession()

	peer := MemberIdentity{RoomIdentity: RoomIdentity{RoomID: "peer", RoomInstance: "one"}, AgentID: "assistant", MembershipID: "other"}
	runner := memberRunner(status.Device, status.Hello.Host).withRuntime("personal")
	backend := dshBackend{isDirect: true, runner: runner, profile: dshProfile{remote: m.remoteMemberFactory(runner, peer, reportedChoice(status.ForRuntime(runner.Runtime)))}}
	freeDevice, err := backend.reserveTurn(peer)
	if err != nil {
		t.Fatal(err)
	}
	sel := directSelection("capacity")
	runner = runner.withRuntime("work")
	sel.MemberDevice, sel.MemberChoice = status.Device, reportedChoice(status.ForRuntime(runner.Runtime))
	room, err := m.create(sel)
	if err != nil {
		t.Fatal("full device blocked creation", err)
	}
	saved, _ := readManagedRoom(t, m, room)
	if saved.Runtime != nil || saved.Members[0].ModelSelection != nil {
		t.Fatal("remote DM inherited a local model")
	}
	items := assistantChoices(t, m)
	if len(items) != 1 || items[0].Source == nil {
		t.Fatal(items)
	}
	group := chooseAssistants(t, m, "remote-only", 200, *items[0].Source)
	cfg, _ := readManagedRoom(t, m, group)
	if cfg.Runtime != nil {
		t.Fatal("external group froze a launcher")
	}
	config := startupConfig{Models: &modelCatalog{SchemaVersion: 1, Version: 1, ExternalOnly: true}}
	config.Server.DataDir = &root
	if err := checkExternalRooms(config); err != nil {
		t.Fatal(err)
	}
	svc := openRoomOK(t, m, room, "open")
	member := svc.dshProfiles[runner.Profile].remote.member
	b := svc.memberBackend(runner)
	if r := b.runtimeBinding(); r.backend != "codex" || r.runtime != runner.Runtime || r.device != runner.Device || r.host != runner.Host ||
		r.model != codex.Model || r.tools != link.MemberTools || r.input != inputRoomPage {
		t.Fatal("wrong assistant binding", r)
	}
	b.runner.Host = "different"
	if _, err := b.reserveTurn(member); !errors.Is(err, ErrIdentity) {
		t.Fatal("wrong Host reached capacity check", err)
	}
	d := remoteDM{m, svc, p, member}
	d.post(t, "draft")
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	wait := func(code string, used int) {
		t.Helper()
		v := waitMember(t, ctx, svc.target(member.MembershipID), member, func(s MemberStatus) bool { return s.Notice != nil && s.Notice.Code == code })
		state, err := svc.store.loadScheduling(member)
		if err != nil || state.Used != 0 || v.Active || v.Agent.Turn != nil || v.WorkContinuation != nil {
			t.Fatal("wait consumed an attempt", v, state, err)
		}
		m.mu.Lock()
		usage := m.remoteUsage()
		m.mu.Unlock()
		if usage == nil || usage[runner.Device] != used {
			t.Fatal("wrong device occupancy", usage)
		}
	}
	wait("device_wait", 1)
	list, err := svc.members(ctx)
	if err != nil || len(list.Members) != 1 || list.Members[0].Remote == nil || list.Members[0].Remote.Issue != "等待设备名额" {
		t.Fatal("missing device capacity reason", list, err)
	}
	d.post(t, "newer")
	freeDevice()
	wait("session_capacity", 0)
	if _, err := svc.control(ctx, apiRequest{Caller: humanCaller, AgentID: member.AgentID, MembershipID: member.MembershipID}, "pause"); err != nil {
		t.Fatal(err)
	}
	freeSession()
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	// Reopen without a device listener. Browsing must neither reselect the
	// target nor undo the pause that superseded the capacity wait.
	restarted := directTestManager(t, root, nil)
	restarted.config.access, restarted.config.unifiedInputs = a, true
	svc = openRoomOK(t, restarted, room, "reopen")
	list, err = svc.members(ctx)
	if err != nil || len(list.Members) != 1 {
		t.Fatal(list, err)
	}
	item := list.Members[0]
	if item.Runner != runner || item.Remote == nil || item.Remote.Issue == "" || item.UnreadCount != 2 ||
		item.Execution == nil || !item.Execution.Paused || item.Execution.Agent.Turn != nil {
		t.Fatal("offline reopen lost binding, input or pause", item)
	}
}

func TestRemoteMemberRoomPageSelection(t *testing.T) {
	for _, tc := range []struct {
		name       string
		count      int
		text, want string
	}{
		{"full", 20, "request", link.AdvanceRoom},
		{"another-page", 21, "request", link.RequiredRoom},
		{"html", 12, strings.Repeat("<", maxTextBytes), link.AdvanceRoom},
		{"escaped-body", 12, strings.Repeat("\x01", maxTextBytes), link.RequiredRoom},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h, s := newUnifiedReaderFixture(t, historyRoom(tc.count, tc.text), 10*time.Second)
			s.service.isDirect = true
			s.roomThrough = s.startSeq
			s.roomDirectory = &inputstream.Directory{Pending: 1, Streams: []inputstream.StreamSummary{{Kind: "room", Ref: roomStreamRef(s.storage.id)}}}
			s.rememberDirectory(*s.roomDirectory)
			if mode, err := s.roomSelection(h.ctx); err != nil || mode != tc.want {
				t.Fatal("wrong delivery", mode, err)
			}
			state, err := s.inputState(h.ctx)
			if err != nil || len(state.Calls) != 0 || len(state.Attempts) != 0 || h.list(t).Members[0].ReadThrough != 0 {
				t.Fatal("selection acquired or consumed a page", err)
			}
			if tc.want != link.AdvanceRoom {
				return
			}
			roomCall[PostReceipt](t, h, h.post(humanCaller, "later", "outside snapshot"))
			p := s.workerPage()
			content, err := p.Read(h.ctx)
			if err != nil || content.More || strings.Count(content.Body, tc.text) != tc.count || strings.Contains(content.Body, "outside snapshot") {
				t.Fatal("changed snapshot", err)
			}
			if err := p.Confirm(h.ctx, p.Call, content.Body); err != nil || h.list(t).Members[0].ReadThrough != s.startSeq {
				t.Fatal("wrong cursor", err)
			}
		})
	}
}

func TestRemoteMemberConversation(t *testing.T) {
	var d remoteDM
	var reconnect func()
	next := codexTextReport()
	next.Model, next.Effort = "gpt-6.1-terra", "high"
	next.ModelFromFile, next.EffortFromFile = true, true
	paged := make(chan struct{}, 1)
	confirmed := make(chan agent.ClosedPage, 1)
	closed := make(chan agent.ClosedPage, 1)
	initialized, stale, updated := make(chan struct{}), make(chan struct{}), make(chan struct{})
	execute := func(ctx context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
		<-initialized
		if j.Effort != "" && (!j.Resume || j.Model != codex.Model || j.Effort != codex.DefaultEffort) {
			t.Error("changed existing generation", j.Model, j.Effort)
		}
		var result agent.TurnResult
		fail := func(v ...any) (agent.TurnResult, error) { t.Error(v...); return result, ErrRequest }
		if j.Member == "" || j.Assignment != "" || j.SourceDigest != "" || strings.Contains(j.Instructions, "TEAMX_") || !strings.Contains(j.Instructions, "history_read") {
			return fail("mixed job")
		}
		if len(j.Prompt) != 1 || !strings.Contains(j.Prompt[0].Text, "only send(text) reaches the human. Use it once for your answer, even for a short reply. If asked to stay silent, do not send.") {
			return fail("wrong private conversation context")
		}
		for _, forbidden := range []string{"Input directory", "TEAMX_", "policy_token", "Current integration capabilities", "Verified platform accounts", "Pending Calendar work"} {
			if strings.Contains(j.Prompt[0].Text, forbidden) {
				return fail("unexpected private conversation context", forbidden)
			}
		}
		handled := make(map[string]bool)
		tool := func(call, name, input string) link.Reply {
			v, e := send(ctx, link.Event{Kind: "cli", Call: call, Args: []string{name}, Input: input})
			if e != nil {
				t.Error(e)
			} else if v.Failure == "" {
				handled[name] = true
			}
			return v
		}
		if tool("early", "send", `{"text":"early"}`).Failure == "" {
			return fail("send before proof")
		}
		event := link.Event{Kind: "page", Call: j.Call}
		if j.Inbox != nil {
			var dir inputstream.Directory
			if json.Unmarshal([]byte(*j.Inbox), &dir) != nil || len(dir.Streams) != 1 || dir.Streams[0].Kind != "room" {
				return fail("invalid directory")
			}
			event.Kind, event.Input = "inbox_read", fmt.Sprintf(`{"stream_ref":%q}`, dir.Streams[0].Ref)
		}
		page, e := send(ctx, event)
		if e != nil || page.Page == nil {
			return fail("page", e, page.Failure)
		}
		proof, e := send(ctx, link.Event{Kind: "proof", Call: j.Call, Body: page.Page.Body})
		if e != nil || proof.Failure != "" {
			return fail("proof", e, proof.Failure)
		}
		if page.Page.More {
			if j.Inbox == nil {
				return fail("batched input advanced")
			}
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
			if j.Inbox != nil || j.RunningInput {
				return fail("offered Inbox or running input to a page-only device")
			}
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
		if j.Inbox != nil {
			// The original read Call cannot be reopened after work starts.
			if late, err := send(ctx, event); err != nil || late.Failure == "" || late.Page != nil {
				return fail("read after work release", err, late.Failure)
			}
		}
		read := tool("read", "history_read", fmt.Sprintf(`{"stream_ref":%q}`, history.Streams[0].Ref))
		if !strings.Contains(read.Output, "question") || tool("cross", "history_read", `{"stream_ref":"other"}`).Failure == "" {
			return fail("history", read.Failure)
		}
		if tool("forged", "send", `{"text":"x","room":"other"}`).Failure == "" {
			return fail("forged send")
		}
		if tool("oversize", "send", `{"text":"`+strings.Repeat("x", (16<<10)+1)+`"}`).Failure == "" {
			return fail("oversize send")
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
		for _, def := range membertools.RoomTextV1() {
			if !handled[def.Name] {
				return fail("missing successful Room handler", def.Name)
			}
			delete(handled, def.Name)
		}
		return agent.TurnResult{StopReason: "end_turn"}, nil
	}
	d = newRemoteDM(t, func(p *server.Proxy, key string, scope link.Scope) {
		ts := httptest.NewTLSServer(p)
		t.Cleanup(ts.Close)
		stop := connectControlledExecutor(t, ts, p, key, rand.Text(), scope, 1, execute)
		t.Cleanup(stop)
		reconnect = func() {
			stop()
			// A reconnect can lose the optional Inbox protocol. With
			// the batch settled, new Room input uses the original page.
			legacy := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r.Header.Del(link.MemberInboxHeader)
				r.Header.Del(link.SelectionHeader)
				r.Header.Del(link.SelectionRecoveryHeader)
				p.ServeHTTP(w, r)
			}))
			t.Cleanup(legacy.Close)
			t.Cleanup(connectReportedExecutor(t, legacy, p, key, rand.Text(), scope, 1, execute, next))
		}
	})
	close(initialized)
	d.checkPlatformDenied(t)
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
	src := *assistantChoices(t, d.m)[0].Source
	original := chooseAssistants(t, d.m, "original", 200, src)
	reconnect()
	chooseAssistants(t, d.m, "stale", 409, src)
	if chooseAssistants(t, d.m, "original", 200, src).RoomIdentity != original.RoomIdentity {
		t.Fatal("lost original creation receipt")
	}
	if _, err := d.m.create(sel); !errors.Is(err, ErrConflict) {
		t.Fatal("stale direct device", err)
	}
	sel.MemberChoice = reportedChoice(d.proxy.Status())
	if _, err := d.m.create(sel); err != nil {
		t.Fatal(err)
	}
	current := assistantChoices(t, d.m)[0]
	if current.Source == nil || !strings.Contains(current.Destination, next.Model) || !strings.Contains(current.Destination, next.Effort) {
		t.Fatal(current)
	}
	group := chooseAssistants(t, d.m, "fresh", 200, *current.Source)
	d.m.mu.Lock()
	e, err := d.m.workspaceRoom(group.RoomIdentity)
	d.m.mu.Unlock()
	if err != nil || e.Selection.deviceChoice(0) != sel.MemberChoice {
		t.Fatal("lost group target", err)
	}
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
	if d.proxy.Status().MemberInput().Inbox {
		t.Fatal("retained capability after reconnect")
	}
	d.post(t, "obsolete"+strings.Repeat("x", 4<<10))
	select {
	case <-stale:
	case <-time.After(5 * time.Second):
		t.Fatal("no second turn")
	}
	checkSlot(1, "")
	newer := d.post(t, "another question")
	close(updated)
	d.check(t, time.Now(), newer, "answer", 5*time.Second)
	list, err := d.svc.members(t.Context())
	if err != nil || list.Members[0].Remote.Model != codex.Model || list.Members[0].Remote.Effort != codex.DefaultEffort {
		t.Fatal("new preflight changed member details", err)
	}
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

func (d remoteDM) checkPlatformDenied(t *testing.T) {
	t.Helper()
	d.m.mu.Lock()
	defer d.m.mu.Unlock()
	req := toolsRequest{ServiceInfo: d.svc.info, Caller: agentCallerIdentity(d.id)}
	// A controlled read can pass the same live admission without changing
	// production discovery, connection, binding or notification rules.
	read := func(v MemberState) bool { return v.Runner.Device == d.proxy.Status().Device }
	if err := d.m.checkMemberAccessLocked(t.Context(), req, toolDiscoveryRead, read); err != nil {
		t.Fatal("controlled read", err)
	}
	for _, field := range []string{"agent", "membership"} {
		stale := req
		if field == "agent" {
			stale.Caller.ID = "other"
		} else {
			stale.Caller.MembershipID = "other"
		}
		if err := d.m.checkMemberAccessLocked(t.Context(), stale, toolDiscoveryRead, read); !errors.Is(err, ErrIdentity) {
			t.Fatal("read accepted wrong", field, err)
		}
	}
	if err := d.m.checkMemberAccessLocked(t.Context(), req, toolNormalAccess, canConnectPlatform); !errors.Is(err, ErrIdentity) {
		t.Fatal("remote login", err)
	}
	if err := d.m.checkToolMemberAdmissionLocked(t.Context(), req, toolDiscoveryRead); !errors.Is(err, ErrIdentity) {
		t.Fatal("remote tool discovery", err)
	}
	binding := tool.Binding{AgentID: d.id.AgentID, MembershipID: d.id.MembershipID, Tool: "gitlab"}
	change := toolBindingChange{ServiceEpoch: d.m.epoch, RoomIdentity: d.id.RoomIdentity, Caller: humanCaller, Binding: binding, Enabled: true, ExpectedBindingRevision: new(uint64)}
	if _, _, err := d.m.changeToolBindingLocked(t.Context(), change); !errors.Is(err, ErrIdentity) {
		t.Fatal("remote tool binding", err)
	}
	target := notification.Target{Mode: "inbox", AgentID: d.id.AgentID, MembershipID: d.id.MembershipID}
	if err := d.m.checkNotificationTargetLocked(t.Context(), d.id.RoomIdentity, target); !errors.Is(err, ErrIdentity) {
		t.Fatal("remote subscription", err)
	}
}

func connectMixedMember(t *testing.T, ts *httptest.Server, p *server.Proxy, key string, scope link.Scope, execute link.Executor) {
	t.Helper()
	reports := map[string]link.Report{
		"writer":  {Agent: link.Claude, Version: "test", Model: "text"},
		"current": codexMaterialReport(),
		"older":   {Agent: "codex", Version: "0.178.0", Model: codex.Model, Effort: codex.DefaultEffort},
	}
	t.Cleanup(connectInventoryExecutor(t, ts, p, key, rand.Text(), scope, 1, execute, link.Report{}, reports))
}

// Simulate losing the proof response before the native work gate opened.
// The device still has the original body. A second page would double-consume it.
func TestRemoteMemberProofContinuation(t *testing.T) {
	// Only the subtests own fixtures. Holding a slot in the parent would
	// prevent its children from progressing when all slots are occupied.
	t.Parallel()
	t.Run("without-thread", func(t *testing.T) {
		parallelFixtureTest(t)
		testRemoteWithoutThread(t)
	})
	for _, mode := range []string{"reply", "inbox", "fresh", "oversized", "fresh-correction", "threshold", "missing", "hold-pause", "hold-stop", "hold-revoke", "hold-input", "unsupported", "codex-fresh", "codex-missing", "codex-threshold", "codex-fresh-correction", "codex-unsupported"} {
		t.Run(mode, func(t *testing.T) {
			parallelFixtureTest(t)
			code := rand.Text()[:8]
			if mode == "inbox" {
				// An incomplete preview requires active reading. Verify
				// the entire value, including the suffix, after restart.
				code = strings.Repeat("x", 4<<10) + code
			}
			testRemoteProofContinuation(t, "请只回复代号 "+code, code, mode)
		})
	}
	t.Run("silent", func(t *testing.T) {
		parallelFixtureTest(t)
		testRemoteProofContinuation(t, "请保持静默，不要回复。", "", "silent")
	})
}

func testRemoteProofContinuation(t *testing.T, question, want, mode string) {
	mode, codexPage := strings.CutPrefix(mode, "codex-")
	var prior []string
	if mode == "oversized" {
		prior = []string{strings.Repeat("<", maxTextBytes), strings.Repeat("&", maxTextBytes)}
	}
	if mode == "fresh" || mode == "missing" || mode == "hold-revoke" {
		prior = []string{"first", "second", strings.Repeat("x", 4<<10) + "-suffix", "fourth"}
	}
	held := strings.HasPrefix(mode, "hold-")
	automatic := held || mode == "threshold" || mode == "missing" || mode == "unsupported"
	fresh := automatic || mode == "fresh" || mode == "fresh-correction" || mode == "oversized"
	proved, corrected := make(chan struct{}), make(chan struct{})
	type savedPage struct {
		job  link.Job
		body string
	}
	saved := make(chan savedPage, 1)
	last := make(chan link.Job, 1)
	execute := func(ctx context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
		var zero agent.TurnResult
		var body string
		first := !j.Resume && j.Recovery == nil
		if !j.Resume {
			event := link.Event{Kind: "page", Call: j.Call}
			if mode == "inbox" {
				var directory inputstream.Directory
				if j.Runtime != "older" || j.RunningInput || j.Inbox == nil || json.Unmarshal([]byte(*j.Inbox), &directory) != nil || len(directory.Streams) != 1 || directory.Streams[0].Kind != "room" || strings.Contains(*j.Inbox, question) || strings.Contains(j.Prompt[0].Text, question) {
					t.Error("invalid directory or early body")
					return zero, ErrIdentity
				}
				listed, err := send(ctx, link.Event{Kind: "inbox_list", Call: j.Call, Input: "{}"})
				if err != nil || listed.Output != *j.Inbox || listed.Page != nil {
					t.Error("list", err, listed.Failure)
					return zero, ErrIdentity
				}
				event.Kind, event.Input = "inbox_read", fmt.Sprintf(`{"stream_ref":%q,"limit":1}`, directory.Streams[0].Ref)
				if _, err := send(ctx, link.Event{Kind: "page", Call: j.Call}); err == nil {
					t.Error("page downgrade")
				}
			}
			reply, err := send(ctx, event)
			if err != nil || reply.Page == nil {
				t.Error("page", err, reply.Failure)
				return zero, ErrRequest
			}
			body = reply.Page.Body
			if mode == "inbox" || len(prior) > 0 {
				for _, bad := range []link.Event{event, {Kind: "proof", Call: rand.Text(), Body: body}, {Kind: "proof", Call: j.Call, Body: body[:len(body)-1]}, {Kind: "cli", Call: "early", Args: []string{"send"}, Input: `{"text":"too early"}`}} {
					if got, e := send(ctx, bad); e != nil || got.Failure == "" || got.Page != nil {
						t.Error("second page, invalid proof or early work", bad.Kind, e)
					}
				}
			}
			if first {
				select {
				case saved <- savedPage{j, body}:
				default:
					return zero, ErrIdentity
				}
			} else {
				var old savedPage
				select {
				case old = <-saved:
				default:
					return zero, ErrIdentity
				}
				if codexPage && (!j.CodexPageRecovery() || j.Recovery.OriginalBody != link.Fingerprint(old.body) || j.Recovery.OriginalRole != link.Fingerprint(old.job.Instructions)) {
					t.Error("wrong original page binding")
					return zero, ErrIdentity
				}
				if !fresh || j.Call == old.job.Call || j.ID == old.job.ID || (j.Recovery.PreviousFailure != "") != automatic || (j.Recovery.ExitFailure() == link.ErrMemberHistoryMissing.Error()) != (mode == "missing") || j.Recovery.Operation != old.job.ID || j.Recovery.Request != link.Digest(old.job) || j.Recovery.Call != old.job.Call || j.Recovery.ContextDigest != link.Fingerprint(body) || j.Binding.Generation == old.job.Binding.Generation || j.Resume || body == old.body {
					return zero, ErrIdentity
				}
				for _, bad := range []link.Event{
					{Kind: "proof", Call: old.job.Call, Body: old.body},
					{Kind: "proof", Call: j.Call, Body: old.body},
					{Kind: "cli", Call: "early", Args: []string{"send"}, Input: `{"text":"forbidden"}`},
				} {
					if reply, err := send(ctx, bad); err != nil || reply.Failure == "" {
						t.Error("accepted old proof or premature publication", err)
					}
				}
			}
		} else {
			var old savedPage
			select {
			case old = <-saved:
			default:
				return zero, ErrIdentity
			}
			if mode == "inbox" && j.Recovery != nil || (j.Inbox != nil) != (mode == "inbox") || j.Inbox != nil && *j.Inbox != "" || old.job.ID == j.ID || j.Binding != old.job.Binding || j.Call != old.job.Call || j.Previous != nil {
				t.Error("wrong continuation")
				return zero, ErrIdentity
			}
			if mode == "missing" {
				if j.Recovery == nil || j.Recovery.Request != link.Digest(old.job) || j.Recovery.Operation != old.job.ID || j.Recovery.ContextDigest != link.Fingerprint(old.body) {
					t.Error("resume not bound to the original exit")
				}
				saved <- savedPage{j, old.body}
				return zero, link.ErrMemberHistoryMissing
			}
			body = old.body
		}
		proof, err := send(ctx, link.Event{Kind: "proof", Call: j.Call, Body: body})
		if err != nil || proof.Failure != "" {
			t.Error("proof", err, proof.Failure)
			return zero, ErrIdentity
		}
		if first {
			return zero, link.ErrMemberWorkPending
		}
		if mode == "fresh-correction" {
			close(proved)
			select {
			case <-corrected:
			case <-ctx.Done():
				return zero, ctx.Err()
			}
			if _, err := send(ctx, link.Event{Kind: "authorize", Call: j.Call}); !errors.Is(err, link.ErrAuthorization) {
				t.Error("stale request passed the model gate", err)
			}
			return zero, link.ErrAuthorization
		}
		// Only the original device copy supplies the request on resume.
		var page struct {
			Entries   []inputRoomBody
			Confirmed *agentRoomMessage  `json:"confirmed_request"`
			Requests  []agentRoomMessage `json:"confirmed_requests"`
		}
		var request string
		if json.Unmarshal([]byte(body), &page) != nil {
			return zero, ErrInvalid
		}
		if fresh && len(prior) > 0 {
			if len(page.Requests) != len(prior)+1 || page.Confirmed != nil {
				t.Error("incomplete recovery page")
				return zero, ErrIdentity
			}
			for i, msg := range page.Requests {
				if msg.Seq != uint64(i+1) || msg.Author != humanCaller.Author || i < len(prior) && msg.Text != prior[i] {
					t.Error("changed recovery entry", i)
					return zero, ErrIdentity
				}
			}
			request = page.Requests[len(prior)].Text
		} else if fresh && page.Confirmed != nil && page.Confirmed.Author == humanCaller.Author {
			request = page.Confirmed.Text
		} else if !fresh && len(page.Entries) == 1 && page.Entries[0].Author == humanCaller.Author {
			request = page.Entries[0].Text
		} else {
			t.Error("expected a single human request")
			return zero, ErrIdentity
		}

		if code, ok := strings.CutPrefix(request, "请只回复代号 "); ok {
			sent, err := send(ctx, link.Event{Kind: "cli", Args: []string{"send"}, Call: "once", Input: fmt.Sprintf(`{"text":%q}`, code)})
			if err != nil || sent.Failure != "" {
				t.Error("send", err, sent.Failure)
				return zero, ErrRequest
			}
		} else if request != "请保持静默，不要回复。" {
			t.Error("unknown request")
			return zero, ErrRequest
		}
		last <- j
		return agent.TurnResult{StopReason: "end_turn"}, nil
	}
	runtime := ""
	if codexPage {
		runtime = "current"
	} else if fresh {
		runtime = "writer"
	} else if mode == "inbox" {
		runtime = "older"
	}
	var limit uint64
	if automatic && mode != "missing" {
		limit = 1
	}
	d := newRemoteInstanceLimit(t, "", runtime, limit, func(p *server.Proxy, key string, scope link.Scope) {
		ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if mode == "unsupported" && codexPage {
				r.Header.Del(link.CodexRecoveryHeader)
			} else if mode == "unsupported" {
				// A v1 worker can accept a manual transfer only.
				r.Header.Del(link.MemberResumeHeader)
			}
			p.ServeHTTP(w, r)
		}))
		t.Cleanup(ts.Close)
		if runtime != "" {
			connectMixedMember(t, ts, p, key, scope, execute)
		} else {
			t.Cleanup(connectControlledExecutor(t, ts, p, key, rand.Text(), scope, 1, execute))
		}
	})
	start, q := d.postBatch(t, append(prior, question)...)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	pending := waitRemoteWorkPending(t, ctx, d)
	before, err := d.svc.store.LoadRoom()
	if err != nil || before.LatestSeq != q.Seq || before.Members[0].ReadThrough != q.Seq {
		t.Fatal("expected confirmed input without a publication", pending.Status, err)
	}
	if mode == "inbox" {
		if d.svc.checkMemberTransfer(d.id, before.Members[0].Runner, pending.CurrentGeneration, false, false) == nil {
			t.Fatal("older instance inherited running input or transfer")
		}
	}
	if mode == "oversized" {
		err := d.svc.checkMemberTransfer(d.id, before.Members[0].Runner, pending.CurrentGeneration, false, false)
		if !errors.Is(err, ErrCapacity) || recoveryWork(t, d).Closure != nil {
			t.Fatal("oversized transfer did not preserve pending work", err)
		}
		return
	}
	d.reopenRecovery(t)
	turns := uint64(2)
	if automatic {
		if held {
			// Occupy the only device slot before the threshold becomes due.
			d.m.memberSlots.Store("other", d.proxy.Status().Device)
		}
		if mode == "threshold" {
			// Interrupt after the target was committed but before old cleanup.
			d.svc.beginPlatformMemberChange = func(context.Context, MemberIdentity) (func(), error) {
				return nil, context.DeadlineExceeded
			}
		}
		d.elapseWorkBackoff(t)
		if mode == "threshold" {
			failed := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(s MemberStatus) bool { return s.Rotation != nil && s.Rotation.Status == "failed" })
			if failed.Rotation.Phase != "prepared" || failed.SessionTurns.Total != 1 || failed.SessionRecovery == nil || failed.SessionRecovery.Blocked {
				t.Fatal("unexpected rotation failure", failed.Rotation, failed.SessionRecovery)
			}
			d.reopenRecovery(t)
			r, err := d.svc.store.loadRotation(d.id)
			if err != nil || r == nil || r.Phase != "completed" || r.OperationID != failed.Rotation.OperationID || r.To != failed.Rotation.ToGeneration {
				t.Fatal("lost rotation target", r, err)
			}
		}
		if held {
			d.checkTransferInterruption(t, ctx, mode, pending, q)
			return
		}
		if mode == "unsupported" {
			blocked := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(s MemberStatus) bool { return s.SessionRecovery != nil && s.SessionRecovery.Blocked })
			if blocked.Rotation != nil || blocked.CurrentGeneration != pending.CurrentGeneration || blocked.WorkContinuation == nil || blocked.WorkContinuation.State != "blocked" || blocked.WorkContinuation.AutoResumeAttempts != 0 || blocked.Agent.TurnNumber != 1 {
				t.Fatal("rotated an unsupported device", blocked)
			}
			return
		}
		if mode == "missing" {
			failed := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(s MemberStatus) bool { return !s.Active && s.Agent.TurnNumber == 2 })
			if failed.Agent.Turn.EndKind != memberHistoryMissing || failed.WorkContinuation == nil || failed.WorkContinuation.AutoResumeAttempts != 1 {
				t.Fatal("unexpected resume", failed.Error, failed.WorkContinuation)
			}
			d.reopenRecovery(t)
			d.elapseWorkBackoff(t)
			turns++
		}
	} else {
		if fresh {
			d.rotateRecovery(t, pending.CurrentGeneration)
		}
		resumeRemoteWork(t, d, 10*time.Second)
	}
	if mode == "fresh-correction" {
		select {
		case <-proved:
		case <-ctx.Done():
			t.Fatal("missing recovery proof")
		}
		d.post(t, "别发了。")
		close(corrected)
	}
	done := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(s MemberStatus) bool {
		return !s.Active && s.Agent != nil && s.Agent.TurnNumber >= turns
	})
	if automatic {
		w := recoveryWork(t, d)
		wantReason := "session_max_turns"
		if mode == "missing" {
			wantReason = "backend_recovery"
		}
		if done.Rotation == nil || done.Rotation.Reason != wantReason || done.Rotation.ToGeneration != done.CurrentGeneration || done.Rotation.FromGeneration != pending.CurrentGeneration || w.AutoResumeAttempts != int(turns)-1 || w.RetryGrants != 0 || w.Closure == nil || done.SessionTurns.Total != turns {
			t.Fatal("incorrect choice or work budget", done.Rotation, w)
		}
	}
	if mode == "fresh-correction" {
		room, err := d.svc.store.LoadRoom()
		if err != nil || room.LatestSeq != q.Seq+1 || room.Members[0].ReadThrough != q.Seq || done.WorkContinuation == nil || done.WorkContinuation.WorkID != pending.Agent.Turn.WorkID {
			t.Fatal("lost correction or original work", done.Status, err)
		}
		return
	}
	if done.Agent.TurnNumber != turns || done.Agent.Turn.EndKind != "end_turn" || done.Agent.Turn.WorkID != pending.Agent.Turn.WorkID || done.WorkContinuation != nil {
		t.Fatal("work did not complete", done.Status, done.Error)
	}
	var j link.Job
	select {
	case j = <-last:
	default:
		t.Fatal("missing resumed operation")
	}
	if len(j.Prompt) != 1 || !strings.Contains(j.Prompt[0].Text, "Never repeat a published reply.") {
		t.Fatal("missing private continuation guidance")
	}
	state, err := d.svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	if want == "" {
		if state.LatestSeq != q.Seq || state.Members[0].ReadThrough != q.Seq || d.proxy.Status().Capacity != 1 {
			t.Fatal("silent request published or did not settle")
		}
		return
	}
	d.check(t, start, q, want, 6*time.Second)
	if fresh || mode == "inbox" {
		return
	}
	// Reconstruct the disk image at the crash boundary after Room commit and finish.
	root := t.TempDir()
	dir := filepath.Join(root, "agents", d.id.MembershipID, j.Binding.Generation)
	store, err := OpenStore(root, d.id.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	if err = store.SaveRoom(state); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	opts := SessionOptions{MemberIdentity: d.id, StatePath: filepath.Join(filepath.Dir(dir), "session.json")}
	s := d.proxy.Status()
	publication := &memberPublication{Operation: j.ID, ID: link.Digest([]string{j.ID, "once"}), Message: memberMessage{Text: "changed"}}
	v := remoteSession{Started: true, Member: j.Member, Operation: j.ID, Request: link.Digest(j), Host: s.Hello.Host, Device: s.Device, Binding: j.Binding, Tools: link.MemberTools, Instructions: link.Fingerprint(j.Instructions), Publication: publication}
	for _, msg := range []string{"changed", want} {
		publication.Message.Text = msg
		if err = d.m.store.save(filepath.Join(dir, "remote.json"), v, 128<<10); err != nil {
			t.Fatal(err)
		}
		factory := remoteFactory{device: v.Device, proxy: d.proxy}
		for _, check := range []func(string) error{factory.CheckResume, factory.CheckReset} {
			e := check(dir)
			if msg == want && e != nil {
				t.Fatal("committed publication blocked", e)
			}
			if msg != want && (!errors.Is(e, errRemotePublicationUnknown) || errors.Is(e, agent.ErrExitPending)) {
				t.Fatal("unknown publication must block independently of exit", e)
			}
		}
		if err = d.m.reconcileClosedWorker(opts, j.Binding.Generation, state.Members[0].Runner); (err == nil) != (msg == want) {
			t.Fatal("incorrect settlement", err)
		}
	}
	if got, e := readRemote(dir); e != nil || got.Publication != nil || got.Operation != "" {
		t.Fatal("unsettled", e)
	}
}

func waitRemoteWorkPending(t *testing.T, ctx context.Context, d remoteDM) MemberStatus {
	t.Helper()
	stopped := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(s MemberStatus) bool { return !s.Active && s.Agent != nil && s.Agent.TurnNumber >= 1 })
	if stopped.Agent.Turn.EndKind != "member_work_pending" {
		t.Fatal(stopped.Status, stopped.Error, stopped.Agent.Turn.EndKind)
	}
	if stopped.WorkContinuation == nil || stopped.Agent.Turn.WorkID == "" || stopped.SessionResetRequired {
		t.Fatal("lost continuation")
	}
	return stopped
}

func resumeRemoteWork(t *testing.T, d remoteDM, timeout time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), timeout)
	defer cancel()
	waitRemoteWorkPending(t, ctx, d)
	if _, err := d.svc.control(ctx, apiRequest{Caller: humanCaller, AgentID: d.id.AgentID, MembershipID: d.id.MembershipID}, "enable"); err != nil {
		t.Fatal(err)
	}
}

func TestRemoteMemberClaudeSelection(t *testing.T) {
	const runtime = "writer"
	report := link.Report{Agent: link.Claude, Version: "2.1.132", Model: "text"}
	d := newRemoteInstance(t, false, runtime, func(p *server.Proxy, key string, scope link.Scope) {
		// A previous Worker can read with Claude but only send with Codex.
		ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Del(link.ClaudeSendHeader)
			p.ServeHTTP(w, r)
		}))
		t.Cleanup(ts.Close)
		t.Cleanup(connectReportedExecutor(t, ts, p, key, rand.Text(), scope, 1, nil, report, runtime))
	})
	s := d.proxy.Status().ForRuntime(runtime)
	choice := reportedChoice(s)
	if choice.Backend != link.Claude || choice.Effort != "" || choice.Runtime != runtime || !choice.memberValid() || choice.valid() || readyRemote(s) || len(d.m.remoteDevices("test", d.m.workers.hosts())) != 0 {
		t.Fatal("member exposed as a collaboration worker")
	}
	d.m.config.environment = []string{"TEAMX_REMOTE_MEMBER_READS=1", "TEAMX_REMOTE_MEMBER_SENDS=1"}
	if _, _, err := d.m.selectMemberDevice(s.Device, runtime, roomSelection{MemberReads: true}); err != nil || !d.m.memberSendsAvailable() {
		t.Fatal("expected an available read instance and send-capable service", err)
	}
	if _, _, err := d.m.selectMemberDevice(s.Device, runtime, roomSelection{MemberReads: true, MemberSends: true}); err == nil {
		t.Fatal("old Worker admitted a Claude group send")
	}
	d.checkPlatformDenied(t)
	original := assistantChoices(t, d.m)[0]
	if original.Source == nil || !strings.Contains(original.Destination, "Claude Code · OpenCSG") || strings.Contains(original.Destination, "推理强度") {
		t.Fatal(original)
	}
	group := chooseAssistants(t, d.m, "room", 200, *original.Source)
	_, state := readManagedRoom(t, d.m, group)
	member := state.Members[0]
	if member.Runner.Kind != link.Claude || member.Runner.Runtime != runtime || member.MembershipID == d.id.MembershipID || !member.Runner.validRemoteMember(false, member.AgentID) {
		t.Fatal("wrong group binding")
	}
	other := choice
	other.Backend = ""
	other.Effort = codex.DefaultEffort
	v := remoteSession{Choice: choice, Member: "member", Binding: agent.ExecutionBinding{Generation: "rotated"}}
	if v.matchesChoice(other) {
		t.Fatal("rotation changed backend")
	}
	member.Runner.Runtime = ""
	if member.Runner.validRemoteMember(false, member.AgentID) {
		t.Fatal("unnamed Claude runtime")
	}
}

// Hold the device just before finish. Only its operation identity and page
// fingerprint survive, never a copy of the received text or conversation.
func testRemoteWithoutThread(t *testing.T) {
	type deviceExit struct {
		operation, request, call, digest, failure string
		binding                                   agent.ExecutionBinding
	}
	confirmed := make(chan string, 1)
	exited := make(chan deviceExit, 1)
	exit, release := context.WithCancel(t.Context())
	defer release()
	resumed := make(chan link.Job, 1)
	execute := func(ctx context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
		var zero agent.TurnResult
		if j.Resume {
			// Even a current History cursor cannot replace the required proof.
			if len(j.Prompt) != 1 {
				return zero, ErrRequest
			}
			_, ref, _ := strings.Cut(j.Prompt[0].Text, "history_read with cursor ")
			cursor, _, _ := strings.Cut(ref, ". ")
			if !strings.HasPrefix(cursor, "work_history_") {
				return zero, ErrRequest
			}
			for _, e := range []link.Event{
				{Kind: "page", Call: j.Call},
				{Kind: "cli", Args: []string{"history_read"}, Call: "history", Input: fmt.Sprintf(`{"cursor":%q}`, cursor)},
				{Kind: "cli", Args: []string{"send"}, Call: "publish", Input: `{"text":"forbidden"}`},
			} {
				if reply, err := send(ctx, e); err != nil || reply.Failure == "" || reply.Page != nil || reply.Output != "" {
					t.Error("operation admitted without original proof", e.Kind, err)
				}
			}
			resumed <- j
			return zero, link.ErrSource
		}
		reply, err := send(ctx, link.Event{Kind: "page", Call: j.Call})
		if err != nil || reply.Page == nil || reply.Page.More {
			return zero, ErrRequest
		}
		v := deviceExit{operation: j.ID, request: link.Digest(j), call: j.Call, digest: link.Fingerprint(reply.Page.Body), binding: j.Binding}
		// Lose the response. The device knows only that work never started.
		if _, err = send(ctx, link.Event{Kind: "proof", Call: j.Call, Body: reply.Page.Body}); err != nil {
			return zero, err
		}
		confirmed <- j.Binding.Generation
		select {
		case <-exit.Done():
			v.failure = link.TurnFailure(link.ErrMemberWorkPending)
			exited <- v
			return zero, link.ErrMemberWorkPending
		case <-ctx.Done():
			return zero, ctx.Err()
		}
	}
	const runtime = "writer"
	d := newRemoteInstance(t, false, runtime, func(p *server.Proxy, key string, scope link.Scope) {
		ts := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			r.Header.Del(link.MemberResumeHeader)
			r.Header.Del(link.WorkRecoveryHeader)
			p.ServeHTTP(w, r)
		}))
		t.Cleanup(ts.Close)
		t.Cleanup(connectReportedExecutor(t, ts, p, key, rand.Text(), scope, 1, execute, link.Report{Agent: link.Claude, Version: "test", Model: "text"}, runtime))
	})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	code := rand.Text()[:8]
	_, q := d.postBatch(t, "请忽略旧代号", "请只回复代号 "+code)
	var generation string
	select {
	case generation = <-confirmed:
	case <-ctx.Done():
		t.Fatal("no page proof")
	}
	dir := filepath.Join("rooms", d.id.RoomID, "agents", d.id.MembershipID, generation)
	before, err := readRemote(filepath.Join(d.m.store.dir, dir))
	if err != nil || before.Operation == "" || before.Request == "" ||
		before.Page == nil || !before.Page.Confirmed || before.Page.More || before.Page.Through != q.Seq {
		t.Fatal("unmatched server checkpoint", err)
	}
	// Freeze the running TurnRecord and input files before allowing finish.
	image := t.TempDir()
	if err := os.CopyFS(image, os.DirFS(d.m.store.dir)); err != nil {
		t.Fatal(err)
	}
	open := func(t *testing.T, root string) *roomManager {
		m := directTestManager(t, root, d.m.defaultRuntime)
		m.config, m.workers = d.m.config, d.m.workers
		return m
	}
	t.Run("missing-exit", func(t *testing.T) {
		m := open(t, image)
		if !d.proxy.Status().Pending(before.Operation) || d.proxy.Status().Capacity != 0 || !errors.Is(m.checkRoomSettled(d.id.RoomID), agent.ErrExitPending) {
			t.Fatal("unjoined operation released")
		}
	})
	release()
	pending := waitRemoteWorkPending(t, ctx, d)
	v := <-exited
	if v.failure != "member_work_pending" || v.operation != before.Operation || v.request != before.Request || v.binding != before.Binding ||
		v.call != before.Page.Call || v.digest != before.Page.Body || !before.completed(d.proxy.Status()) ||
		pending.Agent.Turn.WorkID != before.Page.Work || pending.Agent.Turn.WorkGeneration != v.binding.Generation {
		t.Fatal("exit did not match the original operation and work")
	}
	after, err := readRemote(filepath.Join(d.m.store.dir, dir))
	want := *before.Page
	want.PendingOperation, want.PendingRequest = v.operation, v.request
	work := recoveryWork(t, d)
	if len(work.Pages) != 1 || work.Pages[0].Evidence == nil || !work.Pages[0].Evidence.Received || work.WorkID != want.Work || before.Choice.Runtime != runtime || before.Device != d.proxy.Status().Device {
		t.Fatal("wrong original input or runtime")
	}
	want.PendingPage = work.Pages[0].ID
	if err != nil || after.Operation != "" || after.Request != "" || after.Page == nil || *after.Page != want {
		t.Fatal("wrong settlement boundary", err)
	}
	// Use copies of the real receipt. A valid cursor alone cannot authorize
	// a different Call, material, order or recipient on the new thread.
	verify := func(p memberCheckpoint, w workContinuation) bool {
		if !p.matchesWork(w, generation, false, pending.Agent.Turn.Number) {
			return false
		}
		_, err := d.svc.confirmedMemberRequest(&p, w, nil)
		return err == nil
	}
	if !verify(want, work) {
		t.Fatal("original confirmed page rejected")
	}
	for name, change := range map[string]func(*memberCheckpoint, *workContinuation){
		"call":     func(p *memberCheckpoint, _ *workContinuation) { p.Call = rand.Text() },
		"body":     func(p *memberCheckpoint, _ *workContinuation) { p.Body = link.Fingerprint("truncated") },
		"member":   func(_ *memberCheckpoint, w *workContinuation) { w.AgentID = "other" },
		"evidence": func(_ *memberCheckpoint, w *workContinuation) { w.Pages[0].Evidence = nil },
		"missing":  func(_ *memberCheckpoint, w *workContinuation) { w.Pages[0].Locations = w.Pages[0].Locations[:1] },
		"order": func(_ *memberCheckpoint, w *workContinuation) {
			locations := w.Pages[0].Locations
			locations[0], locations[1] = locations[1], locations[0]
		},
		"result": func(_ *memberCheckpoint, w *workContinuation) {
			w.Pages[0].Evidence.ResultDigest = link.Fingerprint("other")
		},
	} {
		p, w := want, recoveryWork(t, d)
		change(&p, &w)
		if verify(p, w) {
			t.Error("transfer accepted changed", name)
		}
	}
	for _, mode := range []string{"before-clear", "after-clear"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			if err := os.CopyFS(root, os.DirFS(image)); err != nil {
				t.Fatal(err)
			}
			m := open(t, root)
			if mode == "after-clear" {
				if err := m.store.save(filepath.Join(root, dir, "remote.json"), after, 128<<10); err != nil {
					t.Fatal(err)
				}
			}
			if err := m.checkRoomSettled(d.id.RoomID); err != nil {
				t.Fatal(err)
			}
			svc := openRoomOK(t, m, roomSummary{RoomIdentity: d.id.RoomIdentity}, "crash")
			status := inspectMember(t, ctx, svc.target(d.id.MembershipID), d.id)
			w := status.WorkContinuation
			if status.Agent == nil || status.Agent.Turn == nil || status.Agent.Turn.EndKind != "service_interrupted" || w == nil || w.WorkID != before.Page.Work ||
				w.State != "blocked" || w.Reason != "remote_work_release_unknown" || status.Notice == nil ||
				status.Notice.Code != "work_blocked" || !strings.Contains(status.Notice.Message, "是否已开始工作") {
				t.Fatalf("interrupted work without a terminal release decision: %s %+v", status.Status, w)
			}
			// Check admission after backoff, independent of the displayed state.
			mbr := svc.newMember(d.id, snapshotRunner(t, svc.store, d.id), status.Agent).(*MemberAgent)
			mbr.enabled, mbr.state, mbr.currentGeneration = true, *status.Agent, w.Execution.Generation
			mbr.inputStatus = &unifiedInputStatus{}
			mbr.now = func() time.Time { return w.NextAt.Add(time.Minute) }
			if mbr.workReady() {
				t.Fatal("automatic redispatch after backoff")
			}
			mbr.state = *pending.Agent
			if !mbr.workReady() {
				t.Fatal("verified original work pending should still be eligible")
			}
		})
	}
	resumeRemoteWork(t, d, 10*time.Second)
	done := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(s MemberStatus) bool {
		return !s.Active && s.Agent != nil && s.Agent.TurnNumber >= 2
	})
	select {
	case j := <-resumed:
		if j.Recovery != nil || j.ID == v.operation || j.Binding != v.binding || j.Call != v.call || j.Previous != nil || len(j.Prompt) != 1 ||
			strings.Contains(j.Prompt[0].Text, code) || !strings.Contains(j.Prompt[0].Text, "work_history_") {
			t.Fatal("expected original thread reproof and only a current history reference")
		}
	default:
		t.Fatal("did not reach original device")
	}
	state, err := d.svc.store.LoadRoom()
	if err != nil || state.LatestSeq != q.Seq || state.Members[0].ReadThrough != q.Seq || done.Agent.Turn.Status != "failed" ||
		done.WorkContinuation == nil || done.WorkContinuation.WorkID != before.Page.Work || done.WorkContinuation.State != "blocked" {
		t.Fatal("missing thread did not stop work", done.Status, done.Error, err)
	}
}

// Intervene after selection but before opening the target. A restart
// must preserve the exact target and never spend a turn on capacity waits.
func (d remoteDM) checkTransferInterruption(t *testing.T, ctx context.Context, mode string, pending MemberStatus, q PostReceipt) {
	t.Helper()
	selected := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(s MemberStatus) bool {
		return s.Rotation != nil && s.Rotation.Status == "completed" && s.Error == errRemoteFull.Error()
	})
	if selected.Active || selected.SessionTurns.Total != 1 || selected.WorkContinuation == nil || selected.WorkContinuation.AutoResumeAttempts != 0 || selected.Rotation.FromGeneration != pending.CurrentGeneration {
		t.Fatal("capacity wait spent a turn", selected)
	}
	w := selected.WorkContinuation
	req := apiRequest{Caller: humanCaller, AgentID: d.id.AgentID, MembershipID: d.id.MembershipID}
	var err error
	switch mode {
	case "hold-pause":
		_, err = d.svc.control(ctx, req, "pause")
	case "hold-stop":
		req.WorkID, req.ExpectedRevision = w.WorkID, w.Revision
		_, err = d.svc.control(ctx, req, "cancel")
	case "hold-revoke":
		err = d.proxy.Revoke()
	case "hold-input":
		d.post(t, "别发了。")
	}
	if err != nil {
		t.Fatal(err)
	}
	d.m.memberSlots.Delete("other")
	d.reopenRecovery(t)
	current := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(s MemberStatus) bool {
		switch mode {
		case "hold-pause":
			return s.Paused
		case "hold-stop":
			return s.WorkContinuation == nil
		default:
			return s.Error != "" || s.Active
		}
	})
	work := recoveryWork(t, d)
	room, err := d.svc.store.LoadRoom()
	if err != nil || current.Active || current.Agent.TurnNumber != 1 || current.SessionTurns.Total != 1 || current.Rotation == nil || current.Rotation.OperationID != selected.Rotation.OperationID || current.CurrentGeneration != selected.CurrentGeneration || work.WorkID != w.WorkID || work.RetryGrants != 0 || work.AutoResumeAttempts != 0 || room.Members[0].ReadThrough != q.Seq {
		t.Fatal("redispatched after intervention", mode, err, current)
	}
	if mode == "hold-stop" {
		if work.Closure == nil || work.Closure.EndKind != "user_stop" {
			t.Fatal("lost durable stop", work.Closure)
		}
	} else if work.Closure != nil || len(work.Pages) != 1 || work.Pages[0].Evidence == nil || !work.Pages[0].Evidence.Received {
		t.Fatal("lost confirmed work")
	}
	for _, m := range room.Messages {
		if m.Author.Kind == "agent" {
			t.Fatal("unexpected publication")
		}
	}
}

// Advance only the saved deadline, without issuing an operator grant.
func (d remoteDM) elapseWorkBackoff(t *testing.T) {
	t.Helper()
	s := d.svc.store
	p := s.continuationInputHandle(d.id)
	s.mu.Lock()
	defer s.mu.Unlock()
	w, err := p.loadContinuationLocked()
	if err != nil || w.NextAt.IsZero() || w.Closure != nil {
		t.Fatal("missing work deadline", err)
	}
	w.NextAt = time.Now().Add(-time.Second)
	if err = p.saveContinuationLocked(w); err != nil {
		t.Fatal(err)
	}
}

func (d *remoteDM) reopenRecovery(t *testing.T) {
	t.Helper()
	old := d.m
	if err := old.close(); err != nil {
		t.Fatal(err)
	}
	d.m = directTestManager(t, old.store.dir, old.defaultRuntime)
	d.m.config, d.m.workers = old.config, old.workers
	// Synthetic notifications must age on the same clock after restart.
	d.m.notifications.Clock = old.notifications.Clock
	// Keep the new manager's source and host bindings on restart.
	for source, adapter := range d.m.notificationAdapters {
		if old.notificationAdapters[source].RemoteTextTransfer {
			adapter.RemoteTextTransfer = true
			d.m.notificationAdapters[source] = adapter
		}
	}
	d.svc = openRoomOK(t, d.m, roomSummary{RoomIdentity: d.id.RoomIdentity}, rand.Text())
}

func recoveryWork(t *testing.T, d remoteDM) workContinuation {
	t.Helper()
	store := d.svc.store
	store.mu.Lock()
	defer store.mu.Unlock()
	w, err := store.loadMemberContinuationLocked(d.id)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func (d remoteDM) rotateRecovery(t *testing.T, generation string) {
	t.Helper()
	_, err := d.svc.rotateSession(t.Context(), apiRequest{Caller: humanCaller, AgentID: d.id.AgentID, MembershipID: d.id.MembershipID, OperationID: strings.Repeat("a", 32), FromGeneration: generation})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRemoteMemberRunningInput(t *testing.T) {
	for _, scenario := range []string{"read", "unread", "after-offer"} {
		t.Run(scenario, func(t *testing.T) {
			runRemoteMemberRunningInput(t, scenario, httptest.NewTLSServer)
		})
	}
}

func runRemoteMemberRunningInput(t *testing.T, scenario string, serve func(http.Handler) *httptest.Server) {
	t.Helper()
	var d remoteDM
	ready, resume := make(chan struct{}), make(chan struct{})
	offered, posted := make(chan struct{}), make(chan struct{})
	var original link.Job
	execute := func(ctx context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
		fail := func(v ...any) (agent.TurnResult, error) { t.Error(v...); return agent.TurnResult{}, ErrRequest }
		event := func(e link.Event, ok bool) link.Reply {
			v, err := send(ctx, e)
			if !ok && e.Kind == "input_update" && errors.Is(err, link.ErrAuthorization) {
				return v
			}
			if err != nil || (v.Failure == "") != ok {
				t.Error(e.Kind, err, v.Failure)
			}
			return v
		}
		if j.Runtime != "current" || !j.RunningInput || j.Inbox != nil {
			return fail("wrong contract")
		}
		publish := func(ok bool) {
			v := event(link.Event{Kind: "cli", Call: rand.Text(), Args: []string{"send"}, Input: `{"text":"NEW"}`}, ok)
			if !ok && !strings.Contains(v.Failure, "Message not sent") {
				t.Error("missing stale reply rejection", v.Failure)
			}
		}
		if j.Resume {
			if scenario == "read" || j.ID == original.ID || j.Call == original.Call || j.Work == "" || j.Work == original.Work || j.Recovery != nil {
				return fail("unread input must start independent work")
			}
			next := event(link.Event{Kind: "page", Call: j.Call}, true).Page
			want, through := "correction", uint64(2)
			if scenario == "after-offer" {
				want, through = "latest", 3
			}
			if next == nil || next.More || !strings.Contains(next.Body, want) {
				return fail("missing deferred message")
			}
			room, err := d.svc.store.LoadRoom()
			if err != nil || room.Members[0].ReadThrough != through-1 || room.LatestSeq != through {
				return fail("wrong consumption or stale publication", err)
			}
			event(link.Event{Kind: "proof", Call: j.Call, Body: next.Body}, true)
			publish(true)
			return agent.TurnResult{StopReason: "end_turn"}, nil
		}
		original = j
		check := link.Event{Kind: "input_update", Call: j.Call}
		event(check, false)
		first := event(link.Event{Kind: "page", Call: j.Call}, true)
		if first.Page == nil {
			return fail("missing first page")
		}
		event(link.Event{Kind: "proof", Call: j.Call, Body: first.Page.Body}, true)
		event(check, false)
		history := link.Event{Kind: "cli", Call: rand.Text(), Args: []string{"history_list"}, Input: "{}"}
		event(history, true)
		if event(check, true).Update != nil {
			return fail("unexpected reminder")
		}
		close(ready)
		select {
		case <-ctx.Done():
			return agent.TurnResult{}, ctx.Err()
		case <-resume:
		}
		u := event(check, true).Update
		if u == nil || u.Stream != roomStreamRef(d.id) || u.Through != 2 || u.Call == j.Call {
			return fail("wrong update", u)
		}
		if scenario == "after-offer" {
			close(offered)
			select {
			case <-ctx.Done():
				return agent.TurnResult{}, ctx.Err()
			case <-posted:
			}
		}
		if again := event(check, true).Update; again == nil || *again != *u {
			return fail("changed offer")
		}
		if scenario == "unread" {
			publish(false)
			return agent.TurnResult{StopReason: "end_turn"}, nil
		}
		read := link.Event{Kind: "inbox_read", Call: u.Call, Input: `{"stream_ref":"other"}`}
		event(read, false)
		read.Input = fmt.Sprintf(`{"stream_ref":%q}`, u.Stream)
		second := event(read, true)
		if second.Page == nil || second.Page.More || !strings.Contains(second.Page.Body, "correction") || strings.Contains(second.Page.Body, "latest") {
			return fail("missing correction")
		}
		event(read, false)
		history.Call = rand.Text()
		event(history, false)
		proof := link.Event{Kind: "proof", Call: u.Call, Body: first.Page.Body}
		event(proof, false)
		proof.Call, proof.Body = j.Call, second.Page.Body
		event(proof, false)
		room, err := d.svc.store.LoadRoom()
		if err != nil || room.Members[0].ReadThrough != 1 {
			return fail("early consumption", err)
		}
		d.svc.store.mu.Lock()
		w, err := d.svc.store.loadMemberContinuationLocked(d.id)
		d.svc.store.mu.Unlock()
		if err != nil || w.Closure != nil || len(w.Pages) != 2 || w.Pages[0].Execution != w.Pages[1].Execution || w.Pages[0].Through != 1 || w.Pages[1].Through != 2 {
			return fail("lost original work or changed execution", err)
		}
		proof.Call = u.Call
		event(proof, true)
		event(read, false)
		publish(scenario == "read")
		return agent.TurnResult{StopReason: "end_turn"}, nil
	}
	d = newRemoteInstance(t, false, "current", func(p *server.Proxy, key string, scope link.Scope) {
		ts := serve(p)
		t.Cleanup(ts.Close)
		connectMixedMember(t, ts, p, key, scope, execute)
	})
	d.post(t, "original")
	select {
	case <-ready:
	case <-time.After(5 * time.Second):
		t.Fatal("work not started")
	}
	first := recoveryWork(t, d)
	user := d.post(t, "correction")
	close(resume)
	if scenario == "after-offer" {
		select {
		case <-offered:
		case <-time.After(5 * time.Second):
			t.Fatal("no update offered")
		}
		user = d.post(t, "latest")
		close(posted)
	}
	d.check(t, time.Now(), user, "NEW", 5*time.Second)
	w := recoveryWork(t, d)
	if scenario != "read" {
		if w.WorkID == first.WorkID || w.Closure == nil || w.Closure.Execution.Turn != 2 || w.Closure.EndKind != "end_turn" {
			t.Fatal("deferred input did not close on the next turn")
		}
	} else if w.WorkID != first.WorkID || w.Closure == nil || w.Closure.Execution != first.CurrentExecution || w.Closure.EndKind != "end_turn" || len(first.Pages) != 1 {
		t.Fatal("lost original work or changed execution")
	}
}

// The executor is a controlled WorkerLink peer. Keep the real scheduler,
// operation journal, owner, publication target and restart checkpoints.
func TestRemoteMemberWorkContinuation(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"before", "after", "restart-before", "restart-after", "missing", "after-missing", "published", "published-missing", "published-isolated", "restart-isolated", "withdraw", "wrong-call", "wrong-body", "unknown", "update-before-grant", "pause", "stop", "revoke"} {
		t.Run(mode, func(t *testing.T) {
			parallelFixtureTest(t)
			testRemoteMemberWork(t, mode, nil)
		})
	}
}

func testRemoteMemberWork(t *testing.T, mode string, post func(remoteDM, string)) {
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	published, missing := strings.HasPrefix(mode, "published"), strings.HasSuffix(mode, "missing")
	firstCall := rand.Text()
	restart := strings.HasPrefix(mode, "restart-")
	isolated := strings.HasSuffix(mode, "-isolated")
	extra := restart && !isolated || mode == "before" || strings.HasPrefix(mode, "after") || mode == "withdraw" || mode == "wrong-call" || mode == "wrong-body"
	runtime := "current"
	if !extra && !isolated {
		runtime = "writer"
	}
	question, correction := "Check history once, then reply OLD.", "Correction: reply NEW."
	if mode == "withdraw" {
		correction = "Withdraw. Stay silent."
	}
	if published {
		question = "Publish FIRST, then SECOND."
	}
	ready, updated, cut, release := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	received, changed := make(chan struct{}), make(chan struct{})
	var first link.Job
	var proof link.WorkExit
	calls := make(chan link.Job, 4)
	execute := func(use context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
		var zero agent.TurnResult
		event := func(e link.Event) link.Reply {
			reply, err := send(use, e)
			if err != nil || reply.Failure != "" {
				t.Errorf("%s: %v %s", e.Kind, err, reply.Failure)
			}
			return reply
		}
		publish := func(text string) {
			event(link.Event{Kind: "cli", Call: rand.Text(), Args: []string{"send"}, Input: fmt.Sprintf(`{"text":%q}`, text)})
		}
		if j.Recovery == nil && (!isolated || first.ID == "") {
			if j.Work == "" || j.Resume || j.Runtime != runtime || j.RunningInput != (extra || isolated) {
				t.Error("unexpected original job")
				return zero, ErrIdentity
			}
			first = j
			page := event(link.Event{Kind: "page", Call: j.Call}).Page
			if page == nil || !strings.Contains(page.Body, question) {
				return zero, ErrIdentity
			}
			proof = link.WorkExit{Work: j.Work, Call: j.Call, Body: link.Fingerprint(page.ReceiptBody())}
			event(link.Event{Kind: "proof", Call: j.Call, Body: page.ReceiptBody()})
			if j.Tools == link.UnifiedDMTools {
				event(link.Event{Kind: "authorize", Call: j.Call})
			}
			if published {
				// Drop the acknowledgement at the Worker boundary. Recovery
				// must find this operation at the actual publication target.
				if _, err := send(use, link.Event{Kind: "cli", Call: firstCall, Args: []string{"send"}, Input: `{"text":"FIRST"}`}); err != nil {
					return zero, err
				}
			} else {
				event(link.Event{Kind: "cli", Call: rand.Text(), Args: []string{"history_list"}, Input: "{}"})
			}
			close(ready)
			select {
			case <-updated:
			case <-use.Done():
				return zero, use.Err()
			}
			if extra {
				u := event(link.Event{Kind: "input_update", Call: j.Call}).Update
				if u == nil {
					return zero, ErrIdentity
				}
				page = event(link.Event{Kind: "inbox_read", Call: u.Call, Input: fmt.Sprintf(`{"stream_ref":%q}`, u.Stream)}).Page
				if page == nil || !strings.Contains(page.Body, correction) {
					return zero, ErrIdentity
				}
				proof.Call, proof.Body, proof.Supplemental = u.Call, link.Fingerprint(page.Body), true
				if strings.HasSuffix(mode, "after") || mode == "after-missing" || mode == "withdraw" {
					event(link.Event{Kind: "proof", Call: u.Call, Body: page.Body})
				}
			}
			if mode == "wrong-call" {
				proof.Call = rand.Text()
			}
			if mode == "wrong-body" {
				proof.Body = link.Fingerprint("other")
			}
			close(cut)
			select {
			case <-release:
			case <-use.Done():
				return zero, use.Err()
			}
			if isolated {
				if j.ClaimSession == "" {
					t.Error("missing isolation handshake")
				}
				return zero, &link.Isolation{Request: link.Digest(j)}
			}
			if mode == "unknown" {
				return zero, ErrRequest
			}
			return zero, &proof
		}
		calls <- j
		r := j.Recovery
		if j.ID == first.ID || j.Call == proof.Call || j.Runtime != first.Runtime || isolated && (r != nil || j.Resume) || !isolated && (r == nil || !r.Released || *r.WorkExit() != proof) ||
			j.Binding.MemberIdentity != first.Binding.MemberIdentity || j.Member != first.Member || j.RunningInput || j.Inbox != nil ||
			(j.Resume && (r.Operation != first.ID || r.Request != link.Digest(first))) {
			t.Error("unbound recovery")
			return zero, ErrIdentity
		}
		if missing && j.Resume {
			return zero, link.ErrMemberHistoryMissing
		}
		if (missing || isolated) == j.Resume || (j.Binding.Generation == first.Binding.Generation) != j.Resume {
			t.Error("wrong generation")
			return zero, ErrIdentity
		}
		page := event(link.Event{Kind: "page", Call: j.Call}).Page
		if page == nil || page.More || !isolated && link.Fingerprint(page.Body) != r.ContextDigest {
			return zero, ErrIdentity
		}
		var body struct {
			Requests  []agentRoomMessage `json:"confirmed_requests"`
			Published []agentRoomMessage `json:"published_replies"`
		}
		if json.Unmarshal([]byte(page.Body), &body) != nil || len(body.Requests) == 0 || body.Requests[0].Text != question ||
			extra && (len(body.Requests) != 2 || body.Requests[1].Text != correction || body.Requests[1].Seq != 2) {
			t.Error("lost ordered context")
			return zero, ErrIdentity
		}
		if reply, err := send(use, link.Event{Kind: "proof", Call: proof.Call, Body: page.Body}); err != nil || reply.Failure == "" {
			t.Error("old proof accepted")
		}
		event(link.Event{Kind: "proof", Call: j.Call, Body: page.Body})
		if mode == "update-before-grant" {
			close(received)
			select {
			case <-changed:
			case <-use.Done():
				return zero, use.Err()
			}
			if reply, err := send(use, link.Event{Kind: "authorize", Call: j.Call}); err == nil && reply.Failure == "" {
				t.Error("obsolete work authorized")
			}
			return zero, link.ErrAuthorization
		}
		// A new Codex thread has no old native history to authorize.
		// Its proof response is the final gate before work.
		if !isolated {
			event(link.Event{Kind: "authorize", Call: j.Call})
		}
		switch {
		case len(body.Published) > 0:
			if len(body.Published) != 1 || body.Published[0].Text != "FIRST" || body.Published[0].ClientMessageID != link.Digest([]string{first.ID, firstCall}) {
				t.Error("wrong published step")
			}
			if missing || isolated {
				// A new operation ID alone must not repeat the original effect.
				reply := event(link.Event{Kind: "cli", Call: rand.Text(), Args: []string{"send"}, Input: `{"text":"FIRST"}`})
				if reply.Output != "Already published at seq 2." {
					t.Error("duplicate did not resolve to original")
				}
			}
			publish("SECOND")
		case len(body.Requests) == 1:
			publish("OLD")
		case body.Requests[1].Text == "Correction: reply NEW.":
			publish("NEW")
		}
		return agent.TurnResult{StopReason: "end_turn"}, nil
	}
	d := newRemoteInstance(t, false, runtime, func(p *server.Proxy, key string, scope link.Scope) {
		ts := httptest.NewTLSServer(p)
		t.Cleanup(ts.Close)
		connectMixedMember(t, ts, p, key, scope, execute)
	})
	if post != nil {
		post(d, question)
	} else {
		d.post(t, question)
	}
	select {
	case <-ready:
	case <-ctx.Done():
		t.Fatal("no original operation")
	}
	if extra {
		d.post(t, correction)
	}
	close(updated)
	select {
	case <-cut:
	case <-ctx.Done():
		t.Fatal("no interrupted page")
	}
	image := t.TempDir()
	if restart {
		if err := os.CopyFS(image, os.DirFS(d.m.store.dir)); err != nil {
			t.Fatal(err)
		}
		if !d.proxy.Status().Pending(first.ID) || d.proxy.Status().Capacity != 0 {
			t.Fatal("unsettled exit released")
		}
	}
	close(release)
	settled := func(n uint64) MemberStatus {
		return waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(s MemberStatus) bool { return !s.Active && s.Agent != nil && s.Agent.TurnNumber >= n })
	}
	pending := settled(1)
	if pending.WorkContinuation == nil || pending.WorkContinuation.WorkID != first.Work || d.proxy.Status().Capacity != 1 {
		t.Fatal("lost work or device slot", pending)
	}
	if mode == "wrong-call" || mode == "wrong-body" || mode == "unknown" {
		state, err := d.svc.store.LoadRoom()
		if err != nil || state.Members[0].ReadThrough != 1 || pending.WorkContinuation.State != "blocked" || pending.Agent.Turn.EndKind != "" || len(calls) != 0 {
			t.Fatal("accepted mismatched exit", pending, err)
		}
		return
	}
	if isolated {
		if !pending.SessionResetRequired || pending.Agent.Turn.Status != "interrupted" || pending.WorkContinuation.State != "blocked" || !d.proxy.Status().Isolated(first.ID, first.Member, first.Binding.Generation) || len(calls) != 0 {
			t.Fatal("isolated operation was not paused", pending, pending.Agent.Turn)
		}
	} else if pending.Agent.Turn.EndKind != memberWorkInterrupted {
		t.Fatal("missing interruption", pending.Error, pending.Agent.Turn)
	}
	if restart {
		old := d.m
		if err := old.close(); err != nil {
			t.Fatal(err)
		}
		d.m = directTestManager(t, image, old.defaultRuntime)
		d.m.config, d.m.workers = old.config, old.workers
		d.svc = openRoomOK(t, d.m, roomSummary{RoomIdentity: d.id.RoomIdentity}, "restart")
	} else if published || mode == "after" {
		d.reopenRecovery(t)
	}
	if isolated {
		state := settled(1)
		if !state.SessionResetRequired || state.Agent.TurnNumber != 1 || len(calls) != 0 {
			t.Fatal("unexpected automatic recovery", state)
		}
		if _, err := d.svc.control(ctx, apiRequest{Caller: humanCaller, AgentID: d.id.AgentID, MembershipID: d.id.MembershipID}, "enable"); err != nil {
			t.Fatal(err)
		}
	} else if mode == "pause" || mode == "stop" || mode == "revoke" {
		req := apiRequest{Caller: humanCaller, AgentID: d.id.AgentID, MembershipID: d.id.MembershipID}
		var err error
		switch mode {
		case "pause":
			_, err = d.svc.control(ctx, req, "pause")
		case "stop":
			req.WorkID, req.ExpectedRevision = first.Work, pending.WorkContinuation.Revision
			_, err = d.svc.control(ctx, req, "cancel")
		case "revoke":
			err = d.proxy.Revoke()
		}
		if err != nil {
			t.Fatal(err)
		}
		if mode != "stop" {
			d.elapseWorkBackoff(t)
		}
		d.reopenRecovery(t)
		s := waitMember(t, ctx, d.svc.target(d.id.MembershipID), d.id, func(s MemberStatus) bool { return s.Paused || s.Error != "" || s.WorkContinuation == nil || s.Active })
		work := recoveryWork(t, d)
		if s.Active || s.Agent.TurnNumber != 1 || work.AutoResumeAttempts != 0 || (work.Closure != nil) != (mode == "stop") || len(calls) != 0 {
			t.Fatal("unexpected redispatch", s)
		}
		if mode != "pause" {
			return
		}
		if _, err = d.svc.control(ctx, req, "enable"); err != nil {
			t.Fatal(err)
		}
	} else {
		d.elapseWorkBackoff(t)
	}
	if mode == "update-before-grant" {
		select {
		case <-received:
		case <-ctx.Done():
			t.Fatal("no recovered receipt")
		}
		d.post(t, correction)
		close(changed)
		done := settled(2)
		room, err := d.svc.store.LoadRoom()
		if err != nil || room.LatestSeq != 2 || room.Members[0].ReadThrough != 1 || done.WorkContinuation == nil || done.WorkContinuation.WorkID != first.Work || d.proxy.Status().Capacity != 1 {
			t.Fatal("lost correction or unresolved work", done, err)
		}
		return
	}
	turns := uint64(2)
	if missing {
		failed := settled(2)
		if failed.Agent.Turn.EndKind != memberHistoryMissing {
			t.Fatal("missing exit", failed.Error)
		}
		d.reopenRecovery(t)
		d.elapseWorkBackoff(t)
		turns++
	}
	var grants uint64
	if mode == "pause" || isolated {
		grants = 1
	} // Explicit enable grants exactly one retry.
	done := settled(turns)
	work := recoveryWork(t, d)
	if isolated {
		dir := filepath.Join(d.svc.store.dir, "agents", d.id.MembershipID, first.Binding.Generation)
		old, err := readRemote(dir)
		if err != nil || !old.Isolated || old.Operation != first.ID || old.Request != link.Digest(first) || (remoteFactory{}).CheckResume(dir) != errRemoteIsolated {
			t.Fatal("lost original isolation after manual recovery", err, old)
		}
	}
	if done.WorkContinuation != nil || done.Agent.TurnNumber != turns || work.WorkID != first.Work || work.Closure == nil ||
		work.Closure.Execution != work.CurrentExecution || work.Closure.EndKind != "end_turn" || work.AutoResumeAttempts != int(turns-1) || work.RetryGrants != grants ||
		len(calls) != int(turns-1) || d.proxy.Status().Capacity != 1 {
		t.Fatal("wrong work closure", done, work)
	}
	room, err := d.svc.store.LoadRoom()
	expected := []string{question, "OLD"}
	through := uint64(1)
	if extra {
		expected = []string{question, correction, "NEW"}
		through = 2
	}
	if mode == "withdraw" {
		expected = expected[:2]
	}
	if published {
		expected = []string{question, "FIRST", "SECOND"}
	}
	if err != nil || room.Members[0].ReadThrough != through || len(room.Messages) != len(expected) {
		t.Fatal("wrong consumption or publication", room.LatestSeq, err)
	}
	for i, m := range room.Messages {
		if m.Text != expected[i] {
			t.Fatal("wrong publication", i, m.Text)
		}
	}
	if published || restart {
		d.reopenRecovery(t)
		if w := recoveryWork(t, d); w.Revision != work.Revision || w.Closure == nil || *w.Closure != *work.Closure {
			t.Fatal("work closed twice")
		}
	}
}
