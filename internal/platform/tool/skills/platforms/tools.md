## Member tools

Use this workflow for the current member's GitLab, Feishu or Scion tool settings.
Tool bindings are independent of notifications, Workspace and business-write
authority. This is configuration guidance; actual platform work uses the exact
bound entry's `tools skill ENTRY` and declared commands.

### Existing tool switch

After any successful initial setup, every later ordinary enable or disable uses
this short form, including false. Do not carry forward the setup command's
platform-version, binding-revision or operation-id, and do not read get first.

For an explicit enable/disable request on an existing exact binding:

```sh
teamx platforms member tool --platform-id ID --source-seq SEQ --enabled true
```

Use false to disable. Do not first read member get/status, supply versions or
generate an operation ID. Reuse the original human seq. The server freezes the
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

| Platform | Specific behavior |
| --- | --- |
| GitLab | Configure the exact verified account's binding; Feishu `--action` flags do not apply. A Workspace/clone or notification subscription is not required. |
| Scion | Same binding commands, without Feishu action flags. Check `scion_enabled` before first setup/login; false means the build lacks the module. Shared hosts allow remote Issue/Review operations with Space-private credentials; read the exact entry's skill for filesystem limits. |
| Feishu | Complete enable without `--action` adds current reply, group-send and self-delivery defaults; repeated complete enable may add missing defaults. Short restore never expands saved grants. |

For a Feishu request limited to specific grants, use the complete command and
repeat only the requested `--action message.send`, `--action message.reply` or
`--action message.send_self`. Other grants remain; sending/replying alone does not
add self delivery. Check `requested_actions`, `action_authorization`, capabilities
and result revision. Applied settings do not prove each action available.
`image.upload` is optional resource readiness, not a member action; never pass it
as `--action` or let its absence block text tools. Sending images still needs a
resolved action whose input schema declares them.

### Missing prerequisites and continuation

Use a known exact verified account, otherwise platforms list. An actual account
choice uses `platforms skill --topic selection`; a missing connection or requested
authorization/capability repair uses the complete `platforms skill`. These are
explicit fallbacks; reuse guidance already present instead of reading it again.
Scion login uses its protected account-card PAT control, never `connect start` or
secrets in chat. Never switch accounts after a failure.

`not_applied / user_authorization_required` means no configuration operation was
reserved or binding written. Repair OAuth on that exact connection under the
human's repair intent before retrying; uncertain results follow member recovery,
never a new-ID replay. `member get` shows saved settings; receipt capabilities
are observations at preparation time. Publish the actual tool result, including
unavailable actions or partial success, separately from notification results.
