package room

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
)

type legacyExecutionFixture struct {
	agent.ExecutionFactory
	current, old agent.ExecutionIdentity
}

func (f legacyExecutionFixture) CheckCompatibility(a, e agent.ExecutionIdentity) error {
	a.PolicySHA256 = ""
	e.PolicySHA256 = ""
	if a != f.current || e != f.old {
		return errors.New("unproved baseline")
	}
	return nil
}
func TestLegacyModelReceiptNormalizationPreservesFactsAndSurvivesWithoutProof(t *testing.T) {
	catalog := modelTestCatalog()
	entry := catalog.Entries[0]
	profile := dshProfile{BinaryPath: "/fixture-dsh"}
	credentials, err := newModelCredentials(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	result, _ := successfulModelProbe(t.Context(), dsh.Options{BinaryPath: profile.BinaryPath})
	result.ImageAdvertised = true
	old := agent.ExecutionIdentity{Kind: "srt", Version: "1", RuntimeSHA256: strings.Repeat("a", 64)}
	result.Identity.Execution = &old
	receipt := probedModelValidation(entry, result)
	receipt.ExecutionRuntime = nil
	if err := saveModelValidation(credentials.dir, receipt); err != nil {
		t.Fatal(err)
	}
	current := cloneModelRuntime(result.Identity)
	current.Agent = dsh.Artifact{}
	current.Execution.RuntimeSHA256 = strings.Repeat("b", 64)
	current.Execution.CompatibilitySHA256 = strings.Repeat("c", 64)
	factory := legacyExecutionFixture{current: *current.Execution, old: old}
	other := entry
	other.ID = "reused-entry"
	other.Revision = 9
	catalog.Entries = append(catalog.Entries, other)
	reused := receipt
	reused.EntryID = other.ID
	reused.Revision = other.Revision
	e := &modelExecution{Catalog: catalog, Credentials: credentials, Validations: map[string]modelValidation{entry.ID: receipt, other.ID: reused}}
	inspect := func(context.Context, dsh.Options) (dsh.RuntimeIdentity, error) { return current, nil }
	if err := e.prepareRuntimes(t.Context(), []dshProfile{profile}, nil, agent.ExecutionBinding{}, inspect); err != nil {
		t.Fatal(err)
	}
	if e.Validations[entry.ID].ExecutionRuntime != nil {
		t.Fatal("missing proof normalized a receipt")
	}
	if err := e.prepareRuntimes(t.Context(), []dshProfile{profile}, factory, agent.ExecutionBinding{}, inspect); err != nil {
		t.Fatal(err)
	}
	normalized := e.Validations[entry.ID]
	if e.Validations[other.ID].ExecutionRuntime == nil || e.Validations[other.ID].Revision != other.Revision {
		t.Fatal("legal digest reuse was not normalized")
	}
	if !reflect.DeepEqual(normalized.Result, receipt.Result) || normalized.ExecutionRuntime == nil || normalized.ExecutionRuntime.Agent != receipt.Result.Identity.Agent {
		t.Fatal("probe facts changed")
	}
	before, err := os.ReadFile(filepath.Join(filepath.Dir(credentials.dir), "model-validations", entry.executionDigest()+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := normalized.executionRuntime(); err != nil {
		t.Fatal("normalized receipt still needs original baseline", err)
	}
	normalized.EntryID = "reused"
	normalized.Revision++
	if _, err := normalized.executionRuntime(); err != nil {
		t.Fatal("catalog projection changed identity association", err)
	}
	if err := e.prepareRuntimes(t.Context(), []dshProfile{profile}, nil, agent.ExecutionBinding{}, inspect); err != nil {
		t.Fatal(err)
	}
	after, _ := os.ReadFile(filepath.Join(filepath.Dir(credentials.dir), "model-validations", entry.executionDigest()+".json"))
	if string(before) != string(after) {
		t.Fatal("normalization was not idempotent")
	}
	invalidProbe := normalized
	invalidProbe.Result.Identity = cloneModelRuntime(normalized.Result.Identity)
	invalidProbe.Result.Identity.Execution.RuntimeSHA256 = "invalid"
	if _, err := invalidProbe.executionRuntime(); err == nil {
		t.Fatal("new field masked corrupt legacy probe identity")
	}
	normalized.ExecutionRuntime.BinaryArgs = []string{"changed"}
	if _, err := normalized.executionRuntime(); err == nil {
		t.Fatal("new field corruption fell back to Result")
	}
}

func TestRuntimePreflightFailureRecognizesWholeChainOnly(t *testing.T) {
	known := errBackendPaused.Error() + "\nDSH installation changed after model validation"
	for _, tc := range []struct {
		status, text, stop string
		want               bool
	}{
		{"failed", known, "", true}, {"running", known, "", false}, {"interrupted", known, "", false},
		{"failed", known + "\ncleanup pending", "", false}, {"failed", "DSH runtime error", "", false}, {"failed", known, stopIntentUser, false},
	} {
		a := AgentSnapshot{Turn: &TurnRecord{Status: tc.status, Error: tc.text, StopIntent: tc.stop}}
		if runtimePreflightFailure(a) != tc.want {
			t.Fatal(tc)
		}
	}
}

func TestRuntimePreflightSchedulingPreservesIntentAndHistory(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		h := newRoomHarness(t, historyRoom(1, "work"), nil)
		id := h.memberID("A", "generation-A")
		failed := AgentSnapshot{Version: formatVersion, MemberIdentity: id, TurnNumber: 2, LastOfferedUnreadSeq: 1, Turn: &TurnRecord{Number: 2, Status: "failed", SnapshotSeq: 1, OfferedUnreadSeq: 1, Error: errBackendPaused.Error() + "\nDSH installation changed after model validation"}}
		if err := h.store.SaveAgent(failed); err != nil {
			t.Fatal(err)
		}
		scheduling := memberScheduling{Version: schedulingVersion, MemberIdentity: id, Enabled: enabled, Used: 2, SessionGeneration: "session.json.dsh"}
		if err := h.store.saveScheduling(scheduling); err != nil {
			t.Fatal(err)
		}
		recovered := recoveredMember{id: id, automatic: true, backendResume: true, runtimeResume: true}
		svc := &service{store: h.store, maxTurns: 16}
		if err := svc.restoreScheduling(&recovered, failed); err != nil {
			t.Fatal(err)
		}
		if recovered.resume != enabled || recovered.recovery || recovered.used != 2 {
			t.Fatal(recovered)
		}
		saved, err := h.store.LoadAgent(id)
		if err != nil || !reflect.DeepEqual(saved, failed) {
			t.Fatal("restoration rewrote failed input", saved, err)
		}
		scheduling.SessionRecovery = &sessionRecovery{Stage: "backend", Blocked: true}
		scheduling.SessionRecovery.NextAt = time.Now()
		scheduling.SessionRecovery.Attempts = 1
		if err := h.store.saveScheduling(scheduling); err != nil {
			t.Fatal(err)
		}
		if err := svc.restoreScheduling(&recovered, failed); err != nil {
			t.Fatal(err)
		}
		if recovered.resume {
			t.Fatal("blocked recovery was cleared")
		}
	}
}

func TestRuntimePreflightMixedFailureDoesNotChooseGenericRotation(t *testing.T) {
	h := newRoomHarness(t, historyRoom(1, "work"), nil)
	id := h.memberID("A", "generation-A")
	opts := adapterOptions(h.store, id)
	if err := os.MkdirAll(filepath.Dir(opts.StatePath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := writeServiceJSON(opts.StatePath, sessionReference{Version: 1, MemberIdentity: id, Directory: "session.json.dsh"}); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(filepath.Dir(opts.StatePath), "session.json.dsh"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := writeServiceJSON(filepath.Join(filepath.Dir(opts.StatePath), "session.json.dsh/backend.json"), map[string]any{"version": 1, "sessionId": "original", "configSHA256": "fixture", "stopped": true}); err != nil {
		t.Fatal(err)
	}
	svc := &service{ctx: t.Context(), store: h.store, dshProfiles: map[string]dshProfile{"fixture": {}}}
	a := AgentSnapshot{MemberIdentity: id, Turn: &TurnRecord{Status: "failed", Error: errBackendPaused.Error() + "\nDSH installation changed after model validation\n" + context.DeadlineExceeded.Error()}}
	if !recoverableDSHHistory(a) || runtimePreflightFailure(a) {
		t.Fatal("fixture does not exercise generic recovery collision")
	}
	result, err := svc.inspectBackendRecovery(opts, RunnerConfig{Kind: "dsh", Profile: "fixture"}, a, true)
	if err != nil || result.recovery || result.runtimeResume || result.blocked == "" {
		t.Fatal("mixed chain authorized replacement", result, err)
	}
}
