package scion

import (
	"context"
	"errors"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/notification"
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
	// Task GETs use the verified credential directly. Review also runs native
	// business commands, so sharing there requires a pinned, isolated program.
	verified, _ := ctx.Value(taskReadVerificationKey{}).(*operationVerification)
	if verified == nil && e.RequireIsolation && e.ManagedProgram && execution.Execute != nil {
		verified, _ = ctx.Value(reviewVerificationKey{}).(*operationVerification)
	}
	if verified == nil {
		return scion.Prepare(ctx, e.DataRoot, a.URL, *a.CLIProfile, a.Identity, private, execution)
	}
	path, err := scion.Snapshot(e.DataRoot, a.URL, *a.CLIProfile, private)
	if err != nil {
		return nil, err
	}
	if err := verified.check(ctx, a, execution, path, func() error {
		return scion.VerifySnapshot(ctx, a.URL, *a.CLIProfile, a.Identity, path, execution)
	}); err != nil {
		return nil, err
	}
	return scion.ProgramValues(a.URL, path, execution), nil
}
func (Accounts) NativeErrorCode(code int, data []byte) string {
	return scion.NativeErrorCode(code, data)
}

func accountProcess() *platforms.AccountProcess {
	return &platforms.AccountProcess{Prepare: (Accounts{}).PrepareCredentials, OutputLimit: scion.MaxNotificationOutput, Error: accountProcessError}
}

func accountProcessError(code int, data []byte, preparation error) error {
	if preparation != nil {
		switch preparation.Error() {
		case "identity_mismatch":
			return errors.Join(notification.ErrConflict, notification.ErrIdentity)
		case "credential_unavailable", "credential_rejected":
			return platform.ErrCredential
		default:
			return notificationQueryError(preparation.Error())
		}
	}
	if code != 0 {
		if err := scion.TaskExecutionError(code, data); err != nil {
			if errors.Is(err, scion.ErrTaskPermission) {
				return errors.Join(err, notificationQueryError("permission_denied"))
			}
			return err
		}
		return notificationQueryError((Accounts{}).NativeErrorCode(code, data))
	}
	return nil
}
