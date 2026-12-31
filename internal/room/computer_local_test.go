package room

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/computer"
	"github.com/go-aie/teamx/internal/computer/browser"
)

// A fake device exercises TeamX's real preference, Session and HTTP MCP paths.
// It has no native process or desktop side effects.
type fakeLocalComputer struct {
	owner   computer.Owner
	member  MemberIdentity
	grant   localComputerGrant
	scopes  map[computer.Scope]bool
	calls   []computer.Call
	callErr error
}

func newFakeLocalComputer(t *testing.T, x *computerMembers, id MemberIdentity) *fakeLocalComputer {
	t.Helper()
	var tools []computer.Tool
	for _, name := range []string{"cua_get_api_reference", "cua_run_code", "cua_reset"} {
		tools = append(tools, computer.Tool{Name: name, NativeName: name, ReadOnly: name == "cua_get_api_reference", RequiresImages: name == "cua_run_code", Definition: json.RawMessage(`{"name":"` + name + `","inputSchema":{"type":"object"},"vendor_extension":{"preserved":true}}`)})
	}
	contract, err := computer.NewContract("local", map[string]string{"fake": "1"}, tools)
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeLocalComputer{owner: x.connection.owner, member: id, grant: localComputerGrant{DeviceID: "test-mac", Version: 1, Contract: contract, Available: true}, scopes: map[computer.Scope]bool{}}
	x.local = f
	return f
}
func (f *fakeLocalComputer) Grant(owner computer.Owner, member MemberIdentity, access string) (localComputerGrant, error) {
	if owner != f.owner || member != f.member {
		return localComputerGrant{}, ErrIdentity
	}
	return f.grant, nil
}
func (f *fakeLocalComputer) Begin(_ context.Context, owner computer.Owner, member MemberIdentity, scope computer.Scope, cap computerCapability) error {
	if _, err := f.Grant(owner, member, cap.Access); err != nil {
		return err
	}
	if f.scopes[scope] {
		return ErrBusy
	}
	f.scopes[scope] = true
	return nil
}
func (f *fakeLocalComputer) Call(_ context.Context, owner computer.Owner, member MemberIdentity, cap computerCapability, call computer.Call) (json.RawMessage, error) {
	if _, err := f.Grant(owner, member, cap.Access); err != nil {
		return nil, err
	}
	if !f.scopes[call.Scope] {
		return nil, ErrIdentity
	}
	f.calls = append(f.calls, call)
	if f.callErr != nil {
		return nil, f.callErr
	}
	return json.RawMessage(`{"content":[{"type":"text","text":"fake device result"}],"vendor_result":true}`), nil
}
func (f *fakeLocalComputer) Settle(_ context.Context, owner computer.Owner, member MemberIdentity, scope computer.Scope, _ bool) error {
	// Settlement of unrelated AIO memberships must be a no-op.
	if owner != f.owner || member != f.member {
		return nil
	}
	for s := range f.scopes {
		if scope.Matches(s) {
			delete(f.scopes, s)
		}
	}
	return nil
}

func requestComputerTarget(t *testing.T, x *computerMembers, id MemberIdentity, target, device string) memberComputerChange {
	t.Helper()
	return changeComputerTarget(t, x, id, target, device, "", nil)
}
func requestBrowserTarget(t *testing.T, x *computerMembers, id MemberIdentity, device string, version uint64) memberComputerChange {
	t.Helper()
	return changeComputerTarget(t, x, id, "local", device, "browser", &version)
}
func changeComputerTarget(t *testing.T, x *computerMembers, id MemberIdentity, target, device, access string, grant *uint64) memberComputerChange {
	t.Helper()
	m, err := x.preference(id, x.memberDirectory(id))
	if err != nil {
		t.Fatal(err)
	}
	op, err := x.request(memberComputerInput{MemberIdentity: id, Caller: Caller{Author: Author{Kind: "human", ID: x.connection.owner.OwnerID}}, ServiceEpoch: x.connection.service.ServiceEpoch, ExpectedVersion: m.ComputerSettingsVersion, OperationID: newComputerID(), Target: target, DeviceID: device, Access: access, ExpectedGrant: grant}, x.connection.owner.OwnerID)
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		x.advance()
		x.mu.Lock()
		op = x.changes[op.ID]
		x.mu.Unlock()
		if op.Status == "completed" {
			return op
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatal("change did not complete", op)
	return op
}

func localComputerFixture(t *testing.T) (*computerAgentFixture, *fakeLocalComputer) {
	t.Helper()
	state := historyRoom(1, "inspect fake computer")
	state.IsDirect = true
	state.InputLog = &roomLogRoot{Version: 1}
	h := newRoomHarnessWithTimeout(t, state, nil, 10*time.Second)
	id := h.memberID("A", "generation-A")
	a := AgentSnapshot{Version: formatVersion, MemberIdentity: id, InputStateRef: "input-state.json", TurnNumber: 1, Turn: &TurnRecord{Number: 1, Status: "running", SnapshotSeq: state.LatestSeq}}
	if err := h.store.SaveAgent(a); err != nil {
		t.Fatal(err)
	}
	p, err := h.store.openPlatformInputStorage(id, storageAdapters())
	if err != nil {
		t.Fatal(err)
	}
	svc := &service{unifiedInputs: true, inputAdapters: storageAdapters(), store: h.store, info: ServiceInfo{RoomIdentity: h.id, ServiceEpoch: "fixture"}, room: h.addr}
	input, err := newInputSession(h.ctx, svc, p, "fixture-session", 1, false, func(ctx context.Context) error { return ctx.Err() })
	if err != nil {
		t.Fatal(err)
	}
	c, settings := connectionController(t, filepath.Join(t.TempDir(), "config.toml"), func(string, string, string) (computer.ManagedProvider, error) {
		t.Fatal("Local reached AIO provider")
		return nil, nil
	})
	svc.settings = settings
	x, err := newComputerMembers(c, nil, svc)
	if err != nil {
		t.Fatal(err)
	}
	c.members = x
	t.Cleanup(func() { _ = x.host.Close(context.Background()) })
	fake := newFakeLocalComputer(t, x, id)
	requestComputerTarget(t, x, id, "local", "test-mac")
	opts := SessionOptions{MemberIdentity: id, StatePath: filepath.Join(h.store.dir, "agents", id.MembershipID, "session.json")}
	cap, err := x.prepareModel(h.ctx, opts, input.execution.Generation, true, false, "deepseek-v4.1-flash-1017")
	if err != nil {
		t.Fatal(err)
	}
	if err = x.beginTurn(h.ctx, opts, input.execution.Generation, 1, cap); err != nil {
		t.Fatal(err)
	}
	access, token, _ := historyAccess(t, input)
	return &computerAgentFixture{h: h, input: input, c: c, x: x, access: access, token: token, capability: cap, opts: opts}, fake
}

func TestComputerLocalTargetMCPAndAIOIndependence(t *testing.T) {
	f, fake := localComputerFixture(t)
	before := f.capability
	if f.c.current.Load().Enabled || before.Target != "local" {
		t.Fatal("Local must work with AIO disabled", before)
	}
	checkTools := func() {
		t.Helper()
		names := computerToolNames(t, f.request(t, f.token, "discover", "tools/list", "", nil))
		for _, name := range []string{"computer_status", "cua_get_api_reference", "cua_run_code", "cua_reset"} {
			if names[name] == nil {
				t.Fatal("missing", name, names)
			}
		}
		if !strings.Contains(string(names["cua_run_code"]), "vendor_extension") {
			t.Fatal("native contract lost")
		}
	}
	checkTools()
	// Simulate an AIO configuration transaction in progress. It must not fence
	// this Local Session's frozen tools, turn, or original call identity.
	cfg := *f.c.current.Load()
	cfg.Enabled = true
	cfg.Version++
	f.c.current.Store(&cfg)
	f.c.mu.Lock()
	f.c.journal.Operations = append(f.c.journal.Operations, computerChange{ID: newComputerID(), Status: "applying"})
	f.c.mu.Unlock()
	checkTools()
	cap, err := f.x.desired(f.opts.MemberIdentity, f.h.store.dir, true)
	if err != nil || cap != before {
		t.Fatal("AIO changed Local capability", cap, err)
	}
	out := f.request(t, f.token, "local-reference", "tools/call", "cua_get_api_reference", map[string]any{})
	if strings.Contains(string(out["result"]), `"isError":true`) || len(fake.calls) != 1 {
		t.Fatal(out, fake.calls)
	}
	f.c.mu.Lock()
	f.c.journal.Operations = nil
	f.c.mu.Unlock()
	op := computerChange{ID: newComputerID()}
	if err := f.x.prepareGlobal(f.h.ctx, &op); err != nil || len(op.Members) != 0 {
		t.Fatal("AIO global operation included Local", op, err)
	}
	if _, err := f.x.display(f.h.ctx, f.opts.MemberIdentity); !computer.Is(err, computer.Disabled) {
		t.Fatal("Local exposed AIO display", err)
	}
	if err := f.x.finish(f.opts.MemberIdentity, f.input.execution.Generation, 1); err != nil {
		t.Fatal(err)
	}
	if len(fake.scopes) != 0 {
		t.Fatal("Local turn did not settle")
	}
	out = f.request(t, f.token, "late-call", "tools/call", "cua_run_code", map[string]any{"code": "fake"})
	if !strings.Contains(string(out["result"]), `"isError":true`) || len(fake.calls) != 1 {
		t.Fatal("closed turn executed", out)
	}
}

func TestComputerLocalFreezeAuthorizationModelAndOffline(t *testing.T) {
	parallelFixtureTest(t)
	f, fake := localComputerFixture(t)
	noTools := func() {
		t.Helper()
		names := computerToolNames(t, f.request(t, f.token, "discover", "tools/list", "", nil))
		for name := range names {
			if strings.HasPrefix(name, "cua_") {
				t.Fatal("unauthorized CUA tool", name)
			}
		}
	}
	fake.grant.Available = false
	desired, err := f.x.desired(f.opts.MemberIdentity, f.h.store.dir, true)
	if err != nil || desired != f.capability {
		t.Fatal("offline mutated capability", desired, err)
	}
	out := f.request(t, f.token, "offline", "tools/call", "cua_run_code", map[string]any{})
	if !strings.Contains(string(out["result"]), "computer_unavailable") || len(fake.calls) != 0 {
		t.Fatal(out)
	}
	out = f.request(t, f.token, "status", "tools/call", "computer_status", map[string]any{})
	if !strings.Contains(string(out["result"]), "device_unavailable") {
		t.Fatal("offline status missing", out)
	}
	fake.grant.Available = true
	fake.grant.Version++
	noTools()
	if _, err := f.x.prepareModel(f.h.ctx, f.opts, f.input.execution.Generation, true, true, "deepseek-v4.1-flash-1017"); !computer.Is(err, computer.ContractMismatch) {
		t.Fatal("old Session acquired new grant", err)
	}
	fake.grant.Version--
	fake.grant.Contract.Versions["fake"] = "2"
	contract, err := computer.NewContract("local", fake.grant.Contract.Versions, fake.grant.Contract.Tools)
	if err != nil {
		t.Fatal(err)
	}
	fake.grant.Contract = contract
	noTools()
	unverified, err := f.x.prepareModel(f.h.ctx, f.opts, "unverified", true, false, "other-vision-model")
	if err != nil || unverified.Enabled {
		t.Fatal("unverified model enabled Local", err)
	}
	// A text-only model freezes no CUA capability at all.
	cap, err := f.x.prepareModel(f.h.ctx, f.opts, "text-model", false, false, "deepseek-v4.1-flash-1017")
	if err != nil || cap.Enabled {
		t.Fatal("text-only model enabled Local", cap, err)
	}
	if err := f.c.writer.Save(computerSnapshotPath(f.opts, f.input.execution.Generation), cap, maxPrivateFileBytes); err != nil {
		t.Fatal(err)
	}
	noTools()
	fake.member.MembershipID = "other-membership"
	noTools()
	f.x.local = nil
	noTools()
}

func TestComputerLocalMemberHTTPCompatibilityAndPersistence(t *testing.T) {
	parallelFixtureTest(t)
	f, _ := localComputerFixture(t)
	id := f.opts.MemberIdentity
	m, err := f.x.preference(id, f.h.store.dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, payload := range []string{
		`"enabled":false`, // old client cannot overwrite Local
		`"target":"local","device_id":"test-mac","enabled":true`,
		`"target":"aio","enabled":false`,
		`"target":"local","device_id":"other-device"`,
		`"target":"off","device_id":"test-mac"`,
		`"target":"local","device_id":"test-mac"`, // new client, omitted legacy flag
	} {
		raw := `{"room_id":"` + id.RoomID + `","room_instance":"` + id.RoomInstance + `","agent_id":"` + id.AgentID + `","membership_id":"` + id.MembershipID + `","caller":{"kind":"human","id":"owner"},"service_epoch":"` + f.c.service.ServiceEpoch + `","expected_version":1,"operation_id":"` + newComputerID() + `",` + payload + `}`
		r := httptest.NewRequest("POST", "/v1/members/computer", strings.NewReader(raw))
		r = r.WithContext(context.WithValue(r.Context(), spaceContextKey{}, authorizedSpace{Subject: userSubject{UserID: "owner"}}))
		w := httptest.NewRecorder()
		serveMemberComputer(w, r, f.x)
		if payload == `"target":"local","device_id":"test-mac"` {
			if w.Code != 202 {
				t.Fatal("new target request rejected", w.Code, w.Body.String())
			}
		} else if w.Code < 400 {
			t.Fatal("accepted unsafe settings", payload, w.Body.String())
		}
	}
	pref, err := f.x.preference(id, f.h.store.dir)
	if err != nil || !reflect.DeepEqual(pref, m) {
		t.Fatal("rejected request changed preference", pref, err)
	}
	if err := f.x.host.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	reopened, err := newComputerMembers(f.c, nil, f.input.service)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.host.Close(context.Background())
	saved, err := reopened.preference(id, f.h.store.dir)
	if err != nil || saved.ComputerTarget != "local" || saved.ComputerDeviceID != "test-mac" || saved.ComputerEnabled {
		t.Fatal("Local preference lost on restart", saved, err)
	}
}

func TestComputerLocalManagedRotationAndAIOPreservation(t *testing.T) {
	parallelFixtureTest(t)
	m, c, x, _ := managedComputerFixture(t)
	room := createDirectConversation(t, m, directSelection("local-member"))
	id := modelMember(t, m, room)
	newFakeLocalComputer(t, x, id)
	applyMemberComputer(t, x, id, true)
	_ = openOK(t, m, room.RoomIdentity, "local-open")
	svc, _ := m.runtimeServiceLocked(id.RoomIdentity)
	managedPost(t, m, svc, "before-local")
	waitMember(t, context.Background(), svc.target(id.MembershipID), id, func(s MemberStatus) bool { return !s.Active && s.Agent.TurnNumber >= 1 })
	opts := SessionOptions{MemberIdentity: id, StatePath: filepath.Join(svc.store.dir, "agents", id.MembershipID, "session.json")}
	oldRef, _, err := readSessionReference(opts.StatePath, id)
	if err != nil {
		t.Fatal(err)
	}
	profile := x.entry(id).resource.Screen.ID
	before, err := x.desired(id, x.memberDirectory(id), true)
	if err != nil {
		t.Fatal(err)
	}
	e := x.entry(id)
	e.mu.Lock()
	e.resource.Unknown = true
	e.resource.Rebuilt = true
	e.mu.Unlock()
	op := requestComputerTarget(t, x, id, "local", "test-mac")
	if !op.Rotate {
		t.Fatal("target switch did not rotate")
	}
	notice := x.turnNotice(id)
	if !strings.Contains(notice, "earlier AIO Computer action") || strings.Contains(notice, "screen was rebuilt") {
		t.Fatal("Local switch lost original unknown outcome or reused AIO screen guidance", notice)
	}

	localRef, _, err := readSessionReference(opts.StatePath, id)
	if err != nil || localRef.Directory == oldRef.Directory || !localRef.Pending {
		t.Fatal("Local switch did not settle and rotate Session", localRef, err)
	}
	localCap, err := x.desired(id, x.memberDirectory(id), true)
	if err != nil {
		t.Fatal(err)
	}
	// A real global disable/enable must leave the Local generation untouched.
	global := connectionInput(c, c.current.Load().Endpoint)
	global.Enabled = false
	global.CredentialAction = "keep"
	global.Credential = ""
	if op := applyConnection(t, c, global); op.Status != "completed" {
		t.Fatal(op)
	}
	ref, _, err := readSessionReference(opts.StatePath, id)
	if err != nil || ref.Directory != localRef.Directory {
		t.Fatal("AIO disable rotated Local Session", ref, err)
	}
	cap, err := x.desired(id, x.memberDirectory(id), true)
	if err != nil || cap != localCap {
		t.Fatal("AIO disable changed Local capability", cap, err)
	}
	global = connectionInput(c, c.current.Load().Endpoint)
	global.CredentialAction = "keep"
	global.Credential = ""
	if op := applyConnection(t, c, global); op.Status != "completed" {
		t.Fatal(op)
	}
	ref, _, err = readSessionReference(opts.StatePath, id)
	if err != nil || ref.Directory != localRef.Directory {
		t.Fatal("AIO enable rotated Local Session", ref, err)
	}
	if err := svc.close(context.Background()); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.setRuntimeServiceLocked(id.RoomIdentity, nil)
	m.mu.Unlock()

	pref, err := x.preference(id, x.memberDirectory(id))
	if err != nil || pref.ComputerTarget != "local" || pref.ComputerEnabled {
		t.Fatal(pref, err)
	}
	// Local settings did not alter the AIO connection, screen/profile identity,
	// or the capability contract when the member explicitly selects AIO again.
	requestComputerTarget(t, x, id, "aio", "")
	after, err := x.desired(id, x.memberDirectory(id), true)
	if x.entry(id).resource.Screen.ID != profile {
		t.Fatal("Local destroyed AIO profile")
	}
	if err != nil || after != before || !c.current.Load().Enabled {
		t.Fatal("Local changed AIO", before, after, err)
	}
}

func TestComputerLocalRejectsSharedRoomAndMissingGrant(t *testing.T) {
	parallelFixtureTest(t)
	f := newComputerAgentFixture(t, "aio", "native_action")
	newFakeLocalComputer(t, f.x, f.opts.MemberIdentity)
	_, err := f.x.localCapability(f.opts.MemberIdentity, f.h.store.dir, "test-mac", true, "")
	if !errors.Is(err, ErrRequest) {
		t.Fatal("shared Room allowed Local", err)
	}
}

func TestComputerAIOCapabilitySerializationCompatibility(t *testing.T) {
	parallelFixtureTest(t)
	f := newComputerAgentFixture(t, "aio", "native_action")
	legacy := struct {
		Enabled        bool   `json:"enabled"`
		ComputerID     string `json:"computer_id,omitempty"`
		Provider       string `json:"provider,omitempty"`
		InstanceID     string `json:"instance_id,omitempty"`
		ContractDigest string `json:"tool_contract_digest,omitempty"`
		Images         bool   `json:"images,omitempty"`
	}{f.capability.Enabled, f.capability.ComputerID, f.capability.Provider, f.capability.InstanceID, f.capability.ContractDigest, f.capability.Images}
	raw, _ := json.Marshal(legacy)
	current, _ := json.Marshal(f.capability)
	if string(raw) != string(current) {
		t.Fatal("legacy snapshot changed", string(raw), string(current))
	}
	if _, err := f.x.prepareModel(f.h.ctx, f.opts, f.input.execution.Generation, f.capability.Images, true, "deepseek-v4.1-flash-1017"); err != nil {
		t.Fatal("legacy capability failed recovery", err)
	}
	oldDigest := computer.Hash(struct {
		Capability any
		Management json.RawMessage
	}{legacy, computerStatusDefinition})
	if oldDigest != f.capability.digest() {
		t.Fatal("legacy capability digest changed")
	}
}

func TestComputerLocalSwitchReconcilesLostAIOStart(t *testing.T) {
	parallelFixtureTest(t)
	for _, deleting := range []bool{false, true} {
		name := "switch"
		if deleting {
			name = "delete_during_switch"
		}
		t.Run(name, func(t *testing.T) {
			m, c, x, _ := managedComputerFixture(t)
			room := createDirectConversation(t, m, directSelection("local-lost-start"))
			id := modelMember(t, m, room)
			// Seed a legacy enabled preference without a host screen handle, then accept
			// a remote start whose response the host lost.
			op := memberComputerChange{MemberIdentity: id, Directory: x.memberDirectory(id), BeforeVersion: 0, Enabled: true}
			if err := x.savePreference(op); err != nil {
				t.Fatal(err)
			}
			provider := c.active
			info, err := provider.Inspect(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			lease, err := provider.Claim(context.Background(), computer.Claim{Owner: c.owner, Service: c.service.ServiceEpoch, ExpectedLease: info.Lease})
			if err != nil {
				t.Fatal(err)
			}
			accepted, err := c.ensureScreen(context.Background(), computer.Binding{Owner: c.owner, Member: id, Service: c.service.ServiceEpoch, Lease: lease})
			if err != nil {
				t.Fatal(err)
			}
			if x.entry(id) != nil {
				t.Fatal("fixture already has host handle")
			}
			newFakeLocalComputer(t, x, id)
			if deleting {
				pref, err := x.preference(id, x.memberDirectory(id))
				if err != nil {
					t.Fatal(err)
				}
				_, err = x.request(memberComputerInput{MemberIdentity: id, Caller: Caller{Author: Author{Kind: "human", ID: c.owner.OwnerID}}, ServiceEpoch: c.service.ServiceEpoch, ExpectedVersion: pref.ComputerSettingsVersion, OperationID: newComputerID(), Target: "local", DeviceID: "test-mac"}, c.owner.OwnerID)
				if err != nil {
					t.Fatal(err)
				}
				x.advance() // Local preference saved, original AIO execution not settled yet.
				beginDeletion(t, m, room)
				if pending := awaitDeletion(t, m, room); pending != nil {
					t.Fatal(pending.Error)
				}
			} else {
				change := requestComputerTarget(t, x, id, "local", "test-mac")
				if change.BeforeTarget != "aio" {
					t.Fatal("switch lost original target", change)
				}
			}
			if x.entry(id) == nil || x.entry(id).resource.Screen.ID != accepted.Info().ID || x.entry(id).resource.Screen.Status != "stopped" {
				t.Fatal("Local switch left lost AIO start alive")
			}
			if _, err := provider.EnsureScreen(context.Background(), accepted.Info().Binding); !computer.Is(err, computer.Stale) {
				t.Fatal("old AIO start still admitted", err)
			}
		})
	}
}

func TestComputerLocalPreferenceOperationRecovery(t *testing.T) {
	parallelFixtureTest(t)
	f, fake := localComputerFixture(t)
	id := f.opts.MemberIdentity
	pref, err := f.x.preference(id, f.h.store.dir)
	if err != nil {
		t.Fatal(err)
	}
	input := memberComputerInput{MemberIdentity: id, Caller: Caller{Author: Author{Kind: "human", ID: "owner"}}, ServiceEpoch: f.c.service.ServiceEpoch, ExpectedVersion: pref.ComputerSettingsVersion, OperationID: newComputerID(), Target: "off"}
	op, err := f.x.request(input, "owner")
	if err != nil {
		t.Fatal(err)
	}
	// Recover from a durable intent before the preference write and settlement.
	if err := f.x.host.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	recovered, err := newComputerMembers(f.c, nil, f.input.service)
	if err != nil {
		t.Fatal(err)
	}
	defer recovered.host.Close(context.Background())
	recovered.local = fake
	f.c.members = recovered
	for range 5 {
		recovered.advance()
	}
	saved := recovered.changes[op.ID]
	if saved.Target != "off" || saved.BeforeTarget != "local" || saved.Status != "completed" {
		t.Fatal("operation did not resume", saved)
	}
	member, err := recovered.preference(id, f.h.store.dir)
	if err != nil || member.ComputerTarget != "off" || member.ComputerDeviceID != "" || member.ComputerSettingsVersion != pref.ComputerSettingsVersion+1 {
		t.Fatal("recovered wrong preference", member, err)
	}
	if len(fake.scopes) != 0 {
		t.Fatal("recovered disable did not settle Local")
	}
	if _, err := recovered.request(input, "owner"); err != nil {
		t.Fatal("same operation did not return receipt", err)
	}
	input.Target = "aio"
	if _, err := recovered.request(input, "owner"); !errors.Is(err, ErrConflict) {
		t.Fatal("same operation accepted different target", err)
	}
}

func TestComputerBrowserOnlySession(t *testing.T) {
	parallelFixtureTest(t)
	f, fake := localComputerFixture(t)
	id := f.opts.MemberIdentity
	gen := f.input.execution.Generation
	fake.grant.Contract = browser.Contract()
	v := fake.grant.Version
	input := memberComputerInput{MemberIdentity: id, Caller: Caller{Author: Author{Kind: "human", ID: f.c.owner.OwnerID}}, ServiceEpoch: f.c.service.ServiceEpoch, ExpectedVersion: 1, OperationID: newComputerID(), Target: "local", DeviceID: "test-mac", Access: "browser"}
	if _, err := f.x.request(input, f.c.owner.OwnerID); !errors.Is(err, ErrConflict) {
		t.Fatal("missing grant", err)
	}
	stale := v + 1
	input.ExpectedGrant = &stale
	if _, err := f.x.request(input, f.c.owner.OwnerID); !errors.Is(err, ErrConflict) {
		t.Fatal("stale grant", err)
	}
	op := requestBrowserTarget(t, f.x, id, "test-mac", v)
	if !op.Rotate || len(fake.scopes) != 0 {
		t.Fatal("desktop not settled")
	}
	if _, err := f.x.prepareModel(t.Context(), f.opts, gen, true, true, "deepseek-v4.1-flash-1017"); !computer.Is(err, computer.ContractMismatch) {
		t.Fatal("recovered old desktop", err)
	}
	cap, err := f.x.prepareModel(t.Context(), f.opts, gen, false, false, "text-only")
	if err != nil || !cap.Enabled || cap.Images || cap.Access != "browser" {
		t.Fatal(cap, err)
	}
	if err = f.x.beginTurn(t.Context(), f.opts, gen, 1, cap); err != nil {
		t.Fatal(err)
	}
	names := computerToolNames(t, f.request(t, f.token, "list", "tools/list", "", nil))
	for _, key := range []string{"computer_status", "browser_open", "browser_read", "browser_input", "browser_click"} {
		if names[key] == nil {
			t.Fatal(key)
		}
	}
	for _, key := range []string{"cua_get_api_reference", "cua_run_code", "cua_reset"} {
		if names[key] != nil {
			t.Fatal(key)
		}
		out := f.request(t, f.token, key, "tools/call", key, map[string]any{})
		if !strings.Contains(string(out["result"]), `"isError":true`) || len(fake.calls) != 0 {
			t.Fatal(out)
		}
	}
	input.Access = ""
	input.ExpectedVersion = 2
	input.ExpectedGrant = nil
	if _, err = f.x.request(input, f.c.owner.OwnerID); !errors.Is(err, ErrConflict) {
		t.Fatal("legacy overwrite", err)
	}
	fake.grant.Available = false
	if c, e := f.x.desired(id, f.h.store.dir, false); e != nil || c != cap {
		t.Fatal("offline changed capability", c, e)
	}
	f.request(t, f.token, "offline", "tools/call", "browser_read", map[string]any{})
	if len(fake.calls) != 0 {
		t.Fatal("offline dispatch")
	}
	for reason, message := range map[string]string{
		"browser_paused": "handed to the user",
		"browser_update": "更新 Chrome 扩展",
		"browser_reload": "reload TeamX",
		"turn_closed":    "No tab can be resumed",
	} {
		fake.grant.Reason = reason
		for _, tool := range []string{"browser_open", "computer_status"} {
			out := f.request(t, f.token, reason+"-"+tool, "tools/call", tool, map[string]any{})
			if !strings.Contains(string(out["result"]), message) || len(fake.calls) != 0 {
				t.Fatal(out)
			}
		}
	}
	fake.grant.Reason = ""
	fake.grant.Available = true
	f.request(t, f.token, "open", "tools/call", "browser_open", map[string]any{"url": "https://example.org/"})
	if len(fake.calls) != 1 {
		t.Fatal("missing dispatch")
	}
	changeComputerTarget(t, f.x, id, "off", "", "", &v)
	requestBrowserTarget(t, f.x, id, "test-mac", v)
	if _, err = f.x.prepareModel(t.Context(), f.opts, gen, false, true, "text-only"); !computer.Is(err, computer.ContractMismatch) {
		t.Fatal("restored old browser session", err)
	}
}

func TestComputerCombinedSession(t *testing.T) {
	parallelFixtureTest(t)
	f, fake := localComputerFixture(t)
	native := fake.grant.Contract
	combined, err := browser.WithDesktop(native)
	if err != nil {
		t.Fatal(err)
	}
	fake.grant.Contract = combined
	id, gen := f.opts.MemberIdentity, f.input.execution.Generation
	v := fake.grant.Version
	input := memberComputerInput{MemberIdentity: id, Caller: Caller{Author: Author{Kind: "human", ID: f.c.owner.OwnerID}}, ServiceEpoch: f.c.service.ServiceEpoch, ExpectedVersion: 1, OperationID: newComputerID(), Target: "local", DeviceID: "test-mac", Access: "full"}
	if _, err = f.x.request(input, f.c.owner.OwnerID); !errors.Is(err, ErrConflict) {
		t.Fatal("missing grant accepted", err)
	}
	changeComputerTarget(t, f.x, id, "local", "test-mac", "full", &v)
	if _, err = f.x.prepareModel(t.Context(), f.opts, gen, true, true, "deepseek-v4.1-flash-1017"); !computer.Is(err, computer.ContractMismatch) {
		t.Fatal("old desktop Session recovered", err)
	}
	cap, err := f.x.prepareModel(t.Context(), f.opts, gen, true, false, "deepseek-v4.1-flash-1017")
	if err != nil || !cap.Enabled || cap.Access != "full" || cap.BrowserSettingsVersion != 2 {
		t.Fatal(cap, err)
	}
	if err = f.x.beginTurn(t.Context(), f.opts, gen, 1, cap); err != nil {
		t.Fatal(err)
	}
	names := computerToolNames(t, f.request(t, f.token, "full-list", "tools/list", "", nil))
	for _, tool := range combined.Tools {
		if names[tool.Name] == nil {
			t.Fatal("missing combined tool", tool.Name)
		}
	}
	fake.grant.BrowserIssue = "browser_update"
	status := string(f.request(t, f.token, "full-update", "tools/call", "computer_status", map[string]any{})["result"])
	if !strings.Contains(status, "browser_update") || !strings.Contains(status, `desktop_available\":true`) || !strings.Contains(status, `browser_available\":false`) {
		t.Fatal(status)
	}
	fake.grant.BrowserIssue = ""
	for _, tool := range []string{"browser_open", "cua_run_code"} {
		out := f.request(t, f.token, tool, "tools/call", tool, map[string]any{})
		if strings.Contains(string(out["result"]), `"isError":true`) {
			t.Fatal(out)
		}
	}
	if len(fake.calls) != 2 {
		t.Fatal("dispatch count", len(fake.calls))
	}
	fake.grant.Available = false
	if actual, err := f.x.desired(id, f.h.store.dir, true); err != nil || actual != cap {
		t.Fatal("offline changed tools", actual, err)
	}
	fake.grant.Available = true
	fake.grant.Contract = browser.Contract()
	requestBrowserTarget(t, f.x, id, "test-mac", v)
	if len(fake.scopes) != 0 {
		t.Fatal("combined turn not settled")
	}
	out := f.request(t, f.token, "late-desktop", "tools/call", "cua_run_code", map[string]any{})
	if !strings.Contains(string(out["result"]), `"isError":true`) || len(fake.calls) != 2 {
		t.Fatal("late desktop dispatch", out)
	}
	fake.grant.Contract = combined
	changeComputerTarget(t, f.x, id, "local", "test-mac", "full", &v)
	if _, err = f.x.prepareModel(t.Context(), f.opts, gen, true, true, "deepseek-v4.1-flash-1017"); !computer.Is(err, computer.ContractMismatch) {
		t.Fatal("restored stale full session", err)
	}
	// A forged browser definition or extra tool cannot enter the combined catalog.
	forged := combined.Clone()
	for i := range forged.Tools {
		if forged.Tools[i].Name == "browser_open" {
			forged.Tools[i].Definition = json.RawMessage(`{"name":"browser_open","inputSchema":{"type":"object"}}`)
		}
	}
	forged, err = computer.NewContract("local", forged.Versions, forged.Tools)
	if err != nil {
		t.Fatal(err)
	}
	fake.grant.Contract = forged
	if _, err = f.x.localCapability(id, f.h.store.dir, "test-mac", true, "full"); !errors.Is(err, ErrInvalid) {
		t.Fatal("forged browser contract", err)
	}
}

func TestComputerBrowserPromptUpdates(t *testing.T) {
	s := &service{updates: newUIUpdateHub()}
	s.info.RoomID, s.info.RoomInstance, s.info.ServiceEpoch = "direct", "instance", "epoch"
	sub, err := s.updates.subscribe(uiUpdateSession{}, "owner", s.info)
	if err != nil {
		t.Fatal(err)
	}
	defer sub.close()
	c := computerMCPContext{service: s, call: "open", id: MemberIdentity{RoomIdentity: s.info.RoomIdentity, AgentID: "agent", MembershipID: "membership"}}
	for _, waiting := range []bool{true, false} {
		c.browserPrompt(waiting)
		if waiting {
			old := c
			old.call = "old"
			old.browserPrompt(false)
		}
		if _, ok := s.browserPrompts.Load(c.id); ok != waiting {
			t.Fatalf("waiting = %v", ok)
		}
		if u, _, ok := sub.next(); !ok || u.Topic != "members" || u.MembershipID != c.id.MembershipID {
			t.Fatalf("unexpected update %+v", u)
		}
	}
}

func TestComputerBrowserClosedReply(t *testing.T) {
	parallelFixtureTest(t)
	f, fake := localComputerFixture(t)
	id, gen := f.opts.MemberIdentity, f.input.execution.Generation
	fake.grant.Contract = browser.Contract()
	requestBrowserTarget(t, f.x, id, "test-mac", fake.grant.Version)
	cap, err := f.x.prepareModel(t.Context(), f.opts, gen, false, false, "text-only")
	if err != nil {
		t.Fatal(err)
	}
	if err = f.x.beginTurn(t.Context(), f.opts, gen, 1, cap); err != nil {
		t.Fatal(err)
	}
	svc := f.input.service
	svc.requests = make(chan struct{}, 1)
	release := svc.beginBrowserTurn(id, gen, 1, 1)
	send := func(c Caller, key, text string, want int) {
		t.Helper()
		data, _ := json.Marshal(apiRequest{ServiceInfo: svc.info, Caller: c, ClientMessageID: key, Text: text})
		w := httptest.NewRecorder()
		svc.ServeHTTP(w, httptest.NewRequest("POST", "/v1/send", strings.NewReader(string(data))))
		if w.Code != want || want == 409 && !strings.Contains(w.Body.String(), "browser_authorization") {
			t.Fatalf("send %d %s", w.Code, w.Body.String())
		}
	}
	agent := agentCallerIdentity(id)
	send(agent, "earlier", "正在处理", 200)
	open := func(key string) string {
		return string(f.request(t, f.token, key, "tools/call", "browser_open", map[string]any{"url": "https://example.org/"})["result"])
	}
	fake.callErr = computer.Fail(computer.Unknown, "unknown")
	if got := open("unknown"); strings.Contains(got, "already notified") || svc.browserReplySeq(agent) != 0 {
		t.Fatal(got)
	}
	fake.callErr = browser.ErrAuthorizationClosed
	if got := open("denied"); !strings.Contains(got, "already notified") {
		t.Fatal(got)
	}
	page := publicRead(t, f.h, ReadLatest, 1, nil, nil)
	m := page.Messages[0]
	if m.Event == nil || m.Event.Kind != "browser_authorization_closed" || len(m.Event.Targets) != 0 || m.Author.Kind != "system" || !strings.Contains(m.Text, "网页未打开") || strings.Contains(m.Text, "example.org") {
		t.Fatal(m)
	}
	send(agent, "earlier", "正在处理", 200)
	send(agent, "stale", "这次请求已发出，现在正等着你在 Chrome 里确认", 409)
	if m.Event.SourceSeq != 1 || m.Event.BrowserMembershipID != id.MembershipID {
		t.Fatal(m.Event)
	}
	retry := func(c Caller, seq uint64, want int) PostReceipt {
		t.Helper()
		data, _ := json.Marshal(apiRequest{ServiceInfo: svc.info, Caller: c, BrowserRetrySeq: seq})
		w := httptest.NewRecorder()
		svc.ServeHTTP(w, httptest.NewRequest("POST", "/v1/send", strings.NewReader(string(data))))
		if w.Code != want {
			t.Fatalf("retry %d %s", w.Code, w.Body.String())
		}
		var result PostReceipt
		if want == 200 {
			if err := json.Unmarshal(w.Body.Bytes(), &result); err != nil {
				t.Fatal(err)
			}
		}
		return result
	}
	retry(agent, m.Seq, 400)
	retry(humanCaller, 1, 409)
	retry(Caller{Author: Author{Kind: "human", ID: "other"}}, m.Seq, 403)
	first := retry(humanCaller, m.Seq, 200)
	if again := retry(humanCaller, m.Seq, 200); first != again || first.Seq != m.Seq+1 {
		t.Fatal(first, again)
	}
	msg := publicRead(t, f.h, ReadLatest, 1, nil, nil).Messages[0]
	if msg.ReplyTo != 1 || msg.Author != humanCaller.Author || !strings.Contains(msg.Text, "重新申请浏览器授权") {
		t.Fatal(msg)
	}
	release()
	release = svc.beginBrowserTurn(id, gen, 1, msg.Seq)
	if got := open("second-denied"); !strings.Contains(got, "already notified") {
		t.Fatal(got)
	}
	second := publicRead(t, f.h, ReadLatest, 1, nil, nil).Messages[0]
	if second.Event == nil || second.Event.SourceSeq != 1 {
		t.Fatal(second)
	}
	send(humanCaller, "other-task", "改做其他任务", 200)
	retry(humanCaller, second.Seq, 409)
	if got := open("late-denied"); !strings.Contains(got, "already notified") {
		t.Fatal(got)
	}
	late := publicRead(t, f.h, ReadLatest, 1, nil, nil).Messages[0]
	if late.Event == nil || late.Event.SourceSeq != 0 {
		t.Fatal(late)
	}
	retry(humanCaller, late.Seq, 409)
	send(humanCaller, "later", "继续新任务", 200)
	send(agent, "next", "收到新消息", 200)
	release()
	if svc.browserReplySeq(agent) != 0 {
		t.Fatal("closed state survived turn")
	}
}

func TestComputerBrowserCatalogRecovery(t *testing.T) {
	parallelFixtureTest(t)
	f, fake := localComputerFixture(t)
	id := f.opts.MemberIdentity
	fake.grant.Contract = browser.Contract()
	requestBrowserTarget(t, f.x, id, "test-mac", fake.grant.Version)
	const gen = "session.json.dsh"
	current, err := f.x.prepareModel(t.Context(), f.opts, gen, false, false, "text-only")
	if err != nil {
		t.Fatal(err)
	}
	old, err := computer.NewContract("local", map[string]string{"worktab": "1"}, fake.grant.Contract.Tools)
	if err != nil {
		t.Fatal(err)
	}
	dir := dshStateDir(f.opts.StatePath)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	write := func(path string, data any) {
		t.Helper()
		if err := f.c.writer.Save(path, data, 4<<20); err != nil {
			t.Fatal(err)
		}
	}
	write(f.opts.StatePath, sessionReference{Version: formatVersion, MemberIdentity: id, Directory: gen})
	write(filepath.Join(dir, "backend.json"), map[string]any{"version": 1, "sessionId": "old", "configSHA256": "test", "stopped": true})
	write(filepath.Join(dir, "settled.json"), map[string]int{"version": 1})
	write(filepath.Join(filepath.Dir(f.c.path), "contract-"+old.Digest+".json"), old)
	frozen := current
	frozen.ContractDigest = old.Digest
	path := computerSnapshotPath(f.opts, gen)
	write(path, frozen)
	svc := f.x.service
	svc.endpoint = "http://127.0.0.1:1"
	svc.cliPath = os.Args[0]
	f.opts.CLIPath = svc.cliPath
	svc.dshProfiles = map[string]dshProfile{"test": {}}
	runner := RunnerConfig{Profile: "test"}
	turn := &TurnRecord{Number: 22, Status: "completed"}
	check := func(want bool) {
		t.Helper()
		r, err := svc.inspectBackendRecovery(f.opts, runner, AgentSnapshot{MemberIdentity: id, Turn: turn}, true)
		if err != nil || r.recovery != want || want && r.resume {
			t.Fatal(r, err)
		}
	}
	check(true)
	turn.Status, turn.Error = "failed", "contract_mismatch: Computer capability requires settled Session rotation"
	check(true)
	turn.StopIntent = stopIntentUser
	check(false)
	turn.StopIntent = stopIntentNone
	turn.Error += "\nother failure"
	check(false)
	turn.Error = errComputerRotation.Error()
	b := svc.memberBackend(runner)
	b.recover = true
	_, err = b.OpenSession(t.Context(), f.opts)
	if !errors.Is(err, errBackendPaused) || !b.settledOpenFailure(f.opts, err) {
		t.Fatal(err)
	}
	if saved, err := loadComputerCapability(f.opts, gen); err != nil || saved != frozen {
		t.Fatal(saved, err)
	}
	for _, change := range []func(*computerCapability){
		func(c *computerCapability) { c.AuthorizationVersion++ },
		func(c *computerCapability) { c.DeviceID = "other" },
		func(c *computerCapability) { c.BrowserSettingsVersion++ },
		func(c *computerCapability) { c.Access = "full" },
		func(c *computerCapability) { c.ContractDigest = current.ContractDigest },
		func(c *computerCapability) { c.ContractDigest = strings.Repeat("a", 64) },
	} {
		other := frozen
		change(&other)
		write(path, other)
		check(false)
	}
	write(path, frozen)
	write(filepath.Join(filepath.Dir(f.opts.StatePath), "computer-execution.json"), computerFence{
		MemberIdentity: id, Scopes: []computer.Scope{{Session: gen, Turn: "22"}},
	})
	check(false)
}
