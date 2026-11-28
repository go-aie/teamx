package room

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// Only verified account facts cross into the prompt. Credentials, connection
// revisions and notification/tool switches are not part of this mapping.
type platformHumanIdentity struct {
	Account  platform.AccountIdentity
	Username string
}

// Take a local snapshot under the configuration lock. Never call an actor or a
// remote platform here: this runs while that member is preparing its own turn.
func (m *roomManager) platformHumanIdentities(ctx context.Context, id MemberIdentity) ([]platformHumanIdentity, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	bindings, err := m.readToolBindingsLocked(id.RoomIdentity)
	if err != nil {
		return nil, err
	}
	file, err := m.platforms.Load()
	if err != nil {
		return nil, err
	}
	selected := map[string]bool{}
	shared := false
	if svc, _ := m.runtimeServiceLocked(id.RoomIdentity); svc != nil {
		if p := svc.store.sharedHandle.Load(); p != nil {
			if view := p.view.Load(); view != nil {
				_, err := view.grant(inputMember(id))
				shared = err == nil
			}
		}
	}
	if m.notifications != nil {
		for _, meta := range m.notifications.MetadataLocked(id.RoomIdentity) {
			if !meta.Retired && (meta.Target == platformMemberTarget(id) || shared && meta.Target.Mode == "shared_inbox" && meta.Target.InboxID == sharedProjectInbox) {
				selected[meta.PlatformID] = true
			}
		}
	}
	out := []platformHumanIdentity{}
	allBindings := slices.Concat(bindings.Bindings, bindings.Disabled)
	for _, c := range file.Platforms {
		associated := selected[c.ID]
		for _, binding := range allBindings {
			if binding.AgentID == id.AgentID && binding.MembershipID == id.MembershipID && binding.PlatformID == c.ID &&
				(binding.PlatformGeneration == "" || binding.PlatformGeneration == c.Generation) {
				associated = true
				break
			}
		}
		if !associated {
			continue
		}
		account, _, err := registry.ResolveAccessAccount(file, c)
		if err != nil {
			continue // Saved names or stale verification are not identity evidence.
		}
		out = append(out, platformHumanIdentity{Account: account.Identity, Username: account.Username})
	}
	return out, nil
}

func platformIdentityContext(identities []platformHumanIdentity) (string, string) {
	identities = slices.Clone(identities)
	slices.SortFunc(identities, func(a, b platformHumanIdentity) int {
		return slices.Compare(
			[]string{a.Account.Provider, a.Account.Instance, a.Account.Tenant.Namespace, a.Account.Tenant.Value, a.Account.ID.Namespace, a.Account.ID.Value, a.Username},
			[]string{b.Account.Provider, b.Account.Instance, b.Account.Tenant.Namespace, b.Account.Tenant.Value, b.Account.ID.Namespace, b.Account.ID.Value, b.Username})
	})
	var text strings.Builder
	text.WriteString("Verified platform accounts for the current human operator (this complete mapping replaces any previous mapping):\n")
	previous := platform.AccountIdentity{}
	count := 0
	for _, identity := range identities {
		a := identity.Account
		if !a.Valid() || a == previous {
			continue
		}
		previous = a
		count++
		name := map[string]string{"lark": "Feishu", "gitlab": "GitLab", "scion": "Scion"}[a.Provider]
		if name == "" {
			name = a.Provider
		}
		fmt.Fprintf(&text, "- %s / %q", name, a.Instance)
		if a.Tenant.Valid() {
			fmt.Fprintf(&text, " / tenant %s=%q", a.Tenant.Namespace, a.Tenant.Value)
		}
		if identity.Username != "" {
			fmt.Fprintf(&text, ": %q; ", identity.Username)
		} else {
			text.WriteString(": ")
		}
		fmt.Fprintf(&text, "%s=%q\n", a.ID.Namespace, a.ID.Value)
	}
	if count == 0 {
		text.WriteString("No verified platform account mappings are currently available.\n")
	}
	body := text.String()
	return body, fmt.Sprintf("%x", sha256.Sum256([]byte(body)))
}
