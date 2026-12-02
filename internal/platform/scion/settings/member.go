package settings

import (
	"slices"
	"time"

	"github.com/go-aie/teamx/internal/platform/notification"
)

type MemberPatch struct {
	Repository      *string    `json:"repository,omitempty"`
	ObjectTypes     *[]string  `json:"object_types,omitempty"`
	IntervalSeconds *int       `json:"interval_seconds,omitempty"`
	BackfillSeconds *int       `json:"backfill_seconds,omitempty"`
	BackfillStart   *time.Time `json:"backfill_start,omitempty"`
}

func ValidMemberPatch(p MemberPatch) bool {
	if p.BackfillSeconds != nil && p.BackfillStart != nil || p == (MemberPatch{}) || p.Repository != nil && *p.Repository == "" || p.ObjectTypes != nil && !slices.Equal(*p.ObjectTypes, []string{"issue"}) || p.IntervalSeconds != nil && (*p.IntervalSeconds < MinIntervalSeconds || *p.IntervalSeconds > MaxIntervalSeconds) {
		return false
	}
	seconds, start := 0, time.Time{}
	if p.BackfillSeconds != nil {
		seconds = *p.BackfillSeconds
	}
	if p.BackfillStart != nil {
		start = *p.BackfillStart
		if start.IsZero() {
			return false
		}
	}
	_, err := notification.NormalizeBackfill(seconds, start)
	return err == nil
}
