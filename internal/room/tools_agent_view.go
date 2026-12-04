package room

import (
	"maps"
	"slices"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/permission"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// Discovery describes the caller's bound entries, not definitions or management
// snapshots. Keep decision evidence here so using an entry needs no detail read.
type agentToolEntry struct {
	Name                 string                       `json:"name,omitempty"`
	Description          string                       `json:"description,omitempty"`
	Provider             string                       `json:"provider,omitempty"`
	ToolType             string                       `json:"tool_type"`
	PlatformID           string                       `json:"platform_id,omitempty"`
	PlatformName         string                       `json:"platform_name,omitempty"`
	Instance             string                       `json:"instance,omitempty"`
	Username             string                       `json:"username,omitempty"`
	Status               string                       `json:"status,omitempty"`
	Capabilities         []string                     `json:"capabilities"`
	ConfiguredActions    *[]tool.ActionGrant          `json:"configured_actions,omitempty"`
	UnavailableReason    string                       `json:"unavailable_reason,omitempty"`
	ActionDisabledReason string                       `json:"action_disabled_reason,omitempty"`
	Skill                string                       `json:"skill,omitempty"`
	SkillTopics          []string                     `json:"skill_topics,omitempty"`
	Workflow             string                       `json:"workflow,omitempty"`
	Account              *platform.AccountIdentity    `json:"account,omitempty"`
	Availability         *agentCapabilityAvailability `json:"availability,omitempty"`
}

type agentCapabilityAvailability struct {
	CheckedAt    time.Time               `json:"checked_at"`
	AccountFixed bool                    `json:"account_fixed"`
	ToolEnabled  bool                    `json:"tool_enabled"`
	ImageActions []string                `json:"image_actions"`
	Capabilities []permission.Capability `json:"capabilities"`
}

func projectToolSelections(catalog *platforms.Catalog, restricted bool, selections []toolSelection) []agentToolEntry {
	result := make([]agentToolEntry, 0, len(selections))
	for _, s := range selections {
		v := agentToolEntry{
			Name: s.Name, Description: s.Description, Provider: s.Provider, ToolType: s.ToolType,
			PlatformID: s.PlatformID, PlatformName: s.PlatformName, Instance: s.Instance, Username: s.Username,
			Status: s.Status, Capabilities: s.Capabilities, UnavailableReason: s.UnavailableReason,
			ActionDisabledReason: s.ActionDisabledReason,
		}
		if v.Capabilities == nil {
			v.Capabilities = []string{}
		}
		if a := s.ActionAuthorization; a != nil {
			// Preserve target/object restrictions and explicit empty intent, without
			// presenting a saved grant revision as current business authority.
			grants := append([]tool.ActionGrant{}, a.Grants...)
			v.ConfiguredActions = &grants
		}
		if a := s.Availability; a != nil {
			account := a.Account
			v.Account = &account
			v.Availability = &agentCapabilityAvailability{a.CheckedAt, a.AccountFixed, a.ToolEnabled, a.ImageActions, a.Capabilities}
		}
		// A replaced/missing connection has no invocable exact entry. Keep its
		// platform ID and repair reason; never advertise the provider alias.
		if s.PlatformID != "" && s.Name == s.ToolType {
			v.Name = ""
			result = append(result, v)
			continue
		}
		if text, ok := catalog.ToolText(s.ToolType, restricted); ok {
			v.SkillTopics = slices.Sorted(maps.Keys(text.Topics))
			if text.Skill != "" {
				v.Skill = `"$TEAMX_CLI" tools skill ` + s.Name
			} else if len(v.SkillTopics) > 0 {
				v.Skill = `"$TEAMX_CLI" tools skill ` + s.Name + " --topic " + v.SkillTopics[0]
			}
			v.Workflow = tool.RenderEntry(text.Workflow, s.Name)
		}
		result = append(result, v)
	}
	return result
}
