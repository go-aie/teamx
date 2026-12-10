package scion

import (
	"errors"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/platform/scion"
)

func TestAccountReadPermissionRetainsTaskCause(t *testing.T) {
	adapter := accountProcess()
	err := adapter.Error(5, []byte(`{"schema":"scion.cli.error/v1","reason":"PERMISSION_DENIED","exit_code":5,"error":"PRIVATE_REMOTE_TEXT"}`), nil)
	var diagnostic interface{ NotificationCode() string }
	if !errors.Is(err, scion.ErrTaskPermission) || !errors.As(err, &diagnostic) || diagnostic.NotificationCode() != "permission_denied" || strings.Contains(err.Error(), "PRIVATE_REMOTE_TEXT") {
		t.Fatal("permission classification or bounded diagnostic lost")
	}
	for _, raw := range []string{`{"schema":"wrong","reason":"PERMISSION_DENIED","exit_code":5}`, `{"schema":"scion.cli.error/v1","reason":"PERMISSION_DENIED","exit_code":4}`, `PRIVATE_REMOTE_TEXT`} {
		err := adapter.Error(5, []byte(raw), nil)
		if errors.As(err, &diagnostic) && diagnostic.NotificationCode() == "permission_denied" || errors.Is(err, scion.ErrTaskPermission) {
			t.Fatal("unverified reason became a permission classification")
		}
	}
}
