//go:build integration || e2e

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/execution/command"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/scion"
)

func enableScionNotificationWorkspaceFixture(t *testing.T, m *roomManager, dir string, factories ...func(string, string, serviceConfig) (*service, error)) *service {
	t.Helper()
	path := filepath.Join(dir, "scn")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data = []byte(strings.ReplaceAll(string(data), "'created_at_ms':100}", "'created_at_ms':100,'default_branch':'main'}"))
	branch := `
if args[:3]==['--json','repo','ls']:
 print(json.dumps({'schema':'scion.cli.repos/v1','repos':[{'schema':'scion.cli.repo/v1','name':'Owner/repo','created_at_ms':100,'description':'Workspace setup'}],'truncated':False}));sys.exit()
if args[-2:]==['branch','ls']:
 if mode=='fail-branch':sys.exit(5)
 print(json.dumps({'schema':'scion.cli.branches/v1','repo':'Owner/repo','branches':[{'name':'main','changeset':'c1'+'a'*64}]}));sys.exit()
if args[0]=='clone':
 os.makedirs(args[2]+'/.scion',exist_ok=True)
 json.dump({'format':1,'endpoint':origin,'repo':'Owner/repo','ref':'main','base':'c1'+'a'*64,'head':None},open(args[2]+'/.scion/state.json','w'))
 json.dump({'format':1,'files':{}},open(args[2]+'/.scion/dirstate.json','w'))
 open(base+'/clones','a').write(args[2]+'\n');sys.exit()
`
	data = []byte(strings.Replace(string(data), "assert args[:8]", branch+"\nassert args[:8]", 1))
	if err := os.WriteFile(path, data, 0700); err != nil {
		t.Fatal(err)
	}
	m.config.endpoint, m.config.cliPath = "http://127.0.0.1:1", os.Args[0]
	m.factory = controlledActivationFactory(nil, nil)
	if len(factories) > 0 {
		m.factory = factories[0]
	}
	// The notification fixture deliberately has no member actors. Assemble the
	// controlled members here so the automatic binding can observe settled turns.
	m.mu.Lock()
	var old *service
	var owner RoomIdentity
	for id, rt := range m.runtimes {
		if rt.service != nil {
			owner, old = id, rt.service
			break
		}
	}
	m.mu.Unlock()
	if old == nil {
		t.Fatal("missing fixture service")
	}
	if err := old.close(t.Context()); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.setRuntimeServiceLocked(owner, nil)
	m.mu.Unlock()
	return openRoomOK(t, m, roomSummary{RoomIdentity: owner}, "workspace-members")
}

func saveScionWithWorkspace(t *testing.T, m *roomManager, id MemberIdentity, platformID, operationID string, version uint64) notificationView {
	t.Helper()
	cfg := scion.DefaultConfig(platformID)
	cfg.Repository, cfg.Target = "Owner/repo", platformMemberTarget(id)
	body := map[string]any{"service_epoch": m.epoch, "room_id": id.RoomID, "room_instance": id.RoomInstance, "caller": humanCaller, "provider": "scion", "channel": "workitems", "subscription_id": "", "subscription_version": 0, "config": cfg,
		"workspace": map[string]any{"enabled": true, "workspace_version": version, "operation_id": operationID}}
	w := managerHTTP(m, "/v1/platform/notifications/configure", body)
	var view notificationView
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &view) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	return view
}

func awaitScionWorkspaceLink(t *testing.T, m *roomManager, id, status string) *notificationWorkspaceLink {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		m.mu.Lock()
		in, err := m.readNotificationWorkspaceIntentLocked(scion.WorkitemsSourceID, id)
		var link *notificationWorkspaceLink
		if err == nil {
			link = m.notificationWorkspaceLinkLocked(in)
		}
		m.mu.Unlock()
		if err != nil {
			t.Fatal(err)
		}
		if link.Status == status {
			return link
		}
		if link.Status == "failed" {
			t.Fatalf("unexpected failure: %+v", link)
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("workspace intent did not reach", status)
	return nil
}

func TestScionNotificationWorkspaceManualInitializesEveryMember(t *testing.T) {
	for _, isolated := range []bool{false, true} {
		t.Run(map[bool]string{false: "personal", true: "candidate"}[isolated], func(t *testing.T) {
			testScionNotificationWorkspaceInitializesEveryMember(t, isolated)
		})
	}
}

func testScionNotificationWorkspaceInitializesEveryMember(t *testing.T, isolated bool) {
	m, room, _, c, member, dir := scionNotificationHarness(t)
	enableScionNotificationWorkspaceFixture(t, m, dir)
	if isolated {
		m.config.hostTools.restricted = true
		m.config.environment = append(os.Environ(), "TEAMX_SCION_BIN="+c.CLIProfile.Executable)
		m.config.platformTempRoot = filepath.Join(m.store.dir, "platform-tmp")
		if err := os.Mkdir(m.config.platformTempRoot, 0700); err != nil {
			t.Fatal(err)
		}
		m.config.platformTempRoot, _ = filepath.EvalSymlinks(m.config.platformTempRoot)
		m.config.commandExecution = func(ctx context.Context, r command.Request) command.Result {
			var diagnostic bytes.Buffer
			r.Stderr = &diagnostic
			result := scionFixtureCommand(ctx, r)
			if result.Failure != "" || result.ExitCode != 0 {
				t.Logf("synthetic command %v: %+v stderr=%s", r.Args, result, diagnostic.String())
			}
			return result
		}
		m.config.workspaceCommands = func(string) command.Run { return scionFixtureCommand }
	}
	before, _ := readManagedRoom(t, m, room)
	offer := queryWorkspace(t, m, room, "").ScionWorkspaceOffer
	if offer == nil || offer.Version != before.WorkspaceVersion || offer.Members != len(before.Members) {
		t.Fatal(offer)
	}
	for _, member := range before.Members {
		if err := os.WriteFile(filepath.Join(m.roomDir(room.RoomID), member.Workspace, "keep.txt"), []byte(member.MembershipID), 0600); err != nil {
			t.Fatal(err)
		}
	}
	opID, _ := newOpaqueID()
	view := saveScionWithWorkspace(t, m, member, c.ID, opID, offer.Version)
	if view.SubscriptionID == "" || view.Workspace == nil || view.Workspace.OperationID != opID {
		t.Fatal(view)
	}
	awaitScionWorkspaceLink(t, m, opID, "completed")
	after, _ := readManagedRoom(t, m, room)
	if after.Workspace.Repository.Kind != "scion" || after.Workspace.Repository.URL != c.URL+"/Owner/repo" || after.Workspace.Repository.Branch != "main" || after.Workspace.Binding.PlatformID != c.ID {
		t.Fatal(after.Workspace)
	}
	for i, member := range after.Members {
		if _, err := os.Stat(filepath.Join(m.roomDir(room.RoomID), member.Workspace, ".scion/state.json")); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(filepath.Join(m.roomDir(room.RoomID), before.Members[i].Workspace, "keep.txt"))
		if err != nil || string(data) != member.MembershipID {
			t.Fatal("old files changed", err)
		}
	}
	clones, _ := os.ReadFile(filepath.Join(dir, "clones"))
	if len(strings.Fields(string(clones))) != len(after.Members) {
		t.Fatal(string(clones))
	}
	m.advanceNotificationWorkspaces(t.Context())
	again, _ := os.ReadFile(filepath.Join(dir, "clones"))
	if string(clones) != string(again) {
		t.Fatal("replayed clone")
	}
	status := queryWorkspace(t, m, room, opID)
	if status.ScionWorkspaceOffer != nil {
		t.Fatal("offered after first repository")
	}
	m.mu.Lock()
	views, err := m.notificationViewsLocked(room.RoomIdentity)
	m.mu.Unlock()
	if err != nil || len(views) != 1 || views[0].SubscriptionID != view.SubscriptionID || views[0].Workspace.Status != "completed" {
		t.Fatal(views, err)
	}
}

func TestScionNotificationWorkspacePreflightFailureAndIndependentRetry(t *testing.T) {
	m, room, _, c, member, dir := scionNotificationHarness(t)
	enableScionNotificationWorkspaceFixture(t, m, dir)
	os.WriteFile(filepath.Join(dir, "mode"), []byte("fail-branch"), 0600)
	opID, _ := newOpaqueID()
	view := saveScionWithWorkspace(t, m, member, c.ID, opID, 1)
	link := awaitScionWorkspaceLink(t, m, opID, "failed")
	if link.ErrorCode != "preparation_failed" {
		t.Fatal(link)
	}
	m.mu.Lock()
	states := m.notifications.StatesLocked(room.RoomIdentity)
	in, err := m.readNotificationWorkspaceIntentLocked(scion.WorkitemsSourceID, opID)
	m.mu.Unlock()
	if err != nil || len(states) != 1 || states[0].Metadata().Key.SubscriptionID != view.SubscriptionID {
		t.Fatal(err, states)
	}
	// A restart preserves the failed intent and the saved subscription; startup
	// observes the failure without repeating verification or notification writes.
	root, config := m.store.dir, m.config
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	m = testManager(t, root, managerTestProfiles(t))
	m.config, m.factory = config, controlledActivationFactory(nil, nil)
	openRoomOK(t, m, room, "reopen-workspace-intent")
	m.advanceNotificationWorkspaces(t.Context())
	awaitScionWorkspaceLink(t, m, opID, "failed")
	// Retry uses the durable intent; it never repeats the notification write.
	os.WriteFile(filepath.Join(dir, "mode"), []byte("ok"), 0600)
	w := managerHTTP(m, "/v1/platform/scion/workspace/retry", map[string]any{"service_epoch": m.epoch, "room_id": room.RoomID, "room_instance": room.RoomInstance, "caller": humanCaller, "operation_id": in.ID})
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	awaitScionWorkspaceLink(t, m, opID, "completed")
	m.mu.Lock()
	state, ok := m.notifications.StateLocked(notification.Key{Owner: room.RoomIdentity, Source: scion.WorkitemsSourceID, SubscriptionID: view.SubscriptionID})
	m.mu.Unlock()
	if !ok || state.(scion.State).SubscriptionVersion != view.Version {
		t.Fatal("retry changed notification")
	}
}

func TestScionNotificationWorkspaceOfferAndStaleAdmission(t *testing.T) {
	for _, mode := range []string{"repository", "directory", "version", "restricted"} {
		t.Run(mode, func(t *testing.T) {
			m, room, _, c, member, _ := scionNotificationHarness(t)
			saved, _ := readManagedRoom(t, m, room)
			m.mu.Lock()
			switch mode {
			case "repository":
				saved.Workspace.Repository = &workspaceRepository{Kind: "git", URL: "https://git.invalid/owner/repo"}
			case "directory":
				saved.Workspace.MemberDirectories = map[string]string{member.MembershipID: t.TempDir()}
			case "version":
				saved.WorkspaceVersion++
			case "restricted":
				m.config.hostTools.restricted = true
			}
			if mode != "restricted" {
				if err := m.store.save(filepath.Join(m.roomDir(room.RoomID), "room-config.json"), saved, maxPrivateFileBytes); err != nil {
					t.Fatal(err)
				}
			}
			offer := m.notificationWorkspaceOfferLocked(room.RoomIdentity, scion.WorkitemsSourceID)
			cfg := scion.DefaultConfig(c.ID)
			cfg.Repository, cfg.Target = "Owner/repo", platformMemberTarget(member)
			id, _ := newOpaqueID()
			err := m.reserveNotificationWorkspaceLocked(t.Context(), scion.WorkitemsSourceID, id, "", room.RoomIdentity, humanCaller.Author, cfg, notificationWorkspaceChoice{Enabled: true, Version: 1})
			m.mu.Unlock()
			if err == nil || mode != "version" && offer != nil {
				t.Fatal(mode, offer, err)
			}
			if _, err := os.Stat(m.notificationWorkspaceIntentPath(scion.WorkitemsSourceID, id)); !os.IsNotExist(err) {
				t.Fatal("reserved stale workspace", err)
			}
		})
	}
}

func TestScionNotificationWorkspaceSelectionRequiresHumanChoiceAndSavedNotification(t *testing.T) {
	m, _, selection, _, _ := scionRepositorySelectionFixture(t)
	start := selectionCall(t, m, "start", selection, false)
	if start.WorkspaceOffer == nil {
		t.Fatal("missing workspace offer")
	}
	q := selectionQuery(selection, true)
	q.Version = start.Version
	q.Draft = &platformSelectionDraft{Repository: selectionValue(&scion.RepositoryEvidence{Name: "Owner/repo", Created: 100}), Workspace: &notificationWorkspaceChoice{Enabled: true, Version: start.WorkspaceOffer.Version}}
	forged := q
	forged.ServiceInfo = selection.ServiceInfo
	forged.Caller = selection.Caller
	if w := managerHTTP(m, "/v1/platforms/selection/update", forged); w.Code == 200 {
		t.Fatal("Agent set human workspace choice")
	}
	edit := selectionCall(t, m, "update", q, true)
	q.Version, q.Draft = edit.Version, nil
	done := selectionCall(t, m, "submit", q, true)
	if done.Workspace == nil || done.Workspace.Status != "waiting_notification" {
		t.Fatal(done)
	}
	m.advanceNotificationWorkspaces(t.Context())
	m.mu.Lock()
	count := len(m.index.WorkspaceOperations)
	m.mu.Unlock()
	if count != 0 {
		t.Fatal("repository selection initialized before notifications")
	}
	cfg := scion.DefaultConfig(selection.Input.PlatformID)
	cfg.Repository = "Owner/repo"
	cfg.Target = platformMemberTarget(done.MemberIdentity)
	if _, err := m.configureScionSubscription(t.Context(), notification.Key{Owner: done.RoomIdentity, Source: scion.WorkitemsSourceID}, 0, cfg); err != nil {
		t.Fatal(err)
	}
	m.mu.Lock()
	m.wakeConnectNotificationsLocked()
	m.mu.Unlock()
	awaitScionWorkspaceLink(t, m, done.ID, "pending")
	m.mu.Lock()
	in, err := m.readNotificationWorkspaceIntentLocked(scion.WorkitemsSourceID, done.ID)
	count = len(m.index.WorkspaceOperations)
	m.mu.Unlock()
	if err != nil || in.SubscriptionID == "" || count != 0 {
		t.Fatal("intent must wait for assembled members", in, err, count)
	}
	// A later human Workspace change invalidates the accepted version instead of
	// letting delayed notification setup overwrite the new configuration.
	room := roomSummary{RoomIdentity: done.RoomIdentity}
	saved, _ := readManagedRoom(t, m, room)
	saved.WorkspaceVersion++
	m.mu.Lock()
	err = m.store.save(filepath.Join(m.roomDir(room.RoomID), "room-config.json"), saved, maxPrivateFileBytes)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	m.advanceNotificationWorkspaces(t.Context())
	if link := awaitScionWorkspaceLink(t, m, done.ID, "failed"); link.ErrorCode != "conflict" {
		t.Fatal(link)
	}
}

func TestScionNotificationWorkspaceWithoutHumanChoice(t *testing.T) {
	m, room, _, c, member, _ := scionNotificationHarness(t)
	cfg := scion.DefaultConfig(c.ID)
	cfg.Repository, cfg.Target = "Owner/repo", platformMemberTarget(member)
	state := scionHTTPConfig(t, m, member, cfg, nil)
	m.advanceNotificationWorkspaces(t.Context())
	m.mu.Lock()
	intents, err := m.notificationWorkspaceIntentsLocked(scion.WorkitemsSourceID)
	operations := len(m.index.WorkspaceOperations)
	offer := m.notificationWorkspaceOfferLocked(room.RoomIdentity, scion.WorkitemsSourceID)
	m.mu.Unlock()
	if err != nil || len(intents) != 0 || operations != 0 || offer != nil || state.SubscriptionVersion != 1 {
		t.Fatal("notification-only setup gained workspace authority", intents, operations, offer, err)
	}
}

func TestScionNotificationWorkspaceExplicitSaveRetryKeepsChoice(t *testing.T) {
	m, _, _, c, member, _ := scionNotificationHarness(t)
	id, _ := newOpaqueID()
	cfg := scion.DefaultConfig(c.ID)
	cfg.Repository, cfg.Target = "Owner/repo", platformMemberTarget(member)
	cfg.IntervalSeconds = scion.MinIntervalSeconds - 1
	body := map[string]any{"service_epoch": m.epoch, "room_id": member.RoomID, "room_instance": member.RoomInstance, "caller": humanCaller, "provider": "scion", "channel": "workitems", "subscription_id": "", "subscription_version": 0, "config": cfg, "workspace": map[string]any{"enabled": true, "workspace_version": 1, "operation_id": id}}
	if w := managerHTTP(m, "/v1/platform/notifications/configure", body); w.Code == 200 {
		t.Fatal("invalid interval accepted")
	}
	awaitScionWorkspaceLink(t, m, id, "failed")
	view := saveScionWithWorkspace(t, m, member, c.ID, id, 1)
	if view.Workspace == nil || view.Workspace.Status == "failed" {
		t.Fatal(view)
	}
	awaitScionWorkspaceLink(t, m, id, "pending")
}
