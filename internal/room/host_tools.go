package room

import (
	"fmt"
	"strings"
)

// Selected once by deployment assembly. Shared hosts constrain filesystem
// operations and resource use; platform availability belongs to the catalog.
type hostToolPolicy struct{ restricted bool }

func deploymentHostTools(mode string) (hostToolPolicy, error) {
	switch mode {
	case "", "personal":
		return hostToolPolicy{}, nil
	case "multi-user":
		return hostToolPolicy{restricted: true}, nil
	default:
		return hostToolPolicy{}, fmt.Errorf("unsupported deployment mode")
	}
}

func (p hostToolPolicy) checkRepository(w *workspaceConfig) error {
	if p.restricted && w != nil && (w.Repository != nil || w.Binding != nil) {
		return hostToolUnavailable("managed_repository")
	}
	return nil
}

func hostToolUnavailable(capability string) error {
	return invalidField("capability", capability+" is not available in this deployment")
}

// Defense for old clients and routes that predate catalog contributions. Local
// input, matters, calendar, files and model operations keep their own owners.
func (p hostToolPolicy) checkHTTP(path string) error {
	if !p.restricted {
		return nil
	}
	if path == "/v1/members/computer" || path == "/v1/computer" || strings.HasPrefix(path, "/v1/computer/") {
		return hostToolUnavailable("computer")
	}
	return nil
}

const sharedToolsContract = "shared-api"

func (p hostToolPolicy) resourceLimits(l executionResourceLimits) executionResourceLimits {
	if p.restricted {
		for _, entry := range []struct {
			value    *int
			fallback int
		}{
			{&l.Spaces, 64}, {&l.ActiveSpaces, 16}, {&l.SpacesPerUser, 16}, {&l.ActiveSpacesPerUser, 8},
			{&l.Sessions, 32}, {&l.SessionsPerUser, 8}, {&l.SessionsPerSpace, 4},
		} {
			if *entry.value == 0 {
				*entry.value = entry.fallback
			}
		}
	}
	return l
}
