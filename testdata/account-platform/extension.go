package accountplatform

import (
	"github.com/go-aie/teamx/extension"
	"github.com/go-aie/teamx/platform/account"
)

func Extension() extension.Extension {
	return extension.Extension{Name: "controlled", Accounts: []account.Declaration{Declaration("controlled", Endpoint{Provider: "controlled"})}}
}
