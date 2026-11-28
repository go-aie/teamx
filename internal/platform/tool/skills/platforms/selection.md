## Selection cards and results

Use this workflow for account, Feishu group, GitLab project or Scion repository
cards and `platforms/selection/PICK_ID` results. A card-only request authorizes a
choice, not account/tool/notification configuration.

### Create or recover the card

Keep the original human SEQ. Reuse a known matching selection; when its ID is
missing, recover before starting:

```sh
teamx platforms selection status --source-seq SEQ
```

Only `operation_not_found` establishes absence; failed/partial reads do not. Each
new selection step uses its own stable 32-character hexadecimal PICK_ID. Groups,
projects and repositories require exact verified account ID/version from retained
context or platforms list. Every start includes
`--operation-id PICK_ID --source-seq SEQ --message "GUIDANCE" --notify inbox`.
Write concise Markdown explaining this step and what happens next; the operation
saves and displays it above the card. Never include credentials or live authorization
URLs. Keep the text unchanged when retrying the same ID:

| Choice | Fields after `platforms selection start` |
| --- | --- |
| Feishu account/new connection name | `--provider lark --kind account --name NAME` (name may be empty) |
| Feishu groups | `--provider lark --kind groups --platform-id ID --platform-version V [--query NAME]` |
| GitLab verified account on one instance | `--provider gitlab --kind account --origin URL` |
| GitLab projects | `--provider gitlab --kind projects --platform-id ID --platform-version V [--query NAME]` |
| Scion verified accounts | `--provider scion --kind account [--origin URL]` |
| Scion repositories | `--provider scion --kind repositories --platform-id ID --platform-version V [--query NAME]` |

For example:

```sh
teamx platforms selection start --provider scion --kind repositories --platform-id ID --platform-version V --operation-id PICK_ID --source-seq SEQ --message "请选择要关注的 Scion 仓库，确认后我会继续配置通知。" --notify inbox
```

Let the component search, paginate and retain choices. Scion keyword filtering is
bounded; organization/repository prefixes narrow its native query and truncation
means incomplete candidates. Do not enumerate candidates first, check sending
grants or substitute text/pasted IDs for a requested card. Unambiguous explicit
values need no card unless the human requested one.

GitLab account cards select verified accounts; empty candidates use the complete
platforms connection guide. Scion missing/invalid accounts use the card's protected
PAT login/relogin control; the human confirms “登录并继续”. Never put PATs in chat,
model arguments or selection drafts. Recover that same card/result after reload
before further login. If platforms list says `scion_enabled=false`, stop and explain
deployment unavailability; do not offer login. Other missing connections use the
complete `platforms skill`, reusing it if already available.

Each operation appears as one reply from the original Agent: saved guidance above
the card controls; completed/cancelled/expired cards show read-only results.
Only the original human submits; natural-language choices may edit a draft but
do not replace human confirmation. Verify creation and `continuation.mode=inbox`,
end the turn without waiting for clicks. Do not send a second message repeating
the guidance or announcing the card. No extra notify, draft update or polling is
needed. Completed cards collapse to their saved choice; expand for read-only details. Settings and authorization returns reconcile
the same original operation before further work. Closing or reopening settings
does not cancel or create another operation.

### Read the submitted result and continue

On an event, read its original selection rather than creating another card or
using the event sequence as human authority:

```sh
teamx platforms selection status --operation-id PICK_ID
```

Recover the original human request, latest intent and follow-on receipts. Verify
returned submitted values: account `draft.platform_id/platform_version` and identity;
groups `draft.chat_ids` and verified chats; project `draft.project_id/project_path`
and optional events filter; repository `draft.repository.name/created_at_ms`.

| Original request | Next step |
| --- | --- |
| Card/choice only | Do not read member configuration, start a connection or change notifications/tools. Verify the selected value, acknowledge and report the choice. |
| Choice plus explicit configuration | Read the complete platforms skill only if missing. Its source-edit workflow is required before deriving notification fields; a total-switch topic or CLI flag help does not provide that workflow. Verify current account/member settings and original step receipts; preserve observed versions and newer intent. Apply only missing requested work with its own ID and original source; then acknowledge and report actual outcomes. |

An Agent offer, earlier enable request or unchecked card items do not authorize a
new source, removal or scope replacement. Full settings may already satisfy the
requested save; verify it before skipping. A member save needs no acknowledge.
A completed selection does not prove account connection or tool/notification setup.

Scion `draft.workspace` is a human-only “同时设为工作仓库” choice; never change it
through Agent draft updates. Continue authorized setup normally and report actual
`workspace.status` separately. Pending initialization is not completed cloning;
workspace failure retains notifications and has its own human retry entry.

### Acknowledge, recover or edit

After reconciling the result and authorized follow-on work:

```sh
teamx platforms selection acknowledge --operation-id PICK_ID --result-version RESULT_VERSION
```

Use the exact stable completion `result_version`, not editable draft `version`.
Confirm `continuation.handled_version`; skip handled steps and duplicate feedback.
After interruption inspect history/receipts to finish missing work, including an
unsent report. Inbox delivery, consumption and status do not acknowledge results.
A connection that opened this card has its own result: acknowledge that connection
before ending; the selection continues independently. `platforms/connect/ID`
events use the complete guide's connection recovery, never selection status.

Unknown starts/submissions stay under the original ID/source; never create a
replacement to bypass uncertainty. Same ID/input recovers its receipt; changed
input conflicts. On stale account/draft versions, inspect and reconcile without
automatically refreshing observations or switching accounts. Explain actual
`continuation.state/blocked_reason`; subscription alone cannot promise a wake-up.

Only explicit human intent permits cancellation or draft editing. Use
`selection cancel --operation-id PICK_ID --version DRAFT_VERSION` to cancel;
applied effects remain and late callbacks cannot revive cancelled intent. Drafts
expire after 24 hours; a terminal failed/expired card needs a new human request
before a new selection. Submitted values are immutable. `selection update --help` gives fields:
updates replace the complete draft under its observed version, preserve unchanged
choices and never submit/apply settings. `selection notify --operation-id PICK_ID
--mode inbox|none` changes only delivery; late subscription uses the same stable
event and none cannot retract queued events.
