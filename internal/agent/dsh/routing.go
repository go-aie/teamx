package dsh

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/go-aie/teamx/internal/modelrouting"
)

// CheckRouting applies to execution and validation, never to offline catalog reads.
func CheckRouting(m ModelConfig, p modelrouting.Plugin) error {
	if m.AutoProfile == "" {
		return nil
	}
	switch {
	case p.ID == "" || p.Source == "":
		return modelConfigError("auto_profile", "unavailable", "auto_profile requires a model routing extension")
	case m.Protocol != p.Protocol:
		return &ModelConfigError{Field: "auto_profile", Reason: "protocol", Expected: p.Protocol, message: "auto_profile requires " + p.Protocol}
	case m.ModelID != p.ModelID:
		return &ModelConfigError{Field: "auto_profile", Reason: "model_id", Expected: p.ModelID, message: "auto_profile requires model_id=" + p.ModelID}
	case !modelrouting.MatchBase(m.BaseURL, p.BaseURL):
		return &ModelConfigError{Field: "auto_profile", Reason: "base_url", Expected: p.BaseURL, message: "auto_profile requires base_url=" + p.BaseURL}
	case !slices.ContainsFunc(p.Profiles, func(v modelrouting.Profile) bool { return m.AutoProfile == v.Value }):
		return modelConfigError("auto_profile", "invalid", "unsupported auto_profile")
	}
	return nil
}

func (opts Options) routingDigest() string {
	if opts.Model.AutoProfile == "" {
		return ""
	}
	return opts.Routing.Digest()
}

func (opts Options) routingPath() string { return filepath.Join(opts.StateDir, "routing.mjs") }

func (opts Options) checkRouting() error {
	if err := CheckRouting(opts.Model, opts.Routing); err != nil {
		return err
	}
	if opts.Model.AutoProfile != "" && opts.Credential == nil {
		return errors.New("auto_profile requires a managed model credential")
	}
	return nil
}

type RoutingProof struct {
	Verified     bool   `json:"verified"`
	PluginSHA256 string `json:"plugin_sha256"`
}

func (opts Options) routingProof() (*RoutingProof, error) {
	if opts.Model.AutoProfile == "" {
		return nil, nil
	}
	path := filepath.Join(opts.Workspace, "routing.result")
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 64 {
		return nil, &ProbeError{"routing", "association_missing"}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, &ProbeError{"routing", "association_missing"}
	}
	switch string(data) {
	case "verified":
		return &RoutingProof{Verified: true, PluginSHA256: opts.routingDigest()}, nil
	case "headers_missing":
		return nil, &ProbeError{"routing", "headers_missing"}
	default:
		return nil, &ProbeError{"routing", "association_missing"}
	}
}

var (
	errRoutingRedirect = errors.New("model routing: redirect rejected after request; no forwarding")
	errRoutingTarget   = errors.New("model routing: unexpected target rejected before sending")
	errRoutingBypassed = errors.New("model routing: required transport bypassed")
)

// A generic ACP internal error alone does not establish a provider refusal.
func (opts Options) routingFailure(err error) error {
	var rpc *rpcError
	if opts.Model.AutoProfile == "" || !errors.As(err, &rpc) || rpc.Code != -32603 {
		return err
	}
	detail := rpc.Message + string(rpc.Data)
	prefix := opts.Routing.FailurePrefix
	switch {
	case strings.Contains(detail, prefix+"REDIRECT_REJECTED"):
		return errors.Join(err, errRoutingRedirect)
	case strings.Contains(detail, prefix+"TARGET_REJECTED"):
		return errors.Join(err, errRoutingTarget)
	case strings.Contains(detail, prefix+"TRANSPORT_BYPASSED"):
		return errors.Join(err, errRoutingBypassed)
	}
	return err
}
