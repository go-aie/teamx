## Notification total switch

For an explicit Feishu/GitLab notification enable/disable request, or an existing
Scion Issue subscription, verify the account and submit directly:

```sh
teamx platforms member notifications --platform-id ID --source-seq SEQ --enabled true
```

Use false to disable. Do not first read member get/status, generate an operation
ID, supply versions, enumerate candidates or show a selection card. Do not add
tools, Workspace changes or reminder rules. The server observes the current state
and derives the receipt from the original human source; identical input recovers
it, while a changed switch under the same source conflicts.

First Feishu enable uses accessible personnel private chats and group @me/@all;
GitLab uses personal to-dos over accessible projects, with activity off. Both start
now. Existing settings restore saved sources, scopes, filters, interval and start.
If no saved source is enabled, ask which to enable rather than replace it with
first-use defaults. Closing an absent setting creates no subscription/start;
unchanged settings are preserved. A pure total switch restores all saved sources.

First Scion reception needs an explicit repository and the complete
`platforms skill`; existing switches preserve its repository, start and progress.
Review/comments are unsupported. Missing connections also use the complete guide;
never guess an account ID or collect a PAT in chat. Adding/removing sources,
changing scopes/filters or enabling only one branch uses the complete guide with
observed versions. This total-switch topic and CLI flag help do not supply the
source-edit workflow; read it before choosing source/range fields. A requested card uses `platforms skill --topic selection`;
member tool settings use `platforms skill --topic tools`. Reuse either when already
available. Reception timing and lasting reminder rules are separate requests.
Clarify ambiguous timing/interruption requests before changing either.
