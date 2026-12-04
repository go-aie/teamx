package scion

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/identity"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/tool"
)

type lateLogin struct{ started, release chan struct{} }

func (d *lateLogin) Login(context.Context, platforms.ConnectionEnvironment, string, string, platform.Secret, tool.Definition) (platform.CLIProfile, platform.Validation, error) {
	close(d.started)
	<-d.release
	return platform.CLIProfile{Profile: "late"}, platform.Validation{Username: "late"}, nil
}
func (d *lateLogin) Logout(platforms.ConnectionEnvironment, string, platform.CLIProfile) error {
	return nil
}

func TestAuthenticationCancelWaitsForNativeCompletionAndSuppressesLateSuccess(t *testing.T) {
	driver := &lateLogin{make(chan struct{}), make(chan struct{})}
	app := newAuthentication().(*authentication)
	var done <-chan struct{}
	changed := 0
	h := platforms.AuthenticationHost{Native: driver, Caller: identity.Caller{Kind: "human", ID: "operator"}, Program: func(*platform.CLIProfile) (tool.Definition, error) {
		return tool.Definition{Executable: "/fixture/scn"}, nil
	}, Register: func(_ string, _ context.CancelFunc, d <-chan struct{}) error { done = d; return nil }, Changed: func(time.Time) {
		// A host callback may take its own gate; native session locks cannot span it.
		if !app.mu.TryLock() {
			t.Error("native mutex held across host callback")
		}
		app.mu.Unlock()
		changed++
	}}
	id := strings.Repeat("a", 32)
	raw := json.RawMessage(`{"session_id":"` + id + `","url":"https://scion.invalid","pat":"fixture-secret"}`)
	if _, err := app.Authenticate(t.Context(), h, "login", raw); err != nil {
		t.Fatal(err)
	}
	<-driver.started
	if _, err := app.Authenticate(t.Context(), h, "login", raw); err == nil {
		t.Fatal("duplicate login admitted")
	}
	cancelCtx, cancel := context.WithCancel(t.Context())
	cancel()
	status := json.RawMessage(`{"session_id":"` + id + `"}`)
	if _, err := app.Authenticate(cancelCtx, h, "cancel", status); !errors.Is(err, notification.ErrBusy) {
		t.Fatal(err)
	}
	select {
	case <-done:
		t.Fatal("cancel was mistaken for physical completion")
	default:
	}
	close(driver.release)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("native worker did not settle")
	}
	result, err := app.Authenticate(t.Context(), h, "status", status)
	if err != nil {
		t.Fatal(err)
	}
	view := result.(AuthenticationView)
	if view.Status != "cancelled" || view.Profile != nil || view.Username != "" || changed < 2 {
		t.Fatal("late success published", view.Status, changed)
	}
}
