## Scion connections, tools and Issue notifications

Plain Scion onboarding enables tools and notifications under the same original
human seq, with independent receipts and partial outcomes. First reception needs
an explicit repository: if missing, finish authorized tool setup and show a
repository card; never infer it from Workspace or report notification success.
When the repository is missing or the requested card is waiting, do not submit
any notification enable command (short switch or complete mode). Finish the
independent tool setup and create the card, then end the turn. Configure
notifications only after the human has confirmed that repository.

Read `platforms list` before any member command. Use the matching verified
connection row's opaque `id` and observed `version`; the provider name `scion`
is only a help/selection filter, never a `--platform-id`. Inspect `scion_enabled`. False means the
platform module is absent from this build; login/retry cannot add it. Personal
and multi-user deployments use the same platform module. Missing CLI dependencies
need service installation repair. Keep the current Space's connections isolated.

When the account is missing or ambiguous, use its account card:

```sh
teamx platforms selection start --provider scion --kind account --operation-id PICK_ID --source-seq SEQ --message "请先在下方卡片登录或选择 Scion 账号，完成后我会继续配置。" --notify inbox
```

Add `--origin URL` only when known. Empty/invalid account candidates expose the
protected PAT login/relogin control and instance PAT-management link. Direct the
human there, then end the turn; never use placeholder IDs or probe member writes.
Do not use `platforms connect start` for Scion. The human confirms “登录并继续”;
resume from the original selection's exact saved account/version and Inbox result.
After reload/interruption reuse that card and inspect the result before further
login. PATs must never enter chat, model arguments or member JSON.

Read `member get --platform-id ID` for `scion_notifications`, subscription/version,
baseline and tool binding. No saved binding (`binding_revision=0`, `tool_enabled=false`)
means initial setup: use the complete tool example below with an independent
TOOL_STEP_ID, not the short restore. A completed tool save needs no second restore.
On card continuation, recover `member status --source-seq SEQ` and skip completed
steps; the original card ID belongs to selection queries, not a member receipt.
Existing saved bindings use the short switch. Other providers' action flags do not apply. Saved tool configuration does
not prove a native call succeeded.

For a missing repository or requested picker, use the selection workflow.
The card filters names/descriptions and supports organization/repository prefixes;
truncation means incomplete candidates. Use verified `draft.repository.name` and
`created_at_ms`. Only a configuration request permits using that name to save:

For a confirmed repository card, prefer the `--scion-from-selection` example
included below and in `platforms member notifications --provider scion --help`.
For syntax help, run that help command by itself; do not append `--help` to a
template containing placeholders. Replace every example placeholder with its
verified value before submitting a configuration command.
Use the final 32-character ID from a `platforms/selection/PICK_ID` reference,
the immutable `result_version` (not draft `version`), the original human seq,
and the exact notification version observed with `member get` (explicit `0`
only when absent). The CLI reads that result and derives the account, repository
and stable operation ID. Do not add platform IDs/versions, an operation ID or
`--scion-repository`. Optional enabled, Issue type, interval and reception-start
flags retain their ordinary meaning. This is a CLI conversion to the original
repository patch; it does not add a server-side selection binding.

Without a card, use the complete repository example below with explicit account,
observed versions, repository and a stable notification step ID.

Use the exact observed notification version (explicit `0` only when absent).
The repository card provides a partial choice, not a complete native notification
config. Do not add `--selection-operation-id` or `--selection-result-version` to
this command; those legacy flags bind complete native configs only. Keep the
original human seq; retry a card command with the same ID, observation and options.
Its deterministic member operation ID is reported in errors and saved receipts;
query `member status --source-seq SEQ` or that original operation ID on uncertain
outcomes. Do not refresh versions or change start/options to force a retry.
An older full-command save under the same source produces an explicit conflict
with its original receipt ID, rather than a second write. `invalid_combination` /
`not_applied` reports a rejected parameter combination with no configuration saved,
not a Scion outage. Correct the command using the same observation; a timeout or
unknown/partial result instead requires the original member status and settings
before further writes. Acknowledging the card does not enable notifications/tools.

Omit start for now, or use `--scion-backfill-seconds 86400` for the last day;
never supply both. Interpret “today” as midnight in the user's timezone with an
explicit RFC3339 offset/UTC. Only Issue creations still open when polled are
covered; Review/comments are unsupported and retention can narrow history.
Notifications use the member's private Inbox without tools or Workspace.

Repository, types and reception start are fixed after first save. Interval edits
use complete observed mode with `--scion-interval-seconds 3..3600` (default 10 seconds),
preserving omitted fields. Existing reception uses the short notification switch,
retaining start/progress. First pure enable without a repository returns
“请选择仓库” without creating a subscription. Do not start a polling shell;
formal input reading is separate from configuration.
