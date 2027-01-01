package room

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

type applicationProfile struct {
	deploymentPolicies
	Version   int               `toml:"version"`
	Bundles   []string          `toml:"bundles"`
	Instances []profileInstance `toml:"instances"`
	Execution *executionConfig  `toml:"execution"`
}

type profileInstance struct {
	ID     string `toml:"id"`
	Plugin string `toml:"plugin"`
	Config struct {
		Issuer                *string  `toml:"issuer"`
		ClientID              *string  `toml:"client_id"`
		ClientSecretFile      *string  `toml:"client_secret_file"`
		AllowedSubjects       []string `toml:"allowed_subjects"`
		AllowAllAuthenticated *bool    `toml:"allow_all_authenticated"`
		SessionMaxAge         *string  `toml:"session_max_age"`
		HubOrigin             *string  `toml:"hub_origin"`
	} `toml:"config"`
}

// Bundles contribute ordinary instances. Only the derived deployment and
// policy reach the host. The trusted catalog still has to supply each factory.
func (p applicationProfile) expand(d *deploymentConfig) error {
	if p.Version != 1 {
		return errors.New("profile.version must be 1")
	}
	d.deploymentPolicies = p.deploymentPolicies
	instances := make([]profileInstance, 0, len(p.Bundles)+len(p.Instances))
	for i, b := range p.Bundles {
		if b != "personal" && b != "managed" {
			return fmt.Errorf("profile.bundles[%d]: unknown bundle", i)
		}
		instances = append(instances, profileInstance{ID: "users", Plugin: "teamx/users/" + b})
	}
	ids := map[string]bool{}
	var gateway string
	for i, v := range append(instances, p.Instances...) {
		path := fmt.Sprintf("profile.instances[%d]", i-len(p.Bundles))
		if i < len(p.Bundles) {
			path = fmt.Sprintf("profile.bundles[%d]", i)
		}
		if strings.TrimSpace(v.ID) == "" || ids[v.ID] {
			return fmt.Errorf("%s.id must be nonempty and unique", path)
		}
		ids[v.ID] = true
		c := v.Config
		external := c.Issuer != nil || c.ClientID != nil || c.ClientSecretFile != nil || c.AllowedSubjects != nil || c.AllowAllAuthenticated != nil
		login := external || c.SessionMaxAge != nil
		switch {
		case v.Plugin == "teamx/users/personal" || v.Plugin == "teamx/users/managed":
			if d.Mode != "" || login || c.HubOrigin != nil {
				return fmt.Errorf("%s: select one users instance without parameters", path)
			}
			d.Mode = "personal"
			if v.Plugin == "teamx/users/managed" {
				d.Mode = "multi-user"
			}
		case strings.HasPrefix(v.Plugin, "teamx/auth/"):
			a := &d.Authentication
			provider := strings.TrimPrefix(v.Plugin, "teamx/auth/")
			if provider == "" || a.Provider != "" {
				return fmt.Errorf("%s.plugin: select one login implementation", path)
			}
			if c.HubOrigin != nil || provider == "local" && external {
				return fmt.Errorf("%s.config: incompatible login parameters", path)
			}
			a.Provider = provider
			if c.SessionMaxAge != nil {
				a.SessionMaxAge = *c.SessionMaxAge
			}
			if c.Issuer != nil {
				a.Issuer = *c.Issuer
			}
			if c.ClientID != nil {
				a.ClientID = *c.ClientID
			}
			if c.ClientSecretFile != nil {
				a.ClientSecretFile = *c.ClientSecretFile
			}
			if c.AllowAllAuthenticated != nil {
				a.AllowAllAuthenticated = *c.AllowAllAuthenticated
			}
			a.AllowedSubjects = c.AllowedSubjects
		case strings.HasPrefix(v.Plugin, "teamx/model-gateway/"):
			gateway = strings.TrimPrefix(v.Plugin, "teamx/model-gateway/")
			if gateway == "" || d.Authentication.HubOrigin != "" || login || c.HubOrigin == nil || *c.HubOrigin == "" {
				return fmt.Errorf("%s.config: select one gateway with only hub_origin", path)
			}
			d.Authentication.HubOrigin = *c.HubOrigin
		default:
			return fmt.Errorf("%s.plugin: unknown plugin", path)
		}
	}
	if d.Mode == "" {
		return errors.New("profile requires one users instance")
	}
	if (d.Mode == "multi-user") != (d.Authentication.Provider != "") {
		return errors.New("profile.instances: managed users require one login, personal users accept none")
	}
	if gateway != "" && (gateway != d.Authentication.Provider || gateway == "local") {
		return errors.New("profile.instances: gateway requires matching external login")
	}
	if p.Execution != nil {
		d.Execution = *p.Execution
		switch d.Execution.Kind {
		case "native":
			if d.Mode == "multi-user" || d.Execution.Manifest != "" {
				return errors.New("profile.execution: native requires personal users without a manifest")
			}
		case "srt":
			if !filepath.IsAbs(d.Execution.Manifest) {
				return errors.New("profile.execution.manifest requires an absolute path")
			}
		default:
			return errors.New("profile.execution.kind must be native or srt")
		}
	}
	return nil
}

func (c startupConfig) applicationError(err error) error {
	if !c.profile || err == nil {
		return err
	}
	msg := strings.ReplaceAll(err.Error(), "deployment.authentication.hub_origin", "profile.instances (gateway).config.hub_origin")
	msg = strings.ReplaceAll(msg, "deployment.authentication.provider", "profile.instances (login).plugin")
	msg = strings.ReplaceAll(msg, "deployment.authentication", "profile.instances (login).config")
	msg = strings.ReplaceAll(msg, "deployment.", "profile.")
	if !strings.Contains(msg, "profile.") {
		msg = "profile.instances (login): " + msg
	}
	return errors.New(msg)
}
