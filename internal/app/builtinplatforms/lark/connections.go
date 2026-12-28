package lark

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/lark"
	"github.com/go-aie/teamx/internal/platform/readcursor"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// ConnectionRuntime retains the one native factory shared by account checks,
// authorization, readers and notification collectors in this Space.
type ConnectionRuntime struct {
	clients *lark.ClientFactory
	pages   readcursor.Codec
}

func NewConnectionRuntime(clients *lark.ClientFactory) *ConnectionRuntime {
	if clients == nil {
		clients = lark.NewClientFactory(lark.AccountRequestInterval, time.Second, time.Minute)
	}
	return &ConnectionRuntime{clients: clients, pages: readcursor.New()}
}

// ManagedProgram observes the already selected factory without program resolution.
func (r *ConnectionRuntime) ManagedProgram() bool { return r.clients.ManagedProgram() }

func (r *ConnectionRuntime) Start(e platforms.ConnectionEnvironment) error {
	clients := r.clients
	var err error
	if e.BinDir != "" || e.Scoped {
		value := func(name string) string {
			if e.Environment == nil {
				return os.Getenv(name)
			}
			for _, entry := range e.Environment {
				if v, ok := strings.CutPrefix(entry, name+"="); ok {
					return v
				}
			}
			return ""
		}
		executable, selectErr := tool.ResolveExecutableIn("lark-cli", value("TEAMX_LARK_BIN"), e.BinDir, e.Environment)
		if errors.Is(selectErr, exec.ErrNotFound) {
			// Optional CLI absence is reported on invocation, not Space startup.
			self, selfErr := os.Executable()
			if selfErr != nil {
				return selfErr
			}
			executable, selectErr = filepath.Join(filepath.Dir(self), "lark-cli"), nil
		}
		if selectErr != nil {
			return fmt.Errorf("Lark CLI dependency unavailable: %w", selectErr)
		}
		clients, err = clients.WithExecutable(executable)
		if err != nil {
			return err
		}
	}
	if e.Scoped {
		if e.Directory == nil {
			return fmt.Errorf("lark: Space directory binding missing")
		}
		temp, err := e.Directory("platform-tmp")
		if err != nil {
			return err
		}
		clients, err = clients.WithTemporaryRoot(temp)
		if err != nil {
			return err
		}
		storage, err := e.Directory("platform-cli/lark")
		if err != nil {
			return err
		}
		clients, err = clients.WithStorage(storage, clients.Executable(platform.CLIProfile{}))
		if err != nil {
			return err
		}
	}
	r.clients = clients
	return nil
}

func (r *ConnectionRuntime) VerifyIdentity(ctx context.Context, origin string, p platform.CLIProfile) platform.Validation {
	return r.clients.VerifyIdentity(ctx, origin, p)
}
func (r *ConnectionRuntime) Discover(ctx context.Context, executable, brand string) (lark.Discovery, error) {
	return r.clients.Discover(ctx, executable, brand)
}
func (r *ConnectionRuntime) Verify(ctx context.Context, p platform.CLIProfile) (platform.Validation, error) {
	c, err := r.clients.New(p)
	if err != nil {
		return platform.Validation{}, err
	}
	return c.Verify(ctx)
}
func (r *ConnectionRuntime) CheckPermissions(ctx context.Context, p platform.CLIProfile, account platform.AccountIdentity) (lark.PermissionCheck, error) {
	return r.clients.CheckPermissions(ctx, p, account)
}

// BindAccounts wraps the same native object, including test/extension account
// implementations, without constructing a second client factory.
func BindAccounts(r interface {
	Start(platforms.ConnectionEnvironment) error
	VerifyIdentity(context.Context, string, platform.CLIProfile) platform.Validation
}) platforms.ConnectionRuntime {
	var reads platformtools.Reads
	if reader, ok := r.(interface{ Reads() platformtools.Reads }); ok {
		reads = reader.Reads()
	}
	return platforms.ConnectionRuntime{Start: r.Start, Native: r, Reads: reads,
		VerifyIdentity: func(ctx context.Context, _ platforms.ConnectionEnvironment, origin string, p platform.CLIProfile) platform.Validation {
			return r.VerifyIdentity(ctx, origin, p)
		},
	}
}

func (r *ConnectionRuntime) Login(ctx context.Context, p platform.CLIProfile, ready func(string, string)) (lark.LoginResult, error) {
	return r.clients.Login(ctx, p, ready)
}
func (r *ConnectionRuntime) Logout(ctx context.Context, p platform.CLIProfile) error {
	return r.clients.Logout(ctx, p)
}
func (r *ConnectionRuntime) ConfigureApplication(ctx context.Context, executable, brand string, ready func(lark.SetupProgress)) (lark.SetupResult, error) {
	return r.clients.ConfigureApplication(ctx, executable, brand, ready)
}

// MessageReader binds a native reader to this runtime's queues and storage.
// It is used by the selected notification adapter, never exposed to core.
func (r *ConnectionRuntime) MessageReader(p platform.CLIProfile) (lark.MessageReader, error) {
	return r.clients.New(p)
}
