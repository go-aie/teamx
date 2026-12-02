package settings

import "time"

type DiscoveryProgress struct {
	ExpiredSkipped int       `json:"expired_skipped"`
	Limit          int       `json:"limit"`
	Next           time.Time `json:"next,omitzero"`
	LastFull       time.Time `json:"last_full,omitzero"`
	Truncated      bool      `json:"truncated"`
	ErrorCode      string    `json:"error_code,omitempty"`
	Verify         bool      `json:"verify"`
}
