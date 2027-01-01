//go:build linux && e2e

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/srt"
	"github.com/go-aie/teamx/internal/app/platforms"

	"github.com/go-aie/teamx/internal/execution/command"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// Run before and after in separate processes, with the same private output and
// listener. Retained Agent/CLI artifacts stay immutable across the host restart.
func TestScionRestrictedRoomFirstCombination(t *testing.T) {
	if os.Getenv("TEAMX_SCION_R3_REAL") != "1" {
		t.Skip("isolated Linux, copied credentials, real model and browser opt-in required")
	}
	if os.Geteuid() == 0 {
		t.Fatal("ordinary UID required")
	}
	stage := os.Getenv("TEAMX_SCION_R3_STAGE")
	continuing := os.Getenv("TEAMX_SCION_R3_CONTINUE") == "1"
	if stage != "before" && stage != "after" {
		t.Fatal("before or after stage required")
	}
	origin, repo, subject := scionRealInputs(t)
	output := os.Getenv("TEAMX_DSH_OUTPUT")
	if !filepath.IsAbs(output) {
		t.Fatal("absolute output required")
	}
	if stage == "before" && !continuing {
		output = imageRealOutput(t)
	}
	if continuing {
		if data, err := os.ReadFile(filepath.Join(output, "report-before.json")); err == nil {
			if err := os.WriteFile(filepath.Join(output, fmt.Sprintf("report-before-retry-%d.json", time.Now().UnixNano())), data, 0600); err != nil {
				t.Fatal(err)
			}
		}
		_ = os.Remove(filepath.Join(output, "browser-before-ready.json"))
	}
	report := map[string]any{"status": "failed", "scope": "R3 ordinary Room; retained release; original Session; dual owner", "stage": stage, "sso": "controlled provider"}
	defer func() { writeR22JSON(t, filepath.Join(output, "report-"+stage+".json"), report) }()
	source, err := readStartupConfig(os.Getenv("TEAMX_SCION_CONFIG"), true, false)
	if err != nil || source.Runtime == nil || source.Models == nil {
		t.Fatal("copied model source required", err)
	}
	model, err := source.Models.resolve(modelSelection{Mode: "default"})
	if err != nil {
		t.Fatal(err)
	}
	key, err := (&modelCredentials{dir: filepath.Join(filepath.Dir(source.path), "model-credentials")}).get(model.CredentialRef)
	if err != nil {
		t.Fatal("copied model credential unavailable")
	}
	release := os.Getenv("TEAMX_HOSTED_RELEASE")
	retained := os.Getenv("TEAMX_R3_RETAINED_RELEASE")
	helper := filepath.Join(release, "bin", "teamx")
	home := filepath.Join(output, "home")
	if err := makeDurableDir(home); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(nil)
	_ = server.Listener.Close()
	server.Listener, err = net.Listen("tcp4", os.Getenv("TEAMX_R3_LISTEN"))
	if err != nil {
		t.Fatal(err)
	}
	endpoint := "http://" + server.Listener.Addr().String()
	modelURL, _ := url.Parse(model.BaseURL)
	descriptor, err := srt.InstalledConfig(release, []string{output}, []string{origin, modelURL.Scheme + "://" + modelURL.Host, endpoint})
	if err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(output, "execution", filepath.Base(release)+".json")
	if err := os.MkdirAll(filepath.Dir(manifest), 0700); err != nil {
		t.Fatal(err)
	}
	oldDescriptor, err := srt.InstalledConfig(retained, []string{output}, []string{origin, modelURL.Scheme + "://" + modelURL.Host, endpoint})
	if err != nil {
		t.Fatal(err)
	}
	writeR22JSON(t, filepath.Join(filepath.Dir(manifest), filepath.Base(retained)+".json"), oldDescriptor)
	writeR22JSON(t, manifest, descriptor)
	launcher := *source.Runtime
	launcher.DSH.BinaryPath, launcher.DSH.BinaryArgs = filepath.Join(release, "bin/dsh"), nil
	startup := freshAccessConfig(t, home)
	startup.Runtime = &launcher
	startup.Deployment.Mode = "multi-user"
	startup.Deployment.Authentication = externalAuthConfig{Provider: "fixture", AllowedSubjects: []string{"alice", "bob"}}
	if err := startup.resolveLogin(hostedTestApplication().Deployment); err != nil {
		t.Fatal(err)
	}
	startup.Deployment.Execution.Kind, startup.Deployment.Execution.Manifest = "srt", manifest
	startup.Server.AccessMode, startup.Server.PublicBaseURL = accessLocal, ""
	startup.Server.RemoteEnabled = new(false)
	// A deployed installation already owns these physical private roots.
	// Create the probe's equivalents before the SRT startup inspection.
	if startup.Server.DataDir != nil {
		if err := makeDurableDir(*startup.Server.DataDir); err != nil {
			t.Fatal(err)
		}
	}
	if err := selectAgentExecution(t.Context(), &startup, endpoint); err != nil {
		t.Fatal("production multi-user selection", err)
	}
	if err := prepareFirstAccess(startup); err != nil {
		t.Fatal(err)
	}
	access, err := newServerAccess(startup, endpoint)
	if err != nil {
		t.Fatal(err)
	}
	factories := personalDeployment(nil).factories
	originalManager := factories.manager
	factories.manager = func(dir, teams string, turns uint64, defaults *teamRuntime, upgrade *inputUpgradeOptions, catalog *platforms.Catalog) (*roomManager, error) {
		t.Log("manager opening")
		m, e := originalManager(dir, teams, turns, defaults, upgrade, catalog)
		t.Log("manager opened", e)
		return m, e
	}
	originalModels := factories.models
	factories.models = func(c startupConfig) (*modelExecution, error) {
		t.Log("models loading")
		m, e := originalModels(c)
		t.Log("models loaded", e)
		return m, e
	}
	if err := startup.bindLogin(&factories); err != nil {
		t.Fatal(err)
	}
	config := serviceConfig{access: access, settings: newSystemSettings(startup), platformCatalog: defaultPlatformCatalog(),
		execution: startup.execution, hostTools: hostToolPolicy{restricted: true},
		platformBinDir: filepath.Join(release, "bin"), teamsSource: filepath.Join(release, "share/teamx/teams"),
		environment: []string{"PATH=/usr/bin:/bin"}, maxTurns: 24, dshTurnTimeout: 6 * time.Minute,
		unifiedInputs: true, inboxMode: source.Server.InboxMode, endpoint: endpoint, cliPath: helper}
	// Seed historical Space launchers as they were saved by the previous
	// installation. Deployment startup itself must use the current release.
	spaceDefaults := startup
	oldLauncher := launcher
	oldLauncher.DSH.BinaryPath = filepath.Join(retained, "bin/dsh")
	spaceDefaults.Runtime = &oldLauncher
	hosted, err := newHostedSpaceServer(t.Context(), spaceDefaults, config, factories, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	s := hosted
	defer func() {
		if err := s.closeWithTimeout(); err != nil {
			t.Error("candidate settlement", err)
		}
	}()
	server.Config.Handler = s
	server.Start()
	defer server.Close()
	type fact struct {
		SpaceID, Owner, RuntimeEpoch  string
		Room                          roomSummary
		Member                        MemberIdentity
		SessionID, Generation, Marker string
		Snapshot                      []byte
	}
	var previous []fact
	if stage == "after" || continuing {
		if err := readSnapshot(filepath.Join(output, "original.json"), &previous, maxPrivateFileBytes); err != nil {
			t.Fatal(err)
		}
	}
	type participant struct {
		cookie     *http.Cookie
		user       userSubject
		space      string
		runtime    *SpaceRuntime
		m          *roomManager
		svc        *service
		room       roomSummary
		connection managedPlatform
		saved      managedRoomConfig
	}
	var participants []*participant
	var facts []fact
	for index, account := range []string{"alice", "bob"} {
		cookie, user, space := hostedLogin(t, s, account)
		s.start(spaceRecordForTest(t, s, space), nil, spaceAddress(server.Listener.Addr().String()))
		if stage == "before" && !continuing {
			runtime := waitR3SpaceSetup(t, s, space)
			input := setupModelInput{RuntimeEpoch: runtime.RuntimeEpoch, RequestID: "r3-model", ExpectedVersion: 1, ModelParameters: model.ModelParameters.clone(), APIKey: key.Value}
			if w := hostedRequest(s, spaceRoute(space)+"/v1/setup/model", input, cookie, ""); w.Code != 202 {
				t.Fatal("model setup", w.Code, w.Body.String())
			}
		}
		runtime, validation := waitResetLinuxModel(t, s, space)
		if validation != "validated" {
			t.Fatal(validation)
		}
		m := runtime.manager
		waitR3ManagerIdle(t, m)
		if m.config.commandExecution == nil || m.config.workspaceCommands == nil || !m.config.hostTools.restricted {
			t.Fatal("formal SpaceRuntime capability missing")
		}
		if runtime.config.cliPath != filepath.Join(retained, "bin/teamx") {
			t.Fatal("Agent CLI did not retain its release", runtime.config.cliPath)
		}
		p := &participant{cookie: cookie, user: user, space: space, runtime: runtime, m: m}
		request := func(path string, body, result any) {
			t.Helper()
			waitR3ManagerIdle(t, m)
			w := hostedRequest(s, spaceRoute(space)+path, body, cookie, "")
			if w.Code < 200 || w.Code >= 300 || result != nil && json.Unmarshal(w.Body.Bytes(), result) != nil {
				t.Fatal(path, w.Code, w.Body.String())
			}
		}
		caller := Caller{Author: Author{Kind: "human", ID: user.UserID}}
		open := func(openID string) *service {
			var operation roomOpen
			request("/v1/rooms/open", roomOpenRequest{ServiceEpoch: m.epoch, Caller: caller, RoomIdentity: p.room.RoomIdentity, OpenID: openID}, &operation)
			waitR3ManagerIdle(t, m)
			m.mu.Lock()
			defer m.mu.Unlock()
			svc, _ := m.runtimeServiceLocked(p.room.RoomIdentity)
			if svc == nil {
				t.Fatal("original Room did not open", operation.Status)
			}
			return svc
		}
		if stage == "before" && !continuing {
			request("/v1/rooms/create", roomCreateRequest{ServiceEpoch: m.epoch, Caller: caller, roomSelection: roomSelection{CreateID: "r3-combination", TeamID: "software-development"}}, &p.room)
			p.svc = open("r3-open")
			profile := &platform.CLIProfile{Version: 1, Brand: "scion", Profile: strings.Repeat("c", 32), Executable: filepath.Join(release, "bin/scn"), CLIVersion: scion.CLIVersion}
			private := filepath.Join(m.store.dir, "scion-profiles", profile.Profile)
			credentials, err := os.ReadFile(os.Getenv("TEAMX_SCION_TEST_CREDENTIALS"))
			if err != nil || os.MkdirAll(private, 0700) != nil || os.WriteFile(filepath.Join(private, "credentials.json"), credentials, 0600) != nil {
				t.Fatal("copied profile unavailable")
			}
			request("/v1/platforms/save", managedPlatformRequest{ServiceEpoch: m.epoch, Caller: caller, ID: strings.Repeat("d", 32), Name: "R3 isolated demo", Provider: "scion", URL: origin, CLIProfile: profile}, &p.connection)
			p.connection = verifyScion(t, m, p.connection)
			if p.connection.Validation.Account.ID.Value != subject {
				t.Fatal("wrong account")
			}
			id, _ := newOpaqueID()
			req := workspaceApplyRequest{ServiceEpoch: m.epoch, RoomIdentity: p.room.RoomIdentity, Caller: caller, OperationID: id, ExpectedVersion: 1, PlatformVersion: p.connection.Version,
				Target: workspaceConfig{Repository: &workspaceRepository{Kind: "scion", URL: origin + "/" + repo, Branch: "main"}, Binding: &workspaceBinding{Provider: "scion", URL: origin, Project: repo, PlatformID: p.connection.ID}}}
			request("/v1/workspace/apply", req, nil)
			deadline := time.Now().Add(time.Minute)
			for {
				m.mu.Lock()
				op := m.index.WorkspaceOperations[len(m.index.WorkspaceOperations)-1]
				m.mu.Unlock()
				if op.Status == "completed" {
					break
				}
				if op.Status == "failed" || time.Now().After(deadline) {
					t.Fatal("preparation", op.Status, op.ErrorCode)
				}
				time.Sleep(50 * time.Millisecond)
			}
		} else {
			old := previous[index]
			if old.SpaceID != space || old.Owner != user.UserID || old.RuntimeEpoch == runtime.RuntimeEpoch {
				t.Fatal("Space identity or epoch mismatch")
			}
			p.room = old.Room
			p.svc = open("r3-reopen-" + stage)
			file, err := m.platforms.Load()
			if err != nil || len(file.Platforms) != 1 {
				t.Fatal("original platform missing", err)
			}
			p.connection = managedPlatform{Platform: file.Platforms[0].Platform}
			p.connection = verifyScion(t, m, p.connection)
		}
		p.saved, _ = readManagedRoom(t, m, p.room)
		m.mu.Lock()
		p.svc, _ = m.runtimeServiceLocked(p.room.RoomIdentity)
		m.mu.Unlock()
		if p.svc == nil {
			t.Fatal("original Room unavailable")
		}
		for _, member := range p.saved.Members {
			if stage == "before" && !continuing {
				binding := tool.Binding{AgentID: member.AgentID, MembershipID: member.MembershipID, Tool: "scion", PlatformID: p.connection.ID}
				revision := uint64(0)
				request("/v1/tools/bind", toolBindingChange{ServiceEpoch: m.epoch, RoomIdentity: p.room.RoomIdentity, Caller: caller, ExpectedBindingRevision: &revision, Binding: binding, Enabled: true, PlatformVersion: p.connection.Version}, nil)
			}
		}
		participants = append(participants, p)
	}
	// The old CLI talks to the new host, whose Scion execution still uses current
	// protected programs. Four simultaneous members span two real User/Spaces.
	type result struct {
		code   int
		output string
		err    error
	}
	run := func(ctx context.Context, p *participant, member managedMember, binary string, args ...string) result {
		token, revoke, err := p.m.config.access.issueExecution(executionBinding{ServiceInfo: p.svc.info, Caller: agentCaller(member.AgentID, member.MembershipID)})
		if err != nil {
			return result{err: err}
		}
		defer revoke()
		cmd := exec.CommandContext(ctx, binary, append([]string{"tools", "run", p.connection.ToolEntryID, "--json"}, args...)...)
		cmd.Env = []string{"PATH=/usr/bin:/bin", "TEAMX_EXECUTION_TOKEN=" + token}
		env := cliToolEnv(endpoint+spaceRoute(p.space), p.svc, MemberState{AgentID: member.AgentID, MembershipID: member.MembershipID})
		for _, k := range []string{"TEAMX_ENDPOINT", "TEAMX_ROOM_ID", "TEAMX_ROOM_INSTANCE", "TEAMX_SERVICE_EPOCH", "TEAMX_AGENT_ID", "TEAMX_MEMBERSHIP_ID"} {
			cmd.Env = append(cmd.Env, k+"="+env(k))
		}
		var out bytes.Buffer
		cmd.Stdout, cmd.Stderr = &out, &out
		err = cmd.Run()
		code := 0
		if cmd.ProcessState != nil {
			code = cmd.ProcessState.ExitCode()
		}
		return result{code: code, output: out.String(), err: err}
	}
	var wg sync.WaitGroup
	results := make(chan result, 4)
	for _, p := range participants {
		for _, member := range p.saved.Members[:2] {
			wg.Add(1)
			go func() {
				defer wg.Done()
				results <- run(t.Context(), p, member, filepath.Join(retained, "bin/teamx"), "status")
			}()
		}
	}
	wg.Wait()
	close(results)
	for r := range results {
		if r.err != nil || r.code != 0 {
			t.Fatal("concurrent old CLI", r.err, r.output)
		}
	}
	report["dual_space_four_member_current_srt_old_cli"] = true
	// Revoke one member's explicit tool grant. Its old token/CLI cannot bypass
	// the revision, while both peers in the other Space remain usable.
	p := participants[0]
	binding := tool.Binding{AgentID: p.saved.Members[0].AgentID, MembershipID: p.saved.Members[0].MembershipID, Tool: "scion", PlatformID: p.connection.ID}
	p.m.mu.Lock()
	bindings, e := p.m.readToolBindingsLocked(p.room.RoomIdentity)
	p.m.mu.Unlock()
	if e != nil {
		t.Fatal(e)
	}
	revision := bindings.TargetRevisions[toolBindingKey(binding)]
	// Hold one already-admitted public tool call inside real SRT. Only this
	// business workload is synthetic; account checks and Call ownership remain
	// production paths. Real scn cancellation is covered by Workspace acceptance.
	copyDir := filepath.Join(p.m.roomDir(p.room.RoomID), p.saved.Members[0].Workspace)
	for _, name := range []string{"started", "continue"} {
		if err := os.Remove(filepath.Join(copyDir, name)); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
	selectedWorkspace := p.m.config.workspaceCommands
	p.m.config.workspaceCommands = func(path string) command.Run {
		selected := selectedWorkspace(path)
		return func(ctx context.Context, r command.Request) command.Result {
			if path == copyDir && strings.Join(r.Args, " ") == "--json branch ls" {
				r.Executable, r.Args = filepath.Join(release, "bin/r3-workload"), []string{"hold"}
			}
			return selected(ctx, r)
		}
	}
	inflight := make(chan result, 1)
	inflightContext, cancelInflight := context.WithCancel(t.Context())
	defer cancelInflight()
	go func() {
		inflight <- run(inflightContext, p, p.saved.Members[0], filepath.Join(retained, "bin/teamx"), "branch", "ls")
	}()
	inflightDeadline := time.Now().Add(20 * time.Second)
	for {
		if _, err := os.Stat(filepath.Join(copyDir, "started")); err == nil {
			break
		}
		select {
		case r := <-inflight:
			t.Fatal("inflight workload did not start", r.err, r.output)
		default:
		}
		if time.Now().After(inflightDeadline) {
			t.Fatal("inflight readiness timed out")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if p.m.platformCalls.Len() != 1 {
		t.Fatal("original Call not retained while workload runs")
	}
	if r := run(t.Context(), participants[1], participants[1].saved.Members[0], helper, "status"); r.err != nil {
		t.Fatal("slow peer blocked other Space", r.err, r.output)
	}
	w := hostedRequest(s, spaceRoute(p.space)+"/v1/tools/bind", toolBindingChange{ServiceEpoch: p.m.epoch, RoomIdentity: p.room.RoomIdentity, Caller: Caller{Author: Author{Kind: "human", ID: p.user.UserID}}, ExpectedBindingRevision: &revision, Binding: binding, Enabled: false}, p.cookie, "")
	if w.Code != 200 {
		t.Fatal("revoke", w.Code, w.Body.String())
	}
	var revoked toolBindingsFile
	if json.Unmarshal(w.Body.Bytes(), &revoked) != nil || revoked.TargetRevisions[toolBindingKey(binding)] <= revision {
		t.Fatal("revocation did not publish its exact binding revision")
	}
	revision = revoked.TargetRevisions[toolBindingKey(binding)]
	select {
	case r := <-inflight:
		if r.err == nil {
			t.Fatal("revoked in-flight tool reported success")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("revocation did not settle in-flight SRT")
	}
	p.m.config.workspaceCommands = selectedWorkspace
	if p.m.platformCalls.Len() != 0 {
		t.Fatal("revoked Call leaked after actual settlement")
	}
	if err := os.Remove(filepath.Join(copyDir, "started")); err != nil {
		t.Fatal(err)
	}
	if r := run(t.Context(), p, p.saved.Members[0], filepath.Join(retained, "bin/teamx"), "status"); r.err == nil {
		t.Fatal("revoked CLI still admitted")
	}
	if r := run(t.Context(), participants[1], participants[1].saved.Members[0], helper, "status"); r.err != nil {
		t.Fatal("other Space affected", r.err, r.output)
	}
	w = hostedRequest(s, spaceRoute(p.space)+"/v1/tools/bind", toolBindingChange{ServiceEpoch: p.m.epoch, RoomIdentity: p.room.RoomIdentity, Caller: Caller{Author: Author{Kind: "human", ID: p.user.UserID}}, ExpectedBindingRevision: &revision, Binding: binding, Enabled: true, PlatformVersion: p.connection.Version}, p.cookie, "")
	if w.Code != 200 {
		t.Fatal("restore explicit grant", w.Code, w.Body.String())
	}
	report["one_side_tool_revocation_other_space_usable"] = true
	for index, p := range participants {
		var member managedMember
		for _, v := range p.saved.Members {
			if v.AgentID == "developer" {
				member = v
			}
		}
		id := MemberIdentity{RoomIdentity: p.room.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}
		marker := fmt.Sprintf("R3_PRIVATE_%s", p.room.RoomID)
		prompt := "这是隔离恢复验收，仅 developer 执行。记住私有代码 " + marker + "，用 send 在当前 Room 回复 [R3_BEFORE]。不要读文件、调用其他平台或修改仓库。其他成员保持暂停。"
		if stage == "after" {
			marker = previous[index].Marker
			prompt = "仅 developer 继续原 Session：回忆先前私有代码，用 send 回复 [R3_AFTER] 和准确代码。不要读文件、查询历史、调用其他平台或修改仓库。其他成员保持暂停。"
		}
		var posted PostReceipt
		caller := Caller{Author: Author{Kind: "human", ID: p.user.UserID}}
		w := hostedRequest(s, spaceRoute(p.space)+"/v1/send", apiRequest{ServiceInfo: p.svc.info, Caller: caller, ClientMessageID: "r3-" + stage, Text: prompt}, p.cookie, "")
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &posted) != nil {
			t.Fatal("send", w.Code, w.Body.String())
		}
		if _, err := p.svc.control(t.Context(), apiRequest{AgentID: id.AgentID, MembershipID: id.MembershipID}, "run"); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(4 * time.Minute)
		for {
			state, err := p.svc.store.LoadRoom()
			if err != nil {
				t.Fatal(err)
			}
			matched := false
			for _, msg := range state.Messages {
				if msg.Seq > posted.Seq && msg.Author.ID == id.AgentID && strings.Contains(msg.Text, "[R3_"+strings.ToUpper(stage)+"]") && (stage == "before" || strings.Contains(msg.Text, marker)) {
					matched = true
				}
			}
			status, err := p.svc.target(id.MembershipID).Call[MemberStatus](t.Context(), InspectMember{id})
			if err != nil || status.Error != "" {
				t.Fatal("original Session", err, status.Error)
			}
			if matched && !status.Active {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("original Session response timed out", stage)
			}
			time.Sleep(100 * time.Millisecond)
		}
		if _, err := p.svc.control(t.Context(), apiRequest{AgentID: id.AgentID, MembershipID: id.MembershipID}, "pause"); err != nil {
			t.Fatal(err)
		}
		statePath := filepath.Join(p.m.roomDir(p.room.RoomID), "agents", id.MembershipID, "session.json")
		ref, _, err := readSessionReference(statePath, id)
		if err != nil {
			t.Fatal(err)
		}
		var backend struct {
			SessionID string `json:"sessionId"`
		}
		if err := readLooseR3JSON(filepath.Join(filepath.Dir(statePath), ref.Directory, "backend.json"), &backend); err != nil {
			t.Fatal(err)
		}
		frozen, err := os.ReadFile(filepath.Join(filepath.Dir(statePath), ref.Directory+".model.json"))
		if err != nil {
			t.Fatal(err)
		}
		if (stage == "after" || continuing) && (ref.Directory != previous[index].Generation || backend.SessionID != previous[index].SessionID || !bytes.Equal(frozen, previous[index].Snapshot)) {
			t.Fatal("original generation, Session or frozen model changed")
		}
		facts = append(facts, fact{SpaceID: p.space, Owner: p.user.UserID, RuntimeEpoch: p.runtime.RuntimeEpoch, Room: p.room, Member: id, SessionID: backend.SessionID, Generation: ref.Directory, Marker: marker, Snapshot: frozen})
		// Verify that the tool closure did not retain the old helper along with DSH.
		selected := p.m.config.commandExecution
		var executable string
		p.m.config.commandExecution = func(ctx context.Context, r command.Request) command.Result {
			executable = r.Executable
			return selected(ctx, r)
		}
		r := run(t.Context(), p, member, helper, "--repo", repo, "branch", "ls")
		p.m.config.commandExecution = selected
		if r.err != nil || !pathWithin(release, executable) {
			t.Fatal("Scion command followed retained Agent release", r.err, executable, r.output)
		}
	}
	if stage == "before" && !continuing {
		writeR22JSON(t, filepath.Join(output, "original.json"), facts)
	}
	report["original_sessions"] = facts
	for index, p := range participants {
		writeR22JSON(t, filepath.Join(output, fmt.Sprintf("browser-%s-%d.json", stage, index)), map[string]any{"endpoint": endpoint, "space_id": p.space, "room_id": p.room.RoomID, "room_instance": p.room.RoomInstance, "platform_id": p.connection.ID, "cookie": p.cookie, "repo": repo})
	}
	writeR22JSON(t, filepath.Join(output, "browser-"+stage+"-ready.json"), map[string]any{"ready": true})
	deadline := time.Now().Add(10 * time.Minute)
	for {
		if _, err := os.Stat(filepath.Join(output, "browser-"+stage+"-completed")); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("browser stage not acknowledged")
		}
		time.Sleep(100 * time.Millisecond)
	}
	report["status"] = "passed"
	report["current_commands_retained_agent_original_session"] = true
}

func readLooseR3JSON(path string, value any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, value)
}

// The ordinary in-memory fixture's ten-second wait does not include inspection
// of two real retained release trees. This bounds test observation only.
func waitR3SpaceSetup(t *testing.T, s *spaceServer, id string) *SpaceRuntime {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		s.mu.Lock()
		entry := s.entries[id]
		s.mu.Unlock()
		if entry != nil {
			entry.mu.RLock()
			r, err := entry.runtime, entry.err
			available := false
			if entry.listener != nil {
				entry.listener.mu.RLock()
				available = entry.listener.handler != nil
				entry.listener.mu.RUnlock()
			}
			entry.mu.RUnlock()
			if err != nil {
				t.Fatal("retained Space assembly", err)
			}
			if r != nil && available && r.State() == "setup_required" {
				return r
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("retained Space setup did not become available")
	return nil
}

func waitR3ManagerIdle(t *testing.T, m *roomManager) {
	t.Helper()
	deadline := time.Now().Add(90 * time.Second)
	for time.Now().Before(deadline) {
		m.mu.Lock()
		busy := m.busy
		for _, rt := range m.runtimes {
			busy = busy || rt.busy
		}
		m.mu.Unlock()
		if !busy {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("original manager operations did not settle")
}
