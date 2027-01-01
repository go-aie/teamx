## Scion connections, tools and Issue notifications

For tools alone, skip the repository card and notifications. When notifications
are also requested, use independent receipts under the original human seq.
First reception requires a
human-confirmed repository. If missing, finish authorized tool setup and show a
repository card. Once that card and its Inbox subscription are confirmed,
acknowledge the reconciled account result before ending this turn. The repository
choice continues independently. Never infer a repository from Workspace or
enable notifications while the card is waiting.

On resumption recover the original connect, selection and member receipts first.
Match `platforms list` by instance and native account. A failed read is inconclusive.
Stop if Scion is unavailable or disabled. Missing CLI dependencies need service repair.
Keep each Space's connections private. Explicit limits override onboarding defaults.

- Reuse one matching `connected=true` account by exact opaque ID and observed
  version. If a connection receipt is explicitly required, add the observed
  `--platform-id ID --platform-version V` and name to the start example.
- For several valid matches or an explicit choice, use the account picker below.
  Selection alone authorizes no login or settings changes. For an invalid target,
  confirm the intended account and use the same picker's re-login and impact
  confirmation. Never replace it with a new ID or guess among candidates.
- With no matching record or an explicit request for a separate connection,
  use `connect start`. Only add `--origin URL` for a known canonical HTTPS
  instance. The human fills any missing instance and PAT in the card.

```sh
teamx platforms connect start --provider scion --name Scion --operation-id OP_ID --source-seq SEQ --message "请在下方卡片登录 Scion，完成后我会继续配置。" --notify inbox
teamx platforms selection start --provider scion --kind account --operation-id PICK_ID --source-seq SEQ --message "请在下方卡片确认 Scion 账号。" --notify inbox
```

Use at most one account card per original request. Keep PATs out of chat, model arguments and drafts. Confirm
the card and subscription, then end the turn without polling. Recover via
`platforms connect status --source-seq SEQ` or the original operation ID.
For an earlier account card use `platforms selection status --source-seq SEQ`;
check the exact saved ID/version and original intent before continuing.
Never switch flows or IDs to retry. Completed connect proves only the account.
After checking current intent and actual receipts, acknowledge
`platforms/connect/OP_ID` with `platforms connect acknowledge --operation-id OP_ID
--result-version V` using its own `result_version`. Confirm `handled_version`.
For account-only requests report the connection and stop. A later
`selection acknowledge` covers only that selection.

Read `member get --platform-id ID` for `scion_notifications`, subscription/version,
baseline and tool binding. `binding_revision=0` with `tool_enabled=false` requires
the complete tool example below and its own TOOL_STEP_ID, not short restore.
A completed save needs no restore. On continuation, recover `member status
--source-seq SEQ` and skip completed steps. Each member step has its own receipt. Existing bindings use the short switch; other providers'
action flags do not apply. Saved grants do not prove a native call succeeded.

Repository cards filter names/descriptions and organization/repository prefixes;
truncated candidates are incomplete. Use verified `draft.repository.name` and
`created_at_ms` only for the requested configuration. For confirmed cards prefer
`--scion-from-selection` below. Run `platforms member notifications --provider
scion --help` alone for syntax, never on an unfilled template.

Use the final 32-character ID from `platforms/selection/PICK_ID`, immutable
`result_version` (not draft `version`), original human seq and exact observed
notification version (`0` only when absent). The CLI derives the account,
repository and stable operation ID; do not add platform IDs/versions, operation
ID or `--scion-repository`. Enabled, Issue type, interval and reception-start
flags keep their normal meaning. This converts to the original repository patch,
not a new server-side selection binding. Without a card, use the complete
repository example with the verified account, observed versions and stable ID.

A repository card is a partial choice, not a complete native config. Never add
legacy `--selection-operation-id` or `--selection-result-version`. Retry with the
same ID, observation and options. On uncertainty query `member status
--source-seq SEQ` or the deterministic operation ID reported in errors/receipts;
never refresh versions or change start/options to force a retry. A prior full
save conflicts with its original receipt ID rather than writing again.
`invalid_combination` / `not_applied` means rejected parameters and no save:
correct them with the same observation. Timeout, unknown or partial instead
requires original status/settings inspection before writing. Card acknowledgment
does not enable notifications or tools.

Omit start for now, or use `--scion-backfill-seconds 86400` for the last day;
never both. “Today” means midnight in the human's timezone with explicit RFC3339
offset/UTC. Only Issue creations still open when polled are supported, subject
to retention; Review/comments are not. Delivery uses the member's private Inbox
without tools or Workspace.

Repository, types and reception start freeze on first save. Interval edits use
complete observed mode, `--scion-interval-seconds 3..3600` (default 10 seconds),
and preserve omitted fields. The short notification switch preserves existing
start/progress. First enable without a repository returns “请选择仓库” and saves
no subscription. Do not start a polling shell; formal input reading is separate.
