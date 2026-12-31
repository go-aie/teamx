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
	"github.com/go-aie/teamx/internal/agent/srt"
	"github.com/go-aie/teamx/internal/modelrouting"
)

// Published catalog and admission gates shared with managed services. Each
// generation retains an immutable execution snapshot across catalog changes.
type modelExecution struct {
	// Only a managed deployment can resolve the original physical launcher
	// of a frozen generation after the current symlink moves.
	retained    func(string) (agent.ExecutionFactory, error)
	routing     modelrouting.Plugin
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
	previous map[string]srt.ModelUpgrade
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
		e.prepared[key] = preparedModelRuntime{identity: cloneModelRuntime(id), err: err}
		e.mu.Unlock()
	}
	return nil
}

func (e *modelExecution) projectValidation(profile dshProfile, entry modelEntry, receipt modelValidation) (dsh.RuntimeIdentity, error) {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.projectValidationLocked(profile, entry, receipt)
}

func (e *modelExecution) projectValidationLocked(profile dshProfile, entry modelEntry, receipt modelValidation) (dsh.RuntimeIdentity, error) {
	if err := checkRoutingProof(entry, receipt.Result, e.routing); err != nil {
		return dsh.RuntimeIdentity{}, err
	}
	if receipt.EntryID != entry.ID || receipt.Revision != entry.Revision || !modelValidationMatches(entry, receipt) {
		return dsh.RuntimeIdentity{}, errors.New("model validation does not match the execution target")
	}
	expected, err := receipt.executionRuntime()
	if err != nil {
		return dsh.RuntimeIdentity{}, err
	}
	prepared, ok := e.prepared[modelProfileKey(profile)]
	if !ok {
		return dsh.RuntimeIdentity{}, errors.Join(errModelExecutionUnavailable, errors.New("model execution runtime has not been prepared for this launcher"))
	}
	if prepared.err != nil {
		return dsh.RuntimeIdentity{}, errors.Join(errModelExecutionUnavailable, prepared.err)
	}
	actual := agent.RuntimeIdentity(prepared.identity)
	if previous, ok := prepared.previous[expected.BinaryPath]; ok {
		err = previous.Check(actual, agent.RuntimeIdentity(expected))
	} else {
		err = agent.CheckRuntimeCompatibility(actual, agent.RuntimeIdentity(expected))
	}
	if err != nil {
		return dsh.RuntimeIdentity{}, errors.Join(errModelExecutionUnavailable, err)
	}
	current := cloneModelRuntime(prepared.identity)
	current.Agent = expected.Agent
	return current, nil
}

func (r *SpaceRuntime) prepareBuiltinModels(ctx context.Context) error {
	models, err := r.factories.models(r.startup)
	if err != nil {
		return err
	}
	if r.startup.Runtime == nil {
		return errors.New("managed model launcher missing")
	}
	profiles, err := modelExecutionProfiles(r.startup)
	if err != nil {
		return err
	}
	if err := models.prepareRuntimes(ctx, profiles, r.startup.execution, r.startup.executionBinding, inspectSelectedRuntime); err != nil {
		return err
	}
	r.prepareModelUpgrades(models)
	runtime := *r.startup.Runtime
	runtime.ManagedModels = true
	runtime.Model = dsh.ModelConfig{}
	r.startup.Runtime, r.defaults, r.config.models = &runtime, &runtime, models
	return nil
}

// Local reads only; retained launchers are prepared before their first use.
func visitRoomRuntimes(c startupConfig, visit func(*teamRuntime) error) error {
	if c.Server.DataDir == nil {
		return nil
	}
	var index roomsIndex
	if err := readSnapshot(filepath.Join(*c.Server.DataDir, "rooms.json"), &index, maxRoomsFileBytes); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	if c.externalOnly() && index.DefaultAssistant != nil {
		return errors.New("existing default assistant requires the original DSH configuration")
	}
	for _, record := range index.Rooms {
		var init roomInitialization
		if record.Initialization != nil {
			init = *record.Initialization
		} else if record.Status == "ready" {
			if !safeMembershipID(record.RoomID) {
				return ErrIdentity
			}
			if err := readSnapshot(filepath.Join(*c.Server.DataDir, "rooms", record.RoomID, "room-config.json"), &init.Config, maxPrivateFileBytes); err != nil {
				return err
			}
		} else {
			continue
		}
		if init.Config.RoomIdentity != record.RoomIdentity {
			return ErrIdentity
		}
		if record.Selection.remoteOnly() {
			if err := validateInitialization(record, init); err != nil {
				return err
			}
			continue
		}
		if init.Config.Runtime == nil {
			return ErrIdentity
		}
		if err := visit(init.Config.Runtime); err != nil {
			return err
		}
	}
	return nil
}

func checkExternalRooms(c startupConfig) error {
	return visitRoomRuntimes(c, func(*teamRuntime) error {
		return errors.New("existing rooms require DSH; restore the original runtime and model configuration")
	})
}

func modelExecutionProfiles(c startupConfig) ([]dshProfile, error) {
	var profiles []dshProfile
	if c.Runtime != nil && !c.externalOnly() {
		profiles = append(profiles, c.Runtime.profile())
	}
	err := visitRoomRuntimes(c, func(runtime *teamRuntime) error {
		profiles = append(profiles, runtime.profile())
		return nil
	})
	return profiles, err
}

func loadModelExecution(c startupConfig) (*modelExecution, error) {
	if c.Models == nil || len(c.Models.Entries) == 0 {
		return nil, ErrRequest
	}
	if err := visitRoomRuntimes(c, func(runtime *teamRuntime) error {
		if !runtime.ManagedModels {
			return errors.New("existing rooms require model migration before catalog execution")
		}
		return nil
	}); err != nil {
		return nil, err
	}
	credentials, err := newModelCredentials(filepath.Dir(c.path))
	if err != nil {
		return nil, err
	}
	execution := &modelExecution{routing: c.routing, Catalog: c.Models.clone(), Credentials: credentials, Validations: map[string]modelValidation{}}
	for _, entry := range c.Models.Entries {
		var receipt modelValidation
		path := filepath.Join(filepath.Dir(credentials.dir), "model-validations", entry.executionDigest()+".json")
		if err := readSnapshot(path, &receipt, maxPrivateFileBytes); err != nil {
			continue // Management remains available; only dependent executions are blocked.
		}
		if !currentValidation(entry, receipt, c.routing) {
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
	entry, runtime, err := e.resolveLocked(selection, profile)
	if err != nil {
		return modelSessionSnapshot{}, err
	}
	return newModelSessionSnapshot(e.Catalog.Version, memberModelReference{MemberIdentity: id, Selection: selection, Version: version}, profile, entry, runtime, e.Validations[entry.ID].Result)
}

// The caller holds e.mu across the catalog, receipt and prepared runtime reads.
func (e *modelExecution) resolveLocked(selection modelSelection, profile dshProfile) (modelEntry, dsh.RuntimeIdentity, error) {
	entry, err := e.Catalog.resolve(selection)
	if err != nil {
		return modelEntry{}, dsh.RuntimeIdentity{}, err
	}
	runtime, err := e.projectValidationLocked(profile, entry, e.Validations[entry.ID])
	return entry, runtime, err
}

func (e *modelExecution) catalog() modelCatalog {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.Catalog.clone()
}

func (e *modelExecution) catalogVersion() uint64 {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.Catalog.Version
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
		if !currentValidation(entry, r, e.routing) {
			continue
		}
		receipts[entry.ID] = r
	}
	frozen := c.clone()
	return func() { e.mu.Lock(); defer e.mu.Unlock(); e.Catalog = frozen; e.Validations = receipts }, nil
}
