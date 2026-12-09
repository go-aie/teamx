package room

import (
	"context"
	"encoding/json"
	"flag"
	"io"
	"net/http"
	"os"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

const collaborationCLIHelp = `Usage: teamx collaboration status|checkpoint|delivery|start|finish|stop|pause|continue|reconcile|control --assignment ID [--room ROOM] [--id STABLE_ID] [--revision N] [--input FILE|-]
status reads the current Assignment; checkpoint/delivery accept a JSON object from --input (default stdin).
checkpoint input: {"checkpoint":{"stage":"impl","progress":"actual progress","branch":"task/name","commit":"exact revision"},"waiting":"explicit reason"}
delivery input: {"delivery":{"base":"exact baseline","branch":"task/name","commit":"exact published revision","changes":["changed paths"],"verification_refs":["actual command/result references"],"dependencies":[],"unverified":[],"review_id":""}}
A member may submit only its own worker checkpoint/delivery; the operator may record evidence. A delivery is pending technical verification; normal turn completion and input reads never complete the task.
start (human): --revision is the prepared member journal revision; optional --input supplies {"dependencies":[{"task":TASK_REF,"commit":"exact version"}]}. Requires the selected task source, prepared Workspace and one prepared Assignment.
finish (lead/operator): input {"action":"close_completed"} or {"action":"submit"}; explicitly accepts the saved delivery after verification. Remote exact versions are rechecked. Review submission is not task completion.
stop (human): settles the original member/Session/tools before releasing the native claim. It does not complete or archive the task.
The service owns claim handles and renewals. Never issue native claim/complete/release commands or inspect private credentials. Retry with the same ID and arguments; unknown outcomes require reconciliation, not a new ID. control (human): --input {"action":"status|pause_dispatch|continue_dispatch|pause|continue|end|stop_task|continue_task","task":TASK_REF}; --revision refers to the collaboration control record (initially 1). continue_task requires the old Assignment to be archived and clears only that task stop. stop_task requires --assignment and settles, releases and archives that exact Assignment; it retains the task stop across later global continue. Other actions omit task.
pause/continue/reconcile (human) require --revision from execution status control_revision and a stable --id. Pause retains the lease; continue verifies ownership and original input/action settlement. Unknown writes are inspected without replay. A restart remains paused until an explicit continue.
`

func runCollaborationCLI(ctx context.Context, args []string, stdin io.Reader, out, stderr io.Writer, env func(string) string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		return writeOutput(out, []byte(collaborationCLIHelp))
	}
	action, args := args[0], args[1:]
	switch action {
	case "status", "checkpoint", "delivery", "start", "finish", "stop", "pause", "continue", "reconcile", "control":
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
	if flags.NArg() != 0 || *assignment == "" && action != "control" {
		return ErrRequest
	}
	inputProvided := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "input" {
			inputProvided = true
		}
	})
	req := collaborationExecutionRequest{AssignmentID: *assignment, OperationID: *id, ExpectedRevision: *rev}
	if action == "control" || action == "checkpoint" || action == "delivery" || action == "finish" || action == "start" && inputProvided {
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
			Checkpoint   json.RawMessage             `json:"checkpoint"`
			Waiting      string                      `json:"waiting"`
			Delivery     json.RawMessage             `json:"delivery"`
			Action       string                      `json:"action"`
			Dependencies []taskapi.DependencyVersion `json:"dependencies"`
			Task         taskapi.TaskRef             `json:"task"`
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
		req.Task = body.Task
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
	if e := client.request(ctx, "/v1/collaboration/"+action, req, &result); e != nil {
		return e
	}
	data, e := json.Marshal(result)
	if e != nil {
		return e
	}
	return writeOutput(out, append(data, '\n'))
}
