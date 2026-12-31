package room

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
)

// Component tests load no installed backend; explicitly prepare the same
// deterministic launcher identity used by their successful probe fixture.
func loadFixtureModelExecution(c startupConfig) (*modelExecution, error) {
	e, err := loadModelExecution(c)
	if err != nil {
		return nil, err
	}
	profiles, err := modelExecutionProfiles(c)
	if err != nil {
		return nil, err
	}
	err = e.prepareRuntimes(context.Background(), profiles, c.execution, c.executionBinding, func(ctx context.Context, o dsh.Options) (dsh.RuntimeIdentity, error) {
		r, err := successfulModelProbe(ctx, o)
		r.Identity.Agent = dsh.Artifact{}
		return r.Identity, err
	})
	return e, err
}

func TestModelExecutionPublishesCurrentCompatibleIdentity(t *testing.T) {
	catalog := modelTestCatalog()
	entry := catalog.Entries[0]
	profile := dshProfile{BinaryPath: "/fixture-dsh", Workspace: t.TempDir(), Instructions: "role"}
	result, _ := successfulModelProbe(t.Context(), dsh.Options{BinaryPath: profile.BinaryPath})
	result.Identity.Execution = &agent.ExecutionIdentity{Kind: "srt", Version: "1", RuntimeSHA256: strings.Repeat("a", 64), CompatibilitySHA256: strings.Repeat("b", 64)}
	receipt := probedModelValidation(entry, result)
	e := &modelExecution{Catalog: catalog, Validations: map[string]modelValidation{entry.ID: receipt}}
	id := MemberIdentity{RoomIdentity: RoomIdentity{RoomID: "room", RoomInstance: "instance"}, AgentID: "agent", MembershipID: "member"}
	selection := modelSelection{Mode: "default"}
	if _, err := e.target(id, selection, 1, profile); err == nil {
		t.Fatal("unprepared profile accepted")
	}
	current := cloneModelRuntime(result.Identity)
	current.Agent = dsh.Artifact{}
	current.Execution.RuntimeSHA256 = strings.Repeat("c", 64)
	var inspections atomic.Int32
	inspect := func(context.Context, dsh.Options) (dsh.RuntimeIdentity, error) {
		inspections.Add(1)
		return current, nil
	}
	if err := e.prepareRuntimes(t.Context(), []dshProfile{profile, profile}, nil, agent.ExecutionBinding{}, inspect); err != nil {
		t.Fatal(err)
	}
	if inspections.Load() != 1 {
		t.Fatal("successful profile was probed repeatedly")
	}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 10 {
				target, err := e.target(id, selection, 1, profile)
				if err != nil {
					t.Error(err)
					return
				}
				if target.Runtime.Execution.RuntimeSHA256 != current.Execution.RuntimeSHA256 || target.Runtime.Agent != receipt.Result.Identity.Agent {
					t.Error("new target copied the original observation")
				}
				target.Runtime.Execution.RuntimeSHA256 = "mutated"
			}
		}()
	}
	wg.Wait()
	if inspections.Load() != 1 || receipt.Result.Identity.Execution.RuntimeSHA256 != strings.Repeat("a", 64) || receipt.ExecutionRuntime.Execution.RuntimeSHA256 != strings.Repeat("a", 64) {
		t.Fatal("target construction inspected or mutated published facts")
	}
	other := profile
	other.BinaryArgs = []string{"/different.js"}
	if _, err := e.target(id, selection, 1, other); err == nil {
		t.Fatal("prepared identity borrowed by another profile")
	}
	// Both model check sites use the same rule, with no policy in probe scope.
	target, err := e.target(id, selection, 1, profile)
	if err != nil {
		t.Fatal(err)
	}
	b := dshBackend{model: &target, factory: runtimeFixtureFactory{identity: agent.RuntimeIdentity(current)}}
	if err := b.checkModelRuntime(t.Context(), dsh.Options{}); err != nil {
		t.Fatal(err)
	}
	c := modelController{service: &modelService{}, inspect: inspect}
	if err := c.checkTargetRuntime(t.Context(), target); err != nil {
		t.Fatal(err)
	}
	current.Execution.CompatibilitySHA256 = strings.Repeat("d", 64)
	if b.checkModelRuntime(t.Context(), dsh.Options{}) == nil || c.checkTargetRuntime(t.Context(), target) == nil {
		t.Fatal("model sites disagree with execution compatibility")
	}
}

type runtimeFixtureFactory struct {
	agent.Factory
	identity agent.RuntimeIdentity
}

func (f runtimeFixtureFactory) InspectRuntime(context.Context, agent.Launch) (agent.RuntimeIdentity, error) {
	return f.identity, nil
}

func TestModelExecutionReceiptRejectsCorruptionAndKeepsLegacyStrict(t *testing.T) {
	entry := modelTestCatalog().Entries[0]
	result, _ := successfulModelProbe(t.Context(), dsh.Options{BinaryPath: "/fixture-dsh"})
	r := probedModelValidation(entry, result)
	encoded, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	var decoded modelValidation
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatal(err)
	}
	decoded.ExecutionRuntime.Version = "changed"
	if _, err := decoded.executionRuntime(); err == nil {
		t.Fatal("invalid new field fell back to original Result")
	}
	for _, raw := range []string{`{"execution_runtime":null}`, `{"execution_runtime":{ "unknown":true }}`, `{"unknown":true}`} {
		if json.Unmarshal([]byte(raw), &decoded) == nil {
			t.Fatal("malformed field accepted", raw)
		}
	}
	r.ExecutionRuntime = nil
	if _, err := r.executionRuntime(); err != nil {
		t.Fatal("legacy native receipt changed", err)
	}
	r.Result.Identity.Execution = &agent.ExecutionIdentity{Kind: "srt", Version: "1", RuntimeSHA256: strings.Repeat("a", 64)}
	if _, err := r.executionRuntime(); err == nil {
		t.Fatal("unprepared isolated receipt admitted")
	}
	// Entry ID and revision are directory mappings, not new source bindings.
	r = probedModelValidation(entry, result)
	renamed := entry
	renamed.ID = "renamed"
	renamed.Revision++
	if !modelValidationMatches(renamed, r) {
		t.Fatal("legitimate receipt reuse rejected")
	}
}

func TestModelRuntimePreparationDoesNotRewriteReceipt(t *testing.T) {
	s, _, config := modelTestService(t)
	catalog, err := s.save(t.Context(), modelSave{Entry: modelTestEntry("A"), APIKey: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	config.Models = &catalog
	config.Runtime = &teamRuntime{}
	config.Runtime.DSH.BinaryPath = s.launcher.BinaryPath
	e, err := loadFixtureModelExecution(config)
	if err != nil {
		t.Fatal(err)
	}
	path := s.credentials.dir + "/../model-validations/" + catalog.Entries[0].executionDigest() + ".json"
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.target(MemberIdentity{RoomIdentity: RoomIdentity{RoomID: "room", RoomInstance: "instance"}, AgentID: "agent", MembershipID: "member"}, modelSelection{Mode: "default"}, 1, dshProfile{BinaryPath: s.launcher.BinaryPath, Workspace: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || string(before) != string(after) {
		t.Fatal("local target construction rewrote receipt", err)
	}
}

func TestModelRuntimeCorruptReceiptDoesNotTriggerAnotherProbe(t *testing.T) {
	s, _, _ := modelTestService(t)
	catalog, err := s.save(t.Context(), modelSave{Entry: modelTestEntry("A"), APIKey: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	entry := catalog.Entries[0]
	path := s.credentials.dir + "/../model-validations/" + entry.executionDigest() + ".json"
	mustWrite := func(data []byte) {
		t.Helper()
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	original, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s.probe = func(context.Context, dsh.Options) (dsh.ProbeResult, error) {
		t.Error("damaged execution identity triggered a model probe")
		return dsh.ProbeResult{}, ErrInvalid
	}
	for _, data := range [][]byte{[]byte(`{"execution_runtime":null}`), []byte(`{"execution_runtime":{"unknown":true}}`)} {
		mustWrite(data)
		if _, err := s.save(t.Context(), modelSave{Entry: entry, ExpectedVersion: catalog.Version}); !errors.Is(err, errModelExecutionUnavailable) {
			t.Fatal("damaged receipt was not explicitly unavailable", err)
		}
	}
	var receipt modelValidation
	if err := json.Unmarshal(original, &receipt); err != nil {
		t.Fatal(err)
	}
	receipt.ExecutionRuntime.Version = "changed"
	data, err := json.Marshal(receipt)
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(data)
	entry.Name = "Renamed"
	if _, err := s.save(t.Context(), modelSave{Entry: entry, ExpectedVersion: catalog.Version}); !errors.Is(err, errModelExecutionUnavailable) {
		t.Fatal("mismatched execution runtime was repaired implicitly", err)
	}
}

func TestModelRuntimeBindsOnlyFrozenGeneration(t *testing.T) {
	const old = "/app/releases/old/bin/dsh"
	const next = "/app/releases/new/bin/dsh"
	type execution struct{ agent.ExecutionFactory }
	retained, current := &execution{}, &execution{}
	models := modelExecution{retained: func(binary string) (agent.ExecutionFactory, error) {
		switch binary {
		case old:
			return retained, nil
		case next:
			return nil, nil
		default:
			return nil, os.ErrNotExist
		}
	}}
	target := modelSessionSnapshot{Runtime: dsh.RuntimeIdentity{BinaryPath: old, Execution: &agent.ExecutionIdentity{Kind: "srt"}}}
	base := dsh.Options{BinaryPath: "/app/current/bin/dsh", Execution: current}
	restored := base
	if err := models.bindGeneration(target, &restored); err != nil || restored.BinaryPath != old || restored.Execution != retained {
		t.Fatal("frozen generation did not select its original deployment", err)
	}
	target.Runtime.BinaryPath = next
	rotated := base
	if err := models.bindGeneration(target, &rotated); err != nil || rotated.BinaryPath != next || rotated.Execution != current {
		t.Fatal("new generation inherited old runtime", err)
	}
	target.Runtime.BinaryPath = "/app/releases/missing/bin/dsh"
	if err := models.bindGeneration(target, &base); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("missing release allowed fallback", err)
	}
	target.Runtime.BinaryPath = old
	base.BinaryPath = next
	if err := models.bindGeneration(target, &base); !errors.Is(err, errModelExecutionUnavailable) {
		t.Fatal("replaced explicit pin", err)
	}
}
