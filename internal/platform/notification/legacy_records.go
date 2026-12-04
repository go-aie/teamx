// Historical repository notification fields. These values have no native
// validation or execution methods; selected source codecs own those rules.
package notification

import (
	"github.com/go-aie/teamx/internal/platform"
	"time"
)

type RepositoryConfig struct {
	Enabled         bool      `json:"enabled"`
	PlatformID      string    `json:"platform_id"`
	Target          Target    `json:"target"`
	Repository      string    `json:"repository"`
	ObjectTypes     []string  `json:"object_types"`
	IntervalSeconds int       `json:"interval_seconds"`
	BackfillSeconds int       `json:"backfill_seconds"`
	BackfillStart   time.Time `json:"backfill_start,omitzero"`
}
type RepositoryPatch struct {
	Repository      *string    `json:"repository,omitempty"`
	ObjectTypes     *[]string  `json:"object_types,omitempty"`
	IntervalSeconds *int       `json:"interval_seconds,omitempty"`
	BackfillSeconds *int       `json:"backfill_seconds,omitempty"`
	BackfillStart   *time.Time `json:"backfill_start,omitempty"`
}
type RepositoryDiscoveryProgress struct {
	ExpiredSkipped int       `json:"expired_skipped"`
	Limit          int       `json:"limit"`
	Next           time.Time `json:"next,omitzero"`
	LastFull       time.Time `json:"last_full,omitzero"`
	Truncated      bool      `json:"truncated"`
	ErrorCode      string    `json:"error_code,omitempty"`
	Verify         bool      `json:"verify"`
}
type AccountBinding struct {
	PlatformID        string                   `json:"platform_id"`
	Generation        string                   `json:"generation"`
	Account           platform.AccountIdentity `json:"account"`
	CredentialVersion uint64                   `json:"credential_version"`
	Fingerprint       string                   `json:"fingerprint"`
}
