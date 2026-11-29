//go:build darwin || linux

package room

import (
	"archive/tar"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sort"
	"strings"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/srt"
	"github.com/pelletier/go-toml/v2"
)

// Executable dependencies differ from program-retention references: historical
// generations and a normalized receipt's Result are audit, not legacy roots.
type serviceExecutionDependency struct {
	Object        string `json:"object"`
	Space         string `json:"space"`
	Status        string `json:"status"`
	Release       string `json:"release"`
	RuntimeSHA256 string `json:"runtime_sha256"`
}
type serviceExecutionInventory struct {
	Dependencies      []serviceExecutionDependency `json:"legacy_dependencies"`
	Descriptors       []string                     `json:"descriptors"`
	LegacyDescriptors []string                     `json:"legacy_descriptors"`
}

func serviceExecutionDependencies(r serviceRegistration) (serviceExecutionInventory, error) {
	inventory := serviceExecutionInventory{Dependencies: []serviceExecutionDependency{}, Descriptors: []string{}}
	if r.Execution != "srt" {
		return inventory, nil
	}
	type home struct{ path, space, status string }
	homes := []home{{r.Home, "deployment", "active"}}
	var directory spaceDirectory
	if err := readIdentitySnapshotForUID(filepath.Join(r.Home, "spaces.json"), &directory, uint32(r.UID)); err == nil {
		if directory.Version != 1 {
			return inventory, ErrVersion
		}
		for _, space := range directory.Spaces {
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
		physical, err := filepath.EvalSymlinks(binary)
		if err != nil {
			return "", err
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
		var c startupConfig
		data, err := os.ReadFile(filepath.Join(h.path, "config.toml"))
		if err != nil {
			return inventory, err
		}
		if err = toml.Unmarshal(data, &c); err != nil {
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
		if h.path == r.Home && c.Deployment.Execution.Manifest != "" {
			name := c.Deployment.Execution.Manifest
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
						if id.CompatibilitySHA256 == "" {
							inventory.Dependencies = append(inventory.Dependencies, serviceExecutionDependency{object, h.space, h.status, release, id.RuntimeSHA256})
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
			var value map[string]any
			physical, err := filepath.EvalSymlinks(name)
			if optional && errors.Is(err, os.ErrNotExist) {
				return nil, nil
			}
			if err != nil {
				return nil, err
			}
			if physical != name || !pathWithin(r.Home, physical) {
				return nil, errors.New("execution metadata must be physical and inside Home")
			}
			if err := readSnapshot(name, &value, maxRoomsFileBytes); err != nil {
				return nil, err
			}
			return value, nil
		}
		scan := func(name string, optional bool) error {
			v, err := read(name, optional)
			if err != nil {
				return err
			}
			return collect(v, name)
		}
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
				if receipt.ExecutionRuntime != nil {
					if _, err := receipt.executionRuntime(); err != nil {
						return inventory, err
					}
					v = map[string]any{"execution_runtime": v["execution_runtime"]}
				} else {
					v = map[string]any{"result": v["result"]}
				}
				if err := collect(v, name); err != nil {
					return inventory, err
				}
			}
		}
		dataRoot := filepath.Join(h.path, "data")
		if c.Server.DataDir != nil {
			dataRoot = configPath(h.path, *c.Server.DataDir)
		}
		if !pathWithin(r.Home, dataRoot) {
			return inventory, errors.New("external data root cannot be maintained")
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
				if err := validateHeader(state.Version, state.RoomIdentity); err != nil {
					return inventory, err
				}
				if err := scan(filepath.Join(roomDir, "room-config.json"), true); err != nil {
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
						if a.Turn != nil {
							return inventory, errors.New("recorded turn has no current Session reference")
						}
						continue
					}
					if err := scan(filepath.Join(filepath.Dir(name), ref.Directory+".model.json"), !ref.ManagedModel); err != nil {
						return inventory, err
					}
					if exists {
						if err := scan(filepath.Join(filepath.Dir(name), ref.Directory, "backend.json"), false); err != nil {
							return inventory, err
						}
					}
				}
			}
			paths, err := serviceMetadataPaths(dataRoot, prefix+"agents/*/rotation.json")
			if err != nil {
				return inventory, err
			}
			for _, name := range paths {
				v, err := read(name, false)
				if err != nil {
					return inventory, err
				}
				if v["phase"] != "completed" {
					if err := collect(v, name); err != nil {
						return inventory, err
					}
				}
			}
		}
		paths, err := serviceMetadataPaths(h.path, "model-operations/*.json")
		if err != nil {
			return inventory, err
		}
		for _, name := range paths {
			v, err := read(name, false)
			if err != nil {
				return inventory, err
			}
			if v["status"] != "completed" && v["status"] != "cancelled" {
				if err := collect(v, name); err != nil {
					return inventory, err
				}
			}
		}
	}
	if len(inventory.Descriptors) > 128 {
		return inventory, errors.New("too many required execution descriptors")
	}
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
		}
	}
	sort.Strings(inventory.LegacyDescriptors)
	sort.Strings(inventory.Descriptors)
	sort.Slice(inventory.Dependencies, func(i, j int) bool {
		a, b := inventory.Dependencies[i], inventory.Dependencies[j]
		return a.Object+a.RuntimeSHA256 < b.Object+b.RuntimeSHA256
	})
	return inventory, nil
}

type serviceExecutionMaintenance struct {
	inventory serviceExecutionInventory
	configs   map[string]srt.Config
	originals map[string]srt.Config
	baselines map[string]srt.Config
}

// Called while running. Read only the required descriptors from a verified
// same-instance backup; do not extract or restore Home or Session data.
func prepareServiceExecutionMaintenance(ctx context.Context, r serviceRegistration, backup string) (*serviceExecutionMaintenance, error) {
	inventory, err := serviceExecutionDependencies(r)
	if err != nil {
		return nil, err
	}
	m := &serviceExecutionMaintenance{inventory: inventory, configs: map[string]srt.Config{}, baselines: map[string]srt.Config{}, originals: map[string]srt.Config{}}
	if r.Execution != "srt" {
		if backup != "" {
			return nil, errors.New("execution baseline requires SRT")
		}
		return m, nil
	}
	needed := map[string]bool{}
	for _, name := range inventory.Descriptors {
		rel, _ := filepath.Rel(r.Home, name)
		needed["home/"+filepath.ToSlash(rel)] = true
	}
	imported := map[string]srt.Config{}
	if backup != "" {
		if !filepath.IsAbs(backup) || filepath.Clean(backup) != backup {
			return nil, errors.New("execution baseline backup requires a canonical absolute directory")
		}
		b, err := verifyServiceBackupContext(ctx, backup, r)
		if err != nil {
			return nil, err
		}
		imported, err = readServiceExecutionBaselines(ctx, backup, b, needed)
		if err != nil {
			return nil, err
		}
	}
	for _, name := range inventory.Descriptors {
		raw, err := srt.ReadConfig(name)
		if err != nil {
			return nil, err
		}
		m.originals[name] = raw
		original, err := srt.ReadDeploymentConfig(name)
		if err != nil {
			return nil, err
		}
		var evidence []srt.Config
		if original.SchemaVersion != 2 {
			evidence = append(evidence, original)
		}
		rel, _ := filepath.Rel(r.Home, name)
		if old, ok := imported["home/"+filepath.ToSlash(rel)]; ok {
			evidence = append(evidence, old)
		}
		// Previously committed files make interrupted maintenance repeatable.
		paths, err := serviceMetadataPaths(filepath.Join(r.Home, "execution/baselines", strings.TrimSuffix(filepath.Base(name), ".json")), "*.json")
		if err != nil {
			return nil, err
		}
		for _, path := range paths {
			old, err := srt.ReadConfig(path)
			if err != nil {
				return nil, err
			}
			if filepath.Base(path) != srt.LegacyDigest(old)+".json" {
				return nil, errors.New("baseline filename differs from proof")
			}
			evidence = append(evidence, old)
		}
		normalized, _, err := srt.NormalizeInstalled(original, evidence...)
		if err != nil {
			return nil, fmt.Errorf("execution descriptor %s: %w", name, err)
		}
		m.configs[name] = normalized
		proofs := map[string]bool{}
		add := func(old srt.Config) error {
			if old.SchemaVersion == 2 {
				return errors.New("backup baseline must be an original format descriptor")
			}
			// All evidence above was checked against one actual observation of
			// this release, including its exact roots and endpoint authority.
			digest := srt.LegacyDigest(old)
			path := filepath.Join(r.Home, "execution/baselines", strings.TrimSuffix(filepath.Base(name), ".json"), digest+".json")
			encoded, _ := json.Marshal(old)
			var stored srt.Config
			if err := json.Unmarshal(encoded, &stored); err != nil {
				return err
			}
			if previous, exists := m.baselines[path]; exists && !reflect.DeepEqual(previous, stored) {
				return errors.New("execution baseline content conflict")
			}
			m.baselines[path] = stored
			proofs[digest] = true
			return nil
		}
		for _, old := range evidence {
			if err := add(old); err != nil {
				return nil, err
			}
		}
		for _, dep := range inventory.Dependencies {
			if dep.Release+".json" == filepath.Base(name) && !proofs[dep.RuntimeSHA256] {
				return nil, fmt.Errorf("legacy execution baseline missing for %s (%s); supply --execution-baseline-backup from this instance", dep.Object, dep.RuntimeSHA256)
			}
		}
	}
	return m, nil
}

func readServiceExecutionBaselines(ctx context.Context, dir string, b serviceBackup, needed map[string]bool) (map[string]srt.Config, error) {
	result := map[string]srt.Config{}
	decode := func(name string, data []byte) error {
		// Reuse the deployment decoder, including unknown-field and size rejection,
		// without writing any temporary file or allowing arbitrary archive paths.
		var c srt.Config
		dec := json.NewDecoder(strings.NewReader(string(data)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&c); err != nil {
			return err
		}
		if dec.Decode(new(any)) != io.EOF {
			return ErrInvalid
		}
		result[name] = c
		return nil
	}
	if len(needed) > 128 {
		return nil, errors.New("too many required execution descriptors")
	}
	if b.Version == 1 {
		for name := range needed {
			file := filepath.Join(dir, filepath.FromSlash(name))
			info, err := os.Lstat(file)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			physical, err := filepath.EvalSymlinks(file)
			if err != nil || physical != file || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 64<<10 {
				return nil, errors.New("invalid baseline backup descriptor")
			}
			data, err := os.ReadFile(file)
			if err != nil {
				return nil, err
			}
			if err = decode(name, data); err != nil {
				return nil, err
			}
		}
		return result, nil
	}
	file, err := os.Open(filepath.Join(dir, serviceBackupArchive))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	hash := sha256.New()
	reader := io.TeeReader(serviceBackupReader{ctx, file}, hash)
	tr := tar.NewReader(reader)
	// The complete archive was verified above. Still reject duplicates and wrong
	// types for every required path while reading the bounded evidence payload.
	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		if !needed[header.Name] {
			continue
		}
		if _, ok := result[header.Name]; ok {
			return nil, errors.New("duplicate baseline archive entry")
		}
		if header.Typeflag != tar.TypeReg || header.Size < 0 || header.Size > 64<<10 || header.Mode != 0600 {
			return nil, errors.New("invalid baseline archive descriptor")
		}
		data, err := io.ReadAll(io.LimitReader(tr, (64<<10)+1))
		if err != nil {
			return nil, err
		}
		if err = decode(header.Name, data); err != nil {
			return nil, err
		}
	}
	if _, err := io.Copy(io.Discard, reader); err != nil {
		return nil, err
	}
	if hex.EncodeToString(hash.Sum(nil)) != b.ArchiveSHA256 {
		return nil, errors.New("baseline backup changed after verification")
	}
	return result, nil
}

// Under the stopped-service locks, after the consistent backup. Recompute the
// roots; a newly created Space or target requires another running preparation.
func (m *serviceExecutionMaintenance) commit(r serviceRegistration) error {
	current, err := serviceExecutionDependencies(r)
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(current, m.inventory) {
		return errors.New("execution references changed during preparation; restart upgrade preparation")
	}
	for name, original := range m.originals {
		actual, err := srt.ReadConfig(name)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(actual, original) {
			return errors.New("execution descriptor changed during preparation")
		}
	}
	names := make([]string, 0, len(m.baselines))
	for name := range m.baselines {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		dir := filepath.Dir(name)
		for _, parent := range []string{filepath.Join(r.Home, "execution"), filepath.Dir(dir), dir} {
			if err := makeDurableDir(parent); err != nil {
				return err
			}
			if err := servicePhysicalDirectory(parent); err != nil {
				return err
			}
			info, err := os.Lstat(parent)
			if err != nil || info.Mode().Perm() != 0700 {
				return errors.New("execution baseline directory must be private")
			}
			if os.Geteuid() == 0 {
				if err := os.Chown(parent, r.UID, r.GID); err != nil {
					return err
				}
			}
		}
		if info, err := os.Lstat(name); err == nil {
			if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
				return errors.New("unsafe existing baseline")
			}
			old, err := srt.ReadConfig(name)
			if err != nil {
				return err
			}
			if !reflect.DeepEqual(old, m.baselines[name]) {
				return errors.New("execution baseline content conflict")
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		} else if err := writeServiceJSON(name, m.baselines[name]); err != nil {
			return err
		}
		if err := syncServiceExecutionFile(r, name); err != nil {
			return err
		}
	}
	for _, name := range m.inventory.Descriptors {
		if err := writeServiceJSON(name, m.configs[name]); err != nil {
			return err
		}
		if err := syncServiceExecutionFile(r, name); err != nil {
			return err
		}
	}
	return nil
}

func syncServiceExecutionFile(r serviceRegistration, name string) error {
	if os.Geteuid() == 0 {
		if err := os.Chown(name, r.UID, r.GID); err != nil {
			return err
		}
	}
	file, err := os.Open(name)
	if err != nil {
		return err
	}
	if err := errors.Join(file.Sync(), file.Close()); err != nil {
		return err
	}
	return syncDirectory(filepath.Dir(name))
}
