# scn 0.1.33 local contract fixtures

These JSON files were emitted by the locked darwin/arm64 `scn 0.1.33`
(SHA-256 `ae7ada57320b4322f105c6cd69508962f6a582e2b1e58b0f59144d147bd60008`)
against a disposable loopback gRPC fixture. All names, repository references,
run IDs, fencing tokens, revisions and timestamps are synthetic.

`TestTaskPinnedCLIContract` reconstructs the synthetic RPC values and compares
the binary's JSON output with these files. It requires an explicit
`TEAMX_SCN_BIN` matching the current platform's binary hash in `scn.lock.json`.
The test sets private HOME/config/credentials paths and disables the daemon.
It never connects to a real Hub, uses a real account or mutates a remote task.

The server is a **wire fixture**, not an implementation of task semantics.
Its Issue, claim, heartbeat, submission and release responses establish CLI
serialization shapes only. They do not establish that complete closes an
Issue, release preserves its state, a submission verifies a Review, lease
tokens rotate, ready filters are honored, or concurrent claims are atomic on
any target Hub. Those checks require separate real Hub lifecycle probes.

The nonempty relation contains an explicit target repository on the synthetic
RPC wire. This CLI drops that field from JSON. The application must preserve
an unresolved target ID rather than infer that it belongs to the source repo.

`tree.json` documents the native hierarchy shape; production task scope reads
use `show` plus bounded `ls --state all --epic ... --limit ...` instead.
`error-already-exists.json` demonstrates that a bare gRPC AlreadyExists is
serialized without a structured reason. It must remain an unknown write
outcome; a diagnostic string is not a verified claim-conflict code.

Reproduce from the repository root:

```sh
TEAMX_SCN_BIN="$PWD/bin/scn" go test -tags=integration ./internal/platform/scion -run '^TestTaskPinnedCLIContract$' -count=1 -v
```
