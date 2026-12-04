package room

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/go-aie/teamx/internal/platform/registry"
)

type gitlabSetupHarness struct {
	m      *roomManager
	req    gitlabSetupRequest
	server *httptest.Server
	mu     sync.Mutex
	remote map[string]any
}

func newGitlabSetupHarness(t *testing.T) *gitlabSetupHarness {
	t.Helper()
	h := &gitlabSetupHarness{}
	h.server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("unexpected remote setup request")
		http.NotFound(w, r)
	}))
	t.Cleanup(h.server.Close)
	h.m = testManager(t, t.TempDir(), nil)
	h.m.config.endpoint = "http://127.0.0.1:8088"
	req := platformTestRequest(h.m)
	req.URL = h.server.URL
	c, err := h.m.updatePlatform(req, false)
	if err != nil {
		t.Fatal(err)
	}
	h.m.mu.Lock()
	file, _ := h.m.platforms.Load()
	file.OAuthApplications = []registry.OAuthApplication{{ID: strings.Repeat("b", 32), Origin: c.URL, OwnerID: 101, ClientID: "private-client-id", ClientSecret: "private-client-secret", RedirectURI: h.m.config.endpoint + gitlabCallbackPath, Scopes: []string{"api"}}}
	err = h.m.store.save(h.m.platformsPathForTest(), file, 2<<20)
	h.m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	h.req = gitlabSetupRequest{ServiceEpoch: h.m.epoch, Caller: humanCaller, ID: c.ID, Version: c.Version}
	return h
}
func gitlabSetupHTTP(t *testing.T, h *gitlabSetupHarness, action string, req gitlabSetupRequest) gitlabSetupView {
	t.Helper()
	r := managerHTTP(h.m, "/v1/platforms/gitlab/"+action, req)
	var view gitlabSetupView
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &view) != nil {
		t.Fatal(r.Code, r.Body.String())
	}
	if strings.Contains(r.Body.String(), "client_secret") {
		t.Fatal("application secret field exposed")
	}
	for _, secret := range []string{"test-platform-secret", "private-client-secret", "remote-diagnostic-secret"} {
		if strings.Contains(r.Body.String(), secret) {
			t.Fatal("secret leaked")
		}
	}
	return view
}

func TestGitLabSetupCorrectsPendingApplicationAndRejectsStaleOrActiveEdits(t *testing.T) {
	m := testManager(t, t.TempDir(), nil)
	m.config.endpoint = "http://127.0.0.1:8088"
	req := gitlabSetupRequest{ServiceEpoch: m.epoch, Caller: humanCaller, Origin: "https://gitlab.invalid", Client: &gitlabClientImport{ClientID: "wrong-client", ClientSecret: "wrong-secret", RedirectURI: m.config.endpoint + gitlabCallbackPath, Scopes: []string{"api"}}}
	initialize := func(req gitlabSetupRequest) gitlabSetupView {
		t.Helper()
		response := managerHTTP(m, gitlabCookiePath+"initialize", req)
		var view gitlabSetupView
		if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &view) != nil || view.Status != "owner_verification_required" || strings.Contains(response.Body.String(), req.Client.ClientSecret) {
			t.Fatal(response.Code, response.Body.String())
		}
		return view
	}
	first := initialize(req)
	req.ClientImportID = first.ClientImportID
	req.Client.ClientSecret = "correct-secret"
	pending := gitlabAuthHTTP(m, "login", gitlabAuthRequest{ServiceEpoch: m.epoch, Caller: humanCaller, Name: "Pending", Origin: req.Origin, ClientImportID: first.ClientImportID}, nil)
	var authorization gitlabAuthView
	if pending.Code != 200 || json.Unmarshal(pending.Body.Bytes(), &authorization) != nil {
		t.Fatal(pending.Code, pending.Body.String())
	}
	if response := managerHTTP(m, gitlabCookiePath+"initialize", req); response.Code != http.StatusConflict {
		t.Fatal("active authorization edit accepted", response.Code, response.Body.String())
	}
	cancelled := gitlabAuthHTTP(m, "cancel", gitlabAuthRequest{ServiceEpoch: m.epoch, Caller: humanCaller, SessionID: authorization.SessionID}, pending.Result().Cookies()[0])
	if cancelled.Code != 200 {
		t.Fatal(cancelled.Code, cancelled.Body.String())
	}
	second := initialize(req)
	if response := managerHTTP(m, gitlabCookiePath+"initialize", req); response.Code != http.StatusConflict {
		t.Fatal("stale configuration edit accepted", response.Code, response.Body.String())
	}
	req.ClientImportID = second.ClientImportID
	req.Client.ClientID = "correct-client"
	final := initialize(req)
	req.Client, req.ClientImportID = nil, ""
	response := managerHTTP(m, gitlabCookiePath+"prepare", req)
	var prepared gitlabSetupView
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &prepared) != nil || prepared.ClientImportID != final.ClientImportID || prepared.ClientID != "correct-client" || strings.Contains(response.Body.String(), "client_secret") {
		t.Fatal("prepare reused wrong application", response.Code, response.Body.String())
	}
	file, err := m.platforms.Load()
	if err != nil || len(file.OAuthClientImports) != 1 || file.OAuthClientImports[0].ClientSecret != "correct-secret" || file.OAuthClientImports[0].ClientID != "correct-client" || len(file.Platforms) != 0 {
		t.Fatal("correction not saved independently of login", err)
	}
}

func TestGitLabSetupRequestedScopes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		scopes []string
		valid  bool
	}{
		{"api_only", []string{"api"}, true},
		{"api_and_repository", []string{"api", "write_repository"}, true},
		{"empty", []string{}, false},
		{"missing_api", []string{"write_repository"}, false},
		{"unsupported", []string{"api", "read_api"}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			scopes := tc.scopes
			m := testManager(t, t.TempDir(), nil)
			m.config.endpoint = "http://127.0.0.1:8088"
			client := gitlabClientImport{ClientID: "scope-client", ClientSecret: "fixture-secret", RedirectURI: m.config.endpoint + gitlabCallbackPath, Scopes: scopes}
			req := map[string]any{"service_epoch": m.epoch, "caller": humanCaller, "origin": "https://gitlab.invalid", "scopes": scopes, "client": client}
			response := managerHTTP(m, gitlabCookiePath+"initialize", req)
			if tc.valid && response.Code != http.StatusOK || !tc.valid && response.Code != http.StatusBadRequest {
				t.Fatal("scope selection accepted incorrectly", scopes, response.Code)
			}
			file, err := m.platforms.Load()
			if err != nil {
				t.Fatal(err)
			}
			if tc.valid {
				if len(file.OAuthClientImports) != 1 || strings.Join(file.OAuthClientImports[0].Scopes, " ") != strings.Join(scopes, " ") {
					t.Fatal("requested scopes were not preserved")
				}
			} else if len(file.OAuthClientImports) != 0 {
				t.Fatal("invalid scope selection was saved")
			}
		})
	}
}
