package gmail

import (
	"encoding/json"
	"time"

	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
)

// UpgradeState is an offline, strict conversion. No collector or credential is
// available here. The input codec remains schema 1 because item content is unchanged.
func UpgradeState(raw []byte, owner platform.RoomIdentity) (json.RawMessage, error) {
	type oldConfig struct {
		Version         int                 `json:"version"`
		PlatformID      string              `json:"platform_id"`
		Target          notification.Target `json:"target"`
		Enabled         bool                `json:"enabled"`
		Label           string              `json:"label"`
		IntervalSeconds int                 `json:"interval_seconds"`
		BackfillSeconds int                 `json:"backfill_seconds"`
		BackfillStart   time.Time           `json:"backfill_start,omitzero"`
	}
	var old struct {
		State
		Config oldConfig `json:"config"`
	}
	if inputstream.StrictDecode(raw, &old) != nil || old.Schema != 1 || old.Config.Version != 1 {
		return nil, notification.ErrInvalid
	}
	s := old.State
	c := old.Config
	s.Config = Config{Version: 2, PlatformID: c.PlatformID, Target: c.Target, Enabled: c.Enabled, Label: c.Label, IntervalSeconds: c.IntervalSeconds, BackfillSeconds: c.BackfillSeconds, BackfillStart: c.BackfillStart, LabelFilter: LabelFilter{IncludeAny: []string{}, ExcludeAny: []string{}}}
	s.Schema = 2
	for _, o := range s.Observed {
		if o.Reason == "label_filtered" {
			return nil, notification.ErrInvalid
		}
	}
	if _, ok := s.Skipped["label_filtered"]; ok {
		return nil, notification.ErrInvalid
	}
	if s.Validate(owner) != nil {
		return nil, notification.ErrInvalid
	}
	return json.Marshal(s)
}
