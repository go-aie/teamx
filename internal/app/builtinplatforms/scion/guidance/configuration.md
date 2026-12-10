## Scion connections, tools and Issue notifications

Plain Scion onboarding enables tools and notifications under the same original
human seq, with independent receipts and partial outcomes. First reception needs
an explicit repository: if missing, finish authorized tool setup and show a
repository card; never infer it from Workspace or report notification success.

Read `platforms list` for verified accounts and `scion_enabled`. False means the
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
baseline and tool binding. Initial tools use complete setup; existing bindings use
the short switch. Other providers' action flags do not apply. Saved tool configuration does
not prove a native call succeeded.

For a missing repository or requested picker, use the selection workflow.
The card filters names/descriptions and supports organization/repository prefixes;
truncation means incomplete candidates. Use verified `draft.repository.name` and
`created_at_ms`. Only a configuration request permits using that name to save:

```sh
teamx platforms member notifications --platform-id ID --platform-version V --notification-version 0 --operation-id NOTIFICATION_STEP_ID --source-seq SEQ --enabled true --scion-repository OWNER/REPO --scion-object-type issue --scion-backfill-start RFC3339
```

Use the exact observed notification version (explicit `0` only when absent).
The repository card provides a partial choice, not a complete native notification
config. Do not add `--selection-operation-id` or `--selection-result-version` to
this command; those legacy flags bind complete native configs only. Keep the
original human seq and stable notification step ID. `invalid_combination` /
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
