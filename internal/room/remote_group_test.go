package room

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/collaboration/workerlink/server"
	"github.com/go-aie/teamx/internal/inputstream"
)

func createTestGroup(t *testing.T, m *roomManager, selection roomSelection) roomSummary {
	t.Helper()
	a := m.config.access
	r, err := a.bindSpaceRequest(httptest.NewRequest("POST", "/v1/rooms/create", nil), a.subject())
	if err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	room, err := m.createForOperator(r, humanCaller, selection)
	if err != nil {
		t.Fatal(err)
	}
	return room
}

func TestRemoteGroupSelection(t *testing.T) {
	var card collaborationStartup
	card.SourceAuthor.ID = humanCaller.ID
	p := controlledRemote(t, card, 1)
	status := p.Status()
	root := t.TempDir()
	m := directTestManager(t, root, testTeamDefinition(t).Runtime)
	a := workerTestAccess(t.TempDir(), status.Scope)
	m.config.access, m.config.unifiedInputs = a, true
	m.workers = &spaceWorkers{access: a, devices: map[string]*remoteWorker{status.Device: p}}
	selection := roomSelection{CreateID: "mixed", Group: &roomGroupSelection{Scheduling: schedulingParallel, Members: []roomMemberTarget{{AgentID: "local"}, {AgentID: "Bob", Device: status.Device}, {AgentID: "Charlie", Device: status.Device}}}}
	for _, s := range []roomSelection{
		{Group: selection.Group, TeamID: "sample"},
		{Group: selection.Group, IsDirect: true},
		{Group: selection.Group, Collaboration: true},
		{Group: selection.Group, MemberReads: true},
		{Group: selection.Group, MemberDevice: status.Device},
		{Group: &roomGroupSelection{Members: []roomMemberTarget{{AgentID: "Bob"}, {AgentID: "Bob"}}}},
	} {
		if validSelection(s) {
			t.Fatal("ambiguous source accepted", s)
		}
	}
	if w := managerHTTP(m, "/v1/rooms/create", roomCreateRequest{ServiceEpoch: m.epoch, Caller: humanCaller, roomSelection: selection}); w.Code != 400 {
		t.Fatal("accepted client-supplied roster", w.Code)
	}
	r := httptest.NewRequest(http.MethodPost, "/v1/rooms/create", nil)
	scope := authorizedSpace{Subject: a.subject(), SpaceContext: a.space}
	scope.SpaceID = "other"
	if _, err := m.createForOperator(r.WithContext(context.WithValue(r.Context(), spaceContextKey{}, scope)), humanCaller, selection); !errors.Is(err, ErrIdentity) {
		t.Fatal("wrong Space", err)
	}
	r, err := a.bindSpaceRequest(r, a.subject())
	if err != nil {
		t.Fatal(err)
	}
	wrong := humanCaller
	wrong.ID = "other"
	if _, err := m.createForOperator(r, wrong, selection); !errors.Is(err, ErrIdentity) {
		t.Fatal("wrong operator", err)
	}
	selection.Group.Members[2].Device = link.Fingerprint("unknown")
	if _, err := m.createForOperator(r, humanCaller, selection); !errors.Is(err, ErrIdentity) || !strings.Contains(err.Error(), "Charlie") || len(m.index.Rooms) != 0 {
		t.Fatal("partial reservation", err)
	}
	selection.Group.Members[2].Device = status.Device
	// Stop immediately after reserving the frozen Room and its member identities.
	m.defaultRuntime.DSH.BinaryPath = filepath.Join(root, "missing-dsh")
	e, err := m.prepare(selection)
	if err != nil {
		t.Fatal(err)
	}
	original := e.Initialization.Config
	missing := original
	missing.Runtime = nil
	if validateInitialization(e, roomInitialization{Config: missing}) == nil {
		t.Fatal("mixed Room accepted without a DSH runtime")
	}
	for _, corrupt := range []func(*managedMember){
		func(v *managedMember) { v.Runner = original.Members[1].Runner },
		func(v *managedMember) { v.Runner.MemberReads = true },
		func(v *managedMember) { v.Instructions = remoteAssistantRole },
		func(v *managedMember) {
			v.ModelSelection = &modelSelection{Mode: "default"}
			v.ModelSelectionVersion = 1
		},
		func(v *managedMember) { v.ToolEnv = map[string]string{"SECRET": "unsafe"} },
		func(v *managedMember) { v.Workspace = original.Members[0].Workspace },
	} {
		c := original
		c.Members = slices.Clone(c.Members)
		corrupt(&c.Members[2])
		if validateInitialization(e, roomInitialization{Config: c}) == nil {
			t.Fatal("accepted modified group binding")
		}
	}
	next := m.index
	next.Rooms = append(next.Rooms, e)
	if err = m.saveIndex(next); err != nil {
		t.Fatal(err)
	}
	if err = m.close(); err != nil {
		t.Fatal(err)
	}
	if err = p.Revoke(); err != nil {
		t.Fatal(err)
	}
	m = directTestManager(t, root, nil)
	m.config.access, m.config.unifiedInputs = a, true
	m.workers = &spaceWorkers{access: a, devices: map[string]*remoteWorker{status.Device: p}}
	room := createTestGroup(t, m, selection)
	if room.RoomIdentity != e.RoomIdentity || createTestGroup(t, m, selection) != room || len(m.index.Rooms) != 1 {
		t.Fatal("lost creation receipt")
	}
	selection.Group.Members[1], selection.Group.Members[2] = selection.Group.Members[2], selection.Group.Members[1]
	if _, err := m.createForOperator(r, humanCaller, selection); !errors.Is(err, ErrConflict) {
		t.Fatal("reordered selection accepted", err)
	}
	c, state := readManagedRoom(t, m, room)
	if c.Scheduling != schedulingParallel || state.IsDirect || state.LatestSeq != 0 || len(state.Members) != 3 {
		t.Fatal("wrong restored Room")
	}
	for i, v := range state.Members {
		if v != original.Members[i].MemberState {
			t.Fatal("member replaced on retry", i)
		}
	}
	state.Members[1].Runner.Host = "different"
	if validateManagedSnapshot(c, state) == nil {
		t.Fatal("wrong host accepted")
	}
	state.Members[1].Runner = state.Members[2].Runner
	if state.validate() == nil {
		t.Fatal("crossed profiles")
	}
	tasks := map[string][]string{}
	if m.remoteOccupancy(tasks)[status.Device] != 0 || len(tasks[status.Device]) != 2 || !m.catalog.Load().rooms[0].RemoteCodex {
		t.Fatal("device associations confused with occupancy", tasks)
	}
	if _, err := m.startWorkspaceApply(workspaceRequest(t, m, room, workspaceConfig{Root: "shared"})); !errors.Is(err, ErrRequest) {
		t.Fatal("shared workspace allowed", err)
	}
	svc := openRoomOK(t, m, room, "open")
	if err := svc.memberBackend(c.Members[0].Runner).CheckRun(); !errors.Is(err, errMissingDSH) {
		t.Fatal("missing local launcher must leave history readable and block execution", err)
	}
	for _, member := range c.Members[1:] {
		id := MemberIdentity{RoomIdentity: room.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}
		b := svc.memberBackend(member.Runner)
		if !b.matchesRemoteMember(id) || b.model != nil || b.runtimeBinding().tools != link.MemberTools {
			t.Fatal("changed binding", member.AgentID)
		}
		if release, err := b.reserveTurn(id); err == nil {
			release()
			t.Fatal("revoked device admitted")
		}
	}
}

func TestRemoteMemberBuiltinModelInventory(t *testing.T) {
	m, control, config := onlineModelManagerWithEntries(t, "daily")
	config.Server.DataDir = &m.store.dir
	var card collaborationStartup
	card.SourceAuthor.ID = humanCaller.ID
	p := controlledRemote(t, card, 1)
	status := p.Status()
	a := workerTestAccess(t.TempDir(), status.Scope)
	m.config.access, m.config.unifiedInputs = a, true
	m.workers = &spaceWorkers{access: a, devices: map[string]*remoteWorker{status.Device: p}}
	sel := directSelection("external")
	sel.MemberDevice = status.Device
	remote, err := m.create(sel)
	if err != nil {
		t.Fatal(err)
	}
	if saved, _ := readManagedRoom(t, m, remote); saved.Runtime != nil {
		t.Fatal("external member inherited the builtin model")
	}
	local, err := m.create(directSelection("builtin"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := loadModelExecution(config); err != nil {
		t.Fatal(err)
	}
	profiles, err := modelExecutionProfiles(config)
	if err != nil || len(profiles) != 2 {
		t.Fatal("expected the default and one local launcher", len(profiles), err)
	}
	m.mu.Lock()
	refs, err := control.referencesLocked()
	m.mu.Unlock()
	if err != nil || len(refs) != 1 || refs[0].RoomIdentity != local.RoomIdentity {
		t.Fatal("incorrect local model references", refs, err)
	}
	if checkExternalRooms(config) == nil {
		t.Fatal("existing DSH room accepted without a local runtime")
	}
}

func TestRemoteGroupConversation(t *testing.T) {
	jobs := make(chan link.Job, 2)
	execute := func(ctx context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
		fail := func(v ...any) (agent.TurnResult, error) { t.Error(v...); return agent.TurnResult{}, ErrRequest }
		if j.Member != link.MemberOwner(j.Binding) || j.Assignment != "" || j.Tools != "" || !strings.Contains(j.Instructions, groupMemberRole) || !strings.Contains(j.Instructions, "Current conversation: group") || len(j.Prompt) != 1 || strings.Contains(j.Prompt[0].Text, "private conversation") {
			return fail("wrong group instructions")
		}
		var dir inputstream.Directory
		if j.Inbox == nil || j.Selection != "" || json.Unmarshal([]byte(*j.Inbox), &dir) != nil || len(dir.Streams) != 1 || dir.Streams[0].Ref != roomStreamRef(j.Binding.MemberIdentity) || strings.Contains(*j.Inbox, "group-question") {
			return fail("wrong group directory")
		}
		page, err := send(ctx, link.Event{Kind: "inbox_read", Call: j.Call, Input: fmt.Sprintf(`{"stream_ref":%q}`, dir.Streams[0].Ref)})
		if err != nil || page.Page == nil || !strings.Contains(page.Page.Body, "group-question") {
			return fail("missing group page", err)
		}
		if proof, err := send(ctx, link.Event{Kind: "proof", Call: j.Call, Body: page.Page.Body}); err != nil || proof.Failure != "" {
			return fail("proof", err, proof.Failure)
		}
		list, err := send(ctx, link.Event{Kind: "cli", Call: "list", Args: []string{"history_list"}, Input: "{}"})
		var history historyDirectory
		if err != nil || json.Unmarshal([]byte(list.Output), &history) != nil || len(history.Streams) != 1 {
			return fail("group history", err)
		}
		if strings.Contains(j.Prompt[0].Text, `display name in this Room is "Bob"`) {
			receipt, err := send(ctx, link.Event{Kind: "cli", Call: "answer", Args: []string{"send"}, Input: `{"text":"@Charlie please read silently","reply_to":1}`})
			if err != nil || receipt.Output == "" {
				return fail("publish", err, receipt.Failure)
			}
		}
		select {
		case jobs <- j:
		case <-ctx.Done():
			return fail(ctx.Err())
		}
		return agent.TurnResult{StopReason: "end_turn"}, nil
	}
	d := newRemoteInstance(t, false, "current", func(p *server.Proxy, key string, scope link.Scope) {
		ts := httptest.NewTLSServer(p)
		t.Cleanup(ts.Close)
		connectMixedMember(t, ts, p, key, scope, execute)
	})
	m := d.m
	device := d.proxy.Status().Device
	if w := managerHTTP(m, "/v1/rooms/rename", roomRenameRequest{m.epoch, humanCaller, d.id.RoomIdentity, "Bob", "个人助理"}); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	ensureAssistant(t, m)
	sel := directSelection("charlie")
	sel.MemberDevice, sel.Name = device, "Charlie"
	if _, err := m.create(sel); err == nil {
		t.Fatal("unnamed request adopted a named instance")
	}
	sel.MemberChoice = reportedChoice(d.proxy.Status().ForRuntime("writer"))
	createDirectConversation(t, m, sel)
	choices := assistantChoices(t, m)
	room := chooseAssistants(t, m, "group", 200, *choices[1].Source, *choices[0].Source)
	svc := openRoomOK(t, m, room, "open-group")
	changeGroupForTest(t, m, groupChangeRequest{ServiceInfo: svc.info, Caller: humanCaller, RosterVersion: 1, Invite: choices[2].Source}, 200)
	c, _ := readManagedRoom(t, m, room)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	id := func(i int) MemberIdentity {
		return MemberIdentity{RoomIdentity: room.RoomIdentity, AgentID: c.Members[i].AgentID, MembershipID: c.Members[i].MembershipID}
	}
	control := func(i int, action string) {
		if _, err := svc.control(ctx, apiRequest{Caller: humanCaller, AgentID: id(i).AgentID, MembershipID: id(i).MembershipID}, action); err != nil {
			t.Fatal(err)
		}
	}
	for i := range c.Members {
		control(i, "pause")
	}
	remoteDM{m, svc, d.proxy, id(1)}.checkPlatformDenied(t)
	if !canUseTools(c.Members[0].MemberState) || !canReceiveNotifications(c.Members[0].MemberState) {
		t.Fatal("remote peer disabled local permissions")
	}
	msg := PostMessage{RoomIdentity: room.RoomIdentity, Caller: humanCaller, Text: "group-question", ClientMessageID: rand.Text(), Attachments: []RoomAttachmentInput{{ID: "img_" + strings.Repeat("a", 32)}}}
	if _, err := svc.postMessage(ctx, msg); !errors.Is(err, ErrRequest) {
		t.Fatal("attachment", err)
	}
	msg.Attachments = nil
	if _, err := svc.postMessage(ctx, msg); err != nil {
		t.Fatal(err)
	}
	msg.Caller, msg.Text = agentCallerIdentity(id(1)), "untrusted"
	if _, err := svc.postMessage(ctx, msg); !errors.Is(err, ErrRequest) {
		t.Fatal("unproved send", err)
	}
	msg.Caller, msg.Text = agentCallerIdentity(id(0)), "local reply"
	if _, err := svc.postMessage(ctx, msg); err != nil {
		t.Fatal("local send", err)
	}
	received := func(i int) link.Job {
		control(i, "run")
		status := waitMember(t, ctx, svc.target(id(i).MembershipID), id(i), func(s MemberStatus) bool { return !s.Active && (s.Paused || s.Agent != nil && s.Agent.TurnNumber > 0) })
		if status.Error != "" || status.Paused {
			t.Fatal("remote turn", i, status.Error)
		}
		select {
		case j := <-jobs:
			if j.Binding.MemberIdentity != id(i) || !strings.Contains(j.Prompt[0].Text, `"`+m.agentNames.name(id(i))+`"`) {
				t.Fatal("wrong dispatch")
			}
			return j
		case <-ctx.Done():
			t.Fatal(ctx.Err())
			return link.Job{}
		}
	}
	bob := received(1)
	charlie := received(2)
	if bob.Runtime != "current" || charlie.Runtime != "writer" {
		t.Fatal("misrouted same-device members")
	}
	if !strings.Contains(bob.Prompt[0].Text, "Only send(text) publishes") || !strings.Contains(charlie.Prompt[0].Text, "Only mcp__teamx__send(text) publishes") {
		t.Fatal("group reply guidance did not match the selected tools")
	}
	v, err := svc.store.LoadRoom()
	if err != nil || v.LatestSeq != 3 || v.Members[0].ReadThrough != 0 || v.Members[1].ReadThrough != 2 || v.Members[2].ReadThrough != 3 || v.Messages[2].AuthorMembershipID != id(1).MembershipID || len(v.Messages[2].Mentions) != 1 || v.Messages[2].Mentions[0].MembershipID != id(2).MembershipID {
		t.Fatal("wrong authorship, mention or read cursors", err, v.Members, v.Messages)
	}
	if dm, err := d.svc.store.LoadRoom(); err != nil || dm.LatestSeq != 0 {
		t.Fatal("group input leaked to DM", err)
	}
	if err = m.close(); err != nil {
		t.Fatal(err)
	}
	restored := directTestManager(t, m.store.dir, nil)
	restored.config.access, restored.config.unifiedInputs, restored.workers = m.config.access, true, m.workers
	opts := SessionOptions{MemberIdentity: id(1), StatePath: filepath.Join(restored.roomDir(room.RoomID), "agents", id(1).MembershipID, "session.json")}
	dir := filepath.Join(filepath.Dir(opts.StatePath), bob.Binding.Generation)
	path := filepath.Join(dir, "remote.json")
	saved, err := readRemote(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !saved.CodexInbox || saved.legacyCodexThread() {
		t.Fatal("lost thread registration")
	}
	// Replay a crash between successful send and local recording of the exit.
	saved.Operation, saved.Request = bob.ID, link.Digest(bob)
	saved.Publication = &memberPublication{ID: v.Messages[2].ClientMessageID, Operation: bob.ID, Message: memberMessage{Text: v.Messages[2].Text, ReplyTo: 1}}
	for _, change := range []func(*remoteSession){
		func(s *remoteSession) { s.Device = link.Fingerprint("different") },
		func(s *remoteSession) { s.Choice.Runtime = "older" },
		func(s *remoteSession) { s.Binding.MemberIdentity = id(2); s.Member = charlie.Member },
		func(s *remoteSession) { s.Binding.Generation = "wrong-generation" },
		func(s *remoteSession) { s.Request = link.Digest(charlie) },
		func(s *remoteSession) { s.Host = "other" },
		func(s *remoteSession) { s.Tools = link.MemberReadTools },
		nil,
	} {
		pending := saved
		if change != nil {
			change(&pending)
		}
		if err := restored.store.save(path, pending, 128<<10); err != nil {
			t.Fatal(err)
		}
		err := restored.checkRoomSettled(room.RoomID)
		if (err == nil) != (change == nil) {
			t.Fatal("incorrect exit reconciliation", err)
		}
		var disk remoteSession
		if err := readSnapshot(path, &disk, 128<<10); err != nil || (disk.Operation == "") != (change == nil) || (disk.Publication == nil) != (change == nil) {
			t.Fatal("lost pending evidence", err)
		}
	}

	// No listener is required to inspect either member after a restart.
	restored.workers = nil
	reopened := openRoomOK(t, restored, room, "reopen")
	members, err := reopened.members(t.Context())
	if err != nil || len(members.Members) != 3 {
		t.Fatal("offline restart", err)
	}
	for i, peer := range members.Members[1:] {
		if peer.Runner != c.Members[i+1].Runner || peer.Remote == nil || peer.Remote.Issue == "" || peer.UnreadCount != 0 {
			t.Fatal("lost offline binding or cursor", peer)
		}
	}
	changeGroupForTest(t, restored, groupChangeRequest{ServiceInfo: reopened.info, Caller: humanCaller, RosterVersion: 2, Remove: &deletionMember{id(2).AgentID, id(2).MembershipID}}, 200)
	if _, err := reopened.store.LoadAgent(id(2)); !errors.Is(err, ErrIdentity) {
		t.Fatal("removed offline member still has access", err)
	}
}
