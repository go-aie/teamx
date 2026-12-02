package settings

import (
	"slices"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/platform/larkauth"

	"github.com/go-aie/teamx/internal/platform"

	"github.com/go-aie/teamx/internal/platform/notification"
)

const DefaultIntervalSeconds = 10

// PrivateConfig selects proven person-to-person conversations. Saved selections
// survive switching to all, or disabling this category.
type PrivateConfig struct {
	Enabled bool     `json:"enabled"`
	Scope   string   `json:"scope"`
	ChatIDs []string `json:"chat_ids"`
}
type GroupConfig struct {
	Scope       string   `json:"scope,omitempty"`
	Enabled     bool     `json:"enabled"`
	ChatIDs     []string `json:"chat_ids"`
	MessageMode string   `json:"message_mode"`
	AtMe        bool     `json:"at_me"`
	AtAll       bool     `json:"at_all"`
}
type Config struct {
	Enabled         bool                `json:"enabled"`
	PlatformID      string              `json:"platform_id"`
	Target          notification.Target `json:"target"`
	Private         PrivateConfig       `json:"private"`
	Groups          GroupConfig         `json:"groups"`
	IntervalSeconds int                 `json:"interval_seconds"`
	BackfillSeconds int                 `json:"backfill_seconds"`
	BackfillStart   time.Time           `json:"backfill_start,omitzero"`
}

// DefaultConfig is a draft only; reading it never creates a subscription.
func DefaultConfig(platformID string) Config {
	return Config{Enabled: true, PlatformID: platformID, Private: PrivateConfig{Enabled: true, Scope: "all"}, Groups: GroupConfig{MessageMode: "mentions", AtMe: true}, IntervalSeconds: DefaultIntervalSeconds}
}
func (c Config) DiscoverPrivate() bool { return c.Private.Enabled && c.Private.Scope == "all" }

func NormalizeChatIDs(ids []string) ([]string, error) {
	if len(ids) > 32 {
		return nil, notification.ErrRequest
	}
	out := slices.Clone(ids)
	slices.Sort(out)
	if len(slices.Compact(slices.Clone(out))) != len(out) {
		return nil, notification.ErrRequest
	}
	for _, id := range out {
		if !NativeID(id, "oc_") {
			return nil, notification.ErrRequest
		}
	}
	return out, nil
}
func NormalizeConfig(c Config) (Config, error) {
	if c.IntervalSeconds == 0 {
		c.IntervalSeconds = DefaultIntervalSeconds
	}
	if c.Private.Scope == "" {
		c.Private.Scope = "all"
	}
	if c.Groups.MessageMode == "" {
		c.Groups.MessageMode = "mentions"
	}
	start, err := notification.NormalizeBackfill(c.BackfillSeconds, c.BackfillStart)
	if err != nil {
		return c, err
	}
	c.BackfillStart = start
	if !Component(c.PlatformID) || !c.Target.Valid() || c.Target.Mode != "inbox" ||
		(c.Private.Scope != "all" && c.Private.Scope != "specified") ||
		(c.Groups.Scope != "" && c.Groups.Scope != "specified" && c.Groups.Scope != "all") ||
		(c.Groups.MessageMode != "mentions" && c.Groups.MessageMode != "all") ||
		c.Private.Enabled && c.Private.Scope == "specified" && len(c.Private.ChatIDs) == 0 ||
		c.Groups.Enabled && c.Groups.Scope != "all" && len(c.Groups.ChatIDs) == 0 ||
		c.Enabled && !c.Private.Enabled && !c.Groups.Enabled ||
		c.IntervalSeconds < 3 || c.IntervalSeconds > 3600 {
		return c, notification.ErrRequest
	}
	if c.Private.ChatIDs, err = NormalizeChatIDs(c.Private.ChatIDs); err != nil {
		return c, err
	}
	if c.Groups.ChatIDs, err = NormalizeChatIDs(c.Groups.ChatIDs); err != nil {
		return c, err
	}
	for _, id := range c.Private.ChatIDs {
		if slices.Contains(c.Groups.ChatIDs, id) {
			return c, notification.ErrRequest
		}
	}
	return c, nil
}

func (c Config) Includes(mode, id string) bool {
	switch mode {
	case "p2p":
		return c.Private.Enabled && (c.Private.Scope == "all" || slices.Contains(c.Private.ChatIDs, id))
	case "group", "topic":
		return c.Groups.Enabled && (c.Groups.Scope == "all" || slices.Contains(c.Groups.ChatIDs, id))
	}
	return false
}
func Component(s string) bool {
	return len(s) > 0 && len(s) <= 128 && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-") == ""
}
func NativeID(s, prefix string) bool {
	return strings.HasPrefix(s, prefix) && len(s) > len(prefix) && len(s) <= 256 && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789_-") == ""
}

type Binding struct {
	PlatformID        string                   `json:"platform_id"`
	Generation        string                   `json:"generation"`
	Account           platform.AccountIdentity `json:"account"`
	CredentialVersion uint64                   `json:"credential_version"`
	Fingerprint       string                   `json:"fingerprint"`
}

func (b Binding) Valid() bool {
	return Component(b.PlatformID) && Component(b.Generation) && b.Account.Valid() && b.Account.Provider == "lark" && (b.Account.Instance == larkauth.Origin("feishu") || b.Account.Instance == larkauth.Origin("lark")) && b.Account.Tenant.Namespace == "lark:tenant_key" && b.Account.Tenant.Value != "" && strings.HasPrefix(b.Account.ID.Namespace, "lark:open_id:cli_") && NativeID(b.Account.ID.Value, "ou_") && b.CredentialVersion > 0 && len(b.Fingerprint) == 64 && strings.Trim(b.Fingerprint, "0123456789abcdef") == ""
}
