package room

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
)

// Published catalog and admission gates shared with managed services. Each
// generation retains an immutable execution snapshot across catalog changes.
type modelExecution struct {
	mu          sync.RWMutex
	prepareMu   sync.Mutex
	Gates       map[MemberIdentity]string
	Catalog     modelCatalog
	Credentials *modelCredentials
	Validations map[string]modelValidation
	prepared    map[string]preparedModelRuntime
}

type preparedModelRuntime struct {
	identity dsh.RuntimeIdentity
	err      error
}

var errModelExecutionUnavailable = errors.New("model execution runtime is unavailable or requires adaptation")

func modelProfileKey(p dshProfile) string {
	data, _ := json.Marshal(struct {
		Binary   string
		Args     []string
		Artifact dsh.Artifact
	}{p.BinaryPath, append([]string(nil), p.BinaryArgs...), p.Artifact})
	return string(data)
}

// All external inspection happens at activation/publication, outside manager
// and document locks. Targets only read these process-local verified profiles.
func (e *modelExecution) prepareRuntimes(ctx context.Context, profiles []dshProfile, execution agent.ExecutionFactory, binding agent.ExecutionBinding, inspect func(context.Context, dsh.Options) (dsh.RuntimeIdentity, error)) error {
	e.prepareMu.Lock()
	defer e.prepareMu.Unlock()
	for _, p := range profiles {
		key := modelProfileKey(p)
		e.mu.RLock()
		previous, exists := e.prepared[key]
		e.mu.RUnlock()
		if exists && previous.err == nil {
			continue
		}
		id, err := inspect(ctx, dsh.Options{Execution: execution, ExecutionBinding: binding, BinaryPath: p.BinaryPath, BinaryArgs: p.BinaryArgs, Artifact: p.Artifact})
		if ctx.Err() != nil {
			return ctx.Err()
		}
		e.mu.Lock()
		if e.prepared == nil {
			e.prepared = map[string]preparedModelRuntime{}
		}
		e.prepared[key] = preparedModelRuntime{cloneModelRuntime(id), err}
		e.mu.Unlock()
	}
	return nil
}

func (e *modelExecution) projectValidation(profile dshProfile, receipt modelValidation) (modelValidation, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.projectValidationLocked(profile, receipt)
}
func (e *modelExecution) projectValidationLocked(profile dshProfile, receipt modelValidation) (modelValidation, error) {
	expected, err := receipt.executionRuntime()
	if err != nil {
		return receipt, errors.Join(errModelExecutionUnavailable, err)
	}
	prepared, ok := e.prepared[modelProfileKey(profile)]
	if !ok {
		return receipt, errors.Join(errModelExecutionUnavailable, errors.New("model execution runtime has not been prepared for this launcher"))
	}
	if prepared.err != nil {
		return receipt, errors.Join(errModelExecutionUnavailable, prepared.err)
	}
	if err := agent.CheckRuntimeCompatibility(agent.RuntimeIdentity(prepared.identity), agent.RuntimeIdentity(expected)); err != nil {
		return receipt, errors.Join(errModelExecutionUnavailable, err)
	}
	current := cloneModelRuntime(prepared.identity)
	current.Agent = expected.Agent
	receipt.ExecutionRuntime = &current
	return receipt, nil
}

// Local reads only; retained launchers are prepared before their first use.
func modelExecutionProfiles(c startupConfig) ([]dshProfile, error) {
	var profiles []dshProfile
	if c.Runtime != nil {
		profiles = append(profiles, c.Runtime.profile())
	}
	if c.Server.DataDir == nil {
		return profiles, nil
	}
	var index roomsIndex
	if err := readSnapshot(filepath.Join(*c.Server.DataDir, "rooms.json"), &index, maxRoomsFileBytes); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return profiles, nil
		}
		return nil, err
	}
	for _, record := range index.Rooms {
		if record.Initialization != nil && record.Initialization.Config.Runtime != nil {
			profiles = append(profiles, record.Initialization.Config.Runtime.profile())
			continue
		}
		if record.Status != "ready" {
			continue
		}
		if !safeMembershipID(record.RoomID) {
			return nil, ErrIdentity
		}
		var saved managedRoomConfig
		if err := readSnapshot(filepath.Join(*c.Server.DataDir, "rooms", record.RoomID, "room-config.json"), &saved, maxPrivateFileBytes); err != nil {
			return nil, err
		}
		if saved.RoomIdentity != record.RoomIdentity || saved.Runtime == nil {
			return nil, ErrIdentity
		}
		profiles = append(profiles, saved.Runtime.profile())
	}
	return profiles, nil
}

func loadModelExecution(c startupConfig) (*modelExecution, error) {
	if c.Models == nil || len(c.Models.Entries) == 0 {
		return nil, ErrRequest
	}
	if c.Server.DataDir != nil {
		var index roomsIndex
		if err := readSnapshot(filepath.Join(*c.Server.DataDir, "rooms.json"), &index, maxRoomsFileBytes); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		for _, room := range index.Rooms {
			var runtime *teamRuntime
			if room.Initialization != nil {
				runtime = room.Initialization.Config.Runtime
			} else if room.Status == "ready" {
				var saved managedRoomConfig
				if !safeMembershipID(room.RoomID) {
					return nil, ErrIdentity
				}
				if err := readSnapshot(filepath.Join(*c.Server.DataDir, "rooms", room.RoomID, "room-config.json"), &saved, maxPrivateFileBytes); err != nil {
					return nil, err
				}
				if saved.RoomIdentity != room.RoomIdentity {
					return nil, ErrIdentity
				}
				runtime = saved.Runtime
			} else {
				continue
			}
			if runtime == nil || !runtime.ManagedModels {
				return nil, errors.New("existing rooms require model migration before catalog execution")
			}
		}
	}
	credentials, err := newModelCredentials(filepath.Dir(c.path))
	if err != nil {
		return nil, err
	}
	execution := &modelExecution{Catalog: c.Models.clone(), Credentials: credentials, Validations: map[string]modelValidation{}}
	for _, entry := range c.Models.Entries {
		var receipt modelValidation
		path := filepath.Join(filepath.Dir(credentials.dir), "model-validations", entry.executionDigest()+".json")
		if err := readSnapshot(path, &receipt, maxPrivateFileBytes); err != nil {
			continue // Management remains available; only dependent executions are blocked.
		}
		if !modelValidationMatches(entry, receipt) {
			continue
		}
		receipt.EntryID, receipt.Revision = entry.ID, entry.Revision
		execution.Validations[entry.ID] = receipt
	}
	return execution, nil
}

func (e *modelExecution) target(id MemberIdentity, selection modelSelection, version uint64, profile dshProfile) (modelSessionSnapshot, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	_, receipt, err := e.resolveLocked(selection, profile)
	if err != nil {
		return modelSessionSnapshot{}, err
	}
	return newModelSessionSnapshot(e.Catalog, memberModelReference{MemberIdentity: id, Selection: selection, Version: version}, "session.json.dsh", profile, receipt)
}

// Resolve a validated destination without constructing a Session or reading
// credentials. The caller holds e.mu across the catalog and receipt reads.
func (e *modelExecution) resolveLocked(selection modelSelection, profile dshProfile) (modelEntry, modelValidation, error) {
	entry, err := e.Catalog.resolve(selection)
	if err != nil {
		return modelEntry{}, modelValidation{}, err
	}
	receipt := e.Validations[entry.ID]
	if !modelValidationMatches(entry, receipt) {
		return modelEntry{}, modelValidation{}, errors.New("model validation does not match the execution target")
	}
	receipt, err = e.projectValidationLocked(profile, receipt)
	if err != nil {
		return modelEntry{}, modelValidation{}, err
	}
	return entry, receipt, nil
}

func (e *modelExecution) catalog() modelCatalog {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.Catalog.clone()
}

func (e *modelExecution) hasValidation(id string) bool {
	e.mu.RLock()
	defer e.mu.RUnlock()
	_, ok := e.Validations[id]
	return ok
}
func (e *modelExecution) gate(id MemberIdentity) string {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.Gates[id]
}
func (e *modelExecution) setGate(id MemberIdentity, op string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.Gates == nil {
		e.Gates = map[MemberIdentity]string{}
	}
	if op == "" {
		delete(e.Gates, id)
	} else {
		e.Gates[id] = op
	}
}

// Read all publication material before the config replace. The publish callback
// itself performs no I/O and is safe when another config writer reconciles it.
func (e *modelExecution) publication(c modelCatalog) (func(), error) {
	receipts := map[string]modelValidation{}
	for _, entry := range c.Entries {
		var r modelValidation
		if err := readSnapshot(filepath.Join(filepath.Dir(e.Credentials.dir), "model-validations", entry.executionDigest()+".json"), &r, maxPrivateFileBytes); err != nil {
			continue
		}
		r.EntryID, r.Revision = entry.ID, entry.Revision
		if !modelValidationMatches(entry, r) {
			continue
		}
		receipts[entry.ID] = r
	}
	frozen := c.clone()
	return func() { e.mu.Lock(); defer e.mu.Unlock(); e.Catalog = frozen; e.Validations = receipts }, nil
}
