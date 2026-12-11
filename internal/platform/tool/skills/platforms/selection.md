## Selection cards and results

Selection commands return JSON; no `--json`. Read `platforms/selection/PICK_ID`
with `platforms selection status --operation-id PICK_ID`, never `get` or `--id`.

Use this workflow for account, group, project or repository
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

Let the component search, paginate and retain choices; do not enumerate candidates
first, check sending grants or substitute pasted IDs for a requested card.
Unambiguous explicit values need no card unless the human requested one.
Missing connections use the selected provider's setup instructions in the complete
`platforms skill`; never collect secrets in chat. Reuse guidance already present.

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
| Choice plus explicit configuration | Read the provider configuration guidance only if missing: platforms skill --provider PROVIDER --topic configuration. Reuse an already read workflow. Its source-edit workflow is required before deriving notification fields; a total-switch topic or CLI flag help does not provide that workflow. Verify current account/member settings and original step receipts; preserve observed versions and newer intent. Apply only missing requested work with its own ID and original source; then acknowledge and report actual outcomes. |

An Agent offer, earlier enable request or unchecked card items do not authorize a
new source, removal or scope replacement. Full settings may already satisfy the
requested save; verify it before skipping. A member save needs no acknowledge.
A completed selection does not prove account connection or tool/notification setup.
The legacy member `--selection-operation-id` / `--selection-result-version` flags
apply only to complete native notification configs, not account, repository,
group or project choices. Follow the provider's existing source-edit
workflow for those partial results, including its available CLI convenience;
never combine the binding flags with patches
or `--enabled`. Acknowledgement below does not save configuration.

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
events use the provider configuration guide's connection recovery, never selection status.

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
