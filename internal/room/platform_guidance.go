package room

import (
	"crypto/sha256"
	"fmt"
	"strings"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/registry"
)

// Derived under the existing manager gate; no readiness/permission cache and no
// remote or credential reads. Compiled-but-disabled setup must not suggest login.
func (m *roomManager) disabledPlatformGuidanceLocked() map[string]string {
	disabled := map[string]string{}
	for provider, connection := range m.connectionProviders {
		if connection.OAuthSetup != nil && !m.sourceEnabled(provider) {
			disabled[provider] = connection.OAuthSetup.UnavailableGuidance
		}
	}
	return disabled
}

// Scope comes from the admitted member's Room, including after a source DM
// disappears. A roster revision only describes whether the roster is editable.
func (e roomIndexEntry) platformSetupGuidance() string {
	if e.assistantGroup() {
		return "In this Room, plain platform setup means tools only for the named member. Leave notifications unchanged. Use notification commands or source pickers only for an explicit request. Verify the requested sources and this member's Inbox before starting or stopping reception.\n\n"
	}
	return "For this member, plain platform setup includes both notifications and tools where supported, including previously disabled switches. Preserve saved ranges, reception start and grants. Explicit limits take precedence.\n\n"
}

func (m *roomManager) platformGuidanceLocked() []platforms.GuidanceView {
	return m.platformCatalog.GuidanceViews(m.disabledPlatformGuidanceLocked())
}

func (m *roomManager) platformGuidanceSnapshot() []platforms.GuidanceView {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.platformGuidanceLocked()
}

func platformCapabilityContext(views []platforms.GuidanceView) (string, string) {
	text := "Current integration capabilities (complete replacement; deployment support only):\n" + platformCapabilitySummary(views)
	return text, fmt.Sprintf("%x", sha256.Sum256([]byte(text)))
}

// Project only Agent decision facts. UI tasks, button labels and request wording
// neither enter model context nor invalidate a successfully supplied summary.
func platformCapabilitySummary(views []platforms.GuidanceView) string {
	if len(views) == 0 {
		return "None selected; general chat, files, Calendar and execution controls remain available.\n"
	}
	var out strings.Builder
	for _, v := range views {
		name := v.Label
		if name == "" || name == v.Provider {
			name = v.Provider
		} else {
			name += " (" + v.Provider + ")"
		}
		status := "no onboarding path"
		switch {
		case !v.Allowed:
			status = "unavailable"
			if v.Reason != "" {
				status += ": " + v.Reason
			}
		case v.AccountSetup == platforms.AccountSetupConnect:
			status = "new account: platforms connect start"
		case v.Onboarding != nil:
			status = "onboarding available"
		}
		fmt.Fprintf(&out, "- %s: %s [%s]\n", name, v.Summary, status)
	}
	return out.String()
}

func (s *service) currentPlatformGuidance() []platforms.GuidanceView {
	if s.platformGuidance == nil {
		return []platforms.GuidanceView{}
	}
	return s.platformGuidance()
}

// Single-Room assembly uses the same original deployment policy as the manager.
// Keep its provider-specific projection out of the generic service constructor.
func platformGuidanceReader(config serviceConfig) func() []platforms.GuidanceView {
	catalog := config.platformCatalog
	return func() []platforms.GuidanceView {
		disabled := map[string]string{}
		for _, d := range catalog.Definitions() {
			if d.Connection != nil && d.Connection.OAuthSetup != nil {
				if _, unavailable := config.applicationSource(d.Type.Provider).(registry.UnavailableOAuthApplications); unavailable {
					disabled[d.Type.Provider] = d.Connection.OAuthSetup.UnavailableGuidance
				}
			}
		}
		return catalog.GuidanceViews(disabled)
	}
}
