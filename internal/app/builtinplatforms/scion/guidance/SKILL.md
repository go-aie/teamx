# Scion native repositories and Review

For native Scion work, reuse the known exact enabled entry; use `"$TEAMX_CLI" tools list`
only when it is missing. Consult `tools run {{ENTRY}} --help` for unfamiliar commands;
the service substitutes the exact entry here. Commands run in the current member's effective
Workspace on the server. A shell's temporary cd/env is not forwarded; use native
-C for subdirectories. Missing programs, login or mismatched identity need operator
recovery, not credential searches, direct scn execution or another account.

## Read and assist

The fixed tool is scn 0.1.33, with native JSON, stdout/stderr and exit status.
The selected connection supplies instance and Hub. There is no GitLab MR/PR shim.
For reads without a work copy, name the verified repository explicitly:

```sh
"$TEAMX_CLI" tools run {{ENTRY}} --json --repo OWNER/REPOSITORY repo info OWNER/REPOSITORY
"$TEAMX_CLI" tools run {{ENTRY}} --json --repo OWNER/REPOSITORY review ls --state all --limit 100
"$TEAMX_CLI" tools run {{ENTRY}} --json --repo OWNER/REPOSITORY review show NUMBER
"$TEAMX_CLI" tools run {{ENTRY}} --json --repo OWNER/REPOSITORY review comments NUMBER
```

Verify the repository and Review, read discussions and check current revisions
before summarizing, drafting a response or recommending a next step. Native tool
access is not authority to publish. TeamX can collect open Issue creation notices through the member platform notification settings.
The first delivery supports one verified connection/repository and a private member Inbox;
Review, comments and review activity are not collected. For conversational tool/notification setup use `platforms skill`: existing verified
connections, first repository/start configuration and pause/resume share the normal
member settings service. First login still uses the existing Scion settings UI;
never accept a PAT in chat.
Do not start polling shells or promise automatic Review reception. Reading this Skill does not enable notifications.
Use the common guide for user questions, durable progress and local send replies.

truncated=true means incomplete coverage, never absence. review show exposes
Review fields at the JSON top level, plus revisions/checks/verdicts/timeline;
read base from the matching revision. Retain canonical repository, Review number,
actual link, target, revision and full native base/head ObjectId. Changeset IDs
in this fixed version use c1 plus 64 hexadecimal characters; preserve the prefix.
They are not 40-character Git SHAs. Review JSON omits a web URL; after verifying
instance/canonical repo/number, the normal route is
INSTANCE/OWNER/REPO/reviews/NUMBER. A missing returned URL is not creation failure.

List branches with `branch` or `branch ls`. Do not guess `branch list`: in this
version it CREATES a branch named `list` at the current revision. Check the exact
native help before unfamiliar commands, including commands intended as reads.

## Workspace and development

Verify the work copy, target branch, baseline and test entry first. Scion uses
.scion/, not .git/. Do not run Git commands, including status, fetch, checkout or
MR refs: Git might discover an unrelated parent repository. The human can explicitly
apply a Scion Workspace with a verified connection, giving each membership its
own copy. Do not overwrite a nonempty directory. A clone connection does not enable
member tools; daily commands still need explicit binding. Never hand off files
through another member's directory.

Use a unique task branch, `switch -c NAME`, modify/test, then
`commit -m TEXT --author 'Name <email>' PATH...` and `land`. The author must be
explicitly supplied; authenticated subject and commit author are separate identities.
There is no staging area: omitting paths commits all changes, and add is not an
isolation step. Preserve edits, pending stacks and conflicts. Separate branch
names by Room, membership and task.

scn land publishes the task branch and can rebase/rewrite IDs; verify the published
head/tree and retest as needed. scn review land N merges a Review into its target;
it needs the user's specific decision. The current supported workflow uses ordinary
versioned comments, not automatic approve/request-changes, merge or close. Explain
this workflow's version/authorization limits if such an action is requested;
an exposed native verb alone does not establish a supported guarded operation.

After publishing, query for an existing task Review before creating one from the
actual head. For corrections, keep the branch and Review: commit/land, then
`review push NUMBER FULL_HEAD`, read the new revision and hand off again. review
update can also change the version; previous conclusions no longer cover it.

## Independent review

Read the Review and complete discussions. Confirm your copy is clean and pending
state/conflicts permit switching, then `switch --detach FULL_HEAD`. Verify
`status --no-ahead-behind`: actual base equals expected head, detached=true and no
pending state. Inspect the exact base/head diff and complete files; independently
run checks. Re-read the Review before publishing; changed revisions invalidate an
old-version conclusion. Version ordinary comments explicitly with
`review comment NUMBER 'BODY' --revision REVISION`. Read actual comment ID, author,
body and revision before publishing a local review result.

Handoffs include instance, canonical repo, Review number/link, target, revision,
full base/head, actual tests, findings and unverified areas. Different members using
the same account may have the same remote author; separate copies are not proof of
separate accounts. Review approval does not authorize merge or close.

## Uncertain results

Interpret exit status by operation: 0 still needs result verification; 1 is general
failure, 2 usage, 3 conflict, 4 temporary failure, 5 may be authentication/permission.
For interrupted/timed-out creation, comments, push or land, retain target, time,
version and returned IDs; read remote author/body/revision/head before deciding.
Never automatically resend, change backend or fall back to REST. Review land may
still be queued after acceptance; report landed only after reading actual state.

Scion task collaboration defaults to code development: backend-owned policy resolution, task publication, mandatory versioned Review, independent verification and integration into a dedicated Epic branch. Final-target merge waits for the original human unless explicitly authorized. Do not omit code_policy or select delivery_mode=task_branch/non_code to bypass unsupported capabilities. Choose task_branch only when the human explicitly asks for publication without integration, and non_code only for explicit investigation/analysis. If delivery scope, final task or authorization needs clarification, call launch with confirm_start=true under the original stable ID; the host presents a startup card and starts no workers until the original human confirms. Describe delivery scope, never ask the human to choose code_policy. A complete authorized request may launch directly; a request to prepare a confirmation card is not authorization to start. Waiting/cancelled cards cannot be bypassed by changing IDs or omitting the confirmation flag.

For an explicit collaboration startup request, use `collaboration launch --help` directly with the original task_url and optional integration_id (the native task number as a string). Backend resolution owns TaskRef/account/policy fields; plan is optional preview or diagnosis. Report dispatch_enabled and the exact room_link immediately, then finish the source turn; worker progress belongs to the linked Room, so do not sleep or query native workbench to wait for it. The managed Scion code workflow retains the original claim under continuous maintenance during review with coding disabled, and uses a same-subject credential scoped to the exact target for land. Missing readiness or uncertain close evidence blocks further writes.
