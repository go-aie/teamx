package gitlab

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/gitlabauth"
	"github.com/go-aie/teamx/internal/platform/gitlaboauth"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// Accounts reuses the deployment Source and its exact Use gates. It owns no
// grant state, token cache or refresh worker and has no CLI-profile capability.
type Accounts struct{}

func BindConnection() platforms.ConnectionRuntime {
	a := Accounts{}
	return platforms.ConnectionRuntime{Native: a, OAuthAccess: &platforms.OAuthAccess{
		ValidateLogin: validateLogin, Connected: sourceAccountConnected, Applications: a.Applications, CurrentApplication: a.CurrentApplication, Account: a.Account,
		AllowAccess: func(account registry.Account) bool {
			return account.Authorization.CredentialID != "" && slices.Contains(strings.Fields(account.Authorization.Scopes), "api")
		},
		RefreshOutcome: gitlabauth.OAuthRefreshState, PrepareLogin: prepareLogin,
	}, AccountHTTP: a.ReadAccountHTTP, VerifyProject: a.VerifyProject, Program: func(e platforms.ConnectionEnvironment, _ *platform.CLIProfile) (tool.Definition, error) {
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

// AuthorizationURL keeps native endpoint and PKCE encoding with GitLab.
func (Accounts) AuthorizationURL(app registry.OAuthApplication, scopes []string, state, verifier string) string {
	challenge := sha256.Sum256([]byte(verifier))
	q := url.Values{"client_id": {app.ClientID}, "redirect_uri": {app.RedirectURI}, "response_type": {"code"}, "scope": {strings.Join(scopes, " ")}, "state": {state}, "code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"}}
	return app.Origin + "/oauth/authorize?" + q.Encode()
}
func (Accounts) VerifyApplicationOwnership(ctx context.Context, app registry.OAuthApplication, token platform.Secret, transport http.RoundTripper) ([]string, error) {
	remote, err := gitlab.OwnedApplications(ctx, app.Origin, token, transport)
	if err != nil {
		return nil, platform.ErrCredential
	}
	i := slices.IndexFunc(remote, func(a gitlab.UserApplication) bool {
		return a.ClientID == app.ClientID && a.RedirectURI == app.RedirectURI && a.Confidential
	})
	if i < 0 {
		return nil, platform.ErrCredential
	}
	return missingScopes(remote[i].Scopes, app.Scopes), nil
}
func missingScopes(available, requested []string) []string {
	if len(available) == 0 {
		return nil
	}
	var missing []string
	for _, scope := range requested {
		if !slices.Contains(available, scope) {
			missing = append(missing, scope)
		}
	}
	return missing
}
func (Accounts) MissingScopes(available, requested []string) []string {
	return missingScopes(available, requested)
}
func prepareServiceApplication(a registry.Application, redirect string) registry.Application {
	a.Source = gitlaboauth.ServiceSource
	if a.Status == "" {
		a.Status = "active"
	}
	if a.Scopes == nil {
		a.Scopes = []string{"api"}
	}
	if a.RedirectURI == "" {
		a.RedirectURI = redirect
	}
	return a
}
