package room

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/klauspost/compress/zstd"
)

func saveModelFailure(t *testing.T, dir string, id MemberIdentity, turn uint64, status int, tool bool) {
	t.Helper()
	policy, _ := json.Marshal(policyContext{MemberIdentity: id, CurrentTurn: turn})
	var call string
	seq := 2
	if tool {
		call = `{"seq":2,"type":"tool/call","data":{"turn":1,"step":1,"callId":"call","name":"send","arguments":"{}"}}` + "\n"
		seq++
	}
	data := fmt.Sprintf(`{"type":"session","id":"original","cwd":"workspace","version":4}
{"seq":0,"type":"turn/start","data":{"turn":1}}
{"seq":1,"type":"user/message","data":{"role":"user","content":[{"type":"text","text":%q}]}}
%s{"seq":%d,"type":"turn/end","data":{"turn":1,"reason":{"kind":"error","error":{"status":%d}}}}
`, "Member policy context (JSON):\n"+string(policy)+"\n", call, seq, status)
	path := filepath.Join(dir, "home", "sessions", "workspace", "original", "session.v4.jsonl.zstd")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	enc, err := zstd.NewWriter(nil, zstd.WithEncoderConcurrency(1))
	if err != nil {
		t.Fatal(err)
	}
	defer enc.Close()
	if err := os.WriteFile(path, enc.EncodeAll([]byte(data), nil), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "backend.json"), []byte(`{"version":1,"workspace":"workspace","sessionId":"original","configSHA256":"digest"}`), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestModelRotationRenewsOnlyRejectedWork(t *testing.T) {
	parallelFixtureTest(t)
	credentials, err := newModelCredentials(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := continuationSchedulerWith(t, func(f *continuationSchedulerFixture, m *MemberAgent, b *dshBackend) {
		b.credentials = credentials
	})
	a := f.attempt(t)
	readInputStream(t, a.input, "request", roomStreamRef(f.id), 20, true)
	root := inspectContinuation(t, a.input).WorkID
	for i := 1; i <= 3; i++ {
		// Backoff is persisted against wall time. Don't admit the next
		// attempt before we observe this turn settling.
		f.clock.Store(time.Now().UnixNano())
		f.finish <- &dsh.StopError{Reason: "max_turn_requests"}
		f.settled(t, uint64(i))
		f.advance(time.Hour)
		f.attempt(t)
	}
	rpc := errors.New("ACP request failed (code -32603)")
	f.finish <- errors.Join(dsh.ErrUncertain, rpc, fmt.Errorf("%w: %w", dsh.ErrRecoveryUnsupported, rpc))
	s := f.settled(t, 4)
	dir := filepath.Join(f.h.store.dir, "agents", f.id.MembershipID)
	generation := filepath.Join(dir, s.CurrentGeneration)
	target := testModelTarget(t, f.id, credentials)
	r := &rotationRecord{MemberIdentity: f.id, Reason: "model_change", ModelTarget: &target, From: s.CurrentGeneration}
	saveModelFailure(t, generation, f.id, 3, 401, false)
	if modelRejection(dir, s.Agent.Turn, r) != "" {
		t.Fatal("accepted stale provider failure")
	}
	saveModelFailure(t, generation, f.id, 4, 0, false)
	if modelRejection(dir, s.Agent.Turn, r) != "" {
		t.Fatal("generic ACP failure authorized repair")
	}
	saveModelFailure(t, generation, f.id, 4, 401, true)
	if modelRejection(dir, s.Agent.Turn, r) != "" {
		t.Fatal("model error after a tool call authorized repair")
	}
	saveModelFailure(t, generation, f.id, 4, 401, false)
	unrelated := *s.Agent.Turn
	unrelated.Error += "\nadditional close failure"
	if modelRejection(dir, &unrelated, r) != "" {
		t.Fatal("unrelated shutdown failure authorized repair")
	}
	if modelRejection(dir, s.Agent.Turn, r) == "" {
		t.Fatalf("rejection not recognized: %+v", s.Agent.Turn)
	}
	f.blocked.Store(true)
	_, err = f.addr.Call[MemberStatus](f.h.ctx, ControlMember{MemberIdentity: f.id, Action: "rotate", Reason: "model_change", modelTarget: &target})
	if err != nil {
		t.Fatal(err)
	}
	s = waitMember(t, f.h.ctx, f.addr, f.id, func(s MemberStatus) bool { return s.Rotation != nil && s.Rotation.Status == "completed" })
	if s.WorkContinuation.AutoResumeAttempts != 2 || s.WorkContinuation.RetryGrants != 1 {
		t.Fatal(s.WorkContinuation)
	}
	f.quiet(t)
	f.blocked.Store(false)
	f.advance(time.Hour)
	next := f.attempt(t)
	v := inspectContinuation(t, next.input)
	if v.WorkID != root || v.AutoResumeAttempts != 3 || v.CurrentExecution.Generation == r.From {
		t.Fatal("wrong retry", v)
	}
	f.finish <- nil
	f.settled(t, 5)
}

func TestModelRepairAfterFailedDirectShutdown(t *testing.T) {
	parallelFixtureTest(t)
	f, s := settledStartupTurn(t, "normal")
	store := f.h.store
	room, err := store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	room.IsDirect = true
	if err := store.SaveRoom(room); err != nil {
		t.Fatal(err)
	}
	id := f.id
	agent, err := store.LoadAgent(id)
	if err != nil {
		t.Fatal(err)
	}
	rpc := "ACP request failed (code -32603)"
	failure := dsh.ErrRecoveryUnsupported.Error() + ": " + rpc
	agent.Turn.EndKind = ""
	agent.Turn.Error = errors.Join(errBackendPaused, errBackendDisabled, dsh.ErrUncertain, errors.New(rpc), errors.New(failure)).Error()
	if err := store.SaveAgent(agent); err != nil {
		t.Fatal(err)
	}
	opts := adapterOptions(store, id)
	dir := filepath.Join(filepath.Dir(opts.StatePath), s.CurrentGeneration)
	saveModelFailure(t, dir, id, agent.TurnNumber, 401, false)
	state, err := store.loadScheduling(id)
	if err != nil {
		t.Fatal(err)
	}
	credentials, err := newModelCredentials(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := testModelTarget(t, id, credentials)
	op, _ := newOpaqueID()
	target.Generation = sessionGenerationForOperation(op)
	r := &rotationRecord{Version: rotationVersion, MemberIdentity: id, OperationID: op, Reason: "model_change", From: s.CurrentGeneration, To: target.Generation, Phase: "prepared", BaseUsed: state.Used, ModelTarget: &target}
	if err := store.saveRotation(*r); err != nil {
		t.Fatal(err)
	}
	if err := reconcileRotation(store, opts, r, &state); err == nil || store.repairedDirectShutdown(room, failure) {
		t.Fatal("unsettled original execution allowed recovery")
	}
	if err := os.WriteFile(filepath.Join(dir, "settled.json"), []byte(`{"version":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := reconcileRotation(store, opts, r, &state); err != nil {
		t.Fatal(err)
	}
	if !store.repairedDirectShutdown(room, failure) || store.repairedDirectShutdown(room, "unrelated shutdown error") {
		t.Fatal("shutdown receipt not matched to rotated member")
	}
	// Reopen the same failed work twice before its next reservation. Only the
	// first startup can grant the additional attempt.
	store.mu.Lock()
	work, err := store.loadMemberContinuationLocked(id)
	store.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	work.AutoResumeAttempts = 3
	work.Checksum = workChecksum(work)
	if err := store.save(filepath.Join(filepath.Dir(opts.StatePath), "continuation.json"), work, workContinuationBytes); err != nil {
		t.Fatal(err)
	}
	path := store.dir
	for range 2 {
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
		store, err = OpenStore(path, id.RoomID)
		if err != nil {
			t.Fatal(err)
		}
		f.h.store = store
		svc := &service{ctx: f.h.ctx, store: store, unifiedInputs: true, inputAdapters: storageAdapters(), maxTurns: 16}
		if _, err := svc.inputStorage(id); err != nil {
			t.Fatal(err)
		}
		member := recoveredMember{id: id, contextReset: true, automatic: true}
		if err := svc.restoreScheduling(&member, agent); err != nil {
			t.Fatal(err)
		}
		if v := store.continuationStatus(id); !member.resume || v == nil || v.AutoResumeAttempts != 2 || v.RetryGrants != 1 || v.WorkID != work.WorkID {
			t.Fatal("restart lost or duplicated model repair", v)
		}
	}
	state.Enabled = false
	if err := store.saveScheduling(state); err != nil {
		t.Fatal(err)
	}
	if store.repairedDirectShutdown(room, failure) {
		t.Fatal("explicit pause overridden")
	}
}

type modelCheckFactory struct {
	agent.Factory
	want agent.FailedTurn
}

func (f modelCheckFactory) RejectedModelShutdown(turn agent.FailedTurn) string {
	if turn != f.want {
		return ""
	}
	return "original shutdown"
}

func TestModelRejectionUsesOriginalGeneration(t *testing.T) {
	dir := t.TempDir()
	id := MemberIdentity{RoomIdentity: RoomIdentity{RoomID: "r", RoomInstance: "i"}, MembershipID: "m", AgentID: "a"}
	r := rotationRecord{MemberIdentity: id, ModelTarget: &modelSessionSnapshot{}, Reason: "model_change", From: initialSessionGeneration(SessionOptions{StatePath: "session.json"}), To: "replacement"}
	turn := TurnRecord{WorkID: "work", WorkGeneration: r.From, Number: 2, Status: "failed", StopIntent: stopIntentNone, Error: "request rejected"}
	original := defaultBackendFactory
	defer func() { defaultBackendFactory = original }()
	defaultBackendFactory = struct{ agent.Factory }{original}
	if modelRejection(dir, &turn, &r) != "" {
		t.Fatal("missing check authorized repair")
	}
	defaultBackendFactory = modelCheckFactory{original, agent.FailedTurn{MemberIdentity: id, StateDir: filepath.Join(dir, r.From), Turn: turn.Number, Failure: turn.Error}}
	if modelRejection(dir, &turn, &r) != "original shutdown" {
		t.Fatal("lost original rejection")
	}
	stopped := turn
	stopped.StopIntent = stopIntentUser
	different := turn
	different.WorkGeneration = r.To
	manual := r
	manual.Reason = "manual"
	if modelRejection(dir, &stopped, &r) != "" || modelRejection(dir, &different, &r) != "" || modelRejection(dir, &turn, &manual) != "" {
		t.Fatal("backend evidence bypassed repair eligibility")
	}
}
