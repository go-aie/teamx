package room

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

const collaborationCLIHelp = `Usage: teamx collaboration plan|launch|overview|message|question|question_read|publish_question|reply|constraints|status|checkpoint|delivery|start|finish|stop|pause|continue|reconcile|control [--assignment ID] [--room ROOM] [--id STABLE_ID] [--revision N] [--input FILE|-]
overview (lead only): reads this collaboration's frozen scope, tasks, assignment IDs and deliveries from existing service state. No input or human source_seq is required. Stale observations never establish completion.
plan (source Agent): --input {"source_seq":N} lists available task connections and current Workspace. Add platform_id/platform_version plus root: TASK_REF or task_url: "original link" to read the authoritative scope. It creates no Room or workers.
launch (source Agent): requires --id STABLE_ID and --input {"source_seq":N,"platform_id":"...","platform_version":N,"root":TASK_REF,"integration":TASK_REF,"max_parallel_workers":3}. Use only an explicit human request to start this scope; ask only for missing facts. Default built-in lead/workers need no team or role. Defaults publish task/* branches only, without merge/deployment. Optional name, branch_scope, operation_scope refine the authorized request. The source identity is bound, not supplied by the Agent. Reuse ID and exact payload while workspace_running; this continues the original Workspace/dispatch intents. dispatch_enabled confirms dispatch was enabled, not task completion. dispatch_paused/ended report later saved human controls; replay never undoes them. No authority to control unrelated Rooms is granted.
constraints (operator): --input {"source_seq":N}, --revision is the current constraints revision (initially 0). Requires a fully settled global pause; source_seq must be the operator's saved public message. Replaces supplemental constraint context within the frozen scope; does not grant permissions. Retry the same --id and source on uncertainty.
message|question|question_read|publish_question|reply accept JSON via --input and an exact --assignment.
message: {"text":"...","target_assignment_id":"...","target_membership_id":"...","shared":false}; use empty target_assignment_id for the lead. --id is stable; shared also notifies lead.
question (worker): {"text":"business question","turn_number":CURRENT_TURN}; saves the original matters question and alerts lead without public send.
question_read / publish_question (lead/operator): {"object_ref":"...","unit_ref":"...","question_ref":"..."}; publication uses only the saved original author and text.
reply (operator): same refs plus source_seq of an explicit human reply_to the published question; alternatively text with stable --id publishes the selected saved question and records a real human reply. Answers are also recovered automatically; lead availability is not required. Business answers and technical approval never grant platform/backend permissions.
status reads the current Assignment; checkpoint/delivery accept a JSON object from --input (default stdin).
checkpoint, delivery, start, finish, stop, pause, continue, reconcile and constraints REQUIRE --id STABLE_ID. Reuse that exact ID and payload on retry; the ID is a CLI flag, not a JSON field.
checkpoint input: {"checkpoint":{"stage":"impl","progress":"actual progress","branch":"task/name","commit":"exact revision"},"waiting":"explicit reason"}
delivery input: {"delivery":{"base":"exact baseline","branch":"task/name","commit":"exact published revision","changes":["changed paths"],"verification_refs":["actual command/result references"],"dependencies":[],"unverified":[],"review_id":""}}
A member may submit only its own worker checkpoint/delivery; the operator may record evidence. A delivery is pending technical verification; normal turn completion and input reads never complete the task.
start (human): --revision is the prepared member journal revision; optional --input supplies {"dependencies":[{"task":TASK_REF,"commit":"exact version"}]}. Requires the selected task source, prepared Workspace and one prepared Assignment.
finish (lead/operator): input {"action":"close_completed"} or {"action":"submit"}; explicitly accepts the saved delivery after verification. Remote exact versions are rechecked. Review submission is not task completion.
stop (human): settles the original member/Session/tools before releasing the native claim. It does not complete or archive the task.
The service owns claim handles and renewals. Never issue native claim/complete/release commands or inspect private credentials. Retry with the same ID and arguments; unknown outcomes require reconciliation, not a new ID. control (human): dispatch uses {"action":"dispatch","preset":"FROZEN_WORKER_ROLE"} to enable native ready dispatch for this Room. While dispatch is paused, set_parallel accepts {"action":"set_parallel","max_parallel_workers":1} (1-31); lowering never cancels existing assignments. control --input {"action":"status|pause_dispatch|continue_dispatch|pause|continue|end|stop_task|continue_task","task":TASK_REF}; --revision refers to the collaboration control record (initially 1). continue_task requires the old Assignment to be archived and clears only that task stop. stop_task requires --assignment and settles, releases and archives that exact Assignment; it retains the task stop across later global continue. Other actions omit task.
pause/continue/reconcile (human) require --revision from execution status control_revision and a stable --id. Pause retains the lease; continue verifies ownership and original input/action settlement. Unknown writes are inspected without replay. A restart remains paused until an explicit continue.
`

func runCollaborationCLI(ctx context.Context, args []string, stdin io.Reader, out, stderr io.Writer, env func(string) string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		return writeOutput(out, []byte(collaborationCLIHelp))
	}
	action, args := args[0], args[1:]
	switch action {
	case "plan", "launch", "overview", "constraints", "message", "question", "question_read", "publish_question", "reply", "status", "checkpoint", "delivery", "start", "finish", "stop", "pause", "continue", "reconcile", "control":
	default:
		return ErrRequest
	}
	flags := flag.NewFlagSet("collaboration "+action, flag.ContinueOnError)
	flags.SetOutput(stderr)
	endpoint := env("TEAMX_ENDPOINT")
	if endpoint == "" {
		endpoint = "http://127.0.0.1:8088"
	}
	flags.StringVar(&endpoint, "endpoint", endpoint, "TeamX endpoint")
	room := flags.String("room", env("TEAMX_ROOM_ID"), "Room ID")
	assignment := flags.String("assignment", "", "exact Assignment ID")
	id := flags.String("id", "", "stable operation ID")
	rev := flags.Uint64("revision", 0, "prepared member journal revision")
	input := flags.String("input", "-", "JSON input file or stdin")
	_ = flags.Bool("json", true, "write JSON")
	if e := flags.Parse(args); e != nil {
		return e
	}
	if flags.NArg() != 0 || *assignment == "" && action != "control" && action != "constraints" && action != "plan" && action != "launch" && action != "overview" {
		return ErrRequest
	}
	switch action {
	case "launch", "checkpoint", "delivery", "start", "finish", "stop", "pause", "continue", "reconcile", "constraints":
		if *id == "" {
			return fmt.Errorf("collaboration %s requires --id STABLE_ID; reuse the same ID and payload on retry: %w", action, ErrRequest)
		}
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
	if action == "constraints" || action == "control" || action == "checkpoint" || action == "delivery" || action == "finish" || action == "start" && inputProvided {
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
			Checkpoint         json.RawMessage             `json:"checkpoint"`
			Waiting            string                      `json:"waiting"`
			Delivery           json.RawMessage             `json:"delivery"`
			Action             string                      `json:"action"`
			Dependencies       []taskapi.DependencyVersion `json:"dependencies"`
			SourceSeq          uint64                      `json:"source_seq"`
			Task               taskapi.TaskRef             `json:"task"`
			Preset             string                      `json:"preset"`
			MaxParallelWorkers int                         `json:"max_parallel_workers"`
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
		if body.Delivery != nil {
			if e := json.Unmarshal(body.Delivery, &req.Delivery); e != nil {
				return e
			}
		}
		req.SourceSeq = body.SourceSeq
		req.Task = body.Task
		req.Preset = body.Preset
		req.MaxParallelWorkers = body.MaxParallelWorkers
		req.Dependencies = body.Dependencies
		req.Waiting = body.Waiting
		req.Action = taskapi.Action(body.Action)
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
		return writeOutput(out, result)
	}
	reader := stdin
	if input != "-" {
		f, err := os.Open(input)
		if err != nil {
			return err
		}
		defer f.Close()
		reader = f
	}
	var body struct {
		collaborationSelection
		TaskURL string `json:"task_url,omitempty"`
	}
	decoder := json.NewDecoder(io.LimitReader(reader, 64<<10))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&body); err != nil {
		return err
	}
	if decoder.Decode(new(any)) != io.EOF || body.Source != (RoomIdentity{}) {
		return ErrRequest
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
	err = client.request(ctx, "/v1/collaboration/"+action, collaborationConversationRequest{ServiceInfo: identity.ServiceInfo, Caller: identity.Caller, OperationID: id, Input: body.collaborationSelection, TaskURL: body.TaskURL}, &result)
	if err != nil {
		return err
	}
	return writeOutput(out, result)
}
