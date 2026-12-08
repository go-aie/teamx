package gmail

import (
	"encoding/json"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	native "github.com/go-aie/teamx/internal/platform/gmail"
	"github.com/go-aie/teamx/internal/platform/notification"
)

func notificationUpgrade() *platforms.NotificationUpgrade {
	return &platforms.NotificationUpgrade{
		SourceOnly: true,
		Supports:   func(from, to int) bool { return to == 2 && (from == 1 || from == 2) },
		Journal:    func(int) string { return "gmail.notifications-upgrade.json" },
		Convert: func(raw json.RawMessage, from, to int, owner platform.RoomIdentity) (json.RawMessage, notification.State, error) {
			if to != 2 || (from != 1 && from != 2) {
				return nil, nil, notification.ErrInvalid
			}
			var err error
			if from == 1 {
				raw, err = native.UpgradeState(raw, owner)
			}
			if err != nil {
				return nil, nil, err
			}
			state, err := (&native.Source{}).Decode(raw, owner)
			return raw, state, err
		},
	}
}
