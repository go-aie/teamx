package room

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/authn"
	"github.com/go-aie/teamx/internal/authn/opencsg"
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
const hostedGatewayBaseURL = "https://ai.space.opencsg.com/v1"

func isHostedGateway(baseURL string) bool {
	return strings.TrimSuffix(baseURL, "/") == hostedGatewayBaseURL
}

func hostedDefaultModelParameters() ModelParameters {
	return ModelParameters{
		Protocol: "openai-completions", BaseURL: hostedGatewayBaseURL, ModelID: hostedDefaultModel,
		InputModalities: []string{"text", "image"}, ContextWindow: dsh.DefaultContextWindow, MaxTokens: dsh.DefaultMaxTokens,
		ReasoningEffort: "off", Compat: dsh.ModelCompat{SupportsDeveloperRole: new(false)},
	}
}

// Login supplies the owner's Gateway key; model initialization, validation and
// subsequent edits all use the ordinary Space model service and catalog.
func (s *spaceServer) configureModelDefaults(provider authn.Provider) error {
	if oauth, ok := provider.(oauthIdentityProvider); ok && s.access.config.Deployment.Authentication.HubOrigin != "" {
		gateway, err := opencsg.NewOAuthGateway(s.access.config.Deployment.Authentication.HubOrigin, nil)
		if err != nil {
			return err
		}
		s.configureOAuthModelDefaults(oauth, gateway)
	}
	return nil
}

type oauthIdentityProvider interface {
	authn.Provider
	CompleteWithToken(context.Context, url.Values) (authn.Identity, string, error)
}

type oauthGatewaySource interface {
	GatewayAPIKey(context.Context, authn.Identity, string) (string, error)
}

var errGatewayBootstrap = errors.New("personal Gateway key unavailable")

type modelBootstrapLogin struct {
	authn.Provider
	complete func(context.Context, url.Values) (authn.Identity, error)
}

func (p modelBootstrapLogin) Complete(ctx context.Context, values url.Values) (authn.Identity, error) {
	return p.complete(ctx, values)
}

func (s *spaceServer) configureOAuthModelDefaults(provider oauthIdentityProvider, gateway oauthGatewaySource) {
	// Admission binds the verified identity to the local owner before any
	// credential lookup. The Hub is only needed for initial provisioning.
	bootstrap := func(ctx context.Context, id authn.Identity, token string) error {
		entry, err := s.access.users.reserve(id, s.access.config.Deployment.Authentication)
		if err != nil {
			return err
		}
		if saved, _, err := s.access.users.gatewayKey(entry.ID); err == nil && saved != "" {
			return nil
		}
		key, err := gateway.GatewayAPIKey(ctx, id, token)
		if err != nil {
			return errGatewayBootstrap
		}
		if err := s.access.users.saveGatewayKey(entry.ID, key); err != nil {
			return errGatewayBootstrap
		}
		return nil
	}
	if renewable, ok := provider.(authn.RenewableProvider); ok && s.access.renewal != nil {
		s.access.login.provider = renewableModelBootstrap{RenewableProvider: renewable, complete: func(ctx context.Context, values url.Values) (authn.Login, error) {
			login, err := renewable.CompleteGrant(ctx, values)
			if err != nil {
				return authn.Login{}, err
			}
			if err := bootstrap(ctx, login.Identity, login.Grant.AccessToken); err != nil {
				return authn.Login{}, err
			}
			return login, nil
		}}
		return
	}
	s.access.login.provider = modelBootstrapLogin{Provider: provider, complete: func(ctx context.Context, values url.Values) (authn.Identity, error) {
		identity, token, err := provider.CompleteWithToken(ctx, values)
		if err != nil {
			return authn.Identity{}, err
		}
		if err := bootstrap(ctx, identity, token); err != nil {
			return authn.Identity{}, err
		}
		return identity, nil
	}}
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

// Read the signal before the key so a concurrent login cannot be missed.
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
	if (parameters.ModelID == "" && parameters.BaseURL == "") || f.blocked != nil || f.service == nil || len(f.service.snapshot().Entries) != 0 || f.operation != nil && (f.operation.Operation.Status == "validating" || f.operation.Operation.Status == "saved") {
		f.mu.Unlock()
		return
	}
	f.prefill, f.prefillKey = parameters.clone(), key
	if key == "" || parameters.ModelID == "" || f.operation != nil {
		f.mu.Unlock()
		return
	}
	id, err := newOpaqueID()
	input := setupModelInput{RequestID: id, ExpectedVersion: f.service.snapshot().Version, ModelParameters: parameters, APIKey: key}
	f.mu.Unlock()
	if err == nil {
		_, _ = f.submit(input) // Submission/validation failures remain in the setup UI.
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

// Only initial login performs model bootstrap; refresh/verify forward directly
// to the provider and cannot fetch a key or replace the owner's model choices.
type renewableModelBootstrap struct {
	authn.RenewableProvider
	complete func(context.Context, url.Values) (authn.Login, error)
}

func (p renewableModelBootstrap) CompleteGrant(ctx context.Context, v url.Values) (authn.Login, error) {
	return p.complete(ctx, v)
}
