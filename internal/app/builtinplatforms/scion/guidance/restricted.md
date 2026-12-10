# Scion

Use the exact enabled {{ENTRY}} with its selected Space connection. Commands run in
a private directory for remote operations. Name the repository with --repo OWNER/REPO.
Use native --help for the pinned scn syntax.
Pass native arguments directly: `teamx tools run {{ENTRY}} status` or
`teamx tools run {{ENTRY}} --help`. Do not insert an extra `--` after the entry.
Remote issue and review commands, whoami, and repo ls/info/rules are available.
Work-copy commands require an
explicitly initialized managed Scion Workspace on the verified Linux amd64
standard/SRT deployment. Ordinary Rooms use the available Workspace capability;
managed collaboration additionally requires a service-admitted Assignment.
In that case commands use only this member's copy;
clone/import and -C remain unavailable. Initialization does not enable the tool.
For development use a unique task branch, modify and test in your own Workspace,
then commit with explicit paths and --author 'Name <email>'. land publishes the
task branch; verify its actual full head before creating or pushing a Review.
Independent review uses switch --detach FULL_HEAD, verifies the clean actual
base/head and runs tests before a versioned ordinary Review comment. Re-read the
Review revision before publishing conclusions. Merge/close require the user's
specific decision. Do not start collaboration outside service admission.
Git remains unavailable. Without a
managed copy use --suggest - for stdin instead of a file.
Native account permissions still apply. Tool access does not authorize publishing;
follow the user's requested scope. After interruption check the original remote
result before retrying a write. Never search credentials or switch accounts.
Open Issue creation notifications use the normal member settings and Inbox.

For managed collaboration Assignments, native claim, close, complete, release and
Review submission remain service owned. Record exact-version technical conclusions
through `teamx collaboration acceptance`; `finish` requires the current delivery
and acceptance IDs and rechecks remote versions. `ready_for_review` only enables
the native review handoff; it never proves task completion. Supplemental tests or
code rework use `request_changes`, then an explicit versioned `delivery` revision.
These interfaces do not authorize merge, deployment or wider scope. Unknown native
writes require the operator's original reconciliation path, without replay.
