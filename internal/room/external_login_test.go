package room

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/authn"
)

func TestExternalLoginJSONNavigationRetainsBrowserBinding(t *testing.T) {
	provider := &loginProviderStub{}
	var admissions int
	login, _ := newExternalLogin(provider, "https://teamx.example", func(context.Context, http.ResponseWriter, authn.Identity) error { admissions++; return nil })
	r := httptest.NewRequest(http.MethodPost, "https://teamx.example"+externalLoginPath, nil)
	r.Header.Set("Origin", "https://teamx.example")
	r.Header.Set("Accept", "application/json")
	w := httptest.NewRecorder()
	login.ServeHTTP(w, r)
	var body struct {
		LoginURL string `json:"login_url"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil || w.Header().Get("Location") != "" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("JSON login did not avoid a form redirect", w.Code)
	}
	u, err := url.Parse(body.LoginURL)
	if err != nil || u.Host != "login.example" {
		t.Fatal("incorrect login URL")
	}
	cookie := w.Result().Cookies()[0]
	if !cookie.Secure || !cookie.HttpOnly {
		t.Fatal("missing browser protection")
	}
	callback := fixtureCallbackURL(u)
	callbackLogin(login, callback, cookie)
	callbackLogin(login, callback, cookie)
	if admissions != 1 {
		t.Fatal("JSON navigation changed one-use admission")
	}
}

func TestExternalLoginShareReturnBoundToAttempt(t *testing.T) {
	login, _ := newExternalLogin(&loginProviderStub{}, "https://teamx.example", func(context.Context, http.ResponseWriter, authn.Identity) error { return nil })
	start := func(query string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, login.origin+externalLoginPath+query, nil)
		r.Header.Set("Origin", login.origin)
		w := httptest.NewRecorder()
		login.ServeHTTP(w, r)
		return w
	}
	if start("?return_to=https://other.example").Code != http.StatusBadRequest {
		t.Fatal("accepted arbitrary destination")
	}
	personal, ordinary := beginLogin(t, login)
	w := start("?return_to=share")
	jump, err := url.Parse(w.Header().Get("Location"))
	if w.Code != 303 || err != nil || jump.Query().Has("return_to") || jump.Query().Get("redirect_uri") != login.callback {
		t.Fatal("share target crossed the provider boundary")
	}
	callback := fixtureCallbackURL(jump)
	share := w.Result().Cookies()[0]
	if share.Name == ordinary.Name || callbackLogin(login, callback, ordinary).Header().Get("Location") != "/access?sso=failed" {
		t.Fatal("personal attempt can finish a share login")
	}
	if callbackLogin(login, personal+"&return_to=share", ordinary).Header().Get("Location") != "/access?sso=ok" {
		t.Fatal("callback input changed the original destination")
	}
	if callbackLogin(login, callback, share).Header().Get("Location") != "/access?sso=ok&return_to=share" ||
		callbackLogin(login, callback, share).Header().Get("Location") != "/access?sso=failed" {
		t.Fatal("share return was not bound to exactly one verified callback")
	}
}

type loginProviderStub struct {
	calls  atomic.Int32
	starts atomic.Int32
	fail   bool
}

// Fixtures follow the authorization-code redirect contract used by OpenCSG.
func fixtureLoginURL(callback string) (string, error) {
	u, err := url.Parse(callback)
	if err != nil {
		return "", err
	}
	state := u.Query().Get("state")
	u.RawQuery = ""
	return "https://login.example/login/oauth/authorize?" + url.Values{"redirect_uri": {u.String()}, "state": {state}, "response_type": {"code"}}.Encode(), nil
}

func fixtureCallbackURL(jump *url.URL) string {
	return jump.Query().Get("redirect_uri") + "?" + url.Values{"state": {jump.Query().Get("state")}}.Encode()
}

func (p *loginProviderStub) LoginURL(callback string) (string, error) {
	p.starts.Add(1)
	return fixtureLoginURL(callback)
}
func (p *loginProviderStub) Complete(context.Context, url.Values) (authn.Identity, error) {
	p.calls.Add(1)
	if p.fail {
		return authn.Identity{}, errors.New("remote unavailable")
	}
	return authn.Identity{Provider: "test", Authority: "https://hub.example", Subject: "database-user"}, nil
}

func beginLogin(t *testing.T, login *externalLogin) (string, *http.Cookie) {
	t.Helper()
	r := httptest.NewRequest(http.MethodPost, "https://teamx.example"+externalLoginPath, nil)
	r.Header.Set("Origin", "https://teamx.example")
	w := httptest.NewRecorder()
	login.ServeHTTP(w, r)
	if w.Code != 303 {
		t.Fatalf("start = %d", w.Code)
	}
	u, _ := url.Parse(w.Header().Get("Location"))
	callback := fixtureCallbackURL(u)
	return callback, w.Result().Cookies()[0]
}

func callbackLogin(login *externalLogin, callback string, cookie *http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, callback+"&code=secret", nil)
	r.AddCookie(cookie)
	w := httptest.NewRecorder()
	login.ServeHTTP(w, r)
	return w
}

func TestExternalLoginOneUseConcurrentCallback(t *testing.T) {
	provider := &loginProviderStub{}
	var admissions atomic.Int32
	login, err := newExternalLogin(provider, "https://teamx.example", func(_ context.Context, _ http.ResponseWriter, id authn.Identity) error {
		if id.Subject != "database-user" {
			t.Error("wrong identity")
		}
		admissions.Add(1)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	callback, cookie := beginLogin(t, login)
	if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" {
		t.Fatal("invalid browser binding")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { callbackLogin(login, callback, cookie) })
	}
	wg.Wait()
	if admissions.Load() != 1 || provider.calls.Load() != 1 {
		t.Fatal("replayed callback admitted")
	}
}

func TestExternalLoginBrowserExpiryAndFailure(t *testing.T) {
	for _, kind := range []string{"browser", "expired", "remote", "local"} {
		t.Run(kind, func(t *testing.T) {
			provider := &loginProviderStub{fail: kind == "remote"}
			var commits int
			login, _ := newExternalLogin(provider, "https://teamx.example", func(context.Context, http.ResponseWriter, authn.Identity) error {
				commits++
				return errors.New("durable write failed")
			})
			callback, cookie := beginLogin(t, login)
			if kind == "browser" {
				other, _ := randomAccessToken()
				cookie.Value = other
			}
			if kind == "expired" {
				login.now = func() time.Time { return time.Now().Add(externalAttemptLifetime) }
			}
			w := callbackLogin(login, callback, cookie)
			if w.Code != 303 || w.Header().Get("Location") != "/access?sso=failed" || w.Header().Get("Cache-Control") != "no-store" || w.Header().Get("Referrer-Policy") != "no-referrer" {
				t.Fatal("unsafe failure response")
			}
			if kind != "local" && commits != 0 {
				t.Fatal("failure admitted user")
			}
			if kind == "local" && commits != 1 {
				t.Fatal("missing durable admission")
			}
			if kind == "local" || kind == "remote" {
				callbackLogin(login, callback, cookie)
				if provider.calls.Load() != 1 {
					t.Fatal("failed exchange replayed")
				}
			}
		})
	}
}

func TestExternalLoginOriginAndPendingLimit(t *testing.T) {
	provider := &loginProviderStub{}
	login, _ := newExternalLogin(provider, "https://teamx.example", func(context.Context, http.ResponseWriter, authn.Identity) error { return nil })
	w := httptest.NewRecorder()
	login.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "https://teamx.example"+externalLoginPath, nil))
	if w.Code != 403 {
		t.Fatal("missing CSRF check")
	}
	for range 60 {
		beginLogin(t, login)
	}
	r := httptest.NewRequest(http.MethodPost, "https://teamx.example"+externalLoginPath, nil)
	r.Header.Set("Origin", "https://teamx.example")
	w = httptest.NewRecorder()
	login.ServeHTTP(w, r)
	if w.Code != 429 {
		t.Fatal("pending attempts unbounded")
	}
	if provider.starts.Load() != 60 {
		t.Fatal("rate-limited start allocated provider proof state")
	}
}

func TestExternalLoginAllowsOnlyLiteralLocalHTTP(t *testing.T) {
	admit := func(context.Context, http.ResponseWriter, authn.Identity) error { return nil }
	for _, origin := range []string{"http://127.0.0.1:18088", "http://[::1]:18088"} {
		login, err := newExternalLogin(&loginProviderStub{}, origin, admit)
		if err != nil {
			t.Fatal(err)
		}
		cookie := login.cookie("browser", 300)
		if cookie.Secure || cookie.Name != externalLocalAttemptCookie || !cookie.HttpOnly {
			t.Fatal("incorrect loopback cookie")
		}
	}
	for _, origin := range []string{"http://192.168.1.2:18088", "http://example.com", "http://localhost:18088", "http://127.0.0.1.attacker.example"} {
		if _, err := newExternalLogin(&loginProviderStub{}, origin, admit); err == nil {
			t.Fatalf("accepted non-literal HTTP loopback %s", origin)
		}
	}
}
