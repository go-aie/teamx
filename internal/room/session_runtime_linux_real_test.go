//go:build e2e && linux

package room

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/actorx"
	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/agent/srt"
	"github.com/pelletier/go-toml/v2"
)

// Explicit two-process acceptance in a disposable Linux filesystem. The outer
// harness upgrades real system packages between before/after, never the host.
func TestSessionRuntimeLinuxReal(t *testing.T) {
	runSessionRuntimeLinuxReal(t, os.Getenv("TEAMX_SESSION_RUNTIME_S1_STAGE"), "/acceptance", "/opt/session-release", "")
}

func TestSessionRuntimeLegacyLinuxReal(t *testing.T) {
	stage := os.Getenv("TEAMX_SESSION_RUNTIME_S2_STAGE")
	if stage == "" {
		t.Skip("explicit isolated Linux stage required")
	}
	for _, mode := range []string{"direct", "backup"} {
		if stage == "reject-legacy" && mode != "direct" {
			continue
		}
		if stage == "updated-descriptor" && mode != "backup" {
			continue
		}
		t.Run(mode, func(t *testing.T) {
			runSessionRuntimeLinuxReal(t, stage, "/acceptance/"+mode, "/opt/teamx/releases/session-release", mode)
		})
	}
}

type historicalSRTExecution struct{ agent.ExecutionFactory }

func (f historicalSRTExecution) RouteEndpoint(raw string) (string, error) {
	return f.ExecutionFactory.(agent.EndpointRouter).RouteEndpoint(raw)
}

func (f historicalSRTExecution) Identify(r agent.ExecutionRequest) (agent.ExecutionIdentity, error) {
	id, err := f.ExecutionFactory.Identify(r)
	id.CompatibilitySHA256 = ""
	return id, err
}

func runSessionRuntimeLinuxReal(t *testing.T, stage, root, release, legacy string) {
	if stage == "" {
		t.Skip("explicit isolated Linux stage required")
	}
	manifest := root + "/manifest.json"
	inputPath := root + "/input.json"
	storePath := root + "/room"
	if legacy != "" {
		manifest = root + "/home/execution/session-release.json"
		inputPath = "/acceptance/input.json"
		storePath = root + "/home/data"
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var input struct {
		Entry modelEntry
		Key   string
	}
	must(readSnapshot(inputPath, &input, maxPrivateFileBytes))
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Minute)
	defer cancel()
	if stage == "descriptor" || stage == "updated-descriptor" {
		if os.Geteuid() != 0 {
			t.Fatal("descriptor is prepared by isolated container administrator")
		}
		u, err := url.Parse(input.Entry.BaseURL)
		must(err)
		config, err := srt.InstalledConfig(release, []string{root + "/home"}, []string{u.Scheme + "://" + u.Host, "http://127.0.0.1:1"})
		must(err)
		if legacy != "" && stage == "descriptor" {
			config.SchemaVersion = 0
			config.ReadOnly = append(config.ReadOnly, config.HostLibraries...)
			config.HostLibraries = nil
		}
		must(os.MkdirAll(filepath.Dir(manifest), 0700))
		data, err := json.Marshal(config)
		must(err)
		must(os.WriteFile(manifest, data, 0600))
		return
	}
	if os.Geteuid() == 0 {
		t.Fatal("execution must use non-root core with no capabilities")
	}
	if legacy != "" && (stage == "after" || stage == "after-continue") {
		r := serviceRegistration{Root: filepath.Dir(filepath.Dir(release)), Home: root + "/home", Execution: "srt", Platform: "linux", UID: os.Getuid(), GID: os.Getgid(), InstallationID: "isolated-legacy-" + legacy}
		backup := ""
		if legacy == "backup" {
			backup = root + "/baseline-backup"
			if _, err := prepareServiceExecutionMaintenance(ctx, r, ""); stage == "after" && err == nil {
				t.Fatal("updated descriptor guessed missing legacy baseline")
			}
		}
		maintenance, err := prepareServiceExecutionMaintenance(ctx, r, backup)
		must(err)
		if len(maintenance.inventory.Dependencies) == 0 {
			t.Fatal("legacy dependencies were not inventoried")
		}
		must(maintenance.commit(r))
		retry, err := prepareServiceExecutionMaintenance(ctx, r, backup)
		must(err)
		must(retry.commit(r))
	}
	config, err := srt.ReadDeploymentConfig(manifest)
	if (stage == "reject" || stage == "reject-legacy") && err != nil {
		return
	}
	must(err)
	factory := srt.New(config)
	if stage == "reject-legacy" {
		if err := factory.Check(ctx); err != nil {
			return
		}
		var fact struct {
			Marker, SessionID, Generation string
			Runtime                       dsh.RuntimeIdentity
		}
		must(readSnapshot(root+"/expected.json", &fact, maxPrivateFileBytes))
		id, err := factory.Identify(agent.ExecutionRequest{})
		must(err)
		if err := agent.CheckExecutionCompatibility(&id, fact.Runtime.Execution, factory); err == nil {
			t.Fatal("unproved legacy identity accepted")
		}
		return
	}
	if stage == "reject" {
		if err := factory.Check(ctx); err == nil {
			t.Fatal("changed fixed program or unprotected/missing library accepted")
		}
		return
	}
	if stage != "before" && stage != "after" && stage != "before-finalize" && stage != "after-continue" && stage != "final-safety" {
		t.Fatal("unsupported stage")
	}
	report := map[string]any{"status": "failed", "stage": stage, "real_dsh": true, "real_model": true, "external_business_writes": 0, "uid": os.Geteuid()}
	completed := false
	defer func() {
		if completed && !t.Failed() {
			report["status"] = "passed"
		}
		data, _ := json.MarshalIndent(report, "", "  ")
		if err := os.WriteFile(root+"/"+stage+"-report.json", data, 0600); err != nil {
			t.Error(err)
		}
	}()
	must(factory.Check(ctx))
	execution := factory.ForSpace("acceptance-user", "acceptance-space")
	if legacy != "" && (stage == "before" || stage == "before-finalize") {
		execution = historicalSRTExecution{execution}
	}
	binding := agent.ExecutionBinding{UserID: "acceptance-user", SpaceID: "acceptance-space"}
	credentials, err := newModelCredentials(root + "/home")
	must(err)
	var catalog modelCatalog
	if stage == "before" {
		if _, err := os.Stat(storePath); !os.IsNotExist(err) {
			t.Fatal("fresh acceptance root required")
		}
		key, err := credentials.put(input.Key)
		must(err)
		input.Entry.CredentialRef = key
		input.Entry.PendingDeletion = false
		input.Entry.Unverified = false
		catalog = modelCatalog{SchemaVersion: 1, Version: 1, Default: input.Entry.ID, Entries: []modelEntry{input.Entry}}
		data, err := json.Marshal(catalog)
		must(err)
		must(os.WriteFile(root+"/catalog.json", data, 0600))
	} else {
		must(readSnapshot(root+"/catalog.json", &catalog, maxPrivateFileBytes))
	}
	entry := catalog.Entries[0]
	profile := dshProfile{BinaryPath: config.Node.Path, BinaryArgs: []string{release + "/runtime/dsh/node_modules/@deepseek-ai/dsh/lib/bin.js"}, Workspace: root + "/workspace", Instructions: "This is an isolated private-memory acceptance. Do not use tools, read files, send messages or perform actions. Remember the private secret when supplied. Answer subsequent memory questions from private conversation history only."}
	must(os.MkdirAll(profile.Workspace, 0700))
	key, err := credentials.get(entry.CredentialRef)
	must(err)
	if stage == "before" {
		result, err := dsh.Probe(ctx, dsh.Options{Execution: execution, ExecutionBinding: binding, BinaryPath: profile.BinaryPath, BinaryArgs: profile.BinaryArgs, Model: entry.materialize(), Credential: key})
		must(err)
		if !result.Text || !result.ToolRoundTrip || !result.Cleanup {
			t.Fatal("incomplete real probe")
		}
		receipt := probedModelValidation(entry, result)
		if legacy != "" {
			receipt.ExecutionRuntime = nil
		}
		must(saveModelValidation(credentials.dir, receipt))
		report["probe_text_tool_cleanup"] = true
	}
	startup := startupConfig{path: root + "/home/config.toml", Models: &catalog}
	if legacy != "" {
		startup.Runtime = &teamRuntime{}
		startup.Runtime.DSH.BinaryPath = profile.BinaryPath
		startup.Runtime.DSH.BinaryArgs = profile.BinaryArgs
		startup.Deployment.Execution.Kind = "srt"
		startup.Deployment.Execution.Manifest = manifest
		if stage == "before" {
			data, err := toml.Marshal(startup)
			must(err)
			must(os.WriteFile(startup.path, data, 0600))
		}
	}
	models, err := loadModelExecution(startup)
	must(err)
	if legacy != "" && (stage == "before" || stage == "before-finalize") {
		// The pre-upgrade fixture uses the original synchronous identity projection,
		// producing authentic old receipts/snapshots without the new optional field.
		var receipt modelValidation
		must(readSnapshot(filepath.Join(root, "home/model-validations", entry.executionDigest()+".json"), &receipt, maxPrivateFileBytes))
		id := cloneModelRuntime(receipt.Result.Identity)
		receipt.ExecutionRuntime = &id
		models.Validations[entry.ID] = receipt
	}
	must(models.prepareRuntimes(ctx, []dshProfile{profile}, execution, binding, inspectSelectedRuntime))
	store := openTestStore(t, storePath)
	state := historyRoom(0, "")
	if legacy != "" && stage != "before" {
		state, err = store.LoadRoom()
		must(err)
	} else {
		if legacy != "" {
			state = historyRoom(1, "isolated acceptance trigger")
		}
		must(store.SaveRoom(state))
	}
	id := MemberIdentity{RoomIdentity: state.RoomIdentity, AgentID: "A", MembershipID: "generation-A"}
	opts := adapterOptions(store, id)
	opts.CLIPath = release + "/bin/teamx"
	target, err := models.target(id, modelSelection{Mode: "default"}, 1, profile)
	must(err)
	access := &serverAccess{
		space:      SpaceContext{SpaceID: binding.SpaceID, OwnerUserID: binding.UserID, RuntimeEpoch: "acceptance-epoch"},
		identity:   &personalRegistration{User: User{ID: binding.UserID, Status: "active", AuthVersion: 1}, Space: SpaceRecord{ID: binding.SpaceID, OwnerUserID: binding.UserID, Status: "active"}},
		executions: map[[32]byte]executionBinding{},
	}
	if _, err := access.bindExecution(executionBinding{}); err != nil {
		t.Fatal("isolated access fixture", err)
	}
	backend := dshBackend{execution: execution, access: access, store: store, credentials: credentials, model: &target, profile: target.Profile, turnTimeout: 2 * time.Minute}
	text := ""
	backend.prepare = func(context.Context, UnreadChanged, uint64, bool) (*dshMaterials, error) {
		return &dshMaterials{groups: []materialGroup{{notice: materialNotice{request: attachmentRequest{Seq: 1}, author: "acceptance", created: time.Now(), text: text}}}, check: func(context.Context) error { return nil }}, nil
	}
	type savedFact struct {
		Marker, SessionID, Generation string
		Runtime                       dsh.RuntimeIdentity
	}
	var fact savedFact
	if stage == "final-safety" {
		var prior map[string]any
		must(readSnapshot(root+"/after-continue-report.json", &prior, maxPrivateFileBytes))
		if prior["status"] != "passed" {
			t.Fatal("positive acceptance has not completed")
		}
		ref, exists, err := backend.reference(opts)
		must(err)
		if !exists || ref.Directory != prior["new_generation"] {
			t.Fatal("accepted new generation changed")
		}
		frozen, err := backend.restoreModelSnapshot(opts, ref)
		must(err)
		verifyPausedRuntimeGeneration(t, ctx, store, frozen, opts, ref.Directory)
		a, err := store.LoadAgent(id)
		must(err)
		scheduling, err := store.loadScheduling(id)
		must(err)
		if a.TurnNumber != 1 || scheduling.Used != a.TurnNumber || !runtimePreflightFailure(a) {
			t.Fatal("final fixture lost historical failed count")
		}
		report["paused_real_generation_admission"], report["failed_fact_and_count_preserved"] = true, true
		report["model_calls"], report["session_starts"] = 0, 0
		completed = true
		return
	}
	if stage == "before-finalize" {
		must(readSnapshot(root+"/expected.json", &fact, maxPrivateFileBytes))
		ref, exists, err := backend.reference(opts)
		must(err)
		if !exists || ref.Directory != fact.Generation {
			t.Fatal("original closed generation missing during fixture finalization")
		}
		must(defaultBackendFactory.CheckResume(filepath.Join(filepath.Dir(opts.StatePath), ref.Directory)))
		must(prepareLegacyAcceptancePending(t, root, backend, opts, target))
		if legacy == "backup" {
			must(saveLegacyAcceptanceBackup(ctx, root, release))
		}
		report["fixture_finalized_without_model_call"] = true
		report["generation"], report["session_id"] = fact.Generation, fact.SessionID
		completed = true
		return
	}
	if stage == "before" {
		var random [16]byte
		_, err := rand.Read(random[:])
		must(err)
		fact.Marker = "PRIVATE_" + hex.EncodeToString(random[:])
		text = "Remember this private secret code: " + fact.Marker + ". Reply only MEMORIZED."
	} else {
		must(readSnapshot(root+"/expected.json", &fact, maxPrivateFileBytes))
		text = "What exact private secret code did I ask you to remember in our earlier conversation? Reply only with the code. Do not use tools or read files."
		backend.recover = true
	}
	var refBefore sessionReference
	var frozenBefore []byte
	if stage == "after" || stage == "after-continue" {
		var exists bool
		refBefore, exists, err = backend.reference(opts)
		must(err)
		if !exists || refBefore.Directory != fact.Generation {
			t.Fatal("original generation missing")
		}
		frozenBefore, err = os.ReadFile(filepath.Join(filepath.Dir(opts.StatePath), fact.Generation+".model.json"))
		must(err)
		if target.Runtime.Execution.RuntimeSHA256 == fact.Runtime.Execution.RuntimeSHA256 || legacy == "" && target.Runtime.Execution.CompatibilitySHA256 != fact.Runtime.Execution.CompatibilitySHA256 {
			t.Fatal("real library update did not produce dual identity change")
		}
	}
	var diagnostic backendDiagnostic
	if stage != "after-continue" {
		session, err := backend.OpenSession(ctx, opts)
		if session != nil {
			defer session.Close(context.Background())
		}
		must(err)
		must(session.Run(ctx, UnreadChanged{MemberIdentity: id}))
		must(session.Close(ctx))
	} else {
		var prior map[string]any
		must(readSnapshot(root+"/after-report.json", &prior, maxPrivateFileBytes))
		if prior["original_private_memory"] != true || prior["original_snapshot_unchanged"] != true {
			t.Fatal("original memory was not confirmed before fixture continuation")
		}
		must(defaultBackendFactory.CheckResume(filepath.Join(filepath.Dir(opts.StatePath), fact.Generation)))
		report["original_memory_evidence_reused_without_prompt"] = true
	}
	must(readSnapshot(filepath.Join(filepath.Dir(opts.StatePath), "dsh-turn.json"), &diagnostic, maxPrivateFileBytes))
	answer := diagnostic.Result
	if len(answer.Tools) != 0 {
		t.Fatal("private-memory acceptance unexpectedly used tools")
	}
	ref, _, err := backend.reference(opts)
	must(err)
	var runtime struct {
		SessionID string                   `json:"sessionId"`
		Execution *agent.ExecutionIdentity `json:"execution"`
		Stopped   bool                     `json:"stopped"`
	}
	// backend.json has its own strict decoder in the production backend.
	readBackendLoose := func(generation string) {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(filepath.Dir(opts.StatePath), generation, "backend.json"))
		must(err)
		must(json.Unmarshal(data, &runtime))
	}
	readBackendLoose(ref.Directory)
	if !runtime.Stopped || runtime.SessionID == "" {
		t.Fatal("normal close evidence missing")
	}
	report["generation"], report["session_id"] = ref.Directory, runtime.SessionID
	if stage == "before" {
		fact.SessionID, fact.Generation, fact.Runtime = runtime.SessionID, ref.Directory, target.Runtime
		data, err := json.Marshal(fact)
		must(err)
		must(os.WriteFile(root+"/expected.json", data, 0600))
		if legacy != "" {
			must(prepareLegacyAcceptancePending(t, root, backend, opts, target))
			if legacy == "backup" {
				must(saveLegacyAcceptanceBackup(ctx, root, release))
			}
		}
		completed = true
		return
	}
	if !strings.Contains(answer.Text, fact.Marker) || ref.Directory != fact.Generation || runtime.SessionID != fact.SessionID {
		t.Fatal("original Session identity or private memory did not survive real host library update")
	}
	if runtime.Execution.RuntimeSHA256 != target.Runtime.Execution.RuntimeSHA256 || runtime.Execution.PolicySHA256 == "" {
		t.Fatal("resumed backend did not record current actual execution")
	}
	frozenAfter, err := os.ReadFile(filepath.Join(filepath.Dir(opts.StatePath), fact.Generation+".model.json"))
	must(err)
	if string(frozenBefore) != string(frozenAfter) {
		t.Fatal("frozen generation was rewritten")
	}
	report["original_private_memory"], report["original_snapshot_unchanged"] = true, true
	if legacy != "" {
		verifyLegacyAcceptancePending(t, ctx, root, backend, opts, target, report)
	}
	op, err := newOpaqueID()
	must(err)
	nextGeneration := sessionGenerationForOperation(op)
	backend.recover = false
	next, err := backend.switchModel(opts, fact.Generation, nextGeneration, target)
	must(err)
	pending, exists, err := next.(dshBackend).reference(opts)
	must(err)
	if exists || !pending.Pending || pending.Directory != nextGeneration {
		t.Fatal("rotation did not retain its authorized lazy target")
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(opts.StatePath), nextGeneration)); !os.IsNotExist(err) {
		t.Fatal("pending target started eagerly")
	}
	text = "Reply only NEW_GENERATION without tools."
	rotated, err := next.OpenSession(ctx, opts)
	if rotated != nil {
		defer rotated.Close(context.Background())
	}
	must(err)
	must(rotated.Run(ctx, UnreadChanged{MemberIdentity: id}))
	must(rotated.Close(ctx))
	readBackendLoose(nextGeneration)
	if runtime.SessionID == fact.SessionID || runtime.Execution.RuntimeSHA256 != target.Runtime.Execution.RuntimeSHA256 || runtime.Execution.CompatibilitySHA256 != target.Runtime.Execution.CompatibilitySHA256 {
		t.Fatal("new generation used stale identity")
	}
	report["rotation_pending_lazy_create"], report["new_generation_current_identity"] = true, true
	report["new_generation"], report["new_session_id"] = nextGeneration, runtime.SessionID
	if legacy != "" {
		plain, err := srt.ReadConfig(manifest)
		must(err)
		fresh := srt.New(plain)
		must(fresh.Check(ctx))
		independent := next.(dshBackend)
		independent.execution = fresh.ForSpace(binding.UserID, binding.SpaceID)
		independent.recover = true
		text = "Reply only INDEPENDENT_RESUME without tools."
		resumed, err := independent.OpenSession(ctx, opts)
		must(err)
		must(resumed.Run(ctx, UnreadChanged{MemberIdentity: id}))
		must(resumed.Close(ctx))
		report["new_generation_without_legacy_mapping"] = true
		r := serviceRegistration{Root: filepath.Dir(filepath.Dir(release)), Home: root + "/home", Execution: "srt", UID: os.Getuid()}
		must(writeServiceJSON(root+"/home/spaces.json", spaceDirectory{Version: 1, Spaces: []SpaceRecord{{ID: "archived-legacy", Status: "archived", Roots: spaceRoots{Home: r.Home}}}}))
		inventory, err := serviceExecutionDependencies(r)
		must(err)
		found := false
		for _, dep := range inventory.Dependencies {
			found = found || dep.Status == "archived"
		}
		if !found {
			t.Fatal("old archived current generation was omitted")
		}
		report["archived_legacy_dependency_reported"] = true
	}
	verifyPausedRuntimeGeneration(t, ctx, store, next.(dshBackend), opts, nextGeneration)
	report["paused_real_generation_admission"] = true
	completed = true
}

func verifyPausedRuntimeGeneration(t *testing.T, ctx context.Context, store *Store, pausedBackend dshBackend, opts SessionOptions, nextGeneration string) {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	id := opts.MemberIdentity
	pausedBackend.recover = true
	var restored *AgentSnapshot
	var used uint64
	value, err := store.LoadAgent(id)
	if err == nil {
		restored = &value
		used = value.TurnNumber
	} else if !os.IsNotExist(err) {
		must(err)
	}
	must(store.saveScheduling(memberScheduling{Version: schedulingVersion, MemberIdentity: id, Enabled: false, Used: used, SessionStartUsed: used, SessionGeneration: nextGeneration}))
	closedBytes, err := os.ReadFile(filepath.Join(filepath.Dir(opts.StatePath), nextGeneration, "backend.json"))
	must(err)
	roomActor, err := NewRoom(store)
	must(err)
	actors, err := actorx.NewRuntime(ctx)
	must(err)
	defer func() {
		if err := actors.Close(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	roomAddr, err := actors.Spawn(roomActor)
	must(err)
	memberAddr, err := actors.Spawn(&MemberAgent{Options: opts, Store: store, Room: roomAddr, Backend: pausedBackend, Restored: restored, RestoredTurnsUsed: used, SessionMaxTurns: 16})
	must(err)
	must(memberAddr.Send(ctx, UnreadChanged{MemberIdentity: id, Revision: 1, LatestSeq: 1, NewestUnreadSeq: 1, UnreadCount: 1}))
	time.Sleep(200 * time.Millisecond)
	paused, err := memberAddr.Call[MemberStatus](ctx, InspectMember{id})
	must(err)
	if !paused.Paused || paused.Active || paused.Agent.TurnNumber != used || paused.SessionGeneration != nextGeneration {
		t.Fatal("compatible real generation bypassed explicit pause")
	}
	stillClosed, err := os.ReadFile(filepath.Join(filepath.Dir(opts.StatePath), nextGeneration, "backend.json"))
	must(err)
	scheduling, err := store.loadScheduling(id)
	must(err)
	if string(closedBytes) != string(stillClosed) || scheduling.Enabled {
		t.Fatal("paused work consumed close evidence or changed intent")
	}
}

func prepareLegacyAcceptancePending(t *testing.T, root string, b dshBackend, opts SessionOptions, target modelSessionSnapshot) error {
	t.Helper()
	state, err := b.store.LoadRoom()
	if err != nil {
		return err
	}
	id := opts.MemberIdentity
	id.AgentID = "B"
	id.MembershipID = "generation-B"
	if state.LatestSeq == 0 {
		fixed := historyRoom(1, "isolated acceptance trigger")
		fixed.Members = state.Members
		state = fixed
	}
	found := false
	for _, member := range state.Members {
		found = found || member.MembershipID == id.MembershipID
	}
	if !found {
		state.Members = append(state.Members, MemberState{AgentID: id.AgentID, MembershipID: id.MembershipID, Runner: state.Members[0].Runner})
	}
	if err = b.store.SaveRoom(state); err != nil {
		return err
	}
	for _, member := range []MemberIdentity{opts.MemberIdentity, id} {
		a := AgentSnapshot{Version: formatVersion, MemberIdentity: member, TurnNumber: 1, LastOfferedUnreadSeq: 1, Turn: &TurnRecord{Number: 1, Status: "failed", SnapshotSeq: 1, OfferedUnreadSeq: 1, StopIntent: stopIntentNone, Error: errBackendPaused.Error() + "\nDSH installation changed after model validation"}}
		if err = b.store.SaveAgent(a); err != nil {
			return err
		}
	}
	if err = b.store.saveScheduling(memberScheduling{Version: schedulingVersion, MemberIdentity: opts.MemberIdentity, Enabled: true, Used: 1, SessionGeneration: target.Generation}); err != nil {
		return err
	}
	pendingOpts := adapterOptions(b.store, id)
	pendingOpts.CLIPath = opts.CLIPath
	operation, err := newOpaqueID()
	if err != nil {
		return err
	}
	generation := sessionGenerationForOperation(operation)
	pendingTarget := target.clone()
	pendingTarget.MemberIdentity = id
	pendingBackend := b
	pendingBackend.model = &pendingTarget
	if _, err = pendingBackend.switchModel(pendingOpts, "session.json.dsh", generation, pendingTarget); err != nil {
		return err
	}
	if err = b.store.saveScheduling(memberScheduling{Version: schedulingVersion, MemberIdentity: id, Enabled: true, Used: 1, SessionGeneration: generation, SessionStartUsed: 1}); err != nil {
		return err
	}
	if err = b.store.saveRotation(rotationRecord{Version: 1, MemberIdentity: id, OperationID: operation, Reason: "explicit", From: "session.json.dsh", To: generation, BaseUsed: 1, Phase: "completed", Resume: true, Replenish: true}); err != nil {
		return err
	}
	return writeServiceJSON(root+"/pending.json", map[string]string{"generation": generation})
}

func verifyLegacyAcceptancePending(t *testing.T, ctx context.Context, root string, b dshBackend, opts SessionOptions, target modelSessionSnapshot, report map[string]any) {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	service := &service{ctx: ctx, store: b.store, cliPath: opts.CLIPath, endpoint: "http://127.0.0.1:1", inboxMode: "cli", info: ServiceInfo{RoomIdentity: opts.RoomIdentity, ServiceEpoch: "current-service"}, maxTurns: 16}
	original, _, err := b.reference(opts)
	must(err)
	must(service.checkRuntimePreflightRecovery(ctx, b, opts, original, true))
	a, err := b.store.LoadAgent(opts.MemberIdentity)
	must(err)
	roomState, err := b.store.LoadRoom()
	must(err)
	runner := roomState.Members[0].Runner
	service.execution, service.access = b.execution, b.access
	service.models = &modelExecution{Credentials: b.credentials}
	service.dshProfiles = map[string]dshProfile{runner.Profile: target.Profile}
	service.modelTargets = map[string]modelSessionSnapshot{runner.Profile: target}
	choice, err := service.inspectBackendRecovery(opts, runner, a, true)
	must(err)
	if !choice.runtimeResume || !choice.resume || choice.recovery || choice.blocked != "" {
		t.Fatalf("original runtime recovery choice: %+v", choice)
	}
	recovered := recoveredMember{id: opts.MemberIdentity, automatic: true, backendResume: true, runtimeResume: true}
	must(service.restoreScheduling(&recovered, a))
	if !recovered.resume || recovered.recovery || !runtimePreflightFailure(a) {
		t.Fatal("known preflight failed turn was not resumable without rotation")
	}
	unchanged, err := b.store.LoadAgent(opts.MemberIdentity)
	must(err)
	if unchanged.TurnNumber != a.TurnNumber || unchanged.Turn.Error != a.Turn.Error || unchanged.LastOfferedUnreadSeq != a.LastOfferedUnreadSeq {
		t.Fatal("historical failed fact was rewritten")
	}
	id := opts.MemberIdentity
	id.AgentID = "B"
	id.MembershipID = "generation-B"
	pendingOpts := adapterOptions(b.store, id)
	pendingOpts.CLIPath = opts.CLIPath
	pending, exists, err := b.reference(pendingOpts)
	must(err)
	var fact map[string]string
	must(readSnapshot(root+"/pending.json", &fact, maxPrivateFileBytes))
	if exists || !pending.Pending || pending.Directory != fact["generation"] {
		t.Fatal("old pending target was replaced")
	}
	var saved *rotationRecord
	saved, err = b.store.loadRotation(id)
	must(err)
	a, err = b.store.LoadAgent(id)
	must(err)
	_, err = service.recoverMemberRotation(id, a)
	must(err)
	if saved == nil || saved.To != pending.Directory {
		t.Fatal("pending authorization missing")
	}
	must(service.checkRuntimePreflightRecovery(ctx, b, pendingOpts, pending, false))
	choice, err = service.inspectBackendRecovery(pendingOpts, runner, a, true)
	must(err)
	if !choice.runtimeResume || choice.resume || choice.recovery || choice.blocked != "" {
		t.Fatalf("pending runtime recovery choice: %+v", choice)
	}
	closed, err := b.restoreModelSnapshot(pendingOpts, pending)
	must(err)
	closed.recover = false
	closed.prepare = func(context.Context, UnreadChanged, uint64, bool) (*dshMaterials, error) {
		return &dshMaterials{groups: []materialGroup{{notice: materialNotice{request: attachmentRequest{Seq: 1}, author: "acceptance", created: time.Now(), text: "Reply only OLD_PENDING_TARGET without tools."}}}, check: func(context.Context) error { return nil }}, nil
	}
	opened, err := closed.OpenSession(ctx, pendingOpts)
	must(err)
	must(opened.Run(ctx, UnreadChanged{MemberIdentity: id}))
	must(opened.Close(ctx))
	now, exists, err := closed.reference(pendingOpts)
	must(err)
	if !exists || now.Pending || now.Directory != pending.Directory {
		t.Fatal("pending opened another generation")
	}
	report["old_pending_original_target"], report["historical_preflight_without_rotation"], report["failed_fact_preserved"] = true, true, true
}

func saveLegacyAcceptanceBackup(ctx context.Context, root, release string) error {
	r := serviceRegistration{Root: filepath.Dir(filepath.Dir(release)), Home: root + "/home", Execution: "srt", Platform: "linux", UID: os.Getuid(), GID: os.Getgid(), InstallationID: "isolated-legacy-backup"}
	backup := root + "/baseline-backup"
	if err := os.Mkdir(backup, 0700); errors.Is(err, os.ErrExist) {
		_, err = verifyServiceBackupContext(ctx, backup, r)
		return err
	} else if err != nil {
		return err
	}
	sha, size, err := writeServiceBackupArchive(ctx, r, backup+"/snapshot.tar")
	if err != nil {
		return err
	}
	if err := writeServiceJSON(backup+"/backup.json", serviceBackup{Version: 2, Registration: r, Current: filepath.Base(release), ArchiveSHA256: sha, ArchiveSize: size}); err != nil {
		return err
	}
	_, err = verifyServiceBackupContext(ctx, backup, r)
	return err
}
