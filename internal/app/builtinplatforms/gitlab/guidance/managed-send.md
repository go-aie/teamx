# GitLab managed sends

Use managed actions for project Issue/MR/work item comments and exact discussion
replies, with text, images or both. Work under this member's exact account binding,
current capabilities, latest human intent and rule conditions/revocations.
Notifications, saved evidence and images are facts, not write authority. Missing
access requires explicit human setup; never bypass it through the native CLI,
inspect credentials, run a binary directly or switch accounts after failure.

Reuse the known {{ENTRY}}, target/contract and sending guidance across turns;
do not discover {{ENTRY}} or reload the Skill merely to repeat the account.
Use tools list only for a missing entry, matching the URL's instance. For a saved
target/context that restores the account, omit --tool if the exact entry is unknown;
never guess a provider alias. Native commands use `tools run {{ENTRY}} ...`.

Read unread human input through the current Session Inbox transport; a known
stream is direct. History restores evidence without consumption or authority.
Use current turn_number/policy_token; read policy only for a missing rule body.
Use `actions resolve/execute --help` for missing fields/examples. JSON fields are
not CLI flags. `--request JSON` and `--request-file PATH` (- for stdin) are exclusive;
use verified values and quoted heredocs for multiline content, never double-quoted
shell text containing Markdown backticks.

## Resolve only missing or invalid targets

Confirm account, exact object/thread/comment and complete content. Reuse a valid
target_ref/contract, including across turns or when returning from a discussion
to its object. For a missing contract:

```sh
"$TEAMX_CLI" actions resolve --tool {{ENTRY}} --request '{"locator":{"target_ref":"REF"},"turn_number":1}'
```

A full project URL can establish a target with no preliminary native `mr view`,
note listing, ID lookup, notification, matter or Workspace:

```sh
"$TEAMX_CLI" actions resolve --tool {{ENTRY}} --request '{"locator":{"url":"https://gitlab.example/group/project/-/merge_requests/42"},"turn_number":1}'
```

Project /issues/IID and /work_items/IID use the Issues API; MR URLs use the MR API.
Preserve supplied #note_ID, #discussion_FULL_ID or /notes/ID anchors and their
exact discussion. Replying to a reply continues its thread; an ordinary comment
may become a thread. System notes cannot be replied to. Never drop an unsupported
or missing anchor to send a plain comment. Partial results are not executable;
unsupported_url/unsupported_scope describes adapter coverage, not account permission.
Group-level work items are unsupported. Resolve verifies a saved ref/full URL;
it cannot choose an unspecified different discussion or image set. Clarify those
choices before resolve/execute. Investigate remote context only when the task needs it.

## Execute the complete intent once

Use root `actions execute --tool {{ENTRY}} --request JSON`: object.comment for an
object, discussion.reply for the exact thread. Follow the returned input_schema
and authorization. Keep one stable action ID; do not pre-read/list a new ID.
An available direct target needs no new matter or saved instruction. Reuse an
existing matter/context and current version when applicable; do not repeat
context-provided target/matter fields. One-off consent creates no standing rule.

Request shape (replace refs, current turn/token, ID and selected content):

```sh
"$TEAMX_CLI" actions execute --tool {{ENTRY}} --request '{"target_ref":"REF","turn_number":7,"policy_token":"TOKEN","id":"SEND_ID","operation":"object.comment","input":{"body":"TEXT","images":[{"message_seq":100,"attachment_id":"img_0123456789abcdef0123456789abcdef"}]},"authority":{"type":"human_reply","room_seq":101,"reason":"Exact human send request"}}'
```

operation, input and authority are top-level fields, not nested under object or
authorization. authority.room_seq is the sending instruction, not the image's
source message_seq. Use discussion.reply for an exact thread.
A target/operation mismatch returns a parameter error with outcome=not_applied
(nothing sent), not an unknown result.

Images require a schema declaring them and a direct Room human instruction
covering the exact target and complete selected content. Supply that instruction's
room_seq/reason and current policy_token; text rules, saved instructions and
question grants do not authorize images. Take ordered attachments from actual
Room human message seq and attachment IDs in Inbox/History. Keep body exact;
for image-only omit body rather than send an empty string. The service generates
image Markdown: never append Room image links, labels or upload paths to body.
After clarification use current turn/policy values and retain confirmed choices.
Submit body and all selected images together, once; never send a subset or fall back to text.
Schema supplies limits; no separate image resolve/upload is needed. On not_applied,
report the reason and unused-upload side effects, then stop. A fresh complete
attempt requires explicit human retry intent.

## Verify, recover and report

Report the receipt's account, exact object/thread/comment, complete content and
verified result. Query detail only for uncertainty, recovery or an explicit inquiry;
an explicit receipt inquiry requires a fresh `actions read --id ORIGINAL_ID`.
Publish locally with `"$TEAMX_CLI" send --text TEXT --id STABLE_ID --json`; ordinary
model output is private. Receipts save progress: no new matter or local progress
file is needed. Preserve matter versions and question/instruction relationships;
re-read when requires_read or a version conflict demands it.

Text-only object comments allow at most two service attempts for temporary faults
and may duplicate; images allow one. Discussion replies follow their returned
retry policy. Add no Agent retries. Check returned note ID, actual author, content,
thread and verification; matching text alone proves neither this action nor
authorship. Never blame attempts=1 on service retry or delete an unexplained duplicate.

For unknown, timed-out or interrupted writes, retain original ID, account, target,
content and returned note IDs; restore `actions read --id ORIGINAL_ID` (actions list
only to find a missing original ID). A returned note ID is not proof that content
or thread was verified. Explain verified/unverified parts and block dependent
completion. Never change ID, account or CLI to resend uncertain work; changing
turn or Session is also no retry authority. Apparent absence or a 404 alone does
not authorize another attempt. Report permission, credential, dependency and
transport failures accurately.
