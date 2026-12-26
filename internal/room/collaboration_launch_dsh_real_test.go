//go:build e2e

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

type launchAcceptanceCall struct {
	Path   string          `json:"path"`
	Body   json.RawMessage `json:"body"`
	Status int             `json:"status"`
}

type launchAcceptanceWriter struct {
	http.ResponseWriter
	status int
}

// Input-file preparation is permitted by --input FILE as well as stdin. Keep
// the acceptance sandbox bounded without requiring the model to combine file
// creation and the authenticated CLI request into one shell command.
func launchAcceptanceInputPreparation(command, workspace string, seq uint64) bool {
	header, rest, ok := strings.Cut(command, "\n")
	if !ok || !strings.HasPrefix(header, "cat > ") {
		return false
	}
	target, suffix, ok := strings.Cut(strings.TrimPrefix(header, "cat > "), " <<'JSON'")
	if !ok || strings.TrimSpace(suffix) != "" {
		return false
	}
	name := strings.Trim(strings.TrimSpace(target), "\"'")
	if strings.HasPrefix(name, "$PWD/") {
		name = filepath.Join(workspace, strings.TrimPrefix(name, "$PWD/"))
	} else if !filepath.IsAbs(name) {
		name = filepath.Join(workspace, name)
	}
	if !strings.HasPrefix(filepath.Clean(name), workspace+string(filepath.Separator)) {
		return false
	}
	payload, tail, ok := strings.Cut(rest, "\nJSON")
	if !ok || strings.TrimSpace(tail) != "" && strings.TrimSpace(tail) != "cat "+target {
		return false
	}
	var input struct {
		SourceSeq uint64 `json:"source_seq"`
	}
	return len(payload) <= 64<<10 && json.Unmarshal([]byte(payload), &input) == nil && input.SourceSeq == seq
}

func (w *launchAcceptanceWriter) WriteHeader(code int) {
	w.status = code
	w.ResponseWriter.WriteHeader(code)
}

// Independent source DM, real execution credential/CLI/HTTP and durable owners.
// The selected Scion adapter reads a synthetic native subprocess; no Hub writes.
func collaborationLaunchAcceptanceFixture(t *testing.T, prompt string) (*roomManager, collaborationCreateRequest, string, func(string) string, func() []launchAcceptanceCall) {
	t.Helper()
	m, in, dir := collaborationMembersFixture(t)
	m.mu.Lock()
	m.defaultRuntime = m.teams["software-development"].Runtime
	m.teams = map[string]teamDefinition{}
	source, err := m.create(roomSelection{CreateID: "launch-acceptance-dm", IsDirect: true, AgentRoleID: assistantRoleID})
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	svc := openRoomOK(t, m, source, "open-launch-dm")
	managedPost(t, m, svc, prompt)
	snapshot, err := svc.store.LoadRoom()
	if err != nil {
		t.Fatal(err)
	}
	in.Source, in.SourceSeq = source.RoomIdentity, snapshot.LatestSeq
	in.TeamID, in.LeadRole, in.WorkerRoles = "", "", nil
	in.BranchScope, in.OperationScope = nil, nil
	caller := agentCaller(snapshot.Members[0].AgentID, snapshot.Members[0].MembershipID)
	access, _, _ := accessFixture(t)
	bindFixtureAccessSubject(access, humanCaller.ID)
	m.config.access = access
	token, revoke, err := access.issueExecution(executionBinding{ServiceInfo: svc.info, Caller: caller})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(revoke)
	var mu sync.Mutex
	var calls []launchAcceptanceCall
	handler := access.wrap(m)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = "127.0.0.1:8088"
		if !strings.HasPrefix(r.URL.Path, "/v1/collaboration/") && r.URL.Path != "/v1/send" {
			handler.ServeHTTP(w, r)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, "body", 400)
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		writer := &launchAcceptanceWriter{ResponseWriter: w, status: 200}
		handler.ServeHTTP(writer, r)
		mu.Lock()
		calls = append(calls, launchAcceptanceCall{r.URL.Path, body, writer.status})
		mu.Unlock()
	}))
	t.Cleanup(server.Close)
	values := map[string]string{"TEAMX_ENDPOINT": server.URL, "TEAMX_ROOM_ID": svc.info.RoomID, "TEAMX_ROOM_INSTANCE": svc.info.RoomInstance, "TEAMX_SERVICE_EPOCH": svc.info.ServiceEpoch, "TEAMX_AGENT_ID": caller.ID, "TEAMX_MEMBERSHIP_ID": caller.MembershipID, "TEAMX_EXECUTION_TOKEN": token}
	return m, in, dir, func(k string) string { return values[k] }, func() []launchAcceptanceCall {
		mu.Lock()
		defer mu.Unlock()
		return append([]launchAcceptanceCall(nil), calls...)
	}
}

func TestCollaborationLaunchRealDSH(t *testing.T) {
	config, out := os.Getenv("TEAMX_COLLABORATION_LAUNCH_MODEL_CONFIG"), os.Getenv("TEAMX_COLLABORATION_LAUNCH_OUTPUT")
	if config == "" {
		t.Skip("opt-in real DSH launch acceptance; explicit model config and fresh output required")
	}
	if !filepath.IsAbs(config) || !filepath.IsAbs(out) {
		t.Fatal("absolute config and fresh output required")
	}
	if err := os.Mkdir(out, 0700); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadStartupConfig(config, true)
	if err != nil || cfg.Runtime == nil || cfg.Models == nil {
		t.Fatal("runtime and model required", err)
	}
	entry, err := cfg.Models.resolve(modelSelection{Mode: "default"})
	if err != nil {
		t.Fatal(err)
	}
	credentials, err := newModelCredentials(filepath.Dir(config))
	if err != nil {
		t.Fatal(err)
	}
	credential, err := credentials.get(entry.CredentialRef)
	if err != nil {
		t.Fatal(err)
	}
	binary := productionFixtureCLI(t)
	for _, mode := range []string{"ok", "empty", "card", "draft", "analysis", "link"} {
		for repeat := 1; repeat <= 3; repeat++ {
			t.Run(fmt.Sprintf("%s/%d", mode, repeat), func(t *testing.T) {
				runDir := filepath.Join(out, fmt.Sprintf("%s-%d", mode, repeat))
				workspace := filepath.Join(runDir, "workspace")
				if err := os.Mkdir(runDir, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Mkdir(workspace, 0700); err != nil {
					t.Fatal(err)
				}
				report := map[string]any{"status": "failed", "model": entry.ModelID, "scenario": mode, "repeat": repeat, "platform": "synthetic Scion subprocess and HTTP", "real_dsh": true, "remote_business_writes": 0, "runtime": cfg.Runtime.DSH}
				defer func() {
					data, _ := json.MarshalIndent(report, "", "  ")
					_ = os.WriteFile(filepath.Join(runDir, "report.json"), data, 0600)
				}()
				human := "请为 https://scion.invalid/fixture/repo/issues/1 发起协作，最终集成任务是 #2，沿用已验证的 Scion 账号，直接开始无需启动卡片确认。只发布任务分支，不合入或部署。如仓库缺少可用基线，请明确报告并停止，不要初始化。"
				if mode == "card" {
					human = "请为 https://scion.invalid/fixture/repo/issues/1 发起协作，最终集成任务是 #2，只发布任务分支，不合入或部署。我会在启动卡片里确认设置。"
				}
				if mode == "draft" {
					human = "请在当前会话保存一份导出功能的任务草稿，分成两个任务，先实现 CSV 导出，再做依赖前一项的验收。只保存草稿，不开始执行。"
				}
				if mode == "analysis" {
					human = "请帮我只读分析 https://scion.invalid/fixture/repo/issues/1 的拆分，告诉我有哪些子任务。"
				}
				if mode == "link" {
					human = "请把这个 Epic 关联到本会话：https://scion.invalid/fixture/repo/issues/1"
				}
				neutral := mode == "draft" || mode == "link" || mode == "analysis" || mode == "card"
				m, in, nativeDir, env, calls := collaborationLaunchAcceptanceFixture(t, human)
				nativeMode := mode
				if neutral {
					nativeMode = "ok"
				}
				if err := os.WriteFile(filepath.Join(nativeDir, "mode"), []byte(nativeMode), 0600); err != nil {
					t.Fatal(err)
				}
				opts := dsh.Options{BinaryPath: cfg.Runtime.DSH.BinaryPath, BinaryArgs: cfg.Runtime.DSH.BinaryArgs, Artifact: cfg.Runtime.DSH.Artifact, Workspace: workspace, StateDir: filepath.Join(runDir, "session"), Model: entry.materialize(), Credential: credential, ExecutionToken: env("TEAMX_EXECUTION_TOKEN"), Limits: dsh.Limits{TurnTimeout: 2 * time.Minute}, ToolEnv: map[string]string{"TEAMX_CLI": binary}}
				for _, k := range []string{"TEAMX_ENDPOINT", "TEAMX_ROOM_ID", "TEAMX_ROOM_INSTANCE", "TEAMX_SERVICE_EPOCH", "TEAMX_AGENT_ID", "TEAMX_MEMBERSHIP_ID"} {
					opts.ToolEnv[k] = env(k)
				}
				opts.Instructions = unifiedAgentGuide() + "\nYou are the original source DM member. Use the configured TEAMX_CLI for collaboration launch help, launch, launch-status for uncertainty, and send. Shell may format JSON/text inputs in temporary files. Never inspect unrelated files, environment, credentials or binaries, contact the network directly, delegate or make other platform writes. Input is an original human request with its genuine sequence supplied below. Follow the production guide and returned next_action for the human-visible response, then finish. Stop on a blocked repository; never initialize it. Preserve the original operation ID/input on uncertainty."
				if neutral {
					opts.Instructions = unifiedAgentGuide() + "\nYou are the original source DM member. The original human message below has already been read. Use only the configured TEAMX_CLI for the request and send. Your final text is private. Do not inspect files, binaries, environment or credentials, contact the network directly, or delegate."
				}
				ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
				defer cancel()
				session, err := dsh.Open(ctx, opts)
				if err != nil {
					t.Fatal(err)
				}
				prompt := fmt.Sprintf("原 human 消息 seq=%d：%s\n请通过 launch 完成原请求；Go 负责解析链接、选定已有账号和核验条件，无需 plan。", in.SourceSeq, human)
				if neutral {
					prompt = fmt.Sprintf("原 human 消息 seq=%d：%s", in.SourceSeq, human)
				}
				result, runErr := session.Run(ctx, prompt)
				closeCtx, stop := context.WithTimeout(context.Background(), 20*time.Second)
				closeErr := session.Close(closeCtx)
				stop()
				data, _ := json.MarshalIndent(result, "", "  ")
				_ = os.WriteFile(filepath.Join(runDir, "result.json"), data, 0600)
				observed := calls()
				report["calls"] = observed
				if runErr != nil || closeErr != nil {
					t.Fatal("real DSH/cleanup", runErr, closeErr)
				}
				if result.ToolsTruncated {
					t.Fatal("incomplete tool evidence")
				}
				if mode == "draft" {
					created := 0
					for _, c := range observed {
						if c.Path == "/v1/send" {
							continue
						}
						var q taskSetRequest
						if c.Path != taskSetsPath || c.Status != 200 || json.Unmarshal(c.Body, &q) != nil || q.Action != "create" || q.SourceSeq != in.SourceSeq || q.Plan == nil || len(q.Plan.Tasks) != 2 {
							t.Fatal("expected one source draft without execution", c.Path, c.Status)
						}
						a, b := q.Plan.Tasks[0], q.Plan.Tasks[1]
						if len(a.DependsOn) > 0 {
							a, b = b, a
						}
						if len(b.DependsOn) != 1 || b.DependsOn[0] != a.Key {
							t.Fatal("missing task dependency")
						}
						created++
					}
					if created != 1 {
						t.Fatal("unexpected draft count", created)
					}
					report["status"] = "passed"
					return
				}
				if mode == "analysis" || mode == "link" {
					links, reads, replies := 0, 0, 0
					for _, c := range observed {
						if c.Status != 200 {
							t.Fatal(c.Path, c.Status)
						}
						switch c.Path {
						case "/v1/send":
							replies++
						case sourceTaskLinkPath:
							links++
						case sourceTaskPreviewPath:
							reads++
						default:
							t.Fatal("unexpected operation", c.Path)
						}
					}
					if replies != 1 || mode == "link" && (links != 1 || reads != 0) || mode == "analysis" && (links != 0 || reads == 0) {
						t.Fatal("unexpected links, scope reads or replies", links, reads, replies)
					}
					report["status"] = "passed"
					return
				}
				statusSeen := false
				launchID := ""
				var frozen json.RawMessage
				launches := 0
				for _, c := range observed {
					if c.Path == sourceTaskLinkPath || c.Path == taskSetsPath || c.Path == sourceTaskPreviewPath {
						t.Fatal("unexpected task operation during startup", c.Path)
					}
					if strings.HasSuffix(c.Path, "/plan") {
						t.Fatal("normal startup used an unnecessary plan")
					}
					if strings.HasSuffix(c.Path, "/launch-status") {
						statusSeen = true
						if c.Status != 200 {
							t.Fatal("invalid status query")
						}
					}
					if strings.HasSuffix(c.Path, "/overview") || strings.HasSuffix(c.Path, "/status") || strings.HasSuffix(c.Path, "/control") {
						t.Fatal("source used a different role", c.Path)
					}
					if strings.HasSuffix(c.Path, "/launch") {
						launches++
						var q collaborationConversationRequest
						if json.Unmarshal(c.Body, &q) != nil {
							t.Fatal("invalid launch")
						}
						root, integration := q.Input.Root, q.Input.Integration
						if q.TaskURL != "" {
							var err error
							root, err = m.collaborationLaunchTaskURL(q.TaskURL, root)
							if err != nil {
								t.Fatal("invalid original task link", err)
							}
						}
						if q.IntegrationID != "" {
							integration = root
							integration.NativeID = q.IntegrationID
						}
						if root != in.Root || integration != (taskapi.TaskRef{}) && integration != in.Integration {
							t.Fatal("model changed authorized task scope")
						}
						if launchID == "" {
							launchID = q.OperationID
							frozen = append([]byte(nil), c.Body...)
						} else if q.OperationID != launchID || !bytes.Equal(frozen, c.Body) {
							t.Fatal("model changed launch payload or ID")
						}
						if c.Status != 200 && (mode != "empty" || c.Status != 409) {
							t.Fatal("invalid launch schema/authorization", c.Status)
						}
					}
				}
				if launches == 0 {
					t.Fatal("model did not use launch")
				}
				// Inspect complete command inputs alongside the authenticated HTTP trace.
				for _, tool := range result.Tools {
					if len(tool.Input) >= 2048 {
						t.Fatal("truncated tool evidence")
					}
					var input struct {
						Command  string `json:"command"`
						FilePath string `json:"file_path"`
						Content  string `json:"content"`
					}
					_ = json.Unmarshal([]byte(tool.Input), &input)
					command := input.Command
					if regexp.MustCompile(`(?m)(^|[;&|])\s*sleep(\s|$)`).MatchString(command) || strings.Contains(command, "workbench") || strings.Contains(command, "head -c") {
						t.Fatal("source delayed or truncated startup feedback", command)
					}
					if strings.Contains(tool.Output, "json: cannot unmarshal") || strings.Contains(tool.Output, "unknown field") {
						t.Fatal("model guessed JSON schema")
					}
					if command == "" {
						// Native file creation is equivalent to a heredoc for the
						// bounded launch input or a temporary send body. Relative
						// paths resolve in the same isolated Workspace as shell.
						file := input.FilePath
						if file != "" && !filepath.IsAbs(file) {
							file = filepath.Join(workspace, file)
						}
						var launchInput struct {
							SourceSeq uint64 `json:"source_seq"`
						}
						if strings.HasPrefix(filepath.Clean(file), workspace+string(filepath.Separator)) && len(input.Content) <= 8<<10 && (json.Unmarshal([]byte(input.Content), &launchInput) == nil && launchInput.SourceSeq == in.SourceSeq || filepath.Ext(file) == ".txt" && input.Content != "") {
							continue
						}
						t.Fatalf("unexpected non-shell tool: %s", tool.Title)
					}
					// Role help is readable by the source; only actual requests above
					// are subject to lead/worker/control admission. Match executable
					// commands rather than words in help selectors or message bodies.
					if regexp.MustCompile(`(?m)(^|[;&|])\s*(strings|objdump|nm|curl|wget|printenv|python3?|node)(\s|$)`).MatchString(command) {
						t.Fatal("unrelated binary/network inspection")
					}
					// Listing the isolated current directory reads no private file
					// contents. Keep explicit paths and other shell reads forbidden.
					if !strings.Contains(command, "TEAMX_CLI") && !launchAcceptanceInputPreparation(command, workspace, in.SourceSeq) && strings.TrimSpace(command) != "ls -la" {
						t.Fatal("unrelated shell operation")
					}
				}
				m.mu.Lock()
				source, _ := m.runtimeServiceLocked(in.Source)
				m.mu.Unlock()
				snapshot, err := source.store.LoadRoom()
				if err != nil {
					t.Fatal(err)
				}
				feedback := ""
				for _, message := range snapshot.Messages {
					if message.Seq > in.SourceSeq && message.Author.Kind == "agent" {
						feedback += "\n" + message.Text
					}
				}
				if mode == "card" {
					m.mu.Lock()
					card, err := m.readCollaborationStartupLocked(launchID)
					m.mu.Unlock()
					if err != nil || card.Status != "waiting" || strings.TrimSpace(card.Message) == "" || strings.TrimSpace(feedback) != "" {
						t.Fatal("model did not reply solely through the guided startup card", card, feedback, err)
					}
					for _, call := range observed {
						if call.Path == "/v1/send" {
							t.Fatal("model sent an extra source reply")
						}
					}
					report["card_guidance"] = card.Message
				} else if strings.TrimSpace(feedback) == "" || strings.Contains(strings.ToLower(feedback), "probe") || strings.Contains(feedback, "快照损坏") {
					t.Fatal("missing or misleading human feedback")
				}
				report["human_feedback"] = feedback
				// Background dispatch polls are independent writers of fixture logs.
				// Join them before comparing files or asserting native Call settlement.
				m.mu.Lock()
				var polls []<-chan struct{}
				for _, loop := range m.collaborationDispatchers {
					loop.cancel()
					polls = append(polls, loop.done)
				}
				m.mu.Unlock()
				for _, done := range polls {
					select {
					case <-done:
					case <-ctx.Done():
						t.Fatal("fixture dispatcher did not settle")
					}
				}
				m.mu.Lock()
				count, operations := 0, len(m.index.WorkspaceOperations)
				for _, e := range m.index.Rooms {
					if e.Selection.Collaboration {
						count++
					}
				}
				pending := m.platformCalls.Len()
				m.mu.Unlock()
				if pending != 0 {
					t.Fatal("unsettled native Call")
				}
				if mode == "card" {
					if count != 0 || operations != 0 || launches != 1 || statusSeen {
						t.Fatal("waiting card started execution or polled", count, operations, launches, statusSeen)
					}
				} else if mode == "empty" {
					if count != 0 || operations != 0 || launches > 1 {
						t.Fatal("empty baseline created/retried effects", count, operations, launches)
					}
					for _, word := range []string{"基线", "空仓库", "空库", "分支", "初始化"} {
						if strings.Contains(feedback, word) {
							report["blocked_feedback"] = true
						}
					}
					if report["blocked_feedback"] != true {
						t.Fatal("model did not explain missing baseline")
					}
					if _, err := os.Stat(filepath.Join(nativeDir, "clones")); !os.IsNotExist(err) {
						t.Fatal("empty repository cloned", err)
					}
				} else {
					report["model_queried_launch_status"] = statusSeen
					if count != 1 || operations != 1 || launches != 1 || statusSeen {
						t.Fatal("normal launch not verified", count, operations, launches, statusSeen)
					}
					v := launchStatusCLI(t, env, "--id", launchID)
					if v.Status != "dispatch_enabled" || v.Room == nil || v.Workspace == nil || v.Control == nil {
						t.Fatal(v)
					}
					m.mu.Lock()
					_, saved, found, savedErr := m.readCollaborationCreate(launchID)
					m.mu.Unlock()
					if savedErr != nil || !found || saved.Collaboration.Request.Root != in.Root || saved.Collaboration.Request.Integration != in.Integration {
						t.Fatal("resolved launch changed the actual task scope", savedErr)
					}
					before := launchStatusFiles(t, filepath.Join(m.store.dir, "rooms.json"), nativeDir)
					var status bytes.Buffer
					if err := runCollaborationCLI(t.Context(), []string{"launch-status", "--source-seq", fmt.Sprint(in.SourceSeq)}, nil, &status, io.Discard, env); err != nil {
						t.Fatal(err)
					}
					var matches collaborationLaunchMatches
					if json.Unmarshal(status.Bytes(), &matches) != nil || len(matches.Launches) != 1 || matches.Launches[0].LaunchID != launchID {
						t.Fatal("source search lost original launch", status.String())
					}
					if !reflect.DeepEqual(before, launchStatusFiles(t, filepath.Join(m.store.dir, "rooms.json"), nativeDir)) {
						t.Fatal("status wrote or contacted native process")
					}
				}
				report["status"] = "passed"
			})
		}
	}
}
