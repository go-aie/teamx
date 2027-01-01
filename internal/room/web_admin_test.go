package room

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func loginWebAdmin(t *testing.T, s *spaceServer, token string) *http.Cookie {
	t.Helper()
	w := hostedRequest(s, "/admin/login", map[string]string{"token": token}, nil, "")
	if w.Code != 204 || len(w.Result().Cookies()) != 1 || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("admin login", w.Code)
	}
	c := w.Result().Cookies()[0]
	if !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/admin" || c.Name == s.access.cookieName() || c.Value == token || !validAccessToken(c.Value) {
		t.Fatal("unsafe admin session")
	}
	return c
}

func initWebAdmin(t *testing.T, s *spaceServer, deployment string) string {
	t.Helper()
	w := hostedRequest(s, "/v1/deployment/web-admin/init", struct{}{}, nil, deployment)
	var receipt struct{ Token string }
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &receipt) != nil || !validAccessToken(receipt.Token) || receipt.Token == deployment {
		t.Fatal("admin initialization", w.Code)
	}
	return receipt.Token
}

func TestWebAdminAccessBoundary(t *testing.T) {
	s, deployment := localAccountServer(t, t.TempDir())
	checkLoginAssets(t, "/admin", func(path string) *httptest.ResponseRecorder {
		return hostedRequest(s, path, nil, nil, "")
	})
	token := initWebAdmin(t, s, deployment)
	admin := loginWebAdmin(t, s, token)
	if len(s.directory.Spaces) != 0 || len(s.access.users.saved.Users) != 0 || len(s.access.sessions) != 0 {
		t.Fatal("administrator acquired business identity")
	}
	alice := issueAccount(t, s, deployment, userManagementInput{Action: "create", Name: "alice"})
	user, space := loginAccount(t, s, alice)
	for _, cookie := range []*http.Cookie{nil, user, {Name: admin.Name, Value: user.Value}} {
		for _, input := range []any{nil, userManagementInput{Action: "reset", UserID: alice.ID}} {
			if w := hostedRequest(s, "/admin/users", input, cookie, ""); w.Code != 401 {
				t.Fatal("unprivileged user reached management", w.Code)
			}
		}
	}
	for _, path := range []string{"/v1/spaces", spaceRoute(space) + "/v1/setup", "/v1/access/session", "/v1/deployment/users", "/v1/deployment/status"} {
		if w := hostedRequest(s, path, nil, admin, ""); w.Code != 401 && w.Code != 403 {
			t.Fatal("unexpected admin access", path, w.Code)
		}
	}
	if w := hostedRequest(s, "/v1/deployment/web-admin/reset", struct{}{}, admin, ""); w.Code != 403 {
		t.Fatal("browser rotated administrator credential")
	}
	if w := hostedRequest(s, "/v1/access/login", map[string]string{"token": token}, nil, ""); w.Code != 401 {
		t.Fatal("administrator credential used for business login")
	}
	for _, path := range []string{"/admin/login", "/admin/users", "/admin/logout"} {
		for _, origin := range []string{"", "https://other.example"} {
			r := httptest.NewRequest("POST", s.access.public+path, strings.NewReader(`{"action":"create","name":"bob"}`))
			r.RemoteAddr = "127.0.0.1:4040"
			r.AddCookie(admin)
			r.Header.Set("Origin", origin)
			w := httptest.NewRecorder()
			s.ServeHTTP(w, r)
			if w.Code != 403 {
				t.Fatal("missing same-origin proof", path, w.Code)
			}
		}
	}
	for _, invalid := range []string{deployment, alice.Token, admin.Value, "", "unknown"} {
		if w := hostedRequest(s, "/admin/login", map[string]string{"token": invalid}, nil, ""); w.Code != 401 {
			t.Fatal("invalid admin login", w.Code)
		}
	}
	if w := hostedRequest(s, "/admin/login", map[string]string{"token": token}, nil, ""); w.Code != 429 {
		t.Fatal("admin not throttled")
	}
	loginAccount(t, s, alice)
	if w := hostedRequest(s, "/admin/users", nil, admin, ""); w.Code != 200 || strings.Contains(w.Body.String(), "token") || strings.Contains(w.Body.String(), localDigest(tokenDigest(token))) {
		t.Fatal("admin directory unavailable or exposed credentials")
	}
}

func TestWebAdminCredentialPersistenceAndRevocation(t *testing.T) {
	home := t.TempDir()
	s, deployment := localAccountServer(t, home)
	token := initWebAdmin(t, s, deployment)
	old := loginWebAdmin(t, s, token)
	data, err := os.ReadFile(filepath.Join(home, "users.json"))
	if err != nil || strings.Contains(string(data), token) || strings.Contains(string(data), old.Value) || !strings.Contains(string(data), localDigest(tokenDigest(token))) {
		t.Fatal("expected only administrator digest on disk")
	}
	if err := s.closeWithTimeout(); err != nil {
		t.Fatal(err)
	}
	config := s.access.config
	config.Deployment.Authentication = externalAuthConfig{Provider: "opencsg", Issuer: "https://other.example", ClientID: "client", AllowAllAuthenticated: true}
	if err := config.resolveLogin(testApplication().Deployment); err != nil {
		t.Fatal(err)
	}
	if checkDeploymentRoot(config) == nil {
		t.Fatal("administrator credential failed to bind local deployment before first user")
	}
	s, deployment = localAccountServer(t, home)
	if hostedRequest(s, "/admin/users", nil, old, "").Code != 401 {
		t.Fatal("administrator session survived restart")
	}
	now := time.Now()
	s.access.now = func() time.Time { return now }
	old = loginWebAdmin(t, s, token)
	now = now.Add(time.Hour)
	if hostedRequest(s, "/admin/users", nil, old, "").Code != 401 {
		t.Fatal("expired administrator session")
	}
	current := loginWebAdmin(t, s, token)
	rename := s.access.users.writer.ops.rename
	s.access.users.writer.ops.rename = func(from, to string) error {
		if err := rename(from, to); err != nil {
			return err
		}
		return errors.New("lost save receipt")
	}
	w := hostedRequest(s, "/v1/deployment/web-admin/reset", struct{}{}, nil, deployment)
	if w.Code == 200 || strings.Contains(w.Body.String(), `"token"`) || hostedRequest(s, "/admin/users", nil, current, "").Code != 401 {
		t.Fatal("uncertain rotation issued credentials or retained access")
	}
}

func TestWebAdminResetDuringUserChange(t *testing.T) {
	s, deployment := localAccountServer(t, t.TempDir())
	admin := loginWebAdmin(t, s, initWebAdmin(t, s, deployment))
	body := &credentialDriftBody{
		Reader: strings.NewReader(`{"action":"create","name":"alice"}`),
		onRead: func() {
			if w := hostedRequest(s, "/v1/deployment/web-admin/reset", struct{}{}, nil, deployment); w.Code != 200 {
				t.Fatal("reset failed", w.Code)
			}
		},
	}
	r := httptest.NewRequest("POST", s.access.public+"/admin/users", body)
	r.RemoteAddr = "127.0.0.1:4040"
	r.Header.Set("Origin", s.access.public)
	r.AddCookie(admin)
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if body.onRead != nil || w.Code != 401 || len(s.access.users.saved.Users) != 0 {
		t.Fatal("request was not reauthorized after administrator reset", w.Code)
	}
}
