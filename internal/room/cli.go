package room

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/modelrouting"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

type cliClient struct {
	executionProxy *url.URL
	endpoint       string
	http           *http.Client
	token          string
	anonymousHuman bool
}

// Only connection and member identity values are replaced for Room tools.
// Other TEAMX_* settings, including model credentials, remain inherited.
func isRoomToolEnv(entry string) bool {
	name, _, _ := strings.Cut(entry, "=")
	switch name {
	case "TEAMX_ASSIGNMENT_ID", "TEAMX_TOOL_CONTRACT", "TEAMX_ADMIN_TOKEN", "TEAMX_ADMIN_TOKEN_FILE", "TEAMX_EXECUTION_TOKEN", "TEAMX_EXECUTION_AUTH", "TEAMX_SESSION", "TEAMX_SESSION_COOKIE", "TEAMX_ENDPOINT", "TEAMX_ROOM_ID", "TEAMX_ROOM_INSTANCE", "TEAMX_SERVICE_EPOCH", "TEAMX_AGENT_ID", "TEAMX_MEMBERSHIP_ID":
		return true
	default:
		return false
	}
}

func (c cliClient) openRequest(ctx context.Context, path string, req any) (*http.Response, error) {
	var body io.Reader
	method := http.MethodGet
	if req != nil {
		data, err := json.Marshal(req)
		if err != nil {
			return nil, err
		}
		body, method = bytes.NewReader(data), http.MethodPost
	}
	request, err := http.NewRequestWithContext(ctx, method, c.endpoint+path, body)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	return c.do(request)
}

func (c cliClient) request(ctx context.Context, path string, req any, out any) error {
	response, err := c.openRequest(ctx, path, req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	limit := int64(8 << 20)
	if path == taskSetsPath {
		limit = taskSetResponseLimit
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err != nil {
		return err
	}
	if int64(len(data)) > limit {
		return fmt.Errorf("HTTP response too large")
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		var failure apiError
		if json.Unmarshal(data, &failure) == nil && failure.Error != "" {
			return failure.cliError()
		}
		return fmt.Errorf("HTTP %s", response.Status)
	}
	return json.Unmarshal(data, out)
}

func (c *cliClient) identity(ctx context.Context, roomID string, env func(string) string) (apiRequest, error) {
	c.anonymousHuman = false
	if err := c.loadCredential(env); err != nil {
		return apiRequest{}, err
	}
	agent, membership := env("TEAMX_AGENT_ID"), env("TEAMX_MEMBERSHIP_ID")
	if agent != "" || membership != "" {
		info := ServiceInfo{RoomIdentity: RoomIdentity{RoomID: env("TEAMX_ROOM_ID"), RoomInstance: env("TEAMX_ROOM_INSTANCE")}, ServiceEpoch: env("TEAMX_SERVICE_EPOCH")}
		if env("TEAMX_ENDPOINT") == "" || agent == "" || membership == "" || info.RoomID == "" || info.RoomInstance == "" || info.ServiceEpoch == "" || (roomID != "" && roomID != info.RoomID) {
			return apiRequest{}, fmt.Errorf("member tools require all six TEAMX_* environment values and the bound Room")
		}
		return apiRequest{ServiceInfo: info, Caller: Caller{Author: Author{Kind: "agent", ID: agent}, MembershipID: membership}}, nil
	}
	var info ServiceInfo
	if err := c.request(ctx, "/v1/info", nil, &info); err != nil {
		// Managed services have no implicit Room. Resolve an explicitly named
		// live instance from the catalog; ordinary requests still carry its full
		// identity and never start a replacement service.
		var catalog roomsResponse
		if catalogErr := c.request(ctx, "/v1/rooms", nil, &catalog); catalogErr != nil {
			return apiRequest{}, err
		}
		if roomID == "" {
			return apiRequest{}, fmt.Errorf("%w: managed service requires --room", ErrRequest)
		}
		for _, room := range catalog.Rooms {
			if room.RoomID == roomID && room.Service != nil {
				info = *room.Service
				break
			}
		}
		if info == (ServiceInfo{}) {
			return apiRequest{}, ErrIdentity
		}
	}
	if roomID != "" && roomID != info.RoomID {
		return apiRequest{}, ErrIdentity
	}
	user := env("USER")
	{
		var session struct {
			Operator     string `json:"operator"`
			LoginEnabled *bool  `json:"login_enabled"`
		}
		if err := c.request(ctx, "/v1/access/session", nil, &session); err != nil {
			if c.token != "" {
				return apiRequest{}, err
			}
		} else if session.Operator != "" {
			user = session.Operator
			c.anonymousHuman = session.LoginEnabled != nil && !*session.LoginEnabled
		}
	}
	if user == "" {
		user = "operator"
	}
	return apiRequest{ServiceInfo: info, Caller: Caller{Author: Author{Kind: "human", ID: user}}}, nil
}

func runCLIWithCatalog(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer, env func(string) string, catalog *platforms.Catalog) error {
	if help, ok := localCLIHelp(args, env, catalog); ok {
		return writeOutput(stdout, []byte(help))
	}
	var err error
	args, env, err = cliTokenFile(args, env)
	if err != nil {
		return err
	}
	// Git invokes GIT_ASKPASS with only a prompt. Keep the executable path free
	// of embedded flags, so spaces and quotes in paths work without a shell.
	if len(args) == 1 && env("TEAMX_GITLAB_TOOLS") != "" && (strings.HasPrefix(args[0], "Username for '") || strings.HasPrefix(args[0], "Password for '")) {
		return runWorkspaceGitCLI(ctx, []string{"askpass", "--binding", filepath.Join(env("TEAMX_GITLAB_TOOLS"), "binding.json"), args[0]}, stdout, stderr, env, catalog)
	}

	if len(args) == 0 {
		return writeOutput(stdout, []byte(rootHelpText(env, catalog)))
	}
	if args[0] == "--help" || args[0] == "-h" {
		return writeOutput(stdout, []byte(rootHelpText(env, catalog)))
	}
	command, args := args[0], args[1:]
	if command == "collaboration" {
		return runCollaborationCLI(ctx, args, stdin, stdout, stderr, env)
	}
	if command == "ask" {
		return runAskCLI(ctx, args, stdout, env)
	}
	if command == "attachment" {
		return runAttachmentCLI(ctx, args, stdout, env)
	}
	if command == "calendar" {
		return runCalendarCLI(ctx, args, stdin, stdout, stderr, env)
	}
	if command == "skill" {
		return runUsageSkillCLI(ctx, args, stdout, env)
	}
	if command == "notifications" {
		return runNotificationsUpgradeWithCatalog(args, stdout, stderr, catalog)
	}
	if command == "platforms" {
		return runPlatformsCLIWithCatalog(ctx, args, stdout, stderr, env, catalog)
	}
	if command == "inbox" && env("TEAMX_INPUT_CONTRACT") == inputstream.Contract {
		return runInputHTTPCLI(ctx, args, stdout, env)
	}
	if command == "inbox" || command == "matters" || command == "actions" || command == "policy" {
		return runReferenceCLI(ctx, command, args, stdin, stdout, stderr, env)
	}
	if command == "workspace-git" {
		return runWorkspaceGitCLI(ctx, args, stdout, stderr, env, catalog)
	}
	if command == "tools" {
		return runToolsCLI(ctx, args, stdin, stdout, stderr, env)
	}
	operation := ""
	if command == "member" {
		if len(args) == 0 {
			return fmt.Errorf("usage: teamx member add/list/remove/run/pause/cancel [ROOM] --agent ID")
		}
		operation, args = args[0], args[1:]
		if operation == "session" {
			if len(args) == 0 || (args[0] != "rotate" && args[0] != "status") {
				return fmt.Errorf("usage: teamx member session rotate [ROOM] --agent ID [--cancel] [--run]")
			}
			operation, args = "session/"+args[0], args[1:]
		}
		if operation != "add" && operation != "list" && operation != "remove" && operation != "run" && operation != "pause" && operation != "cancel" && operation != "session/rotate" && operation != "session/status" {
			return ErrRequest
		}
	} else if command != "send" {
		return fmt.Errorf("unknown command %q", command)
	}
	roomID := env("TEAMX_ROOM_ID")
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		roomID, args = args[0], args[1:]
	}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	if command == "send" {
		flags.Usage = func() { _ = writeOutput(stdout, []byte(sendCLIHelp)) }
	}
	endpoint := env("TEAMX_ENDPOINT")
	if endpoint == "" {
		endpoint = "http://127.0.0.1:8088"
	}
	flags.StringVar(&endpoint, "endpoint", endpoint, "local Room HTTP endpoint")
	flags.StringVar(&roomID, "room", roomID, "explicit Room to address (required in management mode)")
	asJSON := flags.Bool("json", false, "write JSON")
	var agent, runner, profile, text, messageID string
	var retry, cancelTurn, resume, continueRotation bool
	var operationID, fromGeneration, rotationReason string
	var replyTo, executionID, expectedRevision uint64
	var workID string
	switch command {
	case "member":
		if operation != "list" {
			flags.StringVar(&agent, "agent", "", "member identity")
		}
		if operation == "add" {
			flags.StringVar(&runner, "runner", "dsh", "agent backend (dsh)")
			flags.StringVar(&profile, "profile", "", "service-side DSH profile name")
		}
		if operation == "run" {
			flags.BoolVar(&retry, "retry", false, "offer current unread again without replaying an old call stack")
		}
		if operation == "cancel" {
			flags.Uint64Var(&executionID, "execution-id", 0, "exact active execution from member list")
			flags.StringVar(&workID, "work-id", "", "exact idle work from member list")
			flags.Uint64Var(&expectedRevision, "expected-revision", 0, "work revision from member list; required with --work-id")
		}
		if operation == "pause" {
			flags.BoolVar(&cancelTurn, "cancel", false, "cancel current turn and wait for settlement before any later turn")
		}
		if operation == "session/rotate" {
			flags.StringVar(&operationID, "operation-id", "", "stable rotation operation ID (32 hex characters)")
			flags.StringVar(&fromGeneration, "from-generation", "", "expected current Session directory; required when continuing")
			flags.StringVar(&rotationReason, "reason", "manual", "rotation reason; fixed for this operation")
			flags.BoolVar(&continueRotation, "continue", false, "continue the same failed operation; requires --operation-id and --from-generation")
			flags.BoolVar(&cancelTurn, "cancel", false, "cancel old turn and wait for full cleanup")
			flags.BoolVar(&resume, "run", false, "resume scheduling after rotation; does not replay offered unread")
		}
	case "send":
		flags.StringVar(&text, "text", "", "message text")
		flags.StringVar(&messageID, "id", "", "stable retry ID")
		flags.Uint64Var(&replyTo, "reply-to", 0, "referenced message sequence")
	}
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return invalidField("arguments", "unexpected positional arguments; use --help")
	}
	if command == "member" && operation == "add" && !(RunnerConfig{Kind: runner, Profile: profile}).valid() {
		return fmt.Errorf("%w: member add requires a DSH profile", ErrRequest)
	}
	if command == "member" && operation == "cancel" && !((executionID > 0 && workID == "" && expectedRevision == 0) || (executionID == 0 && workID != "" && expectedRevision > 0)) {
		return fmt.Errorf("cancel requires either --execution-id or --work-id with --expected-revision")
	}
	client := cliClient{endpoint: strings.TrimRight(endpoint, "/"), http: &http.Client{Timeout: 10 * time.Second}}
	req, err := client.identity(ctx, roomID, env)
	if err != nil {
		return err
	}
	if command == "member" {
		if req.Caller.Kind != "human" {
			return fmt.Errorf("member management requires operator context")
		}
		req.AgentID, req.Runner = agent, RunnerConfig{Kind: runner, Profile: profile}
		req.Retry, req.Cancel, req.Resume = retry, cancelTurn, resume
		req.ExecutionID, req.WorkID, req.ExpectedRevision = executionID, workID, expectedRevision
		switch operation {
		case "list":
			var result serviceMembers
			if err := client.request(ctx, "/v1/member/list", &req, &result); err != nil {
				return err
			}
			if *asJSON {
				return writeJSON(stdout, result)
			}
			var output bytes.Buffer
			fmt.Fprintf(&output, "Room %s instance=%s service_epoch=%s revision=%d\n", result.RoomID, result.RoomInstance, result.ServiceEpoch, result.Revision)
			for _, m := range result.Members {
				fmt.Fprintf(&output, "%s membership=%s unread=%d read_through=%d status=%s", m.AgentID, m.MembershipID, m.UnreadCount, m.ReadThrough, m.Status)
				if m.Notification != nil {
					fmt.Fprintf(&output, " notification_revision=%d notification_unread=%d", m.Notification.Revision, m.Notification.UnreadCount)
				}
				if m.Execution != nil {
					fmt.Fprintf(&output, " paused=%t active=%t turn=%d error=%q", m.Execution.Paused, m.Execution.Active, m.Execution.Agent.TurnNumber, m.Execution.Error)
					if b := m.Execution.SessionTurns; b != nil {
						if b.BaselineKnown {
							fmt.Fprintf(&output, " session_turns=%d/%d total_turns=%d", b.Used, b.Limit, b.Total)
						} else {
							fmt.Fprintf(&output, " session_turns=unknown/%d total_turns=%d", b.Limit, b.Total)
						}
					}
					if b := m.Execution.TurnBudget; b != nil {
						fmt.Fprintf(&output, " turns_used=%d turn_limit=%d", b.Used, b.Limit)
					}
					if w := m.Execution.WorkContinuation; w != nil {
						fmt.Fprintf(&output, " work_id=%s work_revision=%d work_state=%s work_reason=%q", w.WorkID, w.Revision, w.State, w.Reason)
					}
					if r := m.Execution.Rotation; r != nil {
						fmt.Fprintf(&output, " rotation=%s operation_id=%s reason=%s phase=%s from_generation=%s to_generation=%s private_context_reset=%t rotation_error=%q", r.Status, r.OperationID, r.Reason, r.Phase, r.FromGeneration, r.ToGeneration, r.ContextReset, r.Error)
					}
				}
				fmt.Fprintln(&output)
			}
			return writeOutput(stdout, output.Bytes())
		case "remove", "run", "pause", "cancel", "session/rotate", "session/status":
			var list serviceMembers
			if err := client.request(ctx, "/v1/member/list", &req, &list); err != nil {
				return err
			}
			for _, m := range list.Members {
				if m.AgentID == agent {
					req.MembershipID = m.MembershipID
					if operation == "session/rotate" {
						if continueRotation && (operationID == "" || fromGeneration == "") {
							return fmt.Errorf("--continue requires --operation-id and --from-generation")
						}
						if fromGeneration == "" && m.Execution != nil {
							fromGeneration = m.Execution.CurrentGeneration
							if fromGeneration == "" {
								fromGeneration = m.Execution.SessionGeneration
							}
						}
						if fromGeneration == "" {
							fromGeneration = "session.json.dsh"
						}
						if operationID == "" {
							var err error
							operationID, err = newOpaqueID()
							if err != nil {
								return err
							}
						}
						req.OperationID, req.FromGeneration, req.RotationReason, req.ContinueRotation = operationID, fromGeneration, rotationReason, continueRotation
					}
					break
				}
			}
			if req.MembershipID == "" {
				return ErrIdentity
			}
		}
		if operation == "run" || operation == "pause" || operation == "cancel" || operation == "session/rotate" || operation == "session/status" {
			var result MemberStatus
			if err := client.request(ctx, "/v1/member/"+operation, &req, &result); err != nil {
				if operation == "session/rotate" {
					return fmt.Errorf("operation_id=%s from_generation=%s; query member session status before continuing: %w", req.OperationID, req.FromGeneration, err)
				}
				return err
			}
			if *asJSON {
				return writeJSON(stdout, result)
			}
			if operation == "session/status" {
				return writeJSON(stdout, result)
			}
			if operation == "session/rotate" {
				return writeOutput(stdout, []byte(fmt.Sprintf("rotated %s; private context reset; Room history and cursor preserved; paused=%t (use History MCP for retained context)\n", agent, result.Paused)))
			}
			return writeOutput(stdout, []byte(fmt.Sprintf("%s %s status=%s paused=%t active=%t\n", operation, agent, result.Status, result.Paused, result.Active)))
		}
		var result MemberInfo
		if err := client.request(ctx, "/v1/member/"+operation, &req, &result); err != nil {
			return err
		}
		if *asJSON {
			return writeJSON(stdout, result)
		}
		return writeOutput(stdout, []byte(fmt.Sprintf("%s %s membership=%s\n", operation, result.AgentID, result.MembershipID)))
	}
	if command == "send" {
		if messageID == "" {
			messageID, err = newOpaqueID()
			if err != nil {
				return err
			}
		}
		req.ClientMessageID, req.Text, req.ReplyTo = messageID, text, replyTo
		var result PostReceipt
		if err := client.request(ctx, "/v1/send", &req, &result); err != nil {
			return fmt.Errorf("send failed or outcome uncertain; client_message_id=%s (retry the same ID and content): %w", messageID, err)
		}
		if *asJSON {
			err = writeJSON(stdout, result)
		} else {
			err = writeOutput(stdout, []byte(fmt.Sprintf("Room %s instance=%s seq=%d client_message_id=%s\n", result.RoomID, result.RoomInstance, result.Seq, result.ClientMessageID)))
		}
		if err != nil {
			return fmt.Errorf("message committed; seq=%d client_message_id=%s; receipt output failed: %w", result.Seq, result.ClientMessageID, err)
		}
		return nil
	}
	return ErrRequest
}

func writeJSON(w io.Writer, value any) error {
	var b bytes.Buffer
	if err := json.NewEncoder(&b).Encode(value); err != nil {
		return err
	}
	return writeOutput(w, b.Bytes())
}

func writeOutput(w io.Writer, data []byte) error {
	n, err := w.Write(data)
	if err == nil && n != len(data) {
		err = io.ErrShortWrite
	}
	return err
}

// RunWithCatalog dispatches the TeamX Room CLI. The caller owns process exit reporting.
func RunWithCatalog(args []string, stdout, stderr io.Writer, catalog *platforms.Catalog) error {
	return RunWithRouting(args, stdout, stderr, catalog, modelrouting.Plugin{})
}

func RunWithRouting(args []string, stdout, stderr io.Writer, catalog *platforms.Catalog, routing modelrouting.Plugin) error {
	if len(args) == 1 && (args[0] == "--version" || args[0] == "version") {
		_, err := fmt.Fprintf(stdout, "teamx %s commit=%s dirty=%s\n", distributionVersion, distributionCommit, distributionDirty)
		return err
	}
	if len(args) > 0 {
		switch args[0] {
		case "worker-server":
			return runWorkerServer(args[1:], os.Stdin, stdout, stderr)
		case "service":
			return runService(args[1:], stdout, stderr, catalog)
		case "upgrade":
			return fmt.Errorf("请使用 teamx service upgrade；参数和示例见 teamx service upgrade --help")
		case "access":
			if len(args) == 1 || args[1] == "--help" || args[1] == "-h" {
				_, err := io.WriteString(stdout, accessHelpText(catalog))
				return err
			}
			switch args[1] {
			case "init":
				return runAccessInit(args[2:], stdout, stderr)
			case "users":
				return runUserManagement(args[2:], stdout, stderr)
			case "web-admin":
				return runWebAdmin(args[2:], stdout, stderr)
			}
			if control := catalog.ApplicationCommand(args[1]); control != nil {
				return runApplicationManagement(args[2:], stdout, stderr, control)
			}
			return fmt.Errorf("%w: 未知访问管理命令 %q，请使用 teamx access --help", ErrRequest, args[1])
		case "init", "doctor":
			return runBundleWithCatalog(args[0], args[1:], stdout, stderr, catalog, routing)
		case "bundle":
			return bundleEntryWithCatalog(args[1:], stdout, stderr, catalog, routing)
		}
	}
	if len(args) > 0 && args[0] == "serve" {
		return serveWithCatalog(args[1:], stdout, stderr, nil, catalog, routing)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runCLIWithCatalog(ctx, args, os.Stdin, stdout, stderr, os.Getenv, catalog)
}
