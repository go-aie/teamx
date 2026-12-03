# Controlled account platform (P6a / P6b / P6c)

This controlled public-author adapter has two synthetic native profiles,
`alice` and `bob`. It never accesses real credentials, a native executable,
Google, or a model. It is excluded from the default built-in extensions.

```sh
go build -o .local/acceptance/teamx-p6a/teamx ./testdata/account-platform/cmd/teamx
go test ./internal/room -run '^TestAccountExtension' -count=1 -timeout 120s
TEAMX_ACCOUNT_BROWSER=1 \
TEAMX_ACCOUNT_CLI="$PWD/.local/acceptance/teamx-p6a/teamx" \
TEAMX_ACCOUNT_OUTPUT="$PWD/.local/acceptance/teamx-p6a" \
go test ./internal/room -run '^TestAccountExtensionBrowserAndCandidateCLI$' -v -count=1 -timeout 150s
```

The browser uses the embedded production application and HTTP management/binding
owners. Add a `Controlled account` connection with an HTTPS origin and one of the
two profile names. Saving verifies the native subject. A human can then add the
connection to a member's Platforms panel and enable its tool. The Agent initial
setup path is `platforms member tool` with the original human sequence and
observed connection/binding versions. Discover the exact account entry using
`tools list`, read its Skill/help, and use `<entry> read --limit 2`; pass `next` back
as `--cursor` to the same entry. The platform's tool type intentionally differs
from its Provider name.

The native endpoint is bounded and strictly decodes its query. Tests can replace
only the native verification/reading endpoint to model cancellation, credential
rejection, subject changes, and late results. They never insert connection or
binding files. Another Provider identifier runs the same backend/UI contract.

P6b adds the `updates` notification source, strict config/state/input codecs,
normal human settings and member CLI configuration, durable Inbox delivery and
an existing managed `object.comment` operation. Settings are account/member
scoped and accept schema 1: `platform_id`, `target`, `enabled`, and
`interval_seconds` (1..3600). `member get` returns the exact defaults/current
configuration and observed notification version. Complete customization uses
`--notification-channel updates --notification-config JSON` with the original
human seq, connection version, notification version and operation ID. Pure
`--enabled true|false` switches preserve the exact saved configuration. Unknown
configuration/action receipts are read-only and must never be replayed.

From a persisted notification source, use the exact tool entry's `actions resolve
--request JSON`, then `actions execute --request JSON` with its saved target ref
and the original human authority. The root `actions resolve/execute --help`
describes that existing contract. Native comment results are controlled; tests
also return unknown and verify durable read-only recovery.

```sh
go test ./internal/room -run '^TestNotificationExtension' -count=1 -timeout 120s
TEAMX_NOTIFICATION_EXTENSION_BROWSER=1 \
TEAMX_ACCOUNT_OUTPUT="$PWD/.local/acceptance/teamx-p6b" \
go test ./internal/room -run '^TestNotificationExtensionBrowser$' -v -count=1 -timeout 200s
```

The Chromium test creates and verifies two connections, binds two members,
configures/pauses/resumes/syncs each source through the actual embedded settings,
and verifies both durable member Inboxes. Normal tests cover failed pending
writes, source acknowledgement loss/reopen, capacity, old versions, wrong
members, credential recovery, drain and managed action deduplication/unknown.

P6a/P6b use internal factories at the allowed same-repository composition
boundary. They do not claim the independent external author API, known/default
platform separation, selected resource builds or archives; those remain P6c. The existing
`external-tool` and `external-notification` examples retain their own scope.

P6c uses `extension.Extension.Accounts` and the public `platform/account`
declaration. Every Go file in this adapter uses public TeamX imports. The same
source is exported verbatim to an independent `example.com/teamx-account-platform`
module by this gate:

```sh
python3 testdata/account-platform/acceptance.py \
  --output .local/acceptance/teamx-p6c-run --archives
```

The output contains the independent module, direct Compose/boot binary, SDK
external-factory candidate, original source hashes, and a frozen SDK fixture.
The direct author build uses an explicit local TeamX mapping; it is removed from
the exported module before the SDK supplies both module mappings. The root
TeamX module has no added dependency or replacement for this sample.

The frozen fixture statically assembles those exact public Go declarations in
`builtin/platforms/controlled`, adds `web/` files to the explicit resource
inventory/template, and declares the controlled native dependency and helper in
`platform-delivery.json`. These are test-only factory/resource metadata, not
runtime installation or another business dispatcher. The optional native helper
only prints a version marker; `controlled-native` is a declared host dependency
in the representative core archives. No real CLI or credentials are used.

Optional styles stay out of ordinary default `style.css`; the selected generator
adds their static imports from exact ownership. Ordinary source embed contains
only default platform resources. Legacy full resources retain the original
three platforms and add later optional assets only when explicitly selected.

The gate checks all 16 selections plus omitted defaults through Build/Verify,
transitive dependencies, exact embed/SDK hashes and resource bytes. Four
representative selections also run actual boot/HTTP and desktop/phone Chromium;
`--archives` adds native default/all core and fourth-only/empty standard archives,
checks standard admission and the established core service-install refusal,
including same-composition admission and cross-composition rejection before
mutation. Three additional legacy-variant candidates verify default, fourth-only
and empty selections.
`--resume` reuses the frozen fixture and successful immutable candidates,
re-verifies them, and preserves earlier command receipts. Successful smoke receipts are
retained after immutable candidate verification; incomplete smoke attempts use a
new isolated test root. It does not refresh a
frozen fixture after source changes; use a new output for a new source snapshot.

Normal product management, two-account/member isolation, CLI reads, durable
Inbox and managed action recovery remain covered by the existing Room tests,
now composed through that public declaration. P6a/P6b browser commands above
continue to work. Real native service behavior and other formal release targets
retain their own acceptance gates.
