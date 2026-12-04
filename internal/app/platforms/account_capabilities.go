package platforms

import (
	"context"
	"github.com/go-aie/teamx/internal/identity"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/permission"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
	"maps"
	"time"
)

// AccountCapabilities projects provider permission observations without probing
// credentials. The owner freezes the account/binding and rechecks before commit.
type AccountCapabilities struct {
	DeploymentStatus      map[string]map[string]string
	MaxAge                time.Duration
	Empty                 func(registry.Record, string, time.Time, bool) permission.PlatformResult
	ProjectMember         func(platform.AccessContext, string, *tool.Binding, uint64, permission.PlatformResult, platform.ReferenceCapabilities, []tool.ActionGrant, time.Time) permission.MemberResult
	Bind                  func(ConnectionRuntime) CapabilityRuntime
	ErrorCode             func(error) string
	AuthorizationRequired func(permission.PermissionCheck, []string) bool
	ValidReceipt          func(identity.MemberIdentity, string, platform.AccountIdentity, []tool.ActionGrant, *tool.ActionAuthorization, *permission.MemberResult) bool
}
type CapabilityRuntime struct {
	Check       func(context.Context, platform.CLIProfile, platform.AccountIdentity) (permission.PermissionCheck, error)
	SupportsPin func() bool
}

func (c *Catalog) AccountCapabilities(provider string) (*AccountCapabilities, bool) {
	if c != nil {
		for _, d := range c.definitions {
			if d.Type.Provider == provider && d.Capabilities != nil {
				return cloneAccountCapabilities(d.Capabilities), true
			}
		}
	}
	return nil, false
}

// DeploymentCapabilities contains selected static limitations for service status.
func (c *Catalog) DeploymentCapabilities(os string) map[string]string {
	result := map[string]string{}
	if c != nil {
		for _, d := range c.definitions {
			if d.Capabilities != nil {
				maps.Copy(result, d.Capabilities.DeploymentStatus[os])
			}
		}
	}
	return result
}
func cloneAccountCapabilities(a *AccountCapabilities) *AccountCapabilities {
	if a == nil {
		return nil
	}
	v := *a
	v.DeploymentStatus = maps.Clone(a.DeploymentStatus)
	for os, values := range v.DeploymentStatus {
		v.DeploymentStatus[os] = maps.Clone(values)
	}
	return &v
}
