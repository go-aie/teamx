package room

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/authn"
)

func requestGateway(s *spaceServer, cookie *http.Cookie, user string, runtime *SpaceRuntime) *httptest.ResponseRecorder {
	return hostedRequest(s, spaceRoute(runtime.SpaceID)+"/v1/setup/gateway", map[string]any{"caller": Caller{Kind: "human", ID: user}, "runtime_epoch": runtime.RuntimeEpoch}, cookie, "")
}

func enterAndPrepareGateway(t *testing.T, s *spaceServer, cookie *http.Cookie, id string) {
	t.Helper()
	enterDefaultSpace(t, s, cookie, id)
	runtime := waitSpaceState(t, s, id, "setup_required")
	if w := requestGateway(s, cookie, runtime.OwnerUserID, runtime); w.Code != 200 || strings.Contains(w.Body.String(), "gk_") {
		t.Fatal("personal Gateway setup failed or exposed key", w.Code)
	}
}

type oauthModelGatewayFixture struct {
	calls atomic.Int32
	fail  bool
	wait  func()
}

func (g *oauthModelGatewayFixture) GatewayAPIKey(_ context.Context, id authn.Identity, token string) (string, error) {
	g.calls.Add(1)
	if g.wait != nil {
		g.wait()
	}
	if g.fail || token != "access-"+id.Subject {
		return "", errors.New("personal key unavailable")
	}
	return "gk_quota-for-" + id.Subject, nil
}

func TestOpenCSGGatewayResumesExistingSetupAndKeepsOwnersIsolated(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "deployment-key-must-not-be-used")
	home := t.TempDir()
	c := externalAuthConfig{Provider: "opencsg", Issuer: "https://opencsg.example", ClientID: "teamx-client", AllowAllAuthenticated: true}
	p := newRenewableProviderFixture()
	s := hostedFixtureWithProvider(t, home, c, p)
	s.access.config.Deployment.Model = gatewayDefaultsForTest()
	first, alice, space := codeLogin(t, s, "alice")
	enterDefaultSpace(t, s, first, space)
	waitSpaceState(t, s, space, "setup_required")
	// Upgrade an existing IAM user and Space without changing their identity.
	gateway := &oauthModelGatewayFixture{}
	s.access.gateway = gateway
	second, again, same := codeLogin(t, s, "alice")
	enterAndPrepareGateway(t, s, second, same)
	if again != alice || same != space {
		t.Fatal("enabling model bootstrap changed the existing identity or Space")
	}
	aliceRuntime := waitSpaceState(t, s, space, "ready")
	otherCookie, bob, bobSpace := codeLogin(t, s, "bob")
	enterAndPrepareGateway(t, s, otherCookie, bobSpace)
	bobRuntime := waitSpaceState(t, s, bobSpace, "ready")
	if bob.UserID == alice.UserID || bobSpace == space {
		t.Fatal("OIDC users shared a local identity or Space")
	}
	for _, pair := range []struct {
		user, account string
		runtime       *SpaceRuntime
	}{{alice.UserID, "alice", aliceRuntime}, {bob.UserID, "bob", bobRuntime}} {
		models := pair.runtime.manager.config.models
		entry, err := models.catalog().resolve(modelSelection{Mode: "default"})
		if err != nil || entry.ModelID != hostedDefaultModel || entry.BaseURL != hostedGatewayBaseURL || !models.hasValidation(entry.ID) {
			t.Fatal("OAuth key skipped ordinary model validation", err)
		}
		key, err := models.Credentials.get(entry.CredentialRef)
		if err != nil || key.Value != "gk_quota-for-"+pair.account {
			t.Fatal("default model used another owner's quota", err)
		}
		info, err := os.Stat(s.access.users.gatewayPath(pair.user))
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatal("owner's bootstrap key is not private", err)
		}
		other := aliceRuntime.manager.config.models
		if pair.account == "alice" {
			other = bobRuntime.manager.config.models
		}
		if _, err := other.Credentials.get(entry.CredentialRef); err == nil {
			t.Fatal("another owner could resolve a private model key")
		}
	}
	custom := modelTestEntry("custom")
	requireModelComplete(t, modelChange(t, aliceRuntime.manager.modelControl, modelChangeInput{Kind: "save", Entry: custom, APIKey: "own-custom-key"}))
	path := aliceRuntime.manager.modelControl.service.document.path
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	codeLogin(t, s, "alice")
	after, _ := os.ReadFile(path)
	if string(before) != string(after) || gateway.calls.Load() != 2 {
		t.Fatal("repeat login replaced customized models or fetched an unexpected key")
	}
	if err := s.closeWithTimeout(); err != nil {
		t.Fatal(err)
	}
	// Only the private renewable session store may persist IAM credentials.
	if err := filepath.WalkDir(home, func(path string, entry os.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if path != s.access.sessionPath() && (strings.Contains(string(data), "access-alice") || strings.Contains(string(data), "refresh-alice")) {
			t.Error("IAM token escaped private session store")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	s = hostedFixtureWithProvider(t, home, c, p)
	s.access.gateway = gateway
	_, restored, restoredSpace := codeLogin(t, s, "alice")
	if restored != alice || restoredSpace != space || gateway.calls.Load() != 2 {
		t.Fatal("restart changed the upgraded OIDC user")
	}
	if key, _, err := s.access.users.gatewayKey(alice.UserID); err != nil || key != "gk_quota-for-alice" {
		t.Fatal("restart lost the owner's Gateway key", err)
	}
	for _, record := range s.directory.Spaces {
		s.start(record, nil, spaceAddress("127.0.0.1:8088"))
	}
	waitSpaceState(t, s, space, "ready")
}

func TestOpenCSGGatewayChecksAdmissionBeforeFetchingQuota(t *testing.T) {
	for _, variant := range []string{"denied", "disabled", "missing-key", "invalid-saved-key"} {
		t.Run(variant, func(t *testing.T) {
			c := externalAuthConfig{Provider: "opencsg", Issuer: "https://opencsg.example", ClientID: "teamx-client", AllowedSubjects: []string{"alice"}, HubOrigin: "https://hub.example"}
			p := newRenewableProviderFixture()
			s := hostedFixtureWithProvider(t, t.TempDir(), c, p)
			if s.access.gateway == nil {
				t.Fatal("explicit Hub configuration did not enable OAuth model bootstrap")
			}
			s.access.config.Deployment.Model = gatewayDefaultsForTest()
			gateway := &oauthModelGatewayFixture{fail: true}
			s.access.gateway = gateway
			account := "alice"
			if variant == "denied" {
				account = "bob"
			}
			if variant == "disabled" || variant == "invalid-saved-key" {
				id, _ := p.Complete(t.Context(), url.Values{"code": {account}})
				user, err := s.access.users.reserve(id, c)
				if err != nil {
					t.Fatal(err)
				}
				if err := s.access.users.saveGatewayKey(user.ID, "gk_alice"); err != nil {
					t.Fatal(err)
				}
				if variant == "disabled" {
					if _, err := s.access.users.setStatus(user.ID, "disabled"); err != nil {
						t.Fatal(err)
					}
				} else if err := os.WriteFile(s.access.users.gatewayPath(user.ID), []byte(`{"api_key":"gk_"}`), 0600); err != nil {
					t.Fatal(err)
				}
			}
			start := hostedRequest(s, externalLoginPath, struct{}{}, nil, "")
			jump, _ := url.Parse(start.Header().Get("Location"))
			callback, _ := url.Parse(jump.Query().Get("redirect_uri"))
			callback.RawQuery = url.Values{"state": {jump.Query().Get("state")}, "code": {account}}.Encode()
			result := hostedRequest(s, callback.RequestURI(), nil, start.Result().Cookies()[0], "")
			if gateway.calls.Load() != 0 || result.Code != 303 || len(s.directory.Spaces) != 0 {
				t.Fatal("login prepared a Space or Gateway")
			}
			if variant == "denied" || variant == "disabled" {
				if result.Header().Get("Location") != "/access?sso=failed" {
					t.Fatal("invalid identity admitted")
				}
				for _, c := range result.Result().Cookies() {
					if c.Name == s.access.cookieName() && c.Value != "" {
						t.Fatal("invalid identity issued a session")
					}
				}
				return
			}
			var cookie *http.Cookie
			for _, c := range result.Result().Cookies() {
				if c.Name == s.access.cookieName() {
					cookie = c
				}
			}
			if cookie == nil || hostedRequest(s, "/v1/access/session", nil, cookie, "").Code != 200 {
				t.Fatal("unavailable Hub blocked login")
			}
			subject := sessionFor(t, s, cookie).Subject
			id := s.access.defaultSpace(subject)
			enterDefaultSpace(t, s, cookie, id)
			runtime := waitSpaceState(t, s, id, "setup_required")
			read := func() string { return hostedRequest(s, spaceRoute(id)+"/v1/setup", nil, cookie, "").Body.String() }
			if !strings.Contains(read(), `"gateway_available":true`) || gateway.calls.Load() != 0 {
				t.Fatal("setup read prepared a model")
			}
			if w := requestGateway(s, cookie, subject.UserID, runtime); w.Code != 503 || !strings.Contains(w.Body.String(), "model_key_unavailable") {
				t.Fatal("missing setup diagnostic", w.Code)
			}
			if !strings.Contains(read(), `"credential_configured":false`) || gateway.calls.Load() != 1 || hostedRequest(s, "/v1/access/session", nil, cookie, "").Code != 200 {
				t.Fatal("failed setup lost session, used fallback or retried")
			}
			gateway.fail = false
			enterAndPrepareGateway(t, s, cookie, id)
			waitSpaceState(t, s, id, "ready")
			if gateway.calls.Load() != 2 || p.exchanges.Load() != 1 {
				t.Fatal("retry did not reuse authenticated grant")
			}
		})
	}
}

func TestOpenCSGLoginAndRenewalWithoutSpaceCapacity(t *testing.T) {
	home := t.TempDir()
	p := newRenewableProviderFixture()
	p.advance(-16 * time.Minute) // Keep the second login at or before the host restart clock.
	gateway := &oauthModelGatewayFixture{}
	var probes atomic.Int32
	open := func() *spaceServer {
		s := renewableHost(t, home, p, "")
		s.access.gateway = gateway
		s.access.config.Deployment.Model = gatewayDefaultsForTest()
		s.assembly.config.executionResources = newExecutionResources(executionResourceLimits{Spaces: 1})
		s.assembly.config.modelProbe = func(ctx context.Context, opts dsh.Options) (dsh.ProbeResult, error) {
			probes.Add(1)
			return successfulModelProbe(ctx, opts)
		}
		return s
	}
	s := open()
	owner, _, other := codeLogin(t, s, "bob")
	enterDefaultSpace(t, s, owner, other)
	cookie, subject, id := codeLogin(t, s, "alice")
	p.advance(16 * time.Minute)
	if w := hostedRequest(s, "/v1/access/session/renew", struct{}{}, cookie, ""); w.Code != 200 || p.refreshes.Load() != 1 {
		t.Fatal("renewal unavailable", w.Code)
	}
	if hostedRequest(s, "/v1/access/logout", struct{}{}, cookie, "").Code != 200 {
		t.Fatal("logout failed")
	}
	cookie, again, same := codeLogin(t, s, "alice")
	if again != subject || same != id {
		t.Fatal("login replaced reservation")
	}
	requireUnpublishedSpace(t, s, cookie, id)
	if err := s.closeWithTimeout(); err != nil {
		t.Fatal(err)
	}
	s = open()
	if w := hostedRequest(s, "/v1/access/enter-space", struct{}{}, cookie, ""); w.Code != 409 || !strings.Contains(w.Body.String(), "busy") {
		t.Fatal("capacity bypassed", w.Code)
	}
	requireUnpublishedSpace(t, s, cookie, id)
	if gateway.calls.Load() != 0 || probes.Load() != 0 {
		t.Fatal("authentication contacted the Hub or validated a model")
	}
}

func TestOpenCSGGatewayRechecksSessionAfterHubLookup(t *testing.T) {
	s := renewableHost(t, t.TempDir(), newRenewableProviderFixture(), "")
	s.access.config.Deployment.Model = gatewayDefaultsForTest()
	started, release := make(chan struct{}), make(chan struct{})
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	gateway := &oauthModelGatewayFixture{wait: func() { close(started); <-release }}
	s.access.gateway = gateway
	cookie, subject, id := codeLogin(t, s, "alice")
	enterDefaultSpace(t, s, cookie, id)
	runtime := waitSpaceState(t, s, id, "setup_required")
	done := make(chan int, 1)
	go func() { done <- requestGateway(s, cookie, subject.UserID, runtime).Code }()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("Hub lookup did not start")
	}
	if w := hostedRequest(s, "/v1/spaces", nil, cookie, ""); w.Code != 200 {
		t.Fatal("directory unavailable during lookup")
	}
	if w := hostedRequest(s, "/v1/access/logout", struct{}{}, cookie, ""); w.Code != 200 {
		t.Fatal("logout failed", w.Code)
	}
	unblock()
	if status := <-done; status != 403 {
		t.Fatal("accepted a late Hub result", status)
	}
	if key, _, err := s.access.users.gatewayKey(subject.UserID); key != "" || err != nil || runtime.State() != "setup_required" {
		t.Fatal("revoked session published a credential or model")
	}
}
