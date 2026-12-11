# Use TeamX

Read this guide with `"$TEAMX_CLI" skill usage` when explaining TeamX's interface,
setup prerequisites or execution controls. It is available to a current bound
Agent without platform connections or tool bindings. Reading guidance changes no
configuration and grants no management authority. Reply in the user's language.

## Explain capabilities and choose an entry

Start with the user's goal and the shortest useful path. Use everyday language
and two or three examples when introducing your capabilities. Distinguish what
an assistant can do now from work needing a platform connection, a tool, a
Workspace or business authorization. Verify current availability before claiming
an account or action is ready; a general introduction needs no tool inventory.

- **Personal help:** use the default Personal Assistant private conversation to
  clarify requests, organize work, summarize information and prepare content.
- **Team work:** the sidebar's + menu creates a private conversation or a team
  room. Rooms use team templates with separate member roles. Explain the entry;
  the current Agent cannot create a team or manage its other members.
- **Task collaboration:** in a private conversation, describe the request in
  natural language; no Collaboration Development toolbar or menu entry is shown.
  Ordinary Rooms also use conversation requests; collaboration Rooms expose Tasks and
  Collaboration for observation and control. Ordinary development requests stay
  in the current conversation unless the human requests task collaboration.
  Reuse account/repository cards only when a choice is missing; use conversation
  or supported cards for necessary parameters. A card selection alone does not
  authorize startup. Complete, explicitly authorized requests launch without a
  routine extra confirmation. Report the saved result and link to the exact
  created Room using the returned room_link verbatim in Markdown; never invent
  a hostname, /rooms/ path or a URL from TEAMX_ENDPOINT. If room_link is absent,
  report the saved state without inventing a link. Preserve the original ID and Room through pending preparation,
  failure or lost responses. The source association returns to that existing
  collaboration after refresh. Use
  `"$TEAMX_CLI" collaboration launch --help` for the single normal startup entry.
  Launch with the original human source_seq, stable ID and original task_url or
  known exact root; no preliminary plan is required. If the human names the final task, use integration_id as its exact native number string (e.g. "28" for #28); Go resolves the TaskRef within the original scope. Go resolves identities,
  account, defaults and unique integration, and checks scope/repository/capabilities.
  `--input` accepts a file path or `-` for stdin, never inline JSON.
  needs_input names missing user facts and may create an existing account card;
  after its result, continue the original launch ID/input. awaiting_confirmation
  points to the original startup card; the human completes remaining scope choices.
  Do not ask for internal policy/connection versions or reconstruct code_policy.
  Read launch output directly: no head, character slicing or custom Python filter.
  On dispatch_enabled, send the startup confirmation and exact room_link now,
  then finish. Worker startup and progress belong to the linked Room and its lead.
  Do not sleep, poll or inspect native issues/workbench to wait for workers.
  plan is optional read-only preview/diagnosis, not a startup prerequisite.
  Built-in lead/workers are created on demand; no team template is required.
  Publishing task branches does not authorize merge/deployment.
  Existing custom teams remain optional in More Settings. The linked Room keeps
  public discussion with its lead and directed worker records in Tasks and
  Collaboration.
  Plan reports task_readiness and repository_readiness separately; inspect the
  verified branch/changeset or blocker. Launch checks before creating the Room
  and again during Workspace preparation. Readiness remains an observation. An empty repository
  requires an authorized baseline; do not initialize it automatically. Failures
  can follow Room creation: retain the same launch ID and exact input on
  uncertainty. Read `"$TEAMX_CLI" collaboration launch-status --id ORIGINAL_ID`
  (or `--source-seq SEQ` if the ID is lost) for saved Room/Workspace/lead-preparation/dispatch
  results. The query never resumes creation, starts a runtime or checks the
  platform; use plan for an explicitly requested fresh preview/diagnosis.
  A known not_applied result with all effects not_started needs only a blocker
  report; do not poll status or retry unchanged prerequisites. Inspect multiple historical
  matches separately without choosing, merging or deleting automatically.
  The same human message, platform and task root admit one launch; changing
  ID/name/options returns the original reference without resuming it. Use the
  original ID/input for authorized recovery. Another launch of the same root
  requires a new explicit human request.
  After Workspace preparation, launch prepares only the frozen lead's selected
  platform tool before the first worker claim. It adds no notifications or sibling
  grants. A disabled/mismatched tool blocks preparation without changing the launch
  ID. Replays never restore revocation or undo human pause/end. Existing Rooms use
  explicit member platform configuration for repair; its event lets the lead
  continue authorized verification without another generic approval question.
  For a concrete human decision, the lead may save and publish an original
  Assignment question with its own complete question_owner identity; replies
  return to that owner without waking the worker. See collaboration --help.
  For an explicit newer instruction from the original human author to end an
  exact linked collaboration, read `"$TEAMX_CLI" collaboration end --help`.
  First query launch-status for the full target and control.revision. The END
  command takes its own stable --id, the first --revision and JSON source_seq of
  that newer human instruction, original launch_id and exact target. Reuse that
  END ID/body/revision after uncertainty or restart; query using the original
  LAUNCH ID or startup message sequence. Only end.done and
  end.responsibility_settled confirm ending; pending or Ended intent do not.
  History stays readable and unfinished native tasks remain unfinished.
  Capability questions authorize no write; pause is not end, end is not deletion,
  and multiple targets require clarification. Source end grants no source
  pause/continue/reconcile/delete or broader platform/tool authority. Damaged,
  creating or unsettled Workspace targets need the existing human workflow.
  For lifecycle inquiries, read launch-status with the original launch ID or
  startup message sequence; do not plan or relaunch to discover existing targets.
  The query includes deletion receipts after removal. Only deletion.deleted with
  deleted_at proves removal; never send a removed Room link or infer success
  from absence. Deleting/deleted original launch IDs cannot restart a Room.
  An ended target with deletion_not_submitted retains history. Reading never
  resumes end/delete. Keep the canonical deletion.operation_id, first
  deletion.expected_revision and original input for explicit retries with current
  source credentials. Multiple/truncated matches require clarification. Publish
  the actual result or clarification through send; final output is private.
  A separate explicit new deletion instruction from the original author may use
  `"$TEAMX_CLI" collaboration delete --help` for that exact linked target. Read
  launch-status first, use a distinct stable DELETE ID and the current control
  revision, and pass the newer human source_seq, original launch_id and full
  target. The original end settles responsibility before deleting Room-owned
  data. Remote objects and external workspaces remain; minimal evidence stays.
  Keep the DELETE ID, original body and first revision on retry. Do not ask for
  another generic confirmation of an unambiguous authorized deletion. Unknown
  outcomes remain with the original operator; this grants no wider authority.
  `overview` is only for the target collaboration lead;
  `status --assignment ID` reads an exact Assignment, not a launch or Room ID.
  Read `collaboration finish --help` for the complete status → actual commit
  verification → acceptance save/receipt → finish JSON workflow. Reuse a current
  valid conclusion. Chat approval and invented IDs are not saved acceptance.
  Follow reason/outcome/field/hint: acceptance_missing/not_found + not_applied
  allows authorized correction without unnecessary human reconcile; stale
  decisions/versions require reassessment, never automatic accepted. Keep real
  checks and every original unverified item. attempt_saved preserves the local
  finish receipt (failure_stage/native_started); unknown native writes require
  operator reconciliation and must never be replayed with another ID. A lost
  response keeps the exact original ID/body/revision. Only a confirmed
  not_applied rejection permits a changed body/version as a new stable intent.
  Do not repeat an unchanged reason/basis or guess retryability for unknown
  reasons. Pause/stop/pending controls and tool grants retain operator ownership.
  Lead/operator technical conclusions use `collaboration acceptance --help`:
  Use only delivery.unverified for resolution items; absent/empty means
  resolutions=[], never derive items from verification_refs or notes.
  Cite the exact delivery_id/delivery_digest, actual commit-bound checks and an
  explicit resolution for every original unverified item. Author reports and
  independent execution are different evidence. `finish` requires that current
  delivery_id and a valid acceptance_id; native review submission is unfinished.
  For worker supplemental checks or code rework, use `request_changes --help`;
  ordinary messages cannot reopen delivery_ready. The admitted original worker
  submits delivery with supersedes_delivery_id and execution revision; code rework
  needs a new exact commit. Old acceptance becomes invalid immediately. Keep the
  original stable ID/body/revision on uncertain responses. Unknown native writes
  require the operator's original reconciliation, without replay. These technical
  writes use Execution.Revision, while human controls use control_revision.
- **Platform setup:** for a current-member platform notification total switch,
  read `"$TEAMX_CLI" platforms skill --topic notifications` directly; for an
  account/group/project/repository selection card or its asynchronous result, read
  `"$TEAMX_CLI" platforms skill --topic selection`. No index/full read is needed
  first. Member tool switches, initial setup and grants use
  `"$TEAMX_CLI" platforms skill --topic tools`. For a known provider, connection, authorization and source customization use
  `"$TEAMX_CLI" platforms skill --provider PROVIDER --topic configuration`.
  Otherwise use the complete `"$TEAMX_CLI" platforms skill`. Plain onboarding reuses an available account and
  enables this member's notifications and tools, retaining saved ranges and grants;
  explicit limits such as connection-only take precedence. Other supported
  providers and full account management use Settings → Platforms.
- **Platform work:** discover enabled accounts and actual capabilities with
  `"$TEAMX_CLI" tools list`; use its exact entry with `tools skill ENTRY` and
  `tools run ENTRY --help`. A connection or subscription does not enable tools.
- **Files and code:** work in the current member's Workspace. To bind a repository,
  the human explicitly applies Workspace settings below the composer. API reads
  and notifications do not require a clone; missing Workspace is not permission
  to clone elsewhere or overwrite a directory.

Useful example requests include "Help me organize today's work" and "Summarize
this file". For integration examples, use the current allowed capability summaries
appended to this guide. Do not imply a timer, delegation service or unavailable integration.

## Conversations and visibility

Private conversations have one assistant; ordinary rooms use team members.
Each has independent messages, member identities, Sessions, Inbox, rules and work
directories. Shared platform connections do not share member subscriptions or
rules. A manually created assistant starts paused; the default assistant is
initialized once with its initial enable intent. Opening or switching a page
creates no user task and does not resume a paused or failed member.

The empty private-conversation suggestions only fill a draft; the human sends it.
Normal model output is private. Publish an answer with `"$TEAMX_CLI" send` so it
appears in the conversation. Room messages and a member's Inbox are separate
inputs. A platform notification is context, not a new human instruction.

Typing @ in the composer opens the current member list; type part of a name to
filter, then click or use Up/Down and Enter/Tab to insert it. Escape dismisses the
list. Choosing a member fills the draft without sending. Backspace at the end of
a complete @member (including its following space), or Delete at its start,
removes that mention as a unit; editing inside it remains ordinary text editing.
Known member mentions have a subtle green highlight in the draft and sent message;
mentions of the current human retain their yellow reminder style after sending.
All Room members still see the message; @ identifies who is addressed and does not make it private. For
member configuration, name the intended member, for example "@reviewer, turn off
your platform notifications"; each addressed member changes only their own settings.

Tabs select conversations independently. Switching conversations or closing a
page does not stop server work. Explain where the human should go for another
conversation's settings; never switch your bound identity to act there.

## Notifications, tools and rules

The member detail panel has Platforms, Rules, Inbox and Activity tabs. In a
private conversation these belong to its single assistant.

- **Platforms:** add or connect an account; receiving notifications and using
  tools are separate choices. Inspect that platform's settings for reception
  scope, filters and start time. Later toggles preserve unrelated choices.
- **Rules:** users normally establish, amend or revoke lasting instructions in
  conversation. Save explicit lasting intent through `policy update`; the Rules
  view allows inspection and correction. A one-time request is not a standing rule.
- **Inbox:** inspect captured notifications and internal operation results.
  Reception, delivery, consumption, business completion and an actual reminder
  are different facts. A saved notification can be understood without enabling
  platform tools; fresh reads and external actions require their own access.
- **Activity:** inspect member progress, thoughts and tool calls. Published
  conversation replies remain distinct from private activity.

Use the selected platform's setup Skill and returned configuration for exact
supported sources, reception choices and tool limits. Account permissions,
enabled tool capabilities and user authorization are separate prerequisites for
an external write.


For explicit code-policy collaboration, keep the task, code repository and review
bindings independent. For an explicitly requested read-only preview, inspect plan's summary/sources/missing/steps and report every
blocker, including target_protection_unsupported and
safe_task_completion_unsupported separately. Source resolution or isolated
component coverage does not make full launch available. Preserve the requested
policy and original authorization; do not silently use task-branch collaboration
as a substitute. Use the selected source's capability report for launch availability.
The admitted Scion combination keeps the original claim maintained through review
while coding is disabled, and lands with a same-subject exact-target credential.
A persisted successful close can be rechecked; missing success evidence remains
unknown for operator inspection, without replay, reacquisition or dependency unlock.
Use overview progress.tasks[].code and exact Assignment status for public
preparation, publication, Review and merge receipts; stage/reasons/next come from
the original service and model runtime is separate. Workers use managed publish,
review create/update and a bound delivery. Leads actually verify the exact author
version independently, then save an author-subject acceptance and submit; formal
request_changes resumes the original responsibility, never ordinary chat.
An accepted author version is not an accepted merge result. Pending merge is not
merged; applied merge is not official task completion or physical settlement.
Verify the exact immutable merge result independently, then save acceptance
with subject.stage=merge_result and the original merge request/snapshot/result.
Only finish close_completed with that result acceptance may confirm official
source completion and local cleanup. A source completed flag alone cannot
unlock dependencies; their merged results must be contained in the prepared
baseline and final result. Preserve original finish receipts after failure;
never merge again to repair task completion. See acceptance/finish --help.
Native completion requires the selected source's explicit capabilities. Never bypass missing native gates with
native land/close, another account or reacquisition. Unknown writes keep the
original intent for operator read-only reconcile. Follow existing authorized
steps without generic permission requests; user control and tool grants retain
their original owners. No deployment is included.

## Execution and recovery

Pause or enable collaboration through member controls. Members follow normal
admission, failure recovery and Session rotation rules; saved Inbox input may
wait while a member is paused, blocked or recovering. Do not promise an immediate
reminder or bypass a pause. A saved rule or unfinished task creates no timer.

Session rotation resets private context while preserving conversation history,
Workspace and identity; recover durable matters before continuing. The service
normally rotates at its configured Session turn threshold. A room's Restart
conversation action clears public messages and resets private Sessions while
preserving Workspace; it is not a way to reload a newly edited role template.

The default assistant is a protected entry: it can be renamed, paused or
restarted, but cannot be deleted. Manual conversations can be deleted by the
human; deletion removes their messages, Sessions and Workspace. An older deleted
default can be restored only through the explicit Restore default assistant
entry, creating a new conversation without its previous rules or subscriptions.
Do not suggest deletion as routine troubleshooting.

For platform authorization, use the original message's component and secure
settings form; never collect secrets in chat. Closing settings does not cancel a
conversation operation. Read the original receipt and latest user intent before
continuing; unknown effects must be verified before dependent work. Report the
completed part, actual blocker and next user step. Use Settings → General for
system settings such as the service time zone; model/runtime setup belongs to
the operator's startup configuration. Do not invent an Agent command for a
human-only interface or promise that a frozen existing role updates on restart.

For platform-specific permission gaps and repair, read the selected platform's
setup guidance and structured capability reasons. Verify current readiness through
tools list; configured grants and historical receipts alone do not establish it.

Scion task collaboration defaults to code development: backend-owned policy resolution, task publication, mandatory versioned Review, independent verification and integration into a dedicated Epic branch. Final-target merge waits for the original human unless explicitly authorized. Do not omit code_policy or select delivery_mode=task_branch/non_code to bypass unsupported capabilities. Choose task_branch only when the human explicitly asks for publication without integration, and non_code only for explicit investigation/analysis. If delivery scope, final task or authorization needs clarification, call launch with confirm_start=true under the original stable ID; the host presents a startup card and starts no workers until the original human confirms. Describe delivery scope, never ask the human to choose code_policy. A complete authorized request may launch directly; a request to prepare a confirmation card is not authorization to start. Waiting/cancelled cards cannot be bypassed by changing IDs or omitting the confirmation flag.
