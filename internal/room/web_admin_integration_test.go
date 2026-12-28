//go:build integration || e2e

package room

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestWebAdminAndLocalManagementCLI(t *testing.T) {
	s, path, _ := startConfiguredHostedServer(t, t.TempDir(), externalAuthConfig{Provider: "local"})
	var out bytes.Buffer
	cli := func(group, action string) error {
		out.Reset()
		return RunWithCatalog([]string{"access", group, action, "--config", path}, &out, io.Discard, defaultPlatformCatalog())
	}
	issue := func(action string) string {
		t.Helper()
		var credential struct{ Token string }
		if err := cli("web-admin", action); err != nil || json.Unmarshal(out.Bytes(), &credential) != nil || !validAccessToken(credential.Token) {
			t.Fatal("issue administrator token", err)
		}
		return credential.Token
	}
	if err := cli("web-admin", "reset"); err == nil || out.Len() != 0 {
		t.Fatal("reset created an administrator")
	}
	token := issue("init")
	if err := cli("web-admin", "init"); err == nil || out.Len() != 0 {
		t.Fatal("init overwrote administrator")
	}
	admin := loginWebAdmin(t, s, token)
	change := func(input userManagementInput) localCredential {
		t.Helper()
		w := hostedRequest(s, "/admin/users", input, admin, "")
		var result localCredential
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || !validOperatorID(result.ID) || (input.Action != "" && !validAccessToken(result.Token)) {
			t.Fatal("web user change", w.Code)
		}
		if err := cli("users", "list"); err != nil {
			t.Fatal(err)
		}
		list := hostedRequest(s, "/admin/users", nil, admin, "")
		var view struct{ Users []User }
		if list.Code != 200 || !bytes.Equal(list.Body.Bytes(), out.Bytes()) || strings.Contains(out.String(), "token") || json.Unmarshal(out.Bytes(), &view) != nil || len(view.Users) != 1 || view.Users[0] != result.User {
			t.Fatal("CLI and Web directory disagree")
		}
		return result
	}
	alice := change(userManagementInput{Action: "create", Name: "alice"})
	old, _ := loginAccount(t, s, alice)
	reset := change(userManagementInput{Action: "reset", UserID: alice.ID})
	if reset.ID != alice.ID || reset.Token == alice.Token || hostedRequest(s, "/v1/access/session", nil, old, "").Code != 401 {
		t.Fatal("reset did not revoke user")
	}
	if change(userManagementInput{UserID: alice.ID, Status: "disabled"}).Status != "disabled" {
		t.Fatal("disable failed")
	}
	active := change(userManagementInput{UserID: alice.ID, Status: "active"})
	reset.AuthVersion = active.AuthVersion
	user, _ := loginAccount(t, s, reset)
	other := loginWebAdmin(t, s, token)
	if w := hostedRequest(s, "/admin/logout", struct{}{}, admin, ""); w.Code != 204 || len(w.Result().Cookies()) != 1 || w.Result().Cookies()[0].MaxAge >= 0 {
		t.Fatal("logout did not clear cookie")
	}
	if hostedRequest(s, "/admin/users", nil, admin, "").Code != 401 || hostedRequest(s, "/admin/users", nil, other, "").Code != 200 {
		t.Fatal("logout revoked wrong session")
	}
	admin = loginWebAdmin(t, s, token)
	replacement := issue("reset")
	for _, cookie := range []*http.Cookie{admin, other} {
		if hostedRequest(s, "/admin/users", nil, cookie, "").Code != 401 {
			t.Fatal("session survived credential reset")
		}
	}
	if hostedRequest(s, "/admin/login", map[string]string{"token": token}, nil, "").Code != 401 || hostedRequest(s, "/v1/access/session", nil, user, "").Code != 200 {
		t.Fatal("incorrect reset scope")
	}
	loginWebAdmin(t, s, replacement)
}
