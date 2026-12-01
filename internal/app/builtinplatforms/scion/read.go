package scion

import (
	"context"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func (Accounts) ListRepositories(ctx context.Context, run scion.NativeExecute, q scion.QueryScope, query, token string) (scion.RepositoryPage, error) {
	return scion.ListRepositories(ctx, run, q, query, token)
}
func (Accounts) PrepareCredentials(ctx context.Context, e platforms.ConnectionEnvironment, a registry.Account, execution tool.Definition, private string) (map[string]string, error) {
	return scion.Prepare(ctx, e.DataRoot, a.URL, *a.CLIProfile, a.Identity, private, execution)
}
func (Accounts) NativeErrorCode(code int, data []byte) string {
	return scion.NativeErrorCode(code, data)
}
