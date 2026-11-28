//go:build integration || e2e

package room

import (
	"testing"

	"github.com/go-aie/teamx/internal/platform/scion"
)

func TestPlatformHumanIdentitiesScionNotifications(t *testing.T) {
	m, _, _, c, id, _ := scionNotificationHarness(t)
	cfg := scion.DefaultConfig(c.ID)
	cfg.Repository, cfg.Target = "Owner/repo", platformMemberTarget(id)
	scionHTTPConfig(t, m, id, cfg, nil)
	got, err := m.platformHumanIdentities(t.Context(), id)
	if err != nil || len(got) != 1 || got[0].Account.ID.Namespace != "scion:subject" || got[0].Account.ID.Value != "alice" || got[0].Username != "alice" {
		t.Fatal("Scion subscription missing verified subject", got, err)
	}
}

func TestPlatformHumanIdentitiesSharedGrantBoundary(t *testing.T) {
	h, svc, _, members := sharedEventFixtureAt(t, t.TempDir())
	for _, id := range members {
		got, err := h.m.platformHumanIdentities(t.Context(), id)
		if err != nil || len(got) != 1 || got[0].Account.Provider != "gitlab" {
			t.Fatal("shared reader missing account mapping", got, err)
		}
	}
	p := svc.store.sharedHandle.Load()
	version := p.view.Load().root.ConfigVersion
	// The fixture's first member also has a private subscription. Revoke only
	// the second member, whose account association comes solely from this Grant.
	if _, err := svc.configureSharedMembers(t.Context(), version, members[:1]); err != nil {
		t.Fatal(err)
	}
	if got, err := h.m.platformHumanIdentities(t.Context(), members[1]); err != nil || len(got) != 0 {
		t.Fatal("revoked shared reader kept account mapping", got, err)
	}
}
