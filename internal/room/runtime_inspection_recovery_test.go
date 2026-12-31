package room

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/agent/srt"
)

type failedRuntimeInspectionFactory struct {
	agent.Factory
	agent.FailureClassifier
	err error
}

func (f failedRuntimeInspectionFactory) InspectRuntime(context.Context, agent.Launch) (agent.RuntimeIdentity, error) {
	return agent.RuntimeIdentity{}, f.err
}

func TestRuntimeInspectionFailureRequiresExplicitEnable(t *testing.T) {
	b := dshBackend{model: &modelSessionSnapshot{}, factory: failedRuntimeInspectionFactory{defaultBackendFactory, defaultBackendFactory.(agent.FailureClassifier), errors.New("execution exit status 1")}}
	err := b.checkModelRuntime(t.Context(), dsh.Options{})
	if !errors.Is(err, errRuntimeInspectionFailed) {
		t.Fatal("probe failure lost its stage", err)
	}
	err = dshFailure(err)
	if !errors.Is(err, errBackendDisabled) || b.recoverableFailure(errors.Join(err, context.DeadlineExceeded)) {
		t.Fatal("install failure entered automatic retry", err)
	}
	for _, transient := range []error{context.Canceled, context.DeadlineExceeded, dsh.ErrUnavailable, dsh.ErrCleanupPending} {
		b.factory = failedRuntimeInspectionFactory{defaultBackendFactory, defaultBackendFactory.(agent.FailureClassifier), transient}
		err := b.checkModelRuntime(t.Context(), dsh.Options{})
		if !errors.Is(err, transient) || transient != dsh.ErrCleanupPending && errors.Is(err, errRuntimeInspectionFailed) {
			t.Fatal("temporary probe failure lost its recovery semantics", err)
		}
	}
}

type inspectionRecoveryFactory struct {
	agent.Factory
	open func(context.Context, dsh.Options) (dshComponent, error)
}

func (f inspectionRecoveryFactory) Open(ctx context.Context, l agent.Launch, _ bool) (agent.Component, error) {
	return f.open(ctx, componentOptions(l))
}
func (inspectionRecoveryFactory) InspectRuntime(ctx context.Context, l agent.Launch) (agent.RuntimeIdentity, error) {
	if l.BinaryPath == "/old-development-runtime" {
		return agent.RuntimeIdentity{}, errors.New("execution exit status 1")
	}
	result, err := successfulModelProbe(ctx, componentOptions(l))
	return agent.RuntimeIdentity(result.Identity), err
}

func TestRuntimeInspectionPendingOpenEnableUsesValidatedLauncher(t *testing.T) {
	var oldPath string
	f := continuationSchedulerWith(t, func(f *continuationSchedulerFixture, m *MemberAgent, b *dshBackend) {
		continuationRecoveryConfig(f, m, b)
		old := configureValidatedRotation(t, f.h.store, f.id, b)
		b.factory = inspectionRecoveryFactory{defaultBackendFactory, b.open}
		b.open = nil // Exercise the real PrepareOpen runtime probe, before ACP opens.
		ref := sessionReference{Version: 1, MemberIdentity: f.id, Directory: old.Generation, Pending: true, ManagedModel: true}
		if err := b.saveModelSnapshot(m.Options, ref); err != nil {
			t.Fatal(err)
		}
		if err := f.h.store.save(m.Options.StatePath, ref, maxPrivateFileBytes); err != nil {
			t.Fatal(err)
		}
		if err := f.h.store.saveScheduling(memberScheduling{Version: schedulingVersion, MemberIdentity: f.id, SessionGeneration: old.Generation}); err != nil {
			t.Fatal(err)
		}
		oldPath = filepath.Join(filepath.Dir(m.Options.StatePath), old.Generation+".model.json")
	})
	failed := f.settled(t, 1)
	if !failed.SessionResetRequired || f.opens.Load() != 0 || failed.WorkContinuation == nil {
		t.Fatal("preflight started a component or lost input", failed)
	}
	before, _ := os.ReadFile(oldPath)
	if _, err := f.svc.control(f.h.ctx, apiRequest{AgentID: f.id.AgentID, MembershipID: f.id.MembershipID}, "enable"); err != nil {
		t.Fatal(err)
	}
	next := f.attempt(t)
	v := inspectContinuation(t, next.input)
	if v.WorkID != failed.WorkContinuation.WorkID || next.input.execution.Generation == failed.CurrentGeneration || f.opens.Load() != 1 {
		t.Fatal("enable did not recover the original input on a fresh launcher", v)
	}
	after, _ := os.ReadFile(oldPath)
	if string(before) != string(after) {
		t.Fatal("enable modified old execution facts")
	}
	f.finish <- nil
	done := f.settled(t, 2)
	if done.WorkContinuation != nil || done.SessionResetRequired || done.Agent.Turn.Status != "completed" {
		t.Fatal(done)
	}
}

func TestPendingRuntimeInspectionHistoryRequiresValidUnstartedTarget(t *testing.T) {
	for _, mode := range []string{"legacy", "current", "mixed", "completed", "started", "missing-snapshot", "existing-directory"} {
		t.Run(mode, func(t *testing.T) {
			h := newRoomHarness(t, historyRoom(0, ""), nil)
			id := h.memberID("A", "generation-A")
			opts := adapterOptions(h.store, id)
			credentials, err := newModelCredentials(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			target := testModelTarget(t, id, credentials)
			target.Generation = sessionGenerationForOperation("12345678901234567890123456789012")
			b := dshBackend{store: h.store, model: &target}
			ref := sessionReference{Version: 1, MemberIdentity: id, Directory: target.Generation, Pending: mode != "started", ManagedModel: true}
			if err := b.saveModelSnapshot(opts, ref); err != nil {
				t.Fatal(err)
			}
			if err := h.store.save(opts.StatePath, ref, maxPrivateFileBytes); err != nil {
				t.Fatal(err)
			}
			a := AgentSnapshot{MemberIdentity: id, Turn: &TurnRecord{Status: "failed", WorkGeneration: ref.Directory,
				Error: errors.Join(errBackendPaused, errors.New("execution exit status 1")).Error()}}
			switch mode {
			case "current":
				a.Turn.Error = dshFailure(errors.Join(errRuntimeInspectionFailed, errors.New("execution exit status 1"))).Error()
			case "mixed":
				a.Turn.Error += "\ncleanup pending"
			case "completed":
				a.Turn.Status = "completed"
			case "missing-snapshot":
				if err := os.Remove(filepath.Join(filepath.Dir(opts.StatePath), ref.Directory+".model.json")); err != nil {
					t.Fatal(err)
				}
			case "existing-directory":
				if err := os.MkdirAll(filepath.Join(filepath.Dir(opts.StatePath), ref.Directory), 0700); err != nil {
					t.Fatal(err)
				}
			}
			svc := &service{ctx: t.Context(), store: h.store, dshProfiles: map[string]dshProfile{"fixture": {}}}
			result, err := svc.inspectBackendRecovery(opts, RunnerConfig{Profile: "fixture"}, a, true)
			if mode == "missing-snapshot" || mode == "existing-directory" {
				if err == nil {
					t.Fatal("invalid target authorized repair", result)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			want := mode == "legacy" || mode == "current"
			if (result.blocked == errRuntimeInspectionFailed.Error()) != want || result.recovery || result.runtimeResume {
				t.Fatal("incorrect repair eligibility", result)
			}
		})
	}
}

func TestRuntimeInspectionEnableContinuesSameInputWork(t *testing.T) {
	f := continuationSchedulerWith(t, continuationRecoveryConfig)
	a := f.attempt(t)
	readInputStream(t, a.input, "request", roomStreamRef(f.id), 20, true)
	root := inspectContinuation(t, a.input).WorkID
	f.finish <- errors.Join(errRuntimeInspectionFailed, errors.New("execution exit status 1"))
	first := f.settled(t, 1)
	if !first.SessionResetRequired || first.SessionRecovery != nil {
		t.Fatal(first)
	}
	// A failure does not resume itself. Explicit enable owns retry admission,
	// the service lifecycle lease, and the existing business settlement checks.
	f.advance(workContinuationDelay(2))
	f.quiet(t)
	if _, err := f.svc.control(f.h.ctx, apiRequest{AgentID: f.id.AgentID, MembershipID: f.id.MembershipID}, "enable"); err != nil {
		t.Fatal(err)
	}
	next := f.attempt(t)
	v := inspectContinuation(t, next.input)
	if v.WorkID != root || next.input.execution.Generation == a.input.execution.Generation || v.RetryGrants != 1 {
		t.Fatal("enable lost or failed to rebind retained work", v)
	}
	f.finish <- nil
	done := f.settled(t, 2)
	if done.SessionResetRequired || done.WorkContinuation != nil || done.Agent.Turn.Status != "completed" {
		t.Fatal(done)
	}
}

func TestNewSessionSelectionUsesRoomLauncherAndPreservesFrozenSnapshot(t *testing.T) {
	m, _, _ := onlineModelManager(t)
	r := createDirectConversation(t, m, directSelection("runtime-inspection"))
	saved, _ := readManagedRoom(t, m, r)
	id := modelMember(t, m, r)
	store, err := openStoreWithCatalog(m.roomDir(r.RoomID), r.RoomID, nil, m.platformCatalog)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	opts := adapterOptions(store, id)
	old, err := m.activationConfigUnlockedForModelTest(r.RoomIdentity, saved)
	if err != nil {
		t.Fatal(err)
	}
	old.Profile.BinaryPath = "/old-development-runtime"
	old.Generation = sessionGenerationForOperation("12345678901234567890123456789012")
	b := dshBackend{store: store, models: m.config.models, model: &old, profile: old.Profile}
	ref := sessionReference{Version: 1, MemberIdentity: id, Directory: old.Generation, Pending: true, ManagedModel: true}
	if err := b.saveModelSnapshot(opts, ref); err != nil {
		t.Fatal(err)
	}
	if err := store.save(opts.StatePath, ref, maxPrivateFileBytes); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(filepath.Dir(opts.StatePath), ref.Directory+".model.json")
	before, _ := os.ReadFile(path)
	next, err := b.latestModelSelection(opts)
	if err != nil {
		t.Fatal(err)
	}
	if next.profile.BinaryPath != saved.Runtime.DSH.BinaryPath || next.model.Profile.BinaryPath == old.Profile.BinaryPath ||
		next.profile.Workspace != old.Profile.Workspace || next.profile.Instructions != old.Profile.Instructions || !reflect.DeepEqual(next.profile.ToolEnv, old.Profile.ToolEnv) {
		t.Fatal("new target retained old launcher or lost member bindings", next.profile)
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Fatal("selection rewrote frozen generation")
	}
	// The new launcher still requires its own prepared validation.
	saved.Runtime.DSH.BinaryPath = "/unprepared-runtime"
	if err := writeServiceJSON(filepath.Join(store.dir, "room-config.json"), saved); err != nil {
		t.Fatal(err)
	}
	if _, err := b.latestModelSelection(opts); !errors.Is(err, errModelExecutionUnavailable) {
		t.Fatal("unverified launcher accepted", err)
	}
}

func configureValidatedRotation(t *testing.T, store *Store, id MemberIdentity, b *dshBackend) modelSessionSnapshot {
	t.Helper()
	credentials, err := newModelCredentials(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	old := testModelTarget(t, id, credentials)
	old.Generation = sessionGenerationForOperation("12345678901234567890123456789012")
	old.Profile.BinaryPath = "/old-development-runtime"
	fresh := old.Profile
	fresh.BinaryPath = os.Args[0]
	entry := modelTestEntry("B")
	entry.CredentialRef = old.CredentialRef
	result, _ := successfulModelProbe(t.Context(), dsh.Options{BinaryPath: fresh.BinaryPath})
	e := &modelExecution{Credentials: credentials, Catalog: modelCatalog{SchemaVersion: 1, Version: 1, Default: "B", Entries: []modelEntry{entry}},
		Validations: map[string]modelValidation{"B": probedModelValidation(entry, result)}}
	if err := e.prepareRuntimes(t.Context(), []dshProfile{fresh}, nil, agent.ExecutionBinding{}, func(ctx context.Context, o dsh.Options) (dsh.RuntimeIdentity, error) {
		r, err := successfulModelProbe(ctx, o)
		return r.Identity, err
	}); err != nil {
		t.Fatal(err)
	}
	runtime := &teamRuntime{ManagedModels: true}
	runtime.DSH.BinaryPath = fresh.BinaryPath
	state, err := store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	saved := managedRoomConfig{Version: managedConfigVersion, RoomIdentity: id.RoomIdentity, Runtime: runtime,
		Members: []managedMember{{MemberState: state.Members[0], ModelSelection: &modelSelection{Mode: "default"}, ModelSelectionVersion: 1}}}
	if err := writeServiceJSON(filepath.Join(store.dir, "room-config.json"), saved); err != nil {
		t.Fatal(err)
	}
	b.model, b.models, b.credentials, b.profile = &old, e, credentials, old.Profile

	return old
}

func TestOfflineRotationFirstOpenFreezesValidatedModel(t *testing.T) {
	store, opts, r, state := rotationFixture(t)
	r.Reason, r.Automatic, r.Recovery = "backend_recovery", true, true
	if err := reconcileRotation(store, opts, &r, &state); err != nil {
		t.Fatal(err)
	}
	b := dshBackend{store: store, open: func(_ context.Context, o dsh.Options) (dshComponent, error) {
		if o.BinaryPath != os.Args[0] || o.Credential == nil || o.Credential.Value != "new-bound-key" {
			t.Fatal("wrong launch selection")
		}
		return &adapterComponent{}, nil
	}}
	configureValidatedRotation(t, store, opts.MemberIdentity, &b)
	ref, exists, err := b.reference(opts)
	if err != nil || exists || !ref.Pending || ref.ManagedModel {
		t.Fatal(ref, err)
	}
	_, err = b.restoreModelSnapshot(opts, ref)
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	turn := TurnRecord{WorkID: "pending", WorkGeneration: r.To, Status: "failed", StopIntent: stopIntentNone, Error: dshFailure(err).Error()}
	if !missingPendingModelFailure(opts, ref, &turn) {
		t.Fatal("previous failed first open cannot retry")
	}
	turn.Error += "\nother failure"
	if missingPendingModelFailure(opts, ref, &turn) {
		t.Fatal("mixed failure allowed")
	}
	managed := ref
	managed.ManagedModel = true
	if _, _, err := b.sessionModel(opts, managed); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("lost frozen model accepted", err)
	}
	session, err := b.OpenSession(t.Context(), opts)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close(context.Background())
	frozen, err := b.restoreModelSnapshot(opts, ref)
	if err != nil || frozen.model.Generation != r.To || frozen.profile.BinaryPath != os.Args[0] {
		t.Fatal("new generation not frozen", err)
	}
	ref, exists, err = b.reference(opts)
	if err != nil || !exists || ref.Pending || !ref.ManagedModel {
		t.Fatal(ref, err)
	}
}

func TestEnableContinuesFailedModelRotationAcrossUpgrade(t *testing.T) {
	var models *modelExecution
	var backend dshBackend
	var closed, gates atomic.Int32
	h, svc, addr, id, opens := automaticHarness(t, 1, func(context.Context) error {
		closed.Add(1)
		return nil
	}, func(b *dshBackend) {
		room, err := b.store.LoadRoom()
		if err != nil {
			t.Fatal(err)
		}
		configureValidatedRotation(t, b.store, MemberIdentity{RoomIdentity: room.RoomIdentity, AgentID: room.Members[0].AgentID, MembershipID: room.Members[0].MembershipID}, b)
		models, backend = b.models, *b
	})
	svc.beginPlatformMemberChange = func(context.Context, MemberIdentity) (func(), error) {
		gates.Add(1)
		return func() {}, nil
	}
	key := modelProfileKey(dshProfile{BinaryPath: os.Args[0]})
	prepared := models.prepared[key]
	original := cloneModelRuntime(prepared.identity)
	original.BinaryPath = "/app/releases/old/bin/dsh"
	original.BinarySHA256 = strings.Repeat("a", 64)
	original.Execution = &agent.ExecutionIdentity{Kind: "srt", Version: "1", RuntimeSHA256: strings.Repeat("b", 64), CompatibilitySHA256: strings.Repeat("c", 64)}
	receipt := models.Validations["B"]
	receipt.Result.Identity = original
	receipt.ExecutionRuntime = &original
	models.Validations["B"] = receipt
	prepared.identity = cloneModelRuntime(original)
	models.prepared[key] = prepared

	controlMember(t, h, addr, id, "run", UnreadChanged{MemberIdentity: id}, false, false)
	automaticPost(t, h, addr, id, 1)
	first := waitMember(t, h.ctx, addr, id, func(s MemberStatus) bool { return !s.Active && s.Agent.TurnNumber == 1 })
	if first.Agent.Turn.Status != "completed" {
		t.Fatal(first.Agent.Turn)
	}
	current := cloneModelRuntime(original)
	current.BinaryPath = "/app/releases/new/bin/dsh"
	current.Execution.RuntimeSHA256 = strings.Repeat("d", 64)
	current.Execution.CompatibilitySHA256 = strings.Repeat("e", 64)
	prepared.identity = current
	models.mu.Lock()
	models.prepared[key] = prepared
	models.mu.Unlock()
	automaticPost(t, h, addr, id, 2)
	failed := func(s MemberStatus) bool { return s.Rotation != nil && s.Rotation.Status == "failed" }
	blocked := waitMember(t, h.ctx, addr, id, failed)
	r := blocked.Rotation
	if r.Phase != "old_closed" || r.FailedStep != "session_reference" || !strings.Contains(r.Error, "execution compatibility changed") ||
		blocked.Notice == nil || !strings.Contains(blocked.Notice.Message, "不兼容") || !strings.Contains(blocked.Notice.Message, "启用") {
		t.Fatal(r, blocked.Notice)
	}
	req := apiRequest{AgentID: id.AgentID, MembershipID: id.MembershipID}
	if _, err := svc.control(h.ctx, req, "enable"); err != nil {
		t.Fatal(err)
	}
	again := waitMember(t, h.ctx, addr, id, failed)
	if again.Rotation.OperationID != r.OperationID || again.CurrentGeneration != r.FromGeneration || opens.Load() != 1 {
		t.Fatal("failed enable changed the original operation", again)
	}
	if _, err := svc.control(h.ctx, req, "pause"); err != nil {
		t.Fatal(err)
	}
	if err := addr.Stop(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := addr.Wait(h.ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.recoverMemberRotation(id, *again.Agent); err == nil {
		t.Fatal("offline recovery bypassed model validation")
	}
	// Simulate startup publishing the verified old descriptor for this launcher.
	prepared.previous = map[string]srt.ModelUpgrade{original.BinaryPath: {Original: *original.Execution}}
	// A valid old execution digest alone cannot authorize another DSH launcher.
	prepared.identity.BinarySHA256 = strings.Repeat("f", 64)
	models.prepared[key] = prepared
	if _, err := models.target(id, modelSelection{Mode: "default"}, 1, dshProfile{BinaryPath: os.Args[0], Workspace: backend.profile.Workspace}); !errors.Is(err, errModelExecutionUnavailable) {
		t.Fatal("accepted changed launcher", err)
	}
	prepared.identity = current
	models.mu.Lock()
	models.prepared[key] = prepared
	models.mu.Unlock()
	addr, err := h.spawn(&MemberAgent{Options: adapterOptions(h.store, id), Store: h.store, Room: h.addr, Backend: backend,
		Restored: again.Agent, SessionMaxTurns: 1, RequestRotation: svc.requestMemberRotation, RequestRecovery: svc.requestMemberRecovery})
	if err != nil {
		t.Fatal(err)
	}
	svc.setTarget(id.MembershipID, addr)
	if restored := inspectMember(t, h.ctx, addr, id); !restored.Paused || !failed(restored) || restored.CurrentGeneration != r.FromGeneration {
		t.Fatal("restart discarded the original failed operation", restored)
	}
	if _, err := svc.control(h.ctx, req, "enable"); err != nil {
		t.Fatal(err)
	}
	done := waitMember(t, h.ctx, addr, id, func(s MemberStatus) bool { return !s.Active && s.Agent.TurnNumber == 2 })
	if done.Rotation.OperationID != r.OperationID || done.CurrentGeneration != r.ToGeneration || done.Rotation.Status != "completed" ||
		done.SessionRecovery != nil || done.Paused || done.SessionStartUsed != 1 || done.Agent.Turn.Status != "completed" ||
		closed.Load() != 1 || gates.Load() != 3 || opens.Load() != 2 {
		t.Fatal(done, done.Rotation, closed.Load(), gates.Load(), opens.Load())
	}
	dir := filepath.Dir(adapterOptions(h.store, id).StatePath)
	for generation, want := range map[string]dsh.RuntimeIdentity{r.FromGeneration: original, r.ToGeneration: current} {
		snapshot, err := readModelSessionSnapshot(filepath.Join(dir, generation+".model.json"), id, generation)
		if err != nil || !reflect.DeepEqual(snapshot.Runtime, want) {
			t.Fatal("wrong frozen runtime", generation, snapshot.Runtime, err)
		}
	}
}
