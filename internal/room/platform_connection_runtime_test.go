package room

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	builtinlark "github.com/go-aie/teamx/internal/app/builtinplatforms/lark"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/lark"
)

func setLarkClientsForTest(m *roomManager, clients *lark.ClientFactory) {
	// nil deliberately retains the native process-wide pacing for real tests.
	if clients == nil {
		clients = &lark.ClientFactory{}
	}
	r := builtinlark.NewConnectionRuntime(clients)
	a := m.connectionProviders["lark"]
	a.Runtime, a.VerifyProfile = builtinlark.BindAccounts(r), r.VerifyIdentity
	a.Profile = m.platformCatalog.ProfileAuthorization("lark").Bind(a.Runtime)
	if c, ok := m.platformCatalog.AccountCapabilities("lark"); ok {
		a.Capability = c.Bind(a.Runtime)
	}
	if d, ok := m.platformCatalog.Directory("lark"); ok {
		a.Directory = d.Bind(a.Runtime)
	}
	m.connectionProviders["lark"] = a
}

type observedLarkAccountRuntime struct {
	*builtinlark.ConnectionRuntime
	identity func(context.Context, string, platform.CLIProfile) platform.Validation
	verify   func(context.Context, platform.CLIProfile) (platform.Validation, error)
	check    func(context.Context, platform.CLIProfile, platform.AccountIdentity) (lark.PermissionCheck, error)
	discover func(context.Context, string, string) (lark.Discovery, error)
}

func (r *observedLarkAccountRuntime) VerifyIdentity(ctx context.Context, origin string, p platform.CLIProfile) platform.Validation {
	return r.identity(ctx, origin, p)
}
func (r *observedLarkAccountRuntime) Verify(ctx context.Context, p platform.CLIProfile) (platform.Validation, error) {
	return r.verify(ctx, p)
}
func (r *observedLarkAccountRuntime) CheckPermissions(ctx context.Context, p platform.CLIProfile, a platform.AccountIdentity) (lark.PermissionCheck, error) {
	return r.check(ctx, p, a)
}
func (r *observedLarkAccountRuntime) Discover(ctx context.Context, executable, brand string) (lark.Discovery, error) {
	return r.discover(ctx, executable, brand)
}

func selectedAccountManager(t *testing.T, bind func() platforms.ConnectionRuntime) *roomManager {
	t.Helper()
	catalog, err := platforms.NewCatalog(func() platforms.Definition {
		d := builtinlark.Definition()
		d.Connection.Bind = bind
		return d
	})
	if err != nil {
		t.Fatal(err)
	}
	m, err := openRoomManagerWithCatalog(t.TempDir(), 7, nil, catalog)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.close() })
	return m
}

func selectedAccountProfile() platform.CLIProfile {
	return platform.CLIProfile{Version: 1, Executable: "/not-installed/lark-cli", Profile: "selected", Brand: "feishu", CLIVersion: lark.CLIVersion}
}

func selectedAccountValidation() platform.Validation {
	return platform.Validation{Status: "valid", CheckedAt: time.Now().UTC(), Username: "selected-user", Account: platform.AccountIdentity{
		IdentityScope: platform.IdentityScope{Provider: "lark", Instance: lark.Origin("feishu"), Tenant: platform.ExternalID{Namespace: "lark:tenant_key", Value: "selected-tenant"}},
		ID:            platform.ExternalID{Namespace: "lark:open_id:cli_selected", Value: "ou_selected"},
	}}
}

func TestSelectedConnectionRuntimeConsumesAccountFamily(t *testing.T) {
	var m *roomManager
	p, v := selectedAccountProfile(), selectedAccountValidation()
	identities, verifications, checks, discoveries, binds := 0, 0, 0, 0, 0
	assertCall := func() {
		t.Helper()
		if !m.mu.TryLock() {
			t.Fatal("native account operation holds manager lock")
		}
		defer m.mu.Unlock()
		if m.platformCalls.Len() != 1 {
			t.Fatal("account work is outside core Calls")
		}
	}
	r := &observedLarkAccountRuntime{ConnectionRuntime: builtinlark.NewConnectionRuntime(lark.NewClientFactory(0, 0, 0))}
	r.identity = func(_ context.Context, origin string, profile platform.CLIProfile) platform.Validation {
		assertCall()
		identities++
		if origin != v.Account.Instance || profile != p {
			t.Fatal("wrong verification scope")
		}
		return v
	}
	r.verify = func(_ context.Context, profile platform.CLIProfile) (platform.Validation, error) {
		assertCall()
		verifications++
		if profile != p {
			t.Fatal("wrong profile")
		}
		return v, nil
	}
	r.check = func(_ context.Context, profile platform.CLIProfile, account platform.AccountIdentity) (lark.PermissionCheck, error) {
		assertCall()
		checks++
		if profile != p || account != v.Account {
			t.Fatal("permission check switched account")
		}
		return lark.PermissionCheck{Account: account, CheckedAt: time.Now().UTC()}, nil
	}
	r.discover = func(_ context.Context, executable, brand string) (lark.Discovery, error) {
		assertCall()
		discoveries++
		if executable != p.Executable || brand != p.Brand {
			t.Fatal("wrong discovery scope")
		}
		return lark.Discovery{SetupProfile: "selected-result"}, nil
	}
	m = selectedAccountManager(t, func() platforms.ConnectionRuntime { binds++; return builtinlark.BindAccounts(r) })
	if binds != 1 || m.connectionProviders["lark"].Runtime.Native != r {
		t.Fatal("selected native runtime was not shared")
	}
	if err := m.startPlatformConnections(t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if binds != 1 || m.connectionProviders["lark"].Runtime.Native != r {
		t.Fatal("startup replaced the bound runtime")
	}
	c := platformTestSave(t, m, managedPlatformRequest{ServiceEpoch: m.epoch, Caller: humanCaller, ID: strings.Repeat("a", 32), Name: "selected", Provider: "lark", URL: v.Account.Instance, CLIProfile: &p})
	checked, err := m.verifyPlatform(t.Context(), managedPlatformRequest{ID: c.ID, Version: c.Version})
	if err != nil || checked.Validation.Account != v.Account {
		t.Fatal("selected verifier not consumed", err, checked.Validation)
	}
	w := managerHTTP(m, "/v1/platforms/lark/permissions", profileAuthRequest{ServiceEpoch: m.epoch, Caller: humanCaller, Profile: &p})
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	w = managerHTTP(m, "/v1/platforms/lark/discover", profileAuthRequest{ServiceEpoch: m.epoch, Caller: humanCaller, Executable: p.Executable, Brand: p.Brand})
	var discovery lark.Discovery
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &discovery) != nil || discovery.SetupProfile != "selected-result" {
		t.Fatal("selected discovery not consumed", w.Code, w.Body.String())
	}
	if identities != 1 || verifications != 1 || checks != 1 || discoveries != 1 || m.platformCalls.Len() != 0 {
		t.Fatal("wrong runtime calls or unsettled work")
	}
	if m.capabilityChecks[c.ID].Account != v.Account {
		t.Fatal("permission observation bypassed original owner")
	}
}

func TestSelectedAccountVerificationCancellationSettlesBeforePublishing(t *testing.T) {
	started, released := make(chan struct{}), make(chan struct{})
	r := &observedLarkAccountRuntime{ConnectionRuntime: builtinlark.NewConnectionRuntime(lark.NewClientFactory(0, 0, 0))}
	r.identity = func(ctx context.Context, _ string, _ platform.CLIProfile) platform.Validation {
		close(started)
		<-ctx.Done()
		<-released                         // cancellation is not a completion receipt
		return selectedAccountValidation() // a late native success is discarded
	}
	m := selectedAccountManager(t, func() platforms.ConnectionRuntime { return builtinlark.BindAccounts(r) })
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(released) }) }
	t.Cleanup(release)
	p := selectedAccountProfile()
	c := platformTestSave(t, m, managedPlatformRequest{ServiceEpoch: m.epoch, Caller: humanCaller, ID: strings.Repeat("a", 32), Name: "selected", Provider: "lark", URL: lark.Origin(p.Brand), CLIProfile: &p})
	before, _ := m.platforms.Load()
	done := make(chan error, 1)
	go func() {
		_, err := m.verifyPlatform(context.Background(), managedPlatformRequest{ID: c.ID, Version: c.Version})
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("verification did not start")
	}
	wait, cancel := context.WithTimeout(t.Context(), 20*time.Millisecond)
	err := m.waitPlatformCalls(wait, nil)
	cancel()
	if err == nil || m.platformCalls.Len() != 1 {
		t.Fatal("cancellation prematurely settled native work")
	}
	release()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatal("late verification result was committed", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("verification did not settle")
	}
	after, _ := m.platforms.Load()
	if !reflect.DeepEqual(before, after) || m.platformCalls.Len() != 0 {
		t.Fatal("cancelled query changed connection evidence or leaked a Call")
	}
}

func TestSelectedAccountVerificationRechecksConnectionVersion(t *testing.T) {
	started, released := make(chan struct{}), make(chan struct{})
	r := &observedLarkAccountRuntime{ConnectionRuntime: builtinlark.NewConnectionRuntime(lark.NewClientFactory(0, 0, 0))}
	r.identity = func(context.Context, string, platform.CLIProfile) platform.Validation {
		close(started)
		<-released
		return selectedAccountValidation()
	}
	m := selectedAccountManager(t, func() platforms.ConnectionRuntime { return builtinlark.BindAccounts(r) })
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(released) }) }
	t.Cleanup(release)
	p := selectedAccountProfile()
	c := platformTestSave(t, m, managedPlatformRequest{ServiceEpoch: m.epoch, Caller: humanCaller, ID: strings.Repeat("a", 32), Name: "selected", Provider: "lark", URL: lark.Origin(p.Brand), CLIProfile: &p})
	done := make(chan error, 1)
	go func() {
		_, err := m.verifyPlatform(context.Background(), managedPlatformRequest{ID: c.ID, Version: c.Version})
		done <- err
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("verification did not start")
	}
	platformTestSave(t, m, managedPlatformRequest{ServiceEpoch: m.epoch, Caller: humanCaller, ID: c.ID, Version: c.Version, Name: "renamed", Provider: c.Provider, URL: c.URL})
	before, _ := m.platforms.Load()
	release()
	select {
	case err := <-done:
		if !errors.Is(err, ErrConflict) {
			t.Fatal("stale account observation was committed", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("verification did not settle")
	}
	after, _ := m.platforms.Load()
	if !reflect.DeepEqual(before, after) {
		t.Fatal("stale verification changed connection evidence")
	}
}

func TestUnselectedConnectionRuntimeDoesNotAcquireLarkResources(t *testing.T) {
	for _, unbound := range []bool{false, true} {
		t.Run(map[bool]string{false: "unselected", true: "no_runtime"}[unbound], func(t *testing.T) {
			var factories []platforms.Factory
			if unbound {
				factories = append(factories, func() platforms.Definition { d := builtinlark.Definition(); d.Connection.Bind = nil; return d })
			}
			catalog, err := platforms.NewCatalog(factories...)
			if err != nil {
				t.Fatal(err)
			}
			m, err := openRoomManagerWithCatalog(t.TempDir(), 7, nil, catalog)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { m.close() })
			m.config.hostTools.restricted = true
			m.config.environment = []string{"TEAMX_LARK_BIN=invalid-relative-path"}
			home := t.TempDir()
			if err := m.startPlatformConnections(home); err != nil {
				t.Fatal("unselected runtime inspected Lark executable", err)
			}
			if _, err := os.Stat(filepath.Join(home, "platform-cli", "lark")); !errors.Is(err, os.ErrNotExist) || m.larkManagedProgram() {
				t.Fatal("unselected Lark acquired resources", err)
			}
			for _, action := range []string{"discover", "permissions"} {
				p := selectedAccountProfile()
				w := managerHTTP(m, "/v1/platforms/lark/"+action, profileAuthRequest{ServiceEpoch: m.epoch, Caller: humanCaller, Profile: &p})
				want := 404
				if unbound {
					want = 400
				}
				if w.Code != want || m.platformCalls.Len() != 0 {
					t.Fatal("missing runtime fell back to native client", action, w.Code)
				}
			}
		})
	}
}

func larkReaderForTest(m *roomManager, p platform.CLIProfile) (lark.MessageReader, error) {
	r, ok := m.connectionProviders["lark"].Runtime.Native.(interface {
		MessageReader(platform.CLIProfile) (lark.MessageReader, error)
	})
	if !ok {
		return nil, ErrRequest
	}
	return r.MessageReader(p)
}

func larkExecutableForTest(m *roomManager, p platform.CLIProfile) string {
	return m.connectionProviders["lark"].Runtime.Native.(interface {
		Executable(platform.CLIProfile) string
	}).Executable(p)
}
