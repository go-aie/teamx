// Package gmail declares optional personal Gmail OAuth and read-only tools.
package gmail

import (
	"github.com/go-aie/teamx/extension"
	implementation "github.com/go-aie/teamx/internal/app/builtinplatforms/gmail"
	"github.com/go-aie/teamx/internal/app/extensions"
)

func Extension() extension.Extension {
	return extensions.Platform("gmail", implementation.Definition)
}
