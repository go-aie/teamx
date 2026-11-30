## Feishu member tools

For a Feishu request limited to specific grants, use the complete command and
repeat only the requested `--action message.send`, `--action message.reply` or
`--action message.send_self`. Other grants remain; sending/replying alone does not
add self delivery. Check `requested_actions`, `action_authorization`, capabilities
and result revision. Applied settings do not prove each action available.
`image.upload` is optional resource readiness, not a member action; never pass it
as `--action` or let its absence block text tools. Sending images still needs a
resolved action whose input schema declares them.

Complete enable without `--action` adds current reply, group-send and self-delivery defaults; repeated complete enable may add missing defaults. Short restore never expands saved grants.
