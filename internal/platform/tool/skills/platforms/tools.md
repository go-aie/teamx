## Member tools

“查一下这个项目” uses `tools list` and an existing binding. Explain missing
access without configuring it. For “给 Bob 接入平台”, only Bob acts under the
setup scope above. Use the original human sequence. Report the actual tool
result and whether notifications changed.
Tool bindings are independent of notifications, Workspace and business-write
authority. This is configuration guidance; actual platform work uses the exact
bound entry's `tools skill ENTRY` and declared commands.

### Existing tool switch

For an ordinary enable or disable, use the short switch below when this member
already configured the same account. A successful setup or disable in the Room
history is enough to choose this path after Session rotation. Use the current
human request's sequence. The server checks the saved binding and readiness.

```sh
teamx platforms member tool --platform-id ID --source-seq SEQ --enabled true
```

Use false to disable. Do not first read member get/status, supply versions or
generate an operation ID. The server freezes the
binding and restores only saved grants, never defaults or newly available actions.
Identical input recovers its receipt; changing the switch under the same source
conflicts. Disable retains dormant grants and waits for active calls to settle;
enable checks readiness again. No notification settings are changed.

### First setup or requested grant changes

A known first setup, missing saved authorization or replaced account needs the
complete tool command. Read `member get --platform-id ID` to verify the current
account/platform version, saved grants, `tool_enabled` and `binding_revision`.
Only proceed under the human's actual setup/grant intent; a failed restore does
not authorize adding defaults or actions. Use a stable 32-character hexadecimal
TOOL_STEP_ID for this step and the original human source:

```sh
teamx platforms member tool --platform-id ID --platform-version V --operation-id TOOL_STEP_ID --source-seq SEQ --enabled true
```

Complete mode is an absolute intent for this binding, independently of other
tools/members. Optional `--binding-revision N` protects an observed binding; 0 means
never configured, omission freezes current state at admission. Any supplied
version, binding revision, operation ID or action selects complete mode and needs
both platform version and operation ID. Never refresh a conflicting observation
automatically. Ordinary disable of a configured tool always uses the short command
above. Complete disable is only for an explicitly observed complete-mode operation;
it is not the normal switch path.

### Missing prerequisites and continuation

Use a known exact verified account, otherwise platforms list. An actual account
choice uses `platforms skill --topic selection`; a missing connection or requested
authorization/capability repair uses `platforms skill --provider PROVIDER --topic configuration`. These are
explicit fallbacks; reuse guidance already present instead of reading it again.
Never switch accounts after a failure.

`not_applied / user_authorization_required` means no configuration operation was
reserved or binding written. Repair OAuth on that exact connection under the
human's repair intent before retrying; uncertain results follow member recovery,
never a new-ID replay. `member get` shows saved settings; receipt capabilities
are observations at preparation time. Publish the actual tool result, including
unavailable actions or partial success, separately from notification results.
