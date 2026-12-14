//go:build integration || e2e

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	sample "github.com/go-aie/teamx/testdata/account-platform"
	repositoryplatform "github.com/go-aie/teamx/testdata/repository-platform"
)

const secondRepositoryProvider = "controlled-repo"

var secondRepositorySource = sample.SourceID(secondRepositoryProvider)

type secondRepositoryNative struct {
	sample.Endpoint
	reads     atomic.Int32
	fail      atomic.Bool
	failAfter atomic.Int32
}

func (n *secondRepositoryNative) Repository(ctx context.Context, a platform.AccountIdentity, repo string) (string, error) {
	count := n.reads.Add(1)
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if n.fail.Load() || n.failAfter.Load() > 0 && count > n.failAfter.Load() {
		return "", errors.New("controlled repository unavailable")
	}
	if a.Provider != secondRepositoryProvider || repo != a.ID.Value+"/repo" {
		return "", notification.ErrIdentity
	}
	return repo + "/generation-7", nil
}
func pairedRepositoryFixture(t *testing.T) (*roomManager, roomSummary, *service, managedPlatform, MemberIdentity, string, *secondRepositoryNative) {
	t.Helper()
	m, room, _, scionAccount, member, dir := scionNotificationHarness(t)
	enableScionNotificationWorkspaceFixture(t, m, dir)
	config, root := m.config, m.store.dir
	factories := []platforms.Factory{}
	for _, d := range m.platformCatalog.Definitions() {
		factories = append(factories, func() platforms.Definition { return d })
	}
	native := &secondRepositoryNative{Endpoint: sample.Endpoint{Provider: secondRepositoryProvider}}
	factories = append(factories, func() platforms.Definition { return repositoryplatform.Definition(secondRepositoryProvider, native) })
	catalog, e := platforms.NewCatalog(factories...)
	if e != nil {
		t.Fatal(e)
	}
	if e = m.close(); e != nil {
		t.Fatal(e)
	}
	m = testManagerWithCatalog(t, root, managerTestProfiles(t), catalog)
	m.config = config
	m.factory = controlledActivationFactory(nil, nil)
	svc := openRoomOK(t, m, room, "paired-repositories")
	// These consumers exercise platform I/O, not a synthetic ACP turn. Keep
	// collaboration paused through the normal member control before posting the
	// real human authority used by CLI/Selection.
	_, snapshot := readManagedRoom(t, m, room)
	for _, member := range snapshot.Members {
		response := managerHTTP(m, "/v1/member/pause", apiRequest{ServiceInfo: svc.info, Caller: humanCaller, AgentID: member.AgentID, MembershipID: member.MembershipID})
		if response.Code != 200 {
			t.Fatal(response.Code, response.Body.String())
		}
	}
	return m, room, svc, scionAccount, member, dir, native
}
func secondRepositoryConnection(t *testing.T, m *roomManager, room roomSummary, svc *service) (*accountExtensionFixture, managedPlatform) {
	_, snap := readManagedRoom(t, m, room)
	f := &accountExtensionFixture{m: m, room: room, svc: svc, members: snap.Members, provider: secondRepositoryProvider}
	return f, f.connection(t, "alice")
}
func secondRepositorySave(t *testing.T, m *roomManager, id MemberIdentity, account managedPlatform, op string) notificationView {
	cfg := repositoryplatform.Config(account.ID, platformMemberTarget(id), "alice/repo")
	cfg.Enabled = true
	req := map[string]any{"service_epoch": m.epoch, "room_id": id.RoomID, "room_instance": id.RoomInstance, "caller": humanCaller, "provider": secondRepositoryProvider, "channel": secondRepositorySource.Channel, "subscription_version": 0, "config": cfg}
	if op != "" {
		req["workspace"] = map[string]any{"operation_id": op, "enabled": true, "workspace_version": 1}
	}
	w := managerHTTP(m, "/v1/platform/notifications/configure", req)
	var v notificationView
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	return v
}
func awaitSecondRepository(t *testing.T, m *roomManager, id, status string) notificationWorkspaceIntent {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		m.mu.Lock()
		in, e := m.readNotificationWorkspaceIntentLocked(secondRepositorySource, id)
		var link *notificationWorkspaceLink
		if e == nil {
			link = m.notificationWorkspaceLinkLocked(in)
		}
		m.mu.Unlock()
		if e != nil {
			t.Fatal(e)
		}
		if link.Status == status {
			return in
		}
		time.Sleep(10 * time.Millisecond)
	}
	m.mu.Lock()
	in, e := m.readNotificationWorkspaceIntentLocked(secondRepositorySource, id)
	t.Logf("last intent: %+v error=%v runtime=%+v operations=%+v", in, e, m.runtimes[in.RoomIdentity], m.index.WorkspaceOperations)
	m.mu.Unlock()
	t.Fatal("second repository did not settle", status)
	return notificationWorkspaceIntent{}
}
func TestPlatformContributionsPairedRepositorySelectionAndWorker(t *testing.T) {
	m, room, svc, scionAccount, member, _, native := pairedRepositoryFixture(t)
	f, c := secondRepositoryConnection(t, m, room, svc)
	if offers := queryWorkspace(t, m, room, "").WorkspaceOffers; len(offers) != 2 {
		t.Fatal("both source offers required", offers)
	}
	// CLI uses the normal selected provider route; its candidate comes from native
	// account-bound repository evidence, not a fixed facade result.
	req := f.request(t, 0, c, true)
	op, _ := newOpaqueID()
	client, endpoint := toolPipeServer(t, m)
	env := cliToolEnv(endpoint, svc, f.members[0])
	var out bytes.Buffer
	args := []string{"start", "--provider", secondRepositoryProvider, "--kind", "repositories", "--platform-id", c.ID, "--platform-version", strconv.FormatUint(c.Version, 10), "--operation-id", op, "--source-seq", strconv.FormatUint(req.SourceSeq, 10)}
	if e := runPlatformSelectionCLI(t.Context(), args, &out, &out, env, client); e != nil {
		t.Fatal(e, out.String())
	}
	var start platformSelectionView
	if json.Unmarshal(out.Bytes(), &start) != nil || start.WorkspaceOffer == nil {
		t.Fatal(out.String())
	}
	query := platformSelectionRequest{ServiceInfo: svc.info, Caller: req.Caller, OperationID: op, Version: start.Version}
	human := selectionQuery(query, true)
	candidate := managerHTTP(m, "/v1/platforms/selection-interactions/candidates", human)
	if candidate.Code != 200 || !bytes.Contains(candidate.Body.Bytes(), []byte("generation-7")) {
		t.Fatal(candidate.Code, candidate.Body.String())
	}
	human.Version = start.Version
	human.Draft = &platformSelectionDraft{Repository: selectionValue(map[string]string{"name": "alice/repo", "stamp": "alice/repo/generation-7"}), Workspace: &notificationWorkspaceChoice{Enabled: true, Version: 1}}
	edit := selectionCall(t, m, "update", human, true)
	human.Version = edit.Version
	human.Draft = nil
	done := selectionCall(t, m, "submit", human, true)
	if done.Workspace == nil || done.Workspace.Status != "waiting_notification" {
		t.Fatal(done)
	}
	m.advanceNotificationWorkspaces(t.Context())
	if len(m.index.WorkspaceOperations) != 0 {
		t.Fatal("selection granted notification authority")
	}
	view := secondRepositorySave(t, m, member, c, "")
	awaitSecondRepository(t, m, op, "completed")
	after, _ := readManagedRoom(t, m, room)
	if after.Workspace.Binding.Provider != secondRepositoryProvider || after.Workspace.Binding.PlatformID != c.ID || after.Workspace.Repository.Kind != secondRepositoryProvider || len(after.Members) != len(f.members) {
		t.Fatal(after.Workspace)
	}
	for _, member := range after.Members {
		if _, e := os.Stat(filepath.Join(m.roomDir(room.RoomID), member.Workspace, "controlled-repository.json")); e != nil {
			t.Fatal(e)
		}
	}
	if native.reads.Load() < 3 {
		t.Fatal("native verification bypassed")
	}
	m.mu.Lock()
	views, e := m.notificationViewsLocked(room.RoomIdentity)
	m.mu.Unlock()
	if e != nil || len(views) != 1 || views[0].Workspace == nil || views[0].SubscriptionID != view.SubscriptionID || views[0].Workspace.Status != "completed" {
		t.Fatal(views, e)
	}
	// The original contribution remains usable in another Room in the same manager.
	other := managerCreateWithMembers(t, m, "original-repository", 2)
	otherSvc := openRoomOK(t, m, other, "original-repository")
	_, snap := readManagedRoom(t, m, other)
	originalMember := MemberIdentity{RoomIdentity: other.RoomIdentity, AgentID: snap.Members[0].AgentID, MembershipID: snap.Members[0].MembershipID}
	originalID, _ := newOpaqueID()
	saveScionWithWorkspace(t, m, originalMember, scionAccount.ID, originalID, 1)
	awaitScionWorkspaceLink(t, m, originalID, "completed")
	_ = otherSvc
	before := native.reads.Load()
	m.advanceNotificationWorkspaces(t.Context())
	if native.reads.Load() != before {
		t.Fatal("completed operation replayed")
	}
	if _, e := os.Stat(filepath.Join(m.store.dir, "scion-workspace-intents", op+".json")); !os.IsNotExist(e) {
		t.Fatal("second intent entered original directory", e)
	}
	if _, e := os.Stat(filepath.Join(m.store.dir, secondRepositoryProvider+"-workspace-intents", originalID+".json")); !os.IsNotExist(e) {
		t.Fatal("original intent entered second directory", e)
	}
}
func TestPlatformContributionsOldIntentReopenAndIndependentRetry(t *testing.T) {
	m, room, svc, _, member, _, native := pairedRepositoryFixture(t)
	_, c := secondRepositoryConnection(t, m, room, svc)
	op, _ := newOpaqueID()
	// The initial native read succeeds; the independent preparation read fails.
	native.failAfter.Store(1)
	view := secondRepositorySave(t, m, member, c, op)

	m.advanceNotificationWorkspaces(t.Context())
	in := awaitSecondRepository(t, m, op, "failed")
	if in.ErrorCode != "preparation_failed" {
		t.Fatal(in)
	}
	path := m.notificationWorkspaceIntentPath(secondRepositorySource, op)
	// Freeze the original owner before constructing an on-disk legacy record.
	// Its background workspace loop may otherwise still save its final receipt.
	root, catalog, config := m.store.dir, m.platformCatalog, m.config
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	raw, e := os.ReadFile(path)
	if e != nil {
		t.Fatal(e)
	}
	var object map[string]json.RawMessage
	json.Unmarshal(raw, &object)
	delete(object, "source")
	legacy, _ := json.Marshal(object)
	if e = os.WriteFile(path, legacy, 0600); e != nil {
		t.Fatal(e)
	}
	m = testManagerWithCatalog(t, root, managerTestProfiles(t), catalog)
	m.config = config
	m.factory = controlledActivationFactory(nil, nil)
	openRoomOK(t, m, room, "old-repository-intent")
	m.advanceNotificationWorkspaces(t.Context())
	awaitSecondRepository(t, m, op, "failed")
	same, _ := os.ReadFile(path)
	if !bytes.Equal(same, legacy) {
		t.Fatal("old record rewritten while reading")
	}
	retry := map[string]any{"service_epoch": m.epoch, "room_id": room.RoomID, "room_instance": room.RoomInstance, "caller": humanCaller, "operation_id": op}
	if w := managerHTTP(m, "/v1/platform/scion/workspace/retry", retry); w.Code == 200 {
		t.Fatal("wrong source borrowed second intent")
	}
	if w := managerHTTP(m, "/v1/platform/unknown/workspace/retry", retry); w.Code != 404 {
		t.Fatal(w.Code)
	}
	native.fail.Store(false)
	native.failAfter.Store(0)
	if w := managerHTTP(m, "/v1/platform/"+secondRepositoryProvider+"/workspace/retry", retry); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	awaitSecondRepository(t, m, op, "completed")
	m.mu.Lock()
	state, ok := m.notifications.StateLocked(notification.Key{Owner: room.RoomIdentity, Source: secondRepositorySource, SubscriptionID: view.SubscriptionID})
	m.mu.Unlock()
	if !ok || state.Metadata().Version != view.Version {
		t.Fatal("retry rewrote notification", state)
	}
}
