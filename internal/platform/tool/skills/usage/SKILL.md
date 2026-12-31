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
- **Team work** — In the sidebar's + menu, choose New Room and select existing
  private assistants or a team template. Review the devices and model services
  before creating. A room with remote Codex supports text only. Each member
  starts with separate history and permissions. Open the original private chat
  from the member profile. The human manages rooms and members in the UI.
- **Task collaboration:** in a private conversation, describe the request in
  natural language; no Collaboration Development toolbar or menu entry is shown.
  Ordinary Rooms also use conversation requests; collaboration Rooms expose Tasks and
  Collaboration for observation and control. Ordinary development requests stay
  in the current conversation unless the human requests task collaboration.
  Reuse account/repository cards only when a choice is missing; use conversation
  or supported cards for necessary parameters. A card selection alone does not
  authorize startup. New launches show a startup card by default even when all
  parameters are complete; the human adjusts settings and clicks Start or Cancel.
  Do not ask a separate textual confirmation. Only an explicit human request
  such as “按默认设置直接开始” permits start_immediately=true; a generic request to
  start collaboration does not. Existing launches keep their saved recovery and
  controls without another confirmation. Report the saved result and link to the exact
  created Room using the returned room_link verbatim in Markdown; never invent
  a hostname, /rooms/ path or a URL from TEAMX_ENDPOINT. If room_link is absent,
  report the saved state without inventing a link. Preserve the original ID and Room through pending preparation,
  failure or lost responses. The source association returns to that existing
  collaboration after refresh. Use
  `"$TEAMX_CLI" collaboration launch --help` for the single normal startup entry.
  The composer’s ＋ → 规划任务 action requests a built-in plan for that message only.
  Use collaboration tasks create for a new draft. Revise an existing one only on explicit request in the original private conversation.
  For questions about an existing built-in draft use collaboration tasks open
  in the original private conversation. Only for requested revisions on unrestricted local DSH,
  open --edit, change the returned copy and use its save command.
  See collaboration tasks save --help for deletion and recovery. Never create a replacement. Opening the sidebar does not select a draft for the assistant.
  For an existing built-in plan use the confirmed repository_url. In the original
  private conversation TeamX binds the published version and arranges final
  integration from the plan. Local DSH infers a single
  current request and supplies default draft and launch IDs. See local help for exceptions.
  After cancellation, wait for a new explicit request. See launch --help for other cases.
  For a platform task use the original human request and task link. No preliminary plan,
  complete form or internal policy/connection versions are required. If the human
  names the final task, the Agent passes integration_id as its exact native number
  string. Go resolves account/task/defaults and checks scope, repository and
  capabilities. needs_input asks only for missing choices through existing cards;
  account selection alone does not start work. awaiting_confirmation keeps the
  original startup card. Put short actionable Markdown guidance (normally one
  sentence, without repeating card settings or internal IDs) in the launch input
  JSON message field; guidance and card form one Agent reply. End this source turn
  without send, another reply, polling or waiting for clicks. Preserve message
  on retries; confirmation and results stay in the original card. Preserve the same launch ID/input after card completion
  or uncertainty. Missing readiness is a blocker; an empty repository must not be
  initialized without an authorized baseline.
  On dispatch_enabled, send the exact returned room_link immediately and end the
  source turn. Do not truncate output, sleep, poll or wait for workers. A known
  not_applied with all effects not_started needs only an accurate blocker report.
  Built-in roles require no team template; existing custom teams remain optional.
  Read launch-status for an existing result or explicit lifecycle inquiry; it
  never starts/resumes execution or performs fresh platform checks. Multiple
  targets require clarification. Another start after cancellation/end/deletion
  requires a new explicit human request; a new ID cannot bypass the old result.
  After startup, use the linked Room's Tasks and Collaboration views for saved
  progress, questions and controls. The Lead independently verifies lead_review
  subtasks and final integration in either mode, and handles meaningful blockers.
  Lead attention input is brief facts plus source_seq. Explain only still-required
  human actions with one mention and send --reply-to SOURCE_SEQ, grouping related
  requests. Only authorization needs inline human buttons; other handling uses
  the task link. Routine waits/recoverable failures stay in saved views; do not
  repeat requests or ask for another continue. Service-owned original-merge
  observation grants Agents no operator controls or native replay.
  Automatic ordinary subtasks retain exact-commit author_checks and backend
  merge/result fact checks without claiming independent acceptance. Card results, technical acceptance and human
  answers do not enable tools or grant merge/deployment authority. Ask only for
  concrete missing business decisions; the selected member's platform settings
  resolve a disabled tool.
  For a lifecycle inquiry, use launch-status with the original launch ID or start
  sequence; queries do not resume execution. A new explicit instruction from the
  original author may end or delete the exact linked Room: read end --help or
  delete --help for the full target and original receipt/retry rules. A question
  about capability is read-only. Pending is not ended/deleted; only end.done plus
  responsibility_settled confirms ending, and deletion.deleted plus deleted_at
  confirms deletion. End retains history; deletion preserves remote objects and
  external Workspaces. Never infer deletion from absence or send a removed Room
  link. Unknown native outcomes remain with the original operator.
  Agent execution syntax belongs to each collaboration COMMAND --help; the
  product's normal entry remains the conversation and linked Room views.
- **Platform setup:** for a current-member platform notification total switch,
  read `"$TEAMX_CLI" platforms skill --topic notifications` directly; for an
  account/group/project/repository selection card or its asynchronous result, read
  `"$TEAMX_CLI" platforms skill --topic selection`. No index/full read is needed
  first. Member tool switches, initial setup and grants use
  `"$TEAMX_CLI" platforms skill --topic tools`. For a known provider, connection, authorization and source customization use
  `"$TEAMX_CLI" platforms skill --provider PROVIDER --topic configuration`.
  If the provider is unknown, use `"$TEAMX_CLI" platforms skill` for available provider routes. Plain onboarding reuses an available account and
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
rules. The default assistant is initialized once. A new built-in assistant is
ready to chat when its private conversation first opens. Opening or switching a page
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


For a new launch, omit subtask_merge_mode unless the human explicitly chooses a mode. Never infer lead_review from earlier launches or the mandatory final Lead verification.
New code collaboration defaults to subtask_merge_mode=auto with mandatory
Review and backend integration into the dedicated Epic branch. Honor an explicit
human choice of lead_review; saved cards and policies retain their original mode.
Reuse checks run during development while delivered content, dependencies and test
conditions remain unchanged. Committing unchanged tested content does not require
another run; execute only missing or invalidated task-relevant checks and report
their actual results against the delivered commit. Both modes use the same
complete-workflow capability and authorization checks.
For auto subtasks, the Room backend owns handoff, merge
and exact-result completion after formal delivery; do not send routine requests
for Lead acceptance. On the normal auto path wait for the final integration worker's formal
delivery before independent tests; do not test ordinary leaf heads, leaf merge
results or the Epic baseline, including combined baseline checks. Final checks
bind only that delivered candidate and its actual merge result. End the turn to
await a TeamX delivery event. Both modes retain final independent integration verification; final-target merge waits for the
original human by default. The human can separately authorize automatic final
merge for this target on the startup card. Never infer that grant from automatic
subtask merge. Follow the saved authorization and next action. The collaboration Room's
final authorization card saves that target grant and wakes the Lead automatically;
no separate continue message is required. Native approval stays on the platform;
viewing or reading a card and ordinary agreement grant no permission. The original startup card displays and collects the selected mode; do not repeat
its summary or confirmation in a separate message.
Published branches, accepted author
code, merged code and completed tasks are separate stages. The linked Room shows
the actual progress and original blocker; do not bypass missing capabilities by
changing delivery scope or accounts. No deployment is included. Agent syntax and
recovery belong to collaboration COMMAND --help and the selected tool's
managed-code topic when available. Follow saved next/guidance after author acceptance: managed
merge precedes independent exact-result checks and acceptance. After either
ready_for_review or result acceptance leave service-owned steps to the backend.
End the turn without polling or calling finish. On the Assignment event follow
current guidance.action and reuse only valid handoff_evidence checks.
Only for Lead-owned handoff use finish action=submit. Handoff needs
no final-target permission. ready_for_review only
authorizes handoff; strict subtasks and final integration still need an actual
accepted author conclusion after handoff. Save that conclusion before waiting for
the final authorization card, which requires it and author settlement. Native draft, checks
and proven approval deficits remain separate; unknown or stale readiness does
not identify a human approver.
Raw approved=false or optional pending/failed checks alone do not require human
approval. Use classified code_review_observation.gates and next/guidance; when
managed merge is next and the target grant exists, invoke that entry for fresh
native checks rather than inventing a further approval requirement.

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
