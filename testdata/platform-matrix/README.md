# Public platform composition acceptance

Run all eight combinations in independent Go modules through only public
`extension.Compose` and `boot.Run` imports:

```sh
python3 testdata/platform-matrix/acceptance.py \
  --teamx-root . \
  --output .local/acceptance/platform-matrix-new-run
```

The output directory must not exist. Exit 1 means at least one check failed;
all combinations still retain their own result, generated source, dependency
JSON, binary/build record, HTTP observations and runtime file list.

The harness checks actual build dependencies, static extension/source/tool
registration, offline help, isolated fresh-root startup and Room opening, HTTP
platform/tool discovery, unavailable platform endpoints and process settlement.
Platform programs point to isolated tripwires; no provider account or model runs.
Pure `settings` and `*auth` value contracts are not counted as native runtime
implementations. Native provider packages, built-in application packages, OAuth
implementations and the Scion Workspace backend are checked when excluded.
The exact `internal/platform/gitlab/types`, `internal/platform/lark/types`,
`internal/platform/scion/types` and
`internal/workspace/scion/config` packages are allowed only after checking their
actual dependency closures. Lark types may use only the neutral platform and
identity contracts; authorization delegates shared identifier/origin rules to
these types so tool/process dependencies cannot flow back into the value package.
The Workspace config package may use only the neutral
Workspace contract from TeamX; `net/url` parsing is allowed, while native packages,
networking and process execution are rejected. Direct OS imports are rejected;
standard library parser dependencies may themselves use OS support.

A `smoke-passed` cell is not full business acceptance. Fresh roots do not prove
saved-account/worker recovery or old-data rejection. CLI execution tripwires do
not trace filesystem existence probes. Full P2r.2 acceptance also requires the
plan's applicable account, notification/tool and saved-data chains; P5 packaging,
embedded resources and archives are separate.

For a phase-specific composition (the omitted option still runs all eight):

```sh
python3 testdata/platform-matrix/acceptance.py \
  --teamx-root . \
  --output .local/acceptance/platform-matrix-gitlab-excluded \
  --platforms lark scion
```

Pass `--platforms` with no values to check only the no-platform composition.
A passing subset does not claim that the other combinations passed.

The complementary stateful gate is in
`internal/room/platform_matrix_integration_test.go`:

```sh
go test -tags=integration ./internal/room -parallel=2 \
  -run '^Test(PlatformMatrix.*|Saved.*)$' -count=1 -timeout=120s
go test -race -tags=integration ./internal/room -parallel=2 \
  -run '^Test(PlatformMatrix.*|Saved.*)$' -count=1 -timeout=180s
```

It observes selected native bindings, startup/program callbacks and actual source
runners, rejects invalid excluded-program overrides without resolving them, and
checks private resource paths. Each nonempty combination saves verified fixture
accounts and subscriptions, closes the original manager, then recovers new native
bindings and workers. All selected sources deliver one input each through the
original writer and selected tool entries remain usable. Lark and Scion execute
isolated fixture programs; GitLab query responses are controlled local fetchers.
`TestSaved*` covers offline input codecs, formal consumption/history, shared
receipts and missing-capability rejection without rewriting business evidence.
Scion has no managed action capability; ambiguous-action samples cover GitLab
and Lark. Detailed provider authorization, lease, action and cancellation tests
complement these small composition chains.

Keep the internal controlled observations distinct from the public binary's
execution tripwires; neither reports system-wide `stat`/`LookPath` tracing.
