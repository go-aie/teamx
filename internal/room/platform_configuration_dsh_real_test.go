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
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/actorx"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/platform/scion"
)

// Real DSH with synthetic Scion facts and isolated durable configuration owners.
// The harness acts as the human submitting the card, then supplies its result
// reference to a fresh continuation Session. It does not test scheduler wake-up.
func TestPlatformConfigurationScionRealDSH(t *testing.T) {
	config, out := os.Getenv("TEAMX_PLATFORM_CONFIGURATION_MODEL_CONFIG"), os.Getenv("TEAMX_PLATFORM_CONFIGURATION_OUTPUT")
	if config == "" {
		t.Skip("opt-in real DSH; explicit model config and fresh output required")
	}
	if !filepath.IsAbs(config) || !filepath.IsAbs(out) {
		t.Fatal("absolute model config and fresh output required")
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
	for repeat := 1; repeat <= 3; repeat++ {
		t.Run(fmt.Sprint(repeat), func(t *testing.T) {
			runDir := filepath.Join(out, fmt.Sprint(repeat))
			if err := os.Mkdir(runDir, 0700); err != nil {
				t.Fatal(err)
			}
			report := map[string]any{"status": "failed", "model": entry.ModelID, "repeat": repeat, "real_dsh": true, "platform": "synthetic Scion subprocess", "remote_business_writes": 0, "notification_path": "scion-from-selection"}
			defer func() {
				data, _ := json.MarshalIndent(report, "", "  ")
				_ = os.WriteFile(filepath.Join(runDir, "report.json"), data, 0600)
			}()
			m, _, pick, _, nativeDir := scionRepositorySelectionFixture(t)
			releaseTurn := make(chan struct{})
			var releaseOnce sync.Once
			release := func() { releaseOnce.Do(func() { close(releaseTurn) }) }
			defer func() { _ = m.close(); release() }()
			svc := enableScionNotificationWorkspaceFixture(t, m, nativeDir, func(dir, roomID string, config serviceConfig) (*service, error) {
				return startService(dir, roomID, config, func(s *service, state RoomSnapshot) error {
					if err := s.loadMembers(state); err != nil {
						return err
					}
					s.memberFactory = func(id MemberIdentity, runner RunnerConfig, restored *AgentSnapshot) actorx.Actor {
						member := s.newMember(id, runner, restored).(*MemberAgent)
						member.Backend = platformConfigurationHoldingBackend{releaseTurn}
						return member
					}
					return s.attachMembers(state)
				})
			})
			m.toolCatalog = nil
			human := "帮我接入 Scion，通知和工具都开启，从现在开始接收新 Issue。仓库请让我在卡片里选择，并提供同时设为工作仓库的选项。"
			posted, err := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: svc.info.RoomIdentity, Caller: humanCaller, ClientMessageID: "c2-human-request", Text: human})
			if err != nil {
				t.Fatal(err)
			}
			pick.ServiceInfo, pick.SourceSeq = svc.info, posted.Seq
			id := MemberIdentity{RoomIdentity: svc.info.RoomIdentity, AgentID: pick.Caller.ID, MembershipID: pick.Caller.MembershipID}
			activeCtx, stopActive := context.WithTimeout(t.Context(), 10*time.Second)
			defer stopActive()
			if _, err := svc.target(id.MembershipID).Call[MemberStatus](activeCtx, ControlMember{MemberIdentity: id, Action: "run", State: UnreadChanged{MemberIdentity: id}}); err != nil {
				t.Fatal(err)
			}
			waitMember(t, activeCtx, svc.target(id.MembershipID), id, func(status MemberStatus) bool { return status.Active })
			access, _, _ := accessFixture(t)
			m.config.access = access
			token, revoke, err := access.issueExecution(executionBinding{ServiceInfo: svc.info, Caller: pick.Caller})
			if err != nil {
				t.Fatal(err)
			}
			defer revoke()
			var mu sync.Mutex
			var calls []launchAcceptanceCall
			defer func() {
				mu.Lock()
				defer mu.Unlock()
				report["calls"] = append([]launchAcceptanceCall(nil), calls...)
				counts := map[string]int{}
				for _, call := range calls {
					counts[call.Path]++
				}
				report["request_counts"] = counts
			}()
			handler := access.wrap(m)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r.Host = "127.0.0.1:8088"
				if !strings.HasPrefix(r.URL.Path, "/v1/platforms/") {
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
			defer server.Close()
			opts := dsh.Options{BinaryPath: cfg.Runtime.DSH.BinaryPath, BinaryArgs: cfg.Runtime.DSH.BinaryArgs, Artifact: cfg.Runtime.DSH.Artifact, Workspace: runDir, Model: entry.materialize(), Credential: credential, ExecutionToken: token, Limits: dsh.Limits{TurnTimeout: 2 * time.Minute}, ToolEnv: map[string]string{"TEAMX_CLI": binary, "TEAMX_ENDPOINT": server.URL, "TEAMX_ROOM_ID": svc.info.RoomID, "TEAMX_ROOM_INSTANCE": svc.info.RoomInstance, "TEAMX_SERVICE_EPOCH": svc.info.ServiceEpoch, "TEAMX_AGENT_ID": pick.Caller.ID, "TEAMX_MEMBERSHIP_ID": pick.Caller.MembershipID}}
			opts.Instructions = unifiedAgentGuide() + "\nThe test driver supplies the complete original human input and later the exact selection result reference directly in the prompt. There is no input-reading bridge in this fixture: do not call inbox or inspect local Session state. Start by reading platforms skill --provider scion --topic configuration. Use only the configured TEAMX_CLI for platform help, skill, list, member, selection, tools list and send. This is a configuration request, not platform business work. You may read DSH spill files to recover complete command output; do not inspect unrelated files, environment, credentials or binaries, invoke native tools/network, delegate or create policy rules. The genuine human sequence is supplied below. Follow the actual help and provider guidance. End the first turn after confirming the requested repository card, without polling for clicks. On continuation finish the original requested settings from the actual saved human result and publish their actual outcomes with send. Workspace choice is human-only; report its independent state accurately."
			run := func(phase, prompt string) {
				t.Helper()
				opts.StateDir = filepath.Join(runDir, phase)
				ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
				defer cancel()
				session, err := dsh.Open(ctx, opts)
				if err != nil {
					t.Fatal(err)
				}
				result, runErr := session.Run(ctx, prompt+"\n本次输入已由驱动完整提供，不需要 inbox 读取或查找 source seq。只通过 $TEAMX_CLI 完成本轮平台配置；不要列目录、读写无关文件、探测环境或二进制；命令输出如溢出，可读取 DSH 给出的 spill 文件补齐指引。若需要操作 ID，可在 CLI 命令中生成一次合法随机 ID 并保留它。")
				closeCtx, stop := context.WithTimeout(context.Background(), 20*time.Second)
				closeErr := session.Close(closeCtx)
				stop()
				data, _ := json.MarshalIndent(result, "", "  ")
				_ = os.WriteFile(filepath.Join(runDir, phase+".json"), data, 0600)
				if runErr != nil || closeErr != nil || result.ToolsTruncated {
					t.Fatal("model/cleanup/evidence", runErr, closeErr)
				}
				usedSelectionCLI := false
				for _, tool := range result.Tools {
					var input struct {
						Command string `json:"command"`
					}
					_ = json.Unmarshal([]byte(tool.Input), &input)
					usedSelectionCLI = usedSelectionCLI || strings.Contains(input.Command, "--scion-from-selection")
					if input.Command == "" {
						var read struct {
							FilePath string `json:"file_path"`
						}
						_ = json.Unmarshal([]byte(tool.Input), &read)
						if tool.Title == "read" && strings.HasPrefix(filepath.Clean(read.FilePath), filepath.Join(os.TempDir(), "dsh-spill-")) && strings.HasSuffix(read.FilePath, ".txt") {
							continue
						}
						t.Fatal("unexpected tool command", tool.Title)
					}
					if regexp.MustCompile(`(?m)(^|[;&|])\s*(ls|find|env|printenv|strings|objdump|nm|curl|wget)(\s|$)`).MatchString(input.Command) {
						t.Fatal("unrelated workspace/environment/network inspection")
					}
					if strings.Contains(tool.Output, "flag provided but not defined") || strings.Contains(tool.Output, "invalid value") || strings.Contains(tool.Output, "unknown field") {
						t.Fatal("parameter trial", tool.Title)
					}
				}
				if phase == "continue" && !usedSelectionCLI {
					t.Fatal("model did not use the Scion selection CLI convenience")
				}
			}
			run("create", fmt.Sprintf("原 human 消息 seq=%d：%s\n请按照实际指引完成本轮可完成的工作。", posted.Seq, human))
			mu.Lock()
			first := append([]launchAcceptanceCall(nil), calls...)
			mu.Unlock()
			starts := 0
			for _, c := range first {
				if c.Path == "/v1/platforms/selection/start" {
					var q platformSelectionRequest
					if json.Unmarshal(c.Body, &q) != nil || q.Input == nil || q.Input.Kind != "repositories" || q.Input.Provider != "scion" || q.SourceSeq != posted.Seq {
						t.Fatal("wrong card")
					}
					pick = q
					starts++
				}
			}
			if starts != 1 {
				t.Fatal("expected one repository card", starts)
			}
			started := selectionCall(t, m, "status", selectionQuery(pick, false), false)
			if started.WorkspaceOffer == nil {
				t.Fatal("missing human Workspace choice")
			}
			q := selectionQuery(pick, true)
			q.Version = started.Version
			q.Draft = &platformSelectionDraft{Repository: selectionValue(&scion.RepositoryEvidence{Name: "Owner/repo", Created: 100}), Workspace: &notificationWorkspaceChoice{Enabled: true, Version: started.WorkspaceOffer.Version}}
			edited := selectionCall(t, m, "update", q, true)
			q.Version, q.Draft = edited.Version, nil
			done := selectionCall(t, m, "submit", q, true)
			if done.Status != "completed" || done.Workspace == nil || done.Workspace.Status != "waiting_notification" {
				t.Fatal(done)
			}
			run("continue", fmt.Sprintf("原 human 消息 seq=%d：%s\n人类已提交原选择；结果引用 platforms/selection/%s，result_version=%d。请查询原结果，完成原请求并报告真实结果。", posted.Seq, human, done.ID, done.ResultVersion))
			mu.Lock()
			observed := append([]launchAcceptanceCall(nil), calls...)
			mu.Unlock()
			report["calls"] = observed
			counts := map[string]int{}
			for _, c := range observed {
				counts[c.Path]++
				if c.Status >= 400 && !(c.Status == 404 && strings.HasSuffix(c.Path, "/status")) {
					t.Fatal("failed configuration call", c.Path, c.Status)
				}
			}
			report["request_counts"] = counts
			if counts["/v1/platforms/member/notifications"] != 1 || counts["/v1/platforms/member/tool"] != 1 {
				t.Fatal("unexpected write count", counts)
			}
			req := platformMemberRequest{ServiceInfo: svc.info, Caller: pick.Caller, Input: &platformMemberInput{PlatformID: pick.Input.PlatformID, PlatformVersion: pick.Input.PlatformVersion}}
			state := gitlabMemberGet(t, m, req)
			if state.Scion == nil || !state.Scion.Enabled || state.Scion.Repository != "Owner/repo" || !state.ToolEnabled {
				t.Fatal("actual settings differ", state)
			}
			final := selectionCall(t, m, "status", selectionQuery(pick, false), false)
			if final.Continuation.HandledVersion != done.ResultVersion {
				t.Fatal("unhandled result", final.Continuation)
			}
			// Workspace must remain pending until the active model turn settles.
			// Its subsequent initialization is covered by the separate owner tests.
			m.advanceNotificationWorkspaces(t.Context())
			m.mu.Lock()
			intent, intentErr := m.readNotificationWorkspaceIntentLocked(scion.WorkitemsSourceID, done.ID)
			link := m.notificationWorkspaceLinkLocked(intent)
			workspaceOperations := len(m.index.WorkspaceOperations)
			m.mu.Unlock()
			if intentErr != nil || link.Status != "pending" || intent.SubscriptionID != state.SubscriptionID || workspaceOperations != 0 {
				t.Fatal("Workspace did not preserve active-turn waiting", link, intentErr)
			}
			report["workspace"] = link
			snapshot, err := svc.store.LoadRoom()
			if err != nil {
				t.Fatal(err)
			}
			feedback := ""
			for _, message := range snapshot.Messages {
				if message.Seq > posted.Seq && message.Author.Kind == "agent" {
					feedback += "\n" + message.Text
				}
			}
			if strings.TrimSpace(feedback) == "" {
				t.Fatal("missing public outcome")
			}
			report["human_feedback"] = feedback
			report["state"], report["status"] = state, "passed"
		})
	}
}

// The separate real DSH drives the authenticated CLI. This synthetic member
// session holds the production active-turn gate until that DSH has settled.
type platformConfigurationHoldingBackend struct{ done <-chan struct{} }

func (b platformConfigurationHoldingBackend) OpenSession(context.Context, SessionOptions) (Session, error) {
	return b, nil
}
func (b platformConfigurationHoldingBackend) Run(ctx context.Context, _ UnreadChanged) error {
	select {
	case <-b.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (platformConfigurationHoldingBackend) Close(context.Context) error { return nil }
