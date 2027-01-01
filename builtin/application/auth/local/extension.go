// Package local selects TeamX managed password authentication.
package local

import (
	"github.com/go-aie/teamx/extension"
	"github.com/go-aie/teamx/internal/app/deployment"
	"github.com/go-aie/teamx/internal/app/extensions"
	"github.com/go-aie/teamx/internal/room"
)

func Extension() extension.Extension {
	return extensions.Application("auth-local", deployment.Catalog{Local: room.VerifyLocalPassword})
}
