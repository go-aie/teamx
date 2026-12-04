package room

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-aie/teamx/internal/app/platforms"
)

func (m *roomManager) canonicalBrowserAuthorizationLocked(provider string, r *http.Request) bool {
	if m.config.access != nil {
		origin, ok := m.config.access.requestOrigin(r)
		return ok && origin == m.config.access.public
	}
	redirect, err := m.sourceRedirectLocked(provider)
	if err != nil {
		return false
	}
	u, _ := url.Parse(redirect)
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return r.Host == u.Host && scheme == u.Scheme
}
func browserAuthorizationCookies(r *http.Request, prefix string) map[string]string {
	cookies := map[string]string{}
	for _, cookie := range r.Cookies() {
		if strings.HasPrefix(cookie.Name, prefix) {
			cookies[cookie.Name] = cookie.Value
		}
	}
	return cookies
}
func writeBrowserAuthorizationResponse(w http.ResponseWriter, r *http.Request, result platforms.BrowserAuthorizationResponse) {
	if result.Cookie != nil {
		http.SetCookie(w, result.Cookie)
	}
	if result.Location != "" {
		http.Redirect(w, r, result.Location, http.StatusSeeOther)
		return
	}
	if result.HTML != "" {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'; base-uri 'none'")
		_, _ = io.WriteString(w, result.HTML)
		return
	}
	_ = json.NewEncoder(w).Encode(result.View)
}
func (m *roomManager) serveBrowserAuthorization(w http.ResponseWriter, r *http.Request, provider, action string) {
	declaration := m.connectionProviders[provider].BrowserAuthorization
	runtime := m.connectionProviders[provider].Runtime.BrowserAuthorization
	if declaration == nil || runtime == nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if action == "callback" || action == "complete" {
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
	} else if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var request platforms.BrowserAuthorizationRequest
	if action != "callback" && action != "complete" {
		raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<10))
		if err != nil {
			writeAPIError(w, ErrRequest)
			return
		}
		request, err = declaration.Decode(raw)
		if err != nil {
			writeAPIError(w, managedPlatformError(err))
			return
		}
	}
	m.mu.Lock()
	canonical := m.canonicalBrowserAuthorizationLocked(provider, r)
	var err error
	if action != "callback" && action != "complete" {
		if request.ServiceEpoch != m.epoch || request.Caller.Kind != "human" || !validText(request.Caller.ID) || request.Caller.MembershipID != "" {
			err = ErrIdentity
		}
		if err == nil && !canonical {
			err = ErrIdentity
		}
		if err == nil && m.closing {
			err = ErrClosing
		}
	}
	host := m.browserAuthorizationHost(provider, request.Caller, canonical, "", requestInstallationID(r))
	m.mu.Unlock()
	if err != nil {
		writeAPIError(w, err)
		return
	}
	result, err := runtime.Run(r.Context(), host, platforms.BrowserAuthorizationCall{Action: action, Query: r.URL.RawQuery, Native: request.Native, Cookies: browserAuthorizationCookies(r, declaration.CookiePrefix)})
	if err != nil {
		writeAPIError(w, managedPlatformError(browserAuthorizationError(err)))
		return
	}
	writeBrowserAuthorizationResponse(w, r, result)
}

func (m *roomManager) sourceConnectGrantLocked(operationID string) *oauthAuthorizationGrant {
	for _, run := range m.authenticationRuns {
		if g := run.authorization; g != nil && g.operationID == operationID {
			return g
		}
	}
	return nil
}

func browserAuthorizationError(err error) error {
	var failure *platforms.BrowserAuthorizationFailure
	if errors.As(err, &failure) {
		return &requestDiagnostic{cause: failure.Cause, Field: failure.Field, Message: failure.Message, Hint: failure.Hint}
	}
	return err
}

func selectedBrowserConnectPath(catalog *platforms.Catalog, path string) bool {
	for _, d := range catalog.Definitions() {
		if d.Connection != nil && d.Connection.BrowserAuthorization != nil && path == d.Connection.BrowserAuthorization.Prefix+"connect" {
			return true
		}
	}
	return false
}
