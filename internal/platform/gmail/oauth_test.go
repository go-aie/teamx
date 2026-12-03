package gmail

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-jose/go-jose/v4"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func reply(v any) *http.Response {
	b, _ := json.Marshal(v)
	return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(b)))}
}
func testApp() registry.OAuthApplication {
	return registry.OAuthApplication{Provider: "gmail", Origin: Origin, ClientType: "desktop", ClientID: "test.apps.googleusercontent.com", ClientSecret: "test-secret", Scopes: Scopes}
}
func TestDesktopOAuthPKCEIdentityAndCallbackFences(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"", "nonce", "issuer", "audience", "azp", "expired", "email", "signature"} {
		t.Run("identity-"+bad, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			var nonce, redirect, challenge string
			exchanges := 0
			transport := transportFunc(func(r *http.Request) (*http.Response, error) {
				switch r.URL.String() {
				case keysEndpoint:
					return reply(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "test", Algorithm: "RS256", Use: "sig"}}}), nil
				case tokenEndpoint:
					exchanges++
					_ = r.ParseForm()
					v := r.Form.Get("code_verifier")
					if v == "" || r.Form.Get("redirect_uri") != redirect || r.Form.Get("code") != "accepted-code" {
						t.Error("incorrect code exchange")
					}
					// S256 proof is checked independently from the authorization URL.
					sum := sha256Sum(v)
					if sum != challenge {
						t.Error("incorrect PKCE challenge")
					}
					claims := map[string]any{"iss": issuer, "aud": testApp().ClientID, "sub": "opaque-sub-000abc", "exp": time.Now().Add(time.Hour).Unix(), "iat": time.Now().Unix(), "nonce": nonce, "email": "person@example.com", "email_verified": true}
					switch bad {
					case "nonce":
						claims["nonce"] = "wrong"
					case "issuer":
						claims["iss"] = "https://other.invalid"
					case "audience":
						claims["aud"] = "other"
					case "azp":
						claims["azp"] = "other"
					case "expired":
						claims["exp"] = time.Now().Add(-time.Hour).Unix()
					case "email":
						claims["email_verified"] = false
					}
					signerKey := key
					if bad == "signature" {
						signerKey, _ = rsa.GenerateKey(rand.Reader, 2048)
					}
					signer, _ := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: signerKey}, (&jose.SignerOptions{}).WithHeader("kid", "test"))
					b, _ := json.Marshal(claims)
					signed, _ := signer.Sign(b)
					jwt, _ := signed.CompactSerialize()
					return reply(map[string]any{"access_token": "test-access", "refresh_token": "test-refresh", "expires_in": 3600, "token_type": "Bearer", "scope": strings.Join(Scopes, " "), "id_token": jwt}), nil
				case Origin + "/gmail/v1/users/me/profile?fields=emailAddress":
					return reply(map[string]string{"emailAddress": "person@example.com"}), nil
				default:
					t.Errorf("unexpected endpoint %s", r.URL)
					return nil, context.Canceled
				}
			})
			session, e := Begin(ctx, testApp(), transport, "")
			if e != nil {
				t.Fatal(e)
			}
			auth, _ := url.Parse(session.URL)
			q := auth.Query()
			nonce = q.Get("nonce")
			redirect = q.Get("redirect_uri")
			challenge = q.Get("code_challenge")
			if q.Get("state") == "" || nonce == "" || q.Get("code_challenge_method") != "S256" {
				t.Fatal("incomplete authorization proof")
			}
			done := make(chan error, 1)
			go func() {
				v, tokens, e := session.Wait()
				if bad == "" && e == nil && (v.Account.ID.Value != "opaque-sub-000abc" || tokens.RefreshToken.Reveal() != "test-refresh") {
					t.Error("identity/token mismatch")
				}
				done <- e
			}()
			wrong, e := http.Get(redirect + "?state=wrong&code=ignored")
			if e != nil {
				t.Fatal(e)
			}
			wrong.Body.Close()
			if wrong.StatusCode != 400 {
				t.Fatal("bad state accepted")
			}
			res, e := http.Get(redirect + "?state=" + url.QueryEscape(q.Get("state")) + "&code=accepted-code")
			if e != nil {
				t.Fatal(e)
			}
			res.Body.Close()
			e = <-done
			if (e == nil) != (bad == "") {
				t.Fatalf("bad=%s error=%v", bad, e)
			}
			if exchanges != 1 {
				t.Fatal("code exchanged more than once")
			}
		})
	}
}
func TestRefreshRetainsTokenAndRequiresActualScopes(t *testing.T) {
	for _, scope := range []string{"", strings.Join(Scopes, " "), "openid"} {
		tokens, e := Refresh(t.Context(), testApp(), platform.NewSecret("old-refresh"), Scopes, transportFunc(func(*http.Request) (*http.Response, error) {
			return reply(map[string]any{"access_token": "fresh-access", "expires_in": 3600, "token_type": "Bearer", "scope": scope}), nil
		}))
		if scope == "openid" {
			if e == nil {
				t.Fatal("partial grant accepted")
			}
			continue
		}
		if e != nil || tokens.RefreshToken.Reveal() != "old-refresh" {
			t.Fatal("refresh token lost", e)
		}
	}
}

func sha256Sum(s string) string {
	sum := sha256.Sum256([]byte(s))
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

func TestGrantedScopesPreserveGoogleCombinedGrantsAndAliases(t *testing.T) {
	actual := []string{"email", ReadScope, "https://www.googleapis.com/auth/userinfo.profile", "openid"}
	actual, _ = platform.NormalizeScopes(actual)
	material, e := tokens(tokenResponse{Access: "access", Refresh: "refresh", Expires: 3600, Type: "Bearer", Scope: strings.Join(actual, " ")}, platform.Secret{}, nil)
	if e != nil || !slices.Equal(material.Scopes, actual) {
		t.Fatal("actual combined grant was discarded", e)
	}
	if ValidGrantedScopes([]string{"email", "openid"}) {
		t.Fatal("missing Gmail scope accepted")
	}
}
