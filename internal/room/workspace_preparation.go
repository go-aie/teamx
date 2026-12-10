package room

import (
	"context"
	"time"
)

func runIsolatedPreparation(ctx context.Context, dir string, env map[string]string, executable string, args ...string) ([]byte, error) {
	return runPreparationCommand(ctx, dir, env, preparationCommandOptions{timeout: 5 * time.Minute, outputLimit: 64 << 10, isolated: true, retainFailureOutput: true}, executable, args...)
}
