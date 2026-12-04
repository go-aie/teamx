package room

import (
	"errors"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
)

func notificationRoomError(err error) error {
	for _, pair := range [][2]error{{platform.ErrCredential, ErrRequest}, {notification.ErrRequest, ErrRequest}, {notification.ErrInvalid, ErrInvalid}, {notification.ErrIdentity, ErrIdentity}, {notification.ErrConflict, ErrConflict}, {notification.ErrBusy, ErrBusy}, {notification.ErrClosing, ErrClosing}, {notification.ErrCapacity, ErrCapacity}} {
		if errors.Is(err, pair[0]) {
			return pair[1]
		}
	}
	return err
}
func roomNotificationError(err error) error {
	for _, pair := range [][2]error{{inputstream.ErrCapacity, notification.ErrCapacity}, {inputstream.ErrIdentity, notification.ErrIdentity}, {inputstream.ErrConflict, notification.ErrConflict}, {inputstream.ErrBlocked, notification.ErrBusy}, {inputstream.ErrBusy, notification.ErrBusy}, {inputstream.ErrInvalid, notification.ErrInvalid}, {ErrRequest, notification.ErrRequest}, {ErrInvalid, notification.ErrInvalid}, {ErrIdentity, notification.ErrIdentity}, {ErrConflict, notification.ErrConflict}, {ErrBusy, notification.ErrBusy}, {ErrClosing, notification.ErrClosing}, {ErrCapacity, notification.ErrCapacity}} {
		if errors.Is(err, pair[0]) {
			return pair[1]
		}
	}
	return err
}
