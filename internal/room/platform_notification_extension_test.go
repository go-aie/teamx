package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	accountplatform "github.com/go-aie/teamx/testdata/account-platform"
)

func (f *accountExtensionFixture) notificationConfig(c managedPlatform, member int) accountplatform.Config {
	cfg := accountplatform.DefaultConfig(c.ID, platformMemberTarget(MemberIdentity{RoomIdentity: f.room.RoomIdentity, AgentID: f.members[member].AgentID, MembershipID: f.members[member].MembershipID}))
	cfg.Enabled = true
	return cfg
}
func (f *accountExtensionFixture) configureNotification(t *testing.T, cfg accountplatform.Config, previous *accountplatform.State) notificationView {
	t.Helper()
	req := map[string]any{"service_epoch": f.m.epoch, "caller": humanCaller, "room_id": f.room.RoomID, "room_instance": f.room.RoomInstance, "provider": f.provider, "channel": "updates", "subscription_version": 0, "config": cfg}
	if previous != nil {
		req["subscription_id"] = previous.Subscription
		req["subscription_version"] = previous.Version
	}
	w := managerHTTP(f.m, "/v1/platform/notifications/configure", req)
	var v notificationView
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &v) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	return v
}
func (f *accountExtensionFixture) notificationState(t *testing.T, id string) accountplatform.State {
	t.Helper()
	f.m.mu.Lock()
	defer f.m.mu.Unlock()
	s, ok := f.m.notifications.StateLocked(notification.Key{Owner: f.room.RoomIdentity, Source: accountplatform.SourceID(f.provider), SubscriptionID: id})
	if !ok {
		t.Fatal("missing source")
	}
	return s.(accountplatform.State)
}
func waitAccountNotification(t *testing.T, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		if ready() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("notification did not settle")
}
func (f *accountExtensionFixture) reopenNotifications(t *testing.T) {
	t.Helper()
	dir, catalog := f.m.store.dir, f.m.platformCatalog
	if err := f.m.close(); err != nil {
		t.Fatal(err)
	}
	f.m = testManagerWithCatalog(t, dir, managerTestProfiles(t), catalog)
	f.svc = eventLiveService(t, &eventHarness{m: f.m, room: f.room})
}
func TestNotificationExtensionHTTPWorkerInboxAndReopen(t *testing.T) {
	for _, provider := range []string{"controlled", "another-platform"} {
		t.Run(provider, func(t *testing.T) {
			f := newAccountExtensionFixture(t, provider, nil)
			a, b := f.connection(t, "alice"), f.connection(t, "bob")
			va := f.configureNotification(t, f.notificationConfig(a, 0), nil)
			vb := f.configureNotification(t, f.notificationConfig(b, 1), nil)
			if err := f.m.startPlatformNotifications(); err != nil {
				t.Fatal(err)
			}
			for i, v := range []notificationView{va, vb} {
				waitAccountNotification(t, func() bool { s := f.notificationState(t, v.SubscriptionID); return s.Cursor == 1 && s.Pending == nil })
				id := MemberIdentity{RoomIdentity: f.room.RoomIdentity, AgentID: f.members[i].AgentID, MembershipID: f.members[i].MembershipID}
				p := inboxRoutingPreview(t, f.svc, id)
				if p.SnapshotSeq != 1 || len(p.Entries) != 1 {
					t.Fatal(p)
				}
				raw, _ := json.Marshal(p)
				want := []string{"alice/notification", "bob/notification"}[i]
				other := []string{"bob/notification", "alice/notification"}[i]
				if !bytes.Contains(raw, []byte(want)) || bytes.Contains(raw, []byte(other)) {
					t.Fatal(string(raw))
				}
			}
			// Sync and stop use the same physical key and observed version.
			s := f.notificationState(t, va.SubscriptionID)
			sync := map[string]any{"service_epoch": f.m.epoch, "caller": humanCaller, "room_id": f.room.RoomID, "room_instance": f.room.RoomInstance, "provider": provider, "channel": "updates", "subscription_id": s.Subscription, "subscription_version": s.Version, "target": s.Config.Target}
			if w := managerHTTP(f.m, "/v1/platform/notifications/sync", sync); w.Code != 200 {
				t.Fatal(w.Code, w.Body.String())
			}
			sync["subscription_version"] = s.Version + 1
			if w := managerHTTP(f.m, "/v1/platform/notifications/sync", sync); w.Code != 409 {
				t.Fatal(w.Code)
			}
			cfg := s.Config
			cfg.Enabled = false
			paused := f.configureNotification(t, cfg, &s)
			if paused.Version != s.Version+1 {
				t.Fatal(paused)
			}
			f.reopenNotifications(t)
			if err := f.m.startPlatformNotifications(); err != nil {
				t.Fatal(err)
			}
			s = f.notificationState(t, va.SubscriptionID)
			if s.Config.Enabled || s.Cursor != 1 {
				t.Fatal(s)
			}
			cfg = s.Config
			cfg.Enabled = true
			f.configureNotification(t, cfg, &s)
			for i, v := range []notificationView{va, vb} {
				s := f.notificationState(t, v.SubscriptionID)
				if s.Cursor != 1 || s.Pending != nil {
					t.Fatal(s)
				}
				id := MemberIdentity{RoomIdentity: f.room.RoomIdentity, AgentID: f.members[i].AgentID, MembershipID: f.members[i].MembershipID}
				if p := inboxRoutingPreview(t, f.svc, id); p.SnapshotSeq != 1 {
					t.Fatal("reopened duplicate", p)
				}
			}
		})
	}
}

func TestNotificationExtensionStrictAdmissionAndMemberCLI(t *testing.T) {
	f := newAccountExtensionFixture(t, "controlled", nil)
	a := f.connection(t, "alice")
	cfg := f.notificationConfig(a, 0)
	raw, _ := json.Marshal(cfg)
	var object map[string]any
	_ = json.Unmarshal(raw, &object)
	base := map[string]any{"service_epoch": f.m.epoch, "caller": humanCaller, "room_id": f.room.RoomID, "room_instance": f.room.RoomInstance, "provider": f.provider, "channel": "updates", "subscription_version": 0, "config": object}
	for _, change := range []func(){func() { object["unknown"] = true }, func() { object["interval_seconds"] = 0 }, func() { base["caller"] = agentCaller(f.members[0].AgentID, f.members[0].MembershipID) }, func() { base["channel"] = "missing" }} {
		change()
		w := managerHTTP(f.m, "/v1/platform/notifications/configure", base)
		if w.Code == 200 {
			t.Fatal("invalid settings accepted", w.Body.String())
		}
		delete(object, "unknown")
		object["interval_seconds"] = 3
		base["caller"] = humanCaller
		base["channel"] = "updates"
	}
	req := f.request(t, 0, a, true)
	req.Input.ExpectedBindingRevision = nil
	req.Input.Notification = &memberNotificationSettings{Channel: "updates", Config: raw}
	client, endpoint := toolPipeServer(t, f.m)
	args := []string{"member", "notifications", "--platform-id", a.ID, "--platform-version", strconv.FormatUint(a.Version, 10), "--notification-version", "0", "--operation-id", req.OperationID, "--source-seq", strconv.FormatUint(req.SourceSeq, 10), "--enabled", "true", "--notification-channel", "updates", "--notification-config", string(raw)}
	var out bytes.Buffer
	if err := runPlatformConnectWithClient(t.Context(), args, &out, &out, cliToolEnv(endpoint, f.svc, f.members[0]), client); err != nil {
		t.Fatal(err, out.String())
	}
	var op platformMemberOperation
	if json.Unmarshal(out.Bytes(), &op) != nil || op.Schema != 5 || op.Status != "completed" {
		t.Fatal(out.String())
	}
	w := managerHTTP(f.m, "/v1/platforms/member/notifications", req)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	// Original-ID response recovery must never reapply the config.
	view := gitlabMemberGet(t, f.m, req)
	if view.Notification == nil || view.NotificationVersion != 1 {
		t.Fatal(view)
	}
	conflict := f.request(t, 0, a, true)
	conflict.Input.ExpectedBindingRevision = nil
	conflict.Input.Notification = req.Input.Notification
	if w := managerHTTP(f.m, "/v1/platforms/member/notifications", conflict); w.Code != 409 {
		t.Fatal(w.Code, w.Body.String())
	}
	// Native payload cannot route a member's approval to somebody else's Inbox.
	cross := f.request(t, 0, a, true)
	cross.Input.ExpectedBindingRevision = nil
	wrong := cfg
	wrong.Target = f.notificationConfig(a, 1).Target
	rawWrong, _ := json.Marshal(wrong)
	cross.Input.Notification = &memberNotificationSettings{Channel: "updates", Config: rawWrong}
	cross.Input.NotificationVersion = 1
	if w := managerHTTP(f.m, "/v1/platforms/member/notifications", cross); w.Code == 200 {
		t.Fatal("cross-member config accepted")
	}
	f.reopenNotifications(t)
	req.ServiceInfo = f.svc.info
	if w := managerHTTP(f.m, "/v1/platforms/member/status", platformMemberRequest{ServiceInfo: f.svc.info, Caller: req.Caller, OperationID: op.ID}); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	toggle := f.request(t, 0, a, false)
	client, endpoint = toolPipeServer(t, f.m)
	out.Reset()
	if err := runPlatformConnectWithClient(t.Context(), []string{"member", "notifications", "--platform-id", a.ID, "--source-seq", strconv.FormatUint(toggle.SourceSeq, 10), "--enabled", "false"}, &out, &out, cliToolEnv(endpoint, f.svc, f.members[0]), client); err != nil {
		t.Fatal(err, out.String())
	}

}

func TestNotificationExtensionSavedCodecMissingRejectsUnchanged(t *testing.T) {
	f := newAccountExtensionFixture(t, "controlled", nil)
	a := f.connection(t, "alice")
	v := f.configureNotification(t, f.notificationConfig(a, 0), nil)
	if err := f.m.startPlatformNotifications(); err != nil {
		t.Fatal(err)
	}
	waitAccountNotification(t, func() bool { s := f.notificationState(t, v.SubscriptionID); return s.Cursor == 1 && s.Pending == nil })
	dir := f.m.store.dir
	if err := f.m.close(); err != nil {
		t.Fatal(err)
	}
	before := map[string][]byte{}
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, e := os.ReadFile(path)
			if e == nil {
				before[path] = b
			}
		}
		return err
	})
	_, err := openRoomManagerWithCatalog(dir, 7, nil, emptyPlatformCatalog())
	if err == nil {
		t.Fatal("missing saved codec accepted")
	}
	for path, b := range before {
		after, e := os.ReadFile(path)
		if e != nil || !bytes.Equal(b, after) {
			t.Fatal("missing capability changed evidence", path, e)
		}
	}
}

func TestNotificationExtensionCandidateAndAckFailures(t *testing.T) {
	for _, boundary := range []string{"pending_write", "capacity", "ack_write"} {
		t.Run(boundary, func(t *testing.T) {
			f := newAccountExtensionFixture(t, "controlled", nil)
			a := f.connection(t, "alice")
			v := f.configureNotification(t, f.notificationConfig(a, 0), nil)
			s := f.notificationState(t, v.SubscriptionID)
			key := s.Metadata().Key
			runner := f.m.notifications.NewRunnerLocked(key)
			original := f.m.store.ops.createTemp
			if boundary == "pending_write" {
				f.m.store.ops.createTemp = func(string, string) (snapshotFile, error) {
					return nil, errors.New("controlled pending persistence failure")
				}
			}
			if boundary == "capacity" {
				f.m.notifications.Limits.Inbox = 0
			}
			_, _ = runner.Step(t.Context())
			if boundary != "ack_write" {
				if s := f.notificationState(t, v.SubscriptionID); s.Cursor != 0 || s.Pending != nil {
					t.Fatal("failed candidate advanced cursor", s)
				}
				f.m.store.ops.createTemp = original
				f.m.notifications.Limits = notification.DefaultLimits()
				_, _ = runner.Step(t.Context())
			}
			pending := f.notificationState(t, v.SubscriptionID)
			if pending.Cursor != 1 || pending.Pending == nil {
				t.Fatal(pending)
			}
			if boundary == "ack_write" {
				f.m.store.ops.createTemp = func(string, string) (snapshotFile, error) {
					return nil, errors.New("controlled ack persistence failure")
				}
				if err := f.m.notifications.Deliver(t.Context(), key, pending.Version); err == nil {
					t.Fatal("ack failure hidden")
				}
				f.m.store.ops.createTemp = original
				if p := inboxRoutingPreview(t, f.svc, subscriptionMember(pending.Metadata())); p.SnapshotSeq != 1 || f.notificationState(t, v.SubscriptionID).Pending == nil {
					t.Fatal("durable delivery not retained", p)
				}
				f.reopenNotifications(t)
			}
			pending = f.notificationState(t, v.SubscriptionID)
			if err := f.m.notifications.Deliver(t.Context(), key, pending.Version); err != nil {
				t.Fatal(err)
			}
			if p := inboxRoutingPreview(t, f.svc, subscriptionMember(pending.Metadata())); p.SnapshotSeq != 1 || f.notificationState(t, v.SubscriptionID).Pending != nil {
				t.Fatal("ack retry duplicated delivery", p)
			}
		})
	}
}

func TestNotificationExtensionDisableAndCloseDrainNative(t *testing.T) {
	for _, boundary := range []string{"disable", "close", "account"} {
		t.Run(boundary, func(t *testing.T) {
			entered, canceled, release := make(chan struct{}), make(chan struct{}), make(chan struct{})
			native := &observedAccountEndpoint{Endpoint: accountplatform.Endpoint{Provider: "controlled"}, collect: func(ctx context.Context, _ platform.CLIProfile, _ platform.AccountIdentity) error {
				close(entered)
				<-ctx.Done()
				close(canceled)
				<-release
				return nil
			}}
			f := newAccountExtensionFixture(t, "controlled", native)
			a := f.connection(t, "alice")
			v := f.configureNotification(t, f.notificationConfig(a, 0), nil)
			if err := f.m.startPlatformNotifications(); err != nil {
				t.Fatal(err)
			}
			awaitEventSignal(t, entered, "collector not started")
			done := make(chan error, 1)
			if boundary == "close" {
				go func() { done <- f.m.close() }()
			} else if boundary == "account" {
				go func() {
					p := accountplatform.Profile(f.provider, "bob")
					w := managerHTTP(f.m, "/v1/platforms/save", managedPlatformRequest{ServiceEpoch: f.m.epoch, Caller: humanCaller, ID: a.ID, Version: a.Version, Name: a.Name, Provider: f.provider, URL: a.URL, CLIProfile: &p, ReferencedRooms: []RoomIdentity{f.room.RoomIdentity}})
					if w.Code != 200 {
						done <- errors.New(w.Body.String())
					} else {
						done <- nil
					}
				}()
			} else {
				cfg := f.notificationState(t, v.SubscriptionID).Config
				cfg.Enabled = false
				raw, _ := json.Marshal(cfg)
				go func() {
					_, err := f.m.configureSelectedNotification(context.Background(), notification.Key{Owner: f.room.RoomIdentity, Source: accountplatform.SourceID(f.provider), SubscriptionID: v.SubscriptionID}, v.Version, raw)
					done <- err
				}()
			}
			awaitEventSignal(t, canceled, "collector not canceled")
			select {
			case err := <-done:
				t.Fatal("returned before native settlement", err)
			default:
			}
			close(release)
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("drain blocked")
			}
			if boundary != "close" {
				s := f.notificationState(t, v.SubscriptionID)
				if s.Cursor != 0 || s.Pending != nil || boundary == "disable" && s.Config.Enabled || boundary == "account" && (!s.Paused || s.Account.Identity.ID.Value != "alice") {
					t.Fatal("late query crossed the saved boundary", s)
				}
				if boundary == "account" {
					file, err := f.m.platforms.Load()
					if err != nil {
						t.Fatal(err)
					}
					w := managerHTTP(f.m, "/v1/platforms/verify", managedPlatformRequest{ServiceEpoch: f.m.epoch, Caller: humanCaller, ID: a.ID, Version: file.Platforms[0].Version})
					if w.Code == 200 || f.native.collects.Load() != 1 {
						t.Fatal("replacement account inherited source progress", w.Code, w.Body.String())
					}
				}
			}
		})
	}
}

func TestNotificationExtensionReferenceManagedActionAndUnknown(t *testing.T) {
	f := newAccountExtensionFixture(t, "controlled", nil)
	a := f.connection(t, "alice")
	f.enable(t, 0, a)
	v := f.configureNotification(t, f.notificationConfig(a, 0), nil)
	key := notification.Key{Owner: f.room.RoomIdentity, Source: accountplatform.SourceID(f.provider), SubscriptionID: v.SubscriptionID}
	_, _ = f.m.notifications.NewRunnerLocked(key).Step(t.Context())
	source := f.notificationState(t, v.SubscriptionID).Pending.Source
	id := MemberIdentity{RoomIdentity: f.room.RoomIdentity, AgentID: f.members[0].AgentID, MembershipID: f.members[0].MembershipID}
	post, err := f.svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: f.room.RoomIdentity, Caller: humanCaller, ClientMessageID: "controlled-comment-authority", Text: "在这个受控 Issue 留言：已收到。"})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.store.SaveAgent(AgentSnapshot{Version: formatVersion, MemberIdentity: id, TurnNumber: 1, LastOfferedUnreadSeq: post.Seq, Turn: &TurnRecord{Number: 1, Status: "running", SnapshotSeq: post.Seq, OfferedUnreadSeq: post.Seq}}); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(actionResolveRequest{TurnNumber: 1, Locator: platform.TargetLocator{Source: &source}})
	out, err := f.run(t, 0, a.ToolEntryID, "actions", "resolve", "--request", string(raw))
	var resolved actionTargetView
	if err != nil || json.Unmarshal([]byte(out), &resolved) != nil || resolved.TargetRef == "" || len(resolved.Actions) != 1 {
		t.Fatal(err, out)
	}
	if out, err := f.run(t, 1, a.ToolEntryID, "actions", "resolve", "--request", string(raw)); err == nil {
		t.Fatal("cross-member target resolved", out)
	}
	policy, err := f.svc.store.readAgentPolicy(id)
	if err != nil {
		t.Fatal(err)
	}
	q := agentActionRequest{followupCommand: followupCommand{TurnNumber: 1}, TargetRef: resolved.TargetRef, ID: "controlled-comment", PolicyToken: policy.PolicyToken, Authority: agentActionAuthority{Type: "human_reply", RoomSeq: post.Seq, Reason: "原人类指令明确目标及正文"}, Operation: platform.OperationObjectComment, Input: CommentInput{Body: "已收到。"}}
	run := func(q agentActionRequest) string {
		t.Helper()
		raw, _ := json.Marshal(q)
		out, err := f.run(t, 0, a.ToolEntryID, "actions", "execute", "--request", string(raw))
		if err != nil {
			t.Fatal(err, out)
		}
		var result struct {
			Status string `json:"status"`
		}
		if json.Unmarshal([]byte(out), &result) != nil {
			t.Fatal(out)
		}
		return result.Status
	}
	if s := run(q); s != "succeeded" || f.native.comments.Load() != 1 {
		t.Fatal(s, f.native.comments.Load())
	}
	if s := run(q); s != "succeeded" || f.native.comments.Load() != 1 {
		t.Fatal("duplicate dispatched", s)
	}
	denied := q
	denied.ID = "controlled-denied"
	denied.PolicyToken = "stale-policy"
	deniedRaw, _ := json.Marshal(denied)
	if out, err := f.run(t, 0, a.ToolEntryID, "actions", "execute", "--request", string(deniedRaw)); err == nil || f.native.comments.Load() != 1 {
		t.Fatal("unauthorized action reached native endpoint", err, out)
	}

	// Only the native result changes; ledger, authorization and target owners are real.
	f.native.comment = func(ctx context.Context, p platform.CLIProfile, a platform.AccountIdentity, q platform.TargetActionRequest) (platform.TargetActionResult, error) {
		return platform.TargetActionResult{Target: q.Target, Account: a, Status: "unknown", ReasonCode: "response_lost", RetryClass: "never"}, nil
	}
	q.ID = "controlled-unknown"
	if s := run(q); s != "unknown" || f.native.comments.Load() != 2 {
		t.Fatal(s)
	}
	if s := run(q); s != "unknown" || f.native.comments.Load() != 2 {
		t.Fatal("unknown replayed", s)
	}
	f.reopenNotifications(t)
	if s := run(q); s != "unknown" || f.native.comments.Load() != 2 {
		t.Fatal("reopened unknown replayed", s)
	}
}

func TestNotificationExtensionCredentialRecoveryUsesSameAccount(t *testing.T) {
	native := &observedAccountEndpoint{Endpoint: accountplatform.Endpoint{Provider: "controlled"}, collect: func(context.Context, platform.CLIProfile, platform.AccountIdentity) error {
		return platform.ErrCredential
	}}
	f := newAccountExtensionFixture(t, "controlled", native)
	a := f.connection(t, "alice")
	v := f.configureNotification(t, f.notificationConfig(a, 0), nil)
	key := notification.Key{Owner: f.room.RoomIdentity, Source: accountplatform.SourceID(f.provider), SubscriptionID: v.SubscriptionID}
	_, _ = f.m.notifications.NewRunnerLocked(key).Step(t.Context())
	s := f.notificationState(t, v.SubscriptionID)
	if !s.Paused || s.Cursor != 0 {
		t.Fatal(s)
	}
	native.collect = nil
	// Verification goes through the ordinary connection endpoint and invokes the
	// selected recovery contribution; no registry or source files are edited.
	w := managerHTTP(f.m, "/v1/platforms/verify", managedPlatformRequest{ServiceEpoch: f.m.epoch, Caller: humanCaller, ID: a.ID, Version: a.Version})
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	s = f.notificationState(t, v.SubscriptionID)
	if s.Paused || s.Cursor != 0 || s.Account.Identity.ID.Value != "alice" {
		t.Fatal(s)
	}
	_, _ = f.m.notifications.NewRunnerLocked(key).Step(t.Context())
	if s = f.notificationState(t, v.SubscriptionID); s.Pending == nil || s.Pending.Text != "alice/notification" {
		t.Fatal(s)
	}
}
