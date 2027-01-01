package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func localAccountServer(t *testing.T, home string) (*spaceServer, string) {
	t.Helper()
	s := hostedFixtureWithProvider(t, home, externalAuthConfig{Provider: "local"}, nil)
	admin, err := readAdminToken(adminTokenPath(s.access.config))
	if err != nil {
		t.Fatal(err)
	}
	return s, admin
}

func issueAccount(t *testing.T, s *spaceServer, admin string, input userManagementInput) localCredential {
	t.Helper()
	w := hostedRequest(s, "/v1/deployment/users", input, nil, admin)
	var credential localCredential
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &credential) != nil || !validAccessToken(credential.Token) || !validOperatorID(credential.ID) || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("could not issue a private local credential", w.Code)
	}
	return credential
}

func loginAccount(t *testing.T, s *spaceServer, credential localCredential) (*http.Cookie, string) {
	t.Helper()
	cookie, id := localSession(t, s, credential)
	enterDefaultSpace(t, s, cookie, id)
	return cookie, id
}

func localSession(t *testing.T, s *spaceServer, credential localCredential) (*http.Cookie, string) {
	t.Helper()
	w := hostedRequest(s, "/v1/access/login", map[string]string{"token": credential.Token}, nil, "")
	var session struct {
		UserID  string `json:"user_id"`
		Version uint64 `json:"auth_version"`
		Space   string `json:"space_id"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &session) != nil || session.UserID != credential.ID || session.Version != credential.AuthVersion || !validSpaceID(session.Space) || len(w.Result().Cookies()) != 1 {
		t.Fatal("invalid account session", w.Code)
	}
	cookie := w.Result().Cookies()[0]
	if !cookie.HttpOnly || !cookie.Secure || cookie.Value == credential.Token {
		t.Fatal("invalid login cookie")
	}
	return cookie, session.Space
}

func TestLocalAccountReservationAndFirstLoginRecovery(t *testing.T) {
	home := t.TempDir()
	s, admin := localAccountServer(t, home)
	input := userManagementInput{Action: "create", Name: "alice"}
	alice := issueAccount(t, s, admin, input)
	if w := hostedRequest(s, "/v1/deployment/users", input, nil, admin); w.Code != 409 || strings.Contains(w.Body.String(), "token") {
		t.Fatal("duplicate credential issuance", w.Code)
	}
	saved, err := os.ReadFile(filepath.Join(home, "users.json"))
	if err != nil || bytes.Contains(saved, []byte(alice.Token)) || !bytes.Contains(saved, []byte(localDigest(tokenDigest(alice.Token)))) {
		t.Fatal("invalid credential persistence")
	}
	w := hostedRequest(s, "/v1/deployment/users", nil, nil, admin)
	if w.Code != 200 || bytes.Contains(w.Body.Bytes(), []byte("token")) || bytes.Contains(w.Body.Bytes(), []byte(localDigest(tokenDigest(alice.Token)))) {
		t.Fatal("list exposed credentials")
	}
	entry, ok := s.access.users.user(alice.ID)
	if !ok || len(s.directory.Spaces) != 0 {
		t.Fatal("unexpected pre-login space")
	}
	if err := s.closeWithTimeout(); err != nil {
		t.Fatal(err)
	}
	s, _ = localAccountServer(t, home)
	if len(s.directory.Spaces) != 0 {
		t.Fatal("startup published a space without login")
	}
	// A failed session commit must leave only the reservation.
	original := s.access.sessionStore.ops
	s.access.sessionStore.ops.createTemp = func(string, string) (snapshotFile, error) { return nil, errors.New("storage unavailable") }
	w = hostedRequest(s, "/v1/access/login", map[string]string{"token": alice.Token}, nil, "")
	if w.Code != 503 || len(w.Result().Cookies()) != 0 {
		t.Fatal("interrupted login issued session", w.Code)
	}
	s.access.sessionStore.ops = original
	cookie, id := localSession(t, s, alice)
	if id != entry.DefaultSpace.ID || len(s.access.users.saved.Users) != 1 {
		t.Fatal("login retry duplicated identity or reservation")
	}
	for _, origin := range []string{"", "https://other.example"} {
		r := httptest.NewRequest(http.MethodPost, s.access.public+"/v1/access/enter-space", strings.NewReader("{}"))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Origin", origin)
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal("entry without same-origin proof", w.Code)
		}
	}
	requireUnpublishedSpace(t, s, cookie, id)
	if hostedRequest(s, "/v1/access/logout", struct{}{}, cookie, "").Code != 200 {
		t.Fatal("logout failed")
	}
	cookie, again := localSession(t, s, alice)
	if again != id {
		t.Fatal("login changed reservation")
	}
	if err := s.closeWithTimeout(); err != nil {
		t.Fatal(err)
	}
	s, admin = localAccountServer(t, home)
	requireUnpublishedSpace(t, s, cookie, id)
	for _, status := range []string{"disabled", "active"} {
		if w := hostedRequest(s, "/v1/deployment/users", userManagementInput{UserID: alice.ID, Status: status}, nil, admin); w.Code != 200 {
			t.Fatal(status, w.Code)
		}
	}
	if w := hostedRequest(s, "/v1/access/enter-space", struct{}{}, cookie, ""); w.Code != 401 {
		t.Fatal("old session entered after reactivation", w.Code)
	}
	alice.AuthVersion += 2
	cookie, again = localSession(t, s, alice)
	if again != id {
		t.Fatal("reactivation changed reservation")
	}
	requireUnpublishedSpace(t, s, cookie, id)
	enterDefaultSpace(t, s, cookie, id)
	if w := hostedRequest(s, "/", nil, cookie, ""); w.Header().Get("Location") != spaceRoute(id)+"/" {
		t.Fatal("published default did not open")
	}
}

func TestLocalAccountLoginBoundary(t *testing.T) {
	s, admin := localAccountServer(t, t.TempDir())
	alice := issueAccount(t, s, admin, userManagementInput{Action: "create", Name: "alice"})
	if w := hostedRequest(s, "/v1/access/method", nil, nil, ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"provider":"local"`) {
		t.Fatal("wrong login method")
	}
	if w := hostedRequest(s, externalLoginPath, struct{}{}, nil, ""); w.Code != 404 {
		t.Fatal("unexpected external route")
	}
	for _, origin := range []string{"", "https://other.example"} {
		r := httptest.NewRequest("POST", s.access.public+"/v1/access/login", strings.NewReader(`{"token":"`+alice.Token+`"}`))
		r.RemoteAddr = "127.0.0.1:1234"
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal("untrusted origin", w.Code)
		}
	}
	if w := hostedRequest(s, "/v1/deployment/users", userManagementInput{Action: "reset", UserID: alice.ID}, nil, alice.Token); w.Code != 403 {
		t.Fatal("user gained administrative access")
	}
	for range 5 {
		if w := hostedRequest(s, "/v1/access/login", map[string]string{"token": admin}, nil, ""); w.Code != 401 {
			t.Fatal("deployment token admitted", w.Code)
		}
	}
	if w := hostedRequest(s, "/v1/access/login", map[string]string{"token": alice.Token}, nil, ""); w.Code != 429 || len(s.directory.Spaces) != 0 || len(s.access.sessions) != 0 {
		t.Fatal("login throttling", w.Code)
	}
}

func TestLocalCredentialResetRevokesRuntimeAndPreservesStatus(t *testing.T) {
	s, admin := localAccountServer(t, t.TempDir())
	alice := issueAccount(t, s, admin, userManagementInput{Action: "create", Name: "alice"})
	old, id := loginAccount(t, s, alice)
	runtime := waitSpaceState(t, s, id, "setup_required")
	a := runtime.config.access
	if _, _, err := a.issueExecution(executionBinding{}); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", s.access.public+"/v1/updates", nil)
	r.AddCookie(old)
	r = r.WithContext(context.WithValue(r.Context(), accessContextKey{}, a))
	r, err := a.bindSpaceRequest(r, a.subject())
	if err != nil {
		t.Fatal(err)
	}
	lease, err := a.watchUIUpdates(r)
	if err != nil {
		t.Fatal(err)
	}
	reset := userManagementInput{Action: "reset", UserID: alice.ID}
	next := issueAccount(t, s, admin, reset)
	select {
	case <-lease.done:
	default:
		t.Fatal("stream survived reset")
	}
	if next.ID != alice.ID || next.AuthVersion != alice.AuthVersion+1 || next.Token == alice.Token || runtime.State() != "stopped" || len(a.executions) != 0 {
		t.Fatal("reset did not replace credential and settle old runtime")
	}
	if hostedRequest(s, "/v1/access/session", nil, old, "").Code != 401 || hostedRequest(s, "/v1/access/login", map[string]string{"token": alice.Token}, nil, "").Code != 401 {
		t.Fatal("old credential remained valid")
	}
	current, space := loginAccount(t, s, next)
	fresh := waitSpaceState(t, s, id, "setup_required")
	if space != id || fresh.RuntimeEpoch == runtime.RuntimeEpoch || fresh.config.access.subject().AuthVersion != next.AuthVersion {
		t.Fatal("new runtime not bound to same Space with new authentication")
	}
	if _, _, err := fresh.config.access.issueExecution(executionBinding{}); err != nil {
		t.Fatal(err)
	}
	status := func(value string) int {
		return hostedRequest(s, "/v1/deployment/users", userManagementInput{UserID: alice.ID, Status: value}, nil, admin).Code
	}
	if status("disabled") != 200 {
		t.Fatal("disable failed")
	}
	// Keep a settlement outstanding until the disabled credential has changed.
	s.mu.Lock()
	s.resetBusy = map[string]bool{id: true}
	s.mu.Unlock()
	disabled := issueAccount(t, s, admin, reset)
	if status("active") != 409 {
		t.Fatal("credential reset bypassed settlement")
	}
	s.mu.Lock()
	delete(s.resetBusy, id)
	s.mu.Unlock()
	if disabled.Status != "disabled" || hostedRequest(s, "/v1/access/session", nil, current, "").Code != 401 || hostedRequest(s, "/v1/access/login", map[string]string{"token": disabled.Token}, nil, "").Code != 401 {
		t.Fatal("reset re-enabled disabled user")
	}
	if status("active") != 200 {
		t.Fatal("enable failed")
	}
	disabled.AuthVersion++
	if _, space := loginAccount(t, s, disabled); space != id {
		t.Fatal("new space after enable")
	}
	if hostedRequest(s, "/v1/access/login", map[string]string{"token": next.Token}, nil, "").Code != 401 {
		t.Fatal("enable revived old credential")
	}
}

func TestLocalCredentialResetRetainsUnsettledSpace(t *testing.T) {
	s, admin := localAccountServer(t, t.TempDir())
	alice := issueAccount(t, s, admin, userManagementInput{Action: "create", Name: "alice"})
	entry, _ := s.access.users.user(alice.ID)
	done := make(chan struct{})
	previous := &spaceServerEntry{done: done, cancel: func() {}}
	s.directory.Spaces = []SpaceRecord{entry.DefaultSpace}
	s.entries[entry.DefaultSpace.ID] = previous
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	input := userManagementInput{Action: "reset", UserID: alice.ID}
	receipt, err := s.issueLocalCredential(ctx, input)
	close(done)
	if !errors.Is(err, errCredentialSettlement) || receipt.Token != "" || s.entries[entry.DefaultSpace.ID] != previous {
		t.Fatal("reissued credential or replaced an unsettled runtime", err)
	}
	if hostedRequest(s, "/v1/access/login", map[string]string{"token": alice.Token}, nil, "").Code != 401 {
		t.Fatal("old token survived incomplete settlement")
	}
	replacement := issueAccount(t, s, admin, input)
	if replacement.AuthVersion != alice.AuthVersion+2 {
		t.Fatal("lost credential change was not durable")
	}
	waitSpaceState(t, s, entry.DefaultSpace.ID, "setup_required")
}

func TestLocalAccountUnknownCreationRequiresReconciliation(t *testing.T) {
	home := t.TempDir()
	s, admin := localAccountServer(t, home)
	rename := s.access.users.writer.ops.rename
	s.access.users.writer.ops.rename = func(from, to string) error {
		if err := rename(from, to); err != nil {
			return err
		}
		return errors.New("lost save receipt")
	}
	input := userManagementInput{Action: "create", Name: "alice"}
	w := hostedRequest(s, "/v1/deployment/users", input, nil, admin)
	if w.Code == 200 || strings.Contains(w.Body.String(), `"token"`) {
		t.Fatal("uncertain save issued a credential")
	}
	if list := hostedRequest(s, "/v1/deployment/users", nil, nil, admin); !strings.Contains(list.Body.String(), `"requires_restart":true`) {
		t.Fatal("uncertain state not visible to administrator")
	}
	if err := s.closeWithTimeout(); err != nil {
		t.Fatal(err)
	}
	s, admin = localAccountServer(t, home)
	w = hostedRequest(s, "/v1/deployment/users", nil, nil, admin)
	var list struct {
		Users []struct {
			User
			Name string `json:"name"`
		} `json:"users"`
	}
	if json.Unmarshal(w.Body.Bytes(), &list) != nil || len(list.Users) != 1 || list.Users[0].Name != "alice" {
		t.Fatal("missing account after restart")
	}
	if hostedRequest(s, "/v1/deployment/users", input, nil, admin).Code != 409 {
		t.Fatal("replaced unknown account")
	}
	recovered := issueAccount(t, s, admin, userManagementInput{Action: "reset", UserID: list.Users[0].ID})
	loginAccount(t, s, recovered)
}

func TestLocalAccountDeploymentSelection(t *testing.T) {
	oidc := externalAuthConfig{Provider: "opencsg", Issuer: "https://opencsg.example", ClientID: "client", AllowAllAuthenticated: true}
	for _, provider := range []string{"opencsg", "local"} {
		t.Run(provider, func(t *testing.T) {
			home := t.TempDir()
			var s *spaceServer
			var other externalAuthConfig
			if provider == "local" {
				var admin string
				s, admin = localAccountServer(t, home)
				issueAccount(t, s, admin, userManagementInput{Action: "create", Name: "alice"})
				other = oidc
			} else {
				s = hostedFixtureWithProvider(t, home, oidc, codeProviderFixture{})
				cookie, subject, _ := codeLogin(t, s, "alice")
				admin, err := readAdminToken(adminTokenPath(s.access.config))
				if err != nil {
					t.Fatal(err)
				}
				for _, input := range []userManagementInput{{Action: "create", Name: "bob"}, {Action: "reset", UserID: subject.UserID}, {Action: "delete", UserID: subject.UserID, Name: "alice"}} {
					if hostedRequest(s, "/v1/deployment/users", input, nil, admin).Code != 403 {
						t.Fatal("external account accepted local command")
					}
				}
				for _, path := range []string{"/v1/access/password", "/v1/access/password/generate"} {
					if hostedRequest(s, path, struct{}{}, cookie, "").Code != 403 {
						t.Fatal("external user allowed to manage local password", path)
					}
				}
				if hostedRequest(s, "/v1/access/login", map[string]string{"token": admin}, cookie, "").Code != 403 {
					t.Fatal("token login accepted by external deployment")
				}
				for _, path := range []string{"/admin", "/admin/users", "/admin/login"} {
					if w := hostedRequest(s, path, nil, cookie, ""); w.Code != 404 {
						t.Fatal("external deployment exposed Web management", path, w.Code)
					}
				}
				if w := hostedRequest(s, "/v1/deployment/web-admin/init", struct{}{}, nil, admin); w.Code != 404 {
					t.Fatal("external deployment accepted Web administrator initialization", w.Code)
				}
				other = externalAuthConfig{Provider: "local"}
			}
			if err := s.closeWithTimeout(); err != nil {
				t.Fatal(err)
			}
			c := s.access.config
			c.Deployment.Authentication = other
			if err := c.resolveLogin(testApplication().Deployment); err != nil {
				t.Fatal(err)
			}
			// Missing deployment credentials would normally be initialized by first access.
			if err := os.Remove(adminTokenPath(c)); err != nil {
				t.Fatal(err)
			}
			if err := prepareFirstAccess(c); err == nil || !strings.Contains(err.Error(), "authentication source") {
				t.Fatal("changed source admitted", err)
			}
			if _, err := os.Stat(adminTokenPath(c)); !os.IsNotExist(err) {
				t.Fatal("changed source modified deployment")
			}
		})
	}
	a, admin, h := accessFixture(t)
	for _, path := range []string{"/admin", "/admin/users", "/admin/login"} {
		if w := accessRequest(h, "POST", path, "", "http://127.0.0.1:8088", "{}", nil); w.Code != 404 {
			t.Fatal("personal deployment exposed Web management", path, w.Code)
		}
	}
	if w := accessRequest(h, "GET", "/v1/access/method", "", "", "", nil); strings.Contains(w.Body.String(), "local") {
		t.Fatal("personal deployment advertised local accounts")
	}
	for _, action := range []string{"create", "reset"} {
		args := []string{action, "--config", a.config.path}
		if action == "create" {
			args = append(args, "--name", "alice")
		} else {
			args = append(args, "--user", a.subject().UserID)
		}
		if err := runUserManagement(args, io.Discard, io.Discard); err == nil {
			t.Fatal("personal deployment accepted account management")
		}
	}
	accessLogin(t, h, admin)
}

func TestLocalPasswordChangeAndRecovery(t *testing.T) {
	home := t.TempDir()
	s, admin := localAccountServer(t, home)
	alice := issueAccount(t, s, admin, userManagementInput{Action: "create", Name: "alice"})
	bob := issueAccount(t, s, admin, userManagementInput{Action: "create", Name: "bob"})
	cookie, space := loginAccount(t, s, alice)
	other, _ := loginAccount(t, s, bob)
	login := func(name, pw string) *httptest.ResponseRecorder {
		return hostedRequest(s, "/v1/access/login", localLogin{Name: name, Password: pw}, nil, "")
	}
	if w := login("alice", alice.Token); w.Code != 200 || !strings.Contains(w.Body.String(), `"local_account":"alice"`) {
		t.Fatal("initial password login", w.Code)
	}
	const generate = "/v1/access/password/generate"
	if hostedRequest(s, generate, struct{}{}, nil, "").Code != 401 || hostedRequest(s, "/v1/access/settings/generate", struct{}{}, cookie, "").Code != 403 {
		t.Fatal("password generation bypassed account or deployment restrictions")
	}
	response := hostedRequest(s, generate, struct{}{}, cookie, "")
	var candidate struct {
		Token  string              `json:"token"`
		Policy adminPasswordPolicy `json:"password_policy"`
	}
	if response.Code != 200 || response.Header().Get("Cache-Control") != "no-store" || json.Unmarshal(response.Body.Bytes(), &candidate) != nil ||
		!validAccessToken(candidate.Token) || candidate.Token == alice.Token || len(candidate.Policy.CommonPasswords) == 0 || len(candidate.Policy.Sequences) == 0 {
		t.Fatal("invalid password candidate or policy", response.Code)
	}
	password := candidate.Token
	change := func(cookie *http.Cookie, id, current, next string) *httptest.ResponseRecorder {
		return hostedRequest(s, "/v1/access/password", map[string]string{"user_id": id, "current_password": current, "new_password": next}, cookie, "")
	}
	if change(cookie, bob.ID, bob.Token, password).Code != 403 || change(cookie, alice.ID, bob.Token, password).Code != 403 || change(cookie, alice.ID, alice.Token, "abc").Code != 400 {
		t.Fatal("invalid password change accepted")
	}
	// The browser may navigate away as soon as its revoked event stream
	// closes. A cancelled POST must not strand the old runtime in stopped.
	before := waitSpaceState(t, s, space, "setup_required")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	original := s.access.users.writer.ops.rename
	s.access.users.writer.ops.rename = func(from, to string) error {
		err := original(from, to)
		cancel()
		return err
	}
	body, _ := json.Marshal(map[string]string{"user_id": alice.ID, "current_password": alice.Token, "new_password": password})
	req := httptest.NewRequestWithContext(ctx, "POST", s.access.public+"/v1/access/password", bytes.NewReader(body))
	req.AddCookie(cookie)
	req.Header.Set("Origin", s.access.public)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, req)
	s.access.users.writer.ops.rename = original
	if ctx.Err() == nil || w.Code != 200 || strings.Contains(w.Body.String(), password) || waitSpaceState(t, s, space, "setup_required") == before {
		t.Fatal("change did not complete after navigation", w.Code)
	}
	if hostedRequest(s, "/v1/access/session", nil, cookie, "").Code != 401 || hostedRequest(s, "/v1/access/session", nil, other, "").Code != 200 || hostedRequest(s, "/v1/access/login", map[string]string{"token": alice.Token}, nil, "").Code != 401 || login("bob", password).Code != 401 {
		t.Fatal("wrong session or credential retained")
	}
	if w := change(other, bob.ID, bob.Token, password); w.Code != 200 {
		t.Fatal("second password change", w.Code)
	}
	a, _ := s.access.users.user(alice.ID)
	b, _ := s.access.users.user(bob.ID)
	saved, err := os.ReadFile(filepath.Join(home, "users.json"))
	if err != nil || bytes.Contains(saved, []byte(password)) || bytes.Contains(saved, []byte(localDigest(tokenDigest(password)))) || passwordSalt(a.CredentialDigest) == nil || a.CredentialDigest == b.CredentialDigest {
		t.Fatal("password storage")
	}
	if err := s.closeWithTimeout(); err != nil {
		t.Fatal(err)
	}
	s, admin = localAccountServer(t, home)
	for _, user := range []localCredential{alice, bob} {
		w := login(user.Name, password)
		if w.Code != 200 || !strings.Contains(w.Body.String(), user.ID) || user.ID == alice.ID && !strings.Contains(w.Body.String(), space) {
			t.Fatal("wrong account after restart", w.Code)
		}
	}
	reset := issueAccount(t, s, admin, userManagementInput{Action: "reset", UserID: alice.ID})
	if login("alice", password).Code != 401 || login("alice", reset.Token).Code != 200 || hostedRequest(s, "/v1/access/login", map[string]string{"token": password}, nil, "").Code != 401 {
		t.Fatal("password reset")
	}
}

func TestLocalAccountDeletionIsolationAndRecovery(t *testing.T) {
	home := t.TempDir()
	s, admin := localAccountServer(t, home)
	webToken := initWebAdmin(t, s, admin)
	web := loginWebAdmin(t, s, webToken)
	alice := issueAccount(t, s, admin, userManagementInput{Action: "create", Name: "alice"})
	bob := issueAccount(t, s, admin, userManagementInput{Action: "create", Name: "bob"})
	other, bobSpace := loginAccount(t, s, bob)
	cookie, id := loginAccount(t, s, alice)
	second, _ := newOpaqueID()
	if w := hostedRequest(s, "/v1/spaces", spaceChangeInput{RequestID: second, Name: "work"}, cookie, ""); w.Code != 202 {
		t.Fatal(w.Code)
	}
	for _, space := range []string{id, second, bobSpace} {
		waitSpaceState(t, s, space, "setup_required")
	}
	change := func(input userManagementInput) int { return hostedRequest(s, "/admin/users", input, web, "").Code }
	remove := userManagementInput{Action: "delete", Name: "alice", UserID: alice.ID}
	if change(remove) != 409 || change(userManagementInput{UserID: alice.ID, Status: "disabled"}) != 200 {
		t.Fatal("disable required")
	}
	if change(userManagementInput{Action: "delete", Name: "bob", UserID: alice.ID}) != 409 {
		t.Fatal("wrong confirmation accepted")
	}
	root := filepath.Join(home, "spaces", id)
	marker := filepath.Join(home, "spaces", bobSpace, "keep")
	mustWriteResetFile(t, marker, "keep")
	if err := os.Symlink(marker, filepath.Join(root, "other")); err != nil {
		t.Fatal(err)
	}
	mustWriteResetFile(t, filepath.Join(root, "platform-cli", "lark", "credential"), "private")
	mustWriteResetFile(t, s.access.users.gatewayPath(alice.ID), "private")
	mustWriteResetFile(t, filepath.Join(home, "space-reset", second, "old"), "private")
	if err := s.claims.reserveComputer(id, "test-instance"); err != nil {
		t.Fatal(err)
	}
	lock, err := lockDirectory(filepath.Join(root, "data"))
	if err != nil {
		t.Fatal(err)
	}
	if change(remove) != 409 {
		t.Fatal("live lock ignored")
	}
	if err := unlockDirectory(lock); err != nil {
		t.Fatal(err)
	}
	if current, _ := s.access.users.user(alice.ID); current.Status != "disabled" {
		t.Fatal("destructive preflight")
	}
	original := s.writer.ops.rename
	s.writer.ops.rename = func(from, to string) error {
		if filepath.Base(to) == "spaces.json" {
			return errors.New("interrupted deletion")
		}
		return original(from, to)
	}
	if change(remove) == 200 {
		t.Fatal("failed publication reported success")
	}
	s.writer.ops.rename = original
	if current, _ := s.access.users.user(alice.ID); current.Status != "deleting" || change(userManagementInput{UserID: alice.ID, Status: "active"}) == 200 || change(userManagementInput{Action: "reset", UserID: alice.ID}) == 200 {
		t.Fatal("unfinished deletion reopened", current.Status)
	}
	if err := s.closeWithTimeout(); err != nil {
		t.Fatal(err)
	}
	s, admin = localAccountServer(t, home)
	web = loginWebAdmin(t, s, webToken)
	if status := change(remove); status != 200 {
		t.Fatal("delete retry", status)
	}
	for _, path := range []string{root, filepath.Join(home, "spaces", second), filepath.Join(home, "space-reset", second), filepath.Dir(s.access.users.gatewayPath(alice.ID))} {
		if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("left private data", path)
		}
	}
	if content, err := os.ReadFile(marker); err != nil || string(content) != "keep" || hostedRequest(s, "/v1/access/session", nil, other, "").Code != 200 || len(s.directory.Spaces) != 1 || len(s.claims.saved.Computers) != 0 {
		t.Fatal("unexpected scope")
	}
	recreated := issueAccount(t, s, admin, userManagementInput{Action: "create", Name: "alice"})
	if recreated.ID == alice.ID || change(remove) == 200 || hostedRequest(s, "/v1/access/login", map[string]string{"token": alice.Token}, nil, "").Code != 401 {
		t.Fatal("stale identity reused")
	}
	if _, space := loginAccount(t, s, recreated); space == id {
		t.Fatal("old space reused")
	}
}
