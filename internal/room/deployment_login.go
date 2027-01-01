package room

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/go-aie/teamx/internal/app/deployment"
)

// Only deployment entry points resolve a login. Reading an individual Space's
// model configuration cannot enable providers or open private files.
func (app Application) readDeployment(path string, required, validateRuntime bool) (startupConfig, error) {
	c, err := readStartupConfig(path, required, validateRuntime)
	if err == nil {
		err = c.applicationError(c.resolveLogin(app.Deployment))
	}
	if err == nil && c.Deployment.Mode == "multi-user" {
		if c.Access.LoginEnabled != nil && !*c.Access.LoginEnabled {
			return startupConfig{}, errors.New("multi-user authentication requires enabled login")
		}
		err = validateRemoteAccess(c, true)
	}
	return c, err
}

func (c startupConfig) requireHostedLogin() error {
	if c.login.Local == nil && c.login.Open == nil {
		return errors.New("deployment.authentication: login implementation missing")
	}
	return nil
}

func (c *startupConfig) resolveLogin(catalog deployment.Catalog) error {
	c.login = deployment.Selection{}
	if c.Deployment.Mode != "multi-user" {
		return nil
	}
	a := c.Deployment.Authentication
	if err := a.validateAdmission(); err != nil {
		return err
	}
	if a.ClientSecretFile != "" && !filepath.IsAbs(a.ClientSecretFile) {
		return errors.New("deployment.authentication.client_secret_file must be absolute")
	}
	login, err := catalog.Resolve(a.Provider, a.Issuer, a.ClientID, a.HubOrigin)
	if err != nil {
		return err
	}
	c.login = login
	return nil
}

// The same binding checks the installation seed offline and constructs the
// deployment clients for serve. No Space or browser request repeats this work.
func (c startupConfig) bindLogin(f *spaceFactories) error {
	if c.Deployment.Mode != "multi-user" || c.login.Local != nil {
		return nil
	}
	if c.login.Open == nil {
		return errors.New("deployment.authentication: missing login implementation")
	}
	a := c.Deployment.Authentication
	var secret string
	if a.ClientSecretFile != "" {
		data, info, err := readSettingsFileLimit(a.ClientSecretFile, 16<<10)
		if err != nil || info == nil || info.Mode().Perm() != 0600 || strings.TrimSpace(string(data)) == "" {
			return errors.New("deployment.authentication.client_secret_file must be a nonempty private 0600 regular file (maximum 16 KiB)")
		}
		secret = strings.TrimSpace(string(data))
	}
	provider, err := c.login.Open(secret)
	if err != nil {
		return err
	}
	if provider == nil {
		return errors.New("deployment.authentication: provider missing")
	}
	f.provider = provider
	if a.HubOrigin != "" {
		gateway, err := c.login.Gateway.Open(a.HubOrigin)
		if err != nil {
			return err
		}
		if gateway == nil {
			return errors.New("deployment.authentication.hub_origin: gateway missing")
		}
		f.gateway = gateway
	}
	return nil
}
