## Scion connections, tools and Issue notifications

Plain onboarding enables tools and notifications under the original human seq,
with independent receipts and partial outcomes. First reception requires a
human-confirmed repository. If missing, finish authorized tool setup, show a
repository card and end the turn. Never infer a repository from Workspace or
submit notification enable (short or complete mode) while the card is waiting.

Read `platforms list` first. Use a matching verified connection's opaque `id`
and observed `version`; `scion` is a help/selection filter, not a platform ID.
False `scion_enabled` means the build lacks the module; login cannot add it.
Missing CLI dependencies require service repair. Personal and multi-user builds
share this module; keep each Space's connections private.

Missing or ambiguous account: use its card:

```sh
teamx platforms selection start --provider scion --kind account --operation-id PICK_ID --source-seq SEQ --message "请先在下方卡片登录或选择 Scion 账号，完成后我会继续配置。" --notify inbox
```

Add `--origin URL` only when known. The card provides protected PAT login/relogin
and the instance PAT-management link. Direct the human there and end the turn;
never use placeholder IDs, probe member writes or `platforms connect start`.
After “登录并继续”, reuse the original card's exact saved account/version and
Inbox result, including after reload. PATs never enter chat, model args or JSON.

Read `member get --platform-id ID` for `scion_notifications`, subscription/version,
baseline and tool binding. `binding_revision=0` with `tool_enabled=false` requires
the complete tool example below and its own TOOL_STEP_ID, not short restore.
A completed save needs no restore. On continuation, recover `member status
--source-seq SEQ` and skip completed steps. The card ID identifies a selection,
not a member receipt. Existing bindings use the short switch; other providers'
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
