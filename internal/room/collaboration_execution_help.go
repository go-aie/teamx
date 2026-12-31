package room

// Each operation is independently readable without authentication or network I/O.
func collaborationExecutionHelpText(action string) (string, bool) {
	switch action {
	case "prepare-lead":
		return `Usage: teamx collaboration prepare-lead --room ROOM --id ORIGINAL_CREATE_ID
Operator only, after Workspace preparation: prepare the frozen Lead's selected tool using the original create/control receipt.
Example: teamx collaboration prepare-lead --room COLLABORATION_ROOM --id ORIGINAL_CREATE_ID
Returns the saved preparation result; grants no notifications or sibling tools. Replay preserves disabled/revoked tools and pause/end. Repair an existing Room through its exact member platform configuration.
`, true
	case "constraints":
		return `Usage: teamx collaboration constraints --id STABLE_ID --revision CONSTRAINTS_REVISION --input FILE|-
Operator, fully settled global pause only. Input references the operator's saved public message in this collaboration:
{"source_seq":42}
Example: teamx collaboration constraints --id constraints-42 --revision 0 --input constraints.json
Returns updated supplemental constraint context within the frozen scope, without new permissions. Revision is the current constraints revision (initially 0), not execution/control revision. Lost response: reuse the original ID/source/revision.
`, true
	case "message":
		return `Usage: teamx collaboration message --assignment ASSOCIATED_ASSIGNMENT --id STABLE_ID --input FILE|-
Worker/Lead/operator: send a directed handoff associated with this exact Assignment. Input:
{"target":{"kind":"lead"},"text":"Actual progress or question","shared":false}
To a worker: {"target":{"kind":"assignment","id":"EXACT_TARGET_ASSIGNMENT"},"text":"Concrete handoff","shared":true}
Example: teamx collaboration message --assignment ID --id handoff-1 --input message.json
The host resolves the frozen Lead or the exact target Assignment to its saved Membership. --assignment remains the associated task; target.id selects the recipient task, including when the Lead sends to a worker. Obtain Assignment IDs from the admitted view/Lead overview; names, task numbers and an empty Assignment never select a worker. shared=true copies only the Lead; it does not make the text public. Returns the original directed receipt/seq. Reuse the same ID and body after uncertainty: the original recipients stay fixed after archival or reassignment, and changed target/text/copies conflict. A fresh message requires current admission; reporting to the Lead in delivery_ready cannot reopen coding. Use request_changes for technical rework.
Historical input with target_assignment_id and target_membership_id remains supported with full identity checks (empty target_assignment_id denotes only the frozen Lead). Never combine target with any legacy target field, even an empty one.
Use shared=true only for interface, dependency or scope changes needing Lead attention. Directed bodies are visible only to the operator, author and fixed recipients; the Lead cannot read every exchange. Workers cannot publish arbitrary public text or bypass this audience with notice flags. Messages grant no new work authority or human decision.
message_assignment_inactive/message_target_inactive identifies an associated or recipient Assignment that no longer admits new messages. Stop notifying that worker and use the original collaboration's saved result/control path through the Lead/operator; do not retry unchanged or choose a replacement worker. These rejections do not invalidate historical same-ID/body receipts. Authentication still precedes diagnostic disclosure.
`, true
	case "question":
		return `Usage: teamx collaboration question --assignment ID --id STABLE_ID --input FILE|-
Original worker or frozen Lead: save a business decision that needs a written answer under your own identity in a valid current turn.
` + collaborationApprovalReminder + `
{"text":"Specific decision needed","turn_number":CURRENT_TURN}
Example: teamx collaboration question --assignment ID --id question-1 --input question.json
Returns the saved unit and original question refs. Worker questions alert the Lead without a public send; Lead questions require publish_question to reach the human. Retain the returned question_ref and its Assignment; complete original owner/object/unit refs remain available for historical callers. turn_number is the actual current business turn, not a Session limit. No new account/tool permission follows from an answer. Reuse the original ID and exact text/turn on recovery; a saved identical question is recovered before requiring a new running turn. Question identity and notice deduplication remain content-based in the original owner's saved unit; the operation ID does not create another ledger. Do not create a replacement question to probe.
`, true
	case "question_read":
		return `Usage: teamx collaboration question_read --assignment ID --input FILE|-
Read an original saved Assignment question, retaining its actual owner and human answer:
{"question_ref":"SAVED_QUESTION"}
Example: teamx collaboration question_read --assignment ID --input question-ref.json
Use the exact question_ref returned from the original saved question or admitted view. The host resolves only this Assignment's original worker and frozen Lead, including unpublished questions, then checks your original-owner access. Workers cannot read Lead-owned questions. Missing, foreign or ambiguous refs are rejected without creating a unit. Returns the saved original question, without publishing or granting permissions. Lead: for a written business answer, use publish_question with the same Assignment and input. A plain send does not link the answer.
Historical complete object_ref/unit_ref/question_ref inputs remain valid, with question_owner required for Lead ownership and omission retaining worker ownership. Partial owner/object/unit input is rejected; use question_ref alone or complete historical refs.
Explicit human reply_to answers reach the original owner and Lead even while paused; Lead-owned answers never wake workers. Read answers formally through Inbox and the saved matter. Ordinary mentions, technical approval and Lead statements grant no platform or control permission.
`, true
	case "publish_question":
		return `Usage: teamx collaboration publish_question --assignment ID --id STABLE_ID --input FILE|-
Lead/operator: publish the saved ORIGINAL question and author for a written business answer, without rewriting it.
` + collaborationApprovalReminder + `
{"question_ref":"SAVED_QUESTION"}
Example: teamx collaboration publish_question --assignment ID --id publish-question-1 --input question-ref.json
The host resolves the original owner/object/unit in this exact Assignment, including a not-yet-public question. Returns the original notice receipt/seq; concurrent calls and retries reuse that notice, including when historical complete refs are used. A saved notice is recovered before new-publication phase checks; a new publication still requires original admission. Human replies stay with the original owner; Lead-owned replies never wake the worker. No tool or backend authority is granted by a business answer.
Historical complete object_ref/unit_ref/question_ref inputs remain valid, with question_owner required for Lead ownership and omission retaining worker ownership. Partial owner/object/unit input is rejected; use question_ref alone or complete historical refs.
`, true
	case "reply":
		return `Usage: teamx collaboration reply --assignment ID --id STABLE_ID --input FILE|-
Operator: record a real human answer to the published original Assignment question.
{"object_ref":"SAVED_OBJECT","unit_ref":"SAVED_UNIT","question_ref":"SAVED_QUESTION","question_owner":{"room_id":"ROOM","room_instance":"INSTANCE","agent_id":"OWNER","membership_id":"MEMBERSHIP"},"source_seq":42}
Example: teamx collaboration reply --assignment ID --id reply-42 --input reply.json
source_seq must identify the explicit human reply_to the saved notice. Alternatively text with this stable ID publishes that saved question and records the actual human reply. Returns the saved answer; automatic human-reply recovery does not require an active Lead. Preserve original author/refs on retry. Answers grant no platform permissions or control override.
`, true
	case "checkpoint":
		return `Usage: teamx collaboration checkpoint --assignment ID --id STABLE_ID --input FILE|-
Original worker/operator: record actual progress or an explicit waiting reason.
Without an exact version, omit both branch and commit:
{"checkpoint":{"stage":"plan","progress":"已完成任务分析"}}
Optional stage: plan, impl, test, review or blocked. With an exact version, supply both branch and commit (never HEAD):
{"checkpoint":{"stage":"impl","progress":"Implemented parser","branch":"task/name","commit":"EXACT_VERSION"}}
When blocked, give a concrete waiting reason at the top level:
{"checkpoint":{"stage":"blocked","progress":"Completed local tests"},"waiting":"Waiting for the API owner to confirm the response format"}
Example: teamx collaboration checkpoint --assignment ID --id checkpoint-1 --input checkpoint.json
Returns the saved execution checkpoint. Reuse the same ID/body after response loss. Checkpoint, idle and normal turn end never mean delivery or task completion. Read status for current execution facts; never infer Hub outage or turn exhaustion from a parameter rejection.
`, true
	case "start":
		return `Usage: teamx collaboration start --assignment ID --id STABLE_ID --revision PREPARED_JOURNAL_REVISION [--input FILE|-]
Operator: start one prepared Assignment with its selected task source and prepared Workspace. Optional input:
{"dependencies":[{"task":{"provider":"PROVIDER","instance":"https://code.example","scope":"owner/repository","native_id":"2"},"commit":"EXACT_PUBLISHED_VERSION"}]}
Example: teamx collaboration start --assignment ID --id start-1 --revision 3 --input dependencies.json
Returns the original execution/responsibility result. Version is the prepared member journal revision. Original claim/Session and ownership admission remain service managed. Preserve ID/body/revision after uncertainty; do not acquire a native claim manually.
`, true
	case "stop":
		return `Usage: teamx collaboration stop --assignment ID --id STABLE_ID
Operator: settle the original worker/Session/tools before releasing native responsibility.
Example: teamx collaboration stop --assignment ID --id stop-1
Returns the saved stop/settlement result. It does not complete or archive a task. Pending settlement is not a completed stop; preserve the original ID and inspect status. For a code-policy Assignment, retry the original stop to inspect pending authority operations read-only, then release only a confirmed original responsibility. A confirmed ended responsibility permits local settlement without task completion. Unknown releases are not replayed; takeover or unverifiable evidence remains blocked. Once stopping, ordinary continue/reconcile cannot reopen the execution. Never acquire a replacement claim.
`, true
	case "pause":
		return `Usage: teamx collaboration pause --assignment ID --id STABLE_ID --revision CONTROL_REVISION
Operator: pause this execution while retaining its Assignment and lease.
Example: teamx collaboration pause --assignment ID --id pause-1 --revision 2
Use status.control_revision, not Execution.Revision. Returns the original pause/control result, including pending physical settlement. Preserve ID/revision after uncertainty. Technical messages or acceptance cannot lift this control.
`, true
	case "continue":
		return `Usage: teamx collaboration continue --assignment ID --id STABLE_ID --revision CONTROL_REVISION
Operator: continue the original paused execution only after ownership, original input/action outcomes and settlement are verified.
Example: teamx collaboration continue --assignment ID --id continue-1 --revision 3
Use status.control_revision, not Execution.Revision. Returns the saved control result. Restart keeps admission paused until explicit continue. Reuse the original ID/revision after response loss; this cannot restore revoked tools, bypass unknown writes or reacquire a claim.
`, true
	case "reconcile":
		return `Usage: teamx collaboration reconcile --assignment ID --id STABLE_ID --revision CONTROL_REVISION
Operator: inspect the ORIGINAL uncertain native intent or task responsibility read-only through its existing owner.
If execution_authority_ended is confirmed, the task stays blocked. Only an operator can archive it with control stop_task before a separate continue_task decision.
Example: teamx collaboration reconcile --assignment ID --id inspect-original-1 --revision 3
Use status.control_revision and inspect original receipts/operation IDs first. Returns observed original-operation evidence; inspection is not permission to replay a write, replace its ID, reacquire responsibility or lift controls. Keep the original uncertain intent and its exact body; pending is not completion.
`, true
	case "control":
		return `Usage: teamx collaboration control --id STABLE_ID --revision CONTROL_RECORD_REVISION [--assignment ID] --input FILE|-
Operator: manage dispatch and collaboration controls using the saved control record (initially revision 1).
{"action":"dispatch","preset":"FROZEN_WORKER_ROLE"}
Example: teamx collaboration control --id dispatch-1 --revision 1 --input control.json
Actions: status, dispatch, pause_dispatch, continue_dispatch, pause, continue, end, stop_task, continue_task, set_parallel. set_parallel requires paused dispatch and max_parallel_workers=1..31; lowering never cancels Assignments. stop_task requires exact --assignment and settles/releases/archives it. continue_task uses task=FULL_TASK_REF, requires archived original Assignment and clears only its task stop; global continue never clears task stops. Other actions omit task.
For code-policy authorize_final ONLY: original authenticated human, --assignment ID, --revision EXECUTION_REVISION and {"action":"authorize_final","source_seq":COLLABORATION_ROOM_HUMAN_SEQ}. Returns a bounded target grant, not merge/result verification; see merge --help. No Lead self-authorization.
Returns saved control state/receipt. Reuse the original ID/body/owner revision after uncertainty. Pending/unknown settlement retains original owner; never use technical writes to bypass human controls.
`, true
	}
	return "", false
}
