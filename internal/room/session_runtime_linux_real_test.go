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
)

// Explicit two-process acceptance in a disposable Linux filesystem. The outer
// harness upgrades real system packages between before/after, never the host.
func TestSessionRuntimeLinuxReal(t *testing.T) {
	runSessionRuntimeLinuxReal(t, os.Getenv("TEAMX_SESSION_RUNTIME_S1_STAGE"), "/acceptance", "/opt/session-release", false)
}

// Use the same disposable Home and retained release across two test binaries.
// The old program writes the receipt and Session. The candidate must open a
// new conversation from that receipt and resume the old one independently.
func TestSessionRuntimeLinuxUpgrade(t *testing.T) {
	stage := os.Getenv("TEAMX_RUNTIME_UPGRADE_STAGE")
	if stage == "" {
		t.Skip("explicit cross-version acceptance required")
	}
	root, release := os.Getenv("TEAMX_RUNTIME_UPGRADE_ROOT"), os.Getenv("TEAMX_RUNTIME_UPGRADE_RELEASE")
	if !filepath.IsAbs(root) || !filepath.IsAbs(release) || root == "/" {
		t.Fatal("isolated absolute paths required")
	}
	runSessionRuntimeLinuxReal(t, stage, root, release, true)
}

func runSessionRuntimeLinuxReal(t *testing.T, stage, root, release string, packagedLauncher bool) {
	if stage == "" {
		t.Skip("explicit isolated Linux stage required")
	}
	manifest := root + "/manifest.json"
	inputPath := root + "/input.json"
	storePath := root + "/room"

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
	if stage == "descriptor" {
		if os.Geteuid() != 0 {
			t.Fatal("descriptor is prepared by isolated container administrator")
		}
		u, err := url.Parse(input.Entry.BaseURL)
		must(err)
		config, err := srt.InstalledConfig(release, []string{root + "/home"}, []string{u.Scheme + "://" + u.Host, "http://127.0.0.1:1"})
		must(err)

		must(os.MkdirAll(filepath.Dir(manifest), 0700))
		data, err := json.Marshal(config)
		must(err)
		must(os.WriteFile(manifest, data, 0600))
		return
	}
	if os.Geteuid() == 0 {
		t.Fatal("execution must use non-root core with no capabilities")
	}

	config, err := srt.ReadConfig(manifest)

	must(err)
	factory := srt.New(config)

	if stage == "reject" {
		if err := factory.Check(ctx); err == nil {
			t.Fatal("changed fixed program or unprotected/missing library accepted")
		}
		return
	}
	upgrade := stage == "upgrade"
	if stage != "before" && stage != "after" && !upgrade {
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

	binding := agent.ExecutionBinding{UserID: "acceptance-user", SpaceID: "acceptance-space"}
	credentials, err := newModelCredentials(root + "/home")
	must(err)
	var catalog modelCatalog
	if stage == "before" {
		if _, err := os.Stat(storePath); !errors.Is(err, os.ErrNotExist) {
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
	if packagedLauncher {
		profile.BinaryPath, profile.BinaryArgs = release+"/bin/dsh", nil
	}
	must(os.MkdirAll(profile.Workspace, 0700))
	key, err := credentials.get(entry.CredentialRef)
	must(err)
	if stage == "before" || upgrade {
		result, err := dsh.Probe(ctx, dsh.Options{Execution: execution, ExecutionBinding: binding, BinaryPath: profile.BinaryPath, BinaryArgs: profile.BinaryArgs, Model: entry.materialize(), Credential: key})
		must(err)
		if !result.Text || !result.ToolRoundTrip || !result.Cleanup {
			t.Fatal("incomplete real probe")
		}
		// Never refresh the old receipt before exercising catalog resolution.
		if stage == "before" {
			must(saveModelValidation(credentials.dir, probedModelValidation(entry, result)))
		}
		report["probe_text_tool_cleanup"] = true
	}
	startup := startupConfig{path: root + "/home/config.toml", Models: &catalog}

	models, err := loadModelExecution(startup)
	must(err)

	must(models.prepareRuntimes(ctx, []dshProfile{profile}, execution, binding, inspectSelectedRuntime))
	store := openTestStore(t, storePath)
	state := historyRoom(0, "")

	must(store.SaveRoom(state))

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
	if upgrade {
		if _, err := os.Stat(root + "/fresh"); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("fresh conversation directory required")
		}
		fresh := backend
		fresh.recover = false
		fresh.store = openTestStore(t, root+"/fresh")
		freshState := historyRoom(0, "")
		freshState.RoomInstance = "fresh-instance"
		must(fresh.store.SaveRoom(freshState))
		freshID := id
		freshID.RoomIdentity = freshState.RoomIdentity
		freshTarget, err := models.target(freshID, modelSelection{Mode: "default"}, 1, profile)
		must(err)
		fresh.model = &freshTarget
		freshOpts := adapterOptions(fresh.store, freshID)
		freshOpts.CLIPath = opts.CLIPath
		previous := text
		text = "Reply only FRESH_OK without tools."
		s, err := fresh.OpenSession(ctx, freshOpts)
		if s != nil {
			defer s.Close(context.Background())
		}
		must(err)
		must(s.Run(ctx, UnreadChanged{MemberIdentity: freshID}))
		must(s.Close(ctx))
		var diag backendDiagnostic
		must(readSnapshot(filepath.Join(filepath.Dir(freshOpts.StatePath), "dsh-turn.json"), &diag, maxPrivateFileBytes))
		if !strings.Contains(diag.Result.Text, "FRESH_OK") {
			t.Fatal("new conversation did not answer")
		}
		report["fresh_conversation"] = true
		text = previous
	}
	if stage == "after" || upgrade {
		var exists bool
		refBefore, exists, err = backend.reference(opts)
		must(err)
		if !exists || refBefore.Directory != fact.Generation {
			t.Fatal("original generation missing")
		}
		frozenBefore, err = os.ReadFile(filepath.Join(filepath.Dir(opts.StatePath), fact.Generation+".model.json"))
		must(err)
		if upgrade {
			if target.Runtime.Execution.RuntimeSHA256 == fact.Runtime.Execution.RuntimeSHA256 {
				t.Fatal("upgrade did not exercise changed supervisor")
			}
		} else if target.Runtime.Execution.RuntimeSHA256 == fact.Runtime.Execution.RuntimeSHA256 || target.Runtime.Execution.CompatibilitySHA256 != fact.Runtime.Execution.CompatibilitySHA256 {
			t.Fatal("real library update did not produce dual identity change")
		}
	}
	var diagnostic backendDiagnostic

	session, err := backend.OpenSession(ctx, opts)
	if session != nil {
		defer session.Close(context.Background())
	}
	must(err)
	must(session.Run(ctx, UnreadChanged{MemberIdentity: id}))
	must(session.Close(ctx))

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

		completed = true
		return
	}
	if !strings.Contains(answer.Text, fact.Marker) || ref.Directory != fact.Generation || runtime.SessionID != fact.SessionID {
		t.Fatal("original Session identity or private memory did not survive upgrade")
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
	if _, err := os.Stat(filepath.Join(filepath.Dir(opts.StatePath), nextGeneration)); !errors.Is(err, os.ErrNotExist) {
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
	} else if !errors.Is(err, os.ErrNotExist) {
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
