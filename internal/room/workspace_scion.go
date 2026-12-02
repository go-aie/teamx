package room

import (
	"context"
	"time"

	"github.com/go-aie/teamx/internal/platform"
)

func (m *roomManager) scionWorkspaceExecute(owner RoomIdentity, w workspaceConfig, run platform.Execute) platform.Execute {
	return m.platformWorkspaceExecute(owner, w, run)
}

func runScionPreparation(ctx context.Context, dir string, env map[string]string, executable string, args ...string) ([]byte, error) {
	return runPreparationCommand(ctx, dir, env, preparationCommandOptions{timeout: 5 * time.Minute, outputLimit: 64 << 10, isolated: true}, executable, args...)
}
