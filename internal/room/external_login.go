package room

import (
	"context"
	"crypto/sha256"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/go-aie/teamx/internal/authn"
)

const externalLoginPath = "/v1/access/sso/login"
const externalCallbackPath = "/v1/access/sso/callback"
const externalAttemptCookie = "__Host-teamx-login-attempt"
const externalLocalAttemptCookie = "teamx-local-login-attempt"
const externalAttemptLifetime = 5 * time.Minute

// The host owns browser binding and atomic consumption. A provider cannot
// choose a local user or issue a session. Pending attempts deliberately expire
// on restart; no provider token is persisted here.
type externalLogin struct {
	mu       sync.Mutex
	provider authn.Provider
	origin   string
	callback string
	now      func() time.Time
	attempts map[[32]byte]externalAttempt
	window   time.Time
	started  int
	// admit is the local user/session owner's commit boundary. Success must
	// only be returned after durable admission and session publication.
	admit          func(context.Context, http.ResponseWriter, authn.Identity) error
	admitRenewable func(context.Context, http.ResponseWriter, authn.Login, *http.Request) error
}

type externalAttempt struct {
	browser [32]byte
	expires time.Time
	share   bool
}

func newExternalLogin(provider authn.Provider, origin string, admit func(context.Context, http.ResponseWriter, authn.Identity) error) (*externalLogin, error) {
	u, err := url.Parse(origin)
	if err != nil || u.Scheme != "https" && !authn.LoopbackHTTP(u) || u.Host == "" || u.Path != "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || provider == nil || admit == nil {
		return nil, errors.New("external login requires a provider, durable admission and HTTPS or literal loopback origin")
	}
	return &externalLogin{provider: provider, origin: origin, callback: origin + externalCallbackPath, now: time.Now, attempts: map[[32]byte]externalAttempt{}, admit: admit}, nil
}

func (l *externalLogin) cookie(value string, age int) *http.Cookie {
	u, _ := url.Parse(l.origin)
	secure := !authn.LoopbackHTTP(u)
	name := externalAttemptCookie
	if !secure {
		name = externalLocalAttemptCookie
	}
	return &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: age, Secure: secure, HttpOnly: true, SameSite: http.SameSiteLaxMode}
}

// Keep a personal login in another tab independent of a sharing attempt.
func (l *externalLogin) attemptCookie(share bool, value string, age int) *http.Cookie {
	c := l.cookie(value, age)
	if share {
		c.Name += "-share"
	}
	return c
}

// ServeHTTP must run behind the deployment's existing trusted proxy/origin
// boundary. It handles only these two paths, before browser authentication.
func (l *externalLogin) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	switch r.URL.Path {
	case externalLoginPath:
		if r.Method != http.MethodPost || r.Header.Get("Origin") != l.origin {
			accessError(w, 403, "invalid_origin")
			return
		}
		share := r.URL.RawQuery == "return_to=share"
		if !share && r.URL.RawQuery != "" {
			accessError(w, 400, "invalid_request")
			return
		}
		state, err := randomAccessToken()
		if err != nil {
			accessError(w, 503, "login_unavailable")
			return
		}
		browser, err := randomAccessToken()
		if err != nil {
			accessError(w, 503, "login_unavailable")
			return
		}
		l.mu.Lock()
		now := l.now()
		if l.window.IsZero() || !now.Before(l.window.Add(time.Minute)) {
			l.window = now
			l.started = 0
		}
		for key, attempt := range l.attempts {
			if !now.Before(attempt.expires) {
				delete(l.attempts, key)
			}
		}
		if len(l.attempts) >= 128 || l.started >= 60 {
			l.mu.Unlock()
			accessError(w, 429, "login_rate_limited")
			return
		}
		l.started++
		l.attempts[sha256.Sum256([]byte(state))] = externalAttempt{browser: sha256.Sum256([]byte(browser)), expires: now.Add(externalAttemptLifetime), share: share}
		l.mu.Unlock()
		// Reserve the host attempt before a stateful provider allocates its PKCE
		// proof, so rate-limited starts cannot exhaust the provider's pending set.
		callback := l.callback + "?" + url.Values{"state": {state}}.Encode()
		login, err := l.provider.LoginURL(callback)
		if err != nil {
			l.mu.Lock()
			delete(l.attempts, sha256.Sum256([]byte(state)))
			l.mu.Unlock()
			accessError(w, 503, "login_unavailable")
			return
		}
		http.SetCookie(w, l.attemptCookie(share, browser, int(externalAttemptLifetime/time.Second)))
		// Navigate separately from the same-origin POST: browsers apply a
		// document's form-action CSP to the entire external redirect chain.
		if r.Header.Get("Accept") == "application/json" {
			_ = writeJSON(w, map[string]string{"login_url": login})
			return
		}
		http.Redirect(w, r, login, http.StatusSeeOther)
	case externalCallbackPath:
		// Every callback clears sensitive URL parameters, including failure. The
		// host's access page can render this fixed, non-sensitive error marker.
		failureCode := "failed"
		var verified *externalAttempt
		finish := func(ok bool) {
			target := "/access?sso=" + failureCode
			if ok {
				target = "/access?sso=ok"
			}
			if verified != nil {
				http.SetCookie(w, l.attemptCookie(verified.share, "", -1))
				if verified.share {
					target += "&return_to=share"
				}
			}
			http.Redirect(w, r, target, http.StatusSeeOther)
		}
		if r.Method != http.MethodGet || len(r.URL.RawQuery) > 24<<10 {
			finish(false)
			return
		}
		values, err := url.ParseQuery(r.URL.RawQuery)
		if err != nil || len(values["state"]) != 1 || !validAccessToken(values.Get("state")) {
			finish(false)
			return
		}
		key := sha256.Sum256([]byte(values.Get("state")))
		l.mu.Lock()
		attempt, exists := l.attempts[key]
		cookie, err := r.Cookie(l.attemptCookie(attempt.share, "", 0).Name)
		valid := exists && err == nil && validAccessToken(cookie.Value) && l.now().Before(attempt.expires) && attempt.browser == sha256.Sum256([]byte(cookie.Value))
		if valid {
			verified = &attempt
			delete(l.attempts, key)
		}
		l.mu.Unlock()
		if !valid {
			finish(false)
			return
		}
		// Only classify failures after the browser proof. Never log callback
		// parameters, provider response bodies or arbitrary error strings.
		reject := func(stage string, err error) {
			var failure *authn.Failure
			switch {
			case errors.Is(err, ErrIdentity):
				stage = "admission"
			case errors.As(err, &failure):
				stage = "grant"
			case errors.Is(err, errSessionCapacity):
				stage, failureCode = "session", "session_capacity_reached"
			case errors.Is(err, errSessionStorage):
				stage, failureCode = "session", "session_storage_unavailable"
			}
			slog.WarnContext(r.Context(), "external login failed", "stage", stage)
			finish(false)
		}
		if l.admitRenewable != nil {
			renewable, ok := l.provider.(authn.RenewableProvider)
			if !ok {
				finish(false)
				return
			}
			login, err := renewable.CompleteGrant(r.Context(), values)
			if err != nil {
				reject("provider", err)
				return
			}
			err = l.admitRenewable(r.Context(), w, login, r)
			if err != nil {
				reject("admission", err)
				return
			}
			finish(true)
			return
		}
		identity, err := l.provider.Complete(r.Context(), values)
		if err != nil || identity.Provider == "" || identity.Authority == "" || identity.Subject == "" {
			reject("provider", err)
			return
		}
		if err := l.admit(r.Context(), w, identity); err != nil {
			reject("admission", err)
			return
		}
		finish(true)
	default:
		http.NotFound(w, r)
	}
}
