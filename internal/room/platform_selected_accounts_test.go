package room

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	builtingitlab "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	builtinscion "github.com/go-aie/teamx/internal/app/builtinplatforms/scion"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/tool"
)

type observedScionAccounts struct {
	builtinscion.Accounts
	discover func(context.Context, platforms.ConnectionEnvironment, string, tool.Definition) (scion.Discovery, error)
}

func (a observedScionAccounts) Discover(ctx context.Context, e platforms.ConnectionEnvironment, origin string, d tool.Definition) (scion.Discovery, error) {
	return a.discover(ctx, e, origin, d)
}

func TestSelectedScionAccountRuntimeConsumesTrustedScope(t *testing.T) {
	var m *roomManager
	verifies, discoveries, binds := 0, 0, 0
	p := platform.CLIProfile{Version: 1, Brand: "scion", Profile: strings.Repeat("a", 32), CLIVersion: scion.CLIVersion, Executable: "/not-installed/scn"}
	v := platform.Validation{Status: "valid", CheckedAt: time.Now().UTC(), Username: "selected", Account: platform.AccountIdentity{
		IdentityScope: platform.IdentityScope{Provider: "scion", Instance: "https://scion.invalid"},
		ID:            platform.ExternalID{Namespace: "scion:subject", Value: "selected"},
	}}
	check := func(e platforms.ConnectionEnvironment, origin string) {
		t.Helper()
		if !m.mu.TryLock() {
			t.Fatal("native query holds manager gate")
		}
		m.mu.Unlock()
		if e.DataRoot != m.store.dir || origin != v.Account.Instance || !reflect.DeepEqual(e.Environment, m.config.environment) {
			t.Fatal("wrong trusted scope")
		}
	}
	accounts := observedScionAccounts{discover: func(_ context.Context, e platforms.ConnectionEnvironment, origin string, d tool.Definition) (scion.Discovery, error) {
		check(e, origin)
		discoveries++
		if d.Executable != p.Executable {
			t.Fatal("program changed")
		}
		return scion.Discovery{Executable: d.Executable, Profiles: []scion.ProfileOption{{Profile: p.Profile, Username: v.Username}}}, nil
	}}
	catalog, err := platforms.NewCatalog(func() platforms.Definition {
		d := builtinscion.Definition()
		d.Connection.Bind = func() platforms.ConnectionRuntime {
			binds++
			return platforms.ConnectionRuntime{Native: accounts, Program: accounts.Program, VerifyIdentity: func(_ context.Context, e platforms.ConnectionEnvironment, origin string, got platform.CLIProfile) platform.Validation {
				check(e, origin)
				verifies++
				if got != p {
					t.Fatal("wrong exact profile")
				}
				return v
			}}
		}
		return d
	})
	if err != nil {
		t.Fatal(err)
	}
	if binds != 0 {
		t.Fatal("static catalog bound resources")
	}
	m, err = openRoomManagerWithCatalog(t.TempDir(), 7, nil, catalog)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.close() })
	m.config.environment = []string{"PATH=/not-installed"}
	c := platformTestSave(t, m, managedPlatformRequest{ServiceEpoch: m.epoch, Caller: humanCaller, ID: strings.Repeat("b", 32), Name: "Scion", Provider: "scion", URL: v.Account.Instance, CLIProfile: &p})
	c = verifyScion(t, m, c)
	w := managerHTTP(m, "/v1/platforms/scion/discover", scionAuthRequest{ServiceEpoch: m.epoch, Caller: humanCaller, URL: c.URL, Executable: p.Executable})
	var got scion.Discovery
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || len(got.Profiles) != 1 || got.Profiles[0].Profile != p.Profile {
		t.Fatal(w.Code, w.Body.String())
	}
	if binds != 1 || verifies != 1 || discoveries != 1 || m.platformCalls.Len() != 0 || activeAuthenticationRuns(m) != 0 {
		t.Fatal("selected account family not consumed or not settled")
	}
}

type observedGitLabAccounts struct {
	builtingitlab.Accounts
	applications func(registry.OAuthApplicationSource, func() (registry.Snapshot, error)) registry.OAuthApplicationSource
	account      func(registry.Snapshot, registry.Record) (registry.Account, platform.Secret, error)
}

func (a observedGitLabAccounts) Applications(s registry.OAuthApplicationSource, load func() (registry.Snapshot, error)) registry.OAuthApplicationSource {
	return a.applications(s, load)
}
func (a observedGitLabAccounts) Account(f registry.Snapshot, c registry.Record) (registry.Account, platform.Secret, error) {
	return a.account(f, c)
}

type observedApplicationSource struct {
	registry.OAuthApplicationSource
	begin func(context.Context, registry.OAuthApplication, string) (registry.OAuthApplicationUse, error)
}

func (s observedApplicationSource) Begin(ctx context.Context, app registry.OAuthApplication, id string) (registry.OAuthApplicationUse, error) {
	return s.begin(ctx, app, id)
}

func TestSelectedGitLabAccountRuntimeRetainsSourceAndLease(t *testing.T) {
	m, expected := oauthTestManager(t, time.Now().Add(time.Hour))
	original := m.gitlabApplications()
	var applicationUse registry.OAuthApplicationUse
	uses, observations, binds := 0, 0, 0
	source := &observedApplicationSource{OAuthApplicationSource: original}
	source.begin = func(ctx context.Context, app registry.OAuthApplication, id string) (registry.OAuthApplicationUse, error) {
		uses++
		if id == "" || app.ID != expected.Authorization.ApplicationID || app.Origin != expected.URL {
			t.Fatal("wrong application use")
		}
		u, err := original.Begin(ctx, app, id)
		applicationUse = u
		return u, err
	}
	m.config.setApplicationSource("gitlab", source)
	native := builtingitlab.Accounts{}
	accounts := observedGitLabAccounts{
		applications: func(s registry.OAuthApplicationSource, load func() (registry.Snapshot, error)) registry.OAuthApplicationSource {
			if s != source || load == nil {
				t.Fatal("lost original source")
			}
			return native.Applications(s, load)
		},
		account: func(f registry.Snapshot, c registry.Record) (registry.Account, platform.Secret, error) {
			observations++
			a, s, err := native.Account(f, c)
			if err == nil && a != expected {
				t.Fatal("wrong exact grant")
			}
			return a, s, err
		},
	}
	catalog, err := platforms.NewCatalog(func() platforms.Definition {
		d := builtingitlab.Definition()
		d.Connection.Bind = func() platforms.ConnectionRuntime {
			binds++
			runtime := builtingitlab.BindConnection()
			runtime.Native = accounts
			access := *runtime.OAuthAccess
			access.Account, access.Applications = accounts.Account, accounts.Applications
			runtime.OAuthAccess = &access
			return runtime
		}
		return d
	})
	if err != nil {
		t.Fatal(err)
	}
	m.platformCatalog, m.connectionProviders = catalog, nil
	m.bindPlatformConnections()
	m.platformHTTP = workspaceHTTPFunc(func(*http.Request) (*http.Response, error) {
		t.Fatal("account observation added a remote query")
		return nil, errors.New("unexpected HTTP")
	})
	lease, err := m.acquireSourceToken(t.Context(), RoomIdentity{}, expected, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if lease.applicationUse != applicationUse || lease.account != expected || uses != 1 || binds != 1 || observations == 0 {
		t.Fatal("selected source/use was replaced")
	}
	if err := m.finishSourceToken(lease); err != nil {
		t.Fatal(err)
	}
	if m.platformCalls.Len() != 0 || len(m.oauthLeases[expected.Authorization.CredentialID]) != 0 {
		t.Fatal("lease not settled")
	}
	partial := m.connectionProviders["gitlab"]
	partial.Runtime.OAuthAccess = &platforms.OAuthAccess{}
	m.connectionProviders["gitlab"] = partial
	if _, err := m.acquireSourceToken(t.Context(), RoomIdentity{}, expected, time.Minute); err == nil || m.platformCalls.Len() != 0 {
		t.Fatal("partial access capability fell back or leaked a call")
	}
	// Removing the binding cannot fall back to either the configured source or
	// personal applications, even though the valid grant remains on disk.
	m.connectionProviders["gitlab"] = connectionProvider{}
	if _, err := m.acquireSourceToken(t.Context(), RoomIdentity{}, expected, time.Minute); err == nil {
		t.Fatal("missing runtime accepted a grant")
	}
	if apps, err := m.gitlabApplications().Applications(); err != nil || len(apps) != 0 || m.gitlabEnabled() {
		t.Fatal("missing runtime borrowed applications")
	}
}

func TestUnselectedAccountRuntimesDoNotInspectProgramsOrCredentials(t *testing.T) {
	catalog, err := platforms.NewCatalog()
	if err != nil {
		t.Fatal(err)
	}
	m, err := openRoomManagerWithCatalog(t.TempDir(), 7, nil, catalog)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { m.close() })
	m.config.hostTools.restricted = true
	m.config.environment = []string{"TEAMX_SCION_BIN=invalid-relative", "TEAMX_GITLAB_BIN=invalid-relative"}
	home := t.TempDir()
	if err := m.startPlatformConnections(home); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{filepath.Join(m.store.dir, "scion-profiles"), filepath.Join(home, "platform-cli", "scion")} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("unselected runtime created credentials", err)
		}
	}
	if _, err := m.scionProgram(nil); err == nil {
		t.Fatal("unselected Scion acquired program")
	}
	if _, err := m.platformProgram("gitlab", nil); err == nil {
		t.Fatal("unselected GitLab acquired program")
	}
}

func TestSelectedScionVerificationRejectsLateResults(t *testing.T) {
	for _, change := range []string{"cancel", "version"} {
		t.Run(change, func(t *testing.T) {
			entered, release := make(chan struct{}), make(chan struct{})
			v := platform.Validation{Status: "valid", CheckedAt: time.Now().UTC(), Username: "selected", Account: platform.AccountIdentity{
				IdentityScope: platform.IdentityScope{Provider: "scion", Instance: "https://scion.invalid"}, ID: platform.ExternalID{Namespace: "scion:subject", Value: "selected"},
			}}
			catalog, err := platforms.NewCatalog(func() platforms.Definition {
				d := builtinscion.Definition()
				d.Connection.Bind = func() platforms.ConnectionRuntime {
					return platforms.ConnectionRuntime{VerifyIdentity: func(context.Context, platforms.ConnectionEnvironment, string, platform.CLIProfile) platform.Validation {
						close(entered)
						<-release
						return v
					}}
				}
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
			p := platform.CLIProfile{Version: 1, Brand: "scion", Profile: strings.Repeat("a", 32), CLIVersion: scion.CLIVersion, Executable: "/not-installed/scn"}
			c := platformTestSave(t, m, managedPlatformRequest{ServiceEpoch: m.epoch, Caller: humanCaller, ID: strings.Repeat("b", 32), Name: "Scion", Provider: "scion", URL: v.Account.Instance, CLIProfile: &p})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := make(chan error, 1)
			go func() {
				_, err := m.verifyPlatform(ctx, managedPlatformRequest{ID: c.ID, Version: c.Version})
				done <- err
			}()
			<-entered
			m.mu.Lock()
			before, err := m.platforms.Load()
			m.mu.Unlock()
			if err != nil {
				close(release)
				t.Fatal(err)
			}
			if change == "cancel" {
				cancel()
				select {
				case <-done:
					close(release)
					t.Fatal("cancellation replaced physical settlement")
				default:
				}
				if m.platformCalls.Len() != 1 {
					close(release)
					t.Fatal("cancelled query lost its Call")
				}
			} else {
				_, err = m.updatePlatform(managedPlatformRequest{ID: c.ID, Version: c.Version, Name: "Renamed Scion", Provider: "scion", URL: c.URL}, false)
				if err != nil {
					close(release)
					t.Fatal(err)
				}
				m.mu.Lock()
				before, err = m.platforms.Load()
				m.mu.Unlock()
				if err != nil {
					close(release)
					t.Fatal(err)
				}
			}
			close(release)
			if err := <-done; err == nil {
				t.Fatal("late success committed")
			}
			m.mu.Lock()
			after, err := m.platforms.Load()
			m.mu.Unlock()
			if err != nil || !reflect.DeepEqual(before, after) || m.platformCalls.Len() != 0 {
				t.Fatal("late query changed evidence or leaked Call", err)
			}
		})
	}
}
