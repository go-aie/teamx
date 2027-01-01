# Connect platforms and configure member tools or notifications

For human requests to connect a selected platform or configure this member's tools
and notifications; no prior connection/binding is needed. Read the known task
directly: `platforms skill --topic notifications|tools|selection` (one topic).
For a known provider, `platforms skill --provider PROVIDER --topic configuration`
includes connection, source edits, tools, selection and shared authority/recovery.
Reuse available guidance; no index/full-guide read is required. Unfiltered setup contains shared workflows and routes to selected providers; read the exact provider procedure before configuring. Interface help: `"$TEAMX_CLI" skill usage`.

Use `"$TEAMX_CLI"` for `teamx` examples; replace placeholders with verified values.
Connect/selection return JSON; selection has no `--json`. Other commands follow
their own `--help`. Provider filtering exists only in `platforms skill` and
member `--help`, never `platforms list`; match its rows by provider. Use settings
for unsupported operations.

## Choose the operation

A request to look something up uses existing tools. If access is missing, name
the missing permission and the shortest setup route. Never infer setup from a
query, page visit or selection card. In a shared Room act only for yourself.
Clarify an ambiguous member before any change.

For explicit setup, follow this member's scope above. Explicit limits such as
“只连接账号”, “不要通知” or “仅工具” take precedence. Skip unrequested steps.

1. Reuse an unambiguous verified account; use the platform's connection/account
   flow only for missing access or a real choice. For new accounts,
   `platforms list` reports `providers[].account_setup`. Follow the provider
   configuration guide for `connect` (`platforms connect start`). Only
   `connected=true` indicates a usable account. A failed list is inconclusive.
2. When notifications are in scope, use the total switch for an entire
   subscription, preserving saved ranges, filters and start. First reception
   follows provider prerequisites. For a specific group or project use
   source/tool customization with observed versions. Resolve ambiguous targets
   first. Stop only the requested subscription in this conversation.
3. For tools, use the short switch for a known saved binding. If unsure, read `member get`. When `binding_revision=0` and tools
   have never been enabled, use complete tool setup with `--binding-revision 0`.
   Restore only saved grants. A replaced account or missing grants require separate authorization.
4. Complete only the requested steps, then acknowledge any connection/selection
   result. Publish one concise outcome through `send`, naming your member,
   account and actual notification/tool outcomes, including partial success.
   Ordinary final output is private; omit internal IDs unless needed for recovery.
   Quote `send --text` literally: backticks in double quotes execute commands.
   After a committed send, never change its content and retry the same ID.

Connection, subscription, tool binding and reminder rules are separate results;
none proves event reception, reminder delivery or authority for business writes.
Partial success has no combined rollback; report each actual outcome.

## Connection lifecycle

Connections, selections and complete member edits use distinct 32-character hex
operation IDs and the original human seq. Selection convenience commands derive
IDs/account: omit `--operation-id`, `--platform-id`, `--platform-version`.
`member status` accepts operation ID OR source seq, never both. Repeated identical
ID/input recovers its receipt; changed input conflicts. Recover the
original connection ID, or `connect status --source-seq SEQ`, before starting a
replacement. Failed/partial reads do not establish absence. Newer human intent
must be checked before continuing any asynchronous result.

Start human interactions with `--message "GUIDANCE" --notify inbox`. Use concise
Markdown explaining this step and its next action; it is saved with the operation
and displayed above its card as one Agent reply. Keep the text unchanged on retries;
never include credentials or live authorization URLs. Confirm the creation receipt
and result subscription, then end the turn without a separate `send` announcing
the card or repeating its guidance. Completed cards collapse to a saved result with read-only details;
that summary proves only its own connection or selection step. Do not poll for
clicks or keep a turn alive. `connect wait` is allowed at most once per
turn for explicit brief waiting or bounded recovery/diagnosis. Closing settings,
pending status or CLI interruption does not cancel work. Authorization links and
QR codes stay in the secure component, never chat history or files.

| Connection result | Next step |
| --- | --- |
| Completed | Require `status=completed` and `connection.status=connected`; application setup/authorization alone is not a saved connection. Verify current access/settings before dependent writes and finish only missing authorized steps. |
| Reconciled result | Call `connect acknowledge --operation-id ID --result-version V` for that exact completion version before reporting once. If `continuation.handled_version` covers it, skip handled work and duplicate feedback; consume late events normally. After interruption, inspect history/step receipts for missing work or an unsent report. |
| Timeout, unknown or conflict | Inspect the original receipt and authoritative settings. Never replace ID/source, silently refresh an observed version or replay uncertain work. A missing record after timeout does not prove non-application; use settings for explicit recovery. |
| Blocked continuation | Explain actual `continuation.state` and `blocked_reason`; subscription does not guarantee immediate wake-up. A failed Agent turn uses ordinary recovery, not event replay. |

Cancel only on explicit human intent with `connect cancel --operation-id ID`.
Applied effects remain; late callbacks cannot revive cancelled intent. After
restart inspect saved effects before recovering expired OAuth. Use
`connect notify --operation-id ID --mode inbox|none` only to change delivery;
late subscription uses the same stable event and none cannot retract queued ones.
Delivery, consumption, acknowledgment and business completion are independent.
Selection and member operations have their own complete recovery sections below.

Explicit code-policy collaboration has separate task/repository/review bindings. Normal startup uses `collaboration launch --help` directly; `plan` is only an explicitly requested read-only preview or diagnosis. Built-in tasks always require the original human’s startup card and a confirmed repository. Platform launches default to the original human's startup card; only an explicit request to start immediately permits `start_immediately=true`. Account selection does not confirm startup. The backend checks native target protection, safe completion and launch capabilities; account setup cannot supply missing capabilities. Follow the selected provider Skill for claim maintenance, review responsibility and exact-target publication/merge credentials. Lost close success evidence stays unknown for operator inspection; never replay close, reacquire or force dependency completion.
