package room

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	builtin "github.com/go-aie/teamx/internal/app/builtinplatforms/gmail"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gmail"
	"github.com/go-aie/teamx/internal/platform/notification"
)

func gmailSourceState(t *testing.T, m *roomManager, owner RoomIdentity) gmail.State {
	t.Helper()
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, state := range m.notifications.StatesLocked(owner) {
		if s, ok := state.(gmail.State); ok {
			return s
		}
	}
	t.Fatal("missing Gmail subscription")
	return gmail.State{}
}

func TestGmailSavedAccountOnboardingEnablesMemberToolsAndNotifications(t *testing.T) {
	m, _, req, approved := nativeFixture(t)
	req.Input.OnlyPlatform = true
	op := connectHTTP(t, m, "start", req)
	view := nativeControl(t, m, req, op, "native-application", json.RawMessage(nativeTestClient))
	op.Version = view.Version
	nativeControl(t, m, req, op, "native-authorize", nil)
	approved <- true
	op = nativeWait(t, m, op.ID)
	if op.Status != "completed" {
		t.Fatal(op.Status, op.ErrorCode)
	}
	id, _ := newOpaqueID()
	add := platformOnboardingRequest{ServiceEpoch: m.epoch, Caller: humanCaller, OperationID: id, platformOnboardingSpec: platformOnboardingSpec{MemberIdentity: op.MemberIdentity, PlatformID: op.PlatformID, Provider: "gmail", Origin: gmail.Origin, PreserveExisting: true, Notifications: new(true), Tool: new(true)}}
	m.mu.Lock()
	prepared, err := m.prepareOnboardingLocked(t.Context(), add)
	m.mu.Unlock()
	if err != nil || prepared.Schema != 5 || prepared.Notification == nil {
		t.Fatal("saved Gmail could not prepare member onboarding", err)
	}
	result, err := m.applyOnboarding(t.Context(), id, humanCaller.ID)
	if err != nil || result.Notifications.Status != "applied" || result.Tool.Status != "applied" {
		t.Fatal(result.Notifications, result.Tool, err)
	}
	s := gmailSourceState(t, m, req.RoomIdentity)
	if !s.Config.Enabled || s.Config.Target != platformMemberTarget(op.MemberIdentity) || s.Config.BackfillStart.IsZero() || s.SubscriptionVersion != 1 {
		t.Fatal("wrong Gmail member configuration", s.Config)
	}
	before := s
	if _, err := m.applyOnboarding(t.Context(), id, humanCaller.ID); err != nil {
		t.Fatal(err)
	}
	if after := gmailSourceState(t, m, req.RoomIdentity); !reflect.DeepEqual(before, after) {
		t.Fatal("completed onboarding changed Gmail baseline or settings")
	}
}

func TestGmailNotificationConnectInboxReferencePauseAndReopen(t *testing.T) {
	m, svc, req, approved := nativeFixture(t)
	req.Input.Notifications = nil
	var calls atomic.Int32
	transport := workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer test-access" {
			t.Error("request escaped read-only grant")
		}
		body := `{"emailAddress":"person@example.com","historyId":"100"}`
		switch r.URL.Path {
		case "/gmail/v1/users/me/profile":
		case "/gmail/v1/users/me/messages":
			body = `{"messages":[]}`
		case "/gmail/v1/users/me/history":
			if r.URL.Query().Get("startHistoryId") != "100" {
				t.Error("history start changed")
			}
			body = `{"history":[{"id":"101","messagesAdded":[{"message":{"id":"ab"}},{"message":{"id":"ac"}}]}],"historyId":"102"}`
		case "/gmail/v1/users/me/messages/ab", "/gmail/v1/users/me/messages/ac":
			id := strings.TrimPrefix(r.URL.Path, "/gmail/v1/users/me/messages/")
			if r.URL.Query().Get("format") == "minimal" {
				body = fmt.Sprintf(`{"id":%q}`, id)
			} else {
				body = fmt.Sprintf(`{"id":%q,"threadId":"ff","labelIds":["INBOX"],"internalDate":%q,"payload":{"mimeType":"text/plain","headers":[{"name":"Subject","value":"G2 acceptance"}],"body":{"data":"aGVsbG8","size":5}}}`, id, fmt.Sprint(time.Now().UnixMilli()))
			}
		default:
			t.Errorf("unexpected request %s", r.URL.Path)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{}}, nil
	})
	m.platformHTTP = transport
	op := connectHTTP(t, m, "start", req)
	view := nativeControl(t, m, req, op, "native-application", json.RawMessage(nativeTestClient))
	op.Version = view.Version
	nativeControl(t, m, req, op, "native-authorize", nil)
	approved <- true
	op = nativeWait(t, m, op.ID)
	if op.Status != "completed" || op.Native.Version != 2 || !op.Native.NotificationsComplete {
		t.Fatalf("connect %s code=%s", op.Status, op.ErrorCode)
	}
	s := gmailSourceState(t, m, req.RoomIdentity)
	m.mu.Lock()
	initialView, viewErr := m.notificationViewLocked(req.RoomIdentity, gmail.MessagesSourceID, s)
	m.mu.Unlock()
	if viewErr != nil || initialView.SubscriptionID != s.SubscriptionID {
		t.Fatal("initializing notification HTTP projection", viewErr)
	}

	if !s.Config.Enabled || s.Config.Target != platformMemberTarget(op.MemberIdentity) {
		t.Fatal("wrong exact member")
	}
	m.mu.Lock()
	r := m.notifications.NewRunnerLocked(s.Metadata().Key)
	m.mu.Unlock()
	for range 30 {
		_, _ = r.Step(t.Context())
		s = gmailSourceState(t, m, req.RoomIdentity)
		m.mu.Lock()
		_, viewErr = m.notificationViewLocked(req.RoomIdentity, gmail.MessagesSourceID, s)
		m.mu.Unlock()
		if viewErr != nil {
			t.Fatal("scan projection", viewErr)
		}
		if !s.LastFull.IsZero() {
			break
		}
	}
	if s.HistoryID != "102" || len(s.Inbox) != 2 {
		t.Fatalf("history=%s pending=%d error=%s", s.HistoryID, len(s.Inbox), s.ErrorCode)
	}
	items := s.PendingItems()
	// Receipt committed but source ack lost: replay the same durable item through
	// the normal target before delivering/acking it with the source owner.
	if e := m.commitPlatformNotification(t.Context(), s.Metadata(), items[0]); e != nil {
		t.Fatal(e)
	}
	for range 2 {
		if e := m.notifications.Deliver(t.Context(), s.Metadata().Key, s.SubscriptionVersion); e != nil {
			t.Fatal(e)
		}
	}
	s = gmailSourceState(t, m, req.RoomIdentity)
	if len(s.Inbox) != 0 || len(s.Observed) != 2 {
		t.Fatal("ack did not settle")
	}
	p := inboxRoutingPreview(t, svc, op.MemberIdentity)
	if p.SnapshotSeq != 2 || len(p.Entries) != 1 {
		t.Fatal("Inbox missing or duplicated", p.SnapshotSeq, len(p.Entries))
	}
	wrong := op.MemberIdentity
	wrong.AgentID = req.Caller.ID + "other"
	wrong.MembershipID = "replacement"
	if _, _, e := m.resolveReferenceFollowup(t.Context(), wrong, items[0].Source); e == nil {
		// Local source resolution only creates a candidate. Reading must still fail
		// against the replaced member before any token can be acquired.
		if _, e = m.prepareReferenceAction(t.Context(), wrong, platform.AccessContext{}, "gmail", false); e == nil {
			t.Fatal("replacement member admitted")
		}
	}
	resolution, _, e := m.resolveReferenceFollowup(t.Context(), op.MemberIdentity, items[0].Source)
	if e != nil || resolution.Target == nil {
		t.Fatal("saved source reference", e)
	}
	m.mu.Lock()
	f, e := m.platforms.Load()
	m.mu.Unlock()
	if e != nil {
		t.Fatal(e)
	}
	tr := toolsRequest{ServiceInfo: svc.info, Caller: req.Caller, Tool: f.Platforms[0].ToolEntryID}
	ctx, e := m.withToolEntry(t.Context(), tr)
	if e != nil {
		t.Fatal(e)
	}
	resolved, session, e := m.resolveReferenceActionTarget(ctx, op.MemberIdentity, platform.TargetLocator{Source: &items[0].Source}, "gmail")
	if e != nil {
		t.Fatal(e)
	}
	page, e := session.Capabilities.Read(ctx, platform.ReadTargetRequest{Target: *resolved.Target, Scope: "content", Limits: platform.ReadLimits{Items: 1, Bytes: 1024, BodyBytes: 1024}}, session.Access)
	session.Close()
	if e != nil || len(page.Contents) != 1 || page.Contents[0].Body != "hello" {
		t.Fatal("saved reference read", e)
	}
	cfg := s.Config
	cfg.Enabled = false
	change := func(manager *roomManager, current gmail.State, cfg gmail.Config) {
		t.Helper()
		w := managerHTTP(manager, "/v1/platform/notifications/configure", map[string]any{"service_epoch": manager.epoch, "caller": humanCaller, "room_id": req.RoomID, "room_instance": req.RoomInstance, "provider": "gmail", "channel": "messages", "subscription_id": current.SubscriptionID, "subscription_version": current.SubscriptionVersion, "config": cfg})
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	change(m, s, cfg)
	paused := gmailSourceState(t, m, req.RoomIdentity)
	dir, catalog := m.store.dir, m.platformCatalog
	if e = m.close(); e != nil {
		t.Fatal(e)
	}
	reopened := testManagerWithCatalog(t, dir, managerTestProfiles(t), catalog)
	reopened.platformHTTP = transport
	svc2 := eventLiveService(t, &eventHarness{m: reopened, room: roomSummary{RoomIdentity: req.RoomIdentity}})
	loaded := gmailSourceState(t, reopened, req.RoomIdentity)
	if loaded.Config.Enabled || loaded.HistoryID != paused.HistoryID || loaded.Baseline != paused.Baseline || len(loaded.Observed) != 2 {
		t.Fatal("reopen lost progress")
	}
	p2 := inboxRoutingPreview(t, svc2, op.MemberIdentity)
	if p2.SnapshotSeq != 2 {
		t.Fatal("reopen changed Inbox")
	}
	cfg = loaded.Config
	cfg.Enabled = true
	change(reopened, loaded, cfg)
	resumed := gmailSourceState(t, reopened, req.RoomIdentity)
	if resumed.Baseline != s.Baseline || resumed.HistoryID != s.HistoryID {
		t.Fatal("resume reset progress")
	}
	// Stale version and a replacement destination cannot mutate this subscription.
	w := managerHTTP(reopened, "/v1/platform/notifications/configure", map[string]any{"service_epoch": reopened.epoch, "caller": humanCaller, "room_id": req.RoomID, "room_instance": req.RoomInstance, "provider": "gmail", "channel": "messages", "subscription_id": resumed.SubscriptionID, "subscription_version": loaded.SubscriptionVersion, "config": cfg})
	if w.Code != 409 {
		t.Fatal("stale write", w.Code)
	}
	// A delivery omitting authorization or the saved-input codec must refuse the
	// actual tree produced above, before recovery or cleanup changes evidence.
	if e = reopened.close(); e != nil {
		t.Fatal(e)
	}
	// Production startup upgrades legacy Inbox material through the existing
	// backed-up input-format owner. Exercise that conversion with real Gmail
	// records before testing its codec requirement on the authoritative tree.
	upgraded, e := openStoreWithCatalog(filepath.Join(dir, "rooms", req.RoomID), req.RoomID, &inputUpgradeOptions{}, catalog)
	if e != nil {
		t.Fatal(e)
	}
	if e = upgraded.Close(); e != nil {
		t.Fatal(e)
	}
	// Startup would normally settle this interrupted operation. Missing
	// authorization/codec must be diagnosed before that recovery write.
	index := reopened.copyIndex()
	index.Opens = append(index.Opens, roomOpen{RoomIdentity: req.RoomIdentity, OpenID: "g4-interrupted-open", Status: "running"})
	if e = (&snapshotWriter{ops: defaultSnapshotOps()}).save(reopened.indexPath(), index, maxRoomsFileBytes); e != nil {
		t.Fatal(e)
	}
	before := savedInputFiles(t, dir)
	for _, capability := range []string{"provider", "authorization", "codec"} {
		t.Run("missing-"+capability, func(t *testing.T) {
			c := emptyPlatformCatalog()
			if capability != "provider" {
				c, e = platforms.NewCatalog(func() platforms.Definition {
					d := builtin.Definition()
					if capability == "authorization" {
						d.Connection.Authorization = nil
					} else {
						d.Notifications.Input = nil
					}
					return d
				})
				if e != nil {
					t.Fatal(e)
				}
			}
			for _, upgrade := range []*inputUpgradeOptions{nil, {}} {
				candidate, err := openRoomManagerWithCatalog(dir, 7, upgrade, c)
				if candidate != nil {
					candidate.close()
				}
				if err == nil {
					t.Fatal("missing capability accepted saved Gmail data")
				}
				if !reflect.DeepEqual(before, savedInputFiles(t, dir)) {
					t.Fatal("rejected delivery changed saved tree")
				}
			}
		})
	}
	// Reaccept the same complete composition, preserving both notifications.
	restored := testManagerWithCatalog(t, dir, managerTestProfiles(t), catalog)
	if gmailSourceState(t, restored, req.RoomIdentity).HistoryID != resumed.HistoryID {
		t.Fatal("same-composition reopen lost progress")
	}
}

func TestGmailNotificationClosingWaitsForNativeReadAndRejectsLateResult(t *testing.T) {
	m, _, req, op, _ := connectNative(t)
	var e error
	c := gmail.DefaultConfig(op.PlatformID)
	c.Enabled = true
	c.Target = platformMemberTarget(op.MemberIdentity)
	raw, _ := json.Marshal(c)
	if _, e = m.configureSelectedNotification(t.Context(), notification.Key{Owner: req.RoomIdentity, Source: gmail.MessagesSourceID}, 0, raw); e != nil {
		t.Fatal(e)
	}
	entered, release, ended := make(chan struct{}), make(chan struct{}), make(chan struct{})
	m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
		close(entered)
		<-release
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"emailAddress":"person@example.com","historyId":"100"}`)), Header: http.Header{}}, nil
	})
	s := gmailSourceState(t, m, req.RoomIdentity)
	m.mu.Lock()
	runner := m.notifications.NewRunnerLocked(s.Metadata().Key)
	m.mu.Unlock()
	go func() { defer close(ended); _, _ = runner.Step(t.Context()) }()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("read did not start")
	}
	closed := make(chan error, 1)
	go func() { closed <- m.close() }()
	select {
	case e := <-closed:
		t.Fatal("closed before native read settled", e)
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	select {
	case <-ended:
	case <-time.After(3 * time.Second):
		t.Fatal("read did not settle")
	}
	select {
	case e := <-closed:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("close did not settle")
	}
	// Reopen the actual source file; a late profile response never installs H0.
	reopened := testManagerWithCatalog(t, m.store.dir, managerTestProfiles(t), m.platformCatalog)
	loaded := gmailSourceState(t, reopened, req.RoomIdentity)
	if loaded.Scan != nil || loaded.HistoryID != "" || len(loaded.Inbox) != 0 {
		t.Fatal("late result committed")
	}
}
