//go:build integration || e2e

package room

import (
	"context"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform/notification"
)

func TestWorkContinuationSharedOfflineMaintenanceAndRelease(t *testing.T) {
	h, svc, source, members := sharedEventFixtureAt(t, t.TempDir())
	svc.inboxExpiry = notification.ExpiryPolicy{AfterDays: 3, SkipExpired: false}
	if err := h.m.notifications.Deliver(t.Context(), source.Metadata().Key, source.SubscriptionVersion); err != nil {
		t.Fatal(err)
	}
	a := sharedServiceReader(t, svc, members[0], 1)
	w, err := a.storage.prepareContinuation(t.Context(), a.execution, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	agent, err := svc.store.LoadAgent(a.storage.id)
	if err != nil {
		t.Fatal(err)
	}
	agent.Turn.WorkID, agent.Turn.WorkGeneration = w.WorkID, a.execution.Generation
	if err := svc.store.SaveAgent(agent); err != nil {
		t.Fatal(err)
	}
	a, err = newInputSession(t.Context(), svc, a.storage, a.execution.Generation, 1, false, a.validate)
	if err != nil {
		t.Fatal(err)
	}
	readInputStream(t, a, "tracked-shared", sharedRef(t, a), 100, true)
	b := sharedServiceReader(t, svc, members[1], 1)
	readInputStream(t, b, "other-member", sharedRef(t, b), 100, true)
	other, err := svc.store.LoadAgent(b.storage.id)
	if err != nil {
		t.Fatal(err)
	}
	other.Turn.Status, other.Turn.EndKind = "completed", "end_turn"
	if err := svc.store.SaveAgent(other); err != nil {
		t.Fatal(err)
	}
	agent, err = svc.store.LoadAgent(a.storage.id)
	if err != nil {
		t.Fatal(err)
	}
	agent.Turn.Status = "failed"
	agent.Turn.Error = "after confirmed shared read"
	if err := svc.store.SaveAgent(agent); err != nil {
		t.Fatal(err)
	}
	saved := inspectContinuation(t, a)
	if len(saved.Pages) != 1 || saved.Pages[0].Kind != "shared" || saved.Pages[0].Shared == nil || saved.Pages[0].Evidence == nil || !saved.Pages[0].Evidence.Received {
		t.Fatal(saved)
	}
	if err := a.coordinate(t.Context(), func(r inputstream.ExecutionStorage) error { return r.Seal(a.execution) }); err != nil {
		t.Fatal(err)
	}
	// The body owner's native page is already released; the offline member's
	// persisted continuation must independently keep the shared record.
	p := svc.store.sharedHandle.Load()
	for _, page := range p.view.Load().root.Pages {
		if page.Request.Member == inputMember(a.storage.id) && page.State != "released" {
			t.Fatal(page)
		}
	}
	if err := svc.store.retireMemberInputs(t.Context(), a.storage.id.MembershipID); err != nil {
		t.Fatal(err)
	}
	h.clock.add(30 * 24 * time.Hour)
	if err := maintainSharedAndWait(t.Context(), h.m, svc); err != nil {
		t.Fatal(err)
	}
	if len(p.view.Load().records) != 1 || p.view.Load().snapshot.Reclaimed != 0 {
		t.Fatal("offline work lost shared body")
	}
	// Reopen the member repository, validate/copy the original delivery evidence,
	// then close through its original scheduling control and native barriers.
	reopened, err := svc.inputStorage(a.storage.id)
	if err != nil {
		t.Fatal(err)
	}
	a.storage = reopened
	restored := inspectContinuation(t, a)
	if restored.WorkID != saved.WorkID || restored.Pages[0].Evidence.Proof != saved.Pages[0].Evidence.Proof {
		t.Fatal("shared proof lost across owner restart", restored)
	}
	stop := &userStop{WorkID: restored.WorkID, ExpectedRevision: restored.Revision, ExecutionID: 1, Turn: 1, Generation: a.execution.Generation, Actor: humanCaller.Author, CreatedAt: time.Now().UTC()}
	if err := svc.store.saveScheduling(memberScheduling{Version: formatVersion, MemberIdentity: a.storage.id, Used: 1, UserStop: stop}); err != nil {
		t.Fatal(err)
	}
	if err := svc.store.stopContinuation(context.Background(), a.storage.id, stop, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := maintainSharedAndWait(t.Context(), h.m, svc); err != nil {
		t.Fatal(err)
	}
	if len(p.view.Load().records) != 0 || p.view.Load().snapshot.Reclaimed != 1 {
		t.Fatal("closed work did not release shared prefix", p.view.Load().snapshot)
	}
}
