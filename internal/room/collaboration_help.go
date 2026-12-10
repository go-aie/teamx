package room

// Fixed operation help is shared by the CLI and its local help projection.
// Guides refer here for syntax; provider TaskSource still owns path validation.
const collaborationLaunchExample = `{
  "source_seq": 1,
  "platform_id": "PLATFORM_ID",
  "platform_version": 1,
  "root": {"provider":"scion","instance":"https://scion.example","scope":"owner/repository","native_id":"2"},
  "integration": {"provider":"scion","instance":"https://scion.example","scope":"owner/repository","native_id":"3"},
  "max_parallel_workers": 3,
  "branch_scope": ["task/*"],
  "operation_scope": ["publish-task-branch"]
}`

func collaborationHelpText(action string) (string, bool) {
	switch action {
	case "":
		return collaborationCLIHelp, true
	case "plan":
		return `Usage: teamx collaboration plan --input FILE|-
Source Agent: read task connections/current Workspace with {"source_seq":1}.
For an authoritative task scope add platform_id, platform_version and either task_url (the original task link) or root (the complete TaskRef below). Planning creates no Room or workers. Read task_readiness and repository_readiness separately: verified task facts remain available when the repository is blocked. Repository readiness reports the verified branch/changeset or a blocker; it is an observation, not startup authorization or a frozen snapshot. Launch rechecks the baseline before creating a Room and during Workspace preparation.
--input accepts a file path or '-' for stdin, never inline JSON.
Example (stdin; replace values with the original human message and observed connection):
teamx collaboration plan --input - <<'JSON'
{"source_seq":1,"platform_id":"PLATFORM_ID","platform_version":1,"task_url":"https://scion.example/owner/repository/issues/2"}
JSON
TaskRef: {"provider":"scion","instance":"https://scion.example","scope":"owner/repository","native_id":"2"}
Use all four fields returned by the selected task source; provider-specific path rules come from that source. Do not guess TaskRef fields.
Use collaboration launch --help for an explicitly authorized start. overview is only for the target collaboration lead; status requires an exact Assignment ID.
`, true
	case "launch":
		return `Usage: teamx collaboration launch --id STABLE_ID --input FILE|-
Source Agent: start the exact scope only under an explicit original human request.
--input accepts a file path or '-' for stdin, never inline JSON. Source identity is bound by the host; do not supply source Room or human identity.
Example (stdin; replace values with observed connection and task facts):
teamx collaboration launch --id STABLE_ID --input - <<'JSON'
` + collaborationLaunchExample + `
JSON
root and integration each require the complete TaskRef: provider, instance, scope, native_id. Use authoritative plan results and the selected TaskSource's path rules; native_id is a string. Generic lead/workers need no team or role. root is the exact requested task root returned by plan; integration is the selected final delivery task in that scope. Do not replace the root with the integration task. Optional name is a string. branch_scope and operation_scope are arrays of strings; their defaults are ["task/*"] and ["publish-task-branch"]. Reuse those defaults for ordinary task-branch work; do not invent permission names such as no-merge or task-branches-only. Omit these fields when no narrower scope was requested. Task-branch publication does not authorize merge or deployment.
The same human source message, platform and task root can admit only one launch. A different ID, name or option returns a conflict with the original launch/Room reference and performs no recovery. Inspect that result before explicitly resuming its exact input. A new explicit human message may authorize another launch for the same root. Historical duplicates require launch-status --source-seq SEQ; never choose one automatically.
Read collaboration launch-status --id STABLE_ID (or --source-seq SEQ if the ID is lost) for saved stages and operation references. Querying never continues creation. Reuse the same ID and exact input for uncertainty or workspace_running. repository_preflight with outcome=not_applied means this launch created no Room or Workspace; resolve the blocker under the original human authorization and retain the same ID/input. A failure can occur after Room creation; never switch IDs to probe or infer that nothing was created. Repository baseline failures require checking the exact repository; initialization needs explicit authorization. dispatch_enabled confirms dispatch admission, not completion. Replays preserve dispatch_paused/ended human controls.
overview is lead-only in the target collaboration; status --assignment ID reads an Assignment, not a launch or Room ID. This command grants no unrelated Room control.
`, true
	case "launch-status":
		return `Usage: teamx collaboration launch-status --id LAUNCH_ID
       teamx collaboration launch-status --source-seq SEQ
Source Room's current non-worker member only: read the saved result associated with the original human message. Identity and message visibility are checked; unrelated Room results remain private.
Examples:
teamx collaboration launch-status --id ORIGINAL_LAUNCH_ID
teamx collaboration launch-status --source-seq 1
Provide exactly one selector; no --input, --assignment or --revision. This reads only original Room, Workspace and control records: no remote I/O, runtime start, initialization or recovery. Use plan for fresh repository facts. Missing Workspace records mean workspace_not_reserved, not a diagnosed repository failure. Multiple historical matches are listed with a warning; never select, merge or delete automatically.
A partial launch retains its original ID/input. Resolve the reported prerequisite before explicitly continuing that same launch; Workspace recovery and human pause/end remain with their existing owners. Dispatch admission is not task completion. overview is for the target lead; status --assignment ID is for an Assignment.
`, true
	case "overview":
		return `Usage: teamx collaboration overview
Target collaboration lead only: reads this collaboration's frozen scope, tasks, exact Assignment IDs and saved deliveries. No --input or source_seq is required.
Example: teamx collaboration overview
Source-conversation Agents and workers cannot use overview to inspect launch results. Sources use launch-status --id LAUNCH_ID or --source-seq SEQ to inspect their linked result; uncertain launches retain the same ID and input. status --assignment ID reads an exact Assignment. Stale observations never prove completion; private peer bodies and claim handles are not returned.
`, true
	case "status":
		return `Usage: teamx collaboration status --assignment ID
Read the exact Assignment under the current member/operator permissions.
Example: teamx collaboration status --assignment RETURNED_ASSIGNMENT_ID
--assignment is required; launch IDs and Room IDs are not Assignment IDs. Target leads use collaboration overview for scope and Assignment references. Source Agents use launch-status --id LAUNCH_ID or --source-seq SEQ for their linked result and retain the same launch ID/input on uncertainty; do not use status to diagnose a launch or infer snapshot corruption.
`, true
	case "constraints", "message", "question", "question_read", "publish_question", "reply", "checkpoint", "delivery", "start", "finish", "stop", "pause", "continue", "reconcile", "control":
		return collaborationCLIHelp, true
	}
	return "", false
}

func missingCollaborationAssignment() error {
	return &requestDiagnostic{cause: ErrRequest, Field: "assignment", Reason: "missing_assignment", Message: "collaboration status requires --assignment ID for an exact Assignment", Hint: "A launch ID or Room ID is not an Assignment ID. Read collaboration status --help; overview is only for the target collaboration lead."}
}
