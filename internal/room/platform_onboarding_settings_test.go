package room

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/go-aie/teamx/internal/platform/notification"
)

func selectedOnboardingRequest(t *testing.T, f *accountExtensionFixture, c managedPlatform, member int) platformOnboardingRequest {
	t.Helper()
	id, err := newOpaqueID()
	if err != nil {
		t.Fatal(err)
	}
	return platformOnboardingRequest{ServiceEpoch: f.m.epoch, Caller: humanCaller, OperationID: id, platformOnboardingSpec: platformOnboardingSpec{MemberIdentity: MemberIdentity{RoomIdentity: f.room.RoomIdentity, AgentID: f.members[member].AgentID, MembershipID: f.members[member].MembershipID}, PlatformID: c.ID, Provider: f.provider, Origin: c.URL, PreserveExisting: true, Notifications: new(true), Tool: new(true)}}
}

func prepareSelectedOnboarding(t *testing.T, f *accountExtensionFixture, req platformOnboardingRequest) platformOnboarding {
	t.Helper()
	f.m.mu.Lock()
	defer f.m.mu.Unlock()
	op, err := f.m.prepareOnboardingLocked(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	return op
}

func TestSelectedOnboardingDefaultsAndMemberIsolation(t *testing.T) {
	for _, provider := range []string{"controlled", "another-platform"} {
		t.Run(provider, func(t *testing.T) {
			f := newAccountExtensionFixture(t, provider, nil)
			c := f.connection(t, "alice")
			for member := range 2 {
				req := selectedOnboardingRequest(t, f, c, member)
				op := prepareSelectedOnboarding(t, f, req)
				if op.Schema != 5 || op.Notification == nil || op.Notification.Channel != "updates" {
					t.Fatal("missing selected source receipt", op)
				}
				op, err := f.m.applyOnboarding(t.Context(), req.OperationID, req.Caller.ID)
				if err != nil || op.Notifications.Status != "applied" || op.Tool.Status != "applied" {
					t.Fatal(op.Notifications, op.Tool, err)
				}
			}
			f.m.mu.Lock()
			states := f.m.notifications.StatesLocked(f.room.RoomIdentity)
			f.m.mu.Unlock()
			if len(states) != 2 || states[0].Metadata().Target == states[1].Metadata().Target {
				t.Fatal("member subscriptions were conflated", states)
			}
			// Quick Add preserves an existing explicit notification opt-out.
			s := f.notificationState(t, states[0].Metadata().Key.SubscriptionID)
			cfg := s.Config
			cfg.Enabled = false
			f.configureNotification(t, cfg, &s)
			before := f.notificationState(t, s.Subscription)
			member := 0
			if cfg.Target.MembershipID == f.members[1].MembershipID {
				member = 1
			}
			req := selectedOnboardingRequest(t, f, c, member)
			op := prepareSelectedOnboarding(t, f, req)
			if op.Notifications.Status != "preserved" {
				t.Fatal(op.Notifications)
			}
			if _, err := f.m.applyOnboarding(t.Context(), req.OperationID, req.Caller.ID); err != nil {
				t.Fatal(err)
			}
			if after := f.notificationState(t, s.Subscription); !reflect.DeepEqual(before, after) {
				t.Fatal("existing opt-out changed")
			}
		})
	}
}

func TestSelectedOnboardingRecoversLostReceiptWithoutReapplying(t *testing.T) {
	f := newAccountExtensionFixture(t, "controlled", nil)
	c := f.connection(t, "alice")
	req := selectedOnboardingRequest(t, f, c, 0)
	prepareSelectedOnboarding(t, f, req)
	original, saves := f.m.store.ops, 0
	f.m.store.ops.rename = func(old, next string) error {
		if next == f.m.onboardingPath(req.OperationID) {
			saves++
			if saves == 2 {
				return errors.New("lost notification receipt")
			}
		}
		return original.rename(old, next)
	}
	if _, err := f.m.applyOnboarding(t.Context(), req.OperationID, req.Caller.ID); err == nil || saves != 2 {
		t.Fatal("receipt failure was not exercised", err, saves)
	}
	f.m.store.ops = original
	f.m.mu.Lock()
	states := f.m.notifications.StatesLocked(f.room.RoomIdentity)
	f.m.mu.Unlock()
	if len(states) != 1 {
		t.Fatal(states)
	}
	id := states[0].Metadata().Key.SubscriptionID
	before := f.notificationState(t, id)
	f.reopenNotifications(t)
	op, err := f.m.applyOnboarding(t.Context(), req.OperationID, req.Caller.ID)
	if err != nil || op.Notifications.Status != "applied" || op.Tool.Status != "applied" {
		t.Fatal(op.Notifications, op.Tool, err)
	}
	if after := f.notificationState(t, id); !reflect.DeepEqual(before, after) {
		t.Fatal("recovery reapplied the subscription")
	}
}

func TestSelectedOnboardingRejectsChangedSettingsAndInvalidPayload(t *testing.T) {
	f := newAccountExtensionFixture(t, "controlled", nil)
	c := f.connection(t, "alice")
	req := selectedOnboardingRequest(t, f, c, 0)
	op := prepareSelectedOnboarding(t, f, req)
	bad := op
	bad.Notification = &memberNotificationSettings{Channel: "updates", Config: append(json.RawMessage(nil), op.Notification.Config...)}
	var cfg map[string]any
	_ = json.Unmarshal(bad.Notification.Config, &cfg)
	cfg["unknown"] = true
	bad.Notification.Config, _ = json.Marshal(cfg)
	if f.m.validOnboarding(bad) {
		t.Fatal("source strict codec was bypassed")
	}
	bad.Notification.Channel = "missing"
	if f.m.validOnboarding(bad) {
		t.Fatal("unknown channel admitted")
	}
	concurrent := f.notificationConfig(c, 0)
	concurrent.IntervalSeconds = 9
	f.configureNotification(t, concurrent, nil)
	op, err := f.m.applyOnboarding(t.Context(), req.OperationID, req.Caller.ID)
	if err != nil || op.Notifications.Status != "failed" || op.Notifications.ErrorCode != "settings_changed" {
		t.Fatal(op.Notifications, err)
	}
	f.m.mu.Lock()
	s, err := f.m.notifications.CurrentLocked(f.room.RoomIdentity, notification.SourceID{Provider: f.provider, Channel: "updates"}, c.ID, op.notificationTarget())
	f.m.mu.Unlock()
	if err != nil || s.Metadata().Version != 1 {
		t.Fatal("concurrent settings overwritten", err)
	}
}
