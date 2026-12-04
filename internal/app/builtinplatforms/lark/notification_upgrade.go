package lark

import (
	"encoding/json"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/lark"
	"github.com/go-aie/teamx/internal/platform/notification"
)

func notificationUpgrade() *platforms.NotificationUpgrade {
	return &platforms.NotificationUpgrade{
		Legacy: &platforms.LegacyNotificationUpgrade{Journal: "lark-notifications-upgrade.json", Command: "upgrade-lark", Label: "Lark", From: 1, To: 2},
		Supports: func(from, to int) bool {
			return (to == 2 || to == 3 || to == lark.SearchSchema) && (from == to || from == 1 || from == 2 || from == 3 && to == lark.SearchSchema)
		},
		Journal: func(schema int) string {
			if schema == lark.SearchSchema {
				return "lark-search-upgrade.json"
			}
			return "member-notifications-upgrade.json"
		},
		Convert: func(raw json.RawMessage, from, to int, owner platform.RoomIdentity) (json.RawMessage, notification.State, error) {
			var err error
			if from == 1 {
				raw, err = lark.UpgradeState(raw, owner)
				if err != nil {
					return nil, nil, err
				}
			}
			decode := (&lark.Source{}).Decode
			if to == lark.SearchSchema {
				decode = (&lark.SearchSource{}).Decode
				if from != to {
					raw, err = lark.UpgradeSearchState(raw, 3, owner)
					if err != nil {
						return nil, nil, err
					}
				}
			}
			state, err := decode(raw, owner)
			return raw, state, err
		},
	}
}
