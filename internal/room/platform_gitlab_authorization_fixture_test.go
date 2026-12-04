package room

import (
	"context"
	"encoding/json"
	native "github.com/go-aie/teamx/internal/app/builtinplatforms/gitlab"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
	"net/http"
	"time"
)

const gitlabCookiePath = native.AuthorizationPrefix
const gitlabCallbackPath = native.CallbackPath
const gitlabCompletePath = native.CompletePath

type gitlabAuthRequest = native.AuthorizationRequest
type gitlabAuthView struct {
	native.AuthorizationView
	Platforms []managedPlatform `json:"platforms,omitempty"`
}
type gitlabAuthPlatform = platforms.AuthenticationImpact
type gitlabAuthSession struct {
	oauthAuthorizationGrant
	gitlabAuthView
	done       <-chan struct{}
	cancel     context.CancelFunc
	ownerGrant *oauthAuthorizationGrant
}

func gitlabCookieName(id string) string { return native.CookieName(id) }

// These white-box snapshots are values, not native session pointers. Production
// reads observations outside the manager gate; tests preserve their original
// owner-gated evidence inspection and deliberately corrupted recovery samples.
func gitlabSessionsForTest(m *roomManager) map[string]*gitlabAuthSession {
	out := map[string]*gitlabAuthSession{}
	runtime := m.connectionProviders["gitlab"].Runtime.BrowserAuthorization
	if runtime == nil {
		return out
	}
	for _, run := range m.authenticationRuns {
		g := run.authorization
		if g == nil || g.provider != "gitlab" {
			continue
		}
		observation, ok := runtime.Observe(g.sessionID, "")
		if !ok {
			continue
		}
		var v gitlabAuthView
		raw, _ := json.Marshal(observation.View)
		if err := json.Unmarshal(raw, &v); err != nil {
			panic(err)
		}
		out[g.sessionID] = &gitlabAuthSession{oauthAuthorizationGrant: *g, gitlabAuthView: v, done: run.done, cancel: run.cancel, ownerGrant: g}
	}
	return out
}
func (m *roomManager) gitlabConnectSessionLocked(id string) *gitlabAuthSession {
	for _, s := range gitlabSessionsForTest(m) {
		if s.operationID == id {
			return s
		}
	}
	return nil
}
func (m *roomManager) finishGitLabAuthLocked(s *gitlabAuthSession, status, code string) {
	s.ownerGrant.operationID = s.operationID
	runtime := m.connectionProviders["gitlab"].Runtime.BrowserAuthorization
	m.mu.Unlock()
	if status == "expired" {
		runtime.(*native.Authorization).Expire(s.ExpiresAt.Add(time.Nanosecond))
	} else {
		s.cancel()
		<-s.done
	}
	m.mu.Lock()
}
func forgetGitLabSessionForTest(m *roomManager, id string) {
	delete(m.authenticationRuns, "browser:gitlab:"+id)
	selected := m.connectionProviders["gitlab"]
	selected.Runtime.BrowserAuthorization = selected.BrowserAuthorization.New(selected.Runtime)
	m.connectionProviders["gitlab"] = selected
}
func (m *roomManager) gitlabAuthImpactLocked(file registry.Snapshot, target string, app registry.OAuthApplication, all ...bool) ([]registry.Record, error) {
	return m.connectionProviders["gitlab"].OAuthSetup.Impact(file, target, app, all...)
}
func (m *roomManager) gitlabAuthReferencesLocked(records []registry.Record) ([]platforms.AuthenticationImpact, map[string]string, error) {
	return m.oauthReferencesLocked(records)
}
func (m *roomManager) serveGitLabComplete(w http.ResponseWriter, r *http.Request) {
	m.serveBrowserAuthorization(w, r, "gitlab", "complete")
}

type gitlabAccountRuntime interface {
	CurrentApplication(registry.OAuthApplicationSource, registry.OAuthApplication) (registry.OAuthApplication, error)
	Applications(registry.OAuthApplicationSource, func() (registry.Snapshot, error)) registry.OAuthApplicationSource
	Account(registry.Snapshot, registry.Record) (registry.Account, platform.Secret, error)
	Program(platforms.ConnectionEnvironment) (string, error)
}

func (m *roomManager) gitlabAccounts() (gitlabAccountRuntime, error) {
	a, ok := m.connectionProviders["gitlab"].Runtime.Native.(gitlabAccountRuntime)
	if !ok || a == nil {
		return nil, ErrRequest
	}
	return a, nil
}

func (m *roomManager) gitlabApplications() registry.OAuthApplicationSource {
	return m.sourceApplications("gitlab")
}
func (m *roomManager) gitlabEnabled() bool { return m.sourceEnabled("gitlab") }
func (m *roomManager) gitlabAccount(file registry.Snapshot, c registry.Record) (registry.Account, platform.Secret, error) {
	return m.sourceAccount(file, c)
}
func (m *roomManager) currentGitLabApplicationLocked(app registry.OAuthApplication) (registry.OAuthApplication, error) {
	return m.currentSourceApplicationLocked("gitlab", app)
}
func (m *roomManager) gitlabRedirectLocked() (string, error) { return m.sourceRedirectLocked("gitlab") }

type gitlabConnectApplication = platforms.SourceApplicationCandidate
type gitlabConnectSetup = platforms.SourceApplicationSetup

func connectApplicationFingerprint(app registry.OAuthApplication, imported bool) string {
	for _, d := range defaultPlatformCatalog().Definitions() {
		if d.Type.Provider == "gitlab" {
			return d.Connection.BrowserAuthorization.Connection.Fingerprint(app, imported)
		}
	}
	panic("missing selected source")
}
func connectApplication(file registry.Snapshot, op platformConnectOperation, req platformConnectInteractionRequest) (registry.OAuthApplication, string, error) {
	source := (native.Accounts{}).Applications(nil, func() (registry.Snapshot, error) { return file, nil })
	for _, d := range defaultPlatformCatalog().Definitions() {
		if d.Type.Provider == "gitlab" {
			app, id, err := d.Connection.BrowserAuthorization.Connection.ResolveApplication(sourceConnectionState(op), platforms.SourceConnectionEnvironment{Source: source, Snapshot: file}, req.ApplicationID, req.ClientImportID)
			return app, id, managedPlatformError(err)
		}
	}
	return registry.OAuthApplication{}, "", ErrRequest
}
func validPlatformConnect(op platformConnectOperation) bool {
	m := &roomManager{platformCatalog: defaultPlatformCatalog()}
	m.bindPlatformConnections()
	return m.validPlatformConnect(op)
}
func connectResultSummary(op platformConnectOperation) string {
	return connectResultSummaryWithCatalog(defaultPlatformCatalog(), op)
}
