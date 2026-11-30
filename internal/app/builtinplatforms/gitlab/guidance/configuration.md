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
following shared dormant-source rules. Other providers' scope flags do not apply.
Repeat filter flags: `--todo-reason mentioned|assigned|review_requested|other`,
`--todo-type merge_request|work_item`, and
`--event-type note|push|merge_request.opened|merge_request.merged|merge_request.closed`.
An explicitly empty personal dimension selects none; empty event types means all
activity. Retain the full chosen filter when replacing a draft. After a complex
save, verify current config/project, baseline, untouched sources and no pending
errors through member get.
