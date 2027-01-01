//go:build darwin || linux

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/delivery"
)

func deliveryTestComposition(selected []string) delivery.Composition {
	c := delivery.DefaultComposition()
	c.Platforms = append([]string{}, selected...)
	slices.Sort(c.Platforms)
	c.Entries = []string{}
	for _, name := range c.Platforms {
		c.Entries = append(c.Entries, "github.com/go-aie/teamx/builtin/platforms/"+name)
	}
	identity := struct {
		Schema    int      `json:"schema_version"`
		Entries   []string `json:"entries"`
		Base      string   `json:"fixed_base"`
		Resources string   `json:"resource_variant"`
	}{1, c.Entries, c.FixedBase, c.ResourceVariant}
	raw, _ := json.Marshal(identity)
	c.ID, _ = serviceHash(bytes.NewReader(raw))
	c.Default = c.ID == delivery.DefaultComposition().ID
	return c
}
func deliveryTestManifest(t *testing.T, root string) map[string]any {
	t.Helper()
	var m map[string]any
	raw, err := os.ReadFile(filepath.Join(root, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err = json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}
func deliveryTestRelease(t *testing.T, selected []string, profile, version string) string {
	t.Helper()
	return deliveryReleaseWithComposition(t, deliveryTestComposition(selected), profile, version)
}
func deliveryReleaseWithComposition(t *testing.T, c delivery.Composition, profile, version string) string {
	t.Helper()
	return deliveryReleaseWithProgram(t, c, profile, version, "")
}
func deliveryReleaseWithProgram(t *testing.T, c delivery.Composition, profile, version, program string) string {
	t.Helper()
	root := serviceTestRelease(t, version)
	if program != "" {
		serviceTestFile(t, filepath.Join(root, "bin/teamx"), program, 0755)
	}
	plan, err := delivery.Resolve(profile, &c)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"glab", "lark-cli", "scn"} {
		os.Remove(filepath.Join(root, "bin", name))
	}
	deps := map[string]any{}
	for _, name := range plan.BundledDependencies {
		deps[name] = map[string]any{"expected_version": name + "-fixture"}
		runtime := name
		if name == "lark-cli" {
			runtime = "lark"
		}
		serviceTestFile(t, filepath.Join(root, "runtime", runtime, "payload"), "payload", 0644)
		if name != "node" && name != "dsh" {
			serviceTestFile(t, filepath.Join(root, "bin", name), "fixture-"+name, 0755)
		}
	}
	directory := filepath.Join(root, "share/teamx/build")
	for _, name := range []string{"recipe.json", "record.json"} {
		serviceTestFile(t, filepath.Join(directory, name), "{}\n", 0644)
	}
	digest := func(path string) string {
		t.Helper()
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		sum, err := serviceHash(f)
		if err != nil {
			t.Fatal(err)
		}
		return sum
	}
	programs := []map[string]string{}
	destinations := []string{"bin/teamx"}
	for _, program := range plan.Programs {
		serviceTestFile(t, filepath.Join(root, program.Destination), "helper", 0755)
		destinations = append(destinations, program.Destination)
	}
	for _, dest := range destinations {
		sum := digest(filepath.Join(root, dest))
		programs = append(programs, map[string]string{"destination": dest, "compiled_sha256": sum, "packaged_sha256": sum})
	}
	if err := writeServiceJSON(filepath.Join(directory, "record.json"), map[string]any{"binarySHA256": programs[0]["compiled_sha256"], "generatedSHA256": map[string]string{}}); err != nil {
		t.Fatal(err)
	}
	link := map[string]any{"schema_version": 1, "composition": c, "profile": profile, "target": deliveryTestManifest(t, root)["target"], "channel": "dev", "metadata": map[string]any{"version": version, "commit": "fixture", "dirty": false}, "recipe_sha256": digest(filepath.Join(directory, "recipe.json")), "build_record_sha256": digest(filepath.Join(directory, "record.json")), "binary_sha256": programs[0]["compiled_sha256"]}
	if err := writeServiceJSON(filepath.Join(directory, "manifest-link.json"), link); err != nil {
		t.Fatal(err)
	}
	build := map[string]any{}
	for k, v := range link {
		build[k] = v
	}
	build["packaging_contract"] = "delivery/v1"
	build["record_directory"] = "share/teamx/build"
	build["programs"] = programs
	m := deliveryTestManifest(t, root)
	m["composition"] = c
	m["delivery"] = plan
	m["profile"] = profile
	m["dependencies"] = deps
	m["build"] = build
	if err := writeServiceJSON(filepath.Join(root, "manifest.json"), m); err != nil {
		t.Fatal(err)
	}
	serviceTestChecksums(t, root)
	return root
}
func TestServiceDeliveryArchiveMatrixAndUpgradeBoundary(t *testing.T) {
	names := []string{"gitlab", "lark", "scion", "gmail"}
	for mask := range 1 << len(names) {
		t.Run(fmt.Sprint(mask), func(t *testing.T) {
			selected := []string{}
			for i, name := range names {
				if mask&(1<<i) != 0 {
					selected = append(selected, name)
				}
			}
			release := deliveryTestRelease(t, selected, "standard", "v1.0.0")
			current := deliveryTestComposition(selected)
			different := []string{}
			if len(selected) == 0 {
				different = []string{"scion"}
			}
			// Validate the actual release files for every selection. Repeat the
			// full upgrade only for empty, default, Gmail-only and full bundles.
			if len(selected) != 0 && !current.Default && !slices.Equal(selected, []string{"gmail"}) && len(selected) != len(names) {
				if _, err := verifyServiceRelease(release); err != nil {
					t.Fatal(err)
				}
				saved, err := serviceReleaseComposition(release)
				if err != nil || requireSameServiceComposition(current, saved) != nil {
					t.Fatal("release changed composition", saved, err)
				}
				if err := requireSameServiceComposition(saved, deliveryTestComposition(different)); err == nil || !strings.Contains(err.Error(), "cross-composition") {
					t.Fatalf("cross-composition accepted: %v", err)
				}
				return
			}
			root, _ := filepath.EvalSymlinks(t.TempDir())
			archive, sum := serviceTestArchive(t, release)
			installed, err := publishServiceArchive(root, archive, sum)
			if err != nil {
				t.Fatal(err)
			}
			if err = selectServiceRelease(root, installed); err != nil {
				t.Fatal(err)
			}
			p, err := installedServiceProgram(root, filepath.Base(installed))
			if err != nil || p.Composition == nil || p.Composition.ID != current.ID {
				t.Fatalf("record=%+v err=%v", p, err)
			}
			next := deliveryTestRelease(t, selected, "standard", "v1.1.0")
			archive, sum = serviceTestArchive(t, next)
			next, err = publishServiceArchive(root, archive, sum)
			if err != nil {
				t.Fatal("same-composition version update", err)
			}
			if err = selectServiceRelease(root, next); err != nil {
				t.Fatal(err)
			}
			archive, sum = serviceTestArchive(t, deliveryTestRelease(t, different, "standard", "v1.2.0"))
			before, _ := serviceInventory(root)
			if _, err = publishServiceArchive(root, archive, sum); err == nil || !strings.Contains(err.Error(), "cross-composition") {
				t.Fatalf("cross-composition accepted: %v", err)
			}
			after, _ := serviceInventory(root)
			if !reflect.DeepEqual(before, after) {
				t.Fatal("rejected archive changed installation")
			}
		})
	}
}

func TestServiceDeliverySameCompositionCannotSwitchProfile(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	c, err := delivery.ProductComposition("standard")
	if err != nil {
		t.Fatal(err)
	}
	for _, profile := range []string{"standard", "opencsg"} {
		archive, sum := serviceTestArchive(t, deliveryReleaseWithComposition(t, c, profile, "v1.2.3"))
		release, err := publishServiceArchive(root, archive, sum)
		if profile == "opencsg" {
			if err == nil || !strings.Contains(err.Error(), "cross-profile") {
				t.Fatal("custom cross-profile replacement admitted", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if err = selectServiceRelease(root, release); err != nil {
			t.Fatal(err)
		}
	}
}

func TestServiceDeliveryRejectsWrongContractAndSupply(t *testing.T) {
	for _, fault := range []string{"missing-cli", "missing-helper", "extra-cli", "extra-helper", "missing-dep", "extra-dep", "srt-inventory", "delivery-schema", "composition-schema", "composition-id", "default", "contract", "build-schema", "record", "helper-plan"} {
		t.Run(fault, func(t *testing.T) {
			root := deliveryTestRelease(t, []string{"scion"}, "standard", "v1.0.0")
			m := deliveryTestManifest(t, root)
			switch fault {
			case "missing-cli":
				os.Remove(filepath.Join(root, "bin/scn"))
			case "missing-helper":
				os.Remove(filepath.Join(root, "bin/teamx-scion"))
			case "extra-cli":
				serviceTestFile(t, filepath.Join(root, "bin/glab"), "extra", 0755)
			case "extra-helper":
				serviceTestFile(t, filepath.Join(root, "bin/teamx-gitlab"), "extra", 0755)
			case "missing-dep":
				delete(m["dependencies"].(map[string]any), "scn")
			case "extra-dep":
				m["dependencies"].(map[string]any)["glab"] = map[string]any{}
			case "srt-inventory":
				serviceTestFile(t, filepath.Join(root, "runtime/srt/package-lock.json"), "altered", 0644)
				m["execution_runtimes"] = map[string]any{"srt": map[string]any{"runtime_sha256": strings.Repeat("0", 64)}}
			case "delivery-schema":
				m["delivery"].(map[string]any)["schema_version"] = 2
			case "composition-schema":
				m["composition"].(map[string]any)["schema_version"] = 3
			case "composition-id":
				m["composition"].(map[string]any)["id"] = strings.Repeat("0", 64)
			case "default":
				m["composition"].(map[string]any)["default"] = true
			case "contract":
				m["build"].(map[string]any)["packaging_contract"] = "delivery/v2"
			case "build-schema":
				m["build"].(map[string]any)["schema_version"] = 2
			case "record":
				serviceTestFile(t, filepath.Join(root, "share/teamx/build/record.json"), "changed", 0644)
			case "helper-plan":
				m["build"].(map[string]any)["programs"] = m["build"].(map[string]any)["programs"].([]any)[:1]
			}
			if err := writeServiceJSON(filepath.Join(root, "manifest.json"), m); err != nil {
				t.Fatal(err)
			}
			serviceTestChecksums(t, root)
			if _, err := verifyServiceRelease(root); err == nil {
				t.Fatal("accepted", fault)
			}
		})
	}
	legacy := serviceTestRelease(t, "v1.0.0")
	if _, err := verifyServiceRelease(legacy); err != nil {
		t.Fatal(err)
	}
	os.Remove(filepath.Join(legacy, "bin/glab"))
	serviceTestChecksums(t, legacy)
	if _, err := verifyServiceRelease(legacy); err == nil {
		t.Fatal("legacy full missing glab accepted")
	}
}
func TestBundleDoctorSelectedDeliveryMatrix(t *testing.T) {
	names := []string{"gitlab", "lark", "scion"}
	cli := map[string]string{"gitlab": "glab", "lark": "lark-cli", "scion": "scn"}
	// For each profile, probe each CLI alone, all together and none.
	for _, selected := range [][]string{{}, {"gitlab"}, {"lark"}, {"scion"}, names} {
		for _, profile := range []string{"core", "standard"} {
			name := strings.Join(selected, "+")
			if name == "" {
				name = "empty"
			}
			t.Run(profile+"/"+name, func(t *testing.T) {
				root := deliveryTestRelease(t, selected, profile, "v1.0.0")
				home := t.TempDir()
				if err := initializeBundle(root, home); err != nil {
					t.Fatal(err)
				}
				host := t.TempDir()
				t.Setenv("PATH", host)
				log := filepath.Join(t.TempDir(), "probes")
				for _, name := range []string{"glab", "lark-cli", "scn"} {
					script := fmt.Sprintf("#!/bin/sh\necho %s >> %q\necho %s-fixture\n", name, log, name)
					serviceTestFile(t, filepath.Join(host, name), script, 0755)
					// A stray unselected package binary must not be probed either.
					serviceTestFile(t, filepath.Join(root, "bin", name), script, 0755)
				}
				var output bytes.Buffer
				_ = testApplication().bundleDoctor(root, filepath.Join(home, "config.toml"), &output)
				var report struct{ Checks []doctorCheck }
				if err := json.Unmarshal(output.Bytes(), &report); err != nil {
					t.Fatal(err)
				}
				checks := map[string]doctorCheck{}
				for _, check := range report.Checks {
					checks[check.Name] = check
				}
				if _, bad := checks["manifest"]; bad {
					t.Fatal(output.String())
				}
				probes, _ := os.ReadFile(log)
				for _, platform := range names {
					name := cli[platform]
					check, found := checks[name]
					want := slices.Contains(selected, platform)
					if found != want || strings.Contains(string(probes), name+"\n") != want {
						t.Fatalf("%s found=%v probes=%s", name, found, probes)
					}
					if want && (check.Required != (profile == "standard") || check.Status != "ok") {
						t.Fatalf("%+v", check)
					}
				}
			})
		}
	}
}
func TestServiceDeliveryRestoreAndOnlineRejectBeforeMutation(t *testing.T) {
	r := serviceTestRegistration(t)
	// Existing full backups continue to work, including independent recovery.
	source := filepath.Join(filepath.Dir(r.Home), "backup")
	if err := createServiceBackup(r, source); err != nil {
		t.Fatal(err)
	}
	b, err := readServiceBackupMetadata(t.Context(), source, r)
	if err != nil {
		t.Fatal(err)
	}
	custom := deliveryTestComposition([]string{"scion"})
	b.Registration.Composition = &custom
	if err = writeServiceJSON(filepath.Join(source, "backup.json"), b); err != nil {
		t.Fatal(err)
	}
	before, _ := serviceInventory(r.Home)
	if _, err = verifyServiceRestoreContext(t.Context(), source, r); err == nil || !strings.Contains(err.Error(), "cross-composition") {
		t.Fatal(err)
	}
	after, _ := serviceInventory(r.Home)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("restore preflight mutated data")
	}
	// Unknown versions are rejected before reading/replacing business state.
	b.Registration.Composition.SchemaVersion = 3
	if err = writeServiceJSON(filepath.Join(source, "backup.json"), b); err != nil {
		t.Fatal(err)
	}
	if _, err = verifyServiceRestoreContext(t.Context(), source, r); err == nil {
		t.Fatal("unknown backup composition accepted")
	}
	// No HTTP client is needed: custom online upgrade must reject before network.
	root, _ := filepath.EvalSymlinks(t.TempDir())
	release := deliveryTestRelease(t, []string{"scion"}, "standard", "v1.0.0")
	archive, sum := serviceTestArchive(t, release)
	installed, err := publishServiceArchive(root, archive, sum)
	if err != nil {
		t.Fatal(err)
	}
	if err = selectServiceRelease(root, installed); err != nil {
		t.Fatal(err)
	}
	if _, err = prepareServiceOnlineUpgrade(context.Background(), serviceRegistration{Root: root}, "latest", &bytes.Buffer{}, serviceReleaseClient{}); err == nil || !strings.Contains(err.Error(), "offline") {
		t.Fatal(err)
	}
}

// Optional local acceptance exercises the real default archive with the same
// service verifier, without registering an OS service or acquiring user data.
func TestServiceDeliveryRealArchive(t *testing.T) {
	archive := os.Getenv("TEAMX_DELIVERY_ARCHIVE")
	if archive == "" {
		t.Skip("set TEAMX_DELIVERY_ARCHIVE to an isolated native service archive")
	}
	f, err := os.Open(archive)
	if err != nil {
		t.Fatal(err)
	}
	sum, err := serviceHash(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	stage, _ := filepath.EvalSymlinks(t.TempDir())
	release, err := unpackServiceArchive(archive, stage, sum)
	if err != nil {
		t.Fatal(err)
	}
	id, err := verifyServiceRelease(release)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("verified real archive: %s sha256=%s", id, sum)
}

func TestServiceDeliveryCustomBackupRestoreIndependent(t *testing.T) {
	for _, selected := range [][]string{{}, {"scion"}} {
		t.Run(strings.Join(selected, "+")+"/restore", func(t *testing.T) {
			r := serviceTestRegistration(t)
			// Reuse the isolated home/config scaffold for a fresh custom installation.
			if err := os.RemoveAll(r.Root); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(r.Root, 0755); err != nil {
				t.Fatal(err)
			}
			c := deliveryTestComposition(selected)
			r.Composition = &c
			archive, sum := serviceTestArchive(t, deliveryTestRelease(t, selected, "standard", "v1.0.0"))
			release, err := publishServiceArchive(r.Root, archive, sum)
			if err != nil {
				t.Fatal(err)
			}
			if err := selectServiceRelease(r.Root, release); err != nil {
				t.Fatal(err)
			}
			serviceTestFile(t, filepath.Join(r.Home, "saved-body"), "preserved", 0600)
			source := filepath.Join(filepath.Dir(r.Root), "custom-backup")
			if err := createServiceBackup(r, source); err != nil {
				t.Fatal(err)
			}
			b, err := verifyServiceBackup(source, r)
			if err != nil {
				t.Fatal(err)
			}
			if b.Registration.Composition == nil || b.Registration.Composition.ID != c.ID || len(b.Programs) != 1 || b.Programs[0].Composition == nil || b.Programs[0].Composition.ID != c.ID {
				t.Fatal("composition lost in backup", b)
			}
			// Advance to another version, then lose the live program tree.
			archive, sum = serviceTestArchive(t, deliveryTestRelease(t, selected, "standard", "v1.1.0"))
			next, err := publishServiceArchive(r.Root, archive, sum)
			if err != nil {
				t.Fatal(err)
			}
			if err := selectServiceRelease(r.Root, next); err != nil {
				t.Fatal(err)
			}
			for _, sub := range []string{"programs", "releases"} {
				if err := os.RemoveAll(filepath.Join(r.Root, sub)); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.MkdirAll(filepath.Join(r.Root, "releases"), 0755); err != nil {
				t.Fatal(err)
			}
			if err := restoreServiceBackup(t.Context(), r, source); err != nil {
				t.Fatal(err)
			}
			restored, err := serviceCurrentComposition(r.Root)
			if err != nil || restored.ID != c.ID {
				t.Fatal(restored, err)
			}
			raw, err := os.ReadFile(filepath.Join(r.Home, "saved-body"))
			if err != nil || string(raw) != "preserved" {
				t.Fatal(string(raw), err)
			}
		})
	}
}

func TestServiceDeliveryLegacyBackupCannotCarryCustomRelease(t *testing.T) {
	r := serviceTestRegistration(t)
	source := filepath.Join(filepath.Dir(r.Home), "legacy-backup")
	createLegacyServiceTestBackup(t, r, source)
	var b serviceBackup
	if err := readSnapshot(filepath.Join(source, "backup.json"), &b, maxServiceBackupManifestBytes); err != nil {
		t.Fatal(err)
	}
	custom := deliveryTestRelease(t, []string{"scion"}, "standard", "v1.0.0")
	path := filepath.Join(source, "releases", b.Current)
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if err := copyServiceTree(custom, path); err != nil {
		t.Fatal(err)
	}
	var err error
	b.ReleaseAssets, err = serviceInventory(filepath.Join(source, "releases"))
	if err != nil {
		t.Fatal(err)
	}
	if err := writeServiceJSON(filepath.Join(source, "backup.json"), b); err != nil {
		t.Fatal(err)
	}
	before, _ := serviceInventory(r.Home)
	if err := restoreServiceBackup(t.Context(), r, source); err == nil || !strings.Contains(err.Error(), "cross-composition") {
		t.Fatal(err)
	}
	after, _ := serviceInventory(r.Home)
	if !reflect.DeepEqual(before, after) {
		t.Fatal("legacy cross-composition backup changed business data")
	}
}
func TestBundleDoctorRejectsMissingAndChangedSelectedHelper(t *testing.T) {
	for _, fault := range []string{"missing", "changed"} {
		t.Run(fault, func(t *testing.T) {
			root := deliveryTestRelease(t, []string{"scion"}, "core", "v1.0.0")
			home := t.TempDir()
			if err := initializeBundle(root, home); err != nil {
				t.Fatal(err)
			}
			if fault == "missing" {
				os.Remove(filepath.Join(root, "bin/teamx-scion"))
			} else {
				serviceTestFile(t, filepath.Join(root, "bin/teamx-scion"), "changed", 0755)
			}
			t.Setenv("PATH", t.TempDir())
			var output bytes.Buffer
			_ = testApplication().bundleDoctor(root, filepath.Join(home, "config.toml"), &output)
			var report struct{ Checks []doctorCheck }
			if err := json.Unmarshal(output.Bytes(), &report); err != nil {
				t.Fatal(err)
			}
			for _, check := range report.Checks {
				if check.Name == "helpers" && check.Required && check.Status == "invalid" {
					return
				}
			}
			t.Fatal("missing/changed helper accepted", output.String())
		})
	}
}
