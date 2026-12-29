package room

import (
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
)

// Randomly issued credentials keep the original unprefixed digest. A chosen
// password always replaces it and can only be verified for a named account.
const passwordPrefix = "pbkdf2-sha256$600000$"

func passwordDigest(password string, salt []byte) string {
	key, err := pbkdf2.Key(sha256.New, password, salt, 600000, 32)
	if err != nil {
		panic(err)
	} // SHA-256 and a fixed, valid output length.
	return passwordPrefix + base64.RawURLEncoding.EncodeToString(salt) + "$" + localDigest([32]byte(key))
}

func passwordSalt(digest string) []byte {
	rest, ok := strings.CutPrefix(digest, passwordPrefix)
	salt, key, found := strings.Cut(rest, "$")
	if !ok || !found || !validAccessToken(key) {
		return nil
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(salt)
	if err != nil || len(raw) != 16 || len(salt) != 22 {
		return nil
	}
	return raw
}

type localLogin struct {
	Name     string `json:"name"`
	Password string `json:"password"`
	Token    string `json:"token"`
}

func readLocalInput(w http.ResponseWriter, r *http.Request, input any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(input) != nil || dec.Decode(new(any)) != io.EOF {
		accessError(w, 400, "invalid_request")
		return false
	}
	return true
}

// Serialize expensive checks with the login throttle, outside the session
// and user locks. The caller rechecks the version before committing.
func (a *serverAccess) verifyLocal(w http.ResponseWriter, r *http.Request, input localLogin, changing bool) (externalUser, bool) {
	a.localLoginMu.Lock()
	defer a.localLoginMu.Unlock()
	if r.Context().Err() != nil {
		return externalUser{}, false
	}
	a.mu.Lock()
	limited := a.now().Before(a.retryAfter)
	a.mu.Unlock()
	if limited {
		accessError(w, 429, "login_rate_limited")
		return externalUser{}, false
	}
	entry, err := a.users.authenticateLocal(input)
	if errors.Is(err, ErrIdentity) {
		a.mu.Lock()
		a.failedLogin(a.now())
		a.mu.Unlock()
		if changing {
			accessError(w, 403, "incorrect_password")
		} else {
			accessError(w, 401, "unauthorized")
		}
		return externalUser{}, false
	}
	if err != nil {
		accessError(w, 503, "login_unavailable")
		return externalUser{}, false
	}
	return entry, true
}

func (a *serverAccess) changeLocalPassword(w http.ResponseWriter, r *http.Request, subject userSubject) {
	var input struct {
		UserID   string `json:"user_id"`
		Current  string `json:"current_password"`
		Password string `json:"new_password"`
	}
	if !readLocalInput(w, r, &input) {
		return
	}
	owner, ok := a.users.user(subject.UserID)
	if !ok || input.UserID != subject.UserID {
		accessError(w, 403, "identity_mismatch")
		return
	}
	if message := newAdminPasswordError(input.Password); message != "" {
		writeAPIError(w, &requestDiagnostic{cause: ErrRequest, Message: message})
		return
	}
	if input.Password == input.Current {
		accessError(w, 400, "password_unchanged")
		return
	}
	entry, ok := a.verifyLocal(w, r, localLogin{Name: owner.Identity.Subject, Password: input.Current}, true)
	if !ok {
		return
	}
	var salt [16]byte
	rand.Read(salt[:])
	digest := passwordDigest(input.Password, salt[:])
	s := a.spaces
	s.adminMu.Lock()
	defer s.adminMu.Unlock()
	if current, valid := a.browserSubject(r); !valid || current != subject || entry.ID != subject.UserID || entry.AuthVersion != subject.AuthVersion {
		accessError(w, 401, "login_required")
		return
	}
	if r.Context().Err() != nil {
		return
	}
	// Revoking this browser's event stream can navigate it away and cancel
	// the POST. Once committed, settlement belongs to the server.
	_, err := s.replaceLocalCredential(s.ctx, subject.UserID, digest)
	if err != nil && !errors.Is(err, errCredentialSettlement) {
		writeAPIError(w, err)
		return
	}
	http.SetCookie(w, a.cookie("", -1))
	if err != nil {
		accessError(w, 503, "credential_changed_settlement_pending")
		return
	}
	_ = writeJSON(w, map[string]bool{"changed": true})
}
