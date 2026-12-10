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

A unique compatible application needs no extra approval. Personal setup without
one omits `--application-id`; the operation returns official URL, callback,
required api scope and compatibility. Unknown instance also omits `--origin`;
never invent values or request application secrets in chat. The human edits the
instance until an application is bound. Status `configured_origin` records that
choice separately from immutable input; subsequent steps use the final confirmed
account/connection.
Use the inline form on the original message for instance, application choice/import
and authorization. It shares Settings controls/import rules without opening Settings.
Never silently replace a bound application or collect browser secrets/authorization
URLs. Recover the original operation after interruption; mismatch/conflict cannot
select a replacement. Finish requested member steps before reporting completion.

## GitLab personal to-dos, project activity and filters

Recover original member steps and read member get for `gitlab_notifications`,
versions, desired config and per-source state. Version 0 with no collector IDs is
an unsaved draft even if default switches are true. A saved version with pending
sources/errors is partial application; use settings retry-apply, not a new save.

Examples below also appear in `platforms member notifications --provider gitlab --help`.

Personal subscriptions cover accessible projects from save time with activity
off; no Workspace is needed. Activity covers one project per member/account; choosing another replaces
it. `--events-enabled false` preserves personal to-dos. Total switches use the common command.

For a requested card, use selection directly. To resolve a named project for a
configuration request, use `platforms projects --platform-id ID --platform-version
V --query NAME [--page-token PAGE]`. Follow numeric `next_page` until 0, including
empty pages; compare native id and full path_with_namespace. Use a project card
for a real choice. Visibility does not grant business-write permission.

A confirmed project card can use the selection example below with the original
member-get notification version (explicit 0 only if absent). It derives the
account, project, optional card filter and stable operation ID. Omitted filter
preserves it; explicit empty filter means all activity. Empty/account choices
cannot apply. Draft replacements retain the full chosen filter.
No source is enabled by selection alone; explicitly request
`--events-enabled true` when needed. Omitted Todos stays paused.

Combine requested source/filter edits once. Do not override card project/filter
or mix binding flags. Other edits use the full command. Repeat `--todo-reason`
(mentioned|assigned|review_requested|other), `--todo-type`
(merge_request|work_item); empty selects none. Full commands also accept repeated
`--event-type` (note|push|merge_request.opened|merge_request.merged|merge_request.closed);
empty means all activity. Verify config, baseline, untouched sources and pending
errors with member get; saved desired version is not collector application.
