package room

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
)

func assistantChoices(t *testing.T, m *roomManager) []assistantChoice {
	t.Helper()
	w := managerHTTP(m, "/v1/rooms/assistants", nil)
	var items []assistantChoice
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &items) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, field := range []string{"binary_path", "api_key", "instructions", "credential", "workspace", "tool_env", "runner", "/v1"} {
		if strings.Contains(w.Body.String(), field) {
			t.Fatal("exposed private configuration", field)
		}
	}
	return items
}

func chooseAssistants(t *testing.T, m *roomManager, id string, code int, sources ...assistantSource) roomSummary {
	t.Helper()
	w := managerHTTP(m, "/v1/rooms/create", map[string]any{"service_epoch": m.epoch, "caller": humanCaller, "create_id": id, "assistants": sources})
	var room roomSummary
	if w.Code != code || code == 200 && (json.Unmarshal(w.Body.Bytes(), &room) != nil || room.Status != "ready" || room.IsDirect) {
		t.Fatal(w.Code, w.Body.String())
	}
	return room
}

func TestDirectConversationAssistantModels(t *testing.T) {
	m, ctrl, _ := onlineModelManagerWithEntries(t, "A", "B")
	m.config.access = workerTestAccess(t.TempDir(), link.Scope{Account: humanCaller.ID, Space: "space"})
	createDirectConversation(t, m, directSelection("default"))
	b := createDirectConversation(t, m, directSelection("explicit"))
	before := assistantChoices(t, m)
	if len(before) != 2 || before[0].Source == nil || before[1].Source == nil {
		t.Fatal(before)
	}
	explicit := modelSelection{Mode: "explicit", EntryID: "A", ReasoningEffort: "high"}
	requireModelComplete(t, modelChange(t, ctrl, modelChangeInput{Kind: "selection", MemberIdentity: modelMember(t, m, b), Selection: explicit, ExpectedSelectionVersion: 1}))
	chooseAssistants(t, m, "stale", 409, *before[1].Source)
	requireModelComplete(t, modelChange(t, ctrl, modelChangeInput{Kind: "default", EntryID: "B"}))
	chooseAssistants(t, m, "stale", 409, *before[0].Source)
	after := assistantChoices(t, m)
	if after[0].ModelLabel != "默认模型 · B" || after[1].ModelLabel != "A" ||
		!strings.Contains(after[0].Destination, " · B · ") || !strings.Contains(after[1].Destination, " · A · ") {
		t.Fatal(after)
	}
	group := chooseAssistants(t, m, "stale", 200, *after[0].Source, *after[1].Source)
	saved, state := readManagedRoom(t, m, group)
	if len(state.Members) != 2 || state.LatestSeq != 0 || *saved.Members[0].ModelSelection != (modelSelection{Mode: "default"}) || *saved.Members[1].ModelSelection != explicit || saved.Members[1].ModelSelectionVersion != 1 {
		t.Fatal("wrong model selection or inherited mutable state")
	}
}

func TestRemoteGroupAssistantSources(t *testing.T) {
	var card collaborationStartup
	card.SourceAuthor.ID = humanCaller.ID
	p := controlledRemote(t, card, 1)
	s := p.Status()
	root := t.TempDir()
	m := directTestManager(t, root, testTeamDefinition(t).Runtime)
	a := workerTestAccess(t.TempDir(), s.Scope)
	m.config.access, m.config.unifiedInputs = a, true
	m.workers = &spaceWorkers{access: a, devices: map[string]*remoteWorker{s.Device: p}}
	ensureAssistant(t, m)
	sel := directSelection("bob")
	sel.MemberDevice, sel.Name = s.Device, "Bob"
	bob := createDirectConversation(t, m, sel)
	sel.CreateID = "other"
	createDirectConversation(t, m, sel)
	items := assistantChoices(t, m)
	if len(items) != 3 || items[0].Source == nil || items[1].Source == nil || items[2].Source == nil || !strings.Contains(items[1].Destination, "Codex") || len(m.runtimes) != 0 {
		t.Fatal(items)
	}
	src := []assistantSource{*items[0].Source, *items[1].Source, *items[2].Source}
	scope := authorizedSpace{Subject: a.subject(), SpaceContext: a.space}
	scope.SpaceID = "foreign"
	r := httptest.NewRequest("GET", "/v1/rooms/assistants", nil)
	w := httptest.NewRecorder()
	m.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), spaceContextKey{}, scope)))
	if w.Code != 403 {
		t.Fatal("foreign Space", w.Code)
	}
	chooseAssistants(t, m, "pick", 400, src[1], src[1])
	wrong := src[1]
	wrong.MembershipID = src[2].MembershipID
	chooseAssistants(t, m, "pick", 409, wrong)
	for key, value := range map[string]any{"team_id": "sample", "member_device": s.Device, "is_direct": true, "collaboration": true, "member_reads": true, "runner": memberRunner(s.Device, s.Hello.Host)} {
		w := managerHTTP(m, "/v1/rooms/create", map[string]any{"service_epoch": m.epoch, "caller": humanCaller, "create_id": "pick", "assistants": src, key: value})
		if w.Code != 400 {
			t.Fatal(key, w.Code)
		}
	}
	if len(m.index.Rooms) != 3 {
		t.Fatal("partially reserved group")
	}
	group := chooseAssistants(t, m, "pick", 200, src...)
	saved, state := readManagedRoom(t, m, group)
	if len(saved.Members) != 3 || state.LatestSeq != 0 || len(m.runtimes) != 0 {
		t.Fatal("creation opened or populated a Room")
	}
	for i, v := range saved.Members {
		if v.MembershipID == src[i].MembershipID || v.Runner.MemberReads || v.Instructions != groupMemberRole || v.AgentID == assistantRoleID || v.ComputerEnabled || v.ComputerDeviceID != "" || v.Runner.Device != "" && v.Runner.Device != s.Device {
			t.Fatal("identity or settings copied", i)
		}
	}
	if saved.Members[1].Runner.Device != s.Device || saved.Members[2].Runner.Device != s.Device || saved.Members[1].Runner.Profile == saved.Members[2].Runner.Profile {
		t.Fatal("lost same-device bindings")
	}
	swapped := slices.Clone(src)
	swapped[2], swapped[1] = swapped[1], swapped[2]
	chooseAssistants(t, m, "pick", 409, swapped...)
	if w := managerHTTP(m, "/v1/rooms/rename", roomRenameRequest{m.epoch, humanCaller, bob.RoomIdentity, "Robert", "Bob"}); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	chooseAssistants(t, m, "second", 409, src...)
	current := assistantChoices(t, m)
	second := chooseAssistants(t, m, "second", 200, *current[1].Source)
	secondConfig, _ := readManagedRoom(t, m, second)
	if secondConfig.Members[0].MembershipID == saved.Members[1].MembershipID {
		t.Fatal("shared membership")
	}
	checkLink := func(want bool) {
		var catalog roomsResponse
		if json.Unmarshal(managerHTTP(m, "/v1/rooms", nil).Body.Bytes(), &catalog) != nil {
			t.Fatal("catalog")
		}
		for _, r := range catalog.Rooms {
			if r.RoomIdentity == group.RoomIdentity {
				member := r.Members[1]
				if member.AgentName != "Bob" || (member.Source != nil) != want || want && *member.Source != bob.RoomIdentity || r.Members[2].Source == nil || *r.Members[2].Source != src[2].RoomIdentity {
					t.Fatal("wrong link after rename/delete", member)
				}
				return
			}
		}
		t.Fatal("group missing")
	}
	checkLink(true)
	beginDeletion(t, m, bob)
	if awaitDeletion(t, m, bob) != nil {
		t.Fatal("source deletion")
	}
	checkLink(false)
	chooseAssistants(t, m, "deleted", 409, *current[1].Source)
	if err := p.Revoke(); err != nil {
		t.Fatal(err)
	}
	if choices := assistantChoices(t, m); choices[1].Issue == "" || choices[1].Source != nil {
		t.Fatal("revoked device offered")
	}
	chooseAssistants(t, m, "revoked", 409, src[2])
	// The same device can be revoked after the picker opens in an existing room.
	entry, err := m.workspaceRoom(second.RoomIdentity)
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest("POST", "/v1/rooms/members", nil)
	_, err = m.prepareGroupChange(request, groupChangeRequest{Invite: &src[2]}, entry, secondConfig, 0)
	var diagnostic *requestDiagnostic
	if !errors.As(err, &diagnostic) || diagnostic.Field != "invite" || !strings.Contains(diagnostic.Message, "设备已解除绑定") {
		t.Fatal("invitation lost the device rejection", err)
	}
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	m = directTestManager(t, root, nil)
	m.config.unifiedInputs = true
	m.config.access, m.workers = a, &spaceWorkers{access: a, devices: map[string]*remoteWorker{s.Device: p}}
	if chooseAssistants(t, m, "pick", 200, src...).RoomIdentity != group.RoomIdentity {
		t.Fatal("recreated Room after source deletion")
	}
	checkLink(false)
	openRoomOK(t, m, group, "reopen")
}

func TestDirectConversationAssistantReservationRecovery(t *testing.T) {
	root := t.TempDir()
	m := directTestManager(t, root, testTeamDefinition(t).Runtime)
	a := workerTestAccess(t.TempDir(), link.Scope{Account: humanCaller.ID, Space: "space"})
	m.config.access = a
	dm := createDirectConversation(t, m, directSelection("source"))
	source := *assistantChoices(t, m)[0].Source
	// Lose the index acknowledgement before initialization starts.
	rename := m.store.ops.rename
	m.store.ops.rename = func(from, to string) error {
		if err := rename(from, to); err != nil {
			return err
		}
		return errors.New("lost reservation acknowledgement")
	}
	chooseAssistants(t, m, "interrupted", 500, source)
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	restored := directTestManager(t, root, nil)
	restored.config.access = a
	reserved := restored.index.Rooms[1]
	if reserved.Status != "creating" || reserved.Initialization == nil {
		t.Fatal("missing reservation")
	}
	beginDeletion(t, restored, dm)
	if awaitDeletion(t, restored, dm) != nil {
		t.Fatal("source deletion")
	}
	group := chooseAssistants(t, restored, "interrupted", 200, source)
	_, snapshot := readManagedRoom(t, restored, group)
	if group.RoomIdentity != reserved.RoomIdentity || snapshot.Members[0] != reserved.Initialization.Config.Members[0].MemberState || len(restored.index.Rooms) != 1 {
		t.Fatal("creation retry replaced frozen identities")
	}
}
