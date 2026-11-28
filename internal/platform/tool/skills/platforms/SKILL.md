# Connect platforms and configure member tools or notifications

Use this guide for human requests to connect Feishu/GitLab/Scion or configure
this member's notifications and tools. It needs no prior platform connection or
tool binding. Read the known task directly: `platforms skill --topic notifications` for notification
total switches, `platforms skill --topic tools` for member tool settings, or
`platforms skill --topic selection` for cards and their results. Each topic is
self-contained; no index or full-guide read is needed first. Reuse guidance already
available; reading the complete guide supplies all three workflows. Interface questions use `"$TEAMX_CLI" skill usage`.

Every `teamx` example means `"$TEAMX_CLI"`; replace placeholders with verified
values. Connect/selection commands already return JSON. Use the relevant
subcommand's `--help` for field details and settings for unsupported operations.

## Choose the operation

A plain request to connect, enable or use a platform means make it usable for this
member: reuse/connect the account and enable both notifications and tools,
including previously disabled switches. Explain the scope briefly and proceed
without another enable question. Explicit limits such as “只连接账号”, “不要通知”
or “仅工具” take precedence. Opening or refreshing a conversation/settings page
is not a setup request. A requested selection card alone changes no settings.

For combined onboarding:

1. Reuse an unambiguous verified account; use the platform's connection/account
   flow only for missing access or a real choice.
2. Enable notifications through the total switch, preserving saved ranges,
   filters and start. First Feishu reception uses personnel private chats and
   group @me/@all; GitLab uses personal to-dos with project activity off. Both start now.
   Explicit source requests use source/tool customization with observed versions.
   Scion first reception requires an explicit repository; follow its section.
3. Read `member get` for the tool binding. When `binding_revision=0` and tools
   have never been enabled, use complete tool setup with `--binding-revision 0`.
   Otherwise use the short tool switch, preserving saved grants.
4. Complete only the requested steps, then acknowledge any connection/selection
   result. Publish one concise outcome through `send`, naming your member,
   account and actual notification/tool outcomes, including partial success.
   Ordinary final output is private; omit internal IDs unless needed for recovery.

Connection, subscription, tool binding and reminder rules are separate results;
none proves event reception, reminder delivery or authority for business writes.
Partial success has no combined rollback; report each actual outcome.

## Connection lifecycle

Each connection, selection and complex member step uses its own stable
32-character hexadecimal operation ID and the original human source seq. Repeated
identical ID/input recovers its receipt; changed input conflicts. Recover the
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
