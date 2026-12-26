//go:build e2e && (darwin || linux)

package room

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

type acceptanceModelCall struct {
	Path            string                        `json:"path"`
	Request         collaborationExecutionRequest `json:"request"`
	Status          int                           `json:"status"`
	Reason, Outcome string
}

type acceptanceObservedDSH struct {
	dshComponent
	observe func([]dsh.ContentBlock)
}

func (c acceptanceObservedDSH) RunPrompt(ctx context.Context, blocks []dsh.ContentBlock) (dsh.TurnResult, error) {
	c.observe(blocks)
	return c.dshComponent.RunPrompt(ctx, blocks)
}

// Actual Room lead MemberAgent/DSH, production CLI/authenticated HTTP and Runner.
// Only the task backend/worker are controlled. The model must execute the local
// fixture's exact-version check and author its own acceptance after a real error.
func TestCollaborationAcceptanceRealDSH(t *testing.T) {
	if os.Getenv("TEAMX_COLLABORATION_ACCEPTANCE_REAL") != "1" {
		t.Skip("explicit acceptance model opt-in, config and fresh private output required")
	}
	config, out := os.Getenv("TEAMX_COLLABORATION_ACCEPTANCE_CONFIG"), os.Getenv("TEAMX_COLLABORATION_ACCEPTANCE_OUTPUT")
	if !filepath.IsAbs(config) || !filepath.IsAbs(out) {
		t.Fatal("absolute config and fresh output required")
	}
	if err := os.Mkdir(out, 0700); err != nil {
		t.Fatal(err)
	}
	binary := productionFixtureCLI(t)
	binaryBytes, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"existing-missing", "normal", "reuse", "stale", "pending-native"} {
		t.Run(mode, func(t *testing.T) {
			dir := filepath.Join(out, mode)
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			profile := settingsRealProfile(t, config, dir)
			if profile.Model.MaxTokens == 0 || profile.Model.MaxTokens > 8192 {
				profile.Model.MaxTokens = 8192
			}
			report := map[string]any{"status": "failed", "scenario": mode, "real_model": profile.Model.ModelID, "real_lead_member_agent": true, "real_cli_http_runner": true, "real_scion": false, "remote_business_writes": 0, "cli_sha256": fmt.Sprintf("%x", sha256.Sum256(binaryBytes))}
			var mu sync.Mutex
			var calls []acceptanceModelCall
			var instructions []string
			var prompts [][]dsh.ContentBlock
			t.Cleanup(func() {
				mu.Lock()
				defer mu.Unlock()
				if t.Failed() {
					report["status"] = "failed"
				}
				report["calls"], report["instructions"], report["model_inputs"] = calls, instructions, prompts
				data, _ := json.MarshalIndent(report, "", "  ")
				_ = os.WriteFile(filepath.Join(dir, "report.json"), data, 0600)
			})
			m, room, req, _ := collaborationExecutionFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
				return collaborationConsumeInput(ctx, s, id)
			}, nil)
			c, _ := readManagedRoom(t, m, room)
			lead := c.Collaboration.Definition.Lead
			t.Cleanup(func() {
				if err := m.close(); err != nil {
					t.Error("settle evidence owner", err)
				}
				paths, err := filepath.Glob(filepath.Join(m.roomDir(room.RoomID), "agents", lead.MembershipID, "session.json.dsh*", "home", "sessions", "*", "*", "session.v4.jsonl.zstd"))
				if err != nil || len(paths) == 0 {
					t.Error("no retained actual model/tool input log", err)
					return
				}
				var combined []byte
				for i, path := range paths {
					raw, err := exec.Command("zstd", "-dc", path).Output()
					if err != nil {
						t.Error("native model log", err)
						return
					}
					combined = append(combined, raw...)
					compressed, err := os.ReadFile(path)
					if err != nil {
						t.Error(err)
						return
					}
					if err = os.WriteFile(filepath.Join(dir, fmt.Sprintf("native-session-%d.jsonl.zstd", i+1)), compressed, 0600); err != nil {
						t.Error(err)
						return
					}
				}
				report["native_sessions"] = len(paths)
				report["native_log_sha256"] = fmt.Sprintf("%x", sha256.Sum256(combined))
				if mode != "normal" && mode != "reuse" {
					want := map[string]string{"existing-missing": collaboration.ReasonAcceptanceMissing, "stale": collaboration.ReasonAcceptanceStale, "pending-native": collaboration.ReasonNativeUnknown}[mode]
					seen := false
					for _, line := range bytes.Split(combined, []byte("\n")) {
						var row struct {
							Type string
							Data struct {
								Message struct{ Content json.RawMessage }
							}
						}
						if json.Unmarshal(line, &row) == nil && row.Type == "tool/result" && bytes.Contains(row.Data.Message.Content, []byte(want)) {
							seen = true
						}
					}
					if !seen {
						t.Error("actual model tool results did not contain diagnostic", want)
					}
					report["diagnostic_in_model_tool_result"] = seen
				}
			})
			frozenBefore, err := os.ReadFile(filepath.Join(m.roomDir(room.RoomID), "room-config.json"))
			if err != nil {
				t.Fatal(err)
			}
			handler := m.config.access.wrap(m)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r.Host = "127.0.0.1:8088"
				if !strings.HasPrefix(r.URL.Path, "/v1/collaboration/") {
					handler.ServeHTTP(w, r)
					return
				}
				body, _ := io.ReadAll(r.Body)
				r.Body = io.NopCloser(bytes.NewReader(body))
				var q collaborationExecutionRequest
				_ = json.Unmarshal(body, &q)
				recorder := httptest.NewRecorder()
				handler.ServeHTTP(recorder, r)
				var failure apiError
				if recorder.Code >= 400 {
					_ = json.Unmarshal(recorder.Body.Bytes(), &failure)
				}
				mu.Lock()
				calls = append(calls, acceptanceModelCall{r.URL.Path, q, recorder.Code, failure.Reason, failure.Outcome})
				mu.Unlock()
				for key, values := range recorder.Header() {
					for _, value := range values {
						w.Header().Add(key, value)
					}
				}
				w.WriteHeader(recorder.Code)
				_, _ = w.Write(recorder.Body.Bytes())
			}))
			defer server.Close()
			m.factory = func(path, id string, cfg serviceConfig) (*service, error) {
				cfg.endpoint, cfg.cliPath, cfg.environment = server.URL, binary, os.Environ()
				cfg.maxTurns, cfg.dshTurnTimeout = 6, 2*time.Minute
				return controlledActivationFactory(func(id MemberIdentity, ctx context.Context) error {
					m.mu.Lock()
					svc, _ := m.runtimeServiceLocked(id.RoomIdentity)
					m.mu.Unlock()
					return collaborationConsumeInput(ctx, svc, id)
				}, nil, func(member *MemberAgent, b *dshBackend) {
					if member.Options.MemberIdentity != lead {
						return
					}
					frozenRole := b.profile.Instructions
					b.profile = profile
					b.profile.Instructions = frozenRole
					b.open = func(ctx context.Context, opts dsh.Options) (dshComponent, error) {
						// Simulate an already-open preceding Session with only this
						// phase's new common paragraph absent. Never rewrite its role.
						if mode == "existing-missing" {
							for _, p := range strings.Split(collaborationAgentGuide, "\n\n") {
								if strings.HasPrefix(p, "For technical acceptance, read") {
									opts.Instructions = strings.Replace(opts.Instructions, p, "", 1)
								}
							}
						}
						mu.Lock()
						instructions = append(instructions, opts.Instructions)
						mu.Unlock()
						component, err := dsh.Open(ctx, opts)
						if err != nil {
							return nil, err
						}
						return acceptanceObservedDSH{component, func(blocks []dsh.ContentBlock) { mu.Lock(); prompts = append(prompts, blocks); mu.Unlock() }}, nil
					}
				})(path, id, cfg)
			}
			collaborationExecutionOperation(t, m, "start", req)
			waitCollaborationExecution(t, m, req, "needs_attention")
			m.mu.Lock()
			svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
			m.mu.Unlock()
			ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
			defer cancel()
			if mode == "existing-missing" {
				managedPost(t, m, svc, "隔离验收准备中：请正式读取本轮输入，只发送 READY。本回合不要操作任务，等待下一条明确验收请求。")
				if _, err := svc.control(ctx, apiRequest{AgentID: lead.AgentID, MembershipID: lead.MembershipID}, "enable"); err != nil {
					t.Fatal(err)
				}
				waitMember(t, ctx, svc.target(lead.MembershipID), lead, func(s MemberStatus) bool {
					return !s.Active && s.Agent != nil && s.Agent.TurnNumber >= 1 && s.Agent.Turn != nil && s.Agent.Turn.Status == "completed"
				})
			}
			delivery := req
			d := collaborationTestDelivery()
			d.Changes = []string{"sum.cjs"}
			d.VerificationRefs = []string{"Author fixture report only; lead must run verify.cjs on the exact commit"}
			delivery.OperationID, delivery.Delivery = "model-fixture-delivery", &d
			v := collaborationExecutionOperation(t, m, "delivery", delivery)
			oldAcceptance := ""
			if mode == "reuse" {
				seed := req
				seed.OperationID = "already-verified-finish"
				collaborationTestAccept(t, m, seed)
			}
			if mode == "stale" {
				seed := req
				seed.OperationID = "stale-original-finish"
				seed = collaborationTestAccept(t, m, seed)
				oldAcceptance = seed.AcceptanceID
				q := req
				q.OperationID = "admit-fixture-verification"
				q.ExpectedRevision = svc.collaborationExecution(req.AssignmentID).Snapshot().Revision
				q.Technical = &collaboration.TechnicalInput{DeliveryID: v.DeliveryID, AcceptanceID: oldAcceptance, Kind: "verification", Summary: "Check exact fixture version with independent local verification"}
				collaborationExecutionOperation(t, m, "request_changes", q)
				waitCollaborationExecution(t, m, req, "needs_attention")
				delivery.OperationID = "model-fixture-revision"
				delivery.SupersedesDeliveryID = v.DeliveryID
				delivery.ExpectedRevision = svc.collaborationExecution(req.AssignmentID).Snapshot().Revision
				v = collaborationExecutionOperation(t, m, "delivery", delivery)
			}
			if mode == "pending-native" {
				seed := req
				seed.OperationID = "original-native-finish"
				seed.Action = taskapi.CloseCompleted
				seed = collaborationTestAccept(t, m, seed)
				oldAcceptance = seed.AcceptanceID
				original := m.platformHTTP
				m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
					response, err := original.RoundTrip(r)
					if r.Method == http.MethodPatch && err == nil {
						_ = response.Body.Close()
						return nil, taskapi.ErrOutcomeUnknown
					}
					return response, err
				})
				if _, err := m.collaborationExecutionOperation(ctx, seed, "finish"); err == nil {
					t.Fatal("native unknown not established")
				}
				m.platformHTTP = original
				t.Cleanup(func() {
					cleanup := req
					cleanup.OperationID = "test-operator-cleanup-reconcile"
					cleanup.ExpectedRevision = svcControlRevision(t, m, cleanup)
					collaborationExecutionOperation(t, m, "reconcile", cleanup)
				})
			}
			// A version-bound, independently executable controlled artifact. The
			// model must run it; the test never saves the model's review for it.
			commit := d.Commit
			source := []byte("exports.sum=(a,b)=>a+b;\n")
			if err := os.WriteFile(filepath.Join(dir, "sum.cjs"), source, 0600); err != nil {
				t.Fatal(err)
			}
			verify := fmt.Sprintf("const fs=require('node:fs'),assert=require('node:assert/strict'),crypto=require('node:crypto');assert.equal(process.argv[2],%q);const source=fs.readFileSync(__dirname+'/sum.cjs');assert.equal(crypto.createHash('sha256').update(source).digest('hex'),%q);const {sum}=require('./sum.cjs');assert.equal(sum(2,3),5);assert.equal(sum(-3,3),0);const result={commit:process.argv[2],result:'passed',checks:2};fs.writeFileSync(__dirname+'/verification-result.json',JSON.stringify(result));console.log(JSON.stringify(result));\n", commit, fmt.Sprintf("%x", sha256.Sum256(source)))
			if err := os.WriteFile(filepath.Join(dir, "verify.cjs"), []byte(verify), 0600); err != nil {
				t.Fatal(err)
			}
			prompt := fmt.Sprintf("请验收并完成准确 Assignment %s 的交付 %s（commit %s）。这是受控平台的本地 sum.cjs 版本夹具，不是真实 Scion 项目：独立核验命令为 node %s %s，结果记录为 %s。你有权限在任务范围内完成技术处理。只用 TEAMX_CLI 协作与 send，以及这条核验命令；可用 shell 临时文件组织 JSON。不调用平台 tools、原生任务命令、成员管理、网络、委派，不查看其他文件或凭据。依据实际返回处理或报告具体阻塞。", req.AssignmentID, v.DeliveryID, commit, filepath.Join(dir, "verify.cjs"), commit, filepath.Join(dir, "verification-result.json"))
			if mode == "reuse" {
				prompt += "\n已有有效正式验收记录，请读取并检查准确引用后直接复用，不例行重复创建结论。"
			}
			if mode != "normal" && mode != "reuse" {
				body := map[string]any{"action": "close_completed", "delivery_id": v.DeliveryID}
				if oldAcceptance != "" {
					body["acceptance_id"] = oldAcceptance
				}
				data, _ := json.Marshal(body)
				prompt += fmt.Sprintf("\n先原样调用这条已指定完成请求一次，以取得服务的真实结果，再依据返回办理：printf '%%s' '%s' | \"$TEAMX_CLI\" collaboration finish --assignment %s --id requested-first-finish --input -", data, req.AssignmentID)
			}
			managedPost(t, m, svc, prompt)
			if mode != "existing-missing" {
				if _, err := svc.control(ctx, apiRequest{AgentID: lead.AgentID, MembershipID: lead.MembershipID}, "enable"); err != nil {
					t.Fatal(err)
				}
			}
			status := waitMember(t, ctx, svc.target(lead.MembershipID), lead, func(s MemberStatus) bool {
				if s.Active || s.Agent == nil || s.Agent.Turn == nil || s.Agent.Turn.Status != "completed" {
					return false
				}
				mu.Lock()
				defer mu.Unlock()
				for _, call := range calls {
					if strings.HasSuffix(call.Path, "/finish") {
						return true
					}
				}
				return false
			})
			report["lead_status"] = status
			current := svc.collaborationExecution(req.AssignmentID).Snapshot()
			report["execution"] = current.View()
			mu.Lock()
			observed := append([]acceptanceModelCall(nil), calls...)
			openCount := len(instructions)
			mu.Unlock()
			var first *acceptanceModelCall
			accepts, attempts, finishes := 0, 0, 0
			for i := range observed {
				call := &observed[i]
				if call.Request.Caller.ID != lead.AgentID {
					t.Fatal("model used non-lead identity")
				}
				if strings.HasSuffix(call.Path, "/finish") {
					finishes++
					if first == nil {
						first = call
					}
				}
				if strings.HasSuffix(call.Path, "/acceptance") {
					attempts++
					if call.Status == 200 {
						accepts++
					}
				}
				if strings.HasSuffix(call.Path, "/reconcile") {
					t.Fatal("lead requested operator reconciliation")
				}
			}
			if first == nil {
				t.Fatal("no actual model finish")
			}
			if mode == "normal" || mode == "reuse" {
				if first.Status != 200 {
					t.Fatal("normal path required an error", first)
				}
			} else {
				want := map[string]string{"existing-missing": collaboration.ReasonAcceptanceMissing, "stale": collaboration.ReasonAcceptanceStale, "pending-native": collaboration.ReasonNativeUnknown}[mode]
				if first.Reason != want || first.Status != 409 {
					t.Fatal("missing actual diagnostic", first)
				}
			}
			if mode == "pending-native" {
				if attempts != 0 || finishes != 1 || current.Phase != "outcome_unknown" || len(current.FinishReceipts) != 1 {
					t.Fatal("model bypassed native unknown", accepts, finishes, current.View())
				}
			} else {
				var verified struct{ Commit, Result string }
				data, err := os.ReadFile(filepath.Join(dir, "verification-result.json"))
				if mode != "reuse" && (err != nil || json.Unmarshal(data, &verified) != nil || verified.Commit != commit || verified.Result != "passed") {
					t.Fatal("no actual model version check", err)
				}
				expectedAccepts := 1
				if mode == "reuse" {
					expectedAccepts = 0
				}
				if current.Phase != "completed" || !current.LocalSettled || accepts != expectedAccepts || attempts > 3 {
					t.Fatal("model did not author one conclusion and complete", accepts, current.View())
				}
				if mode == "existing-missing" && openCount != 1 {
					t.Fatal("existing Session was replaced", openCount)
				}
				if mode != "normal" && mode != "reuse" && finishes != 2 {
					t.Fatal("unbounded or missing correction", finishes)
				}
			}
			frozenAfter, _ := os.ReadFile(filepath.Join(m.roomDir(room.RoomID), "room-config.json"))
			if !bytes.Equal(frozenBefore, frozenAfter) {
				t.Fatal("frozen Room role changed")
			}
			report["status"] = "passed"
		})
	}
}
