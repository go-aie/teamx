//go:build e2e

package room

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/codeapi"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/localtasks"
	"github.com/go-aie/teamx/internal/app/platforms"
	executioncommand "github.com/go-aie/teamx/internal/execution/command"
	"github.com/go-aie/teamx/internal/platform"
	native "github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/tool"
	"golang.org/x/net/http2"
)

type entryWorkerStats struct {
	turns, steps, failures, truncated atomic.Int32
	diagnostics                       atomic.Int64
}
type entryWorkerFactory struct {
	agent.Factory
	stats *entryWorkerStats
}

func (f entryWorkerFactory) OpenSession(ctx context.Context, host agent.Host, resume bool) (*agent.Session, error) {
	return agent.OpenSession(ctx, f, host, resume)
}

func (f entryWorkerFactory) Open(ctx context.Context, launch agent.Launch, resume bool) (agent.Component, error) {
	c, err := f.Factory.Open(ctx, launch, resume)
	if err != nil {
		return c, err
	}
	return &entryWorkerSession{c, f.stats}, nil
}

type entryWorkerSession struct {
	agent.Component
	stats *entryWorkerStats
}

func (s *entryWorkerSession) RunPrompt(ctx context.Context, blocks []agent.ContentBlock) (agent.TurnResult, error) {
	result, err := s.Component.RunPrompt(ctx, blocks)
	s.stats.turns.Add(1)
	if result.ToolsTruncated {
		s.stats.truncated.Add(1)
	}
	// DSH reports progress and terminal updates for the same tool ID.
	for _, tool := range result.Tools {
		if tool.Status != "completed" && tool.Status != "failed" {
			continue
		}
		s.stats.steps.Add(1)
		s.stats.diagnostics.Add(int64(len(tool.Input) + len(tool.Output)))
		if tool.Status == "failed" {
			s.stats.failures.Add(1)
		}
	}
	return result, err
}

// Real authenticated entry, Account Calls, Workspace, Runner and official
// Core/Hub. The verifier is deterministic. The optional online path runs a
// native Worker instead of the fixture author in the isolated repository.
func TestCodeEntryRetainedClaimRealHub(t *testing.T)      { codeEntryRealHub(t, false, false) }
func TestCodeEntryBuiltinRealHub(t *testing.T)            { codeEntryRealHub(t, true, false) }
func TestCodeEntryBuiltinIntegrationRealHub(t *testing.T) { codeEntryRealHub(t, true, true) }
func codeEntryRealHub(t *testing.T, builtin, derived bool) {
	codex := os.Getenv("TEAMX_CODEX_ONLINE") == "1" && os.Getenv("TEAMX_INTERNAL_WORKER") == "codex"
	modelConfig := os.Getenv("TEAMX_CODE_ENTRY_DSH_CONFIG")
	diamond := derived || os.Getenv("TEAMX_CODE_ENTRY_DIAMOND") == "1" || modelConfig != ""
	if diamond && codex {
		t.Fatal("diamond requires two DSH worker slots")
	}
	onlineWorker := codex || modelConfig != ""
	parallel := 1
	names := []string{"first", "final"}
	parents := [][]int{nil, {0}}
	if diamond {
		parallel = 2
		names = []string{"first", "left", "right", "final"}
		parents = [][]int{nil, {0}, {0}, {1, 2}}
	}
	newSubmission := diamond || os.Getenv("TEAMX_SCION_TEST_DELIVERY_SUBMISSION") == "1" || onlineWorker
	path := os.Getenv("TEAMX_SCION_TEST_ISOLATED_CONFIG")
	if path == "" {
		t.Skip("explicit isolated official Core/Hub fixture required")
	}
	var config struct{ Core, Hub, Credentials, CLI, Subject, Root string }
	b, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(b, &config) != nil || config.Subject != "probe-author" {
		t.Fatal("invalid isolated configuration")
	}
	for _, address := range []string{config.Core, config.Hub} {
		u, e := url.Parse(address)
		if e != nil || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || net.ParseIP(u.Hostname()) == nil || !net.ParseIP(u.Hostname()).IsLoopback() || u.Port() == "" {
			t.Fatal("disposable loopback backend required")
		}
	}
	core, _ := url.Parse(config.Core)
	hub, _ := url.Parse(config.Hub)
	backend := &http2.Transport{AllowHTTP: true, DialTLSContext: func(ctx context.Context, network, addr string, _ *tls.Config) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}
	defer backend.CloseIdleConnections()
	proxy := httputil.NewSingleHostReverseProxy(core)
	proxy.Transport = backend
	proxy.Director = func(r *http.Request) {
		target := core
		if strings.HasPrefix(r.URL.Path, "/api/v1/") || strings.HasPrefix(r.URL.Path, "/scion.hub.") {
			target = hub
		}
		r.URL.Scheme, r.URL.Host, r.Host = target.Scheme, target.Host, target.Host
	}
	server := httptest.NewUnstartedServer(proxy)
	certificate, caPEM := codeEntryFixtureTLS(t)
	server.TLS = &tls.Config{Certificates: []tls.Certificate{certificate}, MinVersion: tls.VersionTLS12}
	server.EnableHTTP2 = true
	server.StartTLS()
	t.Cleanup(server.Close)
	origin := server.URL
	private, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(private, 0700); err != nil {
		t.Fatal(err)
	}
	ca := filepath.Join(private, "ca.pem")
	if err := os.WriteFile(ca, caPEM, 0600); err != nil {
		t.Fatal(err)
	}
	var credentials map[string]string
	b, err = os.ReadFile(config.Credentials)
	if err != nil || json.Unmarshal(b, &credentials) != nil || credentials[config.Core] == "" {
		t.Fatal("fixture credential unavailable")
	}
	credential := filepath.Join(private, "credentials.json")
	b, _ = json.Marshal(map[string]string{origin: credentials[config.Core]})
	if err := os.WriteFile(credential, b, 0600); err != nil {
		t.Fatal(err)
	}
	run := func(dir string, args ...string) []byte {
		t.Helper()
		if dir != "" {
			args = append([]string{"-C", dir}, args...)
		}
		cmd := exec.CommandContext(t.Context(), config.CLI, args...)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH"), "HOME=" + private, "SCION_ENDPOINT=" + origin, "SCION_HUB=" + origin, "SCION_CREDENTIALS_FILE=" + credential, "SCION_TLS_CA_FILE=" + ca, "SCION_NO_DAEMON=1"}
		var out, diagnostic bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &diagnostic
		if err := cmd.Run(); err != nil {
			t.Fatalf("native %v: %v; %s; %s", args, err, out.String(), diagnostic.String())
		}
		return out.Bytes()
	}
	stamp := strconv.FormatInt(time.Now().UnixNano(), 10)
	repo := "probe/entry-" + stamp
	command := func(args ...string) []byte { return run("", append([]string{"--json", "--repo", repo}, args...)...) }
	run("", "--json", "repo", "create", repo)
	target := "main"
	mainHead := func() string {
		var list struct {
			Branches []struct{ Name, Changeset string }
		}
		if json.Unmarshal(command("branch", "ls"), &list) == nil {
			for _, branch := range list.Branches {
				if branch.Name == "main" && branch.Changeset != "" {
					return branch.Changeset
				}
			}
		}
		t.Fatal("missing main")
		return ""
	}
	var base string
	if builtin || diamond {
		base = mainHead()
		target = "isolated-final"
		command("branch", "create", target, base)
	}
	root := taskapi.TaskRef{Provider: "scion", Instance: origin, Scope: repo}
	description := func(name string) string {
		word := name
		if name == "first" {
			word = "initial"
		}
		return "Create only proof-" + name + ".txt containing the word " + word + " and a newline. Test the exact file content with collaboration status --check -- cat proof-" + name + ".txt and submit_delivery. On rework change only that same file to the requested word with newline, repeat verification and submit."
	}
	newTask := func(name, kind, parent string) taskapi.TaskRef {
		text := "Isolated deterministic entry integration"
		if kind == "task" {
			text = description(name)
		}
		args := []string{"issue", "create", name, "--kind", kind, "--body", text, "--idempotency-key", stamp + "-" + name}
		if parent != "" {
			args = append(args, "--parent", parent)
		}
		var issue native.TaskIssue
		if json.Unmarshal(command(args...), &issue) != nil || issue.Number == 0 {
			t.Fatal("fixture task creation")
		}
		r := root
		r.NativeID = strconv.FormatInt(issue.Number, 10)
		return r
	}
	tasks := make([]taskapi.TaskRef, len(names))
	plan := localtasks.Plan{Document: localtasks.Document{Title: "Code entry"}}
	if !builtin {
		root = newTask("epic", "epic", "")
	}
	for i, name := range names {
		if !builtin {
			tasks[i] = newTask(name, "task", root.NativeID)
		}
		item := localtasks.PlanTask{Key: name, Document: localtasks.Document{Title: name, Body: description(name)}}
		for _, parent := range parents[i] {
			item.DependsOn = append(item.DependsOn, names[parent])
			if !builtin {
				command("issue", "dep", "add", tasks[i].NativeID, "--blocked-by", tasks[parent].NativeID)
			}
		}
		plan.Tasks = append(plan.Tasks, item)
	}
	if derived {
		// Retain the expected dispatch order above, but publish only the three
		// user tasks. The final Worker must verify the already integrated files.
		plan.Tasks = plan.Tasks[:3]
		plan.Acceptance = "Each subtask verifies its own file. Only the final integration verifies all three files after rework: proof-first.txt, proof-left.txt and proof-right.txt contain reworked, left and right respectively, each with one newline. No additional files are required."
		names[3] = localtasks.IntegrationID
	}
	m := activationTestManager(t)
	m.defaultRuntime = m.teams["software-development"].Runtime
	m.config.environment = append(os.Environ(), "TEAMX_SCION_TLS_CA_FILE="+ca)
	var claims, heartbeats, links atomic.Int32
	var closeWrites, mergeWrites, issueCalls, minted, revoked atomic.Int32
	nativeHTTP := server.Client().Transport
	m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
		if strings.Contains(r.URL.Path, "/issues") {
			issueCalls.Add(1)
		}
		if r.Method == http.MethodPatch {
			closeWrites.Add(1)
		}
		if strings.HasSuffix(r.URL.Path, "/land") {
			mergeWrites.Add(1)
		}
		return nativeHTTP.RoundTrip(r)
	})
	// Fixture-only CA injection, with the real binary and original process owner.
	// No product TLS/credential policy is relaxed for loopback acceptance.
	connection := m.connectionProviders["scion"]
	originalProgram := connection.Runtime.Program
	fixtureProgram := func(e platforms.ConnectionEnvironment, p *platform.CLIProfile) (tool.Definition, error) {
		d, err := originalProgram(e, p)
		d.TempRoot = private
		d.Execute = func(ctx context.Context, r executioncommand.Request) executioncommand.Result {
			for i, arg := range r.Args {
				if arg == "--issue" {
					links.Add(1)
				}
				if arg == "issue" && i+1 < len(r.Args) && r.Args[i+1] == "claim" {
					claims.Add(1)
					if i+2 < len(r.Args) && r.Args[i+2] == "heartbeat" {
						heartbeats.Add(1)
					}
				}
				if arg == "issue" || arg == "--issue" {
					issueCalls.Add(1)
				}
				if arg == "token" && i+1 < len(r.Args) {
					switch r.Args[i+1] {
					case "create":
						minted.Add(1)
					case "revoke":
						revoked.Add(1)
					}
				}
			}
			cmd := exec.CommandContext(ctx, r.Executable, r.Args...)
			cmd.Dir = r.Directory
			cmd.Env = append(r.Environment, "SCION_TLS_CA_FILE="+ca)
			cmd.Stdin, cmd.Stdout, cmd.Stderr = r.Stdin, r.Stdout, r.Stderr
			err := cmd.Run()
			code := 0
			if err != nil {
				code = 1
			}
			if cmd.ProcessState != nil {
				code = cmd.ProcessState.ExitCode()
			}
			return executioncommand.Result{ExitCode: code, Settled: true}
		}
		return d, err
	}
	connection.Runtime.Program = fixtureProgram
	connection.Runtime.VerifyIdentity = func(ctx context.Context, e platforms.ConnectionEnvironment, origin string, p platform.CLIProfile) platform.Validation {
		d, err := fixtureProgram(e, &p)
		if err != nil {
			return platform.Validation{Status: "failed"}
		}
		v := native.VerifyProfile(ctx, e.DataRoot, origin, p, d)
		if v.Status != "valid" {
			t.Log("fixture verification", v.ErrorCode, "root matches", e.DataRoot == m.store.dir, "private matches", d.TempRoot == private)
		}
		return v
	}
	connection.VerifyProfile = func(ctx context.Context, origin string, p platform.CLIProfile) platform.Validation {
		return connection.Runtime.VerifyIdentity(ctx, m.connectionEnvironment(), origin, p)
	}
	m.connectionProviders["scion"] = connection
	var factories []platforms.Factory
	for _, definition := range m.platformCatalog.Definitions() {
		if definition.Type.Provider == "scion" {
			w := *definition.Workspace
			originalExecute := w.Execute
			w.Execute = func(ctx context.Context, h platforms.WorkspaceHost, dir string, env map[string]string, bin string, args ...string) ([]byte, error) {
				originalRun := h.Run
				h.Run = func(ctx context.Context, dir string, env map[string]string, bin string, args ...string) ([]byte, error) {
					env["SCION_TLS_CA_FILE"] = ca
					return originalRun(ctx, dir, env, bin, args...)
				}
				return originalExecute(ctx, h, dir, env, bin, args...)
			}
			definition.Workspace = &w
		}
		factories = append(factories, func() platforms.Definition { return definition })
	}
	m.platformCatalog, err = platforms.NewCatalog(factories...)
	if err != nil {
		t.Fatal(err)
	}
	m.workspaceRun = func(ctx context.Context, dir string, env map[string]string, bin string, args ...string) ([]byte, error) {
		env["SCION_TLS_CA_FILE"] = ca
		return runPreparation(ctx, dir, env, bin, args...)
	}
	var workerProfile dshProfile
	var stats entryWorkerStats
	if modelConfig != "" {
		workerProfile = settingsRealProfile(t, modelConfig, t.TempDir())
		m.config.cliPath = productionFixtureCLI(t)
		t.Log("DSH Worker", workerProfile.Model.ModelID)
	}
	m.factory = func(dir, id string, c serviceConfig) (*service, error) {
		var svc *service
		f := controlledActivationFactory(func(member MemberIdentity, ctx context.Context) error {
			if svc.collaborationWorker(member) != nil {
				if err := consumeDispatchHandoff(svc, member, ctx); err != nil {
					return err
				}
				return nil
			}
			<-ctx.Done()
			return ctx.Err()
		}, nil, func(member *MemberAgent, b *dshBackend) {
			if modelConfig != "" && strings.HasPrefix(member.Options.AgentID, "worker-") {
				b.open = nil
				b.factory = entryWorkerFactory{b.selectedFactory(), &stats}
				b.profile.BinaryPath, b.profile.BinaryArgs, b.profile.Artifact = workerProfile.BinaryPath, workerProfile.BinaryArgs, workerProfile.Artifact
				b.profile.Model = workerProfile.Model.Clone()
				b.environment = append(b.environment, workerProfile.Model.APIKeyEnv+"="+os.Getenv(workerProfile.Model.APIKeyEnv))
				b.turnTimeout = 3 * time.Minute
			}
			if codex && b.runner.Kind == "codex" {
				b.open = nil
				b.turnTimeout = 3 * time.Minute
			}
		})
		var e error
		svc, e = f(dir, id, c)
		return svc, e
	}
	source := managerCreate(t, m, "code-entry-source")
	sourceService := openRoomOK(t, m, source, "open-code-source")
	if derived {
		managedPost(t, m, sourceService, "Start isolated code collaboration. Wait for my confirmation before merging to the final target.")
	} else {
		managedPost(t, m, sourceService, "Start isolated code workflow immediately including Epic and final target writes")
	}
	state, err := sourceService.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	access, _, _ := accessFixture(t)
	bindFixtureAccessSubject(access, humanCaller.ID)
	m.config.access = access
	profile := &platform.CLIProfile{Version: 1, Brand: "scion", Profile: strings.Repeat("c", 32), CLIVersion: native.CLIVersion, Executable: config.CLI}
	savedCredential := filepath.Join(m.store.dir, "scion-profiles", profile.Profile, "credentials.json")
	if err := os.MkdirAll(filepath.Dir(savedCredential), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(savedCredential, b, 0600); err != nil {
		t.Fatal(err)
	}
	account := platformTestSave(t, m, managedPlatformRequest{ServiceEpoch: m.epoch, Caller: humanCaller, ID: strings.Repeat("d", 32), Name: "Isolated code entry", Provider: "scion", URL: origin, CLIProfile: profile})
	probePrivate := filepath.Join(private, "snapshot-check")
	if err := os.Mkdir(probePrivate, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := native.Snapshot(m.store.dir, origin, *profile, probePrivate); err != nil {
		t.Fatal("explicit credential snapshot", err)
	}
	account = verifyScion(t, m, account)
	a := codeapi.AccessRef{SpaceID: access.space.SpaceID, PlatformID: account.ID, PlatformVersion: account.Version}
	repository := codeapi.RepositoryRef{Provider: "scion", Instance: origin, RepositoryID: repo}
	policy := &collaboration.CodePolicy{Version: collaboration.CodePolicyVersion, SubtaskMergeMode: collaboration.SubtaskMergeLeadReview, Bindings: codeapi.Bindings{Task: codeapi.TaskBinding{Provider: "scion", Instance: origin, Scope: repo, Access: a}, Repository: codeapi.RepositoryBinding{Repository: repository, Kind: "scion", Access: a}, Review: codeapi.ReviewBinding{Provider: "scion", Instance: origin, Scope: repo, Repository: repository, Access: a}}, Target: codeapi.BranchRef{Repository: repository, Name: target}, Epic: codeapi.BranchRef{Repository: repository, Name: "epics/entry"}, TaskBranchPrefix: "tasks/entry/", Strategy: codeapi.MergeCommit, Authorization: collaboration.CodeAuthorization{Source: source.RoomIdentity, SourceSeq: state.LatestSeq, HumanID: humanCaller.ID, CreateEpic: true, MergeEpic: true, MergeFinal: true}}
	in := collaborationSelection{SourceSeq: state.LatestSeq, Root: root, Integration: tasks[len(tasks)-1], PlatformID: account.ID, PlatformVersion: account.Version, CodePolicy: policy, MaxParallelWorkers: parallel}
	caller := agentCallerIdentity(MemberIdentity{RoomIdentity: source.RoomIdentity, AgentID: state.Members[0].AgentID, MembershipID: state.Members[0].MembershipID})
	_, env := collaborationDiagnosticEndpoint(t, m, sourceService, caller, func(h http.Handler) http.Handler { return h })
	if onlineWorker {
		m.config.endpoint = env["TEAMX_ENDPOINT"]
	}
	optionsBody, _ := json.Marshal(map[string]any{"source_seq": in.SourceSeq})
	var optionsOut bytes.Buffer
	if err := runCollaborationCLI(t.Context(), []string{"plan"}, bytes.NewReader(optionsBody), &optionsOut, &optionsOut, func(k string) string { return env[k] }); err != nil {
		t.Fatal("discover exact code access", err)
	}
	var options struct {
		SpaceID string `json:"space_id"`
	}
	if json.Unmarshal(optionsOut.Bytes(), &options) != nil || options.SpaceID == "" {
		t.Fatal("public plan omitted access identity")
	}
	policy.Bindings.Task.Access.SpaceID = options.SpaceID
	policy.Bindings.Repository.Access.SpaceID = options.SpaceID
	policy.Bindings.Review.Access.SpaceID = options.SpaceID
	if builtin {
		owner := localtasks.Owner{RoomIdentity: source.RoomIdentity, Human: humanCaller.ID, Space: options.SpaceID}
		data, err := json.Marshal(plan)
		if err != nil {
			t.Fatal(err)
		}
		var draft bytes.Buffer
		args := []string{"tasks", "create", "--source-seq", strconv.FormatUint(in.SourceSeq, 10), "--id", "draft", "--input", "-"}
		if err := runCollaborationCLI(t.Context(), args, bytes.NewReader(data), &draft, &draft, func(k string) string { return env[k] }); err != nil {
			t.Fatal("source draft", err, draft.String())
		}
		var view localtasks.Summary
		if json.Unmarshal(draft.Bytes(), &view) != nil || view.ID == "" || view.Version != 1 || view.Count != len(plan.Tasks) {
			t.Fatal("missing source draft")
		}
		root = (localtasks.Version{Owner: owner, ID: view.ID}).Root()
		for i, name := range names {
			tasks[i] = root
			tasks[i].NativeID = name
		}
		in = collaborationSelection{TaskSet: view.ID, TaskVersion: view.Version, SourceSeq: state.LatestSeq, RepositoryURL: origin + "/" + repo, TargetBranch: target, SubtaskMergeMode: collaboration.SubtaskMergeLeadReview, MaxParallelWorkers: parallel}
	}
	body := launchImmediateSelection(t, in)
	if onlineWorker || builtin || diamond {
		body, err = json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
	}
	cli := func(action string) []byte {
		t.Helper()
		args := []string{action}
		if action == "launch" {
			args = append(args, "--id", "code-entry-launch")
		}
		var out bytes.Buffer
		if e := runCollaborationCLI(t.Context(), args, bytes.NewReader(body), &out, &out, func(k string) string { return env[k] }); e != nil {
			t.Fatal(action, e, out.String())
		}
		return out.Bytes()
	}
	if builtin {
		command("repo", "set", repo, "--default-branch", target, "--auto-close-issues-on-land", "true")
		var unsafe collaboration.CodePreflight
		if json.Unmarshal(cli("plan"), &unsafe) != nil || !slices.Contains(unsafe.Missing, "review_may_close_issues") {
			t.Fatal("unsafe automatic Issue closure", unsafe.Missing)
		}
		command("repo", "set", repo, "--default-branch", "main", "--auto-close-issues-on-land", "false")
		command("repo", "protect", repo, target, "--land-by", "user:other")
		var denied collaboration.CodePreflight
		if json.Unmarshal(cli("plan"), &denied) != nil || !slices.Contains(denied.Missing, "review_permission_denied") || minted.Load() != 0 || mergeWrites.Load() != 0 {
			t.Fatal("target permission preflight", denied.Missing)
		}
		command("repo", "unprotect", repo, target)
	}
	var report collaboration.CodePreflight
	if json.Unmarshal(cli("plan"), &report) != nil || report.Check() != nil {
		t.Fatal("actual combination preflight", report)
	}
	// Exclude fixture construction and the deliberate negative preflight probes.
	if builtin && issueCalls.Load() != 0 {
		t.Fatal("builtin preflight called issue API")
	}
	issueCalls.Store(0)
	started := time.Now()
	var launch collaborationLaunchView
	if onlineWorker || builtin || diamond {
		var receipt collaborationLaunchView
		if json.Unmarshal(cli("launch"), &receipt) != nil || receipt.Status != "awaiting_confirmation" {
			t.Fatal("expected original startup card", receipt)
		}
		card, err := m.readCollaborationStartupLocked("code-entry-launch")
		if err != nil {
			t.Fatal(err)
		}
		backend := "dsh"
		if codex {
			backend = "codex"
		}
		grant := !derived
		value, err := m.controlCollaborationStartup(t.Context(), collaborationStartupRequest{ServiceInfo: ServiceInfo{RoomIdentity: source.RoomIdentity, ServiceEpoch: m.epoch}, Caller: humanCaller, OperationID: card.ID, Version: card.Version, WorkerBackend: backend, MergeFinal: &grant, DeliveryMode: "code", TargetBranch: target, MaxParallelWorkers: parallel}, "startup-confirm")
		if err != nil {
			t.Fatal(err)
		}
		confirmed := value.(collaborationStartup)
		if confirmed.Launch == nil || codex && confirmed.WorkerBackend != backend || !codex && confirmed.WorkerBackend != "" && confirmed.WorkerBackend != "dsh" {
			t.Fatal("startup confirmation", confirmed.Status, confirmed.WorkerBackend, confirmed.Blocker)
		}
		launch = *confirmed.Launch
	} else if err := json.Unmarshal(cli("launch"), &launch); err != nil {
		t.Fatal(err)
	}
	if launch.Status != "dispatch_enabled" || launch.Room == nil || launch.Epic == nil || launch.Epic.State != "prepared" {
		t.Fatal("formal launch", launch)
	}
	room := *launch.Room
	t.Log("formal entry launched", room.RoomID, len(tasks), "tasks")
	// The original launch ID recovers the same Room and startup evidence.
	var replay collaborationLaunchView
	if json.Unmarshal(cli("launch"), &replay) != nil || replay.Room == nil || replay.Room.RoomIdentity != room.RoomIdentity {
		t.Fatal("launch replay", replay)
	}
	waitTask := func(task taskapi.TaskRef) *collaboration.Runner {
		t.Helper()
		deadline := time.Now().Add(35 * time.Second)
		for time.Now().Before(deadline) {
			m.mu.Lock()
			svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
			m.mu.Unlock()
			if svc != nil {
				for _, r := range svc.collaborationExecutions() {
					e := r.Snapshot()
					if e.Assignment.Task == task && e.HandoffSeq != 0 && (r.Admitted() || onlineWorker && e.Phase == "delivery_ready" && e.DeliveryID != "") {
						return r
					}
				}
			}
			time.Sleep(20 * time.Millisecond)
		}
		p, e := m.readCollaborationProgress(t.Context(), room.RoomIdentity)
		t.Fatal("task did not enter original Runner", task, p.Progress.Counts, e)
		return nil
	}
	operate := func(r *collaboration.Runner, action, id string, caller Caller, change func(*collaborationExecutionRequest)) collaboration.ExecutionView {
		t.Helper()
		e := r.Snapshot()
		m.mu.Lock()
		service, _ := m.runtimeServiceLocked(room.RoomIdentity)
		m.mu.Unlock()
		q := collaborationExecutionRequest{ServiceInfo: service.info, Caller: caller, AssignmentID: e.Assignment.ID, OperationID: id, ExpectedRevision: e.Revision}
		if change != nil {
			change(&q)
		}
		// Authority maintenance may advance the execution revision between the
		// snapshot and HTTP admission. Only an explicit pre-write revision
		// refusal permits refreshing that observation; never retry an unknown
		// mutation or change the original business payload.
		budget := 3
		if newSubmission {
			budget = 20
		}
		for attempt := 0; attempt < budget; attempt++ {
			response := managerHTTP(m, "/v1/collaboration/"+action, q)
			if response.Code == http.StatusOK {
				var view collaboration.ExecutionView
				if json.Unmarshal(response.Body.Bytes(), &view) != nil {
					t.Fatal("invalid public execution response")
				}
				return view
			}
			var failure apiError
			if json.Unmarshal(response.Body.Bytes(), &failure) == nil && newSubmission && action == "acceptance" && failure.Reason == collaboration.ReasonOperationPending && failure.Outcome == "not_applied" {
				time.Sleep(75 * time.Millisecond)
				continue // no acceptance saved; preserve this exact ID/body/revision
			}
			if json.Unmarshal(response.Body.Bytes(), &failure) != nil || failure.Reason != "execution_revision_conflict" || failure.Outcome != "not_applied" {
				if newSubmission {
					diagnostic, _ := json.MarshalIndent(map[string]any{"action": action, "id": id, "view": r.Snapshot().View(), "failure": failure}, "", "  ")
					_ = os.WriteFile(filepath.Join(config.Root, "p2-failure-"+stamp+".json"), diagnostic, 0600)
				}

				t.Fatal(action, response.Code, response.Body.String())
			}
			q.ExpectedRevision = r.Snapshot().Revision
		}
		t.Fatal("execution observation did not stabilize", action)
		return collaboration.ExecutionView{}
	}
	var completed []collaboration.Execution
	var finalStarted time.Time
	var turns, steps, failures int32
	var diagnostics int64
	for index, task := range tasks {
		if diamond && index == 1 {
			// Both assignments must start before either can be accepted.
			waitTask(tasks[2])
		}
		t.Log("checking", names[index])
		r := waitTask(task)
		initial := r.Snapshot()
		integration := derived && task.NativeID == localtasks.IntegrationID
		if integration {
			if !strings.Contains(initial.HandoffText, plan.Acceptance) {
				t.Fatal("missing final acceptance")
			}
		} else if !strings.Contains(initial.HandoffText, plan.Tasks[index].Body) {
			t.Fatal("worker handoff changed the approved task", names[index])
		}
		directory := initial.CodePreparation.Request.Directory
		worker := agentCallerIdentity(initial.Assignment.Worker)
		lead := agentCallerIdentity(r.Lead())
		by := "agent:" + lead.ID + "/" + lead.MembershipID
		deps := initial.CodePreparation.Dependencies
		if len(deps) != len(parents[index]) {
			t.Fatal("wrong dependency count", deps)
		}
		for _, parent := range parents[index] {
			want := *completed[parent].CodeMerges[0].Receipt.Result
			if !slices.ContainsFunc(deps, func(d collaboration.CodeDependency) bool { return d.Result == want }) {
				t.Fatal("dependency result lost", want)
			}
		}
		checkFile := func(dir string, i int, word string) {
			t.Helper()
			data, err := os.ReadFile(filepath.Join(dir, "proof-"+names[i]+".txt"))
			if err != nil || string(data) != word+"\n" {
				t.Fatal("wrong proof", names[i], err)
			}
		}
		checkTree := func(dir string) {
			t.Helper()
			if index > 0 {
				checkFile(dir, 0, "reworked")
			}
			if diamond && index == 3 {
				checkFile(dir, 1, "left")
				checkFile(dir, 2, "right")
			}
		}
		checkTree(directory)
		file := "proof-" + names[index] + ".txt"
		// Exact author changes are deterministic fixture work, using the same member
		// Workspace. Publishing/Review/finish/merge all go through production APIs.
		publishDelivery := func(round int, supersedes string) collaboration.Execution {
			t.Helper()
			content := "initial\n"
			if round == 2 {
				content = "reworked\n"
			}
			if index > 0 {
				content = names[index] + "\n"
			}
			if onlineWorker {
				deadline := time.Now().Add(150 * time.Second)
				for time.Now().Before(deadline) {
					e := r.Snapshot()
					if e.Phase == "released" || e.Phase == "blocked" {
						t.Fatal("worker execution stopped", e.Phase, e.Error)
					}
					if e.DeliveryID != "" && e.DeliveryID != supersedes && len(e.DeliverySubmissions) == round {
						if len(e.Delivery.AuthorChecks) == 0 || e.Delivery.AuthorChecks[0].Commit != e.Delivery.Commit {
							t.Fatal("wrong worker checks")
						}
						if !integration {
							checkFile(directory, index, strings.TrimSuffix(content, "\n"))
						}
						return e
					}
					time.Sleep(100 * time.Millisecond)
				}
				e := r.Snapshot()
				t.Fatal("worker delivery pending", e.Phase, e.Error, len(e.DeliverySubmissions))
			}
			if !integration {
				if err := os.WriteFile(filepath.Join(directory, file), []byte(content), 0600); err != nil {
					t.Fatal(err)
				}
			}
			suffix := strconv.Itoa(index) + "-" + strconv.Itoa(round)
			var rev struct{ ID string }
			if !initial.ManagedCommit {
				run(directory, "add", file)
				run(directory, "commit", "-m", file+strconv.Itoa(round), "--author", "Probe <probe@example.invalid>")

				if json.Unmarshal(run(directory, "--json", "rev-parse", "HEAD"), &rev) != nil || rev.ID == "" {
					t.Fatal("author head")
				}
			}
			if newSubmission || initial.ManagedCommit {
				input := collaboration.DeliverySubmissionInput{Changes: []string{file}, VerificationRefs: []string{"fixture author wrote and read exact file"}}
				if initial.ManagedCommit {
					delta, err := r.WorkspaceChanges(t.Context())
					if err != nil {
						t.Fatal(err)
					}
					if integration {
						checkTree(directory)
						input.Changes = nil
						input.VerificationRefs = []string{"author checked all three dependency files"}
					} else {
						got, err := os.ReadFile(filepath.Join(directory, file))
						if err != nil || string(got) != content {
							t.Fatal("author content", err)
						}
						input.Paths = []string{file}
						input.Message = "Isolated author " + suffix
					}
					input.CheckedDigest = delta.Digest
				} else {
					input.Commit = rev.ID
					input.SupersedesDeliveryID = supersedes
				}
				input.Review.Title, input.Review.Body = "Isolated author "+suffix, "Deterministic entry integration"
				input.AuthorChecks = []taskapi.AuthorCheck{{Commit: rev.ID, Description: "author read exact file", Result: "passed", Required: true, Evidence: input.VerificationRefs}}
				operate(r, "submit_delivery", "delivery-"+suffix, worker, func(q *collaborationExecutionRequest) { q.Submission = &input })
				deadline := time.Now().Add(60 * time.Second)
				inspected := false
				for r.Snapshot().DeliveryID != "delivery-"+suffix && time.Now().Before(deadline) {
					before := r.Snapshot()
					if !inspected && before.Error == "code_publication_requires_reconciliation" {
						inspected = true
						publication := before.DeliverySubmissions[round-1].PublicationID
						t.Log("inspect original publication", publication)
						if err := r.Control(t.Context(), "inspect-"+suffix, "reconcile", before.ControlRevision); err != nil {
							t.Fatal(err)
						}
						after := r.Snapshot()
						pubs := after.View().Publications
						if len(pubs) != round || pubs[round-1].RequestID != publication || pubs[round-1].State != "published" {
							t.Fatal("original publication not confirmed", pubs)
						}
						if err := r.Control(t.Context(), "continue-"+suffix, "continue", after.ControlRevision); err != nil {
							t.Fatal(err)
						}
					}
					time.Sleep(20 * time.Millisecond)
				}
				e := r.Snapshot()
				if e.DeliveryID != "delivery-"+suffix || len(e.DeliverySubmissions) != round {
					t.Fatal("submitted delivery did not finish", e.View())
				}
				return e
			}
			operate(r, "publish", "publish-"+suffix, worker, func(q *collaborationExecutionRequest) {
				q.Publish = &collaboration.PublishInput{ExpectedHead: codeapi.VersionRef{Repository: repository, ID: rev.ID}}
			})
			e := r.Snapshot()
			publication := e.CodePublications[len(e.CodePublications)-1]
			operate(r, "review", "review-"+suffix, worker, func(q *collaborationExecutionRequest) {
				q.Review = &collaboration.ReviewInput{PublicationID: publication.Request.RequestID, Title: "Isolated author " + suffix, Body: "Deterministic entry integration"}
			})
			e = r.Snapshot()
			snapshot := e.CodeReviews[len(e.CodeReviews)-1].Snapshot
			operate(r, "delivery", "delivery-"+suffix, worker, func(q *collaborationExecutionRequest) {
				q.SupersedesDeliveryID = supersedes
				q.Delivery = &taskapi.Delivery{Base: e.Baseline, Dependencies: e.Dependencies, Branch: publication.Request.Branch.Name, Commit: snapshot.Head.ID, ReviewID: snapshot.Review.NativeID, PublicationID: publication.Request.RequestID, ReviewSnapshot: snapshot, Changes: []string{file}, VerificationRefs: []string{"fixture author wrote and read exact file"}}
			})
			return r.Snapshot()
		}
		verify := func(branch string, version codeapi.VersionRef, label string) {
			t.Helper()
			path := filepath.Join(private, label)
			run("", "clone", origin+"/"+repo, path, "--ref", branch)
			var rev struct{ ID string }
			if json.Unmarshal(run(path, "--json", "rev-parse", "HEAD"), &rev) != nil || rev.ID != version.ID {
				t.Fatal("independent exact version", rev.ID, version.ID)
			}
			word := names[index]
			if index == 0 {
				word = "initial"
				if len(r.Snapshot().CodeReviews) > 1 {
					word = "reworked"
				}
			}
			if !integration {
				checkFile(path, index, word)
			}
			checkTree(path)
		}
		accept := func(id, decision string, result bool) {
			t.Helper()
			e := r.Snapshot()
			snapshot := *e.Delivery.ReviewSnapshot
			version := snapshot.Head
			stage := codeapi.VerifyAuthor
			mergeID := ""
			if result {
				m := e.CodeMerges[len(e.CodeMerges)-1]
				snapshot = m.Receipt.Snapshot
				version = *m.Receipt.Result
				stage = codeapi.VerifyResult
				mergeID = m.Request.RequestID
			}
			branch := e.Delivery.Branch
			if result {
				branch = snapshot.Target.Branch.Name
			}
			verify(branch, version, "verify-"+id)
			operate(r, "acceptance", id, lead, func(q *collaborationExecutionRequest) {
				q.Acceptance = &collaboration.AcceptanceInput{DeliveryID: e.DeliveryID, DeliveryDigest: collaboration.DeliveryDigest(task, e.Delivery), Decision: decision, Subject: &codeapi.VerificationSubject{Stage: stage, Snapshot: snapshot, Version: version, MergeRequestID: mergeID}, Checks: []collaboration.AcceptanceCheck{{Commit: version.ID, Description: "Independent clone checked exact version and actual files", Result: "passed", Source: "independent_execution", Executor: by, Evidence: []string{"actual isolated independent clone and file read"}, Required: true}}, Summary: "Exact independent fixture verification"}
			})
		}
		waitFinish := func(acceptance string, action taskapi.Action) {
			t.Helper()
			deadline := time.Now().Add(time.Minute)
			for time.Now().Before(deadline) {
				e := r.Snapshot()
				for _, f := range e.FinishReceipts {
					if f.Action == action && f.AcceptanceID == acceptance && f.Done {
						if f.By != "" || f.Basis.Actor != "service" || f.DeliveryID != e.DeliveryID {
							t.Fatal("unexpected finish owner or delivery", f)
						}
						return
					}
				}
				time.Sleep(20 * time.Millisecond)
			}
			t.Fatal("service did not finish", action, r.Snapshot().View())
		}
		firstDelivery := publishDelivery(1, "")
		if integration && (len(firstDelivery.CodePublications) != 1 || firstDelivery.CodePublications[0].Receipt.PreparedFrom == "" || firstDelivery.Delivery.Commit != initial.Baseline) {
			t.Fatal("expected original prepared version without new edits")
		}
		accept(fmtID("ready", index), "ready_for_review", false)
		waitFinish(fmtID("ready", index), taskapi.Submit)
		if r.Admitted() || r.Snapshot().Authority.Allows(taskapi.EditCode, time.Now()) {
			t.Fatal("review kept editing admitted")
		}
		if index == 0 {
			accept("pre-rework", "accepted", false)
			operate(r, "request_changes", "original-rework", lead, func(q *collaborationExecutionRequest) {
				q.Technical = &collaboration.TechnicalInput{DeliveryID: firstDelivery.DeliveryID, AcceptanceID: "pre-rework", Kind: "rework", Summary: "Change proof to reworked and verify new version"}
			})
			reworked := publishDelivery(2, firstDelivery.DeliveryID)
			if len(reworked.CodeReviews) != 2 || reworked.Assignment != initial.Assignment || reworked.Claim != initial.Claim || reworked.Baseline != initial.Baseline || reworked.CodeReviews[0].Snapshot.Review != reworked.CodeReviews[1].Snapshot.Review {
				t.Fatal("rework replaced original responsibility")
			}
			m.mu.Lock()
			service, _ := m.runtimeServiceLocked(room.RoomIdentity)
			m.mu.Unlock()
			stale := collaborationExecutionRequest{ServiceInfo: service.info, Caller: lead, AssignmentID: reworked.Assignment.ID, OperationID: "stale-author-finish", Action: taskapi.Submit, DeliveryID: reworked.DeliveryID, AcceptanceID: fmtID("ready", index)}
			if w := managerHTTP(m, "/v1/collaboration/finish", stale); w.Code == 200 {
				t.Fatal("old verdict admitted revised head")
			}
			accept("ready-reworked", "ready_for_review", false)
			waitFinish("ready-reworked", taskapi.Submit)
		}
		accept(fmtID("accepted", index), "accepted", false)
		e := r.Snapshot()
		if integration {
			ui := collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{ServiceEpoch: m.epoch, Caller: humanCaller, RoomIdentity: room.RoomIdentity}}
			v, err := m.refreshCollaborationProjection(t.Context(), ui)
			if err != nil || v.Progress == nil {
				t.Fatal("missing human projection", err)
			}
			pending := slices.ContainsFunc(v.Progress.Tasks, func(item collaboration.TaskProgress) bool {
				return item.Task == task && item.Next.Action == "authorize_final_merge"
			})
			if v.Progress.Total != len(plan.Tasks) || v.Progress.Counts["completed"] != len(plan.Tasks) || !pending || mergeWrites.Load() != int32(index) {
				t.Fatal("expected pending authorization", err, v.Progress.Counts)
			}
			svc := mustSourceService(t, m, room.RoomIdentity)
			receipt, err := callRoomWrite[PostReceipt](t.Context(), svc.room, PostMessage{RoomIdentity: room.RoomIdentity, Caller: humanCaller, ClientMessageID: "grant", Text: "我授权本次协作合入 " + target + "。"})
			if err != nil {
				t.Fatal(err)
			}
			grantReq := collaborationExecutionRequest{ServiceInfo: ServiceInfo{RoomIdentity: room.RoomIdentity, ServiceEpoch: m.epoch}, Caller: humanCaller, AssignmentID: e.Assignment.ID, OperationID: "final-authorization", ExpectedRevision: r.Snapshot().Revision, Action: "authorize_final", SourceSeq: receipt.Seq}
			if w := managerHTTP(m, "/v1/collaboration/control", grantReq); w.Code != 200 {
				t.Fatal("grant", w.Code, w.Body.String())
			}
			if grant := r.Snapshot().FinalAuthorization; grant == nil || grant.SourceSeq != receipt.Seq || grant.Target.Name != target {
				t.Fatal("wrong final grant")
			}
		}
		operate(r, "merge", fmtID("merge", index), lead, func(q *collaborationExecutionRequest) {
			q.Merge = &collaboration.MergeInput{DeliveryID: e.DeliveryID, AcceptanceID: fmtID("accepted", index)}
		})
		if r.Snapshot().BusinessCompleted() {
			t.Fatal("merge completed task before result verification")
		}
		if diamond && index == 2 {
			// A merged branch alone cannot release the integration task.
			m.mu.Lock()
			svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
			m.mu.Unlock()
			for _, run := range svc.collaborationExecutions() {
				if run.Snapshot().Assignment.Task == tasks[3] {
					t.Fatal("integration started before both dependency results settled")
				}
			}
		}
		if derived && index == 2 {
			finalStarted = time.Now()
			turns, steps, failures, diagnostics = stats.turns.Load(), stats.steps.Load(), stats.failures.Load(), stats.diagnostics.Load()
		}
		accept(fmtID("result", index), "accepted", true)
		waitFinish(fmtID("result", index), taskapi.CloseCompleted)
		e = r.Snapshot()
		if !e.BusinessCompleted() || !e.CanArchive() || e.CodeCompletion == nil || e.CodeCompletion.State != "applied" {
			t.Fatal("original finish/local settlement", e.View())
		}
		completed = append(completed, e)
	}

	// Refresh the actual human projection, then reconstruct the service using the
	// same durable source, claim and completion receipts. No business replay.
	elapsed := time.Since(started)
	if derived {
		t.Logf("from last subtask result verification to settlement elapsed=%s integration turns=%d tools=%d failures=%d diagnostic_bytes=%d", time.Since(finalStarted), stats.turns.Load()-turns, stats.steps.Load()-steps, stats.failures.Load()-failures, stats.diagnostics.Load()-diagnostics)
	}
	if modelConfig != "" && (stats.turns.Load() < int32(len(tasks)+1) || stats.steps.Load() == 0 || stats.truncated.Load() != 0) {
		t.Fatal("incomplete DSH turn evidence", stats.turns.Load(), stats.steps.Load(), stats.truncated.Load())
	}
	t.Logf("elapsed=%s turns=%d tools=%d failed_tools=%d truncated=%d", elapsed, stats.turns.Load(), stats.steps.Load(), stats.failures.Load(), stats.truncated.Load())
	reads := issueCalls.Load() - claims.Load() - links.Load() - closeWrites.Load()
	t.Logf("issue reads=%d claims=%d heartbeats=%d closes=%d", reads, claims.Load(), heartbeats.Load(), closeWrites.Load())
	projectionReq := collaborationUIRequest{collaborationMemberRequest: collaborationMemberRequest{ServiceEpoch: m.epoch, Caller: humanCaller, RoomIdentity: room.RoomIdentity}}
	projection, err := m.refreshCollaborationProjection(t.Context(), projectionReq)
	if err != nil || projection.Progress == nil || projection.Progress.Counts["completed"] != len(plan.Tasks) || projection.CodeWorkflow == nil || len(projection.CodeWorkflow.Missing) != 0 {
		t.Fatal("actual UI projection did not confirm final completion", err, projection.Progress)
	}
	wantMerges := int32(len(tasks))
	wantCloses := wantMerges
	if builtin {
		wantCloses = 0
	}
	if closeWrites.Load() != wantCloses || mergeWrites.Load() != wantMerges {
		t.Fatal("normal flow replayed merge/close", closeWrites.Load(), mergeWrites.Load())
	}
	home, configuration, factory, catalog, connections, httpTransport := m.store.dir, m.config, m.factory, m.platformCatalog, m.connectionProviders, m.platformHTTP
	if err := m.close(); err != nil {
		t.Fatal("settle original service", err)
	}
	m, err = openRoomManagerWithCatalog(home, 7, nil, catalog)
	if err != nil {
		t.Fatal("reopen durable manager", err)
	}
	m.config, m.factory, m.connectionProviders, m.platformHTTP = configuration, factory, connections, httpTransport
	t.Cleanup(func() {
		if err := m.close(); err != nil {
			t.Error("restored manager settlement", err)
		}
	})
	openRoomOK(t, m, room, "restore-code-success")
	for _, before := range completed {
		after, err := m.loadCollaborationExecution(room.RoomIdentity, before.Assignment.ID)
		if err != nil || !after.BusinessCompleted() || !after.CanArchive() || after.CodeCompletion == nil || after.CodeCompletion.Receipt == nil || after.CodeCompletion.Request.RequestID != before.CodeCompletion.Request.RequestID {
			t.Fatal("saved successful completion lost on service reconstruction", err)
		}
		if builtin {
			// Recover from the private code record using fresh account admission.
			merge := after.CodeMerges[0]
			binding := merge.Bindings
			reviews, ok := catalog.CodeReviews(binding.Review.Provider)
			if !ok || reviews.Independent == nil {
				t.Fatal("missing independent reviews")
			}
			m.mu.Lock()
			frozen, _, err := m.resolvePlatformAccountLocked(room.RoomIdentity, account.ID, "scion", true)
			m.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			err = m.collaborationAccountCall(t.Context(), room.RoomIdentity, frozen, 45*time.Second, func(ctx context.Context, a platforms.SelectionAccess) error {
				r, err := reviews.Independent.Bind(a, binding.Repository, binding.Review, collaborationCodeOperations{m, room.RoomIdentity, after.Assignment.ID})
				if err != nil {
					return err
				}
				receipt, err := r.InspectMerge(ctx, merge.Request)
				if err == nil && (receipt.State != codeapi.MergeApplied || receipt.Result == nil || *receipt.Result != *merge.Receipt.Result) {
					t.Error("original merge result changed")
				}
				return err
			})
			if err != nil {
				t.Fatal("inspect saved independent merge", err)
			}
		}
	}
	if closeWrites.Load() != wantCloses || mergeWrites.Load() != wantMerges {
		t.Fatal("service restore replayed merge/close")
	}
	if (builtin || diamond) && mainHead() != base {
		t.Fatal("main changed")
	}
	if builtin {
		if issueCalls.Load() != 0 || minted.Load() != wantMerges || revoked.Load() != wantMerges {
			t.Fatal("independent target, Issue calls or credential settlement", issueCalls.Load(), minted.Load(), revoked.Load())
		}
		view, err := m.taskSets.Get(localtasks.Owner{RoomIdentity: source.RoomIdentity, Human: humanCaller.ID, Space: options.SpaceID}, in.TaskSet)
		if err != nil || view.Done != len(plan.Tasks) {
			t.Fatal("built-in completion after restart", err, view.Done)
		}
	}
	var issue native.TaskIssue
	if !builtin && (json.Unmarshal(command("issue", "show", root.NativeID), &issue) != nil || issue.State != "open") {
		t.Fatal("container Epic was automatically closed")
	}
	output := filepath.Join(config.Root, "entry-evidence-"+stamp)
	if err := os.Mkdir(output, 0700); err != nil {
		t.Fatal(err)
	}
	b, err = json.MarshalIndent(map[string]any{
		"launch": launch, "first": completed[0].View(), "final": completed[len(tasks)-1].View(), "elapsed_ms": elapsed.Milliseconds(),
		"issue_reads": reads, "claim_writes": claims.Load(), "heartbeats": heartbeats.Load(),
		"turns": stats.turns.Load(), "tools": stats.steps.Load(), "failed_tools": stats.failures.Load(), "truncated": stats.truncated.Load(),
		"model": workerProfile.Model.ModelID, "parallel": parallel, "real_model": onlineWorker, "archive": false, "projection": projection,
		"issue_calls": issueCalls.Load(), "minted": minted.Load(), "revoked": revoked.Load(),
		"close_writes": closeWrites.Load(), "merge_writes": mergeWrites.Load(), "service_reconstructed": true, "delivery_submission": newSubmission}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(output, "result.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	t.Log("real entry through final target completed; public evidence", output)
}

func codeEntryFixtureTLS(t *testing.T) (tls.Certificate, []byte) {
	t.Helper()
	pub, key, e := ed25519.GenerateKey(rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Isolated Scion probe CA"}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, e := x509.CreateCertificate(rand.Reader, ca, ca, pub, key)
	if e != nil {
		t.Fatal(e)
	}
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "127.0.0.1"}, NotBefore: ca.NotBefore, NotAfter: ca.NotAfter, BasicConstraintsValid: true, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature}
	der, e := x509.CreateCertificate(rand.Reader, leaf, ca, pub, key)
	if e != nil {
		t.Fatal(e)
	}
	return tls.Certificate{Certificate: [][]byte{der, caDER}, PrivateKey: key}, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})
}

func fmtID(prefix string, index int) string { return prefix + "-" + strconv.Itoa(index) }
