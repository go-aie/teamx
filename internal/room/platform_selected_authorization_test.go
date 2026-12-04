package room

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	builtingitlab "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	builtinlark "github.com/go-aie/teamx/internal/app/builtinplatforms/lark"
	builtinscion "github.com/go-aie/teamx/internal/app/builtinplatforms/scion"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/larkauth"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

type selectedLarkAuthorization struct {
	*builtinlark.ConnectionRuntime
	profile                           platform.CLIProfile
	validation                        platform.Validation
	setup, login, logout, permissions atomic.Int32
}

func (a *selectedLarkAuthorization) ConfigureApplication(ctx context.Context, executable, brand string, ready func(larkauth.SetupProgress)) (larkauth.SetupResult, error) {
	a.setup.Add(1)
	if executable != a.profile.Executable || brand != a.profile.Brand {
		return larkauth.SetupResult{}, ErrIdentity
	}
	ready(larkauth.SetupProgress{Profile: a.profile})
	return larkauth.SetupResult{Profile: a.profile, AppID: "cli_selected", Found: true}, nil
}
func (a *selectedLarkAuthorization) Login(ctx context.Context, p platform.CLIProfile, ready func(string, string)) (larkauth.LoginResult, error) {
	a.login.Add(1)
	if p != a.profile {
		return larkauth.LoginResult{}, ErrIdentity
	}
	return larkauth.LoginResult{Validation: a.validation}, nil
}
func (a *selectedLarkAuthorization) Logout(ctx context.Context, p platform.CLIProfile) error {
	a.logout.Add(1)
	if p != a.profile {
		return ErrIdentity
	}
	return nil
}
func (a *selectedLarkAuthorization) CheckPermissions(ctx context.Context, p platform.CLIProfile, identity platform.AccountIdentity) (larkauth.PermissionCheck, error) {
	a.permissions.Add(1)
	if p != a.profile || identity != a.validation.Account {
		return larkauth.PermissionCheck{}, ErrIdentity
	}
	return larkauth.PermissionCheck{Account: identity, CheckedAt: time.Now().UTC()}, nil
}
func waitSelectedLarkAuthorization(t *testing.T, m *roomManager, action string, req profileAuthRequest) profileAuthView {
	t.Helper()
	w := managerHTTP(m, "/v1/platforms/lark/"+action, req)
	var view profileAuthView
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &view) != nil {
		t.Fatal(w.Code, w.Body.String())
	}
	m.mu.Lock()
	s := m.profileAuthSessions[view.SessionID]
	m.mu.Unlock()
	select {
	case <-s.done:
	case <-time.After(3 * time.Second):
		t.Fatal("selected authorization did not settle")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return s.profileAuthView
}
func TestSelectedLarkAuthorizationDrivesSetupLoginAndLogout(t *testing.T) {
	a := &selectedLarkAuthorization{ConnectionRuntime: builtinlark.NewConnectionRuntime(nil), profile: selectedAccountProfile(), validation: selectedAccountValidation()}
	m := selectedAccountManager(t, func() platforms.ConnectionRuntime { return builtinlark.BindAccounts(a) })
	setup := waitSelectedLarkAuthorization(t, m, "setup", profileAuthRequest{ServiceEpoch: m.epoch, Caller: humanCaller, Executable: a.profile.Executable, Brand: a.profile.Brand})
	if setup.Status != "succeeded" || !setup.ConfigurationFound || setup.Profile == nil || *setup.Profile != a.profile {
		t.Fatal(setup.Status, setup.ErrorCode)
	}
	for _, action := range []string{"login", "logout"} {
		v := waitSelectedLarkAuthorization(t, m, action, profileAuthRequest{ServiceEpoch: m.epoch, Caller: humanCaller, Profile: &a.profile})
		if v.Status != "succeeded" {
			t.Fatal(action, v.Status, v.ErrorCode)
		}
	}
	if a.setup.Load() != 1 || a.login.Load() != 2 || a.logout.Load() != 1 || a.permissions.Load() != 2 {
		t.Fatal("selected driver was bypassed")
	}
}

type selectedScionAuthorization struct {
	builtinscion.Accounts
	login, logout atomic.Int32
	root          string
}

func (a *selectedScionAuthorization) Login(ctx context.Context, e platforms.ConnectionEnvironment, origin, id string, pat platform.Secret, execution tool.Definition) (platform.CLIProfile, platform.Validation, error) {
	a.login.Add(1)
	if e.DataRoot != a.root || origin != "https://scion.invalid" || pat.Reveal() != "selected-pat" || execution.Executable != "/selected/scn" {
		return platform.CLIProfile{}, platform.Validation{}, ErrIdentity
	}
	return platform.CLIProfile{Version: 1, Brand: "scion", CLIVersion: "0.1.13", Profile: id, Executable: execution.Executable}, platform.Validation{Username: "selected"}, nil
}
func (a *selectedScionAuthorization) Logout(e platforms.ConnectionEnvironment, origin string, p platform.CLIProfile) error {
	a.logout.Add(1)
	if e.DataRoot != a.root || origin != "https://scion.invalid" {
		return ErrIdentity
	}
	return nil
}
func TestSelectedScionAuthorizationDrivesLoginAndCleanup(t *testing.T) {
	a := &selectedScionAuthorization{}
	catalog, err := platforms.NewCatalog(func() platforms.Definition {
		d := builtinscion.Definition()
		d.Connection.Bind = func() platforms.ConnectionRuntime {
			return platforms.ConnectionRuntime{Native: a, Program: func(platforms.ConnectionEnvironment, *platform.CLIProfile) (tool.Definition, error) {
				return tool.Definition{Executable: "/selected/scn"}, nil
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
	a.root = m.store.dir
	id := strings.Repeat("a", 32)
	req := scionAuthRequest{ServiceEpoch: m.epoch, Caller: humanCaller, URL: "https://scion.invalid", SessionID: id, PAT: "selected-pat"}
	w := managerHTTP(m, "/v1/platforms/scion/login", map[string]any{"service_epoch": req.ServiceEpoch, "caller": req.Caller, "url": req.URL, "session_id": req.SessionID, "pat": "selected-pat"})
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	m.mu.Lock()
	s := m.authenticationRuns["scion:"+id]
	m.mu.Unlock()
	select {
	case <-s.done:
	case <-time.After(3 * time.Second):
		t.Fatal("login did not settle")
	}
	view := awaitScionAuth(t, m, id)
	if view.Status != "succeeded" || view.Profile == nil || view.Username != "selected" {
		t.Fatal(view.Status, view.ErrorCode)
	}
	w = managerHTTP(m, "/v1/platforms/scion/logout", scionAuthRequest{ServiceEpoch: m.epoch, Caller: humanCaller, URL: req.URL, Profile: view.Profile})
	if w.Code != 200 || a.login.Load() != 1 || a.logout.Load() != 1 {
		t.Fatal(w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "selected-pat") {
		t.Fatal("credential leaked")
	}
}

func TestSelectedAuthorizationMissingCapabilityHasNoFallback(t *testing.T) {
	m := testManager(t, t.TempDir(), nil)
	initial, err := m.platforms.Load()
	if err != nil {
		t.Fatal(err)
	}
	if err := m.store.save(m.platformsPathForTest(), initial, 2<<20); err != nil {
		t.Fatal(err)
	}
	p := selectedAccountProfile()
	for _, provider := range []string{"lark", "scion", "gitlab"} {
		before, err := m.platforms.Load()
		if err != nil {
			t.Fatal(err)
		}
		adapter := m.connectionProviders[provider]
		switch provider {
		case "lark":
			a, _ := m.larkAccounts()
			adapter.Runtime.Native = struct{ larkAccountRuntime }{a}
			adapter.Profile = m.platformCatalog.ProfileAuthorization("lark").Bind(adapter.Runtime)
		case "scion":
			a, _ := m.scionAccounts()
			adapter.Runtime.Native = struct{ scionAccountRuntime }{a}
		case "gitlab":
			a, _ := m.gitlabAccounts()
			adapter.Runtime.Native = struct{ gitlabAccountRuntime }{a}
			// Setup is now an explicit selected capability, separate from the
			// callback driver's Native methods. Remove both authorization entries.
			adapter.OAuthSetup = nil
			adapter.Runtime.BrowserAuthorization = nil
		}
		m.connectionProviders[provider] = adapter
		var paths []string
		var req any
		switch provider {
		case "lark":
			paths = []string{"setup", "login", "logout"}
			req = profileAuthRequest{ServiceEpoch: m.epoch, Caller: humanCaller, Profile: &p}
		case "scion":
			paths = []string{"login", "logout"}
			req = scionAuthRequest{ServiceEpoch: m.epoch, Caller: humanCaller, SessionID: strings.Repeat("b", 32), URL: "https://scion.invalid", PAT: "selected-pat"}
		case "gitlab":
			paths = []string{"login", "prepare"}
			req = gitlabAuthRequest{ServiceEpoch: m.epoch, Caller: humanCaller, Name: "Selected", Origin: "https://gitlab.invalid"}
		}
		for _, action := range paths {
			input := req
			if provider == "lark" && action == "setup" {
				input = profileAuthRequest{ServiceEpoch: m.epoch, Caller: humanCaller, Executable: p.Executable, Brand: p.Brand}
			}
			if provider == "scion" && action == "logout" {
				profile := platform.CLIProfile{Version: 1, Brand: "scion", CLIVersion: "0.1.13", Profile: strings.Repeat("c", 32), Executable: "/selected/scn"}
				input = scionAuthRequest{ServiceEpoch: m.epoch, Caller: humanCaller, URL: "https://scion.invalid", Profile: &profile}
			}
			if provider == "gitlab" && action == "prepare" {
				input = gitlabSetupRequest{ServiceEpoch: m.epoch, Caller: humanCaller, Origin: "https://gitlab.invalid"}
			}
			w := managerHTTP(m, "/v1/platforms/"+provider+"/"+action, input)
			if w.Code == 200 {
				t.Fatal(provider, action, "used native fallback")
			}
		}
		after, err := m.platforms.Load()
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(before)
		a, _ := json.Marshal(after)
		if string(a) != string(b) {
			t.Fatal(provider, "changed evidence without authorization binding")
		}
	}
	if len(m.profileAuthSessions)+activeAuthenticationRuns(m)+len(gitlabSessionsForTest(m)) != 0 || m.platformCalls.Len() != 0 {
		t.Fatal("missing capability admitted work")
	}
}

func TestSelectedGitLabControlPlaneIsPureAndExcludedBeforeIO(t *testing.T) {
	empty, _ := platforms.NewCatalog()
	var out strings.Builder
	if err := RunWithCatalog([]string{"access", "gitlab-applications", "list", "--config", "/absent"}, &out, io.Discard, empty); !errors.Is(err, ErrRequest) {
		t.Fatal(err)
	}
	if strings.Contains(rootHelpText(func(string) string { return "" }, empty), "access gitlab-applications") {
		t.Fatal("excluded control advertised")
	}
	s := &spaceServer{assembly: spaceRuntimeAssembly{config: serviceConfig{platformCatalog: empty}}, access: &serverAccess{config: startupConfig{}}}
	// Even enabled deployment policy cannot restore an unselected implementation.
	s.access.config.Deployment.GitLab.Enabled = true
	for _, path := range []string{gitlabCallbackPath, gitlabCompletePath} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		// An omitted callback has no special access class. Ordinary origin
		// rejection may precede the absent-route response. Neither dispatches native I/O.
		if w.Code != 404 && w.Code != 403 {
			t.Fatal("excluded callback admitted", w.Code)
		}
	}
	if err := s.openApplicationCatalog("gitlab", s.assembly.config.platformCatalog.OAuthApplications("gitlab")); err != nil || s.applicationCatalogs["gitlab"] != nil {
		t.Fatal("excluded native catalog initialized", err)
	}
	opens := 0
	selected, err := platforms.NewCatalog(func() platforms.Definition {
		d := builtingitlab.Definition()
		native := d.OAuthApplications.Open
		d.OAuthApplications.Open = func(store registry.ApplicationStore) (registry.OAuthApplicationCatalog, error) {
			opens++
			return native(store)
		}
		return d
	})
	if err != nil {
		t.Fatal(err)
	}
	if opens != 0 {
		t.Fatal("static declaration performed IO")
	}
	s.assembly.config.platformCatalog = selected
	s.assembly.roots.Home = t.TempDir()
	if err := s.openApplicationCatalog("gitlab", s.assembly.config.platformCatalog.OAuthApplications("gitlab")); err != nil || s.applicationCatalogs["gitlab"] == nil || opens != 1 {
		t.Fatal("selected catalog was bypassed", err)
	}
	if _, err := os.Stat(filepath.Join(s.assembly.roots.Home, "gitlab-applications.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("empty catalog wrote data")
	}
	if err := s.applicationCatalogs["gitlab"].Close(context.Background()); err != nil {
		t.Fatal(err)
	}
}
