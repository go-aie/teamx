package srt

import (
	_ "embed"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// NetworkConfig belongs to the deployment, never to a Space or a runtime
// descriptor. It grants web access only to member Sessions.
type NetworkConfig struct {
	Policy         string   `toml:"policy"`
	AllowedDomains []string `toml:"allowed_domains"`
}

var domainName = regexp.MustCompile(`^([a-zA-Z0-9]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?\.)+[a-zA-Z]([a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?$`)

func (n NetworkConfig) Validate() error {
	switch n.Policy {
	case "restricted", "public":
		if n.AllowedDomains != nil {
			return errors.New("deployment.network.allowed_domains requires policy allowlist")
		}
	case "allowlist":
		if len(n.AllowedDomains) == 0 {
			return errors.New("deployment.network.allowed_domains must not be empty for policy allowlist")
		}
		for i, raw := range n.AllowedDomains {
			host := strings.ToLower(raw)
			if len(raw) > 253 || !domainName.MatchString(raw) || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".invalid") {
				return fmt.Errorf("deployment.network.allowed_domains[%d] must be an exact external DNS name without scheme, port or wildcard", i)
			}
		}
	default:
		return errors.New("deployment.network.policy must be restricted, allowlist or public")
	}
	return nil
}

// WithNetwork leaves the runtime verification cache independent of deployment
// settings. Each Session fingerprints its actual grants and supervisor below.
func (f *Factory) WithNetwork(n NetworkConfig) (*Factory, error) {
	if err := n.Validate(); err != nil {
		return nil, err
	}
	if n.Policy != "restricted" && strings.Count(supervisor, initializeSRT) != 1 {
		return nil, errors.New("SRT web policy requires a compatible supervisor")
	}
	next := *f
	next.network = NetworkConfig{Policy: n.Policy}
	for _, host := range n.AllowedDomains {
		next.network.AllowedDomains = append(next.network.AllowedDomains, strings.ToLower(host))
	}
	return &next, nil
}

// Keep the original supervisor byte-for-byte for existing restricted Sessions.
// The optional initialization is part of the expanded Session policy identity.
//
//go:embed network.mjs
var networkInit string

const initializeSRT = "await manager.initialize(config.Policy);"

var networkSupervisor = networkInit + strings.Replace(supervisor, initializeSRT, "await initializeWeb(manager, config.Policy, routes);", 1)

func (n NetworkConfig) apply(p *policy) {
	if n.Policy == "" || n.Policy == "restricted" {
		return
	}
	p.web = true
	// Only public uses the pinned SRT's decision callback. Explicit endpoint
	// admission remains mandatory before either policy can add destinations.
	p.Network.StrictAllowlist = n.Policy != "public"
	for _, host := range n.AllowedDomains {
		p.Network.AllowedDomains = append(p.Network.AllowedDomains, host+":80", host+":443")
	}
}

// SupportsCredentialChannel does not grant connectivity. Check the deployment's
// extra web policy, never the set of registered model and callback endpoints.
func (f *Factory) SupportsCredentialChannel(host string) bool {
	return domainName.MatchString(host) && (f.network.Policy == "public" ||
		f.network.Policy == "allowlist" && slices.Contains(f.network.AllowedDomains, host))
}

// The supervisor consumes its own config on fd 3. Only opted-in sessions
// map the private socket on fd 4 to fd 3 in the child. Keep both older
// supervisors unchanged so frozen sessions retain their exact identities.
var credentialSupervisor = strings.Replace(networkSupervisor, "stdio: 'inherit'", "stdio: ['inherit', 'inherit', 'inherit', 4]", 1)

func (p policy) supervisor() string {
	if p.credentialHost != "" {
		return credentialSupervisor
	}
	if p.web {
		return networkSupervisor
	}
	return supervisor
}
