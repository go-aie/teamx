// Package boot preserves the original TeamX CLI entry for source builds and
// external callers. Explicit application selections use boot/selected directly.
package boot

import (
	"io"

	"github.com/go-aie/teamx/boot/selected"
	"github.com/go-aie/teamx/builtin/application/auth/opencsg"
	gateway "github.com/go-aie/teamx/builtin/application/model-gateway/opencsg"
	"github.com/go-aie/teamx/extension"
	"github.com/go-aie/teamx/internal/app/deployment"
	"github.com/go-aie/teamx/internal/app/extensions"
	"github.com/go-aie/teamx/internal/room"
)

type ExitError = selected.ExitError

// Run retains the historical login and gateway supply independently of platforms.
func Run(c *extension.Composition, args []string, stdout, stderr io.Writer) error {
	c = extensions.WithLegacyDeployment(c, deployment.Catalog{
		Local: room.VerifyLocalPassword, External: opencsg.Login(), Gateway: gateway.Gateway(),
	})
	return selected.Run(c, args, stdout, stderr)
}
