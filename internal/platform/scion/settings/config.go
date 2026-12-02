package settings

import (
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/tool"
)

const (
	DefaultIntervalSeconds = 10
	MinIntervalSeconds     = 3
	MaxIntervalSeconds     = 3600
)

type Config struct {
	Enabled         bool                `json:"enabled"`
	PlatformID      string              `json:"platform_id"`
	Target          notification.Target `json:"target"`
	Repository      string              `json:"repository"`
	ObjectTypes     []string            `json:"object_types"`
	IntervalSeconds int                 `json:"interval_seconds"`
	BackfillSeconds int                 `json:"backfill_seconds"`
	BackfillStart   time.Time           `json:"backfill_start,omitzero"`
}

func DefaultConfig(id string) Config {
	return Config{Enabled: true, PlatformID: id, ObjectTypes: []string{"issue"}, IntervalSeconds: DefaultIntervalSeconds}
}
func NormalizeConfig(c Config) (Config, error) {
	if c.IntervalSeconds == 0 {
		c.IntervalSeconds = DefaultIntervalSeconds
	}
	var e error
	c.BackfillStart, e = notification.NormalizeBackfill(c.BackfillSeconds, c.BackfillStart)
	// Review and edits of the initial range are deliberately outside the first delivery.
	if e != nil || !tool.OpaqueID(c.PlatformID) || !c.Target.Valid() || c.Target.Mode != "inbox" || !ValidRepository(c.Repository) || !slices.Equal(c.ObjectTypes, []string{"issue"}) || c.IntervalSeconds < MinIntervalSeconds || c.IntervalSeconds > MaxIntervalSeconds {
		return c, notification.ErrRequest
	}
	return c, nil
}

type Binding struct {
	PlatformID        string                   `json:"platform_id"`
	Generation        string                   `json:"generation"`
	Account           platform.AccountIdentity `json:"account"`
	CredentialVersion uint64                   `json:"credential_version"`
	Fingerprint       string                   `json:"fingerprint"`
}

func (b Binding) Valid() bool {
	return tool.OpaqueID(b.PlatformID) && tool.OpaqueID(b.Generation) && b.Account.Valid() && b.Account.Provider == "scion" && ValidInstance(b.Account.Instance) && b.Account.Tenant == (platform.ExternalID{}) && b.Account.ID.Namespace == "scion:subject" && b.CredentialVersion > 0 && len(b.Fingerprint) == 64 && strings.Trim(b.Fingerprint, "0123456789abcdef") == ""
}

type RepositoryEvidence struct {
	Name    string `json:"name"`
	Created int64  `json:"created_at_ms"`
}

func (r RepositoryEvidence) Valid() bool { return ValidRepository(r.Name) && r.Created > 0 }
func ValidInstance(s string) bool {
	u, e := url.Parse(s)
	return e == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == "" && u.RawPath == "" && !strings.ContainsAny(s, "\x00\r\n")
}
func ValidRepository(s string) bool {
	parts := strings.Split(s, "/")
	if len(parts) < 2 {
		return false
	}
	for _, p := range parts {
		if !ValidRepositoryPart(p) {
			return false
		}
	}
	return true
}

func ValidRepositoryPart(p string) bool {
	return p != "" && p != "." && p != ".." && len(p) <= 128 && strings.Trim(p, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_.") == ""
}

func NormalizeRepository(origin, value string) (string, error) {
	value = strings.TrimSpace(value)
	if strings.Contains(value, "://") {
		u, e := url.Parse(value)
		if e != nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" || u.Scheme+"://"+u.Host != origin {
			return "", notification.ErrRequest
		}
		value = strings.Trim(u.Path, "/")
	}
	if !ValidRepository(value) {
		return "", notification.ErrRequest
	}
	return value, nil
}
