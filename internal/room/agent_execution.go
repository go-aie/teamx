package room

import (
	"context"
	"errors"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/agent/srt"
)

func (c startupConfig) validateDeploymentNetwork() error {
	if c.Deployment.Network == nil {
		return nil
	}
	if c.Deployment.Mode != "multi-user" {
		return errors.New("deployment.network requires multi-user mode")
	}
	return c.Deployment.Network.Validate()
}

// Deployment assembly is the only place that knows the chosen implementation.
// Space settings and Agent requests cannot choose a launcher or weaken policy.
func selectAgentExecution(ctx context.Context, c *startupConfig, plannedEndpoint ...string) error {
	if err := checkDeploymentRoot(*c); err != nil {
		return err
	}
	if c.Deployment.Mode != "" && c.Deployment.Mode != "personal" {
		if c.Deployment.Mode != "multi-user" {
			return errors.New("unsupported deployment mode")
		}
		if runtime.GOOS != "linux" {
			return errors.New("multi-user deployment requires Linux")
		}
		if c.Deployment.Execution.Kind != "srt" {
			return errors.New("multi-user deployment requires SRT execution")
		}
		if err := c.Deployment.Authentication.validateAdmission(); err != nil {
			return err
		}
		// Development installations may exercise the complete hosted combination
		// before release acceptance. Keep the release gate independent of runtime
		// settings, and continue through every SRT check below.
		if !multiUserDevelopmentBuild(distributionVersion) {
			return errors.New("multi-user deployment is not available in release builds before execution/toolchain and authentication acceptance")
		}
	}
	switch c.Deployment.Execution.Kind {
	case "", "native":
		if c.Deployment.Execution.Manifest != "" {
			return errors.New("native execution does not accept an SRT manifest")
		}
		c.execution = nil // original native execution; no SRT IO or initialization
		return nil
	case "srt":
		if c.Access.LoginEnabled != nil && !*c.Access.LoginEnabled {
			return errors.New("isolated execution requires authenticated access")
		}
		if !filepath.IsAbs(c.Deployment.Execution.Manifest) {
			return errors.New("SRT execution requires an absolute deployment manifest")
		}
		config, err := srt.ReadConfig(c.Deployment.Execution.Manifest)
		if err != nil {
			return err
		}
		protectSRTDeploymentRoots(&config, *c)
		selected := srt.New(config)
		if c.Deployment.Network != nil {
			selected, err = selected.WithNetwork(*c.Deployment.Network)
			if err != nil {
				return err
			}
		}
		if err := selected.Check(ctx); err != nil {
			return err
		}
		for _, raw := range plannedEndpoint {
			if _, err := selected.RouteEndpoint(raw); err != nil {
				return err
			}
			// Port zero cannot be part of stable recovery/configuration.
			if strings.HasSuffix(raw, ":0") {
				return errors.New("SRT requires a stable internal callback port")
			}
			found := false
			for _, approved := range config.Endpoints {
				a, _ := url.Parse(approved)
				b, _ := url.Parse(raw)
				if a != nil && b != nil && a.Scheme == b.Scheme && a.Host == b.Host {
					found = true
				}
			}
			if !found {
				return errors.New("internal callback endpoint is outside SRT deployment authority")
			}
		}
		c.execution = selected
		if c.Runtime != nil {
			// Inspect the installed launcher before opening business listeners.
			// This uses no model credential and warms the shared version result.
			binding := agent.ExecutionBinding{UserID: "deployment", SpaceID: "runtime-inspection", Probe: true}
			if err := inspectExecutionLauncher(ctx, selected.ForSpace(binding.UserID, binding.SpaceID), binding, c.Runtime); err != nil {
				c.execution = nil
				return err
			}
		}
		return nil
	default:
		return errors.New("unsupported Agent execution implementation")
	}
}

func inspectExecutionLauncher(ctx context.Context, execution agent.ExecutionFactory, binding agent.ExecutionBinding, launcher *teamRuntime) error {
	_, err := inspectSelectedRuntime(ctx, dsh.Options{Execution: execution, ExecutionBinding: binding,
		BinaryPath: launcher.DSH.BinaryPath, BinaryArgs: launcher.DSH.BinaryArgs, Artifact: launcher.DSH.Artifact})
	return err
}

func multiUserDevelopmentBuild(version string) bool {
	return version == "dev" || strings.HasPrefix(version, "dev-")
}
