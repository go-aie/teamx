package room

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/modelrouting"
	"github.com/pelletier/go-toml/v2"
)

type builtinModelProbe func(context.Context, dsh.Options) (dsh.ProbeResult, error)

func checkFirstModelHome(c startupConfig, protected ...[]string) error {
	if c.externalOnly() {
		return checkExternalRooms(c)
	}
	if len(protected) > 0 {
		return requireFreshModelHomeKeeping(c, protected[0])
	}
	return requireFreshModelHome(c)
}

// Catalog validation and config publication are shared by first use and online management.
type modelService struct {
	observe               func()
	removeLegacyModel     bool
	launcherConfigMissing bool
	legacyKeyEnv          string // Only fresh prefilled homes; removed in the same catalog commit.
	document              *configDocument
	credentials           *modelCredentials
	launcher              dsh.Options
	current               modelCatalog // Protected by document.mu, shared with time-zone writes.
	probeSlot             chan struct{}
	probe                 builtinModelProbe
}

func newModelService(config startupConfig, settings *systemSettings, home string, protected ...[]string) (*modelService, error) {
	if config.Runtime != nil && config.Runtime.Model.ModelID != "" {
		return nil, errors.New("existing runtime models require migration; model writes are not enabled")
	}
	if settings == nil || settings.path != config.path {
		return nil, ErrIdentity
	}
	if config.Server.DataDir != nil && (config.Models == nil || len(config.Models.Entries) == 0) {
		err := checkFirstModelHome(config, protected...)
		if err != nil {
			return nil, err
		}
	}
	if config.Models != nil && len(config.Models.Entries) > 0 {
		if _, err := loadModelExecution(config); err != nil {
			return nil, err
		}
	}
	credentials, err := newModelCredentials(home)
	if err != nil {
		return nil, err
	}
	s := &modelService{document: settings.configDocument, credentials: credentials, current: modelCatalog{SchemaVersion: 1}, probeSlot: make(chan struct{}, 1), probe: dsh.Probe}
	s.launcher.Routing = config.routing
	s.launcher.Environment = startupEnvironment(config.Env)
	s.launcher.Execution, s.launcher.ExecutionBinding = config.execution, config.executionBinding
	if config.Models != nil {
		s.current = config.Models.clone()
	}
	if err := s.current.validate(); err != nil {
		return nil, err
	}
	if config.Runtime != nil {
		s.launcher.Artifact = config.Runtime.DSH.Artifact
		s.launcher.BinaryPath = config.Runtime.DSH.BinaryPath
		s.launcher.BinaryArgs = append([]string(nil), config.Runtime.DSH.BinaryArgs...)
	}
	return s, nil
}
func (s *modelService) snapshot() modelCatalog {
	s.document.mu.Lock()
	defer s.document.mu.Unlock()
	return s.current.clone()
}

type modelSave struct {
	beforeCommit    func(modelCatalog, modelCatalog) error
	afterCommit     func(dsh.WebProbe)
	Entry           modelEntry
	APIKey          string `json:"-"`
	OperationID     string
	ExpectedVersion uint64
	MakeDefault     bool
}

// A bounded immutable candidate is validated outside the config mutex. The
// commit rechecks the expected version and original file before publication.
func (s *modelService) save(ctx context.Context, input modelSave) (modelCatalog, error) {
	select {
	case s.probeSlot <- struct{}{}:
		defer func() { <-s.probeSlot }()
	default:
		return s.snapshot(), ErrBusy
	}
	current := s.snapshot()
	if current.Version != input.ExpectedVersion {
		return current, ErrConflict
	}
	entry := input.Entry.clone()
	entry.Unverified = false
	if entry.Protocol == "" {
		entry.Protocol = "openai-completions"
	}
	if err := dsh.CheckRouting(entry.materialize(), s.launcher.Routing); err != nil {
		return current, err
	}
	var old *modelEntry
	for i := range current.Entries {
		if current.Entries[i].ID == entry.ID {
			value := current.Entries[i].clone()
			old = &value
			break
		}
	}
	if old != nil {
		entry.CredentialRef = old.CredentialRef
		entry.PendingDeletion = old.PendingDeletion
		if old.PendingDeletion {
			return current, ErrBusy
		}
	} else {
		entry.CredentialRef = ""
		entry.PendingDeletion = false
	}
	newRef := ""
	if input.APIKey != "" {
		same := false
		// Identical key bytes can share one immutable binding across entries.
		// This preserves execution equality when only the selected entry changes.
		for _, candidate := range current.Entries {
			existing, err := s.credentials.get(candidate.CredentialRef)
			if err == nil && existing.Value == input.APIKey {
				entry.CredentialRef = candidate.CredentialRef
				same = true
				break
			}
		}
		if !same {
			var err error
			newRef, err = s.credentials.put(input.APIKey)
			if err != nil {
				return current, err
			}
			entry.CredentialRef = newRef
		}
	}
	retain := false
	defer func() {
		if newRef != "" && !retain {
			_ = os.Remove(filepath.Join(s.credentials.dir, newRef))
			_ = os.Remove(filepath.Join(filepath.Dir(s.credentials.dir), "model-validations", entry.executionDigest()+".json"))
		}
	}()
	if entry.CredentialRef == "" {
		return current, invalidField("api_key", "enter an API key")
	}
	entry.Revision = 1
	if old != nil {
		entry.Revision = old.Revision
		if !entry.sameExecution(*old) {
			if entry.Revision == ^uint64(0) {
				return current, ErrCapacity
			}
			entry.Revision++
		}
	}
	next := current.clone()
	next.ExternalOnly = false
	found := false
	for i := range next.Entries {
		if next.Entries[i].ID == entry.ID {
			next.Entries[i] = entry
			found = true
		}
	}
	if !found {
		next.Entries = append(next.Entries, entry)
	}
	if input.MakeDefault || next.Default == "" {
		next.Default = entry.ID
	}
	unchanged := reflect.DeepEqual(next, current)
	if unchanged && input.beforeCommit == nil {
		var receipt modelValidation
		path := filepath.Join(filepath.Dir(s.credentials.dir), "model-validations", entry.executionDigest()+".json")
		receiptErr := readSnapshot(path, &receipt, maxPrivateFileBytes)
		if receiptErr != nil && !errors.Is(receiptErr, os.ErrNotExist) {
			return current, errors.Join(errModelExecutionUnavailable, receiptErr)
		}
		if receiptErr == nil && currentValidation(entry, receipt, s.launcher.Routing) {
			if _, err := receipt.executionRuntime(); err != nil {
				return current, err
			}
			return current, nil
		}
	}
	if next.Version == ^uint64(0) {
		return current, ErrCapacity
	}
	next.Version++
	if err := next.validate(); err != nil {
		return current, err
	}
	executionChanged := old == nil || !entry.sameExecution(*old)
	if !executionChanged {
		var receipt modelValidation
		path := filepath.Join(filepath.Dir(s.credentials.dir), "model-validations", entry.executionDigest()+".json")
		receiptErr := readSnapshot(path, &receipt, maxPrivateFileBytes)
		if receiptErr != nil && !errors.Is(receiptErr, os.ErrNotExist) {
			return current, errors.Join(errModelExecutionUnavailable, receiptErr)
		}
		executionChanged = receiptErr != nil || !currentValidation(entry, receipt, s.launcher.Routing)
		// A display-only edit does not authorize revalidating an upgraded provider.
		if executionChanged && entry.AutoProfile != "" && entry.Name != old.Name && !input.MakeDefault {
			return current, &dsh.ProbeError{Stage: "routing", Code: "validation_required"}
		}
		if !executionChanged {
			if _, err := receipt.executionRuntime(); err != nil {
				return current, err
			}
		}
	}
	defaultExecutionChanged := false
	if next.Default != current.Default {
		before, err := current.resolve(modelSelection{Mode: "default"})
		after, afterErr := next.resolve(modelSelection{Mode: "default"})
		defaultExecutionChanged = err != nil || afterErr != nil || !before.sameExecution(after)
	}
	// An explicit "validate and save" without edits can refresh an old
	// gateway receipt. A display-name edit alone needs no network request.
	refresh := unchanged && input.beforeCommit != nil && !input.MakeDefault && entry.Protocol == "openai-completions"
	var detected dsh.WebProbe
	if executionChanged || defaultExecutionChanged || refresh {
		started := time.Now()
		receipt, err := s.validateEntry(ctx, entry, s.probeWhenAvailable)
		stage, code, level := "complete", "ok", slog.LevelInfo
		if err != nil {
			stage, code, level = "validation", "failed", slog.LevelWarn
			var probe *dsh.ProbeError
			if errors.As(err, &probe) {
				stage, code = probe.Stage, probe.Code
			} else if errors.Is(err, context.DeadlineExceeded) {
				code = "timeout"
			} else if errors.Is(err, context.Canceled) {
				code = "cancelled"
			}
		}
		// Only authored categories and correlation IDs enter the service log.
		// Upstream errors may contain credentials, prompts or private paths.
		slog.Log(ctx, level, "model validation finished", "space_id", s.launcher.ExecutionBinding.SpaceID, "operation_id", input.OperationID,
			"stage", stage, "code", code, "duration_ms", time.Since(started).Milliseconds())
		if err != nil {
			return current, err
		}
		// A timeout can retain an older capability in the receipt. Report only
		// the current probe, even when the same credential is used again.
		detected = receipt.Web
		if err := s.saveProbe(entry, old, receipt); err != nil {
			return current, err
		}
	}
	if err := ctx.Err(); err != nil {
		return current, err
	}
	if input.beforeCommit != nil {
		if err := input.beforeCommit(current, next); err != nil {
			return current, err
		}
	}
	s.document.mu.Lock()
	defer s.document.mu.Unlock()
	err := s.document.commitLocked(func(source []byte) ([]byte, func(), error) {
		if s.current.Version != input.ExpectedVersion {
			return nil, nil, ErrConflict
		}
		var disk startupConfig
		if err := toml.Unmarshal(source, &disk); err != nil {
			return nil, nil, ErrConflict
		}
		var diskVersion uint64
		if disk.Models != nil {
			diskVersion = disk.Models.Version
		}
		if diskVersion != s.current.Version {
			return nil, nil, ErrConflict
		}
		if s.removeLegacyModel || s.legacyKeyEnv != "" {
			var err error
			paths := [][]string{{"runtime", "model"}}
			if s.legacyKeyEnv != "" {
				paths = append(paths, []string{"env", s.legacyKeyEnv})
			}
			source, err = removeConfigSubtrees(source, paths...)
			if err != nil {
				return nil, nil, err
			}
		}
		if s.launcherConfigMissing {
			runtime := teamRuntime{}
			runtime.DSH.BinaryPath, runtime.DSH.BinaryArgs, runtime.DSH.Artifact = s.launcher.BinaryPath, s.launcher.BinaryArgs, s.launcher.Artifact
			launcher, err := toml.Marshal(map[string]any{"runtime": map[string]any{"dsh": runtime.DSH}})
			if err != nil {
				return nil, nil, err
			}
			source, err = removeConfigSubtrees(source, []string{"runtime"})
			if err != nil {
				return nil, nil, err
			}
			source = append(append(source, '\n'), launcher...)
		}
		patched, err := patchModelCatalog(source, next)
		return patched, func() {
			s.current = next.clone()
			if s.observe != nil {
				s.observe()
			}
			if input.afterCommit != nil {
				input.afterCommit(detected)
			}
		}, err
	})
	retain = s.document.pending != nil || s.current.Version == next.Version && reflect.DeepEqual(s.current, next)
	return s.current.clone(), err
}

// All model-change paths require the same proof before publishing a target.
func (s *modelService) validateEntry(ctx context.Context, entry modelEntry, probe builtinModelProbe) (dsh.ProbeResult, error) {
	opts := s.launcher
	opts.Model = entry.materialize()
	if err := dsh.CheckRouting(opts.Model, opts.Routing); err != nil {
		return dsh.ProbeResult{}, err
	}
	key, err := s.credentials.get(entry.CredentialRef)
	if err != nil {
		return dsh.ProbeResult{}, err
	}
	opts.Credential = key
	result, err := probe(ctx, opts)
	if err != nil {
		return result, err
	}
	if !result.Text || !result.ToolRoundTrip || !result.Cleanup || result.Identity.Version == "" || result.Identity.Agent == (dsh.Artifact{}) {
		return result, errors.New("model validation did not complete text, tool and cleanup checks")
	}
	return result, checkRoutingProof(entry, result, opts.Routing)
}

// DSH's probe slot is shared across Spaces. An admission rejection has not
// started a request, so queue briefly instead of failing another user's setup
// or model update. Never retry a probe that entered execution or failed cleanup.
func (s *modelService) probeWhenAvailable(ctx context.Context, opts dsh.Options) (dsh.ProbeResult, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	ticker := time.NewTicker(250 * time.Millisecond)
	defer ticker.Stop()
	for {
		if err := ctx.Err(); err != nil {
			return dsh.ProbeResult{}, err
		}
		result, err := s.probe(ctx, opts)
		var rejected *dsh.ProbeError
		if !errors.As(err, &rejected) || rejected.Stage != "admission" || rejected.Code != "busy" {
			return result, err
		}
		select {
		case <-ctx.Done():
			return dsh.ProbeResult{}, ctx.Err()
		case <-ticker.C:
		}
	}
}

type modelValidation struct {
	EntryID          string               `json:"entry_id"`
	Revision         uint64               `json:"revision"`
	ExecutionDigest  string               `json:"execution_digest"`
	CredentialRef    string               `json:"credential_ref"`
	Result           dsh.ProbeResult      `json:"result"`
	ExecutionRuntime *dsh.RuntimeIdentity `json:"execution_runtime,omitempty"`
}

func (r *modelValidation) UnmarshalJSON(data []byte) error {
	type plain modelValidation
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return err
	}
	if raw, present := fields["execution_runtime"]; present && bytes.Equal(bytes.TrimSpace(raw), []byte("null")) {
		return errors.New("invalid model execution runtime")
	}
	var value plain
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&value); err != nil {
		return err
	}
	*r = modelValidation(value)
	return nil
}

func cloneModelRuntime(id dsh.RuntimeIdentity) dsh.RuntimeIdentity {
	id.BinaryArgs = append([]string(nil), id.BinaryArgs...)
	id.ScriptSHA256 = append([]string(nil), id.ScriptSHA256...)
	if id.Execution != nil {
		value := *id.Execution
		id.Execution = &value
	}
	return id
}

func probedModelValidation(entry modelEntry, result dsh.ProbeResult) modelValidation {
	runtime := cloneModelRuntime(result.Identity)
	result.Identity = cloneModelRuntime(result.Identity)
	return modelValidation{EntryID: entry.ID, Revision: entry.Revision, ExecutionDigest: entry.executionDigest(), CredentialRef: entry.CredentialRef, Result: result, ExecutionRuntime: &runtime}
}

func (r modelValidation) executionRuntime() (dsh.RuntimeIdentity, error) {
	if r.ExecutionRuntime == nil {
		// Unprepared SRT receipts require explicit offline maintenance. Runtime
		// preparation never rewrites their original validation evidence.
		if r.Result.Identity.Execution != nil && r.Result.Identity.Execution.Kind == "srt" {
			return dsh.RuntimeIdentity{}, errors.Join(errModelExecutionUnavailable, errors.New("model execution identity is missing; offline maintenance required"))
		}
		return cloneModelRuntime(r.Result.Identity), nil
	}
	id := *r.ExecutionRuntime
	if id.Agent != r.Result.Identity.Agent {
		return dsh.RuntimeIdentity{}, errors.Join(errModelExecutionUnavailable, errors.New("model execution Agent association changed"))
	}
	// A normalized receipt retains its old probe as audit evidence. Its optional
	// execution projection is backend-owned; validate all fixed associations even
	// when the old proof is no longer loaded after a generation change.
	expected := cloneModelRuntime(r.Result.Identity)
	if expected.Execution != nil && expected.Execution.CompatibilitySHA256 == "" && id.Execution != nil && id.Execution.CompatibilitySHA256 != "" {
		if err := agent.CheckExecutionCompatibility(expected.Execution, expected.Execution); err != nil {
			return dsh.RuntimeIdentity{}, errors.Join(errModelExecutionUnavailable, err)
		}
		if err := agent.CheckExecutionCompatibility(id.Execution, id.Execution); err != nil {
			return dsh.RuntimeIdentity{}, errors.Join(errModelExecutionUnavailable, err)
		}
		expected.Execution.RuntimeSHA256 = id.Execution.RuntimeSHA256
		expected.Execution.CompatibilitySHA256 = id.Execution.CompatibilitySHA256
	}
	if err := agent.CheckRuntimeCompatibility(agent.RuntimeIdentity(id), agent.RuntimeIdentity(expected)); err != nil {
		return dsh.RuntimeIdentity{}, errors.Join(errModelExecutionUnavailable, err)
	}
	return cloneModelRuntime(id), nil
}

// Offline maintenance can verify the recorded facts without having the plugin.
func modelValidationMatches(entry modelEntry, receipt modelValidation) bool {
	proof := receipt.Result.Routing
	if entry.AutoProfile == "" && proof != nil || entry.AutoProfile != "" && (proof == nil || !proof.Verified || len(proof.PluginSHA256) != 64) {
		return false
	}
	return receipt.ExecutionDigest == entry.executionDigest() && receipt.CredentialRef == entry.CredentialRef && receipt.Result.Text && receipt.Result.ToolRoundTrip && receipt.Result.Cleanup && receipt.Result.Identity.Version != "" && receipt.Result.Identity.Agent != (dsh.Artifact{})
}

func checkRoutingProof(entry modelEntry, result dsh.ProbeResult, plugin modelrouting.Plugin) error {
	if err := dsh.CheckRouting(entry.materialize(), plugin); err != nil {
		return err
	}
	if entry.AutoProfile != "" && (result.Routing == nil || !result.Routing.Verified || result.Routing.PluginSHA256 != plugin.Digest()) {
		return &dsh.ProbeError{Stage: "routing", Code: "validation_required"}
	}
	return nil
}

func currentValidation(entry modelEntry, receipt modelValidation, plugin modelrouting.Plugin) bool {
	return modelValidationMatches(entry, receipt) && checkRoutingProof(entry, receipt.Result, plugin) == nil
}

// Keep a confirmed capability through a timeout or a rate limit, only for
// the same endpoint and immutable key. A definite rejection clears it.
func (s *modelService) saveProbe(entry modelEntry, old *modelEntry, result dsh.ProbeResult) error {
	if old != nil && entry.Protocol == "openai-completions" && old.Protocol == entry.Protocol &&
		old.CredentialRef == entry.CredentialRef && strings.TrimRight(old.BaseURL, "/") == strings.TrimRight(entry.BaseURL, "/") &&
		(result.Web.Search == nil || result.Web.Fetch == nil) {
		var prior modelValidation
		path := filepath.Join(filepath.Dir(s.credentials.dir), "model-validations", old.executionDigest()+".json")
		if readSnapshot(path, &prior, maxPrivateFileBytes) == nil && currentValidation(*old, prior, s.launcher.Routing) {
			if result.Web.Search == nil {
				result.Web.Search = prior.Result.Web.Search
			}
			if result.Web.Fetch == nil {
				result.Web.Fetch = prior.Result.Web.Fetch
			}
		}
	}
	return saveModelValidation(s.credentials.dir, probedModelValidation(entry, result))
}

func saveModelValidation(dir string, record modelValidation) error {
	// Separate receipts from immutable key files; no key values are serialized.
	path := filepath.Join(filepath.Dir(dir), "model-validations")
	if err := makeDurableDir(path); err != nil {
		return err
	}
	return writeModelValidation(path, record)
}

// Kept deliberately explicit for the migration implementation: comparison
// covers wire parameters and resolved key bytes, including three-state compat.
func sameLegacyModel(a, b dsh.ModelConfig, keyA, keyB string) bool {
	if keyA == "" || keyB == "" {
		return false
	}
	if a.Protocol == "" {
		a.Protocol = "deepseek-messages"
	}
	if b.Protocol == "" {
		b.Protocol = "deepseek-messages"
	}
	return reflect.DeepEqual(parametersFromLegacyModel(a).materialize(), parametersFromLegacyModel(b).materialize()) && keyA == keyB
}

func writeModelValidation(dir string, record modelValidation) error {
	storage := &snapshotWriter{ops: defaultSnapshotOps()}
	return storage.save(filepath.Join(dir, record.ExecutionDigest+".json"), record, maxPrivateFileBytes)
}
