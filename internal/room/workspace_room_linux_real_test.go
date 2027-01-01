//go:build linux && e2e

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/srt"
	"github.com/go-aie/teamx/internal/app/platforms"

	"github.com/go-aie/teamx/internal/execution/command"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/scion"
	"github.com/go-aie/teamx/internal/platform/tool"
)

// An isolated hosted Space, production Room/DSH/SRT, actual demo repository and
// browser-driven notification/Workspace setup. Identity-provider login alone is
// controlled. Only the probe's own isolated Space is created or resumed.
func TestScionRestrictedRoomRealDevelopment(t *testing.T) {
	if os.Getenv("TEAMX_SCION_R22_REAL") != "1" {
		t.Skip("explicit Linux candidate, demo writes, model and browser opt-in required")
	}
	if os.Geteuid() == 0 {
		t.Fatal("ordinary UID required")
	}
	origin, repo, subject := scionRealInputs(t)
	continuing := os.Getenv("TEAMX_SCION_R22_CONTINUE") == "1"
	output := os.Getenv("TEAMX_DSH_OUTPUT")
	var previous struct {
		RoomIdentity
		SpaceID    string `json:"space_id"`
		PlatformID string `json:"platform_id"`
	}
	if continuing {
		if !filepath.IsAbs(output) {
			t.Fatal("absolute original acceptance output required")
		}
		data, e := os.ReadFile(filepath.Join(output, "browser-ready.json"))
		if e != nil || json.Unmarshal(data, &previous) != nil {
			t.Fatal("original acceptance identity unavailable")
		}
		if data, e := os.ReadFile(filepath.Join(output, "report.json")); e == nil {
			if e = os.WriteFile(filepath.Join(output, fmt.Sprintf("report-before-continuation-%d.json", time.Now().UnixNano())), data, 0600); e != nil {
				t.Fatal(e)
			}
		}
		for _, name := range []string{"continuation-ready.json", "development-completed.json", "browser-completed"} {
			if e := os.Remove(filepath.Join(output, name)); e != nil && !os.IsNotExist(e) {
				t.Fatal(e)
			}
		}
	} else {
		output = imageRealOutput(t)
	}
	report := map[string]any{"status": "failed", "scope": "R2.2 isolated hosted ordinary Room", "sso": "controlled identity provider", "real_srt": true, "real_model": true}
	defer imageRealReport(t, output, report)
	originalFactory := defaultBackendFactory
	var diagnosticSeq atomic.Uint64
	defaultBackendFactory = recordingExecutionFactory{Factory: originalFactory, record: func(value any) {
		writeR22JSON(t, filepath.Join(output, fmt.Sprintf("dsh-diagnostic-%d.json", diagnosticSeq.Add(1))), value)
	}}
	defer func() { defaultBackendFactory = originalFactory }()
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
	helper := filepath.Join(release, "bin", "teamx")
	home := filepath.Join(output, "home")
	if err := makeDurableDir(home); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewUnstartedServer(nil)
	_ = server.Listener.Close()
	server.Listener, err = net.Listen("tcp4", os.Getenv("TEAMX_R22_LISTEN"))
	if err != nil {
		t.Fatal(err)
	}
	endpoint := "http://" + server.Listener.Addr().String()
	modelURL, _ := url.Parse(model.BaseURL)
	descriptor, err := srt.InstalledConfig(release, []string{output}, []string{origin, modelURL.Scheme + "://" + modelURL.Host, endpoint})
	if err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(output, "srt.json")
	writeR22JSON(t, manifest, descriptor)
	launcher := *source.Runtime
	launcher.DSH.BinaryPath, launcher.DSH.BinaryArgs = descriptor.Node.Path, []string{filepath.Join(release, "runtime/dsh/node_modules/@deepseek-ai/dsh/lib/bin.js")}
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
	hosted, err := newHostedSpaceServer(t.Context(), startup, config, factories, io.Discard)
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
	cookie, user, space := hostedLogin(t, s, "alice")
	// The test owns HTTP through httptest; reproduce Serve's startup of an
	// already registered active Space before waiting for its runtime.
	record := spaceRecordForTest(t, s, space)
	if record.OwnerUserID != user.UserID {
		t.Fatal("Space owner mismatch")
	}
	s.start(record, nil, spaceAddress(server.Listener.Addr().String()))
	t.Log("signed in", space)
	watchCtx, stopWatch := context.WithCancel(t.Context())
	defer stopWatch()
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-watchCtx.Done():
				return
			case <-ticker.C:
				s.mu.Lock()
				entry := s.entries[space]
				s.mu.Unlock()
				if entry != nil {
					entry.mu.RLock()
					r, e := entry.runtime, entry.err
					entry.mu.RUnlock()
					if r != nil {
						t.Log("Space stage", r.State(), e)
					}
				}
			}
		}
	}()
	if !continuing {
		runtime := waitSpaceState(t, s, space, "setup_required")
		input := setupModelInput{RuntimeEpoch: runtime.RuntimeEpoch, RequestID: "r22-model", ExpectedVersion: 1, ModelParameters: model.ModelParameters.clone(), APIKey: key.Value}
		if w := hostedRequest(s, spaceRoute(space)+"/v1/setup/model", input, cookie, ""); w.Code != 202 {
			t.Fatal("model setup", w.Code, w.Body.String())
		}
	} else if space != previous.SpaceID {
		t.Fatal("continuation changed Space identity")
	}
	runtime, validation := waitResetLinuxModel(t, s, space)
	if validation != "validated" {
		t.Fatal("real model validation", validation)
	}
	m := runtime.manager
	if m.config.commandExecution == nil || m.config.workspaceCommands == nil || !m.config.hostTools.restricted {
		t.Fatal("candidate did not use SpaceRuntime execution binding")
	}
	caller := Caller{Author: Author{Kind: "human", ID: user.UserID}}
	// Human requests use the real cookie route for every product mutation.
	request := func(path string, body any, result any) {
		t.Helper()
		w := hostedRequest(s, spaceRoute(space)+path, body, cookie, "")
		if w.Code < 200 || w.Code >= 300 || result != nil && json.Unmarshal(w.Body.Bytes(), result) != nil {
			t.Fatal(path, w.Code, w.Body.String())
		}
	}
	var room roomSummary
	var svc *service
	var connection managedPlatform
	if continuing {
		deadline := time.Now().Add(time.Minute)
		for {
			m.mu.Lock()
			_, rt := m.runtimeServiceLocked(previous.RoomIdentity)
			busy := m.busy || rt != nil && rt.busy
			m.mu.Unlock()
			if !busy {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("original Room restoration did not settle")
			}
			time.Sleep(100 * time.Millisecond)
		}
		m.mu.Lock()
		entry, e := m.workspaceRoom(previous.RoomIdentity)
		if e == nil {
			room = entry.roomSummary
			svc, _ = m.runtimeServiceLocked(room.RoomIdentity)
		}
		m.mu.Unlock()
		if e != nil {
			t.Fatal(e)
		}
		if svc == nil {
			svc = openRoomOK(t, m, room, fmt.Sprintf("r22-continue-%d", time.Now().UnixNano()))
		}
		if svc == nil {
			t.Fatal("continued Room service unavailable")
		}
		file, e := m.platforms.Load()
		if e != nil {
			t.Fatal(e)
		}
		for _, record := range file.Platforms {
			if record.ID == previous.PlatformID {
				connection = managedPlatform{Platform: record.Platform}
			}
		}
		if connection.ID == "" {
			t.Fatal("original Scion connection missing")
		}
		connection = verifyScion(t, m, connection)
		writeR22JSON(t, filepath.Join(output, "continuation-ready.json"), map[string]any{"endpoint": endpoint, "space_id": space, "room_id": room.RoomID, "room_instance": room.RoomInstance, "platform_id": connection.ID, "repo": repo, "cookie": cookie})
	} else {
		request("/v1/rooms/create", roomCreateRequest{ServiceEpoch: m.epoch, Caller: caller, roomSelection: roomSelection{CreateID: "r22-development", TeamID: "software-development"}}, &room)
		svc = openRoomOK(t, m, room, "r22-open")
		profile := &platform.CLIProfile{Version: 1, Brand: "scion", Profile: strings.Repeat("c", 32), Executable: filepath.Join(release, "bin", "scn"), CLIVersion: scion.CLIVersion}
		private := filepath.Join(m.store.dir, "scion-profiles", profile.Profile)
		credentials, err := os.ReadFile(os.Getenv("TEAMX_SCION_TEST_CREDENTIALS"))
		if err != nil || os.MkdirAll(private, 0700) != nil || os.WriteFile(filepath.Join(private, "credentials.json"), credentials, 0600) != nil {
			t.Fatal("isolated profile unavailable")
		}
		request("/v1/platforms/save", managedPlatformRequest{ServiceEpoch: m.epoch, Caller: caller, ID: strings.Repeat("d", 32), Name: "R2.2 demo", Provider: "scion", URL: origin, CLIProfile: profile}, &connection)
		connection = verifyScion(t, m, connection)
		if connection.Validation.Account.ID.Value != subject {
			t.Fatal("Scion subject mismatch")
		}
		// Fail exactly one clone before dispatch. The marker is inspected and cleared
		// only when the original operation confirms failure and an empty target.
		workspaceCommands := m.config.workspaceCommands
		var injected atomic.Bool
		m.config.workspaceCommands = func(path string) command.Run {
			run := workspaceCommands(path)
			return func(ctx context.Context, r command.Request) command.Result {
				if len(r.Args) > 0 && r.Args[0] == "clone" && injected.CompareAndSwap(false, true) {
					return command.Result{ExitCode: 4, Settled: true}
				}
				return run(ctx, r)
			}
		}
		writeR22JSON(t, filepath.Join(output, "browser-ready.json"), map[string]any{"endpoint": endpoint, "space_id": space, "room_id": room.RoomID, "room_instance": room.RoomInstance, "platform_id": connection.ID, "repo": repo, "cookie": cookie})
		deadline := time.Now().Add(8 * time.Minute)
		inspected := false
		for time.Now().Before(deadline) {
			m.mu.Lock()
			for _, op := range m.index.WorkspaceOperations {
				if op.RoomIdentity == room.RoomIdentity && op.Status == "failed" && injected.Load() && !inspected {
					path := filepath.Join(m.roomDir(room.RoomID), op.Members[0].Workspace)
					entries, e := os.ReadDir(path)
					if e != nil || len(entries) != 0 || op.Preparation != nil || os.Remove(path+".clone-pending") != nil {
						m.mu.Unlock()
						t.Fatal("controlled pre-dispatch failure not inspectable")
					}
					inspected = true
					writeR22JSON(t, filepath.Join(output, "failure-inspected.json"), map[string]any{"operation_id": op.OperationID, "empty_target": true, "pre_dispatch": true})
				}
			}
			m.mu.Unlock()
			if _, e := os.Stat(filepath.Join(output, "browser-prepared")); e == nil {
				break
			}
			time.Sleep(100 * time.Millisecond)
		}
		if !inspected {
			t.Fatal("browser did not exercise preparation failure/retry")
		}
		if _, e := os.Stat(filepath.Join(output, "browser-prepared")); e != nil {
			t.Fatal("browser preparation gate missing")
		}
	}
	saved, _ := readManagedRoom(t, m, room)
	if saved.Workspace.Repository == nil || saved.Workspace.Repository.Kind != "scion" || saved.Workspace.Binding.Project != repo {
		t.Fatal("browser Workspace identity mismatch")
	}
	m.mu.Lock()
	svc, _ = m.runtimeServiceLocked(room.RoomIdentity)
	m.mu.Unlock()
	if svc == nil {
		t.Fatal("prepared Room service unavailable")
	}
	members := map[string]MemberState{}
	for _, member := range saved.Members {
		ms := MemberState{AgentID: member.AgentID, MembershipID: member.MembershipID}
		members[member.AgentID] = ms
		binding := tool.Binding{AgentID: ms.AgentID, MembershipID: ms.MembershipID, Tool: "scion", PlatformID: connection.ID}
		m.mu.Lock()
		bindings, e := m.readToolBindingsLocked(room.RoomIdentity)
		m.mu.Unlock()
		if e != nil {
			t.Fatal(e)
		}
		revision := bindings.TargetRevisions[toolBindingKey(binding)]
		request("/v1/tools/bind", toolBindingChange{ServiceEpoch: m.epoch, RoomIdentity: room.RoomIdentity, Caller: caller, ExpectedBindingRevision: &revision, Binding: binding, Enabled: true, PlatformVersion: connection.Version}, nil)
	}
	if continuing {
		for _, member := range members {
			var status MemberStatus
			control := apiRequest{ServiceInfo: svc.info, Caller: caller, AgentID: member.AgentID, MembershipID: member.MembershipID}
			request("/v1/member/pause", control, &status)
			request("/v1/member/session/status", control, &status)
			if status.Active || status.Stopping {
				t.Fatal("continuation requires settled members", member.AgentID)
			}
			if status.Rotation != nil && status.Rotation.Status == "failed" {
				control.OperationID = status.Rotation.OperationID
				control.FromGeneration = status.Rotation.FromGeneration
				control.Cancel, control.Resume = status.Rotation.Cancel, status.Rotation.Resume
				control.RotationReason = status.Rotation.Reason
				control.ContinueRotation = true
			} else if !status.SessionResetRequired {
				continue
			} else {
				control.OperationID, err = newOpaqueID()
				if err != nil {
					t.Fatal(err)
				}
				control.FromGeneration = status.CurrentGeneration
			}
			request("/v1/member/session/rotate", control, &status)
			if status.Rotation == nil || status.Rotation.Status != "completed" || status.Rotation.ToGeneration == control.FromGeneration || status.SessionResetRequired {
				t.Fatal("continuation Session did not rotate", member.AgentID)
			}
			writeR22JSON(t, filepath.Join(output, "continuation-rotation-"+member.AgentID+".json"), status)
		}
	}
	read := func(member string, args ...string) []byte {
		t.Helper()
		ms := members[member]
		token, _, e := m.config.access.issueExecution(executionBinding{ServiceInfo: svc.info, Caller: agentCaller(ms.AgentID, ms.MembershipID)})
		if e != nil {
			t.Fatal(e)
		}
		env := cliToolEnv(endpoint+spaceRoute(space), svc, ms)
		cmd := exec.CommandContext(t.Context(), helper, append([]string{"tools", "run", connection.ToolEntryID, "--json"}, args...)...)
		cmd.Env = []string{"PATH=/usr/bin:/bin", "TEAMX_EXECUTION_TOKEN=" + token}
		for _, k := range []string{"TEAMX_ENDPOINT", "TEAMX_ROOM_ID", "TEAMX_ROOM_INSTANCE", "TEAMX_SERVICE_EPOCH", "TEAMX_AGENT_ID", "TEAMX_MEMBERSHIP_ID"} {
			cmd.Env = append(cmd.Env, k+"="+env(k))
		}
		var diagnostic bytes.Buffer
		cmd.Stderr = &diagnostic
		out, e := cmd.Output()
		if e != nil {
			t.Fatal("formal member CLI", args, e, diagnostic.String())
		}
		return out
	}
	baseline := read("developer", "branch", "ls")
	marker := "r22-" + room.RoomID[:8]
	module := "r22_" + room.RoomID[:8]
	branch := "task/" + marker
	type review struct {
		Number                    uint64
		Revision                  uint32
		Head, Repo, Target, State string
	}
	find := func() review {
		t.Helper()
		var page struct {
			Reviews []struct {
				Number uint64
				Title  string
			}
			Truncated bool
		}
		if json.Unmarshal(read("developer", "review", "ls", "--state", "all", "--limit", "1000"), &page) != nil || page.Truncated {
			t.Fatal("incomplete Review list")
		}
		var found []uint64
		for _, v := range page.Reviews {
			if strings.Contains(v.Title, marker) {
				found = append(found, v.Number)
			}
		}
		if len(found) != 1 {
			t.Fatal("expected one task Review", found)
		}
		var v review
		if json.Unmarshal(read("developer", "review", "show", fmt.Sprint(found[0])), &v) != nil || v.Repo != repo || v.Target != "main" || v.State != "open" || len(v.Head) != 66 {
			t.Fatal("Review identity mismatch", v)
		}
		return v
	}
	turn := func(agent, phase, prompt string) {
		t.Helper()
		for name, peer := range members {
			if name != agent {
				if _, e := svc.control(t.Context(), apiRequest{AgentID: peer.AgentID, MembershipID: peer.MembershipID}, "pause"); e != nil {
					t.Fatal(e)
				}
			}
		}
		var posted PostReceipt
		request("/v1/send", apiRequest{ServiceInfo: svc.info, Caller: caller, ClientMessageID: fmt.Sprintf("%s-%d", phase, time.Now().UnixNano()), Text: prompt + " 完成后用 send 在当前 Room 回复 [" + phase + "] 并列出实际版本与测试。"}, &posted)
		ms := members[agent]
		if _, e := svc.control(t.Context(), apiRequest{AgentID: ms.AgentID, MembershipID: ms.MembershipID}, "run"); e != nil {
			t.Fatal(e)
		}
		limit := time.Now().Add(7 * time.Minute)
		for time.Now().Before(limit) {
			state, e := svc.store.LoadRoom()
			if e != nil {
				t.Fatal(e)
			}
			matched := false
			for _, msg := range state.Messages {
				if msg.Seq > posted.Seq && msg.Author.ID == agent && strings.Contains(msg.Text, "["+phase+"]") {
					matched = true
				}
			}
			status, e := svc.target(ms.MembershipID).Call[MemberStatus](t.Context(), InspectMember{MemberIdentity{RoomIdentity: room.RoomIdentity, AgentID: ms.AgentID, MembershipID: ms.MembershipID}})
			if e != nil || status.Error != "" {
				t.Fatal("model turn", agent, e, status.Error)
			}
			if matched && !status.Active {
				_, e = svc.control(t.Context(), apiRequest{AgentID: ms.AgentID, MembershipID: ms.MembershipID}, "pause")
				if e != nil {
					t.Fatal(e)
				}
				report[phase] = state.Messages
				return
			}
			time.Sleep(500 * time.Millisecond)
		}
		t.Fatal("model delivery timeout", agent, phase)
	}
	initialPrompt := fmt.Sprintf("仅 developer 执行此验收；其他成员保持暂停。在当前原生 Scion 副本中从 main 创建分支 %s。创建 `%s.py`，提供 total(values) 返回整数列表之和，空列表为 0；创建 `test_%s.py`，用 Python 标准库 unittest 覆盖空列表、正负整数。文件名明确采用下划线，不含连字符，导入名必须一致；这是已确定的命名，无需再次请求选择。运行 `python3 -m unittest test_%s`。仅提交这两个明确路径，显式 --author 'R22 Developer <r22@example.invalid>'，使用已启用工具 %s 执行 Scion commit/land 发布任务分支，核对实际 full head 后创建唯一 Review，title 为 %s、target main。不合入、不关闭、不修改 main。", branch, module, module, module, connection.ToolEntryID, marker)
	if continuing {
		initialPrompt = strings.Replace(initialPrompt, "在当前原生 Scion 副本中从 main 创建分支 "+branch, "继续原 Room 已存在的当前分支 "+branch+"，不要重新创建分支", 1)
		initialPrompt += " 澄清上一轮：原提示的文件名一直使用下划线。现在明确选择下划线方案：精确文件名为 `" + module + ".py` 和 `test_" + module + ".py`。保留原修改，将误写的连字符文件改名或整理为这两个下划线文件，测试导入名也必须精确一致。不要再请求同一命名选择，继续原任务直到测试、显式 commit/land 和唯一 Review 创建成功。"
	}
	turn("developer", "R22_DEV1", initialPrompt)
	v1 := find()
	reviewPrompt := func(v review) string {
		return fmt.Sprintf("仅 reviewer 执行独立评审。读取 %s 的 Review #%d 最新 revision %d/full head %s。确认自己的副本干净后用 Scion switch --detach 精确 head，核对 status 的 base/head、detached 和 pending；检查 diff 与两个新增文件，独立运行 python3 -m unittest test_%s。重新读取 Review 后，仅对仍相同 revision 用 review comment 普通评论记录 full base/head、准确 revision、实际测试及结论；禁止 approve/request-changes/merge/close。", connection.ToolEntryID, v.Number, v.Revision, v.Head, module)
	}
	turn("reviewer", "R22_REVIEW1", reviewPrompt(v1))
	turn("developer", "R22_DEV2", fmt.Sprintf("仅 developer 修改刚才任务分支 %s 的同一 Review #%d：让 %s.total(values) 忽略 None，并补充覆盖 [1,None,2] 返回 3 和 [None] 返回 0 的 unittest。运行 python3 -m unittest test_%s；仅对两个明确路径显式作者 commit/land，核对实际 full head 后 review push 更新原 Review。禁止创建第二个 Review、合入、关闭或修改 main。", branch, v1.Number, module, module))
	v2 := find()
	if v2.Number != v1.Number || v2.Revision <= v1.Revision || v2.Head == v1.Head {
		t.Fatal("Review did not advance", v1, v2)
	}
	turn("reviewer", "R22_REVIEW2", reviewPrompt(v2))
	var local struct {
		Base     string
		Detached bool
		Head     *string
	}
	raw, err := os.ReadFile(filepath.Join(m.roomDir(room.RoomID), saved.Members[2].Workspace, ".scion/state.json"))
	for _, member := range saved.Members {
		if member.AgentID == "reviewer" {
			raw, err = os.ReadFile(filepath.Join(m.roomDir(room.RoomID), member.Workspace, ".scion/state.json"))
		}
	}
	if err != nil || json.Unmarshal(raw, &local) != nil || local.Base != v2.Head || !local.Detached || local.Head != nil {
		t.Fatal("reviewer exact head mismatch", local, err)
	}
	comments := read("reviewer", "review", "comments", fmt.Sprint(v2.Number))
	if !bytes.Contains(comments, []byte(v1.Head)) || !bytes.Contains(comments, []byte(v2.Head)) {
		t.Fatal("versioned review comments missing")
	}
	var before, after struct {
		Branches []struct{ Name, Changeset string }
	}
	_ = json.Unmarshal(baseline, &before)
	_ = json.Unmarshal(read("developer", "branch", "ls"), &after)
	main := ""
	for _, b := range before.Branches {
		if b.Name == "main" {
			main = b.Changeset
		}
	}
	unchanged := false
	for _, b := range after.Branches {
		unchanged = unchanged || b.Name == "main" && b.Changeset == main && main != ""
	}
	if !unchanged {
		t.Fatal("main changed")
	}
	report["room"], report["space"], report["model"] = room.RoomIdentity, runtime.SpaceContext, model.ModelID
	report["first_review"], report["final_review"], report["comments"] = v1, v2, json.RawMessage(comments)
	report["baseline_unchanged"], report["status"] = true, "passed"
	_ = os.Remove(filepath.Join(output, "browser-completed"))
	writeR22JSON(t, filepath.Join(output, "development-completed.json"), map[string]any{"review": v2, "room": room.RoomIdentity})
	// The external browser checks final state and mobile layout before shutdown.
	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		if _, e := os.Stat(filepath.Join(output, "browser-completed")); e == nil {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("final browser gate missing")
}

func writeR22JSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil || os.WriteFile(path, append(data, '\n'), 0600) != nil {
		t.Fatal("cannot write private acceptance evidence")
	}
}
