package room

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/authn"
	"github.com/go-aie/teamx/internal/authn/opencsg"
	"github.com/go-aie/teamx/internal/modelrouting"
)

// These public hints never contain an API key or grant access to a model.
type deploymentModel struct {
	BaseURL   string `toml:"base_url" json:"base_url,omitempty"`
	ModelID   string `toml:"model_id" json:"model_id,omitempty"`
	APIKeyURL string `toml:"api_key_url" json:"api_key_url,omitempty"`
}

func (c startupConfig) validateDeploymentModel() error {
	m := c.Deployment.Model
	if m == nil {
		return nil
	}
	if c.Deployment.Mode != "multi-user" {
		return errors.New("deployment.model requires multi-user mode")
	}
	if m.BaseURL != "" {
		u, err := url.Parse(m.BaseURL)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || strings.ContainsAny(m.BaseURL, "?#\\ ") {
			return errors.New("deployment.model.base_url requires an HTTP(S) base URL without credentials, query or fragment")
		}
	}
	if len(m.ModelID) > 1024 || strings.TrimSpace(m.ModelID) != m.ModelID || strings.ContainsAny(m.ModelID, "\r\n\x00") {
		return errors.New("invalid deployment.model.model_id")
	}
	if m.APIKeyURL != "" {
		u, err := url.Parse(m.APIKeyURL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || strings.ContainsAny(m.APIKeyURL, "\\ ") {
			return errors.New("deployment.model.api_key_url requires an HTTPS URL without credentials")
		}
	}
	return nil
}

func (a *serverAccess) deploymentModel() *deploymentModel {
	if a == nil {
		return nil
	}
	return a.authority().config.Deployment.Model
}

const hostedDefaultModel = "deepseek-v4.1-flash-1017"
const hostedGatewayBaseURL = modelrouting.HostedGateway

func isHostedGateway(baseURL string) bool {
	return modelrouting.MatchBase(baseURL, hostedGatewayBaseURL)
}

func hostedDefaultModelParameters() ModelParameters {
	return ModelParameters{
		Protocol: "openai-completions", BaseURL: hostedGatewayBaseURL, ModelID: hostedDefaultModel,
		InputModalities: []string{"text", "image"}, ContextWindow: dsh.DefaultContextWindow, MaxTokens: dsh.DefaultMaxTokens,
		ReasoningEffort: "off", Compat: dsh.ModelCompat{SupportsDeveloperRole: new(false)},
	}
}

// The deployment owns the Hub adapter. Only first-use setup can ask the
// browser session owner to use it. No token is copied into the Space.
func (s *spaceServer) configureModelDefaults() error {
	origin := s.access.config.Deployment.Authentication.HubOrigin
	if origin == "" {
		return nil
	}
	gateway, err := opencsg.NewOAuthGateway(origin, nil)
	if err != nil {
		return err
	}
	s.access.gateway = gateway
	return nil
}

type oauthGatewaySource interface {
	GatewayAPIKey(context.Context, authn.Identity, string) (string, error)
}

type gatewayFlight struct {
	done chan struct{}
	err  error
}

var errGatewayBootstrap = errors.New("personal Gateway key unavailable")

func (a *serverAccess) gatewayAvailable() bool {
	m := a.deploymentModel()
	return m != nil && isHostedGateway(m.BaseURL) && a.authority().gateway != nil
}

// A concurrent tab can join the same owner's lookup, but cannot supply a
// namespace, credential or alternate destination. Only the initiating session
// can publish the result, after rechecking the live setup and authorization.
func (a *serverAccess) prepareGateway(r *http.Request, setup *firstModelSetup) error {
	auth := a.authority()
	if !a.gatewayAvailable() || !a.ownsRequest(r) {
		return ErrIdentity
	}
	user := a.space.OwnerUserID
	auth.mu.Lock()
	if flight := auth.gatewayFlights[user]; flight != nil {
		auth.mu.Unlock()
		select {
		case <-flight.done:
			return flight.err
		case <-r.Context().Done():
			return r.Context().Err()
		}
	}
	if auth.gatewayFlights == nil {
		auth.gatewayFlights = make(map[string]*gatewayFlight)
	}
	flight := &gatewayFlight{done: make(chan struct{})}
	auth.gatewayFlights[user] = flight
	auth.mu.Unlock()

	flight.err = auth.fetchGatewayKey(r, a, setup)
	auth.mu.Lock()
	delete(auth.gatewayFlights, user)
	close(flight.done)
	auth.mu.Unlock()
	return flight.err
}

func (a *serverAccess) fetchGatewayKey(r *http.Request, target *serverAccess, setup *firstModelSetup) error {
	setup.mu.Lock()
	needed := setup.needsGatewayLocked()
	setup.mu.Unlock()
	if !needed {
		return nil
	}
	user := target.space.OwnerUserID
	if saved, _, err := a.users.gatewayKey(user); err == nil && saved != "" {
		return nil
	}
	if a.renewal == nil {
		return errGatewayBootstrap
	}
	key, err := a.renewal.personalGatewayKey(r, target.subject())
	if err != nil {
		return err
	}

	s := a.spaces
	s.mu.Lock()
	defer s.mu.Unlock()
	record, ok := s.spaceRecordLocked(target.space.SpaceID)
	if !ok || s.closing || record.OwnerUserID != user || record.Status != "active" || record.resetting() || target.revoked.Load() || r.Context().Err() != nil {
		return ErrIdentity
	}
	setup.mu.Lock()
	defer setup.mu.Unlock()
	if !setup.needsGatewayLocked() {
		return nil
	}
	if !a.currentBrowserSubject(r, target.subject()) {
		return ErrIdentity
	}
	if err := a.users.saveGatewayKey(user, key); err != nil {
		return errGatewayBootstrap
	}
	return nil
}

func (f *firstModelSetup) needsGatewayLocked() bool {
	return f.blocked == nil && f.service != nil && f.ctx.Err() == nil && f.operation == nil &&
		f.prefillKey == "" && isHostedGateway(f.prefill.BaseURL) && len(f.service.snapshot().Entries) == 0
}

type hostedGatewayCredential struct {
	APIKey string `json:"api_key"`
}

func (u *hostedUsers) gatewayPath(user string) string {
	return filepath.Join(u.home, "user-credentials", user, "ai-gateway.json")
}

func (u *hostedUsers) gatewaySignalLocked(user string) chan struct{} {
	if u.gatewayChanges == nil {
		u.gatewayChanges = map[string]chan struct{}{}
	}
	if u.gatewayChanges[user] == nil {
		u.gatewayChanges[user] = make(chan struct{})
	}
	return u.gatewayChanges[user]
}

// Read the signal before the key so a concurrent setup cannot be missed.
func (u *hostedUsers) gatewayKey(user string) (string, <-chan struct{}, error) {
	u.mu.Lock()
	defer u.mu.Unlock()
	signal := u.gatewaySignalLocked(user)
	if u.failed || !validOperatorID(user) {
		return "", signal, ErrIdentity
	}
	var saved hostedGatewayCredential
	err := readIdentitySnapshot(u.gatewayPath(user), &saved)
	if errors.Is(err, os.ErrNotExist) {
		return "", signal, nil
	}
	if err != nil {
		return "", signal, err
	}
	if !validGatewayKey(saved.APIKey) {
		return "", signal, ErrIdentity
	}
	return saved.APIKey, signal, nil
}

func validGatewayKey(key string) bool {
	return strings.HasPrefix(key, "gk_") && len(key) > 3 && len(key) <= 64<<10 && !strings.ContainsAny(key, "\x00\r\n")
}

func (u *hostedUsers) saveGatewayKey(user, key string) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.failed || !validOperatorID(user) || !validGatewayKey(key) {
		return ErrIdentity
	}
	active := false
	for _, entry := range u.saved.Users {
		active = active || entry.ID == user && entry.Status == "active"
	}
	if !active {
		return ErrIdentity
	}
	path := u.gatewayPath(user)
	if err := makeDurableDir(filepath.Dir(path)); err != nil {
		return err
	}
	// Credential publication is independent of the installation's identity
	// writer. A failed model-key write must not fence every user's registration.
	if err := (&snapshotWriter{ops: defaultSnapshotOps()}).save(path, hostedGatewayCredential{key}, maxPrivateFileBytes); err != nil {
		return err
	}
	close(u.gatewaySignalLocked(user))
	delete(u.gatewayChanges, user)
	return nil
}

// Both deployments use ordinary first-use validation and publication. An
// existing operation requires explicit retry, including after a restart.
func (f *firstModelSetup) submitDefaultModel(parameters ModelParameters, key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if (parameters.ModelID == "" && parameters.BaseURL == "") || f.blocked != nil || f.service == nil || len(f.service.snapshot().Entries) != 0 || f.operation != nil && (f.operation.Operation.Status == "validating" || f.operation.Operation.Status == "saved") {
		return
	}
	f.prefill, f.prefillKey = parameters.clone(), key
	if key == "" || parameters.ModelID == "" || f.operation != nil {
		return
	}
	id, err := newOpaqueID()
	input := setupModelInput{RequestID: id, ExpectedVersion: f.service.snapshot().Version, ModelParameters: parameters, APIKey: key}
	if err == nil {
		_, _ = f.submitLocked(input) // Submission/validation failures remain in the setup UI.
	}
}

// Creation selects an owned source for first use, including after reset. Each
// successful setup owns a separate copy of its model and credential.
func (s *spaceServer) initialSpaceModel(record SpaceRecord) (ModelParameters, string, error) {
	if s.access.users != nil || record.ModelSourceSpaceID == "" {
		return ModelParameters{}, "", nil
	}
	s.mu.Lock()
	var source SpaceRecord
	for _, candidate := range s.directory.Spaces {
		if candidate.ID == record.ModelSourceSpaceID && candidate.OwnerUserID == record.OwnerUserID {
			source = candidate
			break
		}
	}
	s.mu.Unlock()
	if source.ID == "" || source.ID == record.ID {
		return ModelParameters{}, "", ErrIdentity
	}
	path := filepath.Join(source.Roots.Home, "config.toml")
	if source.ID == s.access.space.SpaceID {
		path = s.assembly.config.settings.path
	}
	config, err := readStartupConfig(path, true, false)
	if err != nil {
		return ModelParameters{}, "", err
	}
	if config.Models == nil || len(config.Models.Entries) == 0 {
		return ModelParameters{}, "", nil
	}
	entry, err := config.Models.resolve(modelSelection{Mode: "default"})
	if err != nil {
		return ModelParameters{}, "", err
	}
	parameters := entry.ModelParameters.clone()
	credential, err := (&modelCredentials{dir: filepath.Join(source.Roots.Home, "model-credentials")}).get(entry.CredentialRef)
	if err != nil {
		return parameters, "", err
	}
	return parameters, credential.Value, nil
}

// Deployment hints apply independently of login. Only the OpenCSG gateway
// can use the owner's provisioned key and follow its later arrival.
func (a *serverAccess) defaultModelSource() (ModelParameters, string, <-chan struct{}) {
	authority := a.authority()
	if authority.users != nil {
		m := a.deploymentModel()
		if m == nil {
			return ModelParameters{}, "", nil
		}
		parameters := ModelParameters{Protocol: "openai-completions", BaseURL: m.BaseURL, ModelID: m.ModelID}
		if !isHostedGateway(m.BaseURL) {
			return parameters, "", nil
		}
		if m.ModelID == hostedDefaultModel {
			parameters = hostedDefaultModelParameters()
			parameters.BaseURL = m.BaseURL
		}
		if authority.config.Deployment.Authentication.local() {
			return parameters, "", nil
		}
		key, changed, err := authority.users.gatewayKey(a.space.OwnerUserID)
		if err != nil {
			key = ""
		}
		return parameters, key, changed
	}
	if authority.spaces != nil {
		parameters, key, err := authority.spaces.initialSpaceModel(a.identity.Space)
		if err != nil {
			key = ""
		}
		return parameters, key, nil
	}
	return ModelParameters{}, "", nil
}

func (f *firstModelSetup) initializeModelDefaults(ctx context.Context, access *serverAccess) {
	// Publish the initial candidate before serving setup reads so the browser
	// immediately sees validation progress instead of an empty model form.
	parameters, key, changed := access.defaultModelSource()
	f.submitDefaultModel(parameters, key)
	if changed == nil {
		return
	}
	f.workers.Add(1)
	go func() {
		defer f.workers.Done()
		for {
			select {
			case <-ctx.Done():
				return
			case <-changed:
			}
			parameters, key, changed = access.defaultModelSource()
			f.submitDefaultModel(parameters, key)
		}
	}()
}
