package room

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	gitlabapp "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	larkapp "github.com/go-aie/teamx/internal/app/builtinplatforms/lark"
	scionapp "github.com/go-aie/teamx/internal/app/builtinplatforms/scion"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/lark"
	"github.com/go-aie/teamx/internal/platform/notification"
)

func replaceNotificationApplication(t *testing.T, m *roomManager, id notification.SourceID, change func(*platforms.Source)) {
	t.Helper()
	var factories []platforms.Factory
	for _, d := range m.platformCatalog.Definitions() {
		for i := range d.Sources {
			if d.Sources[i].ID == id {
				change(&d.Sources[i])
			}
		}
		factories = append(factories, func() platforms.Definition { return d })
	}
	c, err := platforms.NewCatalog(factories...)
	if err != nil {
		t.Fatal(err)
	}
	m.platformCatalog = c
}

func TestSelectedNotificationBindingsUseOneNativeRuntimePerProvider(t *testing.T) {
	seen := map[notification.SourceID]any{}
	factories := []platforms.Factory{}
	for _, factory := range []platforms.Factory{larkapp.Definition, gitlabapp.Definition, scionapp.Definition} {
		d := factory()
		for i := range d.Sources {
			source := &d.Sources[i]
			id, bind := source.ID, source.BindExecution
			source.BindExecution = func(s notification.Source, h notification.RuntimeHost, e platforms.NotificationExecution) (notification.Runtime, error) {
				if _, duplicate := seen[id]; duplicate {
					t.Error("source bound twice", id)
				}
				seen[id] = e.Runtime.Native
				return bind(s, h, e)
			}
		}
		factories = append(factories, func() platforms.Definition { return d })
	}
	c, err := platforms.NewCatalog(factories...)
	if err != nil {
		t.Fatal(err)
	}
	m, err := openRoomManagerWithCatalog(t.TempDir(), 7, nil, c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.close() })
	if len(seen) != 4 {
		t.Fatal("not all four selected sources bound", len(seen))
	}
	for id, native := range seen {
		if native == nil || native != m.connectionProviders[id.Provider].Runtime.Native || m.notifications.Source(id) == nil {
			t.Fatal("source bypassed selected account runtime", id)
		}
	}
}

func TestSelectedLarkNotificationReaderAndMemberConfig(t *testing.T) {
	parallelFixtureTest(t)
	h := newLarkSearchHarnessWithMembers(t, 1)
	calls := 0
	replaceNotificationApplication(t, h.m, lark.MessagesSourceID, func(s *platforms.Source) {
		original := s.Application.MemberConfig
		s.Application.MemberConfig = func(q platforms.NotificationMemberRequest) (platforms.NotificationMemberResult, error) {
			calls++
			if q.PlatformID != h.c.ID || q.Target != inboxTarget(MemberIdentity{RoomIdentity: h.room.RoomIdentity, AgentID: h.members[0].AgentID, MembershipID: h.members[0].MembershipID}) {
				t.Error("member scope changed")
			}
			return original(q)
		}
	})
	h.start() // Real fixture CLI reads through the selected shared native factory.
	before := h.state()
	enabled := false
	cfg, err := memberNotificationConfig(h.m, platformMemberView{MemberIdentity: MemberIdentity{RoomIdentity: h.room.RoomIdentity, AgentID: h.members[0].AgentID, MembershipID: h.members[0].MembershipID}, Config: rangeConfigPtrForTest(before.Config)}, platformMemberInput{PlatformID: h.c.ID, Enabled: &enabled})
	if err != nil || calls != 1 || cfg.Enabled || cfg.BackfillStart != before.Config.BackfillStart {
		t.Fatal("selected member rules were bypassed", err, calls)
	}
	replaceNotificationApplication(t, h.m, lark.MessagesSourceID, func(s *platforms.Source) { s.Application.MemberConfig = nil })
	if _, err = memberNotificationConfig(h.m, platformMemberView{}, platformMemberInput{PlatformID: h.c.ID, Enabled: &enabled}); !errors.Is(err, ErrRequest) || calls != 1 {
		t.Fatal("missing member capability fell back", err)
	}
	replaceNotificationApplication(t, h.m, lark.MessagesSourceID, func(s *platforms.Source) { s.Application = nil })
	if _, err = h.m.configureLarkNotification(context.Background(), before.Metadata().Key, before.SubscriptionVersion, cfg); !errors.Is(err, ErrRequest) {
		t.Fatal("missing application accepted configuration", err)
	}
	// The original source state and durable progress remain untouched.
	h.m.mu.Lock()
	saved, ok := h.m.notifications.StateLocked(before.Metadata().Key)
	h.m.mu.Unlock()
	if !ok || saved.Metadata() != before.Metadata() {
		t.Fatal("missing capability changed subscription")
	}
}

func TestUnselectedNotificationsHaveNoWorkersOrConfigurationFallback(t *testing.T) {
	c, err := platforms.NewCatalog()
	if err != nil {
		t.Fatal(err)
	}
	m, err := openRoomManagerWithCatalog(t.TempDir(), 7, nil, c)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.close() })
	for _, id := range []notification.SourceID{{Provider: "lark", Channel: "messages"}, {Provider: "gitlab", Channel: "events"}, {Provider: "gitlab", Channel: "todos"}, {Provider: "scion", Channel: "workitems"}} {
		if m.notifications.Source(id) != nil || m.connectionProviders[id.Provider].Runtime.Native != nil {
			t.Fatal("unselected source acquired runtime", id)
		}
	}
	if _, err = m.configureLarkNotification(context.Background(), notification.Key{Source: lark.MessagesSourceID}, 0, lark.Config{}); !errors.Is(err, ErrRequest) {
		t.Fatal("unselected source fell back", err)
	}
}

func TestSelectedNotificationNativeErrorKeepsHTTPPermissionStatus(t *testing.T) {
	connection := scionapp.Definition().Connection
	if connection == nil {
		t.Fatal("missing application")
	}
	err := connection.Bind().AccountProcess.Error(5, []byte(`{"schema":"scion.cli.error/v1","reason":"PERMISSION_DENIED","exit_code":5}`), nil)
	w := httptest.NewRecorder()
	writeAPIError(w, err)
	if w.Code != 403 || !strings.Contains(w.Body.String(), `"permission_denied"`) {
		t.Fatal(w.Code, w.Body.String())
	}
}
