# Scion managed code collaboration

Use this topic only for an Assignment with explicit code_policy. The service
binds the repository, account, task branch, initial baseline and your own
Workspace. Reuse the known exact {{ENTRY}}; commands run on the TeamX server in
that member's copy. Shell cd/env does not change it. Never add --repo, --endpoint,
--hub or -C, access a peer copy, or run a separate scn to bypass admission.
Ordinary Rooms retain their native workflow in the complete Skill. On restricted
hosts without an admitted copy, work-copy execution remains unavailable.

Read using the bound entry:

```sh
"$TEAMX_CLI" tools run {{ENTRY}} review ls
"$TEAMX_CLI" tools run {{ENTRY}} review show NUMBER
"$TEAMX_CLI" tools run {{ENTRY}} status
```

Scion is not Git. Full immutable ObjectIds are c1 plus 64 hexadecimal characters.
Do not shorten them or substitute HEAD, a branch or a Git SHA. List branches
with branch or branch ls; branch list creates a branch in the pinned native CLI.
Commit in your own copy with explicit paths and --author 'Name <email>' after
actual tests. Reuse development checks while delivered content, dependencies and
test conditions remain unchanged; committing that content does not require another
run. Execute only missing or invalidated task-relevant checks and record their
results against the delivered commit. There is no staging area. Use the bound Scion entry for status
and commit; never run git status/add/commit in this copy. Do not change the
prepared task branch.

Worker: use collaboration submit_delivery --help once with the exact authored
ObjectId, actual report and Review title/body, then end the turn after acceptance.
The service restores the fixed repository/branch/baseline/dependencies and owns
publication, the original Review and formal delivery/Lead notification. Do not
poll, carry intermediate refs or invoke publish/review/delivery separately.
Legacy executions retain their original publish/review/delivery commands and
receipts; use their scoped help only if submit_delivery is unsupported.
Report actual checks, unresolved
unverified items and evidence. New-format deliveries support author_checks bound
to the exact commit (description, result, required, evidence); source and executor
are fixed to the worker's author report, never independent execution. Automatic
subtasks require a required passed check, all required checks passed, no failed
checks and no unverified items. Do not list waiting for Lead as a fixed unverified
requirement in automatic mode. Publication, Review and delivery are separate facts.
Native push/land, branch-pointer writes and Review create/push/edit/close/approve/
land do not replace these managed operations.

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
Read collaboration acceptance --help: author-only subject uses stage=author,
review_request_id and the actual checked commit; merge_result uses its exact
merge_request_id and checked result commit. Author checks with target_input=true
retain the complete actual subject.snapshot/version. Own independent_execution
omits executor; external reports retain their source/executor. Read
finish --help only for caller-owned handoff/completion, request_changes --help for rework,
and merge --help for an authorized merge. Accepted author code is not accepted
merge-result code; independently check the actual merge result before completion.
After accepted author verification and settlement, follow the saved next step
through managed merge. After ready_for_review or result acceptance, leave
service-owned steps to the backend. End the turn without polling or calling
finish. Resume on the Assignment event using current guidance.action. Reuse
only applicable handoff_evidence checks with their original sources and
executors. Recheck affected inputs and resolve pending items. Only for Lead-owned handoff use finish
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
approval deficit. Use classified code_review_observation.gates and next: when
next permits managed merge and target authorization is saved, call that entry
to recheck current native requirements instead of waiting for an invented gate.
A normal directed message cannot reopen a delivery_ready worker.

Native task claim/complete/close/release and Review submission remain service
owned. The service maintains the original claim during review while coding is
disabled. Missing readiness, expired authority, takeover or tool revocation blocks
writes. Follow the original control/configuration owner; technical evidence does
not grant permissions or authorize deployment.

Pure help accepts review create --help or help review create without values,
paths, destination overrides or executable flags. Managed native-write help
returns this boundary and the corresponding TeamX entry, without issuing that
write. Help availability never means current write admission.

Lead attention input is brief facts plus source_seq. Explain only still-required
human actions with one mention and send --reply-to SOURCE_SEQ, grouping related
requests. Only authorization needs inline human buttons; other handling uses the
task link. Routine waits/recoverable failures stay in saved views; do not repeat
requests or ask for another continue. Service-owned original-merge observation
does not replay a merge or lift controls; other recovery retains its operator.

Local request diagnostics name reason, field, outcome and hint. For
managed_repository_override + not_applied, remove the override and query review ls;
this is a local rejection, not evidence of Hub failure. Likewise unsupported
op-status/repo info does not diagnose connectivity: Review operations use
review op-status ORIGINAL_ID. A read failure alone says nothing about a write's
outcome. Only a definite not_applied request permits a corrected new intent.
Saved intents/attempts retain their actual stage. A lost response preserves the
original ID/body/revision. The service retries unavailable Review confirmation
reads at most three times within the original Call budget, without repeating
the write. Status code_reviews[].failure identifies the safe stage/reason. A
saved remote result grants no continuation after authority/control changes.
For an uncertain heartbeat, the service first inspects the same original
responsibility read-only; a live matching grant permits later maintenance.
It never repeats that heartbeat or reacquires a claim. An already paused worker
keeps its original continue control. status.renewal_failure reports stage/reason.
Unknown native writes still require the operator's original
read-only reconcile, without replay, replacement IDs or reacquisition.

Use the current turn supplied by the runtime for original questions. A Session
rotation threshold is not a task-wide turn budget; idle, turn ended and string
length are not proof of exhaustion. If live runtime facts are unavailable, report
unknown rather than reading private configuration or diagnosing a limit.

When a final target needs the original human's authorization, use the source
conversation's final authorization card or the existing authorize_final entry.
The service publishes a durable human mention and wakes the Lead after the
saved grant; no separate "continue" message is needed. Native platform approval
must be performed by an eligible account on the platform. A Review link,
ordinary agreement or reading a notice is not approval or authorization.

After a successful launch receipt, all collaboration progress, human decisions, final authorization and completion notices belong in the collaboration Room. Do not publish later collaboration messages to the launch conversation.
