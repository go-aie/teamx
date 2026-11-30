package room

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/lark"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func identityContextFixture(provider, instance, namespace, id, username string) platformHumanIdentity {
	return platformHumanIdentity{Account: platform.AccountIdentity{
		IdentityScope: platform.IdentityScope{Provider: provider, Instance: instance},
		ID:            platform.ExternalID{Namespace: namespace, Value: id},
	}, Username: username}
}

func TestPlatformIdentityContextPreservesNativeScopes(t *testing.T) {
	identities := []platformHumanIdentity{
		identityContextFixture("scion", "https://scion.invalid", "scion:subject", "subject-self", "scion-name"),
		identityContextFixture("lark", "https://open.feishu.cn", "lark:open_id:cli_app", "ou_self", "飞书名字"),
		identityContextFixture("gitlab", "https://one.invalid", "gitlab:rest:id", "123", "same-name"),
		identityContextFixture("gitlab", "https://two.invalid", "gitlab:rest:id", "123", "same-name"),
	}
	identities[1].Account.Tenant = platform.ExternalID{Namespace: "lark:tenant_key", Value: "tenant-self"}
	original := slices.Clone(identities)
	text, digest := platformIdentityContext(identities, map[string]string{"lark": "Feishu"})
	for _, want := range []string{"subject-self", "scion-name", "ou_self", `Feishu / "https://open.feishu.cn" / tenant lark:tenant_key="tenant-self": "飞书名字"; lark:open_id:cli_app="ou_self"`, "https://one.invalid", "https://two.invalid", "this complete mapping replaces any previous mapping"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in identity context: %s", want, text)
		}
	}
	if strings.Count(text, "same-name") != 2 || !slices.Equal(identities, original) {
		t.Fatal("native instances merged or caller's snapshot changed")
	}
	slices.Reverse(identities)
	identities = append(identities, identities[0])
	if got, token := platformIdentityContext(identities, map[string]string{"lark": "Feishu"}); got != text || token != digest {
		t.Fatal("ordering or duplicate connections caused a context refresh")
	}
	_, emptyDigest := platformIdentityContext(nil, nil)
	if emptyDigest == digest || emptyDigest == "" {
		t.Fatal("empty mapping must be a distinct complete snapshot")
	}
}

func TestPlatformIdentitySupplyChangesFailureAndSessionRebuild(t *testing.T) {
	h := newInboxHarness(t, InboxLimits{})
	inboxCall[InboxReceipt](t, h, h.receive("identity-context"))
	inboxRunning(t, h, 1, 1)
	identities := []platformHumanIdentity{identityContextFixture("gitlab", "https://gitlab.invalid", "gitlab:rest:id", "123", "gitlab-name")}
	var prompts []string
	var snapshotErr error
	fail := false
	b := dshBackend{store: h.store,
		platformIdentities: func(_ context.Context, id MemberIdentity) ([]platformHumanIdentity, error) {
			if id != h.id {
				t.Fatal("identity query escaped the current member")
			}
			return identities, snapshotErr
		},
		open: func(context.Context, dsh.Options) (dshComponent, error) {
			return &adapterComponent{run: func(_ context.Context, prompt string) (dsh.TurnResult, error) {
				prompts = append(prompts, prompt)
				if fail {
					return dsh.TurnResult{}, errors.New("rejected prompt")
				}
				return dsh.TurnResult{}, nil
			}}, nil
		},
	}
	s, err := b.OpenSession(h.ctx, adapterOptions(h.store, h.id))
	if err != nil {
		t.Fatal(err)
	}
	run := func(wantMapping bool) {
		t.Helper()
		if err := s.Run(h.ctx, UnreadChanged{MemberIdentity: h.id}); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(prompts[len(prompts)-1], "Verified platform accounts for the current human operator"); got != wantMapping {
			t.Fatalf("mapping supplied=%v, want %v: %s", got, wantMapping, prompts[len(prompts)-1])
		}
	}
	run(true)
	run(false)
	if _, err := h.store.changePolicy(h.id, humanCaller, policyRule()); err != nil {
		t.Fatal(err)
	}
	run(false) // Rules change independently from account identity.
	identities = append(identities, identityContextFixture("scion", "https://scion.invalid", "scion:subject", "scion-self", "other-name"))
	run(true)
	run(false)
	identities = identities[1:]
	run(true)
	if strings.Contains(prompts[len(prompts)-1], "gitlab-name") {
		t.Fatal("removed identity survived in the replacement mapping")
	}
	identities = nil
	run(true)
	if !strings.Contains(prompts[len(prompts)-1], "No verified platform account mappings are currently available.") {
		t.Fatal("last disconnect did not explicitly clear the mapping")
	}
	run(false)
	fail = true
	if err := s.Run(h.ctx, UnreadChanged{MemberIdentity: h.id}); err == nil {
		t.Fatal("expected model failure")
	}
	fail = false
	run(true)
	identities = []platformHumanIdentity{identityContextFixture("lark", "https://open.feishu.cn", "lark:open_id:cli_app", "ou_new", "new-name")}
	snapshotErr = errors.New("local snapshot unavailable")
	count := len(prompts)
	if err := s.Run(h.ctx, UnreadChanged{MemberIdentity: h.id}); !errors.Is(err, snapshotErr) || len(prompts) != count {
		t.Fatal("unavailable snapshot reached the model", err)
	}
	snapshotErr = nil
	run(true)
	if err := s.Close(h.ctx); err != nil {
		t.Fatal(err)
	}
	b.recover = true
	s, err = b.OpenSession(h.ctx, adapterOptions(h.store, h.id))
	if err != nil {
		t.Fatal(err)
	}
	run(true)
	if err := s.Close(h.ctx); err != nil {
		t.Fatal(err)
	}
	rotated, err := rotateAdapterForTest(b, adapterOptions(h.store, h.id), true)
	if err != nil {
		t.Fatal(err)
	}
	s, err = rotated.(dshBackend).OpenSession(h.ctx, adapterOptions(h.store, h.id))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close(h.ctx)
	run(true)
}

func TestPlatformHumanIdentitiesBoundAccountsAndDisabledTools(t *testing.T) {
	m, room, _, c, members := cliToolFixture(t, "exit 0")
	id := MemberIdentity{RoomIdentity: room.RoomIdentity, AgentID: members[0].AgentID, MembershipID: members[0].MembershipID}
	read := func(want int) []platformHumanIdentity {
		t.Helper()
		got, err := m.platformHumanIdentities(t.Context(), id)
		if err != nil || len(got) != want {
			t.Fatalf("identities=%+v, want %d, error=%v", got, want, err)
		}
		return got
	}
	read(0) // A connection selected only by another member is not ours.
	bindCLITool(t, m, room.RoomIdentity, members[1], c, "gitlab", 0)
	read(0)
	bindCLITool(t, m, room.RoomIdentity, members[0], c, "gitlab", 0)
	before := read(1)[0]
	if before.Account.ID.Value != "101" || before.Account.Provider != "gitlab" {
		t.Fatal("missing verified native identity", before)
	}
	m.mu.Lock()
	binding := tool.Binding{AgentID: id.AgentID, MembershipID: id.MembershipID, Tool: "gitlab", PlatformID: c.ID}
	f, err := m.readToolBindingsLocked(room.RoomIdentity)
	if err == nil {
		_, _, err = m.changeToolBindingLocked(t.Context(), toolBindingChange{ServiceEpoch: m.epoch, RoomIdentity: room.RoomIdentity, Caller: humanCaller,
			Binding: binding, Enabled: false, ExpectedBindingRevision: new(f.TargetRevisions[toolBindingKey(binding)])})
	}
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if read(1)[0] != before {
		t.Fatal("disabling a tool erased or changed the human identity")
	}
	c = authorizeTestPlatform(t, m, c, 202, "new-test-platform-secret")
	if got := read(1)[0]; got.Account.ID.Value != "202" || got.Username != "user202" {
		t.Fatal("account switch kept the old human identity", got)
	}
	// Credential invalidation must remove the mapping even with saved bindings.
	m.mu.Lock()
	file, err := m.platforms.Load()
	if err == nil {
		_, _, err = m.platforms.LogoutOAuth(file.Platforms[0].CredentialID)
	}
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	read(0)
}

func TestPlatformHumanIdentitiesNotificationOnlyAndPaused(t *testing.T) {
	h := newLarkHarness(t)
	id := MemberIdentity{RoomIdentity: h.room.RoomIdentity, AgentID: h.members[0].AgentID, MembershipID: h.members[0].MembershipID}
	cfg := lark.Config{Enabled: true, PlatformID: h.c.ID, Private: lark.PrivateConfig{Enabled: true, Scope: "specified", ChatIDs: []string{"oc_chat"}}, Target: platformMemberTarget(id)}
	h.configure(cfg)
	before, err := h.m.platformHumanIdentities(t.Context(), id)
	if err != nil || len(before) != 1 || before[0].Account.ID.Value != "ou_reader" || before[0].Username != "测试用户" || before[0].Account.Tenant.Value != "account_tenant" {
		t.Fatal("notification-only account missing verified identity", before, err)
	}
	other := id
	other.AgentID, other.MembershipID = h.members[1].AgentID, h.members[1].MembershipID
	if got, err := h.m.platformHumanIdentities(t.Context(), other); err != nil || len(got) != 0 {
		t.Fatal("another member's private account leaked", got, err)
	}
	cfg.Enabled = false
	paused := h.configure(cfg)
	if got, err := h.m.platformHumanIdentities(t.Context(), id); err != nil || !slices.Equal(got, before) {
		t.Fatal("pausing notifications changed identity", got, err)
	}
	paused.Retired = true
	paused.SubscriptionVersion++
	h.m.mu.Lock()
	err = h.m.notifications.SaveLocked(paused)
	h.m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := h.m.platformHumanIdentities(t.Context(), id); err != nil || len(got) != 0 {
		t.Fatal("retired subscription still supplied an account", got, err)
	}
}
