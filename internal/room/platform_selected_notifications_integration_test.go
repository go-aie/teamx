//go:build integration || e2e

package room

import (
	"context"
	"encoding/json"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/scion"
)

type notificationApplicationCalls struct{ configure, view, summary, repository atomic.Int32 }

func observeNotificationApplication(t *testing.T, m *roomManager, id notification.SourceID) *notificationApplicationCalls {
	t.Helper()
	calls := &notificationApplicationCalls{}
	replaceNotificationApplication(t, m, id, func(s *platforms.Source) {
		a := s.Application
		configure, view, summary, repository := a.Configure, a.View, a.Summary, a.ReadRepository
		a.Configure = func(owner platform.RoomIdentity, current notification.State, account registry.Account, cfg, evidence any, now time.Time, schema int) (notification.State, error) {
			calls.configure.Add(1)
			return configure(owner, current, account, cfg, evidence, now, schema)
		}
		a.View = func(owner platform.RoomIdentity, state notification.State, now time.Time, expiry notification.ExpiryPolicy, schema int) platforms.NotificationView {
			calls.view.Add(1)
			return view(owner, state, now, expiry, schema)
		}
		a.Summary = func(state notification.State, now time.Time) platforms.NotificationSummary {
			calls.summary.Add(1)
			return summary(state, now)
		}
		if repository != nil {
			a.ReadRepository = func(ctx context.Context, e platforms.NotificationExecution, a platforms.NotificationAccess, name string) (any, error) {
				calls.repository.Add(1)
				if !m.mu.TryLock() {
					t.Error("repository read holds manager lock")
				} else {
					m.mu.Unlock()
				}
				return repository(ctx, e, a, name)
			}
		}
	})
	return calls
}
func assertSelectedNotificationApplication(t *testing.T, m *roomManager, state notification.State, calls *notificationApplicationCalls) {
	t.Helper()
	m.mu.Lock()
	_, err := m.notificationViewLocked(state.Metadata().Key.Owner, state.Metadata().Key.Source, state)
	path, pathErr := m.notifications.StatePathLocked(state.Metadata().Key)
	m.mu.Unlock()
	if err != nil || pathErr != nil {
		t.Fatal(err, pathErr)
	}
	summary := m.summarizeNotification(state, m.notifications.Now())
	if summary.Version != state.Metadata().Version || calls.configure.Load() != 1 || calls.view.Load() != 1 || calls.summary.Load() != 1 {
		t.Fatal("selected application bypassed", calls.configure.Load(), calls.view.Load(), calls.summary.Load())
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var envelope struct {
		State json.RawMessage `json:"state"`
	}
	if err = json.Unmarshal(raw, &envelope); err != nil {
		t.Fatal(err)
	}
	decoded, err := m.notifications.Source(state.Metadata().Key.Source).Decode(envelope.State, state.Metadata().Key.Owner)
	if err != nil || decoded.Metadata() != state.Metadata() {
		t.Fatal("native saved format changed", err)
	}
	observed, err := json.Marshal(decoded)
	if err != nil || len(observed) == 0 {
		t.Fatal(err)
	}
}
func TestSelectedGitLabNotificationConfigurationAndDiagnostics(t *testing.T) {
	for _, channel := range []string{"events", "todos"} {
		t.Run(channel, func(t *testing.T) {
			if channel == "events" {
				h, _ := newIndependentEventHarness(t)
				s := h.state()
				calls := observeNotificationApplication(t, h.m, gitlab.EventsSourceID)
				cfg := s.Config
				cfg.IntervalSeconds++
				next, err := h.m.configureEventsSubscription(context.Background(), s.Metadata().Key, s.SubscriptionVersion, cfg)
				if err != nil {
					t.Fatal(err)
				}
				assertSelectedNotificationApplication(t, h.m, next, calls)
			} else {
				h := newTodoHarness(t)
				s := h.state()
				calls := observeNotificationApplication(t, h.m, gitlab.TodosSourceID)
				cfg := s.Config
				cfg.IntervalSeconds++
				next, err := h.m.configureTodosSubscription(context.Background(), s.Metadata().Key, s.SubscriptionVersion, cfg)
				if err != nil {
					t.Fatal(err)
				}
				assertSelectedNotificationApplication(t, h.m, next, calls)
			}
		})
	}
}
func TestSelectedScionNotificationRepositoryAndDiagnostics(t *testing.T) {
	m, _, _, c, id, _ := scionNotificationHarness(t)
	calls := observeNotificationApplication(t, m, scion.WorkitemsSourceID)
	cfg := scion.DefaultConfig(c.ID)
	cfg.Repository = "Owner/repo"
	cfg.Target = inboxTarget(id)
	next, err := m.configureScionSubscription(context.Background(), notification.Key{Owner: id.RoomIdentity, Source: scion.WorkitemsSourceID}, 0, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if calls.repository.Load() != 1 {
		t.Fatal("repository verification bypassed selected application")
	}
	assertSelectedNotificationApplication(t, m, next, calls)
}
