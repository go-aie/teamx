# M3.2 controlled second repository contribution

This internal controlled example is selected with Scion only by acceptance
composition. It uses the public account example for native identity, tools,
notification execution and durable input, adding its own strict repository
config/evidence, Selection and local repository adapter. It has no Scion
`LegacyMember`, coupled settings, askpass or authorization workflow. It is not a
public author template for internal Workspace APIs.

The same original Room, notification writer and Workspace operation owner admit
both contributions. Native repository evidence is derived from the admitted
account and checked again before submission/preparation. The controlled local
adapter writes and verifies an identity marker in each member's real operation
directory; it does not claim a real VCS implementation.

```sh
go test -tags integration ./internal/room \
  -run '^TestPlatformContributions' -count=1 -timeout=120s

python3 testdata/account-platform/acceptance.py --contributions-only \
  --output .local/acceptance/m32-contributions-new
python3 testdata/account-platform/acceptance.py --contracts-only \
  --output .local/acceptance/m32-author-new
```

The first bounded SDK gate freezes current production source in a private fixture,
adds only the factory and its explicit static resource ownership, and consumes
four `selected/v1` recipes: paired, Scion-only, second-only and empty. A paired
recipe is:

```json
{
  "schema_version": 1,
  "teamx_version": "v0.0.0",
  "profile": "core",
  "resource_variant": "selected/v1",
  "platforms": ["controlled-repo", "scion"]
}
```

This recipe works only with the frozen controlled fixture. It does not add a
product default, deployment dependency, release platform or runtime installer.
The gate binds source/SDK/candidate hashes, checks actual dependency and resource
inputs, retrieves resources over candidate HTTP, and opens those fetched bytes in
desktop/phone Chromium. `settings.mjs` supplies a fixed repository settings
consumer through the existing static assembly; its controls and state are owned
by that contribution. It is excluded with the provider.

The second bounded gate exports the account adapter verbatim into an independent
module, compiles production Room consumers against it via a private Go overlay,
and exercises member tools/notifications, durable input, original operation IDs,
unknown results, reopen, missing codec and cancellation/physical completion.
Browser and independent CLI checks use the same author declaration. Internal
repository contracts are not exported to satisfy this test.

Real platforms, models, Linux services, archives and M3.3's final 16-selection
matrix have separate acceptance gates. Earlier failed attempts are retained;
use a fresh output after changing source.

`--contributions-only --resume` reuses a retained immutable fixture/candidate,
re-verifies it with the SDK and runs smoke against a new isolated root. Earlier
receipts are renamed and retained. It never refreshes production source in that
fixture; use a fresh output after production source changes.
