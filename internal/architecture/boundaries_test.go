package architecture_test

import (
	"encoding/json"
	"io"
	"os/exec"
	"strings"
	"testing"
)

// Inspect production dependencies, not test imports: Room tests deliberately
// use the frozen comparison fixtures. Existing platform and workspace tests
// enforce their more detailed capability boundaries separately.
func TestProductionImportBoundaries(t *testing.T) {
	cmd := exec.Command("go", "list", "-deps", "-json", "./cmd/...", "./internal/...", "./tools/...", "./boot/...", "./builtin/application/...", "./extension", "./platform/...", "./builtin/platforms/...", "./builtin/modelrouting/...")
	cmd.Dir = "../.."
	out, err := cmd.Output()
	if err != nil {
		t.Fatal("cannot inspect production package graph:", err)
	}
	const root = "github.com/go-aie/teamx/internal/"
	within := func(path, prefix string) bool { return path == prefix || strings.HasPrefix(path, prefix+"/") }
	decoder := json.NewDecoder(strings.NewReader(string(out)))
	checked := map[string]bool{}
	for {
		var pkg struct {
			ImportPath string
			Imports    []string
			Deps       []string
		}
		if err := decoder.Decode(&pkg); err == io.EOF {
			break
		} else if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(pkg.ImportPath, "github.com/go-aie/teamx/") || within(pkg.ImportPath, root+"inputstreamtest") || within(pkg.ImportPath, root+"testutil") {
			continue
		}
		checked[pkg.ImportPath] = true
		lower := false
		for _, name := range []string{"inputstream", "agent/dsh", "platform", "workspace", "calendar", "conversation", "identity", "persistence", "computer"} {
			lower = lower || within(pkg.ImportPath, root+name)
		}
		service := strings.HasPrefix(pkg.ImportPath, root+"app/")
		pureLark := pkg.ImportPath == root+"platform/lark/types"
		pureScion := pkg.ImportPath == root+"platform/scion/types" || pkg.ImportPath == root+"workspace/scion/config"
		pureTasks := pkg.ImportPath == root+"app/collaboration/taskapi"
		pureCode := pkg.ImportPath == root+"app/collaboration/codeapi"
		if pureTasks || pureCode {
			for _, imported := range pkg.Imports {
				if imported != "context" && imported != "errors" && imported != "time" &&
					!(pureTasks && imported == root+"app/collaboration/codeapi") {
					t.Errorf("%s contains a runtime or non-contract dependency: %s", pkg.ImportPath, imported)
				}
			}
		}
		if pureScion || pureLark {
			for _, imported := range pkg.Imports {
				if within(imported, "os") || within(imported, "syscall") {
					t.Errorf("pure platform contract imports I/O package: %s imports %s", pkg.ImportPath, imported)
				}
			}
		}
		for _, dep := range pkg.Deps {
			forbidden := within(dep, root+"inputstreamtest") || within(dep, root+"testutil")
			if pkg.ImportPath == "github.com/go-aie/teamx/cmd/teamx-worker" {
				forbidden = forbidden || within(dep, root+"room") || within(dep, root+"web") ||
					within(dep, root+"app") || within(dep, root+"platform") || within(dep, root+"agent/dsh") ||
					within(dep, root+"collaboration/workerlink/server") || within(dep, "github.com/go-aie/teamx/builtin/platforms") ||
					within(dep, "github.com/go-aie/teamx/builtin/agents/dsh")
			}
			if within(pkg.ImportPath, root+"execution/command") {
				// The command contract/reaper owns OS resources only, never a
				// provider, Room, DSH, account or business lifecycle.
				forbidden = forbidden || strings.HasPrefix(dep, "github.com/go-aie/teamx/")
			}
			if within(pkg.ImportPath, root+"app/collaboration") {
				forbidden = forbidden || nativeProvider(dep) != "" ||
					within(dep, root+"agent/dsh") || within(dep, root+"web") ||
					within(dep, root+"app/platforms") || within(dep, "github.com/go-aie/teamx/agent")
			}
			// Catalog and selected native adapters may reference pure consumer
			// contracts, never the collaboration owner or its execution runtime.
			if within(pkg.ImportPath, root+"app/platforms") || nativeProvider(pkg.ImportPath) != "" {
				forbidden = forbidden || within(dep, root+"app/collaboration") &&
					dep != root+"app/collaboration/taskapi" && dep != root+"app/collaboration/codeapi"
			}
			// The selected entry and local verifier have no implicit provider.
			const app = "github.com/go-aie/teamx/builtin/application/"
			const selected = "github.com/go-aie/teamx/boot/selected"
			if within(pkg.ImportPath, root+"room") || within(pkg.ImportPath, root+"app/deployment") ||
				within(pkg.ImportPath, root+"app/extensions") || within(pkg.ImportPath, root+"modelrouting") ||
				pkg.ImportPath == selected || pkg.ImportPath == app+"auth/local" {
				forbidden = forbidden || within(dep, root+"opencsg") || strings.HasPrefix(dep, app) || within(dep, root+"authn/opencsg")
			}
			// Auto may share the pure target constant.
			if within(pkg.ImportPath, "github.com/go-aie/teamx/builtin/modelrouting") {
				forbidden = forbidden || within(dep, root+"authn/opencsg") || strings.HasPrefix(dep, app)
			}
			if pkg.ImportPath == app+"auth/opencsg" {
				forbidden = forbidden || within(dep, root+"authn/opencsg/gateway") || within(dep, app+"model-gateway")
			}
			if pkg.ImportPath == app+"model-gateway/opencsg" {
				forbidden = forbidden || dep == root+"authn/opencsg" || within(dep, app+"auth")
			}
			// The default CLI and core must be usable without any optional routing provider.
			if pkg.ImportPath == "github.com/go-aie/teamx/cmd/teamx" || pkg.ImportPath == "github.com/go-aie/teamx/boot" ||
				within(pkg.ImportPath, root+"room") || within(pkg.ImportPath, root+"agent/dsh") || within(pkg.ImportPath, root+"app/extensions") {
				forbidden = forbidden || within(dep, "github.com/go-aie/teamx/builtin/modelrouting")
			}
			// M3 freezes a provider-free core closure, including native values,
			// settings and OAuth helpers. Historical wire values live in neutral
			// contracts; moving algorithms into a value package is no exception.
			if pkg.ImportPath == "github.com/go-aie/teamx/boot" ||
				pkg.ImportPath == "github.com/go-aie/teamx/extension" ||
				within(pkg.ImportPath, "github.com/go-aie/teamx/platform") ||
				within(pkg.ImportPath, root+"room") ||
				within(pkg.ImportPath, root+"app/extensions") ||
				within(pkg.ImportPath, root+"app/platforms") ||
				within(pkg.ImportPath, root+"app/platformtools") ||
				within(pkg.ImportPath, root+"platform/registry") {
				forbidden = forbidden || within(dep, "github.com/go-aie/teamx/builtin/platforms") || nativeProvider(dep) != ""
			}
			if within(pkg.ImportPath, root+"app/platforms") || within(pkg.ImportPath, root+"app/platformtools") || within(pkg.ImportPath, root+"platform/registry") {
				forbidden = forbidden || within(dep, "github.com/go-aie/teamx/builtin")
			}
			if pureScion || pureLark {
				// net/url is deterministic parsing (its fmt dependency includes
				// os); actual networking, process execution and native code are not.
				forbidden = forbidden || (strings.Contains(strings.Split(dep, "/")[0], ".") && !(pkg.ImportPath == root+"workspace/scion/config" && dep == root+"workspace") && !(pureLark && (dep == root+"platform" || dep == root+"identity"))) ||
					dep == "net" || within(dep, "net/http") || within(dep, "os/exec")
			}
			if pkg.ImportPath == root+"platform/gitlab/types" {
				// Selected native values remain pure; they are excluded with their
				// provider from trimmed products, just like native algorithms.
				forbidden = forbidden || strings.HasPrefix(dep, "github.com/go-aie/teamx/") ||
					within(dep, "net") || within(dep, "os") || within(dep, "syscall")
			}
			// Every factory and native package stays independent of other
			// providers, including Gmail and provider-owned authorization helpers.
			if provider := nativeProvider(pkg.ImportPath); provider != "" {
				other := nativeProvider(dep)
				forbidden = forbidden || dep == "github.com/go-aie/teamx/builtin/platforms" || (other != "" && other != provider)
			}
			if pkg.ImportPath == root+"computer" || within(pkg.ImportPath, root+"room") {
				forbidden = forbidden || within(dep, root+"computer/aio")
			}
			if within(pkg.ImportPath, root+"identity") {
				forbidden = forbidden || strings.HasPrefix(dep, root)
			}
			if lower || service {
				for _, name := range []string{"room", "server", "transport", "cli"} {
					forbidden = forbidden || within(dep, root+name)
				}
				forbidden = forbidden || dep == root+"app"
			}
			if lower {
				forbidden = forbidden || within(dep, root+"app")
			}
			if within(pkg.ImportPath, root+"app/history") {
				forbidden = forbidden || within(dep, root+"app/inputs")
			}
			if within(pkg.ImportPath, root+"app/inbox") {
				forbidden = forbidden || within(dep, root+"app/agents")
			}
			if forbidden {
				t.Errorf("production boundary crossed: %s depends on %s", pkg.ImportPath, dep)
			}
		}
	}
	if !checked[root+"execution/command"] {
		t.Error("production graph missing command execution")
	}
	for _, name := range []string{"cmd/teamx", "boot/selected", "builtin/application/auth/local", "builtin/application/auth/opencsg", "builtin/application/model-gateway/opencsg", "internal/room", "internal/app/deployment", "builtin/modelrouting/opencsg", "internal/identity", "internal/persistence", "internal/app/agents", "internal/app/platforms", "internal/app/platformtools", "internal/app/collaboration/taskapi", "internal/app/collaboration/codeapi", "internal/inputstream", "internal/agent/dsh", "internal/platform", "internal/platform/gitlab/types", "internal/platform/lark/types", "internal/platform/scion/types", "internal/workspace/scion/config", "internal/workspace", "internal/calendar"} {
		if !checked["github.com/go-aie/teamx/"+name] {
			t.Errorf("production graph missing %s", name)
		}
	}
}

// Include provider-specific value and authorization packages, not just roots.
func nativeProvider(path string) string {
	const base = "github.com/go-aie/teamx/"
	for _, provider := range []string{"gitlab", "lark", "scion", "gmail"} {
		for _, suffix := range []string{"builtin/platforms/" + provider, "internal/app/builtinplatforms/" + provider,
			"internal/platform/" + provider, "internal/platform/" + provider + "oauth", "internal/platform/" + provider + "auth"} {
			prefix := base + suffix
			if path == prefix || strings.HasPrefix(path, prefix+"/") {
				return provider
			}
		}
	}
	if path == base+"internal/workspace/scion" || strings.HasPrefix(path, base+"internal/workspace/scion/") {
		return "scion"
	}
	return ""
}
