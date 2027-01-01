//go:build darwin || linux

package room

import (
	"context"
	"io"

	"github.com/go-aie/teamx/internal/app/platforms"
)

func runService(args []string, stdout, stderr io.Writer, catalogs ...*platforms.Catalog) error {
	app := testApplication()
	if len(catalogs) > 0 {
		app.Platforms = catalogs[0]
	}
	return app.runService(args, stdout, stderr)
}

func runServiceWithManager(args []string, stdout, stderr io.Writer, runner serviceRunner) error {
	return testApplication().runServiceWithManager(args, stdout, stderr, runner)
}

func restoreServiceBackup(ctx context.Context, r serviceRegistration, source string) error {
	return testApplication().restoreServiceRecovery(ctx, r, source, false)
}

func readServiceInitialConfig(path string) (*serviceInitialConfig, error) {
	return testApplication().readServiceInitialConfig(path)
}

func verifyServiceRestoreContext(ctx context.Context, source string, r serviceRegistration) (serviceBackup, error) {
	return testApplication().verifyServiceRecovery(ctx, source, r, false)
}
