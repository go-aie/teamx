package room

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/go-aie/teamx/internal/app/platforms"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func runPlatformsCLIWithCatalog(ctx context.Context, args []string, stdout, stderr io.Writer, env func(string) string, catalog *platforms.Catalog) error {
	if len(args) > 0 && args[0] == "upgrade" {
		return runPlatformsUpgradeWithCatalog(args, stdout, stderr, catalog)
	}
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		return writeOutput(stdout, []byte(platformDirectoryHelp(catalog)))
	}
	if cmd, ok := catalog.QueryCommand(args[0]); ok {
		return runAccountQueryCLI(ctx, args[1:], stdout, stderr, env, &http.Client{Timeout: 45 * time.Second}, cmd)
	}
	timeout := 5 * time.Second
	if len(args) > 0 && args[0] == "member" {
		timeout = 45 * time.Second // Includes bounded metadata verification and settlement.
	}
	return runPlatformConnectClient(ctx, args, stdout, stderr, env, &http.Client{Timeout: timeout}, catalog)
}
func runPlatformConnectClient(ctx context.Context, args []string, stdout, stderr io.Writer, env func(string) string, h *http.Client, catalogs ...*platforms.Catalog) error {
	var catalog *platforms.Catalog
	if len(catalogs) > 0 {
		catalog = catalogs[0]
	}
	if len(args) > 0 {
		if cmd, ok := catalog.QueryCommand(args[0]); ok {
			return runAccountQueryCLI(ctx, args[1:], stdout, stderr, env, h, cmd)
		}
	}
	if len(args) > 0 && args[0] == "selection" {
		return runPlatformSelectionCLIWithCatalog(ctx, args[1:], stdout, stderr, env, h, catalog)
	}
	if len(args) > 0 && args[0] == "member" {
		return runPlatformMemberCLIWithCatalog(ctx, args, stdout, stderr, env, h, catalog)
	}
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		return writeOutput(stdout, []byte(platformDirectoryHelp(catalog)))
	}
	action := args[0]
	args = args[1:]
	if action == "connect" {
		if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
			return writeOutput(stdout, []byte(platformConnectDirectory))
		}
		action, args = args[0], args[1:]
		if action != "start" && action != "authorize" && action != "status" && action != "wait" && action != "cancel" && action != "notify" && action != "acknowledge" {
			return ErrRequest
		}
	} else if action != "skill" && action != "list" {
		return ErrRequest
	}
	f := flag.NewFlagSet("platforms "+action, flag.ContinueOnError)
	f.SetOutput(stderr)
	f.Usage = func() {
		help, _ := platformConnectHelpWithCatalog(action, catalog)
		_ = writeOutput(stdout, []byte(help))
	}
	req := platformConnectRequest{}
	if action == "skill" {
		f.StringVar(&req.Topic, "topic", "", "configuration, notifications, tools or selection; unfiltered setup includes provider routes")
		f.StringVar(&req.Provider, "provider", "", "selected compiled provider; omit for all selected providers")
	}
	input := platformConnectInput{}
	var nativeFlags []func() json.RawMessage
	notify := ""
	timeout := 20 * time.Second
	// Register only fields supported by this operation so none can be ignored.
	if action == "start" || action == "authorize" || action == "status" || action == "wait" || action == "cancel" || action == "notify" || action == "acknowledge" {
		f.StringVar(&req.OperationID, "operation-id", "", "stable operation ID")
	}
	if action == "start" || action == "authorize" || action == "status" {
		f.Uint64Var(&req.SourceSeq, "source-seq", 0, "original human Room message sequence")
	}
	if action == "start" || action == "authorize" {
		f.StringVar(&req.Message, "message", "", "Agent guidance displayed above the card (Markdown; no credentials)")
	}
	if action == "authorize" {
		input.Intent = "authorize"
		for _, d := range catalog.Definitions() {
			if d.ProfileAuthorization != nil {
				if input.Provider != "" {
					return ErrRequest
				}
				input.Provider = d.Type.Provider
			}
		}
		f.StringVar(&notify, "notify", "", "result notification: inbox or none")
		f.StringVar(&input.PlatformID, "platform-id", "", "exact existing connection")
		f.Uint64Var(&input.PlatformVersion, "platform-version", 0, "observed connection version")
		req.Input = &input
	}
	if action == "status" {
		f.StringVar(&req.Intent, "intent", "", "source lookup intent: authorize")
		f.StringVar(&req.PlatformID, "platform-id", "", "source lookup authorization target")
	}
	if action == "start" {
		f.StringVar(&notify, "notify", "", "result notification: inbox or none")
		f.StringVar(&input.Provider, "provider", "", "selected platform provider")
		f.StringVar(&input.Origin, "origin", "", "platform instance origin; omit when human entry is supported")
		for _, d := range catalog.Definitions() {
			if d.Connection != nil && d.Connection.BrowserAuthorization != nil && d.Connection.BrowserAuthorization.Connection != nil {
				nativeFlags = append(nativeFlags, d.Connection.BrowserAuthorization.Connection.ConfigureFlags(f))
			}
		}
		for _, d := range catalog.Definitions() {
			if d.Connection == nil || d.Connection.Authorization == nil {
				continue
			}
			// These fields belong to the existing account OAuth envelope. Source
			// OAuth may already have registered the same flags in this composition.
			if f.Lookup("application-id") == nil {
				f.StringVar(&input.ApplicationID, "application-id", "", "observed authorization application ID")
			}
			if f.Lookup("account-username") == nil {
				f.StringVar(&input.AccountUsername, "account-username", "", "expected account username; mismatch is rejected")
			}
			f.Func("notifications", "native connection notifications (true or false); follow the current member scope in platforms skill", func(v string) error {
				b, e := strconv.ParseBool(v)
				if e == nil {
					input.Notifications = &b
				}
				return e
			})
			f.BoolVar(&input.OnlyPlatform, "only-platform", false, "only connect the account; do not enable member tools or notifications")
			break
		}
		f.StringVar(&input.Name, "name", "", "connection name")
		f.StringVar(&input.PlatformID, "platform-id", "", "reuse explicit connection ID")
		f.Uint64Var(&input.PlatformVersion, "platform-version", 0, "observed connection version")
		req.Input = &input
	}
	if action == "notify" {
		f.StringVar(&notify, "mode", "", "result notification: inbox or none")
	}
	if action == "acknowledge" {
		f.Uint64Var(&req.ResultVersion, "result-version", 0, "exact reconciled result version")
	}
	if action == "wait" {
		f.DurationVar(&timeout, "timeout", timeout, "bounded total wait (0 to 2m)")
	}
	_ = f.Bool("json", true, "JSON output")
	if err := f.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return nil
		}
		return err
	}
	for _, collect := range nativeFlags {
		if err := json.Unmarshal(collect(), &input); err != nil {
			return ErrRequest
		}
	}
	if f.NArg() != 0 || timeout < 0 || timeout > 2*time.Minute {
		return ErrRequest
	}
	f.Visit(func(flag *flag.Flag) {
		if flag.Name == "notify" || flag.Name == "mode" {
			req.Notify = &notify
		}
	})
	if action == "notify" && req.Notify == nil || req.Notify != nil && notify != "inbox" && notify != "none" || action == "acknowledge" && req.ResultVersion == 0 {
		return ErrRequest
	}
	endpoint := strings.TrimRight(env("TEAMX_ENDPOINT"), "/")
	if endpoint == "" {
		return fmt.Errorf("platform connection commands require bound Agent context")
	}
	client := cliClient{endpoint: endpoint, http: h}
	identity, err := client.identity(ctx, "", env)
	if err != nil {
		return err
	}
	if identity.Caller.Kind != "agent" {
		return ErrIdentity
	}
	req.ServiceInfo, req.Caller = identity.ServiceInfo, identity.Caller
	if action == "skill" {
		// This is the same embedded read-only resource mechanism as tools skill,
		// with member validation but no platform-binding prerequisite.
		data, err := platformSkillRequest(ctx, client, req)
		if err != nil {
			return err
		}
		return writeOutput(stdout, data)
	}
	path := "/v1/platforms/connect/" + action
	if action == "list" {
		path = "/v1/platforms/list"
		var result any
		if err := client.request(ctx, path, req, &result); err != nil {
			return err
		}
		return writeJSON(stdout, result)
	}
	if action != "wait" {
		var op platformConnectOperation
		if err := client.request(ctx, path, req, &op); err != nil {
			return fmt.Errorf("operation_id=%s source_seq=%d: %w; if the outcome is uncertain, query status before retry", req.OperationID, req.SourceSeq, err)
		}
		return writeJSON(stdout, op)
	}
	if req.OperationID == "" {
		return ErrRequest
	}
	waitCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	var last *platformConnectOperation
	for {
		// Bound a single observation independently of the overall wait budget.
		readCtx, stop := context.WithTimeout(waitCtx, 5*time.Second)
		var op platformConnectOperation
		err := client.request(readCtx, "/v1/platforms/connect/status", req, &op)
		stop()
		if err != nil {
			if waitCtx.Err() != nil && ctx.Err() == nil {
				return writeJSON(stdout, struct {
					Pending     bool                      `json:"pending"`
					OperationID string                    `json:"operation_id"`
					Operation   *platformConnectOperation `json:"operation,omitempty"`
				}{true, req.OperationID, last})
			}
			return err
		}
		last = &op
		if connectTerminal(op.Status) {
			return writeJSON(stdout, struct {
				Pending   bool                     `json:"pending"`
				Operation platformConnectOperation `json:"operation"`
			}{false, op})
		}
		timer := time.NewTimer(250 * time.Millisecond)
		select {
		case <-waitCtx.Done():
			timer.Stop()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return writeJSON(stdout, struct {
				Pending   bool                     `json:"pending"`
				Operation platformConnectOperation `json:"operation"`
			}{true, op})
		case <-timer.C:
		}
	}
}
func platformSkillRequest(ctx context.Context, c cliClient, req platformConnectRequest) ([]byte, error) {
	// Reuse the bounded raw skill response path, preserving server errors.
	data, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	r, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint+"/v1/platforms/skill", strings.NewReader(string(data)))
	if err != nil {
		return nil, err
	}
	r.Header.Set("Content-Type", "application/json")
	response, err := c.do(r)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, toolResponseError(response)
	}
	return io.ReadAll(io.LimitReader(response.Body, 64<<10))
}
