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
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/platform/gitlab"
	"github.com/go-aie/teamx/internal/platform/lark"
)

// Compare the old edit and selection convenience with the same model and
// independent initial states. Human confirmation is supplied by the driver;
// browser selection and platform reception have separate acceptance evidence.
func TestPlatformConfigurationSelectionRealDSH(t *testing.T) {
	config, out := os.Getenv("TEAMX_CONFIGURATION_SELECTION_MODEL_CONFIG"), os.Getenv("TEAMX_CONFIGURATION_SELECTION_OUTPUT")
	if config == "" {
		t.Skip("explicit model configuration and fresh output required")
	}
	if !filepath.IsAbs(config) || !filepath.IsAbs(out) {
		t.Fatal("absolute config and fresh output required")
	}
	if err := os.Mkdir(out, 0700); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadStartupConfig(config, true)
	if err != nil || cfg.Runtime == nil || cfg.Models == nil {
		t.Fatal("runtime and models required", err)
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
	for _, provider := range []string{"lark", "gitlab"} {
		for _, path := range []string{"legacy", "short"} {
			for repeat := 1; repeat <= 3; repeat++ {
				t.Run(fmt.Sprintf("%s/%s/%d", provider, path, repeat), func(t *testing.T) {
					runDir := filepath.Join(out, provider, path, fmt.Sprint(repeat))
					if err := os.MkdirAll(runDir, 0700); err != nil {
						t.Fatal(err)
					}
					report := map[string]any{"status": "failed", "model": entry.ModelID, "provider": provider, "path": path, "real_dsh": true, "platform": "synthetic", "remote_business_writes": 0}
					defer func() {
						data, _ := json.MarshalIndent(report, "", "  ")
						_ = os.WriteFile(filepath.Join(runDir, "report.json"), data, 0600)
					}()
					var m *roomManager
					var svc *service
					var req platformMemberRequest
					var pick platformSelectionRequest
					human := "添加我已确认选择的飞书群接收通知，保留其他会话及原消息模式，不启用工具。"
					if provider == "lark" {
						h, member := platformMemberHarness(t)
						m, svc, req = h.m, h.svc, member
					} else {
						m, svc, _, req, pick = gitlabProjectSelectionFixture(t)
						_, err := m.configureGitLabNotifications(t.Context(), req.RoomIdentity, 0, gitlab.NotificationConfig{PlatformID: req.Input.PlatformID, Target: platformMemberTarget(req.member()), IntervalSeconds: 61, BackfillStart: time.Now().Add(-time.Hour).UTC().Truncate(time.Second), Events: gitlab.EventSettings{Project: "team/project"}})
						if err != nil {
							t.Fatal("seed paused sources", err)
						}
						human = "启用我已确认选择的 GitLab 项目活动通知，Todos 继续暂停，不启用工具。"
					}
					posted, err := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: svc.info.RoomIdentity, Caller: humanCaller, ClientMessageID: "c4-human", Text: human})
					if err != nil {
						t.Fatal(err)
					}
					req.SourceSeq = posted.Seq
					var selected platformSelectionView
					if provider == "lark" {
						selected = larkConfirmedSelection(t, m, req, "")
					} else {
						pick.SourceSeq = posted.Seq
						selected = chooseGitLabProject(t, m, pick)
					}
					access, _, _ := accessFixture(t)
					m.config.access = access
					token, revoke, err := access.issueExecution(executionBinding{ServiceInfo: svc.info, Caller: req.Caller})
					if err != nil {
						t.Fatal(err)
					}
					defer revoke()
					var mu sync.Mutex
					var calls []launchAcceptanceCall
					handler := access.wrap(m)
					server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
						r.Host = "127.0.0.1:8088"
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
					defer func() { mu.Lock(); defer mu.Unlock(); report["calls"] = calls }()
					opts := dsh.Options{BinaryPath: cfg.Runtime.DSH.BinaryPath, BinaryArgs: cfg.Runtime.DSH.BinaryArgs, Artifact: cfg.Runtime.DSH.Artifact, Workspace: runDir, StateDir: filepath.Join(runDir, "session"), Model: entry.materialize(), Credential: credential, ExecutionToken: token, Limits: dsh.Limits{TurnTimeout: 2 * time.Minute}, ToolEnv: map[string]string{"TEAMX_CLI": binary, "TEAMX_ENDPOINT": server.URL, "TEAMX_ROOM_ID": svc.info.RoomID, "TEAMX_ROOM_INSTANCE": svc.info.RoomInstance, "TEAMX_SERVICE_EPOCH": svc.info.ServiceEpoch, "TEAMX_AGENT_ID": req.Caller.ID, "TEAMX_MEMBERSHIP_ID": req.Caller.MembershipID}}
					opts.Instructions = unifiedAgentGuide() + "\nThe driver supplies the complete original human request and confirmed card reference. There is no input bridge: do not call inbox or inspect Session files. Read the actual provider configuration guidance first. Only use $TEAMX_CLI for help, platforms skill/list/member/selection and send. DSH spill files may be read to recover command output. Do not inspect other files, environment or binaries, use native tools/network, delegate or create rules. Finish the authorized notification edit, query its original receipt, acknowledge the handled selection and send its actual result. Do not configure tools or Workspace."
					instruction := "本例验证新选择薄入口，请按实际帮助使用它，不要手工抄写卡片群／项目／账号。"
					if path == "legacy" {
						instruction = "本例验证原完整编辑入口，请根据原选择结果使用完整通知编辑命令；不要使用任何 from-selection 参数。本轮完整编辑预分配的稳定 operation ID 为 " + req.OperationID + "；ID 不代表授权，仍需原来源及准确观察。"
					}
					prompt := fmt.Sprintf("原 human 消息 seq=%d：%s\nprovider=%s。人类已确认 platforms/selection/%s，result_version=%d。%s\n先读 platforms skill --provider %s --topic configuration；本轮输入已完整提供，无需读取 Inbox。", posted.Seq, human, provider, selected.ID, selected.ResultVersion, instruction, provider)
					ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
					defer cancel()
					session, err := dsh.Open(ctx, opts)
					if err != nil {
						t.Fatal(err)
					}
					result, runErr := session.Run(ctx, prompt)
					closeCtx, stop := context.WithTimeout(context.Background(), 20*time.Second)
					closeErr := session.Close(closeCtx)
					stop()
					data, _ := json.MarshalIndent(result, "", "  ")
					_ = os.WriteFile(filepath.Join(runDir, "turn.json"), data, 0600)
					if runErr != nil || closeErr != nil || result.ToolsTruncated {
						t.Fatal("model/cleanup/evidence", runErr, closeErr)
					}
					usedShort := false
					for _, tool := range result.Tools {
						var input struct {
							Command  string `json:"command"`
							FilePath string `json:"file_path"`
						}
						_ = json.Unmarshal([]byte(tool.Input), &input)
						if tool.Title == "read" && strings.HasPrefix(filepath.Clean(input.FilePath), filepath.Join(os.TempDir(), "dsh-spill-")) && strings.HasSuffix(input.FilePath, ".txt") {
							continue
						}
						if strings.TrimSpace(input.Command) == "python3 -c 'import uuid;print(uuid.uuid4().hex)'" {
							continue
						}
						if !strings.Contains(input.Command, "$TEAMX_CLI") || strings.Contains(tool.Output, "flag provided but not defined") || strings.Contains(tool.Output, "invalid value") || strings.Contains(tool.Output, "unknown field") || strings.Contains(tool.Output, "invalid_combination:") || strings.Contains(tool.Output, "missing_field:") || strings.Contains(tool.Output, "[exit code: 1]") && !strings.Contains(tool.Output, "operation_not_found:") && !strings.Contains(tool.Output, "flag: help requested") {
							t.Fatal("unexpected tool or parameter trial", tool.Title)
						}
						usedShort = usedShort || strings.Contains(input.Command, "--"+provider+"-from-selection")
					}
					if usedShort != (path == "short") {
						t.Fatal("wrong comparison path")
					}
					counts := map[string]int{}
					var operation platformMemberOperation
					mu.Lock()
					observed := append([]launchAcceptanceCall(nil), calls...)
					mu.Unlock()
					for _, call := range observed {
						counts[call.Path]++
						if call.Status >= 400 && !(call.Status == 404 && call.Path == "/v1/platforms/member/status") {
							t.Fatal("failed model request", call.Path, call.Status)
						}
						if call.Path == "/v1/platforms/member/notifications" {
							var applied platformMemberRequest
							if json.Unmarshal(call.Body, &applied) != nil || applied.SourceSeq != posted.Seq || applied.Input.PlatformID != req.Input.PlatformID {
								t.Fatal("wrong source or account")
							}
							operation = gitlabMemberApply(t, m, "notifications", applied)
						}
					}
					if counts["/v1/platforms/member/notifications"] != 1 || counts["/v1/platforms/member/tool"] != 0 || operation.Status != "completed" {
						t.Fatal("unexpected writes", counts)
					}
					state := gitlabMemberGet(t, m, req)
					if provider == "lark" {
						m.mu.Lock()
						current, currentErr := m.notifications.CurrentLocked(req.RoomIdentity, lark.MessagesSourceID, req.Input.PlatformID, platformMemberTarget(req.member()))
						m.mu.Unlock()
						if currentErr != nil || current == nil {
							t.Fatal("missing saved group state", currentErr)
						}
						saved := current.(lark.State).Config
						if !saved.Enabled || len(saved.Groups.ChatIDs) != 1 || saved.Groups.ChatIDs[0] != "oc_group_two" {
							t.Fatal("wrong saved group state", saved)
						}
					} else if state.GitLab == nil || !state.GitLab.Config.Events.Enabled || state.GitLab.Config.Events.Project != "team/project" || state.GitLab.Config.Todos.Enabled {
						t.Fatal("wrong saved GitLab sources", state.GitLab)
					}
					query := platformSelectionRequest{ServiceInfo: svc.info, Caller: req.Caller, OperationID: selected.ID}
					final := selectionCall(t, m, "status", query, false)
					if final.Continuation.HandledVersion != selected.ResultVersion {
						t.Fatal("unhandled selection")
					}
					snapshot, err := svc.store.LoadRoom()
					if err != nil || len(snapshot.Messages) == 0 || snapshot.Messages[len(snapshot.Messages)-1].Author.Kind != "agent" {
						t.Fatal("missing published outcome", err)
					}
					report["status"], report["request_counts"], report["receipt"], report["settings"], report["feedback"] = "passed", counts, operation, state, snapshot.Messages[len(snapshot.Messages)-1].Text
				})
			}
		}
	}
}
