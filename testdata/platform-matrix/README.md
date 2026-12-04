# Public platform composition acceptance

By default, run the original eight combinations in independent Go modules through only public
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
After M2a–M2d, none of the four built-in providers has a value-package exception:
native, application, OAuth, types and settings packages must be absent when
excluded. Pure-closure checks still apply when they are selected.
Lark types may use only the neutral platform and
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

M1 additionally checks the migrated GitLab project query family in each selected
cell. `go-tool-nm.txt` and `m1-query-probe.json` prove that the replaced Room
handlers are absent, and that project request/CLI adapters and native query
symbols are present exactly when GitLab is selected. Authenticated HTTP checks
observe 405 for selected POST-only query routes and 404 when excluded; offline
`platforms projects --help` follows the same selection. `source-inputs.json`
records production Go/embed hashes and the harness rejects input changes during
build/smoke. Output roots are created with private permissions.

`m1-residuals.json` originally bounded the provider-named Room files, native
handlers and contracts retained at M1. All three lists were emptied by M2c and
remain empty at M3.3; the gate now rejects additions to any list. Native value
contracts are checked for purity when selected, and are never exempt from
unselected-provider exclusion. The M1 probe alone still covers only projects;
the combined provider probes, dependencies, resources and stateful gates establish
the M3 joint result.

The bounded M1 matrix is empty selection (`--platforms`), GitLab alone
(`--platforms gitlab`) and the original default (`--platforms gitlab lark scion`).

M2a adds `m2a-scion-probe.json`: all Scion native/application/authorization and
Workspace packages, migrated native symbols, fixed human API routes and native
member/selection flags follow the selected composition. The historical
`m1-residuals.json` at M2a permitted only the then-remaining Lark residuals; no
Scion-named Room implementation, handler or value-package exception remains; M2b applies the same rule to GitLab.

M2b's `m2b-migrated-families-probe.json` checks the complete GitLab boundary:
actual native dependencies and symbols, absence of GitLab handlers/rules in
Room and registry, setup, authorization/callback, applications, coupled
notifications, historical codecs, Workspace and action projections. Native
connect flags and the deployment command help follow selection; unselected
fixed setup/authorization/notification endpoints are absent. OAuth Source access
retains the original core flight/lease/Call and sole grant writer.
Representative sets are empty, GitLab alone, Lark plus Scion, and the original
three-platform default. See the [M2b record](../../docs/implementation/architecture/platform-modularization-m2b.zh.md)
for old-state regression, limits and actual evidence.

For bounded M2a/M2b resource, SDK, HTTP, browser and package-input checks, reuse:

```sh
python3 build/resource_matrix.py --output OUTPUT --platforms scion
python3 build/resource_matrix.py --output OUTPUT --platforms gitlab
python3 build/resource_matrix.py --output OUTPUT --platforms lark scion
python3 build/resource_matrix.py --output OUTPUT --platforms gitlab lark scion
python3 build/resource_matrix.py --output OUTPUT --platforms
```

Use a different nonexistent private OUTPUT for each command. Omitting
`--platforms` still runs the full existing resource matrix. These probes do not
claim real-account, archive-installation or Linux-service acceptance.

M2d adds `m2d-gmail-probe.json` for Gmail's native authorization, refresh,
message reader, notification runner, CLI and provider-owned help. Explicit
`--platforms` accepts Gmail independently of GitLab; it also accepts all four
providers. The omitted option continues to run the original eight combinations;
use the explicit M3 mode below for the final 16-combination joint gate.

```sh
python3 testdata/platform-matrix/acceptance.py --teamx-root . --output OUTPUT --platforms gmail
python3 build/resource_matrix.py --output OUTPUT --platforms gmail
python3 build/resource_matrix.py --output OUTPUT --platforms gitlab gmail lark scion
```

Use separate OUTPUT directories. The bounded M2d sets are empty, Gmail alone,
the original three providers, and all four providers. Resource acceptance checks
the selected candidate's actual embedded bytes and omitted routes, desktop and
mobile Gmail settings/message contributions, then the same candidate's package
input admission. See the [M2d record](../../docs/implementation/architecture/platform-modularization-m2d.zh.md)
for controlled lifecycle regression, source-freeze retries and real-account limits.


## M3.3 frozen joint gate

```sh
python3 testdata/platform-matrix/acceptance.py --teamx-root . \
  --all-combinations --output OUTPUT_MATRIX
python3 build/resource_matrix.py --representatives --output OUTPUT_RESOURCES
python3 testdata/account-platform/acceptance.py --contracts-only --output OUTPUT_AUTHOR
python3 testdata/account-platform/acceptance.py --contributions-only --output OUTPUT_SECOND
```

Use a new private output directory for each command. `--all-combinations` and
`--platforms` are mutually exclusive. Omitted selection flags still mean the
original eight combinations; explicit `--platforms` without values means only
the empty set. The joint report records `expected_combinations` and
`unique_combinations`, both 16, plus per-cell build, native dependencies/symbols,
HTTP/CLI and production input hashes. Shared inputs are checked across cells
and again at completion.

Resource `--representatives` is mutually exclusive with `--platforms`; it runs
empty, four single providers, the original three, and all four (seven SDK
candidates). It retains binaries and derived resources for source/recipe/SDK
association. Actual HTTP assets, desktop/phone Chromium, effective guidance and
production package input admission all use each candidate. Public author and
second-repository gates retain their separate real consumers and frozen fixtures.

The [M3.3 record](../../docs/implementation/architecture/platform-modularization-m33.zh.md)
freezes public/internal boundaries, errors and wire/storage behavior, limitations,
state recovery and Linux/SRT evidence association. M3 passes do not establish
real-provider/model, complete Room/e2e, archive installation or M4 acceptance.
