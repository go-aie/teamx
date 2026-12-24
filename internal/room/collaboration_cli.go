package room

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

const collaborationCLIHelp = `Usage: teamx collaboration COMMAND [flags]
Read COMMAND --help for its offline syntax, exact input example and recovery rules.
Built-in tasks: tasks --help (source drafts, manual management and frozen Room materials).
Source Agent: link (save a private task reference), launch (normal startup), plan (optional preview), launch-status (saved lifecycle), end, delete.
Worker: status, checkpoint, message, question, submit_delivery (code delivery including PR title and body).
Lead: overview, status, message, question, question_read, publish_question, acceptance, request_changes, merge, finish.
Operator: prepare-lead, constraints, reply, start, stop, pause, continue, reconcile, control; admitted technical operations retain their existing operator access.

--input FILE|- reads a JSON file or stdin, never inline JSON. Use exact Assignment IDs for task operations; launch IDs and Room IDs are different identities. Reuse the original stable operation ID/body/owner revision after uncertainty. Only known not_applied rejections allow a corrected new intent; saved attempts and unknown writes keep their original recovery owner. Offline help grants no current account, tool, phase or write authority.
Launch requires explicit human startup intent. On dispatch_enabled send the returned room_link immediately and end the source turn; task progress belongs to the linked Room. Do not sleep or poll for workers. Published code, saved PR, delivery, independent acceptance, merge result, native completion and local settlement are separate facts. Controls and grants remain with their original human/operator owner.
`

func runCollaborationCLI(ctx context.Context, args []string, stdin io.Reader, out, stderr io.Writer, env func(string) string) error {
	return collaborationCLI(ctx, args, stdin, out, stderr, env, "", nil, nil)
}

type workerCommand func([]string) (string, int, error)

func collaborationCLI(ctx context.Context, args []string, stdin io.Reader, out, stderr io.Writer, env func(string) string, workspace string, sandbox workerCommand, syncDelivery func(*collaborationExecutionRequest) error) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		return writeOutput(out, []byte(collaborationCLIHelp))
	}
	action, args := args[0], args[1:]
	if action == "tasks" && (sandbox == nil || len(args) > 0 && args[0] == "material") {
		return taskSetCLI(ctx, args, stdin, out, stderr, env)
	}
	help, known := collaborationHelpText(action)
	if !known {
		return ErrRequest
	}
	usage := func() string {
		if action == "submit_delivery" && env("TEAMX_ASSIGNMENT_ID") != "" {
			return deliveryUsage + managedDeliveryExample + deliveryRules
		}
		return help
	}
	for _, arg := range args {
		if arg == "--" {
			break
		}
		if arg == "--help" || arg == "-h" {
			return writeOutput(out, []byte(usage()))
		}
	}
	flags := flag.NewFlagSet("collaboration "+action, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { _, _ = io.WriteString(stderr, usage()) }
	endpoint := env("TEAMX_ENDPOINT")
	if endpoint == "" {
		endpoint = "http://127.0.0.1:8088"
	}
	flags.StringVar(&endpoint, "endpoint", endpoint, "TeamX endpoint")
	room := flags.String("room", env("TEAMX_ROOM_ID"), "Room ID")
	assignment := flags.String("assignment", "", "exact Assignment ID")
	id := flags.String("id", "", "stable operation ID")
	sourceSeq := flags.Uint64("source-seq", 0, "original human source sequence for link, plan or launch-status")
	rev := flags.Uint64("revision", 0, "operation owner revision (execution revision for acceptance/request_changes/delivery revision; control_revision for pause/continue/reconcile)")
	input := flags.String("input", "-", "JSON input file or stdin")
	check := flags.Bool("check", false, "managed status: run a local test between workspace observations")
	detail := flags.Bool("detail", false, "status: include complete saved history")
	_ = flags.Bool("json", true, "write JSON")
	if e := flags.Parse(args); e != nil {
		return e
	}
	provided := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { provided[f.Name] = true })
	if sandbox != nil && (provided["endpoint"] || provided["room"] || provided["assignment"] || *input != "-") {
		return ErrRequest
	}
	switch action {
	case "submit_delivery":
		if *id == "" {
			return invalidField("id", "No request sent. Use --id STABLE_ID. "+deliveryIDRule)
		}
	case "prepare-lead", "launch", "checkpoint", "publish", "review", "merge", "delivery", "acceptance", "request_changes", "start", "finish", "stop", "pause", "continue", "reconcile", "constraints":
		if *id == "" && !(action == "launch" && !provided["assignment"] && env("TEAMX_TASK_HELP") == "edit") {
			return fmt.Errorf("collaboration %s requires --id STABLE_ID; reuse the same ID and payload on retry: %w", action, ErrRequest)
		}
	}
	if !provided["assignment"] {
		*assignment = env("TEAMX_ASSIGNMENT_ID")
	}
	if *check && (action != "status" || flags.NArg() == 0 || *detail || env("TEAMX_ASSIGNMENT_ID") == "" || *assignment != env("TEAMX_ASSIGNMENT_ID")) {
		return invalidField("check", "Use collaboration status --check -- COMMAND [ARGS...] from your managed working directory.")
	}
	if provided["detail"] && action != "status" {
		return invalidField("detail", "--detail is only available for collaboration status")
	}
	if action == "end" || action == "delete" {
		if flags.NArg() != 0 || *id == "" || *rev == 0 || provided["assignment"] || provided["source-seq"] || provided["room"] && *room != env("TEAMX_ROOM_ID") {
			return invalidField("end", "provide --id END_OPERATION_ID, --revision CONTROL_REVISION and --input FILE|- in the bound source Room; no --assignment or --source-seq")
		}
		reader := stdin
		if *input != "-" {
			f, err := os.Open(*input)
			if err != nil {
				return err
			}
			defer f.Close()
			reader = f
		}
		var body collaborationSourceEndInput
		decoder := json.NewDecoder(io.LimitReader(reader, 64<<10))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&body); err != nil {
			return err
		}
		var extra any
		if decoder.Decode(&extra) != io.EOF {
			return ErrRequest
		}
		client := cliClient{endpoint: endpoint, http: &http.Client{}}
		identity, err := client.identity(ctx, *room, env)
		if err != nil {
			return err
		}
		var result json.RawMessage
		if err := client.request(ctx, "/v1/collaboration/source-"+action, collaborationSourceEndRequest{ServiceInfo: identity.ServiceInfo, Caller: identity.Caller, OperationID: *id, ExpectedRevision: *rev, collaborationSourceEndInput: body}, &result); err != nil {
			return err
		}
		return writeOutput(out, result)
	}
	if action == "link" || action == "plan" && provided["source-seq"] {
		if sandbox != nil || flags.NArg() != 0 || *sourceSeq == 0 || *assignment != "" || *room != env("TEAMX_ROOM_ID") || provided["assignment"] || provided["input"] || provided["revision"] || provided["id"] || provided["check"] {
			return invalidField("source-seq", "Use collaboration "+action+" --source-seq SEQ in the original conversation with one task URL in the human message.")
		}
		client := cliClient{endpoint: endpoint, http: &http.Client{}}
		identity, err := client.identity(ctx, *room, env)
		if err != nil {
			return err
		}
		var result json.RawMessage
		path := sourceTaskLinkPath
		if action == "plan" {
			path = sourceTaskPreviewPath
		}
		if err = client.request(ctx, path, sourceTaskLinkRequest{ServiceInfo: identity.ServiceInfo, Caller: identity.Caller, SourceSeq: *sourceSeq}, &result); err != nil {
			return err
		}
		return writeOutput(out, result)
	}
	if action == "launch-status" {
		if flags.NArg() != 0 || (*id == "") == (*sourceSeq == 0) || provided["input"] || provided["assignment"] || provided["revision"] {
			return invalidField("launch-status", "provide exactly one of --id LAUNCH_ID or --source-seq SEQ; no --input, --assignment or --revision")
		}
		client := cliClient{endpoint: endpoint, http: &http.Client{}}
		identity, err := client.identity(ctx, *room, env)
		if err != nil {
			return err
		}
		var result json.RawMessage
		err = client.request(ctx, "/v1/collaboration/launch-status", collaborationLaunchStatusRequest{ServiceInfo: identity.ServiceInfo, Caller: identity.Caller, OperationID: *id, SourceSeq: *sourceSeq}, &result)
		if err != nil {
			return err
		}
		return writeCollaborationLaunchOutput(out, result)
	}
	if provided["source-seq"] {
		return invalidField("source-seq", "--source-seq is only used by link, plan and launch-status; launch obtains source_seq from --input")
	}
	if action == "status" && *assignment == "" {
		return missingCollaborationAssignment()
	}
	if !*check && flags.NArg() != 0 || *assignment == "" && action != "control" && action != "constraints" && action != "plan" && action != "launch" && action != "overview" && action != "prepare-lead" {
		return ErrRequest
	}
	if (action == "submit_delivery" || action == "merge" || action == "review" || action == "publish" || action == "acceptance" || action == "request_changes") && *rev == 0 {
		return invalidField("revision", "--revision requires the exact Execution.Revision from a current write response or collaboration status; control_revision is for human controls")
	}
	if action == "plan" || action == "launch" || action == "overview" {
		return runCollaborationConversationCLI(ctx, action, endpoint, *room, *id, *input, stdin, out, env)
	}
	inputProvided := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "input" {
			inputProvided = true
		}
	})
	coordination := action == "message" || action == "question" || action == "question_read" || action == "publish_question" || action == "reply"
	var coordinationBody collaborationCoordinationRequest
	if coordination {
		reader := stdin
		if *input != "-" {
			f, e := os.Open(*input)
			if e != nil {
				return e
			}
			defer f.Close()
			reader = f
		}
		decoder := json.NewDecoder(io.LimitReader(reader, 64<<10))
		decoder.DisallowUnknownFields()
		if e := decoder.Decode(&coordinationBody); e != nil {
			return e
		}
		var extra any
		if decoder.Decode(&extra) != io.EOF {
			return ErrRequest
		}
	}
	req := collaborationExecutionRequest{AssignmentID: *assignment, OperationID: *id, ExpectedRevision: *rev}
	if *check {
		cwd := workspace
		var err error
		if sandbox == nil {
			cwd, err = os.Getwd()
		}
		if err != nil {
			return err
		}
		req.CheckRoot, err = filepath.EvalSymlinks(cwd)
		if err != nil {
			return err
		}
	}
	if action == "submit_delivery" {
		reader := stdin
		if *input != "-" {
			f, err := os.Open(*input)
			if err != nil {
				return err
			}
			defer f.Close()
			reader = f
		}
		decoder := json.NewDecoder(io.LimitReader(reader, 64<<10))
		decoder.DisallowUnknownFields()
		var raw json.RawMessage
		if err := decoder.Decode(&raw); err != nil {
			return err
		}
		raw, err := normalizePRField(raw, "pr", "review")
		if err != nil {
			return err
		}
		if err := decodeCodeInput(raw, &req.Submission); err != nil {
			return err
		}
		var extra any
		if req.Submission == nil || decoder.Decode(&extra) != io.EOF {
			return ErrRequest
		}
	}
	if action == "merge" || action == "review" || action == "constraints" || action == "control" || action == "checkpoint" || action == "publish" || action == "delivery" || action == "acceptance" || action == "request_changes" || action == "finish" || action == "start" && inputProvided {
		var reader io.Reader = stdin
		if *input != "-" {
			f, e := os.Open(*input)
			if e != nil {
				return e
			}
			defer f.Close()
			reader = f
		}
		var body struct {
			Merge                *collaboration.MergeInput     `json:"merge"`
			Review               *collaboration.ReviewInput    `json:"review"`
			Publish              json.RawMessage               `json:"publish"`
			Acceptance           json.RawMessage               `json:"acceptance"`
			Technical            *collaboration.TechnicalInput `json:"request_changes"`
			DeliveryID           string                        `json:"delivery_id"`
			AcceptanceID         string                        `json:"acceptance_id"`
			SupersedesDeliveryID string                        `json:"supersedes_delivery_id"`
			Checkpoint           json.RawMessage               `json:"checkpoint"`
			Waiting              string                        `json:"waiting"`
			Delivery             json.RawMessage               `json:"delivery"`
			Action               string                        `json:"action"`
			Dependencies         []taskapi.DependencyVersion   `json:"dependencies"`
			SourceSeq            uint64                        `json:"source_seq"`
			Task                 taskapi.TaskRef               `json:"task"`
			Preset               string                        `json:"preset"`
			MaxParallelWorkers   int                           `json:"max_parallel_workers"`
		}
		decoder := json.NewDecoder(io.LimitReader(reader, 64<<10))
		decoder.DisallowUnknownFields()
		if e := decoder.Decode(&body); e != nil {
			return e
		}
		var extra any
		if decoder.Decode(&extra) != io.EOF {
			return ErrRequest
		}
		if body.Checkpoint != nil {
			if e := json.Unmarshal(body.Checkpoint, &req.Checkpoint); e != nil {
				return e
			}
		}
		if e := req.decodeCodeInputs(body.Publish, body.Delivery); e != nil {
			return e
		}
		req.Review = body.Review
		req.Merge = body.Merge
		if e := req.decodeAcceptanceInput(body.Acceptance); e != nil {
			return e
		}
		req.Technical = body.Technical
		req.DeliveryID = body.DeliveryID
		req.AcceptanceID = body.AcceptanceID
		req.SupersedesDeliveryID = body.SupersedesDeliveryID
		req.SourceSeq = body.SourceSeq
		req.Task = body.Task
		req.Preset = body.Preset
		req.MaxParallelWorkers = body.MaxParallelWorkers
		req.Dependencies = body.Dependencies
		req.Waiting = body.Waiting
		req.Action = taskapi.Action(body.Action)
	}
	if req.SupersedesDeliveryID != "" && req.ExpectedRevision == 0 {
		return invalidField("revision", "delivery revision requires --revision from execution status revision")
	}
	client := cliClient{endpoint: endpoint, http: &http.Client{}}
	if env("TEAMX_AGENT_ID") != "" || env("TEAMX_MEMBERSHIP_ID") != "" {
		identity, e := client.identity(ctx, *room, env)
		if e != nil {
			return e
		}
		req.ServiceInfo, req.Caller = identity.ServiceInfo, identity.Caller
	} else {
		if e := client.loadCredential(env); e != nil {
			return e
		}
		var catalog roomsResponse
		if e := client.request(ctx, "/v1/rooms", nil, &catalog); e != nil {
			return e
		}
		req.ServiceEpoch = catalog.ServiceEpoch
		req.Caller = Caller{Author: Author{Kind: "human", ID: catalog.Operator}}
		for _, r := range catalog.Rooms {
			if r.RoomID == *room {
				req.RoomIdentity = r.RoomIdentity
			}
		}
		if req.RoomID == "" {
			return ErrIdentity
		}
	}
	if action == "submit_delivery" && syncDelivery != nil {
		if err := syncDelivery(&req); err != nil {
			return err
		}
	}
	var result json.RawMessage
	var payload any = req
	if coordination {
		coordinationBody.ServiceInfo = req.ServiceInfo
		coordinationBody.Caller = req.Caller
		coordinationBody.AssignmentID = req.AssignmentID
		coordinationBody.OperationID = req.OperationID
		payload = coordinationBody
	}
	if e := client.request(ctx, "/v1/collaboration/"+action, payload, &result); e != nil {
		return e
	}
	if !coordination && action != "control" && action != "constraints" && action != "prepare-lead" && (env("TEAMX_AGENT_ID") != "" || env("TEAMX_MEMBERSHIP_ID") != "") {
		var view collaboration.ExecutionView
		if err := json.Unmarshal(result, &view); err != nil {
			return err
		}
		if *check {
			return checkWorkspaceCommand(ctx, flags.Args(), view, out, stderr, sandbox, func() (collaboration.ExecutionView, error) {
				var after collaboration.ExecutionView
				err := client.request(ctx, "/v1/collaboration/status", req, &after)
				return after, err
			})
		}
		if *detail {
			if len(view.DeliverySubmissions) > 0 {
				return writeManagedCodeJSON(out, result)
			}
			return writeJSON(out, result)
		}
		if action == "submit_delivery" {
			return writeManagedCodeJSON(out, compactDeliverySubmission(view, *id))
		}
		compact := agentExecutionView(view, action, *id)
		if len(view.DeliverySubmissions) > 0 {
			return writeManagedCodeJSON(out, compact)
		}
		return writeJSON(out, compact)
	}
	data, e := json.Marshal(result)
	if e != nil {
		return e
	}
	return writeOutput(out, append(data, '\n'))
}

func runCollaborationConversationCLI(ctx context.Context, action, endpoint, room, id, input string, stdin io.Reader, out io.Writer, env func(string) string) error {
	if action == "overview" {
		client := cliClient{endpoint: endpoint, http: &http.Client{}}
		identity, err := client.identity(ctx, room, env)
		if err != nil {
			return err
		}
		var result json.RawMessage
		err = client.request(ctx, "/v1/collaboration/overview", collaborationConversationRequest{ServiceInfo: identity.ServiceInfo, Caller: identity.Caller}, &result)
		if err != nil {
			return err
		}
		return writeManagedCodeJSON(out, result)
	}
	reader := stdin
	if input != "-" {
		if strings.HasPrefix(strings.TrimSpace(input), "{") || strings.HasPrefix(strings.TrimSpace(input), "[") {
			return invalidField("input", "--input accepts a file path or '-' for stdin, never inline JSON; use collaboration "+action+" --help for a stdin example")
		}
		f, err := os.Open(input)
		if err != nil {
			return invalidField("input", "cannot open input file; --input requires FILE or '-' for stdin; use collaboration "+action+" --help")
		}
		defer f.Close()
		reader = f
	}
	var body struct {
		collaborationSelection
		Message          string `json:"message,omitempty"`
		TaskURL          string `json:"task_url,omitempty"`
		IntegrationID    string `json:"integration_id,omitempty"`
		StartImmediately bool   `json:"start_immediately,omitempty"`
	}
	decoder := json.NewDecoder(io.LimitReader(reader, 64<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		return err
	}
	if decoder.Decode(new(any)) != io.EOF || body.Source != (RoomIdentity{}) {
		return ErrRequest
	}
	if action == "launch" && id == "" && (body.RepositoryURL == "" || body.TaskURL != "" || body.Root != (taskapi.TaskRef{})) {
		return invalidField("id", "Platform launches require --id STABLE_ID. Reuse the original ID and input on retry. For a built-in plan supply repository_url instead. If unknown, ask the user with send before launch.")
	}
	client := cliClient{endpoint: endpoint, http: &http.Client{}}
	identity, err := client.identity(ctx, room, env)
	if err != nil {
		return err
	}
	if identity.Caller.Kind != "agent" {
		return ErrIdentity
	}
	var result json.RawMessage
	err = client.request(ctx, "/v1/collaboration/"+action, collaborationConversationRequest{ServiceInfo: identity.ServiceInfo, Caller: identity.Caller, OperationID: id, Input: body.collaborationSelection, Message: body.Message, TaskURL: body.TaskURL, IntegrationID: body.IntegrationID, StartImmediately: body.StartImmediately}, &result)
	if err != nil {
		return err
	}
	if action == "launch" {
		return writeCollaborationLaunchOutput(out, result)
	}
	return writeOutput(out, result)
}

// Only the local CLI sees argv. The service performs two ordinary authenticated
// status reads and never executes a command from an HTTP request.
func runWorkerCheck(ctx context.Context, args []string, before collaboration.ExecutionView, out, stderr io.Writer, read func() (collaboration.ExecutionView, error)) error {
	return checkWorkspaceCommand(ctx, args, before, out, stderr, nil, read)
}
func checkWorkspaceCommand(ctx context.Context, args []string, before collaboration.ExecutionView, out, stderr io.Writer, sandbox workerCommand, read func() (collaboration.ExecutionView, error)) error {
	if !before.ManagedCommit || before.WorkspaceChanges == nil || before.WorkspaceChanges.Digest == "" {
		return invalidField("check", "No active managed workspace. No test ran.")
	}
	if before.WorkspaceChanges.Excluded > 0 {
		return invalidField("check", "Ignored files could affect testing. No test ran. Isolate those inputs or record unverified requirements.")
	}
	var exit int
	var runErr error
	if sandbox != nil {
		text, code, err := sandbox(args)
		if err != nil {
			return err
		}
		if _, err = io.WriteString(out, text); err != nil {
			return err
		}
		exit = code
		if code != 0 {
			runErr = fmt.Errorf("test exit %d", code)
		}
	} else {
		cmd := exec.CommandContext(ctx, args[0], args[1:]...)
		cmd.Stdout, cmd.Stderr = out, stderr
		runErr = cmd.Run()
		if cmd.ProcessState == nil {
			return runErr
		}
		exit = cmd.ProcessState.ExitCode()
	}
	after, err := read()
	if err != nil {
		return fmt.Errorf("test finished without a final workspace observation, report as unverified: %w", err)
	}
	if after.Assignment != before.Assignment || after.Revision != before.Revision || after.WorkspaceChanges == nil || after.WorkspaceChanges.Excluded > 0 || after.WorkspaceChanges.Digest != before.WorkspaceChanges.Digest {
		return invalidField("check", "Test finished but workspace or execution changed. Recheck status and rerun affected tests before reporting results.")
	}
	if _, err = fmt.Fprintf(out, "\nTest exit=%d revision=%d checked_digest=%s\n", exit, before.Revision, before.WorkspaceChanges.Digest); err != nil {
		return err
	}
	return runErr
}
