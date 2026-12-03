package gmail

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/go-aie/teamx/internal/platform"

	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

const authorizeEndpoint = "https://accounts.google.com/o/oauth2/v2/auth"
const tokenEndpoint = "https://oauth2.googleapis.com/token"
const issuer = "https://accounts.google.com"
const keysEndpoint = "https://www.googleapis.com/oauth2/v3/certs"

func ParseApplication(raw json.RawMessage) (platform.OAuthApplication, error) {
	var doc struct {
		Installed *struct {
			ClientID     string `json:"client_id"`
			ClientSecret string `json:"client_secret"`
			AuthURI      string `json:"auth_uri"`
			TokenURI     string `json:"token_uri"`
		} `json:"installed"`
	}
	if len(raw) > 32<<10 || json.Unmarshal(raw, &doc) != nil || doc.Installed == nil {
		return platform.OAuthApplication{}, failure("desktop_client_required")
	}
	c := doc.Installed
	if c.AuthURI != "https://accounts.google.com/o/oauth2/auth" && c.AuthURI != authorizeEndpoint || c.TokenURI != tokenEndpoint {
		return platform.OAuthApplication{}, failure("application_rejected")
	}
	a := platform.OAuthApplication{Provider: "gmail", ClientType: "desktop", Origin: Origin, ClientID: c.ClientID, ClientSecret: c.ClientSecret, Scopes: slices.Clone(Scopes)}
	if !ValidApplication(a) {
		return platform.OAuthApplication{}, failure("application_rejected")
	}
	return a, nil
}
func ValidApplication(a platform.OAuthApplication) bool {
	return a.Provider == "gmail" && a.ClientType == "desktop" && a.Source == "" && a.OwnerID == 0 && a.Origin == Origin && a.RedirectURI == "" && platform.ValidCredential(a.ClientID) && strings.HasSuffix(a.ClientID, ".apps.googleusercontent.com") && platform.ValidCredential(a.ClientSecret) && slices.Equal(a.Scopes, Scopes)
}
func random() (string, error) {
	var b [32]byte
	_, e := rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:]), e
}

type tokenResponse struct {
	Access  string `json:"access_token"`
	Refresh string `json:"refresh_token"`
	ID      string `json:"id_token"`
	Expires int64  `json:"expires_in"`
	Scope   string `json:"scope"`
	Type    string `json:"token_type"`
}

func tokens(r tokenResponse, prior platform.Secret, scope []string) (platform.OAuthTokens, error) {
	if !strings.EqualFold(r.Type, "Bearer") || !platform.ValidCredential(r.Access) || r.Expires < 60 || r.Expires > 86400 {
		return platform.OAuthTokens{}, failure("invalid_response")
	}
	granted := scope
	if r.Scope != "" {
		var ok bool
		granted, ok = platform.NormalizeScopes(strings.Fields(r.Scope))
		if !ok {
			return platform.OAuthTokens{}, failure("invalid_response")
		}
	}
	if !ValidGrantedScopes(granted) {
		return platform.OAuthTokens{}, failure("permission_denied")
	}
	refresh := r.Refresh
	if refresh == "" {
		refresh = prior.Reveal()
	}
	if !platform.ValidCredential(refresh) {
		return platform.OAuthTokens{}, failure("reauthorization_required")
	}
	return platform.OAuthTokens{AccessToken: platform.NewSecret(r.Access), RefreshToken: platform.NewSecret(refresh), ExpiresAt: time.Now().Add(time.Duration(r.Expires) * time.Second), Scopes: slices.Clone(granted)}, nil
}
func Refresh(ctx context.Context, a platform.OAuthApplication, refresh platform.Secret, scopes []string, t http.RoundTripper) (platform.OAuthTokens, error) {
	if !ValidApplication(a) || !ValidGrantedScopes(scopes) {
		return platform.OAuthTokens{}, failure("application_rejected")
	}
	q := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {refresh.Reveal()}, "client_id": {a.ClientID}, "client_secret": {a.ClientSecret}}
	var r tokenResponse
	if e := request(ctx, t, "POST", tokenEndpoint, strings.NewReader(q.Encode()), platform.Secret{}, &r); e != nil {
		return platform.OAuthTokens{}, e
	}
	return tokens(r, refresh, scopes)
}
func RefreshOutcome(err error) string {
	if err == nil {
		return "active"
	}
	switch Diagnostic(err) {
	case "reauthorization_required", "permission_denied", "application_rejected", "identity_mismatch":
		return "reauthorization_required"
	}
	return "retry"
}

// verifyID uses a fixed trusted JWKS URL and the library's signature, issuer,
// audience and expiry validation. Neither discovery nor JWT fields choose URLs.
func verifyID(ctx context.Context, t http.RoundTripper, a platform.OAuthApplication, raw, nonce string) (string, string, error) {
	ctx = oidc.ClientContext(ctx, client(t))
	verifier := oidc.NewVerifier(issuer, oidc.NewRemoteKeySet(ctx, keysEndpoint), &oidc.Config{ClientID: a.ClientID, SupportedSigningAlgs: []string{"RS256"}})
	id, err := verifier.Verify(ctx, raw)
	if err != nil {
		return "", "", failure("invalid_identity")
	}
	var c struct {
		Nonce           string `json:"nonce"`
		Email           string `json:"email"`
		Verified        bool   `json:"email_verified"`
		AuthorizedParty string `json:"azp"`
	}
	if id.Claims(&c) != nil || subtle.ConstantTimeCompare([]byte(c.Nonce), []byte(nonce)) != 1 || !ValidSubject(platform.ExternalID{Namespace: "google:sub", Value: id.Subject}) || !c.Verified || !validEmail(c.Email) || c.AuthorizedParty != "" && c.AuthorizedParty != a.ClientID || len(id.Audience) > 1 && c.AuthorizedParty != a.ClientID {
		return "", "", failure("invalid_identity")
	}
	return id.Subject, c.Email, nil
}

func Begin(ctx context.Context, a platform.OAuthApplication, t http.RoundTripper, returnURL string) (platform.AuthorizationSession, error) {
	if err := ctx.Err(); err != nil {
		return platform.AuthorizationSession{}, err
	}
	if !ValidApplication(a) {
		return platform.AuthorizationSession{}, failure("application_rejected")
	}
	state, e := random()
	if e != nil {
		return platform.AuthorizationSession{}, e
	}
	nonce, e := random()
	if e != nil {
		return platform.AuthorizationSession{}, e
	}
	verifier, e := random()
	if e != nil {
		return platform.AuthorizationSession{}, e
	}
	listener, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return platform.AuthorizationSession{}, failure("callback_unavailable")
	}
	redirect := "http://" + listener.Addr().String() + "/oauth/callback"
	challenge := sha256.Sum256([]byte(verifier))
	q := url.Values{"client_id": {a.ClientID}, "redirect_uri": {redirect}, "response_type": {"code"}, "scope": {strings.Join(Scopes, " ")}, "access_type": {"offline"}, "prompt": {"consent select_account"}, "state": {state}, "nonce": {nonce}, "code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"}}
	codes := make(chan string, 1)
	var once sync.Once
	srv := &http.Server{ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 3 * time.Second, WriteTimeout: 5 * time.Second, MaxHeaderBytes: 8 << 10}
	srv.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'")
		values, err := url.ParseQuery(r.URL.RawQuery)
		if r.Method != "GET" || r.URL.Path != "/oauth/callback" || r.Host != listener.Addr().String() || len(r.URL.RawQuery) > 16<<10 || err != nil || len(values["state"]) != 1 || subtle.ConstantTimeCompare([]byte(values.Get("state")), []byte(state)) != 1 {
			http.Error(w, "Invalid authorization callback", 400)
			return
		}
		accepted := false
		once.Do(func() {
			accepted = true
			code := values.Get("code")
			if len(values["code"]) != 1 || code == "" || len(code) > 8192 || values.Get("error") != "" {
				code = ""
			}
			codes <- code
		})
		if !accepted {
			http.Error(w, "Authorization callback expired", 410)
			return
		}
		if returnURL != "" {
			http.Redirect(w, r, returnURL, http.StatusSeeOther)
		} else {
			_, _ = w.Write([]byte("Authorization received. Return to TeamX."))
		}
	})
	served := make(chan struct{})
	go func() { _ = srv.Serve(listener); close(served) }()
	return platform.AuthorizationSession{URL: authorizeEndpoint + "?" + q.Encode(), Wait: func() (platform.Validation, platform.OAuthTokens, error) {
		defer func() {
			stop, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = srv.Shutdown(stop)
			_ = srv.Close()
			<-served
		}()
		var code string
		select {
		case <-ctx.Done():
			return platform.Validation{}, platform.OAuthTokens{}, ctx.Err()
		case code = <-codes:
		}
		if code == "" {
			return platform.Validation{}, platform.OAuthTokens{}, failure("authorization_denied")
		}
		data := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {redirect}, "client_id": {a.ClientID}, "client_secret": {a.ClientSecret}, "code_verifier": {verifier}}
		var response tokenResponse
		if err := request(ctx, t, "POST", tokenEndpoint, strings.NewReader(data.Encode()), platform.Secret{}, &response); err != nil {
			return platform.Validation{}, platform.OAuthTokens{}, err
		}
		material, err := tokens(response, platform.Secret{}, nil)
		if err != nil {
			return platform.Validation{}, platform.OAuthTokens{AccessToken: platform.NewSecret(response.Access)}, err
		}
		sub, email, err := verifyID(ctx, t, a, response.ID, nonce)
		if err != nil {
			return platform.Validation{}, material, err
		}
		actual, err := Profile(ctx, t, material.AccessToken)
		if err != nil {
			return platform.Validation{}, material, err
		}
		if !strings.EqualFold(actual, email) {
			return platform.Validation{}, material, failure("identity_mismatch")
		}
		identity := platform.AccountIdentity{Provider: "gmail", Instance: Origin, ID: platform.ExternalID{Namespace: "google:sub", Value: sub}}
		return platform.Validation{Status: "valid", CheckedAt: time.Now().UTC(), Username: actual, Account: identity}, material, nil
	}}, nil
}

// Google may return an existing combined grant or the OIDC shorthand aliases.
// Preserve the actual set. Supported TeamX operations remain independently
// limited to the selected reader; a broader grant enables no write capability.
func ValidGrantedScopes(scopes []string) bool {
	normalized, ok := platform.NormalizeScopes(scopes)
	if !ok || !slices.Equal(normalized, scopes) {
		return false
	}
	email := false
	openid := false
	read := false
	for _, scope := range scopes {
		switch scope {
		case "email", "https://www.googleapis.com/auth/userinfo.email":
			email = true
		case "openid":
			openid = true
		case ReadScope:
			read = true
		default:
			if scope != "profile" && !strings.HasPrefix(scope, "https://www.googleapis.com/auth/") {
				return false
			}
		}
	}
	return email && openid && read
}
