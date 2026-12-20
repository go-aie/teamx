# Scion managed code collaboration

This topic is for the Lead and earlier workers with direct tool access.
For managed_commit=true the worker uses collaboration status --check and
submit_delivery with paths. TeamX creates the commit after the turn exits.
Use this topic only for an Assignment with explicit code_policy. The service
binds the repository, account, task branch, initial baseline and your own
Workspace. Reuse the known exact {{ENTRY}}; commands run on the TeamX server in
that member's copy. Shell cd/env does not change it. Never add --repo, --endpoint,
--hub or -C, access a peer copy, or run a separate scn to bypass admission.
Ordinary Rooms retain their native workflow in the complete Skill. On restricted
hosts without an admitted copy, work-copy execution remains unavailable.

For built-in tasks, use the frozen task details in TeamX. No Scion Issue or claim is required.

A PR (pull request) carries the proposed code change. An open PR alone
does not request Lead approval. TeamX manages PR writes and merge checks.
For missing facts only, use the bound entry:

```sh
"$TEAMX_CLI" tools run {{ENTRY}} status
"$TEAMX_CLI" tools run {{ENTRY}} pr list
"$TEAMX_CLI" tools run {{ENTRY}} pr show NUMBER
"$TEAMX_CLI" tools run {{ENTRY}} pr diff NUMBER
```

Scion is not Git. Full immutable ObjectIds are c1 plus 64 hexadecimal characters.
Do not shorten them or substitute HEAD, a branch or a Git SHA. List branches
with branch or branch ls; branch list creates a branch in the pinned native CLI.
After testing, use your author identity and explicit paths in your own copy.

`"$TEAMX_CLI" tools run {{ENTRY}} commit -m TEXT --author 'Name <email>' -- PATH...`

Reuse development checks while delivered content, dependencies and
test conditions remain unchanged; committing that content does not require another
run. Execute only missing or invalidated task-relevant checks and record their
results against the delivered commit. There is no staging area. Use the bound Scion entry for status
and commit; never run git status/add/commit in this copy. Do not change the
prepared task branch.

Legacy worker: develop, test and commit. Use collaboration submit_delivery --help
with the exact commit, real evidence and pr.title/pr.body. After the service
accepts the report, end this turn. TeamX publishes, creates or updates the PR,
records delivery and handles Lead notification. Do not poll or send a second
delivery. Only legacy executions need their original commands and receipts.
Report unresolved items. Bind author_checks (description, result, required,
evidence) to the exact commit. They are author reports. Auto subtasks need a
passed required check, all required checks passed, no failed checks and no
unverified items. Waiting for Lead is not an unverified requirement.

Lead: use collaboration overview for scope, stage, reasons and next owner.
Reuse current next references or write guidance and revision. Read status
--assignment ID only for missing or changed facts on one task. Independently verify the exact author version in your own
clean copy for lead_review subtasks and final integration in either mode.
Automatic ordinary subtasks use backend action/result fact checks after formal
delivery and settlement; do not manufacture technical acceptance or manually
merge/finish them. On the normal auto path, wait for the final worker's formal delivery before independent
checks; do not test or inspect ordinary leaf heads, leaf merge results or the
Epic baseline for acceptance, including combined baseline checks. Use backend
dependency facts until final delivery, then verify only the exact final candidate
and its actual merge result. End the turn while waiting for a TeamX delivery.
TeamX wakes you when action is needed.
Failed author reports can use formal request_changes with
mutually exclusive automatic_delivery_id equal to delivery_id. Only the frozen
Lead may use switch --detach FULL_OBJECT_ID.
For JSON output use tools run {{ENTRY}} --json switch --detach FULL_OBJECT_ID;
--json goes before switch, with no additional switch options. Confirm the exact
version using tools run {{ENTRY}} rev-parse HEAD before running the real checks.
Run checks from this copy's project root. Derive expected behavior from the
task and applicable Epic requirements. Test it independently even when the
author's tests pass. A known unmet requirement blocks acceptance: record the
failed check and request_changes on the original delivery before merge. If
requirements conflict and the intended outcome is unclear, ask for clarification. Keep
imports and fixtures in place. Reuse the working invocation on the merge result,
running it afresh and recording separate evidence for each version.
Read collaboration acceptance --help: author-only subject uses stage=author,
pr_request_id and the actual checked commit; merge_result uses its exact
merge_request_id and checked result commit. Author checks with target_input=true
retain the complete actual subject.snapshot/version. Own independent_execution
omits executor; external reports retain their source/executor. Read
finish --help only for caller-owned handoff/completion, request_changes --help for rework,
and merge --help for an authorized merge. Accepted author code is not accepted
merge-result code; independently check the actual merge result before completion.
After accepted author verification and settlement, follow the saved next step
through managed merge. Keep stderr separate and check the exit status before
parsing stdout. If output is unreadable, inspect the original ID in collaboration
status --assignment ID --detail before any further write.
After ready_for_review or result acceptance, leave
service-owned steps to the backend. End the turn without polling or calling
finish. Resume on the Assignment event using current guidance.action. Copy your
reusable handoff_evidence checks into acceptance.checks with original sources
and executors without rerunning unchanged tests. Recheck affected inputs,
supply missing independent checks and resolve pending items. Only for Lead-owned handoff use finish
with action=submit. Handoff needs no final-target permission.
ready_for_review only authorizes handoff: after handoff,
save an actual accepted author conclusion before waiting for final authorization.
The final authorization card requires that conclusion and author settlement;
neither a handoff nor missing final permission replaces technical acceptance.
Native gate facts distinguish draft, waiting/failed checks
and proven approval deficits. Unknown readiness needs fresh read-only facts; it
does not identify a human approver. Never infer approval permission from a Lead
role, land_by, owner confirmations or an ordinary message.
Raw approved=false and pending/failed optional checks do not prove a required
approval deficit. Use classified code_pr_observation.gates and next: when
next permits managed merge and target authorization is saved, call that entry
to recheck current native requirements instead of waiting for an invented gate.
A normal directed message cannot reopen a delivery_ready worker.

After execution_operation_in_progress / not_applied, reread collaboration status --assignment and continue the original acceptance only if revision, candidate and evidence still match. Wait for an in-progress original operation. For unknown outcomes inspect the original receipt before any write. Ordinary automatic subtasks need no additional Lead verdict. Keep independent author and merge-result verification, platform approval and original user authorization for final integration.

Native task claim/complete/close/release and PR submission remain service
owned. The service maintains the original claim during review while coding is
disabled. Missing readiness, expired authority, takeover or tool revocation blocks
writes. Follow the original control/configuration owner; technical evidence does
not grant permissions or authorize deployment.

After acceptance, leave final authorization to the attention event. Do not send
a separate summary. Give only the verdict and decision in one short sentence.
For collaboration_attention_required, the Lead checks current facts and sends
one reminder per still-pending group with one mention via
`"$TEAMX_CLI" send --reply-to SOURCE_SEQ --text TEXT` using event.source_seq.
The Room attaches the PR approval link or final authorization card. Omit URLs.
Neither action needs a written answer. Never use question or publish_question
for these actions. Routine waits/recoverable failures stay in saved views; do not repeat
requests or ask for another continue. Service-owned original-merge observation
does not replay a merge or lift controls; other recovery retains its operator.

On a local not_applied rejection, correct the indicated field. For a lost
response reuse the same ID/body/revision. Unknown writes require operator
read-only reconcile. Never replay a native write, reacquire or replace IDs.
A transient pre-merge check with owner=service needs no human action.

Use the current turn supplied by the runtime for original questions. A Session
rotation threshold is not a task-wide turn budget; idle, turn ended and string
length are not proof of exhaustion. If live runtime facts are unavailable, report
unknown rather than reading private configuration or diagnosing a limit.

When a final target needs the original human's authorization, use the collaboration
Room's final authorization card or the existing authorize_final entry.
The service publishes a durable human mention and wakes the Lead after the
saved grant; no separate "continue" message is needed. Native platform approval
must be performed by an eligible account on the platform. A PR link,
ordinary agreement or reading a notice is not approval or authorization.

After a successful launch receipt, all collaboration progress, human decisions, final authorization and completion notices belong in the collaboration Room. Do not publish later collaboration messages to the launch conversation.
