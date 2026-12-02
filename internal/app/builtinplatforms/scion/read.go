package scion

import (
	"context"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/scion"
	scionsettings "github.com/go-aie/teamx/internal/platform/scion/settings"
	sciontypes "github.com/go-aie/teamx/internal/platform/scion/types"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func (Accounts) ListRepositories(ctx context.Context, run scionsettings.NativeExecute, q scionsettings.QueryScope, query, token string) (sciontypes.RepositoryPage, error) {
	return scion.ListRepositories(ctx, run, q, query, token)
}
func (Accounts) PrepareCredentials(ctx context.Context, e platforms.ConnectionEnvironment, a registry.Account, execution tool.Definition, private string) (map[string]string, error) {
	return scion.Prepare(ctx, e.DataRoot, a.URL, *a.CLIProfile, a.Identity, private, execution)
}
func (Accounts) NativeErrorCode(code int, data []byte) string {
	return scion.NativeErrorCode(code, data)
}
