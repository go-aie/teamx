package room

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/modelrouting"
)

// A generation's execution fact. It is never edited through model management.
// Values of credentials and execution tokens are deliberately absent.
type modelSessionSnapshot struct {
	Legacy  bool `json:"legacy,omitempty"`
	Version int  `json:"version"`
	MemberIdentity
	Generation       string              `json:"generation"`
	Selection        modelSelection      `json:"selection"`
	SelectionVersion uint64              `json:"selection_version"`
	CatalogVersion   uint64              `json:"catalog_version"`
	EntryID          string              `json:"entry_id"`
	EntryRevision    uint64              `json:"entry_revision"`
	CredentialRef    string              `json:"credential_ref"`
	RoutingSHA256    string              `json:"routing_sha256,omitempty"`
	ExecutionDigest  string              `json:"execution_digest"`
	Runtime          dsh.RuntimeIdentity `json:"runtime"`
	Profile          dshProfile          `json:"profile"`
	WorkspaceRootID  string              `json:"workspace_root_id,omitempty"` // optional frozen execution fact, never a credential
}

func (s modelSessionSnapshot) clone() modelSessionSnapshot {
	// These private, bounded snapshots contain only JSON data.
	s.Profile.Model = s.Profile.Model.Clone()
	s.Profile.BinaryArgs = append([]string(nil), s.Profile.BinaryArgs...)
	s.Profile.ToolEnv = cloneStringMap(s.Profile.ToolEnv)
	s.Runtime.BinaryArgs = append([]string(nil), s.Runtime.BinaryArgs...)
	s.Runtime.ScriptSHA256 = append([]string(nil), s.Runtime.ScriptSHA256...)
	if s.Runtime.Execution != nil {
		execution := *s.Runtime.Execution
		execution.EquivalentCompatibilitySHA256 = "" // Current measurement only, never part of a frozen target.
		s.Runtime.Execution = &execution
	}
	return s
}
func cloneStringMap(input map[string]string) map[string]string {
	if input == nil {
		return nil
	}
	out := map[string]string{}
	for k, v := range input {
		out[k] = v
	}
	return out
}
func (s modelSessionSnapshot) validate(id MemberIdentity) error {
	if s.Version != 1 || s.MemberIdentity != id || !validSessionGeneration(s.Generation) || s.SelectionVersion == 0 || s.CatalogVersion == 0 || s.EntryRevision == 0 || !modelEntryID.MatchString(s.EntryID) || !validCredentialRef(s.CredentialRef) || len(s.ExecutionDigest) != 64 || !s.Legacy && (s.Runtime.Version == "" || s.Runtime.Agent == (dsh.Artifact{})) {
		return ErrInvalid
	}
	if err := s.Selection.validate(); err != nil {
		return err
	}
	if validateMemberHeader(formatVersion, id) != nil || !filepath.IsAbs(s.Profile.Workspace) {
		return ErrIdentity
	}
	if !validMessageWorkspaceRoot(s.WorkspaceRootID, Author{Kind: "agent", ID: id.AgentID}, id.MembershipID) {
		return ErrInvalid
	}
	expected := modelEntry{CredentialRef: s.CredentialRef, ModelParameters: parametersFromLegacyModel(s.Profile.Model)}
	if expected.executionDigest() != s.ExecutionDigest || (s.Profile.Model.AutoProfile == "" && s.RoutingSHA256 != "") || (s.Profile.Model.AutoProfile != "" && len(s.RoutingSHA256) != 64) {
		return ErrInvalid
	}
	if err := dsh.CheckToolEnv(s.Profile.ToolEnv, s.Profile.Model.APIKeyEnv); err != nil {
		return err
	}
	if !s.Legacy && s.Profile.Model.APIKeyEnv != "OPENAI_API_KEY" {
		return ErrInvalid
	}
	return dsh.CheckConfig(dsh.Options{BinaryPath: s.Profile.BinaryPath, BinaryArgs: s.Profile.BinaryArgs, Artifact: s.Profile.Artifact, Model: s.Profile.Model})
}

func (b *dshBackend) saveModelSnapshot(opts SessionOptions, ref sessionReference) error {
	if b.model == nil {
		return nil
	}
	target := b.model.clone()
	target.Generation = ref.Directory
	if err := target.validate(opts.MemberIdentity); err != nil {
		return err
	}
	b.store.mu.Lock()
	defer b.store.mu.Unlock()
	path, err := b.store.dshPath(opts.MemberIdentity, ref.Directory+".model.json", true)
	if err != nil {
		return err
	}
	var existing modelSessionSnapshot
	if err := readSnapshot(path, &existing, maxPrivateFileBytes); err == nil {
		if err := existing.validate(opts.MemberIdentity); err != nil {
			return err
		}
		// A caller may hold the original selection without the optional hint.
		// Never recompute or backfill a generation already frozen on disk.
		target.WorkspaceRootID = existing.WorkspaceRootID
		if !reflect.DeepEqual(existing, target) {
			return ErrConflict
		}
		b.model = &target
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	// A new generation observes its own cwd, even when its model/profile was
	// cloned from the previous generation. Failure never borrows the old root.
	target.WorkspaceRootID = ""
	if directory, err := filepath.EvalSymlinks(target.Profile.Workspace); err == nil && filepath.IsAbs(directory) {
		target.WorkspaceRootID = workspaceRootID(opts.RoomIdentity, opts.MembershipID, directory)
	}
	if err := b.store.save(path, target, maxPrivateFileBytes); err != nil {
		return err
	}
	b.model = &target
	return nil
}

func (b dshBackend) restoreModelSnapshot(opts SessionOptions, ref sessionReference) (dshBackend, error) {
	b.store.mu.Lock()
	defer b.store.mu.Unlock()
	path, err := b.store.dshPath(opts.MemberIdentity, ref.Directory+".model.json", false)
	if err != nil {
		return b, err
	}
	var frozen modelSessionSnapshot
	frozen, err = readModelSessionSnapshot(path, opts.MemberIdentity, ref.Directory)
	if err != nil {
		return b, err
	}
	b.model = &frozen
	b.profile = frozen.Profile
	return b, nil
}

func readModelSessionSnapshot(path string, id MemberIdentity, generation string) (modelSessionSnapshot, error) {
	var frozen modelSessionSnapshot
	if err := readSnapshot(path, &frozen, maxPrivateFileBytes); err != nil {
		return frozen, err
	}
	if err := frozen.validate(id); err != nil {
		return frozen, err
	}
	if frozen.Generation != generation {
		return frozen, ErrIdentity
	}
	return frozen, nil
}

func (b dshBackend) withModel(target modelSessionSnapshot) (dshBackend, error) {
	if err := target.validate(target.MemberIdentity); err != nil {
		return b, err
	}
	if _, err := b.credentials.get(target.CredentialRef); err != nil {
		return b, err
	}
	frozen := target.clone()
	b.model = &frozen
	b.profile = frozen.Profile
	return b, nil
}

// Pending targets can outlive a process upgrade before their first launch.
// Bind those to the same verified implementation as an opened generation.
func (s modelSessionSnapshot) checkRouting(plugin modelrouting.Plugin) error {
	if err := dsh.CheckRouting(s.Profile.Model, plugin); err != nil {
		return err
	}
	if s.Profile.Model.AutoProfile != "" && s.RoutingSHA256 != plugin.Digest() {
		return &dsh.ProbeError{Stage: "routing", Code: "validation_required"}
	}
	return nil
}

func (b dshBackend) checkModelRuntime(ctx context.Context, opts dsh.Options) error {
	if b.model == nil || b.model.Legacy || b.open != nil {
		return nil
	}
	if b.model.Profile.Model.AutoProfile != "" {
		if b.models == nil {
			return errModelExecutionUnavailable
		}
		if err := b.model.checkRouting(b.models.routing); err != nil {
			return err
		}
	}
	actual, err := b.selectedFactory().InspectRuntime(ctx, launchOptions(opts))
	if err != nil {
		if transientSessionError(err) || b.recoverableFailure(err) {
			return err
		}
		return errors.Join(errRuntimeInspectionFailed, err)
	}
	return agent.CheckRuntimeCompatibility(actual, agent.RuntimeIdentity(b.model.Runtime))
}

// The loader reads the generation file before consulting any current catalog.
func (b dshBackend) switchModel(opts SessionOptions, from, to string, target modelSessionSnapshot) (Backend, error) {
	target.Generation = to
	next, err := b.withModel(target)
	if err != nil {
		return nil, err
	}
	if err := next.saveModelSnapshot(opts, sessionReference{Directory: to}); err != nil {
		return nil, err
	}
	// This operation already owns a fixed target. Catalog resolution is for
	// later ordinary rotations, never for changing a prepared operation's target.
	execution := next.models
	next.models = nil
	backend, err := next.switchSession(opts, from, to)
	if err != nil {
		return backend, err
	}
	installed := backend.(dshBackend)
	installed.models = execution
	return installed, nil
}

func newModelSessionSnapshot(catalogVersion uint64, ref memberModelReference, profile dshProfile, entry modelEntry, runtime dsh.RuntimeIdentity, result dsh.ProbeResult) (modelSessionSnapshot, error) {
	if ref.Version == 0 || validateMemberHeader(formatVersion, ref.MemberIdentity) != nil {
		return modelSessionSnapshot{}, ErrIdentity
	}
	// The receipt verifies the catalog route; the member override is checked
	// locally and confirmed by ACP when the new generation opens.
	entry, err := ref.Selection.executionEntry(entry)
	if err != nil {
		return modelSessionSnapshot{}, err
	}
	if len(profile.ToolEnv) == 0 {
		profile.ToolEnv = nil
	}
	if len(profile.BinaryArgs) == 0 {
		profile.BinaryArgs = nil
	}
	profile.managedModel = false // execution snapshots must round-trip through JSON
	profile.Model = entry.materialize()
	profile.Model.WebTools = result.Web.Enabled()
	snapshot := modelSessionSnapshot{Version: 1, MemberIdentity: ref.MemberIdentity, Generation: "session.json.dsh", Selection: ref.Selection, SelectionVersion: ref.Version, CatalogVersion: catalogVersion, EntryID: entry.ID, EntryRevision: entry.Revision, CredentialRef: entry.CredentialRef, ExecutionDigest: entry.executionDigest(), Runtime: runtime, Profile: profile}
	if result.Routing != nil {
		snapshot.RoutingSHA256 = result.Routing.PluginSHA256
	}
	if err := snapshot.validate(ref.MemberIdentity); err != nil {
		return modelSessionSnapshot{}, err
	}
	return snapshot.clone(), nil
}

// Model snapshots and validation receipts still describe the DSH provider.
// Keep their runtime identity interpretation out of model application control.
func (c *modelController) checkTargetRuntime(ctx context.Context, target modelSessionSnapshot) error {
	if err := target.checkRouting(c.service.launcher.Routing); err != nil {
		return err
	}
	opts := dsh.Options{Execution: c.service.launcher.Execution, ExecutionBinding: c.service.launcher.ExecutionBinding, BinaryPath: target.Profile.BinaryPath, BinaryArgs: target.Profile.BinaryArgs, Artifact: target.Profile.Artifact}
	if c.manager != nil {
		if err := c.manager.config.models.bindGeneration(target, &opts); err != nil {
			return err
		}
	}
	actual, err := c.inspect(ctx, opts)
	if err != nil {
		return err
	}
	if err := agent.CheckRuntimeCompatibility(agent.RuntimeIdentity(actual), agent.RuntimeIdentity(target.Runtime)); err != nil {
		return errModelRuntimeIdentity
	}
	return nil
}

// A previous build tried to restore an unfrozen target before its first
// launch. Only retry that exact failed Open on the same pending generation.
// The scheduler still checks user intent, work identity and delivery gates.
func missingPendingModelFailure(opts SessionOptions, ref sessionReference, t *TurnRecord) bool {
	if t == nil || t.WorkID == "" || t.Status != "failed" || t.StopIntent != stopIntentNone || t.WorkGeneration != ref.Directory || !ref.Pending || ref.ManagedModel {
		return false
	}
	path := filepath.Join(filepath.Dir(opts.StatePath), ref.Directory+".model.json")
	_, err := readModelSessionSnapshot(path, opts.MemberIdentity, ref.Directory)
	return errors.Is(err, os.ErrNotExist) && t.Error == dshFailure(err).Error()
}
