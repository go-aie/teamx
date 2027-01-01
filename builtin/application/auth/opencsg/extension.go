// Package opencsg supplies OpenCSG login and session renewal.
package opencsg

import (
	"strings"

	"github.com/go-aie/teamx/extension"
	"github.com/go-aie/teamx/internal/app/deployment"
	"github.com/go-aie/teamx/internal/app/extensions"
	"github.com/go-aie/teamx/internal/authn"
	"github.com/go-aie/teamx/internal/authn/opencsg"
)

func Extension() extension.Extension {
	return extensions.Application("auth-opencsg", deployment.Catalog{External: Login()})
}

func Login() deployment.External {
	return deployment.External{Provider: "opencsg", DisplayName: "OpenCSG", Resolve: func(issuer, clientID string) (string, deployment.OpenProvider, error) {
		issuer = strings.TrimRight(issuer, "/")
		if err := opencsg.ValidateClient(issuer, clientID); err != nil {
			return "", nil, err
		}
		return issuer, func(secret string) (authn.Provider, error) {
			return opencsg.NewRenewable(issuer, clientID, secret, nil)
		}, nil
	}}
}
