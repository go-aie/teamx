package room

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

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
	// Even when the selected adapter recognizes a timeout, the mixed
	// preflight diagnostic must deny rotation independently.
	original := defaultBackendFactory
	defer func() { defaultBackendFactory = original }()
	defaultBackendFactory = classifiedFactory{Factory: original, retry: context.DeadlineExceeded}
	if !(dshBackend{}).recoverableHistory(a) || runtimePreflightFailure(a) {
		t.Fatal("fixture does not exercise generic recovery collision")
	}
	result, err := svc.inspectBackendRecovery(opts, RunnerConfig{Kind: "dsh", Profile: "fixture"}, a, true)
	if err != nil || result.recovery || result.runtimeResume || result.blocked == "" {
		t.Fatal("mixed chain authorized replacement", result, err)
	}
}
