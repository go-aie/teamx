package room

import (
	"errors"
	"path/filepath"
	"reflect"

	"github.com/go-aie/teamx/agent"
)

// Activation/publication preparation only. A missing field can be filled after
// exact legacy proof; malformed or incompatible supplied fields never fall back.
// No model is called and Result remains byte-for-byte equivalent JSON data.
func (e *modelExecution) normalizeLegacyValidations(profiles []dshProfile) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	for key, receipt := range e.Validations {
		if receipt.ExecutionRuntime != nil || receipt.Result.Identity.Execution == nil || receipt.Result.Identity.Execution.Kind != "srt" {
			continue
		}
		var current preparedModelRuntime
		matched := false
		for _, p := range profiles {
			candidate, ok := e.prepared[modelProfileKey(p)]
			if !ok || candidate.err != nil {
				continue
			}
			if agent.CheckRuntimeCompatibility(agent.RuntimeIdentity(candidate.identity), agent.RuntimeIdentity(receipt.Result.Identity), e.execution) != nil {
				continue
			}
			current, matched = candidate, true
			break
		}
		if !matched {
			continue
		} // management stays available; dependent targets fail closed
		if e.Credentials == nil {
			continue
		}
		path := filepath.Join(filepath.Dir(e.Credentials.dir), "model-validations", receipt.ExecutionDigest+".json")
		var disk modelValidation
		if err := readSnapshot(path, &disk, maxPrivateFileBytes); err != nil {
			return errors.Join(errModelExecutionUnavailable, err)
		}
		// EntryID/Revision are catalog projections, not receipt ownership.
		disk.EntryID, disk.Revision = receipt.EntryID, receipt.Revision
		if disk.ExecutionRuntime != nil {
			projection := disk
			projection.ExecutionRuntime = nil
			if !reflect.DeepEqual(projection, receipt) {
				return ErrConflict
			}
			if _, err := disk.executionRuntime(); err != nil {
				return err
			}
			if err := agent.CheckRuntimeCompatibility(agent.RuntimeIdentity(current.identity), agent.RuntimeIdentity(*disk.ExecutionRuntime), e.execution); err != nil {
				return err
			}
			e.Validations[key] = disk
			continue
		}
		if !reflect.DeepEqual(disk, receipt) {
			return ErrConflict
		}
		entry, err := e.Catalog.resolve(modelSelection{Mode: "explicit", EntryID: key})
		if err != nil || !modelValidationMatches(entry, receipt) {
			return ErrConflict
		}
		normalized := receipt
		id := cloneModelRuntime(current.identity)
		id.Agent = receipt.Result.Identity.Agent
		normalized.ExecutionRuntime = &id
		if err := saveModelValidation(e.Credentials.dir, normalized); err != nil {
			// An uncertain replace does not publish a guessed in-memory success.
			return err
		}
		e.Validations[key] = normalized
	}
	return nil
}
