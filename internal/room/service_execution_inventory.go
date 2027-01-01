//go:build darwin || linux

package room

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/srt"
)

// Executable dependencies differ from program-retention references: historical
// generations and a normalized receipt's Result are audit, not legacy roots.
type serviceExecutionDependency struct {
	Object        string `json:"object"`
	Space         string `json:"space"`
	Status        string `json:"status"`
	Release       string `json:"release"`
	RuntimeSHA256 string `json:"runtime_sha256"`
	ModelID       string `json:"model_id,omitempty"`
	ValidatedDSH  string `json:"validated_dsh,omitempty"`
	Reason        string `json:"reason,omitempty"`
}
type serviceExecutionInventory struct {
	Checked             int                          `json:"checked_identities"`
	CheckedModelTargets int                          `json:"checked_model_targets"`
	TargetDSH           string                       `json:"target_dsh,omitempty"`
	Incompatible        []serviceExecutionDependency `json:"incompatible_dependencies"`
	Dependencies        []serviceExecutionDependency `json:"legacy_dependencies"`
	Descriptors         []string                     `json:"descriptors"`
	LegacyDescriptors   []string                     `json:"legacy_descriptors"`
}

// A verified backup is inspected through its private staged Home. Persisted
// absolute paths retain their original meaning, without consulting live data.
func serviceExecutionDependenciesAt(r serviceRegistration, homePath, currentRelease string, target *serviceModelTarget) (serviceExecutionInventory, error) {
	originalHome := r.Home
	r.Home = homePath
	locate := func(name string) (string, error) {
		if !filepath.IsAbs(name) || filepath.Clean(name) != name || !pathWithin(originalHome, name) {
			return "", errors.New("execution metadata outside original Home")
		}
		rel, err := filepath.Rel(originalHome, name)
		if err != nil {
			return "", err
		}
		return filepath.Join(r.Home, rel), nil
	}

	inventory := serviceExecutionInventory{Incompatible: []serviceExecutionDependency{}, Dependencies: []serviceExecutionDependency{}, Descriptors: []string{}}
	if r.Execution != "srt" {
		return inventory, nil
	}
	type reference struct {
		dependency serviceExecutionDependency
		identity   agent.ExecutionIdentity
	}
	references := make(map[string][]reference)
	// Only catalog receipts can be reused for a new generation. Never project
	// a frozen Session or a pending operation onto the candidate release.
	models := make(map[string]serviceModelProbe)
	if target != nil {
		inventory.TargetDSH = target.version
	}
	type home struct{ path, space, status string }
	homes := []home{{r.Home, "deployment", "active"}}
	var directory spaceDirectory
	readDirectory := func() error {
		if r.Home != originalHome {
			return readSnapshot(filepath.Join(r.Home, "spaces.json"), &directory, maxPrivateFileBytes)
		}
		return readIdentitySnapshotForUID(filepath.Join(r.Home, "spaces.json"), &directory, uint32(r.UID))
	}
	if err := readDirectory(); err == nil {
		if directory.Version != 1 {
			return inventory, ErrVersion
		}
		for _, space := range directory.Spaces {
			mapped, err := locate(space.Roots.Home)
			if err != nil {
				return inventory, err
			}
			space.Roots.Home = mapped
			if !pathWithin(r.Home, space.Roots.Home) {
				return inventory, errors.New("external Space home cannot be maintained")
			}
			if space.Roots.Home == r.Home {
				homes[0].space, homes[0].status = space.ID, space.Status
				continue
			}
			homes = append(homes, home{space.Roots.Home, space.ID, space.Status})
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return inventory, err
	}
	descriptor := func(release string) error {
		if release == "" || filepath.Base(release) != release || release == "." || release == ".." {
			return ErrIdentity
		}
		name := filepath.Join(r.Home, "execution", release+".json")
		if !slices.Contains(inventory.Descriptors, name) {
			inventory.Descriptors = append(inventory.Descriptors, name)
		}
		return nil
	}
	releaseOf := func(binary string) (string, error) {
		if !filepath.IsAbs(binary) || filepath.Clean(binary) != binary {
			return "", ErrIdentity
		}
		physical := binary
		if r.Home != originalHome && currentRelease != "" {
			if rel, err := filepath.Rel(filepath.Join(r.Root, "current"), binary); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				physical = filepath.Join(r.Root, "releases", currentRelease, rel)
			}
		}
		if r.Home == originalHome {
			var err error
			physical, err = filepath.EvalSymlinks(binary)
			if err != nil {
				return "", err
			}
		}
		rel, err := filepath.Rel(filepath.Join(r.Root, "releases"), physical)
		if err != nil || strings.HasPrefix(rel, "..") || !strings.Contains(rel, string(filepath.Separator)) {
			return "", errors.New("execution reference is outside managed releases")
		}
		return strings.Split(rel, string(filepath.Separator))[0], nil
	}
	for _, h := range homes {
		if err := servicePhysicalDirectory(h.path); err != nil {
			return inventory, err
		}
		data, err := os.ReadFile(filepath.Join(h.path, "config.toml"))
		if err != nil {
			return inventory, err
		}
		c, err := decodeStartupConfig(filepath.Join(h.path, "config.toml"), data)
		if err != nil {
			return inventory, err
		}
		if c.Runtime != nil && c.Runtime.DSH.BinaryPath != "" {
			release, err := releaseOf(c.Runtime.DSH.BinaryPath)
			if err != nil {
				return inventory, err
			}
			if err = descriptor(release); err != nil {
				return inventory, err
			}
		}
		if h.path == r.Home && c.profile {
			release := currentRelease
			if r.Home == originalHome {
				release, err = serviceCurrentName(r.Root)
				if err != nil {
					return inventory, err
				}
			}
			if err := descriptor(release); err != nil {
				return inventory, err
			}
		}
		if h.path == r.Home && c.Deployment.Execution.Manifest != "" {
			name, err := locate(c.Deployment.Execution.Manifest)
			if err != nil {
				return inventory, err
			}
			if filepath.Dir(name) != filepath.Join(r.Home, "execution") {
				return inventory, errors.New("execution descriptor outside managed directory")
			}
			if !slices.Contains(inventory.Descriptors, name) {
				inventory.Descriptors = append(inventory.Descriptors, name)
			}
		}
		var collect func(any, string) error
		collect = func(value any, object string) error {
			switch v := value.(type) {
			case map[string]any:
				binary, _ := v["binary_path"].(string)
				if binary == "" {
					binary, _ = v["binaryPath"].(string)
				}
				if binary != "" {
					release, err := releaseOf(binary)
					if err != nil {
						return err
					}
					if err := descriptor(release); err != nil {
						return err
					}
				}
				// RuntimeIdentity and backend.json carry their own launcher; do not infer
				// one profile from another pending target in the same operation.
				raw, hasExecution := v["execution"]
				if hasExecution && raw != nil {
					encoded, _ := json.Marshal(raw)
					var id agent.ExecutionIdentity
					if err := json.Unmarshal(encoded, &id); err != nil {
						return err
					}
					if id.Kind == "srt" {
						if err := agent.CheckExecutionCompatibility(&id, &id); err != nil {
							return err
						}
						binary, _ := v["binary_path"].(string)
						if binary == "" {
							binary, _ = v["binaryPath"].(string)
						}
						release, err := releaseOf(binary)
						if err != nil {
							return err
						}
						if err = descriptor(release); err != nil {
							return err
						}
						dependency := serviceExecutionDependency{Object: object, Space: h.space, Status: h.status, Release: release, RuntimeSHA256: id.RuntimeSHA256}
						if id.CompatibilitySHA256 == "" {
							inventory.Dependencies = append(inventory.Dependencies, dependency)
						} else if currentRelease == "" {
							// A restore selects the backup's own executable, not this inspector.
							references[release] = append(references[release], reference{dependency, id})
						}
					}
				}
				for key, child := range v {
					if key != "execution" {
						if err := collect(child, object); err != nil {
							return err
						}
					}
				}
			case []any:
				for _, child := range v {
					if err := collect(child, object); err != nil {
						return err
					}
				}
			}
			return nil
		}
		read := func(name string, optional bool) (map[string]any, error) {
			return readServiceExecutionMetadata(r.Home, name, optional)
		}
		scan := func(name string, optional bool) error {
			v, err := read(name, optional)
			if err != nil {
				return err
			}
			return collect(v, name)
		}
		scanSessionBackend := func(dir string) error {
			if v, err := read(filepath.Join(dir, "remote.json"), true); err != nil {
				return err
			} else if v != nil {
				return (remoteFactory{}).CheckReset(dir)
			}
			if v, err := read(filepath.Join(dir, "codex.json"), true); err != nil {
				return err
			} else if v != nil {
				return localCodexFactory().CheckReset(dir)
			}
			name := filepath.Join(dir, "backend.json")
			v, err := read(name, false)
			if err == nil {
				if v == nil {
					return errors.New("invalid backend reference during maintenance")
				}
				return collect(v, name)
			}
			if !errors.Is(err, os.ErrNotExist) {
				return err
			}
			// An open can fail and physically settle before it publishes a
			// backend reference. Its frozen model is still scanned above; no
			// original backend can be resumed. This only permits maintenance,
			// never replay or bypass of the Room's recovery/action gates.
			for _, marker := range []string{"opening.json", "settled.json"} {
				value, err := read(filepath.Join(dir, marker), false)
				if err != nil {
					return err
				}
				if len(value) != 1 || value["version"] != float64(1) {
					return errors.New("invalid failed-open settlement marker")
				}
			}
			// CheckReset takes the original execution lock. Require its
			// existing regular file so this inventory cannot create metadata.
			info, err := os.Lstat(filepath.Join(dir, ".lock"))
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return errors.New("failed-open execution lock must be a regular file")
			}
			return defaultBackendFactory.CheckReset(dir)
		}
		currentLauncher := filepath.Join(r.Root, "current/bin/dsh")
		followsCurrent := c.Runtime != nil && c.Runtime.DSH.BinaryPath == currentLauncher
		if c.Models != nil {
			for _, entry := range c.Models.Entries {
				name := filepath.Join(h.path, "model-validations", entry.executionDigest()+".json")
				v, err := read(name, true)
				if err != nil {
					return inventory, err
				}
				if v == nil {
					continue
				}
				var receipt modelValidation
				b, _ := json.Marshal(v)
				if err := json.Unmarshal(b, &receipt); err != nil {
					return inventory, err
				}
				if !modelValidationMatches(entry, receipt) {
					return inventory, errors.New("invalid model receipt during maintenance")
				}
				checkTarget := target != nil && followsCurrent && !entry.PendingDeletion
				if receipt.ExecutionRuntime != nil {
					runtime, err := receipt.executionRuntime()
					if err != nil {
						return inventory, err
					}
					if checkTarget {
						if runtime.Execution == nil || runtime.Execution.Kind != "srt" {
							return inventory, fmt.Errorf("Space %s 的模型 %s 缺少 SRT 验证身份，文件 %q", h.space, entry.ID, name)
						}
						models[name] = serviceModelProbe{id: entry.ID, runtime: agent.RuntimeIdentity(runtime), args: c.Runtime.DSH.BinaryArgs}
					}
					v = map[string]any{"execution_runtime": v["execution_runtime"]}
				} else {
					// Preserve legacy reporting for unprepared SRT identities.
					id := receipt.Result.Identity.Execution
					if checkTarget && (id == nil || id.Kind != "srt" || id.CompatibilitySHA256 != "") {
						return inventory, fmt.Errorf("Space %s 的模型 %s 缺少 SRT execution_runtime，文件 %q", h.space, entry.ID, name)
					}
					v = map[string]any{"result": v["result"]}
				}
				if err := collect(v, name); err != nil {
					return inventory, err
				}
			}
		}
		dataRoot := filepath.Join(h.path, "data")
		if c.Server.DataDir != nil {
			if filepath.IsAbs(*c.Server.DataDir) {
				dataRoot, err = locate(*c.Server.DataDir)
				if err != nil {
					return inventory, err
				}
			} else {
				dataRoot = configPath(h.path, *c.Server.DataDir)
			}
		}
		if !pathWithin(r.Home, dataRoot) {
			return inventory, errors.New("external data root cannot be maintained")
		}
		checkRoom := func(room *teamRuntime, object string) error {
			if target != nil && !target.matchesRoom(currentLauncher, c.Runtime, room) {
				return fmt.Errorf("Space %s 与 Room %q 的 DSH 启动路径或参数在切换 current 后不一致，请核对受管模型配置", h.space, object)
			}
			return nil
		}
		// The index contains authorized creation/workspace targets. Completed
		// workspace operations no longer retain executable compatibility branches.
		indexPath := filepath.Join(dataRoot, "rooms.json")
		v, err := read(indexPath, true)
		if err != nil {
			return inventory, err
		}
		var indexedRooms map[string]bool
		if v != nil {
			var index roomsIndex
			b, _ := json.Marshal(v)
			if err := json.Unmarshal(b, &index); err != nil {
				return inventory, err
			}
			indexedRooms = map[string]bool{}
			for _, record := range index.Rooms {
				if !safeMembershipID(record.RoomID) {
					return inventory, ErrIdentity
				}
				indexedRooms[record.RoomID] = true
				if record.Initialization != nil {
					if err := checkRoom(record.Initialization.Config.Runtime, indexPath+"#"+record.RoomID); err != nil {
						return inventory, err
					}
					for _, resource := range record.Initialization.Resources {
						if strings.HasSuffix(resource.Path, ".model.json") {
							var value any
							if len(resource.Data) > int(maxPrivateFileBytes) {
								return inventory, ErrCapacity
							}
							if err := json.Unmarshal(resource.Data, &value); err != nil {
								return inventory, err
							}
							if err := collect(value, indexPath+"#"+record.RoomID+"/"+resource.Path); err != nil {
								return inventory, err
							}
						}
					}
				}
			}
			var pending []workspaceOperation
			for _, op := range index.WorkspaceOperations {
				if !op.finished() {
					pending = append(pending, op)
				}
			}
			index.WorkspaceOperations = pending
			b, _ = json.Marshal(index)
			if err := json.Unmarshal(b, &v); err != nil {
				return inventory, err
			}
			if err := collect(v, indexPath); err != nil {
				return inventory, err
			}
		}
		for _, prefix := range []string{"", "rooms/*/"} {
			rooms, err := serviceMetadataPaths(dataRoot, prefix+"room.json")
			if err != nil {
				return inventory, err
			}
			for _, roomPath := range rooms {
				roomDir := filepath.Dir(roomPath)
				if prefix != "" && indexedRooms != nil && !indexedRooms[filepath.Base(roomDir)] {
					continue
				}
				var state RoomSnapshot
				if err := readSnapshot(roomPath, &state, maxRoomFileBytes); err != nil {
					return inventory, err
				}
				if err := state.validateRoomHeader(); err != nil {
					return inventory, err
				}
				roomConfigPath := filepath.Join(roomDir, "room-config.json")
				config, err := read(roomConfigPath, true)
				if err != nil {
					return inventory, err
				}
				if target != nil && config["runtime"] != nil {
					var launcher teamRuntime
					b, _ := json.Marshal(config["runtime"])
					if err := json.Unmarshal(b, &launcher); err != nil {
						return inventory, err
					}
					if err := checkRoom(&launcher, roomConfigPath); err != nil {
						return inventory, err
					}
				}
				if err := collect(config, roomConfigPath); err != nil {
					return inventory, err
				}
				for _, member := range state.Members {
					id := MemberIdentity{RoomIdentity: state.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}
					if err := validateMemberHeader(formatVersion, id); err != nil {
						return inventory, err
					}
					name := filepath.Join(roomDir, "agents", member.MembershipID, "session.json")
					ref, exists, err := readSessionReference(name, id)
					if err != nil {
						return inventory, err
					}
					if ref.Directory == "" {
						var a AgentSnapshot
						if err := readSnapshot(filepath.Join(filepath.Dir(name), "agent.json"), &a, maxPrivateFileBytes); err != nil && !errors.Is(err, os.ErrNotExist) {
							return inventory, err
						}
						if a.Turn != nil && !legacySessionAdmissionFailure(SessionOptions{MemberIdentity: id, StatePath: name}, a) {
							return inventory, errors.New("recorded turn has no current Session reference")
						}
						continue
					}
					if err := scan(filepath.Join(filepath.Dir(name), ref.Directory+".model.json"), !ref.ManagedModel); err != nil {
						return inventory, err
					}
					if exists {
						if err := scanSessionBackend(filepath.Join(filepath.Dir(name), ref.Directory)); err != nil {
							return inventory, err
						}
					}
				}
			}
		}
		if err := collectPendingExecutionReferences(r.Home, h.path, dataRoot, collect); err != nil {
			return inventory, err
		}
	}
	if len(inventory.Descriptors) > 128 {
		return inventory, errors.New("too many required execution descriptors")
	}
	sort.Strings(inventory.Descriptors)
	for _, name := range inventory.Descriptors {
		info, err := os.Lstat(name)
		if err != nil {
			return inventory, err
		}
		if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
			return inventory, errors.New("execution descriptor must be a private regular file")
		}
		c, err := srt.ReadConfig(name)
		if err != nil {
			return inventory, err
		}
		if c.SchemaVersion != 2 {
			inventory.LegacyDescriptors = append(inventory.LegacyDescriptors, name)
			continue
		}
		refs := references[strings.TrimSuffix(filepath.Base(name), ".json")]
		if len(refs) == 0 {
			continue
		}
		actual, err := srt.ProjectCompatibility(c)
		if err != nil {
			return inventory, err
		}
		for _, ref := range refs {
			// Per-generation policy is checked on resume with the actual binding.
			expected := ref.identity
			expected.PolicySHA256 = ""
			inventory.Checked++
			dep := ref.dependency
			if err := agent.CheckExecutionCompatibility(&actual, &expected); err != nil {
				dep.Reason = err.Error()
			} else if probe, ok := models[dep.Object]; ok {
				inventory.CheckedModelTargets++
				if err := target.check(probe, c, actual, filepath.Join(r.Root, "releases", dep.Release)); err != nil {
					dep.ModelID, dep.ValidatedDSH, dep.Reason = probe.id, probe.runtime.Version, err.Error()
				}
			}
			if dep.Reason != "" {
				inventory.Incompatible = append(inventory.Incompatible, dep)
			}
		}
	}
	sort.Strings(inventory.LegacyDescriptors)
	sort.Slice(inventory.Dependencies, func(i, j int) bool {
		a, b := inventory.Dependencies[i], inventory.Dependencies[j]
		return a.Object+a.RuntimeSHA256 < b.Object+b.RuntimeSHA256
	})
	return inventory, nil
}

func readServiceExecutionMetadata(root, name string, optional bool) (map[string]any, error) {
	var value map[string]any
	physical, err := filepath.EvalSymlinks(name)
	if optional && errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if physical != name || !pathWithin(root, physical) {
		return nil, errors.New("execution metadata must be physical and inside Home")
	}
	if err := readSnapshot(name, &value, maxRoomsFileBytes); err != nil {
		return nil, err
	}
	return value, nil
}

// Both compatibility inspection and retention must account for execution
// identities that a pending operation can still publish.
func collectPendingExecutionReferences(root, home, data string, collect func(any, string) error) error {
	for _, pending := range []struct{ dir, pattern, field string }{
		{data, "agents/*/rotation.json", "phase"}, {data, "rooms/*/agents/*/rotation.json", "phase"}, {home, "model-operations/*.json", "status"},
	} {
		paths, err := serviceMetadataPaths(pending.dir, pending.pattern)
		if err != nil {
			return err
		}
		for _, name := range paths {
			v, err := readServiceExecutionMetadata(root, name, false)
			if err != nil {
				return err
			}
			if v[pending.field] == "completed" || pending.field == "status" && v["status"] == "cancelled" {
				continue
			}
			if err := collect(v, name); err != nil {
				return err
			}
		}
	}
	return nil
}
