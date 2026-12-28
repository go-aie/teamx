package room

import (
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/web"
)

const webAdminCookie = "__Secure-teamx-web-admin"

// Admin sessions never enter the business session store and carry no UserID.
type webAdminSessions struct {
	loginThrottle
	expires map[[32]byte]time.Time
}

// Only dispatched by the loopback deployment endpoint. Initialization cannot
// overwrite an existing credential, even when the original receipt was lost.
func (a *serverAccess) issueWebAdminToken(w http.ResponseWriter, r *http.Request) {
	if !a.localAccounts() {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	token, err := randomAccessToken()
	if err != nil {
		writeAPIError(w, err)
		return
	}
	a.spaces.adminMu.Lock()
	err = a.users.setWebAdmin(localDigest(tokenDigest(token)), r.URL.Path == "/v1/deployment/web-admin/init")
	a.spaces.adminMu.Unlock()
	if err != nil {
		writeAPIError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = writeJSON(w, map[string]string{"token": token})
}

func (u *hostedUsers) setWebAdmin(digest string, initialize bool) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.failed {
		return ErrCommitUnknown
	}
	initialized := u.saved.WebAdminDigest != ""
	if initialize == initialized {
		return ErrConflict
	}
	next := u.saved
	next.Source = [2]string{"local", next.InstallationID}
	next.WebAdminDigest = digest
	err := u.saveLocked(next)
	if err == nil || errors.Is(err, ErrCommitUnknown) {
		u.webAdmin = webAdminSessions{}
	}
	return err
}

func webAdminRoute(path string) bool {
	return path == "/admin" || strings.HasPrefix(path, "/admin/") || path == "/ui/admin.mjs" || path == "/ui/admin.css"
}

func (a *serverAccess) serveWebAdmin(w http.ResponseWriter, r *http.Request, origin string) {
	if !a.localAccounts() || a.spaces == nil {
		http.NotFound(w, r)
		return
	}
	if origin != a.public || !strings.HasPrefix(origin, "https://") || r.Header.Get("Authorization") != "" ||
		r.Method == http.MethodPost && r.Header.Get("Origin") != origin {
		accessError(w, 403, "forbidden")
		return
	}
	switch r.URL.Path {
	case "/admin", "/ui/admin.mjs", "/ui/admin.css":
		web.Serve(w, r)
		return
	case "/admin/login":
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if hash, ok := readLoginToken(w, r); ok {
			a.loginWebAdmin(w, hash)
		}
		return
	case "/admin/logout", "/admin/users":
	default:
		http.NotFound(w, r)
		return
	}

	cookie, err := r.Cookie(webAdminCookie)
	if err != nil {
		accessError(w, 401, "unauthorized")
		return
	}
	key := tokenDigest(cookie.Value)
	u := a.users
	authorized := func() bool {
		u.mu.Lock()
		defer u.mu.Unlock()
		return a.now().Before(u.webAdmin.expires[key])
	}
	if !authorized() {
		accessError(w, 401, "unauthorized")
		return
	}
	if r.URL.Path == "/admin/users" {
		a.serveManagedUsers(w, r, authorized)
		return
	}
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	a.spaces.adminMu.Lock()
	u.mu.Lock()
	delete(u.webAdmin.expires, key)
	u.mu.Unlock()
	a.spaces.adminMu.Unlock()
	setWebAdminCookie(w, "", -1)
	w.WriteHeader(http.StatusNoContent)
}

func setWebAdminCookie(w http.ResponseWriter, value string, age int) {
	http.SetCookie(w, &http.Cookie{Name: webAdminCookie, Value: value, Path: "/admin", MaxAge: age,
		Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
}

func (a *serverAccess) loginWebAdmin(w http.ResponseWriter, hash [32]byte) {
	age, err := a.config.Deployment.Authentication.sessionMaxAge()
	if err != nil {
		accessError(w, 503, "login_unavailable")
		return
	}
	age = min(age, time.Hour)
	token, err := randomAccessToken()
	if err != nil {
		accessError(w, 503, "login_unavailable")
		return
	}
	u := a.users
	u.mu.Lock()
	defer u.mu.Unlock()
	sessions := &u.webAdmin
	now := a.now()
	if u.failed {
		accessError(w, 503, "login_unavailable")
		return
	}
	if now.Before(sessions.retryAfter) {
		accessError(w, 429, "login_rate_limited")
		return
	}
	if subtle.ConstantTimeCompare([]byte(localDigest(hash)), []byte(u.saved.WebAdminDigest)) != 1 {
		sessions.failedLogin(now)
		accessError(w, 401, "unauthorized")
		return
	}
	sessions.attempts = 0
	if sessions.expires == nil {
		sessions.expires = make(map[[32]byte]time.Time)
	}
	var oldest [32]byte
	var earliest time.Time
	for k, expiry := range sessions.expires {
		if !now.Before(expiry) {
			delete(sessions.expires, k)
		} else if earliest.IsZero() || expiry.Before(earliest) {
			oldest, earliest = k, expiry
		}
	}
	if len(sessions.expires) >= maxUserSessions {
		delete(sessions.expires, oldest)
	}
	sessions.expires[tokenDigest(token)] = now.Add(age)
	setWebAdminCookie(w, token, int(age.Seconds()))
	w.WriteHeader(http.StatusNoContent)
}
