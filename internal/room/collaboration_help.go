package room

// Fixed operation help is shared by the CLI and its local help projection.
// Guides refer here for syntax; provider TaskSource still owns path validation.
const collaborationLaunchExample = `{
  "source_seq": 1,
  "task_url": "https://code.example/owner/repository/issues/2",
  "integration_id": "3",
  "max_parallel_workers": 3,
  "message": "请确认下方协作设置，然后开始协作。"
}`

const collaborationOverviewFields = `Use top-level status and revision for the collaboration. scope.tasks[] holds refs only. tasks[] has ref.native_id, kind, body, acceptance and state. progress.tasks[] has task_ref.native_id, stage, runtime_state, reasons and next. assignment_id, code and basis.execution_revision are optional.`

const collaborationApprovalReminder = `For platform PR approval or final merge authorization, never use question or publish_question. Only for a still-pending collaboration_attention_required group, the Lead mentions the original human once via "$TEAMX_CLI" send --reply-to SOURCE_SEQ --text TEXT using event.source_seq. The Room attaches the action. Omit URLs. After acceptance, do not send a separate summary or authorization request. Without the attention event in your input, leave the reminder to that event. For final authorization use one short sentence with the verdict and decision only. End the turn without polling.`

const integrationDecisionRule = "A missing user decision required by the frozen plan blocks both ready_for_review and accepted, even if nobody has asked. For a missing choice, use question and publish_question now. Do not defer it to merge authorization."

// Existing sessions obtain this current guidance through offline CLI help; their
// frozen role text is never silently rewritten.
const collaborationAcceptanceWorkflow = `
Technical acceptance workflow (lead/operator): verify the exact delivery and actual code, save a real acceptance, then follow the returned owner. Only caller-owned finish requires you to submit its returned ID. Reuse an already valid conclusion. Use resolutions=[] only when delivery.unverified is absent/empty; otherwise resolve every original index/text with real evidence. verification_refs and notes are not requirements.

The Lead owns public coordination. Routine progress/waits stay in saved views. Check current facts before mentioning the original human once. ` + collaborationApprovalReminder + ` Use the same reply path for operator repair. Do not ask for a separate continue. Only authorization has inline human buttons; other handling uses the task link. Original-merge observation is service-owned, without Agent operator controls or native replay.
Use status.revision (Execution.Revision), never control_revision. Successful timestamp/lease refreshes preserve it; business, control or authority changes can advance it. Check delivery_id/digest against the version actually verified. A definite execution_revision_conflict/not_applied permits reading current status and reassessing the same evidence; do not repeat an unchanged rejection. Timestamp refresh alone needs no extra status read.
Lost response: retain the original ID/body/revision. outcome=attempt_saved means an intent already exists; inspect its finish_receipts and preserve its recovery owner. outcome=unknown requires the operator's original read-only reconcile, never another write or replacement ID. acceptance_missing/acceptance_not_found with not_applied needs a real saved conclusion, not human reconciliation. Paused/stopped/control-pending or unavailable tools retain their operator path. Technical acceptance grants no merge, deployment, controls or new tools.
`

const collaborationTaskSources = `For an existing platform task preserve its original task_url or root. Never create a built-in draft for that link, derive a repository_url from it or switch sources on failure.
For built-in plans see collaboration tasks --help.
For an existing built-in plan in the original private conversation use the startup request's source_seq and confirmed repository_url. Example:
{"source_seq":8,"repository_url":"https://code.example/team/project","target_branch":"main"}
` + builtinTaskLaunchRules

const taskLaunchHelp = `Usage: teamx collaboration launch --input FILE|- [--id STABLE_ID]
Existing built-in plan in the original private conversation, local DSH, one startup request this turn: TeamX binds the request and supplies the launch ID. If the repository or target branch is unknown, ask the user with send before launch. Use only confirmed settings.
echo '{"repository_url":"https://code.example/team/project","target_branch":"main"}' | teamx collaboration launch --input -
For multiple requests include the startup message's source_seq. Outside local private DSH supply source_seq and --id STABLE_ID. For platform tasks preserve the original task_url or root and use the platform example below. Never switch sources on failure.
` + builtinTaskLaunchRules

const builtinTaskLaunchRules = `TeamX binds an existing private plan and published version at send time. Omit task_set. Include task_version only to check an explicit version.
For creation and launch together or in a shared Room, supply task_set and task_version from the confirmed draft receipt. Never reuse a cancelled request or guess a newer version.
TeamX uses the sole final task or adds a final integration and verification step when several tasks end the plan. Omit integration_id unless the human specifies a final task.
Keep the draft if the repository is missing or unsupported. Never guess a repository. Built-in launches always require the original human's card. Omit start_immediately, task_url, root and task account fields.
`

const collaborationLaunchRules = `Source Agent: the single normal startup entry under an explicit human request. No preliminary plan is required. --input accepts a file path or '-' for stdin, never inline JSON. Source identity and the real human author are bound by the host.
New launches show the original human a startup card by default, even when all fields are complete. Only the original human can select a local Codex worker on an eligible startup card. For that request keep the card, omit backend settings and never use start_immediately. Immediate starts use DSH. For platform tasks the human may adjust delivery, subtask merge mode, target branch, integration task and parallelism, then click Start or Cancel. Waiting/cancellation creates no execution resources. Put short actionable Markdown guidance (normally one sentence; do not repeat settings, policy summaries or internal IDs already shown by the card) in the optional input JSON message field: guidance and the startup card form one Agent reply, using the same timeline mechanism as platform cards. Once awaiting_confirmation is returned, end this source turn without send, another reply, polling or waiting for clicks. The card owns confirmation and subsequent startup results. Only for platform tasks, when the original human explicitly requests immediate startup (for example, "按默认设置直接开始") may you pass start_immediately=true (BOOLEAN). A generic "发起新的协作", complete parameters or an account choice is not that request. Omitted/false start_immediately requires the card; confirm_start=true still forces confirmation. A pending/cancelled card cannot be bypassed with this flag or a replacement ID. Existing accepted launches keep their original recovery and controls without another confirmation.
Platform tasks require --id STABLE_ID. For source_seq 42 you can use --id "launch-${TEAMX_ROOM_INSTANCE}-42" directly. Reuse the original ID and input on retries.
For an explicitly requested immediate platform start with DSH, include "start_immediately":true. For task-branch-only delivery include "delivery_mode":"task_branch". The message field only displays guidance. Neither choice implies the other.
Example for a platform task with a confirmation card (stdin, use the original human sequence and original task link):
teamx collaboration launch --id STABLE_ID --input - <<'JSON'
` + collaborationLaunchExample + `
JSON
Go resolves task_url through the selected provider, reuses an unambiguous existing account and checks scope/repository/capabilities before execution. For platform tasks, if the human specifies the final task, pass integration_id as its exact native number STRING, e.g. "3" for #3, never a URL or object. Go resolves it within the original Epic and checks membership. Omit integration_id to derive a unique final task or collect an ambiguous choice through the startup card. An exact root TaskRef may replace task_url. Advanced integration is a full TaskRef {"provider":"PROVIDER","instance":"https://code.example","scope":"owner/repository","native_id":"3"}; normal startup needs no such object. Optional platform_id/platform_version select an already observed connection; never invent IDs or ask the human for internal versions. Optional message supplies guidance above the startup card (Room text limit; no credentials); preserve it exactly on same-ID retries. It is not a frozen code policy field or a second Room message, and human confirm/cancel cannot replace it. Optional name, max_parallel_workers, delivery_mode, target_branch and subtask_merge_mode refine the request. Built-in lead/workers require no team or role selection. For supported code repositories, delivery defaults to code development with a PR into the Epic branch; the human can authorize final merge on the startup card or confirm later (default), and deployment is excluded. Explicit task_branch or non_code retains its own scope; never use it to bypass a code blocker.
Subtask merge mode: For a new launch, omit subtask_merge_mode unless the human explicitly chooses a mode. Never infer lead_review from earlier launches or the mandatory final Lead verification. auto (default for new code collaboration) uses the existing author checks and backend subtask integration; lead_review requires Lead independent checks. Both use PRs for integration, final Lead integration checks and separate final-target authorization. Honor an explicit human choice of auto or lead_review with the original source_seq. New input without a choice defaults to auto; saved cards/policies keep their original mode. This grants no final-target or deployment authority. Full code_policy and the short field must agree; a saved v2 policy must explicitly contain a valid mode. task_branch/non_code cannot carry a merge mode. Automatic advancement is connected to the retained Room dispatcher for auto subtasks. Public launch supports both modes after the same complete-workflow capability and authorization checks; report any actual blockers without downgrading or retrying unchanged input. New startup schema is 2; schema 1 cards retain lead_review and cannot select auto. An existing card remains the original confirmation owner and ID.
Results: needs_input lists missing_fields and may reference an existing account selection card. Ask only for the missing user facts; card completion selects an account and does not start execution. After its result, continue launch with the original ID and original input. awaiting_confirmation references the original startup card by default, or for ambiguous integration or confirm_start=true even with immediate startup; the guidance and card already form the user-visible reply, so finish this source turn without send or another reply. The human confirms there, without a replacement launch. A blocker is distinct from missing user input. Repository/capability failures report the exact cause; never initialize an empty repository without authorization.
For code delivery, the startup card displays the selected subtask merge mode: lead_review is 评审后合入; auto is 自动合入. Final Lead verification is mandatory. 最终合入方式 is a separate human choice: 手动确认 (default) or 自动合入 (authorize this target at startup). Never infer final authorization from subtask mode. The original startup card shows this selection directly; do not add a second confirmation of the same choice.
On dispatch_enabled, immediately send a short startup confirmation and the returned room_link verbatim in Markdown, then finish the source turn. Worker startup and task progress belong to the linked Room and its lead. Do not sleep, poll launch-status or query native issue/workbench to wait for workers. Only an explicit later human progress request warrants another query under existing permissions. Never invent a hostname, /rooms/ path or a URL from TEAMX_ENDPOINT. If room_link is absent, report the saved state without inventing a link.
For outcome=not_applied with all effects not_started, report the blocker and finish; do not query launch-status for a nonexistent execution or retry unchanged prerequisites. Pending or failed results may follow Room creation. Preserve the original ID and exact input; use launch-status --id ORIGINAL_ID (or --source-seq SEQ if lost) to inspect saved evidence before recovery. It performs no remote checks or execution. Retrying an unchanged launch preserves its account, Room, Workspace, pause/end and unknown-action gates. The same human message, platform and root admit one launch; a new ID cannot bypass the original result. Cancellation requires a new explicit human request for another start. overview is only for the target lead; status requires an exact Assignment ID.
`

func collaborationHelpText(action string) (string, bool) {
	text, ok := collaborationOperationHelpText(action)
	if ok && action == "plan" {
		text += "\nCode policy preview: plan returns resolved sources, summary, missing capabilities and steps. Task/code/PR bindings remain independent. For a new launch, omit subtask_merge_mode unless the human explicitly chooses a mode. Never infer lead_review from earlier launches or the mandatory final Lead verification. New code development defaults to subtask_merge_mode=auto; auto keeps versioned PR and final independent verification; both modes use the same complete-workflow capability and authorization gates; do not invent access IDs or downgrade delivery_mode to bypass a blocker. Preview grants no startup or write authority. Use launch --help for normal startup.\n"
	}
	if ok && action == "acceptance" {
		text += collaborationAcceptanceWorkflow + collaborationCodeAcceptanceHelp
	}
	if ok && action == "finish" {
		text += collaborationAcceptanceWorkflow + collaborationCodeFinishHelp
	}
	return text, ok
}

func collaborationOperationHelpText(action string) (string, bool) {
	switch action {
	case "":
		return collaborationCLIHelp, true
	case "tasks":
		return taskSetHelp, true
	case "link":
		return `Usage: teamx collaboration link --source-seq SEQ
Example: teamx collaboration link --source-seq 42
Only for an explicit human request to save one existing task in this conversation. Use the original visible human message containing the link. The host binds its author, resolves the unique account and derives a stable operation ID. Retry an uncertain result with the same sequence. For ambiguous links or accounts use 任务 → ＋ → 关联已有任务.
Use send with the returned message verbatim. Saving never opens the panel. The author uses 刷新来源 to reread or 解除关联 to remove the private reference. Neither changes the platform or execution history. Analysis alone uses authorized read-only tools. Only an explicit start uses collaboration launch.
`, true
	case "plan":
		return `Usage: teamx collaboration plan --input FILE|-
For read-only task analysis: teamx collaboration plan --source-seq SEQ
Use the original visible human message containing one task link. This reads only the current scope with a unique account, without saving, repository checks or launch. Keep private previews out of shared replies. For an explicit request to save a reference use link --help.
For a broader collaboration preview use --input.
` + collaborationTaskSources + `Source Agent: read task connections/current Workspace with {"source_seq":1}.
For an authoritative platform task scope add platform_id, platform_version and either task_url (the original task link) or root (the complete TaskRef below). Planning creates no Room or workers. Read task_readiness and repository_readiness separately: verified task facts remain available when the repository is blocked. Repository readiness reports the verified branch/changeset or a blocker; it is an observation, not startup authorization or a frozen snapshot. Launch rechecks the baseline before creating a Room and during Workspace preparation.
--input accepts a file path or '-' for stdin, never inline JSON.
Example (stdin; replace values with the original human message and observed connection):
teamx collaboration plan --input - <<'JSON'
{"source_seq":1,"platform_id":"PLATFORM_ID","platform_version":1,"task_url":"https://code.example/owner/repository/issues/2"}
JSON
TaskRef: {"provider":"PROVIDER","instance":"https://code.example","scope":"owner/repository","native_id":"2"}
Use all four fields returned by the selected task source; provider-specific path rules come from that source. Do not guess TaskRef fields.
Use collaboration launch --help for an explicitly authorized start. overview is only for the target collaboration lead; status requires an exact Assignment ID.
`, true
	case "launch":
		return taskLaunchHelp + collaborationLaunchRules, true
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
Target collaboration lead only. Run without --input or --assignment for frozen scope, exact Assignment IDs, deliveries and historical attempts. Source Agents use launch-status --id LAUNCH_ID or --source-seq SEQ. Workers use status --assignment ID.
` + collaborationOverviewFields + `
Match full task references across lists. For execution writes use next.owner/action, exact references and basis.execution_revision, never the top-level revision. Use status --assignment ID only for missing or changed facts. --detail belongs to status only.
Check stage separately from runtime_state. progress.counts covers leaf tasks only. Check freshness and dispatch_freshness before relying on observations. This read never queries the provider, enables tools or resumes work.
For code tasks, pr_handed_off means editing has ended. Follow next.owner and next.action. An open PR alone does not require Lead approval. Use code.observation.gates and code.final_authorization. ready=false alone cannot identify an approval deficit. An accepted author version still needs managed merge when authorized. A merged result needs independent verification. For unresolved operations keep the original ID and follow the saved owner.
Before a final traceable summary, recheck frozen scope and delivery evidence: all selected native tasks completed, integration contains exact dependency versions and actual verification, local executions settled and no review/unknown result pending. State actual merge/deployment and remaining unverified items; acceptance grants no deployment authority.
`, true
	case "status":
		return `Usage: teamx collaboration status --assignment ID [--detail]
Example: teamx collaboration status --assignment RETURNED_ASSIGNMENT_ID
Managed workers can omit --assignment. workspace_changes lists A added, M modified and D deleted relative to parent. Run a local test from the workspace root with "$TEAMX_CLI" collaboration status --check -- go test ./... . The CLI checks content before and after the command. Use its checked_digest and revision only for checks on that content under unchanged test conditions. Record the actual command, result and evidence. Only delivery and publication receipts confirm delivered versions.
Read one Assignment under current permissions. Missing --assignment? Target leads find IDs in collaboration overview. Source Agents use launch-status --id LAUNCH_ID or --source-seq SEQ. Launch IDs and Room IDs are not Assignment IDs.
Reuse a current write response. receipt describes the matching write when available, even on replay. saved records a request or decision. Check code_merges[].receipt.result for actual merge evidence and local_settled separately. Use revision for execution writes, never control_revision.
Follow current guidance.owner/action/reasons and hint. pr_handed_off means editing has ended. TeamX manages auto subtask merges. Use delivery_id, acceptance_id, pr_request_id or merge_request_id for the indicated step. Keep operation_id for original recovery. For service-owned steps, end the turn without polling or calling finish. Guidance grants no admission or completion proof.
Read the full current report in delivery. Matching delivery_versions and delivery_submissions retain metadata and links but may abbreviate duplicate evidence. Use --detail for exact inputs and history. HTTP and operator output remain complete.
`, true
	case "acceptance":
		return `Usage: teamx collaboration acceptance --assignment ID --id STABLE_ID --revision EXECUTION_REVISION --input FILE|-
Lead/operator: use status delivery_id/delivery_digest and revision. Host sets reviewer/time. Auto subtasks with incomplete author reports require request_changes even for out_of_scope items. Lead resolutions cannot unblock handoff.
Built-in final integration requires verifying the frozen plan. ` + integrationDecisionRule + `
Report exact-commit evidence (author_report, independent_execution or manual). External references are reviewer claims, not tool receipts.
Use FILE or the JSON heredoc. Keep stderr separate and check exit status before parsing stdout. If uncertain, check the original ID in status --assignment ID --detail before retrying.
` + collaborationCodeAcceptanceExample + `Non-code example (--input FILE):
{"acceptance":{"delivery_id":"DELIVERY_ID","delivery_digest":"STATUS_DIGEST","decision":"accepted","checks":[{"commit":"EXACT_COMMIT","description":"Actual check","result":"passed","source":"manual","executor":"ACTUAL_VERIFIER","evidence":["ACTUAL_RECORD"],"required":true}],"resolutions":[],"summary":"Technical conclusion"}}
Decisions: accepted, ready_for_review, needs_verification, changes_requested. Results: passed, failed, pending. accepted/ready_for_review require a passed check, no failed checks, all required checks passed and every original unverified item resolved once. A resolution uses zero-based index, original (exact text), outcome (verified, out_of_scope, review_pending), reason and evidence array. review_pending is only for ready_for_review. A mandatory failure cannot be relabeled out_of_scope to bypass task requirements. Actual review sufficiency remains the reviewer's responsibility.
For acceptance_checks_incomplete fix the indicated field. missing_indices lists uncovered zero-based delivery.unverified positions for this delivery_id/digest. Check the full delivery and supply evidence for every gap. not_applied saved no intent. For saved or unknown operations keep the original ID/body/revision and recovery owner.
Saving does not complete a task. Caller-owned finish needs delivery_id and acceptance_id. Native independent review is still enforced. New technical requests and delivery revisions invalidate old conclusions immediately. Same ID/body/revision retries return the original receipt before current revision checks. Bounds: 64 conclusions, 64 checks/resolutions each, and the original snapshot size budget.
`, true
	case "request_changes":
		return `Usage: teamx collaboration request_changes --assignment ID --id STABLE_ID --revision EXECUTION_REVISION --input FILE|-
Lead/operator: explicitly admit supplemental verification (kind=verification) or code rework (kind=rework) for the exact current delivery. Reference a saved acceptance_id or an exact published original Assignment question_ref. For an automatic subtask you can use automatic_delivery_id equal to delivery_id instead; it is mutually exclusive with acceptance_id/question_ref and grants no authority to the worker.
Example:
teamx collaboration request_changes --assignment ID --id REQUEST_ID --revision 8 --input - <<'JSON'
{"request_changes":{"delivery_id":"DELIVERY_ID","acceptance_id":"CONCLUSION_ID","kind":"verification","summary":"Specific supplemental checks and evidence required"}}
JSON
For code_policy, after PR handoff the original owner first confirms resume_editing on the same responsibility and PR; a current editing grant alone is not original-operation evidence. Before handoff it uses the original TechnicalReady input. Read status.code_transitions and code_pr_observation; an unknown transition permits only original-intent operator reconcile.
This immediately invalidates old acceptance and saves one directed request for the same Assignment, Membership, claim and Session. A normal message cannot reopen a delivery_ready worker. It cannot lift pause/stop, rebind revoked tools, retry unknown actions or acquire another claim. Requires valid ownership, current scope/dependencies and original action/input recovery checks. Paused or uncertain executions require the operator's existing control path.
The worker submits delivery with supersedes_delivery_id and current execution revision; verification can retain the commit, rework requires a new exact commit. Status retains the original request, publication seq and prior records. Retry the same ID/body/revision on uncertainty. A known pre-native-write finish failure can be superseded only after confirmed physical settlement; its old finish ID then returns collaboration_finish_superseded. An unknown native write can only be inspected through reconciliation.
`, true
	case "submit_delivery":
		return deliveryUsage + managedDeliveryExample + legacyDeliveryExample + deliveryRules, true
	case "publish":
		return `Usage: teamx collaboration publish --assignment ID --id STABLE_ID --revision EXECUTION_REVISION --input FILE|-
Original worker, code policy only. Input {"publish":{"expected_head":"FULL_AUTHORED_COMMIT"}}. Supply the complete immutable commit ID in the native format of the selected platform, never HEAD, a short ID, branch or tag. The historical complete expected_head VersionRef remains accepted and fully checked. The host fixes the original prepared directory, repository and unique task branch. Commit before requesting publish and reuse still-valid development checks; unchanged tested content does not need a second test run. Only missing or invalidated task-relevant checks need execution; read status publications for the actual remote head. Reassess affected checks when published content, dependencies or test conditions change. --revision is Execution.Revision from status, never control_revision; success returns the actual published head and an advanced revision for the next new operation.
Reuse the exact ID/body/revision after response loss; replay never publishes twice. An unknown write requires operator reconcile of the original intent; status is read-only. A definite code_publication_precondition with outcome=not_applied allows correcting prerequisites and saving a new intent at the current revision. This action creates no PR and does not finish the task. Full code-policy launch remains closed until all required steps and native gates pass. Ordinary collaboration retains its existing task-branch tools.
`, true
	case "merge":
		return collaborationCodeMergeHelp, true
	case "review":
		return collaborationCodeReviewHelp, true
	case "delivery":
		return `Usage: teamx collaboration delivery --assignment ID --id STABLE_ID [--revision EXECUTION_REVISION] --input FILE|-
Worker/operator: save the exact authored delivery. Lead cannot rewrite it. For an explicit code_policy Assignment, use saved operation references:
{"delivery":{"publication_id":"SAVED_PUBLICATION_ID","review_request_id":"SAVED_REVIEW_OPERATION_ID","commit":"FULL_ACTUALLY_CHECKED_COMMIT","changes":["path"],"verification_refs":["ACTUAL_RECORD"],"unverified":[],"notes":[]}}
review_request_id is status.code_reviews[].request_id, not the native Review ID. The host restores the original base, prepared branch, exact saved Review snapshot/native ID and execution dependency versions. Commit must match both selected records. No latest-Review selection; pending/unknown, stale or foreign references cannot authorize delivery. Remote branch and Review are re-read by the original owner.
For ordinary task-branch/non-code delivery, retain the complete contract:
{"delivery":{"base":"EXACT_BASE","branch":"task/name","commit":"EXACT_COMMIT","changes":["path"],"verification_refs":["ACTUAL_RECORD"],"dependencies":[],"unverified":[],"notes":[]}}
Historical complete code-policy delivery remains accepted with publication_id, review_snapshot and matching review_id. Never mix review_request_id with base, branch, dependencies, review_id or review_snapshot, even empty/null fields.
Use review --help for the preceding managed Review step; reuse known publication/Review receipts without an extra status read.
After an admitted technical request, either shape adds top-level "supersedes_delivery_id":"CURRENT_DELIVERY_ID" and requires --revision from status revision (Execution.Revision, never control_revision). Initial delivery retains the original contract without a revision precondition.
Keep original baseline, branch/operation scope and exact dependency versions. Use actual unresolved requirements in unverified; notes preserves historical or out-of-scope reminders. Old items are never automatically reclassified. Verification can retain a commit; code rework must publish a new exact commit. All old versions and receipts remain intact, and replaying an old ID cannot roll back the current delivery. Revisions invalidate prior acceptance. Paused, stopped, archived or uncertain execution cannot be revised. Reuse the exact ID/body/revision on retry; status exposes original records and current digest. For new-format code-policy deliveries, add author_checks:[{"commit":"EXACT_COMMIT","description":"Actual check","result":"passed","required":true,"evidence":["ACTUAL_RECORD"]}] to either delivery shape. The author is the current worker; do not supply source/executor or claim independent execution. Reuse still-valid development check results; committing unchanged tested content does not require another run. Execute only missing or invalidated task-relevant checks. These are author reports, not managed test receipts. Automatic subtasks need at least one required passed check, all required checks passed, no failed checks and no unverified items; verification_refs alone is insufficient. Report actual failures or gaps and use formal request_changes to supplement the same Assignment. Do not add a fixed "waiting for Lead" unverified item in automatic mode. Legacy stored executions retain their original delivery format.
A saved delivery does not complete the task. The backend owns automatic subtask handoff/merge/result fact checks/finish; do not send routine delivery acceptance requests to the Lead for auto subtasks; CLI finish/merge cannot request automatic basis. lead_review and final integration still require independent technical checks.
`, true
	case "finish":
		return `Usage: teamx collaboration finish --assignment ID --id STABLE_ID --input FILE|-
Lead/operator: skip service-owned handoff and completion. If the original finish receipt is already done, use that saved result and stop; do not submit another finish. Otherwise request native completion using the latest valid technical conclusion for the exact current delivery:
{"action":"close_completed","delivery_id":"SAVED_DELIVERY_ID","acceptance_id":"ACCEPTED_ID"}
For native review handoff, use action=submit with a ready_for_review acceptance and an exact saved ReviewID/revision/head. Submission leaves review unfinished; it is never final acceptance or task completion.
The original Runner rechecks scope/dependencies, remote versions, ownership/fencing and physical settlement. Status distinguishes conclusion saved, finalizing, unknown native result and completed. Never infer completion from AcceptedBy or a saved finish ID. Same ID/body retries restore the original receipt. A known pre-write failure may retry that intent, or be explicitly superseded by request_changes after settlement; the old ID remains invalid. Unknown native writes are only inspected by the operator's original reconciliation path, never replayed with another ID. This grants no merge, deployment or wider-scope permission.
`, true
	case "prepare-lead", "constraints", "message", "question", "question_read", "publish_question", "reply", "checkpoint", "start", "stop", "pause", "continue", "reconcile", "control":
		return collaborationExecutionHelpText(action)
	}
	return "", false
}

func missingCollaborationAssignment() error {
	return &requestDiagnostic{cause: ErrRequest, Field: "assignment", Reason: "missing_assignment", Outcome: "not_applied", Message: "collaboration status requires --assignment ID for an exact Assignment", Hint: "A launch ID or Room ID is not an Assignment ID. Read collaboration status --help; overview is only for the target collaboration lead."}
}

const deliveryUsage = `Usage: teamx collaboration submit_delivery [--assignment ID] --id STABLE_DELIVERY_ID --revision EXECUTION_REVISION --input FILE|-
Report failed or pending checks and all unresolved requirements of your task in unverified. Use notes for reminders outside your scope, such as checks assigned only to integration.
`
const managedDeliveryExample = `Managed worker (managed_commit=true): the bound assignment is automatic. Run "$TEAMX_CLI" collaboration status --check -- go test ./src (substitute your actual test) at the workspace root. Keep the returned checked_digest and revision. Include every changed relative path and a commit message. Never supply commit IDs.
"$TEAMX_CLI" collaboration submit_delivery --id STABLE_DELIVERY_ID --revision EXECUTION_REVISION --input - <<'JSON'
{"paths":["src/example.go"],"message":"Fix duplicate imports","changes":["Deduplicate imports"],"checked_digest":"RETURNED_CHECKED_DIGEST","author_checks":[{"description":"go test ./src","result":"passed","required":true,"evidence":["ACTUAL_OUTPUT"]}],"verification_refs":["ACTUAL_OUTPUT"],"unverified":[],"notes":[],"pr":{"title":"Deduplicate imports","body":"Change and actual checks"}}
JSON
Rerun affected checks after content, dependency or environment changes. If evidence cannot be linked, omit author_checks and checked_digest and record gaps in unverified. Without edits use paths:[] and omit message. For automatic final integration, use question for missing user decisions and wait. Read directed replies and verify the chosen result before submitting. For an unchanged automatic final integration include required passed author checks and checked_digest. Resolve all unverified items first. Otherwise an empty changes list means supplemental verification. Rework requires changed files. TeamX commits after your turn exits.
If the latest managed commit succeeded but publication was definitively not_applied, correct the prerequisite and rerun status --check. For the unchanged commit use a new delivery ID, paths:[], no message, nonempty changes describing the original work and fresh evidence.
`
const legacyDeliveryExample = `Legacy worker (managed_commit absent): submit the exact tested commit, author evidence and PR description via stdin. If using a file, keep it outside the working copy. Publication requires a clean working copy.
"$TEAMX_CLI" collaboration submit_delivery --assignment ID --id STABLE_DELIVERY_ID --revision EXECUTION_REVISION --input - <<'JSON'
{"commit":"FULL_ACTUALLY_CHECKED_COMMIT","changes":["path"],"author_checks":[{"commit":"FULL_ACTUALLY_CHECKED_COMMIT","description":"Actual check","result":"passed","required":true,"evidence":["ACTUAL_RECORD"]}],"verification_refs":["ACTUAL_RECORD"],"unverified":[],"notes":[],"pr":{"title":"Actual change","body":"Actual author evidence"}}
JSON
`
const deliveryIDRule = "After request_changes use a new submission ID distinct from the request and earlier delivery IDs. After response loss retry with the original ID, input and revision."

const deliveryRules = deliveryIDRule + `
Keep verification_refs (1 to 64 entries) and evidence for each author check (1 to 16 entries). Skip blank output lines. Each entry must be nonblank and at most 4096 bytes.
Use revision from the execution, never control_revision. TeamX supplies the repository, branch, baseline, dependencies and PR identity. Reuse valid tests. Author reports are not independent acceptance.
state=processing confirms a saved submission. End the worker turn. TeamX publishes, updates the PR and records delivery. Do not poll or notify the Lead. Ordinary auto subtasks need no Lead approval.
After admitted request_changes TeamX binds the earlier delivery for managed workers. Legacy workers include supersedes_delivery_id. Supplemental verification may retain the commit. Rework needs a new commit on the same PR.
Only a definite not_applied rejection permits corrected input with a new ID. For unknown writes, follow the recovery owner in status --detail. Leave service-owned checks to TeamX. Operator recovery only inspects the original receipt.
`
