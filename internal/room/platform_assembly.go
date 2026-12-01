package room

import (
	"sync"

	"github.com/go-aie/teamx/internal/app/platforms"
)

// Unconfigured internal consumers have no selected capabilities. The executable
// supplies its immutable catalog explicitly; no service imports the standard selection.
var emptyPlatformCatalog = sync.OnceValue(func() *platforms.Catalog {
	catalog, err := platforms.NewCatalog()
	if err != nil {
		panic(err)
	}
	return catalog
})
