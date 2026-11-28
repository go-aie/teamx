## Notification source changes

New source customization enables only explicitly requested sources; omitted saved
fields are preserved. An explicit total `--enabled false` overrides branch enables.
When enabling one branch would awaken another dormant source, obtain the human's
source choice and submit both switches together. A pure notification total switch
intentionally restores all saved sources. Use the observed notification version
and retain the original request/ID through conflicts and partial application.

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
the short switch. Feishu action flags do not apply. Saved tool configuration does
not prove a native call succeeded.

For a missing repository or requested picker, use the selection workflow.
The card filters names/descriptions and supports organization/repository prefixes;
truncation means incomplete candidates. Use verified `draft.repository.name` and
`created_at_ms`. Only a configuration request permits using that name to save:

```sh
teamx platforms member notifications --platform-id ID --platform-version V --notification-version 0 --operation-id NOTIFICATION_STEP_ID --source-seq SEQ --enabled true --scion-repository OWNER/REPO --scion-object-type issue --scion-backfill-start RFC3339
```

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

## Feishu connection and repair

Reuse a verified connection with its ID/version/name, or start one:

```sh
teamx platforms connect start --provider lark --name NAME --operation-id ID --source-seq SEQ --message "请在下方卡片完成账号连接，完成后我会继续配置通知和工具。" --notify inbox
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

For example, add a verified group while preserving the saved settings:

```sh
teamx platforms member notifications --platform-id ID --platform-version V --notification-version N --operation-id STEP_ID --source-seq SEQ --add-chat-id CHAT_ID
```

All source edits require exact platform ID/version, stable operation ID, original
human source seq and observed `--notification-version N` (0 means absent; omission
is rejected). Add/remove and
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

## GitLab connection and first application

Read `platforms list` before asking for an instance. It supplies `gitlab_managed`,
`gitlab_enabled` and public applications with IDs, origins and compatibility.
Match an explicitly requested username; do not ask merely to fill an optional
field. Application IDs, connection IDs and native account identities are distinct.

| Deployment | Connection/application choice |
| --- | --- |
| Managed, GitLab disabled | Explain deployment unavailability. |
| Managed, enabled | Reuse an unambiguous account or the only compatible service application and its origin. Multiple compatible applications require a choice; no match requires administrator help. Never ask for a user-created/imported application, Client ID/Secret or arbitrary instance as a workaround. |
| Personal | Reuse the known exact account/application origin. When unknown/ambiguous, omit `--origin` and `--application-id`: the human fills the instance in the connection card. Never assume gitlab.com. Canonical origin has no trailing slash. |

```sh
# Reuse the exact verified account.
teamx platforms connect start --provider gitlab --origin URL --name NAME --platform-id PLATFORM_ID --platform-version V --account-username USER --operation-id OP_ID --source-seq SEQ --message "请在下方卡片完成账号连接，完成后我会继续配置通知和工具。" --notify inbox
# New account with an explicitly chosen compatible application.
teamx platforms connect start --provider gitlab --origin URL --name NAME --application-id APP_ID --account-username USER --operation-id OP_ID --source-seq SEQ --message "请在下方卡片完成账号连接，完成后我会继续配置通知和工具。" --notify inbox
```

A unique compatible application needs no redundant approval. For personal setup
without a compatible choice, omit `--application-id`: the same operation returns
application setup with official URL, callback, required api scope and compatibility.
If the instance is unknown, also omit `--origin`; do not invent a placeholder or
ask for application secrets in chat. The human may edit the card's instance until
an application is bound for authorization. `configured_origin` in operation status
records this choice separately from immutable start input; use the confirmed
account/connection in the final receipt for subsequent configuration.
Direct the human to the inline application form on the original message. The card
and platform settings share the same application controls and import rules; the
card handles instance entry, application choice/import and authorization without
opening Settings. Never ask for Client ID/Secret in chat messages.
An explicitly bound application cannot be silently replaced. Never collect browser
secrets or authorization URLs. Recover the original operation after interruption;
account mismatch/conflict must not select a replacement. Finish requested member
steps before reporting onboarding complete.

## GitLab personal to-dos, project activity and filters

Recover original member steps and read member get for `gitlab_notifications`,
versions, desired config and per-source state. Version 0 with no collector IDs is
an unsaved draft even if default switches are true. A saved version with pending
sources/errors is partial application; use settings retry-apply, not a new save.

```sh
# Personal to-dos only; false disables this source only.
teamx platforms member notifications --platform-id ID --platform-version V --notification-version N --operation-id STEP_ID --source-seq SEQ --todos-enabled true
# Activity for one exact project verified under this account.
teamx platforms member notifications --platform-id ID --platform-version V --notification-version N --operation-id STEP_ID --source-seq SEQ --events-enabled true --project-id PROJECT_ID --project-path namespace/project
```

New personal subscriptions cover accessible projects from save time, leaving
activity off. No Workspace/clone is needed and no separate Workspace to-do scope
exists. Activity supports one project per member/account; another replaces it.
Explain this for multiple-project requests. `--events-enabled false` disables
activity while preserving personal to-dos. Total switches use the common command.

For a requested card, use selection directly. To resolve a named project for a
configuration request, use `platforms projects --platform-id ID --platform-version
V --query NAME [--page-token PAGE]`. Follow numeric `next_page` until 0, including
empty pages; compare native id and full path_with_namespace. Use a project card
for a real choice. Visibility does not grant business-write permission.

Submit all requested source/filter edits together, preserving omitted fields and
following shared dormant-source rules. Feishu private/group flags do not apply.
Repeat filter flags: `--todo-reason mentioned|assigned|review_requested|other`,
`--todo-type merge_request|work_item`, and
`--event-type note|push|merge_request.opened|merge_request.merged|merge_request.closed`.
An explicitly empty personal dimension selects none; empty event types means all
activity. Retain the full chosen filter when replacing a draft. After a complex
save, verify current config/project, baseline, untouched sources and no pending
errors through member get.

## Lasting reminders

Use the common guide's policy workflow for an explicit lasting reminder request.
Preserve its sources, conditions and current-conversation destination; reuse a
matching rule and retain unrelated rules. One-time connection/follow requests
create no standing rule. Verify rule saving separately from reception and actual
reminder delivery; local reminders use send without an external-send grant.
