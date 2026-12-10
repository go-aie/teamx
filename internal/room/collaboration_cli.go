package room

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

const collaborationCLIHelp = `Usage: teamx collaboration plan|launch|launch-status|end|delete|prepare-lead|overview|message|question|question_read|publish_question|reply|constraints|status|checkpoint|publish|delivery|review|merge|acceptance|request_changes|start|finish|stop|pause|continue|reconcile|control [--assignment ID] [--room ROOM] [--id STABLE_ID] [--revision N] [--input FILE|-]
end (source Agent): explicit new human instruction from the original launch author only. Read end --help. Use --id END_OPERATION_ID --revision CONTROL_REVISION and input {"source_seq":NEW_HUMAN_SEQ,"launch_id":"ORIGINAL_LAUNCH_ID","target":{"room_id":"...","room_instance":"..."}}. Settles and releases through the original control owner, retires workers and retains history. Reuse the original ID/input/revision after uncertainty; launch-status uses the launch ID or original startup source sequence. Report ended only when end.done and end.responsibility_settled are true. No source delete, pause, resume or reconcile authority is granted.
delete (source Agent): a separate explicit deletion instruction from the original human author may end and permanently delete the exact linked target. Read delete --help. Keep its own stable operation ID, original input and first revision. Only deletion.deleted with deleted_at confirms removal. A capability question, pause or end alone never authorizes deletion. Existing unknown-outcome gates remain with the operator.
launch-status (source Agent): --id LAUNCH_ID or --source-seq START_SEQ reads saved linked Room/Workspace/lead-preparation/control and deletion receipts, including after target removal. No input, remote check, runtime startup or recovery. Only deletion.deleted with deleted_at confirms deletion; a deleted result has no Room link. Multiple historical matches are listed without choosing one. Never relaunch a deleting/deleted original launch.
overview (lead only): reads this collaboration's frozen scope, tasks, assignment IDs and deliveries from existing service state. No input or human source_seq is required. progress contains shared task stages, runtime states, reasons, next owners, leaf counts and source/dispatch freshness; native state, delivery and model runtime are separate facts. Stale observations never establish completion.
--input FILE|- accepts a file path or stdin, never inline JSON. Use plan --help and launch --help for complete TaskRef/stdin examples. TaskRef contains provider, instance, scope and native_id (string); obtain exact values from the selected task source.
plan (source Agent): JSON input {"source_seq":N} lists available task connections and current Workspace. Add platform_id/platform_version plus root: TASK_REF or task_url: "original link" to read the authoritative scope. It creates no Room or workers. Read task_readiness and repository_readiness separately; repository_readiness includes verified branch/changeset or an accurate blocker. Readiness is an observation and launch rechecks it.
launch (source Agent): requires --id STABLE_ID and JSON input {"source_seq":N,"platform_id":"...","platform_version":N,"root":TASK_REF,"integration":TASK_REF,"max_parallel_workers":3}. Use only an explicit human request to start this scope; ask only for missing facts. Default built-in lead/workers need no team or role. Defaults publish task/* branches only, without merge/deployment. Optional name, branch_scope, operation_scope refine the authorized request. The source identity is bound, not supplied by the Agent. The lead receives the selected platform tool after Workspace preparation and before dispatch. A lead_preparation_blocked result retains the Room and exact member configuration target. Reuse ID and exact payload while workspace_running or on uncertainty; failures can follow Room creation. dispatch_enabled confirms dispatch was enabled, not task completion. dispatch_paused/ended report later saved human controls; replay never undoes them. No authority to control unrelated Rooms is granted.
constraints (operator): JSON input {"source_seq":N}, --revision is the current constraints revision (initially 0). Requires a fully settled global pause; source_seq must be the operator's saved public message. Replaces supplemental constraint context within the frozen scope; does not grant permissions. Retry the same --id and source on uncertainty.
prepare-lead (operator): --id ORIGINAL_CREATE_ID --room COLLABORATION_ROOM prepares only the frozen lead's selected platform tool after Workspace preparation. The original control record keeps its receipt. Replays preserve revoked/disabled tools, pause and end; existing Rooms use member platform configuration for explicit repair. It grants no notifications, sibling tools or new action authorization.
message|question|question_read|publish_question|reply accept JSON via --input and an exact --assignment.
message: {"text":"...","target_assignment_id":"...","target_membership_id":"...","shared":false}; use empty target_assignment_id for the lead. --id is stable; shared also notifies lead.
question (worker/lead): {"text":"business question","turn_number":CURRENT_TURN}; saves the original matters question in the caller's own member store. Workers alert lead without public send; leads publish their saved original question when a concrete human decision is needed. Both require an existing exact Assignment and a valid current turn.
question_read / publish_question (lead/operator): {"object_ref":"...","unit_ref":"...","question_ref":"..."}; include question_owner with the exact {room_id,room_instance,agent_id,membership_id} returned by view/overview (omission retains historical worker ownership). publication uses only the saved original author and text.
reply (operator): same refs plus source_seq of an explicit human reply_to the published question; alternatively text with stable --id publishes the selected saved question and records a real human reply. Include the same question_owner. Answers are also recovered automatically; lead availability is not required. Lead-owned answers return only to the lead; they never wake the worker. Business answers and technical approval never grant platform/backend permissions.
status requires --assignment ID and reads that exact Assignment, not a launch ID or Room ID; checkpoint/delivery accept a JSON object from --input (default stdin).
checkpoint, publish, review, merge, delivery, acceptance, request_changes, start, finish, stop, pause, continue, reconcile and constraints REQUIRE --id STABLE_ID. Reuse that exact ID and payload on retry; the ID is a CLI flag, not a JSON field.
checkpoint input: {"checkpoint":{"stage":"impl","progress":"actual progress","branch":"task/name","commit":"exact revision"},"waiting":"explicit reason"}
delivery input: {"delivery":{"base":"exact baseline","branch":"task/name","commit":"exact published revision","changes":["changed paths"],"verification_refs":["actual command/result references"],"dependencies":[],"unverified":[],"notes":[],"review_id":""}}
A member may submit only its own worker checkpoint/delivery; the operator may record evidence. A delivery is pending technical verification; normal turn completion and input reads never complete the task.
start (human): --revision is the prepared member journal revision; optional --input supplies {"dependencies":[{"task":TASK_REF,"commit":"exact version"}]}. Requires the selected task source, prepared Workspace and one prepared Assignment.
publish (original worker, code policy only): --revision is execution revision. JSON input {"publish":{"expected_head":{"repository":{"provider":"...","instance":"...","repository_id":"..."},"id":"EXACT_COMMIT"}}}. The host fixes the prepared directory and unique task branch. Read publications in status for the actual remote head; a rewritten head needs new checks. Preserve ID/body/revision on retry. Unknown outcomes require operator reconcile, which only inspects the saved intent. This step does not create a Review or complete a task; complete code-policy launch remains unavailable until all gates pass.
merge (lead/operator, explicit code policy): --revision is execution revision; input {"merge":{"delivery_id":"SAVED_ID","acceptance_id":"ACCEPTED_AUTHOR_ID"}}. Read merge --help and status.code_merges. Target protection, frozen human authorization, current independent review and settled author execution are mandatory. Pending/unknown only permits operator read-only reconcile. Generic isolated coverage does not enable Scion native merge, result completion or full launch.
acceptance (lead/operator): requires --revision from execution status revision, not control_revision. JSON input {"acceptance":{"delivery_id":"SAVED_ID","delivery_digest":"SAVED_DIGEST","decision":"accepted","checks":[{"commit":"EXACT_COMMIT","description":"actual check","result":"passed","source":"manual","executor":"actual verifier","evidence":["actual external record"],"required":true}],"resolutions":[],"summary":"technical conclusion"}}. Read delivery_id/delivery_digest from status. Decisions: accepted, ready_for_review, needs_verification, changes_requested. Sources: author_report, independent_execution, manual; external references are reviewer assertions, never fabricated tool receipts. checks must name the exact commit. Every original unverified item needs one resolution {"index":0,"original":"exact original text","outcome":"verified|out_of_scope|review_pending","reason":"specific reason","evidence":["actual record"]}; review_pending is permitted only for ready_for_review. Failed checks and missing required checks block acceptance. Natural-language scope and evidence sufficiency remain the actual reviewer's responsibility. The host supplies reviewer/time/digest ownership. Saving acceptance does not close the task.
request_changes (lead/operator): --revision is execution revision. Input {"request_changes":{"delivery_id":"SAVED_ID","acceptance_id":"SAVED_CONCLUSION_ID","kind":"verification","summary":"specific supplemental checks"}}. kind is verification or rework; reference a saved acceptance or an exact published Assignment question_ref. This invalidates old acceptance immediately and delivers one stable directed input to the same worker/Membership/Session without acquiring a new claim. It cannot lift pause/stop, restore revoked tools or bypass unknown actions. Use status to inspect the saved request and publication seq; retry same ID/body/revision after a lost response.
delivery revision (worker/operator): --revision is execution revision; input {"supersedes_delivery_id":"CURRENT_DELIVERY_ID","delivery":{...}} after an admitted technical request. Keep original baseline, branch/operation scope and exact dependencies. Verification may reuse the commit; rework requires a new exact commit. Prior delivery bodies/receipts remain readable; retrying an old ID cannot roll back the current version. notes holds historical/out-of-scope reminders; unverified holds unresolved requirements. Old unverified text is never silently reclassified.
finish (lead/operator): input {"action":"close_completed","delivery_id":"SAVED_ID","acceptance_id":"ACCEPTED_ID"} or {"action":"submit","delivery_id":"SAVED_ID","acceptance_id":"READY_FOR_REVIEW_ID"}. Requires the latest valid conclusion for the exact current delivery. close_completed requires accepted; submit requires ready_for_review and an exact native ReviewID/revision/head, and leaves review unfinished. Remote exact versions, latest scope/dependencies, claim ownership and local settlement are rechecked. A pre-native-write failure retains failure_stage for retry with the same ID/body; only an explicit request_changes after confirmed settlement can supersede it. The old finish ID then returns collaboration_finish_superseded. An uncertain native write is only inspected, never replayed.
stop (human): settles the original member/Session/tools before releasing the native claim. It does not complete or archive the task.
The service owns claim handles and renewals. Never issue native claim/complete/release commands or inspect private credentials. Retry with the same ID and arguments; unknown outcomes require reconciliation, not a new ID. control (human): dispatch uses {"action":"dispatch","preset":"FROZEN_WORKER_ROLE"} to enable native ready dispatch for this Room. While dispatch is paused, set_parallel accepts {"action":"set_parallel","max_parallel_workers":1} (1-31); lowering never cancels existing assignments. control JSON input: {"action":"status|pause_dispatch|continue_dispatch|pause|continue|end|stop_task|continue_task","task":TASK_REF}; --revision refers to the collaboration control record (initially 1). continue_task requires the old Assignment to be archived and clears only that task stop. stop_task requires --assignment and settles, releases and archives that exact Assignment; it retains the task stop across later global continue. Other actions omit task. For an explicit code-policy final target, the original human may use control --assignment ID with {"action":"authorize_final","source_seq":ORIGINAL_SOURCE_HUMAN_MESSAGE_SEQ} and --revision EXECUTION_REVISION to save a bounded target grant; this action does not use control_revision, mutate Definition, or bypass native gates. See merge --help.
pause/continue/reconcile (human) require --revision from execution status control_revision and a stable --id. Pause retains the lease; continue verifies ownership and original input/action settlement. Unknown writes are inspected without replay. A restart remains paused until an explicit continue.
`

func runCollaborationCLI(ctx context.Context, args []string, stdin io.Reader, out, stderr io.Writer, env func(string) string) error {
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" {
		return writeOutput(out, []byte(collaborationCLIHelp+collaborationAcceptanceWorkflow+collaborationCodeAcceptanceHelp))
	}
	action, args := args[0], args[1:]
	help, known := collaborationHelpText(action)
	if !known {
		return ErrRequest
	}
	for _, arg := range args {
		if arg == "--help" || arg == "-h" {
			return writeOutput(out, []byte(help))
		}
	}
	flags := flag.NewFlagSet("collaboration "+action, flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { _, _ = io.WriteString(stderr, help) }
	endpoint := env("TEAMX_ENDPOINT")
	if endpoint == "" {
		endpoint = "http://127.0.0.1:8088"
	}
	flags.StringVar(&endpoint, "endpoint", endpoint, "TeamX endpoint")
	room := flags.String("room", env("TEAMX_ROOM_ID"), "Room ID")
	assignment := flags.String("assignment", "", "exact Assignment ID")
	id := flags.String("id", "", "stable operation ID")
	sourceSeq := flags.Uint64("source-seq", 0, "original human source sequence for launch-status")
	rev := flags.Uint64("revision", 0, "operation owner revision (execution revision for acceptance/request_changes/delivery revision; control_revision for pause/continue/reconcile)")
	input := flags.String("input", "-", "JSON input file or stdin")
	_ = flags.Bool("json", true, "write JSON")
	if e := flags.Parse(args); e != nil {
		return e
	}
	provided := map[string]bool{}
	flags.Visit(func(f *flag.Flag) { provided[f.Name] = true })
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
		return writeOutput(out, result)
	}
	if provided["source-seq"] {
		return invalidField("source-seq", "--source-seq is only used by launch-status; launch and plan obtain source_seq from --input")
	}
	if action == "status" && *assignment == "" {
		return missingCollaborationAssignment()
	}
	if flags.NArg() != 0 || *assignment == "" && action != "control" && action != "constraints" && action != "plan" && action != "launch" && action != "overview" && action != "prepare-lead" {
		return ErrRequest
	}
	switch action {
	case "prepare-lead", "launch", "checkpoint", "publish", "review", "merge", "delivery", "acceptance", "request_changes", "start", "finish", "stop", "pause", "continue", "reconcile", "constraints":
		if *id == "" {
			return fmt.Errorf("collaboration %s requires --id STABLE_ID; reuse the same ID and payload on retry: %w", action, ErrRequest)
		}
	}
	if (action == "merge" || action == "review" || action == "publish" || action == "acceptance" || action == "request_changes") && *rev == 0 {
		return invalidField("revision", "--revision requires the exact Execution.Revision from collaboration status; control_revision is for human controls")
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
			Merge                *collaboration.MergeInput      `json:"merge"`
			Review               *collaboration.ReviewInput     `json:"review"`
			Publish              *collaboration.PublishInput    `json:"publish"`
			Acceptance           *collaboration.AcceptanceInput `json:"acceptance"`
			Technical            *collaboration.TechnicalInput  `json:"request_changes"`
			DeliveryID           string                         `json:"delivery_id"`
			AcceptanceID         string                         `json:"acceptance_id"`
			SupersedesDeliveryID string                         `json:"supersedes_delivery_id"`
			Checkpoint           json.RawMessage                `json:"checkpoint"`
			Waiting              string                         `json:"waiting"`
			Delivery             json.RawMessage                `json:"delivery"`
			Action               string                         `json:"action"`
			Dependencies         []taskapi.DependencyVersion    `json:"dependencies"`
			SourceSeq            uint64                         `json:"source_seq"`
			Task                 taskapi.TaskRef                `json:"task"`
			Preset               string                         `json:"preset"`
			MaxParallelWorkers   int                            `json:"max_parallel_workers"`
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
		req.Publish = body.Publish
		req.Review = body.Review
		req.Merge = body.Merge
		req.Acceptance = body.Acceptance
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
