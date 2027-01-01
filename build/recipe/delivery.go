package recipe

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// This static ownership description is shared with the packaging projections.
// Versions and download sources remain exclusively in the dependency locks.
//
//go:embed platform-delivery.json
var platformDeliveryJSON []byte

//go:embed supply.json
var supplyJSON []byte

type supplyPolicy struct {
	Profiles map[string][]string `json:"profiles"`
	Targets  []string            `json:"targets"`
}

var supplies = func() supplyPolicy {
	var s supplyPolicy
	if err := json.Unmarshal(supplyJSON, &s); err != nil {
		panic(err)
	}
	return s
}()

const routingPrefix = "github.com/go-aie/teamx/builtin/modelrouting/"

var deliveryName = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)

// The module path follows the trusted type ID. Short extension names are
// checked separately and never accepted as plugin IDs.
const applicationPrefix = "github.com/go-aie/teamx/builtin/application/"

func applicationPath(id string) string { return applicationPrefix + strings.TrimPrefix(id, "teamx/") }

type applicationPlugins []string

func (ids *applicationPlugins) UnmarshalJSON(raw []byte) error {
	if bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return fmt.Errorf("application_plugins cannot be null")
	}
	return json.Unmarshal(raw, (*[]string)(ids))
}

func (ids applicationPlugins) validate(entries map[string]string) error {
	for i, id := range ids {
		if entries[id] == "" || i > 0 && ids[i-1] >= id {
			return fmt.Errorf("unknown, duplicate or unsorted application plugin %q", id)
		}
		if provider, ok := strings.CutPrefix(id, "teamx/model-gateway/"); ok && !slices.Contains(ids, "teamx/auth/"+provider) {
			return fmt.Errorf("%s requires a matching login provider", id)
		}
	}
	return nil
}

type productDefault struct {
	ApplicationPlugins applicationPlugins `json:"application_plugins,omitzero"`
	Supply             string             `json:"supply"`
	ServiceTargets     []string           `json:"service_targets"`
	ModelRouting       string             `json:"model_routing,omitempty"`
	Platforms          []string           `json:"platforms"`
	ResourceVariant    string             `json:"resource_variant"`
}

func (p *productDefault) UnmarshalJSON(raw []byte) error {
	type value productDefault
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	return d.Decode((*value)(p))
}

type deliveryEntry struct {
	Dependency string    `json:"dependency"`
	Programs   []Program `json:"programs"`
}
type deliveryPolicy struct {
	ApplicationPluginEntries map[string]string         `json:"application_plugin_entries"`
	ModelRoutingEntries      map[string]string         `json:"model_routing_entries"`
	SchemaVersion            int                       `json:"schema_version"`
	ProductDefaults          map[string]productDefault `json:"product_defaults,omitempty"`
	DefaultPlatforms         []string                  `json:"default_platforms"`
	Platforms                map[string]deliveryEntry  `json:"platforms"`
}

func parseDeliveryPolicy(raw []byte) deliveryPolicy {
	var p deliveryPolicy
	if err := json.Unmarshal(raw, &p); err != nil || (p.SchemaVersion < 1 || p.SchemaVersion > 3) || len(p.Platforms) == 0 {
		panic("invalid platform delivery description")
	}
	if p.SchemaVersion == 1 {
		// The legacy description had only the original selected/full set.
		for name := range p.Platforms {
			p.DefaultPlatforms = append(p.DefaultPlatforms, name)
		}
		slices.Sort(p.DefaultPlatforms)
	}
	if p.DefaultPlatforms == nil || !slices.IsSorted(p.DefaultPlatforms) {
		panic("missing or unsorted default platforms")
	}
	for i, name := range p.DefaultPlatforms {
		if _, ok := p.Platforms[name]; !ok || i > 0 && p.DefaultPlatforms[i-1] == name {
			panic("invalid default platform")
		}
	}

	if p.SchemaVersion == 3 && (p.ModelRoutingEntries == nil || len(p.ProductDefaults) == 0) {
		panic("missing product defaults or routing entries")
	}
	routes := make(map[string]bool)
	for id, path := range p.ModelRoutingEntries {
		_, platform := p.Platforms[id]
		if !deliveryName.MatchString(id) || platform || routes[path] || !strings.HasPrefix(path, routingPrefix) || !deliveryName.MatchString(strings.TrimPrefix(path, routingPrefix)) {
			panic("invalid model routing entry")
		}
		routes[path] = true
	}
	for id, name := range p.ApplicationPluginEntries {
		kind, provider, ok := strings.Cut(strings.TrimPrefix(id, "teamx/"), "/")
		if !ok || !strings.HasPrefix(id, "teamx/") || (kind != "auth" && kind != "model-gateway") || !deliveryName.MatchString(provider) || name != kind+"-"+provider || p.ModelRoutingEntries[name] != "" {
			panic("invalid application plugin entry")
		}
		if _, ok := p.Platforms[name]; ok {
			panic("conflicting application plugin entry")
		}
	}
	for profile, entry := range p.ProductDefaults {
		if entry.ApplicationPlugins != nil {
			slices.Sort(entry.ApplicationPlugins)
			if err := entry.ApplicationPlugins.validate(p.ApplicationPluginEntries); err != nil {
				panic(err)
			}
		}
		if p.SchemaVersion < 3 {
			entry.Supply = profile
			p.ProductDefaults[profile] = entry
		}
		if !deliveryName.MatchString(profile) || supplies.Profiles[entry.Supply] == nil ||
			(p.SchemaVersion == 3 && (entry.ServiceTargets == nil || entry.ModelRouting != "" && p.ModelRoutingEntries[entry.ModelRouting] == "")) ||
			entry.Platforms == nil || !slices.IsSorted(entry.Platforms) ||
			(entry.ResourceVariant != "legacy-full/v1" && entry.ResourceVariant != "selected/v1") {
			panic("invalid product default: " + profile)
		}
		for i, target := range entry.ServiceTargets {
			if !slices.Contains(supplies.Targets, target) || slices.Contains(entry.ServiceTargets[:i], target) {
				panic("invalid service target: " + profile)
			}
		}
		for i, name := range entry.Platforms {
			if _, ok := p.Platforms[name]; !ok || i > 0 && entry.Platforms[i-1] == name {
				panic("invalid product platform: " + profile)
			}
		}
	}
	return p
}

var deliveryDescription = parseDeliveryPolicy(platformDeliveryJSON)
var platformDelivery = deliveryDescription.Platforms
var defaultPlatforms = slices.Clone(deliveryDescription.DefaultPlatforms)

// Ordinary source builds expose the full product selection. Historical recipes
// and manifests still use defaultPlatforms, independent of product defaults.
var developmentPlatforms = func() []string {
	if full, ok := deliveryDescription.ProductDefaults["full"]; ok {
		return slices.Clone(full.Platforms)
	}
	return slices.Clone(defaultPlatforms)
}()

func platformNames() []string {
	result := make([]string, 0, len(platformDelivery))
	for name := range platformDelivery {
		result = append(result, name)
	}
	slices.Sort(result)
	return result
}

// Programs derives the selected Go helpers regardless of CLI supply mode.
func Programs(n Normalized) []Program {
	result := []Program{}
	for _, platform := range n.Composition.Platforms {
		result = append(result, platformDelivery[platform].Programs...)
	}
	return result
}

// The legacy recipe field describes the supply set even for an empty recipe.
// Exact per-platform dependencies are recorded separately in the delivery plan.
func platformProgramSupply(supply string) string {
	for _, platform := range platformDelivery {
		if platform.Dependency != "" && slices.Contains(supplies.Profiles[supply], platform.Dependency) {
			return "bundled"
		}
	}
	return "host"
}
