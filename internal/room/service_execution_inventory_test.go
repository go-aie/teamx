//go:build darwin || linux

package room

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/agent/srt"
	"github.com/pelletier/go-toml/v2"
)

func TestExecutionInventoryHandlesSettledOpenWithoutBackend(t *testing.T) {
	for _, mode := range []string{"settled", "missing-opening", "missing-settlement", "bad-opening", "bad-settlement", "missing-lock", "locked", "symlink-opening", "corrupt-backend", "null-backend", "legacy-model"} {
		t.Run(mode, func(t *testing.T) {
			r := serviceTestRegistration(t)
			r.Execution = "srt"
			var cfg startupConfig
			raw, err := os.ReadFile(filepath.Join(r.Home, "config.toml"))
			if err != nil {
				t.Fatal(err)
			}
			if err := toml.Unmarshal(raw, &cfg); err != nil {
				t.Fatal(err)
			}
			physical, err := filepath.EvalSymlinks(cfg.Runtime.DSH.BinaryPath)
			if err != nil {
				t.Fatal(err)
			}
			release := filepath.Base(filepath.Dir(filepath.Dir(physical)))
			serviceTestFile(t, filepath.Join(r.Home, "execution", release+".json"), executionJSON(t, srt.Config{SchemaVersion: 2}), 0600)
			state := historyRoom(0, "")
			serviceTestFile(t, filepath.Join(r.Home, "data/room.json"), executionJSON(t, state), 0600)
			member := state.Members[0]
			id := MemberIdentity{RoomIdentity: state.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}
			base := filepath.Join(r.Home, "data/agents", id.MembershipID)
			generation := filepath.Join(base, "session.json.dsh")
			serviceTestFile(t, filepath.Join(base, "session.json"), executionJSON(t, agent.Reference{Version: 1, MemberIdentity: id, Directory: "session.json.dsh"}), 0600)
			serviceTestFile(t, filepath.Join(generation, "opening.json"), `{"version":1}`, 0600)
			serviceTestFile(t, filepath.Join(generation, "settled.json"), `{"version":1}`, 0600)
			serviceTestFile(t, filepath.Join(generation, ".lock"), "", 0600)
			switch mode {
			case "missing-opening":
				err = os.Remove(filepath.Join(generation, "opening.json"))
			case "missing-settlement":
				err = os.Remove(filepath.Join(generation, "settled.json"))
			case "missing-lock":
				err = os.Remove(filepath.Join(generation, ".lock"))
			case "bad-opening":
				serviceTestFile(t, filepath.Join(generation, "opening.json"), `{"version":2}`, 0600)
			case "bad-settlement":
				serviceTestFile(t, filepath.Join(generation, "settled.json"), `{"version":1,"unknown":true}`, 0600)
			case "corrupt-backend":
				serviceTestFile(t, filepath.Join(generation, "backend.json"), "{", 0600)
			case "null-backend":
				serviceTestFile(t, filepath.Join(generation, "backend.json"), "null", 0600)
			case "symlink-opening":
				err = os.Remove(filepath.Join(generation, "opening.json"))
				if err == nil {
					err = os.Symlink(filepath.Join(generation, "settled.json"), filepath.Join(generation, "opening.json"))
				}
			case "locked":
				lock, openErr := os.OpenFile(filepath.Join(generation, ".lock"), os.O_RDWR, 0)
				if openErr != nil {
					t.Fatal(openErr)
				}
				defer lock.Close()
				err = syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
			case "legacy-model":
				identity := &agent.ExecutionIdentity{Kind: "srt", Version: "1", RuntimeSHA256: strings.Repeat("a", 64)}
				serviceTestFile(t, filepath.Join(base, "session.json.dsh.model.json"), executionJSON(t, map[string]any{"execution": identity, "binaryPath": cfg.Runtime.DSH.BinaryPath}), 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			before := map[string]string{}
			entries, err := os.ReadDir(generation)
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				data, err := os.ReadFile(filepath.Join(generation, entry.Name()))
				if err != nil {
					t.Fatal(err)
				}
				before[entry.Name()] = string(data)
			}
			inventory, err := serviceExecutionDependenciesAt(r, r.Home, "", nil)
			if mode == "settled" || mode == "legacy-model" {
				if err != nil {
					t.Fatal(err)
				}
				if mode == "legacy-model" {
					if len(inventory.Dependencies) != 1 || checkExecutionInventory(inventory) == nil {
						t.Fatal("settled open hid legacy frozen model", inventory)
					}
				} else if err := checkExecutionInventory(inventory); err != nil {
					t.Fatal(err)
				}
				if err := dsh.CheckResume(generation); err == nil {
					t.Fatal("inventory authorized original Session resume")
				}
			} else if err == nil {
				t.Fatal("unsafe failed-open state passed inventory", mode)
			}
			after, err := os.ReadDir(generation)
			if err != nil {
				t.Fatal(err)
			}
			if len(after) != len(before) {
				t.Fatal("inventory created or removed metadata")
			}
			for _, entry := range after {
				data, err := os.ReadFile(filepath.Join(generation, entry.Name()))
				if err != nil || string(data) != before[entry.Name()] {
					t.Fatal("inventory modified execution metadata", entry.Name(), err)
				}
			}
		})
	}
}

func executionJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestExecutionDependenciesExcludeAuditAndReportArchivedReceipts(t *testing.T) {
	r := serviceTestRegistration(t)
	r.Execution = "srt"
	var c startupConfig
	raw, err := os.ReadFile(filepath.Join(r.Home, "config.toml"))
	if err != nil {
		t.Fatal(err)
	}
	if err := toml.Unmarshal(raw, &c); err != nil {
		t.Fatal(err)
	}
	physical, err := filepath.EvalSymlinks(c.Runtime.DSH.BinaryPath)
	if err != nil {
		t.Fatal(err)
	}
	releaseName := filepath.Base(filepath.Dir(filepath.Dir(physical)))
	// Only Linux can project a managed descriptor against the host ABI.
	config := srt.Config{SchemaVersion: 1}
	if runtime.GOOS == "linux" {
		config = srt.Config{SchemaVersion: 2, HostLibraries: []srt.Artifact{{Path: "/lib/example", SHA256: strings.Repeat("a", 64)}}}
	}
	serviceTestFile(t, filepath.Join(r.Home, "execution", releaseName+".json"), executionJSON(t, config), 0600)

	catalog := modelTestCatalog()
	entry := catalog.Entries[0]
	c.Models = &catalog
	data, err := toml.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Home, "config.toml"), data, 0600); err != nil {
		t.Fatal(err)
	}
	result, _ := successfulModelProbe(t.Context(), dsh.Options{BinaryPath: c.Runtime.DSH.BinaryPath})
	result.Identity.Execution = &agent.ExecutionIdentity{Kind: "srt", Version: srt.Version, RuntimeSHA256: strings.Repeat("a", 64)}
	receipt := probedModelValidation(entry, result)
	receipt.ExecutionRuntime.Execution.RuntimeSHA256 = strings.Repeat("b", 64)
	receipt.ExecutionRuntime.Execution.CompatibilitySHA256 = strings.Repeat("c", 64)
	if runtime.GOOS == "linux" {
		id, err := srt.ProjectCompatibility(config)
		if err != nil {
			t.Fatal(err)
		}
		receipt.ExecutionRuntime.Execution = &id
	}
	credentials, err := newModelCredentials(r.Home)
	if err != nil {
		t.Fatal(err)
	}
	if err := saveModelValidation(credentials.dir, receipt); err != nil {
		t.Fatal(err)
	}
	// An audit generation has an old execution but no current session reference.
	serviceTestFile(t, filepath.Join(r.Home, "data/agents/retired/session.json.dsh/backend.json"), executionJSON(t, map[string]any{"execution": result.Identity.Execution, "binaryPath": c.Runtime.DSH.BinaryPath}), 0600)
	state := historyRoom(0, "")
	if err := writeServiceJSON(filepath.Join(r.Home, "data/room.json"), state); err != nil {
		t.Fatal(err)
	}
	// Removed memberships have no authority even if their old reference remains.
	serviceTestFile(t, filepath.Join(r.Home, "data/agents/retired/session.json"), `{"obsolete":"audit"}`, 0600)
	inventory, err := serviceExecutionDependenciesAt(r, r.Home, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS == "linux" && (inventory.Checked != 1 || len(inventory.Incompatible) != 0) {
		t.Fatal("expected one compatible current receipt", inventory)
	}
	if len(inventory.Dependencies) != 0 {
		t.Fatal("audit facts became executable roots", inventory)
	}
	receipt.ExecutionRuntime = nil
	if err := saveModelValidation(credentials.dir, receipt); err != nil {
		t.Fatal(err)
	}
	if err := writeServiceJSON(filepath.Join(r.Home, "spaces.json"), spaceDirectory{Version: 1, Spaces: []SpaceRecord{{ID: "archived", Status: "archived", Roots: spaceRoots{Home: r.Home}}}}); err != nil {
		t.Fatal(err)
	}
	inventory, err = serviceExecutionDependenciesAt(r, r.Home, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(inventory.Dependencies) != 1 || inventory.Dependencies[0].Status != "archived" || inventory.Dependencies[0].RuntimeSHA256 != result.Identity.Execution.RuntimeSHA256 {
		t.Fatal(inventory)
	}
	// Corrupt present data is a blocker, never treated as a missing receipt.
	serviceTestFile(t, filepath.Join(r.Home, "model-validations", entry.executionDigest()+".json"), "{", 0600)
	if _, err := serviceExecutionDependenciesAt(r, r.Home, "", nil); err == nil {
		t.Fatal("corrupt reference omitted")
	}
}
