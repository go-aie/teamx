## Feishu connection and repair

Reuse a verified connection with its ID/version/name, or start one:

```sh
teamx platforms connect start --provider lark --name NAME --operation-id ID --source-seq SEQ --message "请在下方卡片完成账号连接，完成后我会按你的要求继续设置。" --notify inbox
```

For reuse, add `--platform-id ID --platform-version V`. Follow the original
component through application setup/user authorization. A CLI-only client may
observe a live `interaction.authorization_url` without persisting it. New login
requests the application's supported TeamX permission set, including search/send
dependencies. OAuth permissions, member grants and business authority are separate.
Reuse may briefly remain running during its bounded capability check.

For an explicitly requested repair of an existing account:

```sh
teamx platforms connect authorize --platform-id ID --platform-version V --operation-id AUTH_ID --source-seq SEQ --message "请通过下方卡片补全飞书授权，完成后我会核对原有配置。" --notify inbox
```

This preserves the account/application, name, tool entry, notification scope and
grants. Recover by `connect status --source-seq SEQ --intent authorize --platform-id
ID`; plain source lookup means connect. Use the original “补全授权” component and
shared continuation/acknowledgment rules. One source can have one connect and one
authorize per exact account, not duplicate operations for the same intent/target.

Use member get/tools list readiness and its indicated repair. Capabilities are
observations valid for 60 seconds. Unchecked is not ready.

| Repair reason | Action under explicit repair/enable intent |
| --- | --- |
| `authorize_user` | Authorize the exact existing account above. |
| `configure_application` | Direct the human to the returned official application settings link. |
| `verify_self` | Explicitly repair that member's already granted self action with `member tool --enabled true --action message.send_self`. |
| `enable_member_tool` | Enable this member's tool. |
| `revalidate_account` / `retry_check` | Check/refresh the original connection in settings. |

An unsupported host cannot send; repeated login/tool switches do not fix it.
`image.upload` is optional resource readiness, not a member action: never pass it
as `--action` or let its absence block text tools. Repair image permission only
when requested. Image sends additionally require a resolved action whose
`input_schema` declares images. Same-account OAuth restores only enabled,
credential-paused subscriptions, retaining progress/backlog; other members'
grants stay unchanged and their stale self proof needs their own explicit repair.
Completed partial configurations require new human repair intent.

## Feishu notification changes

For “让 Bob 在这里监听产品群”, only Bob sets up reception in this Room's
Inbox. Resolve the account and group first, using a picker only for a necessary
choice. Do not add private chats or enable tools implicitly.

For a source/range/filter request, recover original member steps and read member
get. Use exact account/platform versions and the observed notification version;
submit all requested group/private changes in one operation. No reconnect, tool
enable, editing draft or redundant confirmation is needed. Use settings for
polling interval changes, visual bulk editing or recovery; no Workspace is needed.

The unqualified “只接收这个群” / “只通知这个群” means exclusive reception overall,
including `--private-enabled false`; it is not an omitted private-setting choice.
“群只接收这个群，其他设置保留” changes only the group branch and preserves private
reception. Preserve the existing message mode and start in both cases.

| Requested change | Flags on `platforms member notifications` |
| --- | --- |
| Add / remove followed groups | Repeat `--add-chat-id ID` / `--remove-chat-id ID` |
| Replace the group range | `--group-scope specified` and repeat `--group-chat-id ID` |
| “只接收这个群” / “只通知这个群” | `--group-scope specified --group-chat-id ID --private-enabled false` |
| “群只接收这个群，其他设置保留” | `--group-scope specified --group-chat-id ID`; omit unrelated switches |
| Clear the specified group list | A single `--group-chat-id ''` |
| All groups | `--group-scope all` |
| Group reception switch | `--group-enabled true\|false` |
| Only @me | `--group-message-mode mentions --group-at-me true --group-at-all false` |
| Only @all | `--group-message-mode mentions --group-at-me false --group-at-all true` |
| All messages in selected groups | `--group-message-mode all` |
| Private reception switch | `--private-enabled true\|false` |
| All accessible personnel chats | `--private-scope all`; add `--private-enabled true` when enabling |
| Replace specified personnel chats | `--private-scope specified` and repeat `--private-chat-id CHAT_ID` |
| Clear the specified private list | A single `--private-chat-id ''` |

Confirmed group cards can use the add example below: `--lark-from-selection`
requires exact result/source/notification versions and explicit
`--lark-selection-mode add|replace`. `add` preserves unselected groups; `replace`
requires human intent and the complete list across pages. Clarify unclear intent.
For exclusive reception overall, also use `--private-enabled false`.

Account/version, groups, explicit card message mode and operation ID are derived;
do not override them or mix binding/range flags. Omitted card mode preserves saved
conditions. Optional `--enabled`, `--group-enabled`, `--group-at-me`,
`--group-at-all`, `--private-enabled` follow the rules below; replacement alone
keeps paused groups paused. Other edits use the complete command. Preserve retry
options/observations and inspect original receipts on unknown results; acknowledge
separately. Run help separately and replace placeholders before submitting.

Complete and confirmed-card examples appear below and in
`platforms member notifications --provider lark --help`.

Complete edits require platform ID/version and operation ID; confirmed-card commands
must OMIT `--platform-id`, `--platform-version` and `--operation-id`. Both require
original source seq and observed `--notification-version N` (0 means absent).
Query `member status` with operation ID OR source seq, never both. Add/remove and
replacement are mutually exclusive; never add and remove the same ID. Switching
all to specified requires explicit scope and the complete intended list, including
choices outside the current page. Unchecked card items never remove subscriptions.
Browser edits are local until human submission; do not claim to read unsaved fields
or invent a draft-save command. A late old selection cannot override newer intent.

Scope/filter flags alone do not enable reception. Add `--group-enabled true` or
`--private-enabled true` when requested. Explicit branch enable resumes the total
switch unless `--enabled false` is supplied; follow the shared source-choice rule
before awakening another dormant branch. Adding groups enables reception and
preserves the saved mode/start; a new subscription receives selected groups only,
with mode all, from save time. An existing all-group scope requires an explicit
complete replacement rather than add. Disabling a branch retains its selection;
clearing/removing its last specified chat disables it, and closes total reception
if no branch remains. Explicit enable with an empty specified list conflicts.

For named groups, match saved IDs first when removing; a saved group can be removed
even if no longer accessible. Otherwise search and disambiguate under the account:

```sh
teamx platforms chats --platform-id ID --platform-version V --query NAME
teamx platforms chats --platform-id ID --platform-version V --type p2p --query NAME
```

Group/directory queries follow returned page tokens while `has_more=true`, even
on empty filtered pages. P2p name searches cannot paginate: `refine_query` requires
a more precise name or directory browsing without query. Preserve search warnings;
partial/failed access is not absence. For real group choices, use a group card.
For personnel, compare exact native `chat_id` and names; same names need
clarification, never the first match or an `open_id`. Bots, groups and self chats
are unsupported as personnel; there is no personnel card. Never send a message to
create a relationship. All-group scope has no exclusion list; clarify “all except
A” rather than enumerate visible groups into a replacement.

Explicit mention-condition edits require at least one selected condition; do not
restore @me after the human disables both. A simple switch to mentions defaults
to @me if neither was selected. All-message mode retains mention preferences.
After a complex save, verify its receipt and current member configuration, including
untouched branches and baseline. Preserved on an absent subscription leaves version
0 with no collector. Use shared recovery for conflicts, unknown or partial results.
