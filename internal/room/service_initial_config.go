//go:build darwin || linux

package room

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

type serviceInitialConfig struct {
	document map[string]any
	section  string
	mode     string
}

// A deployment seed selects only host settings before first-access reserves
// an identity. Runtime paths, credentials and business state have other owners.
func (app Application) readServiceInitialConfig(path string) (*serviceInitialConfig, error) {
	data, info, err := readSettingsFileLimit(path, 64<<10)
	if err != nil || info == nil || info.Mode().Perm() != 0600 {
		return nil, errors.New("deployment config requires a private 0600 regular TOML file (maximum 64 KiB)")
	}
	c, err := decodeStartupConfig(path, data)
	if err != nil {
		return nil, err
	}
	section := "deployment"
	if c.profile {
		section = "profile"
	}
	var document map[string]any
	if toml.Unmarshal(data, &document) != nil || document[section] == nil {
		return nil, errors.New("initial config requires [profile] or [deployment]")
	}
	for key := range document {
		if key != "server" && key != section {
			return nil, errors.New("initial config accepts only server and either profile or deployment settings")
		}
	}
	server, _ := document["server"].(map[string]any)
	for key := range server {
		switch key {
		case "listen", "access_mode", "public_base_url", "trusted_proxies", "time_zone":
		default:
			return nil, errors.New("initial deployment config cannot choose data roots or business defaults")
		}
	}
	deployment, _ := document[section].(map[string]any)
	for key := range deployment {
		if strings.EqualFold(key, "execution") {
			return nil, errors.New("use --execution and --srt-endpoint to select installed execution")
		}
	}
	if c.Deployment.Mode != "personal" && c.Deployment.Mode != "multi-user" {
		return nil, errors.New("initial deployment config requires deployment.mode personal or multi-user")
	}
	if c.Deployment.Mode == "personal" && c.Deployment.Authentication.Provider != "" {
		return nil, errors.New("managed authentication requires multi-user deployment")
	}
	if err := c.resolveLogin(app.Deployment); err != nil {
		return nil, c.applicationError(err)
	}
	if c.Server.TimeZone != nil {
		if _, err := loadTimeZone(*c.Server.TimeZone); err != nil {
			return nil, errors.New("invalid server.time_zone")
		}
	}
	if c.Server.Listen == nil {
		c.Server.Listen = new("127.0.0.1:8088")
	}
	if err := validateManagedListen(*c.Server.Listen); err != nil {
		return nil, err
	}
	if strings.HasSuffix(*c.Server.Listen, ":0") {
		return nil, errors.New("service manager requires a fixed loopback port")
	}
	if err := validateRemoteAccess(c, true); err != nil {
		return nil, err
	}
	if err := c.bindLogin(&spaceFactories{}); err != nil {
		return nil, c.applicationError(err)
	}
	return &serviceInitialConfig{document: document, section: section, mode: c.Deployment.Mode}, nil
}

func initializeServiceConfig(r serviceRegistration, release string, seed *serviceInitialConfig) error {
	initial := seed.document
	deployment := initial[seed.section].(map[string]any)
	if seed.mode == "multi-user" && r.Execution != "srt" {
		return errors.New("multi-user initial configuration requires --execution srt")
	}
	path := filepath.Join(r.Home, "config.toml")
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
			return errors.New("existing service configuration must be a private regular file")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if _, err := decodeStartupConfig(path, data); err != nil {
			return err
		}
		var current map[string]any
		if toml.Unmarshal(data, &current) != nil {
			return errors.New("existing service configuration is invalid; retained for repair")
		}
		for section, value := range initial {
			actual, _ := current[section].(map[string]any)
			for key, expected := range value.(map[string]any) {
				if !reflect.DeepEqual(actual[key], expected) {
					return errors.New("initial deployment configuration differs from existing home; refusing to rebind it")
				}
			}
		}
		return nil // Interrupted installation resumes without changing settings.
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := requireFreshServiceHome(r.Home); err != nil {
		return err
	}
	document := bundleStartupConfig(release, r.Home, filepath.Join(r.Root, "current/bin/dsh"))
	server, _ := initial["server"].(map[string]any)
	maps.Copy(document["server"].(map[string]any), server)
	// Only a fresh install gets the default. Omission in an existing home
	// must continue to disable sharing across restarts and upgrades.
	if _, set := deployment["conversation_sharing"]; !set && r.Platform == "linux" && seed.mode == "multi-user" {
		deployment = maps.Clone(deployment)
		deployment["conversation_sharing"] = "authenticated"
	}
	document[seed.section] = deployment
	data, err := toml.Marshal(document)
	if err != nil {
		return err
	}
	if err := installMissing(path, data); err != nil {
		return err
	}
	if os.Geteuid() == 0 {
		return os.Lchown(path, r.UID, r.GID)
	}
	return nil
}

func requireFreshServiceHome(home string) error {
	// Missing config beside old identity evidence is damage, not first install.
	for _, name := range []string{"first-access.json", "personal-space-registration.json", "multi-user-registration.json", "users.json", "spaces.json", "auth", "data"} {
		if _, err := os.Lstat(filepath.Join(home, name)); !errors.Is(err, os.ErrNotExist) {
			return errors.New("initial deployment configuration requires a fresh home")
		}
	}
	return nil
}
