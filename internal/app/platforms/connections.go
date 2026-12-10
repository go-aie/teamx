package platforms

import (
	"context"
	"encoding/json"
	"github.com/go-aie/teamx/internal/platform/registry"
	"net/http"
	"net/url"

	"github.com/go-aie/teamx/internal/app/platformtools"
	"github.com/go-aie/teamx/internal/execution/command"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// ConnectionEnvironment is fixed by Space startup, never by a browser request.
// Directory uses the original Space path checks and durable directory writer.
type ConnectionEnvironment struct {
	CommandExecution command.Run // explicitly selected for business CLI and internal verification
	RequireIsolation bool
	TempRoot         string
	DataRoot         string
	ManagedProgram   bool
	BinDir           string
	Environment      []string
	Scoped           bool
	Directory        func(relative string) (string, error)
}

// ConnectionRuntime is a selected capability bundle, not a common native
// client. Start is optional; providers without startup resources need no service.
// Account requests receive trusted environment snapshots at the call boundary.
type ConnectionRuntime struct {
	BrowserAuthorization BrowserAuthorizationRuntime
	VerifyProject        func(context.Context, string, string, platform.AccessCredential, http.RoundTripper) (int64, error)
	OAuthAccess          *OAuthAccess
	AccountHTTP          AccountHTTP
	AccountProcess       *AccountProcess
	Authentication       AuthenticationRuntime
	// NotificationRead accepts only the selected provider validated GET shapes.
	NotificationRead func(context.Context, registry.Account, platform.AccessCredential, http.RoundTripper, string, url.Values) (json.RawMessage, error)
	Start            func(ConnectionEnvironment) error
	VerifyIdentity   func(context.Context, ConnectionEnvironment, string, platform.CLIProfile) platform.Validation
	Program          func(ConnectionEnvironment, *platform.CLIProfile) (tool.Definition, error)
	Reads            platformtools.Reads
	Native           any
}

// AccountProcess is the selected account's bounded process adapter. The caller
// owns admission and the Call through preparation, process exit and cleanup.
// Program and environment use the same trusted Space binding as other tools.
type AccountProcess struct {
	Prepare     func(context.Context, ConnectionEnvironment, registry.Account, tool.Definition, string) (map[string]string, error)
	OutputLimit int
	Error       func(int, []byte, error) error
}
