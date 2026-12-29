package room

import (
	"context"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/authn"
)

// The immutable account name is also the administrator's create retry key.
// All subsequent changes address UserID.
var localName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

func validLocalName(name string) bool { return localName.MatchString(name) }

func localDigest(hash [32]byte) string {
	return base64.RawURLEncoding.EncodeToString(hash[:])
}

func (u *hostedUsers) createLocal(name, digest string) (externalUser, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.failed {
		return externalUser{}, ErrCommitUnknown
	}
	if !validLocalName(name) {
		return externalUser{}, ErrRequest
	}
	source := [2]string{"local", u.saved.InstallationID}
	if u.saved.Source != ([2]string{}) && u.saved.Source != source {
		return externalUser{}, ErrIdentity
	}
	for _, entry := range u.saved.Users {
		if entry.Identity.Subject == name {
			return externalUser{}, ErrConflict
		}
	}
	return u.addLocked(authn.Identity{Provider: source[0], Authority: source[1], Subject: name, DisplayName: name}, digest)
}

func (u *hostedUsers) authenticateLocal(input localLogin) (externalUser, error) {
	u.mu.Lock()
	if u.failed {
		u.mu.Unlock()
		return externalUser{}, ErrCommitUnknown
	}
	var candidate externalUser
	token := localDigest(tokenDigest(input.Token))
	for _, entry := range u.saved.Users {
		if entry.Identity.Provider != "local" || entry.Status != "active" {
			continue
		}
		if input.Name != "" {
			if entry.Identity.Subject == input.Name {
				candidate = entry
				break
			}
		} else if input.Token != "" && subtle.ConstantTimeCompare([]byte(token), []byte(entry.CredentialDigest)) == 1 {
			u.mu.Unlock()
			return entry, nil
		}
	}
	u.mu.Unlock()
	if input.Name != "" {
		// Do the same work for unknown, disabled and initial-password accounts.
		salt := passwordSalt(candidate.CredentialDigest)
		initial := salt == nil
		if initial {
			salt = make([]byte, 16)
		}
		digest := passwordDigest(input.Password, salt)
		if initial {
			digest = localDigest(tokenDigest(input.Password))
		}
		if subtle.ConstantTimeCompare([]byte(digest), []byte(candidate.CredentialDigest)) == 1 {
			return candidate, nil
		}
	}
	return externalUser{}, ErrIdentity
}

func (a *serverAccess) localAccounts() bool {
	return a.users != nil && a.config.Deployment.Authentication.local()
}

func (a *serverAccess) loginLocal(w http.ResponseWriter, r *http.Request) {
	var input localLogin
	if !readLocalInput(w, r, &input) {
		return
	}
	if input.Token != "" && (input.Name != "" || input.Password != "") {
		accessError(w, 400, "invalid_request")
		return
	}
	entry, ok := a.verifyLocal(w, r, input, false)
	if !ok {
		return
	}
	if a.spaces == nil {
		accessError(w, 503, "login_unavailable")
		return
	}
	// Never hold the session lock while entering the Space directory. Check the
	// same version both before publication and at the final session commit.
	s := a.spaces
	subject := userSubject{entry.ID, entry.AuthVersion}
	s.mu.Lock()
	if s.closing || r.Context().Err() != nil || a.authorizeSubject(subject) != nil {
		s.mu.Unlock()
		accessError(w, 403, "login_unavailable")
		return
	}
	err := s.publishDefaultSpaceLocked(entry)
	s.mu.Unlock()
	if err != nil {
		writeAPIError(w, err)
		return
	}
	age, err := a.config.Deployment.Authentication.sessionMaxAge()
	if err != nil {
		accessError(w, 503, "login_unavailable")
		return
	}
	if err := a.issueHostedSession(w, subject, age, time.Time{}); err != nil {
		writeAuthenticationError(w, err)
		return
	}
	a.writeSubjectSession(w, subject)
}

// adminMu serializes credential changes with disable, enable and Space reset.
// A runtime carries an immutable authentication version. Reopen only active
// Spaces after their previous owners have completely stopped.
func (s *spaceServer) restartUserSpaces(ctx context.Context, id string) error {
	s.mu.Lock()
	records := append([]SpaceRecord(nil), s.directory.Spaces...)
	s.mu.Unlock()
	var result error
	for _, record := range records {
		if record.OwnerUserID != id || record.Status != "active" || record.resetting() {
			continue
		}
		s.mu.Lock()
		entry := s.entries[record.ID]
		s.mu.Unlock()
		if entry == nil {
			continue
		}
		if err := s.settleSpace(ctx, entry); err != nil {
			result = errors.Join(result, err)
			continue
		}
		s.mu.Lock()
		for _, current := range s.directory.Spaces {
			if current.ID == record.ID && current.Status == "active" && !current.resetting() && s.entries[current.ID] == entry && !s.closing {
				delete(s.entries, current.ID)
				s.startLocked(current, nil, spaceAddress(strings.TrimPrefix(s.access.internal, "http://")))
				break
			}
		}
		s.mu.Unlock()
	}
	return result
}

var errCredentialSettlement = errors.New("credential changed but previous runtime has not settled")

type localCredential struct {
	User
	Name  string `json:"name"`
	Token string `json:"token"`
}

// Called with adminMu held. No credential leaves this operation on failure.
// The list operation can reconcile an unknown outcome by name and auth_version.
func (s *spaceServer) issueLocalCredential(ctx context.Context, input userManagementInput) (localCredential, error) {
	if !s.access.localAccounts() {
		return localCredential{}, ErrIdentity
	}
	token, err := randomAccessToken()
	if err != nil {
		return localCredential{}, err
	}
	digest := localDigest(tokenDigest(token))
	var entry externalUser
	switch {
	case input.Action == "create" && input.UserID == "" && input.Status == "":
		entry, err = s.access.users.createLocal(input.Name, digest)
	case input.Action == "reset" && validOperatorID(input.UserID) && input.Name == "" && input.Status == "":
		entry, err = s.replaceLocalCredential(ctx, input.UserID, digest)
	default:
		return localCredential{}, ErrRequest
	}
	if err != nil {
		return localCredential{}, err
	}
	return localCredential{User: entry.User, Name: entry.Identity.Subject, Token: token}, nil
}

// Caller holds adminMu for both administrator resets and self-service changes.
func (s *spaceServer) replaceLocalCredential(ctx context.Context, id, digest string) (externalUser, error) {
	entry, err := s.access.users.changeAuthentication(id, "", digest)
	if err == nil || errors.Is(err, ErrCommitUnknown) {
		s.fenceUser(id)
	}
	if err == nil && entry.Status == "active" {
		ctx, cancel := context.WithTimeout(ctx, serviceShutdownTimeout)
		defer cancel()
		if err := s.restartUserSpaces(ctx, entry.ID); err != nil {
			return entry, errCredentialSettlement
		}
	}
	return entry, err
}
