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
  "target_branch": "main"
}`

// Existing sessions obtain this current guidance through offline CLI help; their
// frozen role text is never silently rewritten.
const collaborationAcceptanceWorkflow = `
Technical acceptance workflow (lead/operator):
1. teamx collaboration status --assignment ASSIGNMENT_ID
   Read delivery_id, delivery_digest, revision (Execution.Revision), current_acceptance_id, acceptances and finish_receipts. Inspect the actual commit and evidence. Reuse an existing current valid decision when appropriate; do not create duplicate conclusions routinely.
2. When a new conclusion is needed, verify the exact commit and resolve every original unverified item, then re-read status immediately before saving with one stable ID and its current execution revision. Fetch status and submit the prepared conclusion in the SAME shell/tool call, checking the delivery ID/digest still match the verified evidence. Do not hardcode a revision copied from an earlier model turn: ordinary maintenance can advance it while the model is thinking. A rejected unchanged attempt is not progress; follow the bounded correction rules below:
   teamx collaboration acceptance --assignment ASSIGNMENT_ID --id REVIEW_ID --revision EXECUTION_REVISION --input - <<'JSON'
{"acceptance":{"delivery_id":"CURRENT_DELIVERY_ID","delivery_digest":"CURRENT_DIGEST","decision":"accepted","checks":[{"commit":"EXACT_COMMIT","description":"Actual check","result":"passed","source":"manual","executor":"ACTUAL_VERIFIER","evidence":["ACTUAL_RECORD"],"required":true}],"resolutions":[],"summary":"Evidence-based conclusion"}}
JSON
   Inspect the saved receipt and returned acceptance ID. Chat approval, a filename or an invented acceptance_id is not a saved conclusion. Only status.delivery.unverified supplies resolution items: absent/empty unverified means resolutions=[]; never convert verification_refs or notes into requirements. Never fabricate checks or automatically change a decision to accepted. Native review requires ready_for_review/submit, not close_completed.
3. teamx collaboration finish --assignment ASSIGNMENT_ID --id FINISH_ID --input - <<'JSON'
{"action":"close_completed","delivery_id":"CURRENT_DELIVERY_ID","acceptance_id":"SAVED_REVIEW_ID"}
JSON
   Read actual completion/receipt; a saved conclusion or finish attempt alone is not completion.
Diagnostics survive HTTP/CLI as reason, outcome, original_operation_id, field, versions and hint:
- acceptance_missing / acceptance_not_found: this precondition rejection saved no finish attempt and issued no native write. Read status, verify evidence, save acceptance and cite its returned ID. Lead/operator already have technical authority; no unnecessary human reconcile or generic permission question.
- acceptance_stale / acceptance_decision_mismatch / delivery_mismatch / execution_revision_conflict: re-read current status and reassess the exact evidence and action; never automatically promote a conclusion.
- acceptance_checks_incomplete: inspect the named check/resolution field and supply real verification or request_changes. Do not erase original unverified text.
- execution_paused / execution_stopped / execution_control_pending / tool unavailable: operator uses the original controls or exact member platform configuration; technical writes cannot lift restrictions or restore grants.
- finish_prewrite_failed, outcome=attempt_saved: the local attempt is already saved. Inspect finish_receipts failure_stage/native_started; preserve the original ID/body for retry, or explicitly supersede with request_changes only after physical settlement.
- execution_operation_in_progress: wait for the original operation/settlement and inspect status; a saved finish returns outcome=attempt_saved and its original ID, never bypass it with new technical writes.
- execution_settlement_pending, outcome=attempt_saved: physical settlement is not confirmed, native writing has not started; inspect the original attempt and settlement/control owner, do not replace it.
- native_write_unknown, outcome=unknown: only the operator reconciles the original operation; never replay close or change IDs to probe.
A lost response or continuation uses exactly the original ID/body/revision. Only a definite outcome=not_applied rejection permits correcting a changed body/version as a new stable intent after reading current status; it is not a replay. If the reason and basis have not changed, stop repeating calls and report the exact blocker. Unknown reasons never imply automatic retry. Pause/continue/reconcile/stop and new tool authorization remain operator-only. Existing sessions read this current help and actual errors; common guide upgrades follow the original settled Session recovery/fingerprint gates, preserving frozen role text, history and unknown-action restrictions.
`

func collaborationHelpText(action string) (string, bool) {
	text, ok := collaborationOperationHelpText(action)
	if ok && (action == "" || action == "plan" || action == "launch") {
		text += "\nCode policy preflight: first plan with only source_seq to obtain space_id and current account IDs/versions for each binding.access; never guess access identities. Scion code development defaults to a complete code_policy even when omitted. The backend resolves the provider-owned task/code/review bindings, verified target branch and unique Epic/task branches. An explicit code_policy freezes version=1, bindings (task_binding/repository_binding/review_binding), target, epic, task_branch_prefix, strategy=merge_commit and authorization tied to the original human source. This is a fixed mandatory-review workflow, including independent result verification and no deployment. plan returns summary, all missing capabilities, independently resolved sources (including observed repository head), and fixed workflow steps. Source resolution is not authority to write; unavailable steps remain closed.  When a required capability is missing, launch returns code_policy_unsupported with outcome=not_applied and code_preflight before any startup write. An admitted launch uses the original create/Workspace/control owners to prepare the unique Epic at the observed target head before dispatch. Startup uncertainty retains the original launch ID and input; use launch-status for read-only evidence. Native target protection and safe task completion are separate blockers. The admitted Scion combination uses a same-subject exact-target land token and retains the original claim through review under continuous service maintenance; coding remains disabled during review. Expired or taken-over claims stop writes. Missing native Review readiness or queue evidence blocks merge/recovery. A persisted successful close can be rechecked; close without saved success stays unknown for operator inspection, never replayed or force-completed. Do not remove the policy to bypass rejection. Use delivery_mode=task_branch only for an explicit human request to publish branches without integration, or delivery_mode=non_code for explicit investigation/analysis. Never set either to evade a code capability blocker. Existing saved launches keep their original semantics. Missing integration or confirm_start=true creates a durable startup card in the source conversation and starts no workers; the original human confirms delivery scope there. Read launch-status with the same ID (or original source sequence) to recover awaiting_confirmation/startup_cancelled and the saved startup card without continuing it. Default plan returns root/tasks/integration, delivery_mode, code_policy and code_preflight; an explicit policy plan retains its direct preflight response. Fully specified authorized requests launch directly. The final target requires later human authorization by default.\n"
	}
	if ok && (action == "" || action == "delivery" || action == "status") {
		text += collaborationCodeReviewHelp
	}
	if ok && (action == "" || action == "status" || action == "acceptance" || action == "finish" || action == "request_changes" || action == "delivery") {
		text += collaborationAcceptanceWorkflow + collaborationCodeAcceptanceHelp
	}
	return text, ok
}

func collaborationOperationHelpText(action string) (string, bool) {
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
root and integration each require the complete TaskRef: provider, instance, scope, native_id. Use authoritative plan results and the selected TaskSource's path rules; native_id is a string. Generic lead/workers need no team or role. root is the exact requested task root returned by plan; integration is the selected final delivery task in that scope. Do not replace the root with the integration task. Optional name is a string. For Scion, omitted delivery_mode means code development with mandatory Review and integration. target_branch is optional (verified repository default); final-target merge waits for the human by default. Use confirm_start=true when scope or authorization needs confirmation; omit integration to let the startup card collect it. Never ask the human about code_policy fields. Explicit delivery_mode=task_branch or non_code retains ordinary collaboration. Its branch_scope and operation_scope arrays default to ["task/*"] and ["publish-task-branch"]; do not invent permission names such as no-merge or task-branches-only. Omit these fields when no narrower scope was requested. Task-branch publication does not authorize merge or deployment.
The same human source message, platform and task root can admit only one launch. A different ID, name or option returns a conflict with the original launch/Room reference and performs no recovery. Inspect that result before explicitly resuming its exact input. A new explicit human message may authorize another launch for the same root. Historical duplicates require launch-status --source-seq SEQ; never choose one automatically.
Read collaboration launch-status --id STABLE_ID (or --source-seq SEQ if the ID is lost) for saved stages and operation references. Querying never continues creation. Reuse the same ID and exact input for uncertainty or workspace_running. repository_preflight with outcome=not_applied means this launch created no Room or Workspace; resolve the blocker under the original human authorization and retain the same ID/input. A failure can occur after Room creation; never switch IDs to probe or infer that nothing was created. Repository baseline failures require checking the exact repository; initialization needs explicit authorization. dispatch_enabled confirms dispatch admission, not completion. After Workspace preparation, launch prepares the frozen lead's selected platform tool before dispatch. lead_preparation_blocked retains the original Room and exact member configuration target. Replays preserve revoked/disabled tools and dispatch_paused/ended human controls.
When room_link is present, copy it verbatim into a Markdown link, e.g. [打开 Room](ROOM_LINK). It identifies the exact saved Room within the user's current Space. Never invent a hostname, port, /rooms/ path or a URL from TEAMX_ENDPOINT. If no room_link is returned, report the saved state without inventing a Room link.
overview is lead-only in the target collaboration; status --assignment ID reads an Assignment, not a launch or Room ID. This command grants no unrelated Room control.
`, true
	case "delete":
		return `Usage: teamx collaboration delete --id DELETE_OPERATION_ID --revision CONTROL_REVISION --input FILE|-
Input: {"source_seq":NEW_EXPLICIT_DELETE_MESSAGE,"launch_id":"ORIGINAL_LAUNCH_ID","target":{"room_id":"...","room_instance":"..."}}.
Requires the original author, current source member and exact linked target. First settles the original end, then enters the existing closing/removing deletion owner. Retains minimal deletion evidence. No --assignment, unrelated --room, alternate action or supplied human caller. End alone never authorizes delete. Reuse original ID/body/revision; pending does not mean deleted. Unknown native writes retain the existing operator reconciliation gates.
Use launch-status with the ORIGINAL LAUNCH ID or startup message sequence before writing and after uncertainty. Resolve same-name targets from the saved launch references; do not plan or relaunch to inspect them. A capability question is read-only; ambiguity requires asking which target. Once admitted, deletion.expected_revision preserves the first revision and deletion.operation_id names the canonical delete. Retry only that original ID/body/revision with a current source credential. Query alone never resumes end/delete. Only deletion.deleted with deleted_at confirms removal; the removed Room has no navigation link. A deleting/deleted original launch cannot be resumed, even with changed options; another collaboration requires a new explicit startup request and ID. Keep unknown outcomes with the original operator.
`, true
	case "end":
		return `Usage: teamx collaboration end --id END_OPERATION_ID --revision CONTROL_REVISION --input FILE|-
Source conversation's current non-worker Agent only. First read launch-status --id ORIGINAL_LAUNCH_ID for the exact target and control.revision. The same original human author must explicitly request ending in a newer visible human message. A question about capability is not authorization; pause is not end; ending does not authorize deletion. Ambiguous or multiple targets require clarification, never automatic selection or batching.
Example (replace target, sequence and revision with actual saved references):
teamx collaboration end --id stable-end-id --revision 3 --input - <<'JSON'
{"source_seq":42,"launch_id":"original-launch-id","target":{"room_id":"linked-room-id","room_instance":"exact-instance"}}
JSON
--id names this END operation, not the launch. No --assignment, human caller, unrelated --room or alternate action is accepted. The original end owner freezes dispatch, settles execution/tools, releases responsibility and retires workers while keeping history. It does not complete unfinished native tasks. Creating, damaged or unsettled Workspace targets require the existing human management workflow.
On uncertainty read launch-status with the ORIGINAL LAUNCH ID (or --source-seq of the START message). end.operation_id is the actual saved control receipt; end.source_operation_id retains the original END CLI ID and end.expected_revision retains the first revision. Retry with that original END CLI ID, exact input and original revision, including across restart with a current source credential. A changed body/revision conflicts. Pending is not ended: only end.done plus end.responsibility_settled confirms completion. Unknown native outcomes stay with the existing operator reconcile owner; this command grants no source pause/continue/reconcile/delete, merge, deployment or additional tools.
`, true
	case "launch-status":
		return `Usage: teamx collaboration launch-status --id LAUNCH_ID
       teamx collaboration launch-status --source-seq SEQ
Source Room's current non-worker member only: read the saved result associated with the original human message. Identity and message visibility are checked; unrelated Room results remain private.
Examples:
teamx collaboration launch-status --id ORIGINAL_LAUNCH_ID
teamx collaboration launch-status --source-seq 1
When room_link is present, copy it verbatim into [打开 Room](ROOM_LINK) within the current Space. Never invent a hostname, /rooms/ path or a URL from TEAMX_ENDPOINT. An absent room_link means no Room link should be invented.
Provide exactly one selector; no --input, --assignment or --revision. This reads only original Room, Workspace, lead preparation and control records: no remote I/O, runtime start, initialization or recovery. Use plan for fresh repository facts. Missing Workspace records mean workspace_not_reserved, not a diagnosed repository failure. Multiple historical matches are listed with a warning; never select, merge or delete automatically.
A partial launch retains its original ID/input. Resolve the reported prerequisite before explicitly continuing that same launch; Workspace recovery and human pause/end remain with their existing owners. control.revision is the basis for a new authorized source operation; end exposes the original end receipt, expected revision, done/pending and confirmed responsibility settlement. Ended alone does not prove settlement; end_pending retains the original operation. Only end.done plus end.responsibility_settled means ended, with history retained. deletion exposes the original deletion operation, first revision, closing/removing phase and final deleted_at. An ended target with deletion_not_submitted retains history and needs an explicit original-operation retry. Deleting or partially removed targets are read from catalog evidence without requiring target files. Only deletion.deleted plus deleted_at proves removal; deleted results have no Room link. Queries never continue end/delete. A missing target without a valid receipt is unverifiable, never deleted. Searches merge existing and deleted targets, deduplicate full identities and retain multiple-match/truncation warnings; inspect each candidate without choosing automatically. Never replay a deleting/deleted original launch. Dispatch admission is not task completion. overview is for the target lead; status --assignment ID is for an Assignment.
`, true
	case "overview":
		return `Usage: teamx collaboration overview
Target collaboration lead only: reads this collaboration's frozen scope, tasks, exact Assignment IDs and saved deliveries. No --input or source_seq is required.
Example: teamx collaboration overview
Read progress.tasks for stage, runtime_state, reasons, next owner, exact TaskRef/Assignment, delivery and historical attempts. progress.counts classifies leaf tasks only; freshness and dispatch_freshness keep source and ready observations separate. Version availability never proves independent testing. Reading does not enable tools, resume execution or query the task provider.
For code-policy Assignments, progress.tasks[].code exposes public preparation/publication/Review/merge receipts with independent task/code/review bindings and local_settled. Stages awaiting_review, accepted, merge_pending and merged_awaiting_verification describe saved business facts, not model activity. accepted is an author-version conclusion; a merged receipt still requires exact-result verification, official task completion and local settlement. Follow next/reasons; never interpret a pending queue or native early completion as delivery success. Read status for original operation IDs and full acceptance history. Scion requires the admitted exact-target credential and continuously maintained original claim combination. Missing close success evidence remains unknown for operator inspection, without replay or dependency unlock.
Source-conversation Agents and workers cannot use overview to inspect launch results. Sources use launch-status --id LAUNCH_ID or --source-seq SEQ to inspect their linked result; uncertain launches retain the same ID and input. status --assignment ID reads an exact Assignment. Stale observations never prove completion; private peer bodies and claim handles are not returned.
`, true
	case "status":
		return `Usage: teamx collaboration status --assignment ID
Read the exact Assignment under the current member/operator permissions.
Example: teamx collaboration status --assignment RETURNED_ASSIGNMENT_ID
--assignment is required; launch IDs and Room IDs are not Assignment IDs. Target leads use collaboration overview for scope and Assignment references. Source Agents use launch-status --id LAUNCH_ID or --source-seq SEQ for their linked result and retain the same launch ID/input on uncertainty; do not use status to diagnose a launch or infer snapshot corruption.
`, true
	case "acceptance":
		return `Usage: teamx collaboration acceptance --assignment ID --id STABLE_ID --revision EXECUTION_REVISION --input FILE|-
Lead/operator: record a technical conclusion for status delivery_id/delivery_digest. --revision is status revision, never control_revision. The host supplies reviewer/time; checks describe real evidence at the exact commit. Sources are author_report, independent_execution or manual. External references remain reviewer supplied, not managed tool receipts.
Example:
teamx collaboration acceptance --assignment ID --id REVIEW_ID --revision 7 --input - <<'JSON'
{"acceptance":{"delivery_id":"DELIVERY_ID","delivery_digest":"STATUS_DIGEST","decision":"accepted","checks":[{"commit":"EXACT_COMMIT","description":"Actual check","result":"passed","source":"manual","executor":"ACTUAL_VERIFIER","evidence":["ACTUAL_RECORD"],"required":true}],"resolutions":[],"summary":"Technical conclusion"}}
JSON
Decisions: accepted, ready_for_review, needs_verification, changes_requested. Results: passed, failed, pending. accepted/ready_for_review require a passed check, no failed checks, all required checks passed and every original unverified item resolved once. A resolution uses zero-based index, original (exact text), outcome (verified, out_of_scope, review_pending), reason and evidence array. review_pending is only for ready_for_review. A mandatory failure cannot be relabeled out_of_scope to bypass task requirements. Actual review sufficiency remains the reviewer's responsibility.
Saving does not complete a task. finish must cite delivery_id and this acceptance_id. Native independent review is still enforced. New technical requests and delivery revisions invalidate old conclusions immediately. Same ID/body/revision retries return the original receipt before current revision checks. Bounds: 64 conclusions, 64 checks/resolutions each, and the original snapshot size budget.
`, true
	case "request_changes":
		return `Usage: teamx collaboration request_changes --assignment ID --id STABLE_ID --revision EXECUTION_REVISION --input FILE|-
Lead/operator: explicitly admit supplemental verification (kind=verification) or code rework (kind=rework) for the exact current delivery. Reference a saved acceptance_id or an exact published original Assignment question_ref.
Example:
teamx collaboration request_changes --assignment ID --id REQUEST_ID --revision 8 --input - <<'JSON'
{"request_changes":{"delivery_id":"DELIVERY_ID","acceptance_id":"CONCLUSION_ID","kind":"verification","summary":"Specific supplemental checks and evidence required"}}
JSON
This immediately invalidates old acceptance and saves one directed request for the same Assignment, Membership, claim and Session. A normal message cannot reopen a delivery_ready worker. It cannot lift pause/stop, rebind revoked tools, retry unknown actions or acquire another claim. Requires valid ownership, current scope/dependencies and original action/input recovery checks. Paused or uncertain executions require the operator's existing control path.
The worker submits delivery with supersedes_delivery_id and current execution revision; verification can retain the commit, rework requires a new exact commit. Status retains the original request, publication seq and prior records. Retry the same ID/body/revision on uncertainty. A known pre-native-write finish failure can be superseded only after confirmed physical settlement; its old finish ID then returns collaboration_finish_superseded. An unknown native write can only be inspected through reconciliation.
`, true
	case "publish":
		return `Usage: teamx collaboration publish --assignment ID --id STABLE_ID --revision EXECUTION_REVISION --input FILE|-
Original worker, code policy only. Input {"publish":{"expected_head":{"repository":{"provider":"scion","instance":"https://scion.example","repository_id":"owner/repository"},"id":"EXACT_COMMIT"}}}. The host fixes the original prepared directory, repository and unique task branch. Commit and test before requesting publish; read status publications for the actual remote head. A changed head does not inherit old test conclusions.
Reuse the exact ID/body/revision after response loss; replay never publishes twice. An unknown write requires operator reconcile of the original intent; status is read-only. A definite code_publication_precondition with outcome=not_applied allows correcting prerequisites and saving a new intent at the current revision. This action creates no Review and does not finish the task. Full code-policy launch remains closed until all required steps and native gates pass. Ordinary collaboration retains its existing task-branch tools.
`, true
	case "merge":
		return collaborationCodeMergeHelp, true
	case "review":
		return collaborationCodeReviewHelp, true
	case "delivery":
		return `Usage: teamx collaboration delivery --assignment ID --id STABLE_ID [--revision EXECUTION_REVISION] --input FILE|-
Worker/operator: save the exact authored delivery. Lead cannot rewrite it. Initial input:
{"delivery":{"base":"EXACT_BASE","branch":"task/name","commit":"EXACT_COMMIT","changes":["path"],"verification_refs":["ACTUAL_RECORD"],"dependencies":[],"unverified":[],"notes":[]}}
After an admitted technical request, revision input adds supersedes_delivery_id and requires --revision from status revision:
{"supersedes_delivery_id":"CURRENT_DELIVERY_ID","delivery":{"base":"EXACT_BASE","branch":"task/name","commit":"EXACT_COMMIT","changes":["path"],"verification_refs":["ACTUAL_RECORD"],"dependencies":[],"unverified":[],"notes":[]}}
Keep original baseline, branch/operation scope and exact dependency versions. Use actual unresolved requirements in unverified; notes preserves historical or out-of-scope reminders. Old items are never automatically reclassified. Verification can retain a commit; code rework must publish a new exact commit. All old versions and receipts remain intact, and replaying an old ID cannot roll back the current delivery. Revisions invalidate prior acceptance. Paused, stopped, archived or uncertain execution cannot be revised. Reuse the exact ID/body/revision on retry; status exposes original records and current digest. A saved delivery does not complete the task.
`, true
	case "finish":
		return `Usage: teamx collaboration finish --assignment ID --id STABLE_ID --input FILE|-
Lead/operator: request native completion using the latest valid technical conclusion for the exact current delivery:
{"action":"close_completed","delivery_id":"SAVED_DELIVERY_ID","acceptance_id":"ACCEPTED_ID"}
For native review handoff, use action=submit with a ready_for_review acceptance and an exact saved ReviewID/revision/head. Submission leaves review unfinished; it is never final acceptance or task completion.
The original Runner rechecks scope/dependencies, remote versions, ownership/fencing and physical settlement. Status distinguishes conclusion saved, finalizing, unknown native result and completed. Never infer completion from AcceptedBy or a saved finish ID. Same ID/body retries restore the original receipt. A known pre-write failure may retry that intent, or be explicitly superseded by request_changes after settlement; the old ID remains invalid. Unknown native writes are only inspected by the operator's original reconciliation path, never replayed with another ID. This grants no merge, deployment or wider-scope permission.
`, true
	case "prepare-lead", "constraints", "message", "question", "question_read", "publish_question", "reply", "checkpoint", "start", "stop", "pause", "continue", "reconcile", "control":
		return collaborationCLIHelp, true
	}
	return "", false
}

func missingCollaborationAssignment() error {
	return &requestDiagnostic{cause: ErrRequest, Field: "assignment", Reason: "missing_assignment", Message: "collaboration status requires --assignment ID for an exact Assignment", Hint: "A launch ID or Room ID is not an Assignment ID. Read collaboration status --help; overview is only for the target collaboration lead."}
}
