package gitlab

import (
	"os"
	"strings"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlaboauth"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// Accounts reuses the deployment Source and its exact Use gates. It owns no
// grant state, token cache or refresh worker and has no CLI-profile capability.
type Accounts struct{}

func BindConnection() platforms.ConnectionRuntime {
	return platforms.ConnectionRuntime{Native: Accounts{}, Program: func(e platforms.ConnectionEnvironment, _ *platform.CLIProfile) (tool.Definition, error) {
		p, err := (Accounts{}).Program(e)
		return tool.Definition{Executable: p}, err
	}}
}

func (Accounts) Applications(source registry.OAuthApplicationSource, load func() (registry.Snapshot, error)) registry.OAuthApplicationSource {
	if source != nil {
		return source
	}
	return gitlaboauth.Personal{Load: load}
}
func (Accounts) Account(file registry.Snapshot, c registry.Record) (registry.Account, platform.Secret, error) {
	if c.Provider != "gitlab" {
		return registry.Account{}, platform.Secret{}, registry.ErrRequest
	}
	return registry.ResolveAccessAccount(file, c)
}
func (Accounts) Program(e platforms.ConnectionEnvironment) (string, error) {
	override := ""
	if e.Environment == nil {
		override = os.Getenv("TEAMX_GITLAB_BIN")
	} else {
		for _, entry := range e.Environment {
			if v, ok := strings.CutPrefix(entry, "TEAMX_GITLAB_BIN="); ok {
				override = v
				break
			}
		}
	}
	return tool.ResolveExecutableIn("teamx-gitlab", override, e.BinDir, e.Environment)
}

// CurrentApplication preserves the existing metadata-only version observation.
// Refresh/exchange/revoke still use the original bounded Source.Use.
func (Accounts) CurrentApplication(source registry.OAuthApplicationSource, saved registry.OAuthApplication) (registry.OAuthApplication, error) {
	if saved.Source == "" {
		return saved, source.Check(saved)
	}
	apps, err := source.Applications()
	if err != nil {
		return registry.OAuthApplication{}, err
	}
	for _, a := range apps {
		old := saved
		old.Version = a.Version
		if saved.Version <= a.Version && gitlaboauth.Equal(old, a) {
			return a, nil
		}
	}
	return registry.OAuthApplication{}, platform.ErrCredential
}
