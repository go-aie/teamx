package room

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"sync"

	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/registry"
	"github.com/go-aie/teamx/internal/platform/tool"
)

func (m *roomManager) accountQueryPrepared(parent context.Context, owner RoomIdentity, account registry.Account) func(context.Context, func(context.Context, platforms.PreparedAccount) error) error {
	runtime := m.connectionProviders[account.Identity.Provider].Runtime
	if runtime.AccountProcess == nil || runtime.AccountProcess.Prepare == nil || runtime.Program == nil || account.CLIProfile == nil {
		return nil
	}
	environment := m.platformExecutionEnvironment()
	transport := m.platformHTTP
	return func(ctx context.Context, request func(context.Context, platforms.PreparedAccount) error) error {
		if request == nil {
			return ErrRequest
		}
		use, cancel := context.WithCancel(ctx)
		defer cancel()
		stop := context.AfterFunc(parent, cancel)
		defer stop()
		if parent.Err() != nil {
			return parent.Err()
		}
		if use.Err() != nil {
			return use.Err()
		}
		m.mu.Lock()
		current, _, err := m.resolvePlatformAccountLocked(owner, account.PlatformID, account.Identity.Provider, ctx.Value(collaborationAccountKey{}) == true)
		if err == nil && !reflect.DeepEqual(current, account) {
			err = ErrConflict
		}
		m.mu.Unlock()
		if err != nil {
			return err
		}
		execution, err := runtime.Program(environment, account.CLIProfile)
		if err != nil {
			return accountExecutionError("cli_unavailable")
		}
		private, err := platform.PrivateTemp(m.config.platformTempRoot, "teamx-account-api-")
		if err != nil {
			return accountExecutionError("credential_unavailable")
		}
		defer os.RemoveAll(private)
		values, err := runtime.AccountProcess.Prepare(use, environment, account, execution, private)
		if err != nil {
			return err
		}
		if use.Err() != nil {
			return use.Err()
		}
		return request(use, platforms.PreparedAccount{Values: values, Transport: transport})
	}
}

// Native output is discarded on failure; stderr never crosses diagnostics.
type accountExecutionError string

func (e accountExecutionError) Error() string            { return string(e) }
func (e accountExecutionError) NotificationCode() string { return string(e) }

type accountOutput struct {
	mu       sync.Mutex
	data     []byte
	limit    int
	cancel   context.CancelFunc
	overflow bool
}

func (b *accountOutput) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if len(b.data)+len(p) > b.limit {
		b.overflow = true
		b.cancel()
		return 0, errors.New("output_limit")
	}
	b.data = append(b.data, p...)
	return len(p), nil
}

// The enclosing query/Selection owns the Call and its subject checks. Each use
// is tied to that Call's context and frozen account, with no subscription gate.
func (m *roomManager) accountQueryExecute(parent context.Context, owner RoomIdentity, account registry.Account) func(context.Context, ...string) ([]byte, error) {
	runtime := m.connectionProviders[account.Identity.Provider].Runtime
	if runtime.AccountProcess == nil || runtime.Program == nil || account.CLIProfile == nil {
		return nil
	}
	environment := m.platformExecutionEnvironment()
	return func(ctx context.Context, args ...string) ([]byte, error) {
		use, cancel := context.WithCancel(ctx)
		defer cancel()
		stop := context.AfterFunc(parent, cancel)
		defer stop()
		if parent.Err() != nil {
			return nil, parent.Err()
		}
		if err := use.Err(); err != nil {
			return nil, err
		}
		m.mu.Lock()
		current, _, err := m.resolvePlatformAccountLocked(owner, account.PlatformID, account.Identity.Provider, ctx.Value(collaborationAccountKey{}) == true)
		if err == nil && !reflect.DeepEqual(current, account) {
			err = ErrConflict
		}
		m.mu.Unlock()
		if err != nil {
			return nil, err
		}
		return m.runAccountProcess(use, account, runtime, environment, args)
	}
}

// Both query and notification owners retain their original Call until Run has
// joined the child and removed its private credential directory.
func (m *roomManager) runAccountProcess(ctx context.Context, account registry.Account, runtime platforms.ConnectionRuntime, environment platforms.ConnectionEnvironment, args []string) ([]byte, error) {
	adapter := runtime.AccountProcess
	if adapter == nil || adapter.Prepare == nil || adapter.Error == nil || adapter.OutputLimit <= 0 || adapter.OutputLimit > 16<<20 || runtime.Program == nil || account.CLIProfile == nil {
		return nil, ErrRequest
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	execution, err := runtime.Program(environment, account.CLIProfile)
	if err != nil {
		return nil, accountExecutionError("cli_unavailable")
	}
	use, cancel := context.WithCancel(ctx)
	defer cancel()
	out := &accountOutput{limit: adapter.OutputLimit, cancel: cancel}
	stderr := &accountOutput{limit: 64 << 10, cancel: cancel}
	var preparation error
	p := tool.Process{TempRoot: m.config.platformTempRoot, Definition: execution, Output: out, Error: stderr, Prepare: func(ctx context.Context, private string) (map[string]string, error) {
		values, e := adapter.Prepare(ctx, environment, account, execution, private)
		preparation = e
		return values, e
	}}
	code := p.Run(use, args)
	if preparation != nil {
		return nil, adapter.Error(code, out.data, preparation)
	}
	if out.overflow || stderr.overflow {
		return nil, accountExecutionError("output_limit")
	}
	if use.Err() != nil {
		return nil, use.Err()
	}
	if code != 0 {
		return nil, adapter.Error(code, out.data, nil)
	}
	return out.data, nil
}

func (m *roomManager) accountQueryRead(parent context.Context, owner RoomIdentity, a registry.Account) platforms.AccountRead {
	if m.connectionProviders[a.Identity.Provider].Runtime.AccountHTTP == nil {
		return nil
	}
	read := m.sourceAccountRead(owner, a)
	return func(ctx context.Context, path string, q url.Values, h http.Header, limit int64) (platforms.SelectionHTTPResponse, error) {
		use, cancel := context.WithCancel(ctx)
		defer cancel()
		stop := context.AfterFunc(parent, cancel)
		defer stop()
		if parent.Err() != nil {
			return platforms.SelectionHTTPResponse{}, parent.Err()
		}
		return read(use, path, q, h, limit)
	}
}
