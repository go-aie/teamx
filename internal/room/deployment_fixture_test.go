package room

import (
	"io"

	"github.com/go-aie/teamx/builtin/application/auth/opencsg"
	gateway "github.com/go-aie/teamx/builtin/application/model-gateway/opencsg"
	"github.com/go-aie/teamx/internal/app/deployment"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/authn"
)

func testApplication() Application {
	return Application{Deployment: deployment.Catalog{Local: VerifyLocalPassword, External: opencsg.Login(), Gateway: gateway.Gateway()}}
}

func hostedTestApplication() Application {
	app := testApplication()
	app.Deployment.External = deployment.External{
		Provider: "fixture", DisplayName: "Example Login",
		Resolve: func(string, string) (string, deployment.OpenProvider, error) {
			return "https://hub.example", func(string) (authn.Provider, error) { return hostedProviderFixture{}, nil }, nil
		},
	}
	app.Deployment.Gateway.Provider = "fixture"
	app.Deployment.Gateway.Open = func(string) (deployment.GatewaySource, error) { return &oauthModelGatewayFixture{}, nil }
	return app
}

func (a externalAuthConfig) provider() (authn.Provider, error) {
	var c startupConfig
	c.Deployment.Mode, c.Deployment.Authentication = "multi-user", a
	if err := c.resolveLogin(testApplication().Deployment); err != nil {
		return nil, err
	}
	var f spaceFactories
	err := c.bindLogin(&f)
	return f.provider, err
}

func RunWithCatalog(args []string, out, stderr io.Writer, catalog *platforms.Catalog) error {
	app := testApplication()
	app.Platforms = catalog
	return app.Run(args, out, stderr)
}

func runAccessInit(args []string, out, stderr io.Writer) error {
	return testApplication().runAccessInit(args, out, stderr)
}

func runUserManagement(args []string, out, stderr io.Writer) error {
	return hostedTestApplication().runUserManagement(args, out, stderr)
}
