## Scion selection fields

Verified accounts: `--provider scion --kind account [--origin URL]`.
Repositories: `--provider scion --kind repositories --platform-id ID --platform-version V [--query NAME]`.
The card filters names/descriptions and supports organization/repository prefixes;
truncation means incomplete candidates. Use returned `draft.repository.name/created_at_ms`.
For first login follow `platforms skill --provider scion --topic configuration`.
Existing cards and account repairs retain the protected PAT control and instance
PAT-management link. The human confirms “登录并继续”; never put PATs in chat, model
arguments or selection drafts. Recover the same card/result after reload before
further login. If platforms list reports deployment unavailability, stop; do not
recommend login.

Scion `draft.workspace` is a human-only “同时设为工作仓库” choice; never change it
through Agent draft updates. Continue authorized setup normally and report actual
`workspace.status` separately. Pending initialization is not completed cloning;
workspace failure retains notifications and has its own human retry entry.

When other repository providers are selected, keep `--provider scion` and the exact
Scion account/source throughout this workflow. Scion creation identities and
schema-4 notification fields do not apply to another provider. A Workspace retry
uses its original operation and source; it never replays notification setup.

A repository result is not a complete notification config. Apply authorized
notification setup through `platforms skill --provider scion --topic configuration`:
prefer its `--scion-from-selection` example with the original human seq, exact
`result_version` and explicitly observed notification version (0 if absent).
The CLI derives account/repository/operation ID and submits the original patch.
Without a card, the complete member edit remains available. Omit the legacy `--selection-operation-id` and
`--selection-result-version` binding flags. Selection acknowledgement only marks
the result handled. Report saved notifications and Workspace failure separately;
use the existing Workspace retry for its failure without enabling notifications again.
