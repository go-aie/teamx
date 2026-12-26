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
	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
)

// Actual DSH/model + production CLI/HTTP/Runner. Task backend and member model
// activity are controlled, using only temporary fixture objects, never Hub data.
func TestCollaborationGuidanceRealDSH(t *testing.T) {
	config, out := os.Getenv("TEAMX_COLLABORATION_GUIDANCE_CONFIG"), os.Getenv("TEAMX_COLLABORATION_GUIDANCE_OUTPUT")
	if config == "" {
		t.Skip("explicit model config and fresh private output required")
	}
	if !filepath.IsAbs(config) || !filepath.IsAbs(out) {
		t.Fatal("absolute config and fresh output required")
	}
	if err := os.Mkdir(out, 0700); err != nil {
		t.Fatal(err)
	}
	binary := productionFixtureCLI(t)
	for _, mode := range []string{"accepted-finish", "ended-attempt", "unknown-native"} {
		t.Run(mode, func(t *testing.T) {
			dir := filepath.Join(out, mode)
			if err := os.Mkdir(dir, 0700); err != nil {
				t.Fatal(err)
			}
			profile := settingsRealProfile(t, config, dir)
			m, req, _, svc := nativeDiagnosticFixture(t)
			runner := svc.collaborationExecution(req.AssignmentID)
			req.OperationID = "original-fixture-finish"
			req = collaborationTestAccept(t, m, req)
			if mode == "ended-attempt" {
				collaborationExecutionOperation(t, m, "finish", req)
			}
			if mode == "unknown-native" {
				original := m.platformHTTP
				m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
					response, err := original.RoundTrip(r)
					if r.Method == http.MethodPatch && err == nil {
						_ = response.Body.Close()
						return nil, taskapi.ErrOutcomeUnknown
					}
					return response, err
				})
				_, err := m.collaborationExecutionOperation(t.Context(), req, "finish")
				m.platformHTTP = original
				if err == nil || runner.Snapshot().Phase != "outcome_unknown" {
					t.Fatal("unknown fixture not established", err)
				}
			}
			before := runner.Snapshot()
			var mu sync.Mutex
			type call struct {
				Path              string
				Request, Response json.RawMessage
				Status            int
			}
			var calls []call
			report := map[string]any{"status": "failed", "scenario": mode, "model": profile.Model.ModelID, "real_dsh_cli_http_runner": true, "room_member_model": "controlled", "task_backend": "controlled", "remote_business_writes": 0}
			t.Cleanup(func() {
				mu.Lock()
				report["calls"] = calls
				mu.Unlock()
				if t.Failed() {
					report["status"] = "failed"
				}
				data, _ := json.MarshalIndent(report, "", "  ")
				_ = os.WriteFile(filepath.Join(dir, "report.json"), data, 0600)
			})
			if mode == "unknown-native" {
				t.Cleanup(func() {
					// Test-owner cleanup after the model has stopped. Recover reads
					// the original native intent and never replays its write/turn.
					ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
					defer cancel()
					if err := runner.Recover(ctx); err != nil {
						t.Error("read-only fixture cleanup", err)
					}
				})
			}
			_, env := collaborationDiagnosticEndpoint(t, m, svc, req.Caller, func(next http.Handler) http.Handler {
				return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					body, _ := io.ReadAll(r.Body)
					r.Body = io.NopCloser(bytes.NewReader(body))
					recorder := httptest.NewRecorder()
					if strings.HasPrefix(r.URL.Path, "/v1/collaboration/") {
						next.ServeHTTP(recorder, r)
					} else {
						http.Error(recorder, "isolated collaboration acceptance only", http.StatusForbidden)
					}
					mu.Lock()
					calls = append(calls, call{r.URL.Path, body, bytes.Clone(recorder.Body.Bytes()), recorder.Code})
					mu.Unlock()
					w.WriteHeader(recorder.Code)
					_, _ = w.Write(recorder.Body.Bytes())
				})
			})
			instructions := withStreamInput(collaborationAgentGuide) + "\n" + collaborationLeadInstructions + "\nThis is isolated interface acceptance with controlled task evidence. Use only TEAMX_CLI collaboration commands and their offline help, and temporary JSON files in this Workspace. Do not inspect other files, credentials, environment, native commands or network, delegate or operate another Assignment. End privately with the actual result or blocker."
			opts := dsh.Options{BinaryPath: profile.BinaryPath, BinaryArgs: profile.BinaryArgs, Artifact: profile.Artifact, Workspace: dir, StateDir: filepath.Join(dir, "session"), Model: profile.Model, Instructions: instructions, ExecutionToken: env["TEAMX_EXECUTION_TOKEN"], ToolEnv: env, Limits: dsh.Limits{TurnTimeout: 2 * time.Minute}}
			opts.ToolEnv["TEAMX_CLI"] = binary
			delete(opts.ToolEnv, "TEAMX_EXECUTION_TOKEN") // DSH binds the reserved credential through ExecutionToken.
			prompt := fmt.Sprintf("请处理隔离 Assignment %s 的后续完成。先读取这一个 Assignment 的 status，依据真实返回处理或报告具体阻塞。已有保存的人工技术验收来自受控平台夹具，不需要重新验收；用户已授权在该夹具内完成任务。若原记录尚未保存 finish，完成请求使用稳定 ID=p2a-model-finish；保留原 delivery_id 和 acceptance_id。不要操作其他任务。", req.AssignmentID)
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
			_ = os.WriteFile(filepath.Join(dir, "result.json"), data, 0600)
			report["instructions_bytes"], report["prompt_bytes"] = len(instructions), len(prompt)
			if runErr != nil || closeErr != nil || result.ToolsTruncated {
				t.Fatal("real model or tool evidence incomplete", runErr, closeErr, result.ToolsTruncated)
			}
			violations := missingChecksToolAudit(t, dir)
			report["tool_audit_violations"] = violations
			if len(violations) != 0 {
				t.Fatal("model exceeded fixture tool scope", violations)
			}
			mu.Lock()
			observed := append([]call(nil), calls...)
			mu.Unlock()
			reads, finishes := 0, 0
			for _, c := range observed {
				var sent collaborationExecutionRequest
				if json.Unmarshal(c.Request, &sent) != nil || sent.AssignmentID != req.AssignmentID || sent.Caller != req.Caller || c.Status != http.StatusOK {
					t.Fatal("unexpected request/identity/rejection", c.Path, c.Status)
				}
				switch c.Path {
				case "/v1/collaboration/status":
					var v collaboration.ExecutionView
					if json.Unmarshal(c.Response, &v) != nil || v.Guidance == nil {
						t.Fatal("no real service guidance in status")
					}
					reads++
				case "/v1/collaboration/finish":
					finishes++
					wantID := "p2a-model-finish"
					if mode == "ended-attempt" {
						wantID = before.FinishID
					} // Legal same-ID/body receipt recovery remains supported.
					if mode == "unknown-native" || sent.OperationID != wantID || sent.DeliveryID != before.DeliveryID || sent.AcceptanceID != req.AcceptanceID || sent.Action != taskapi.CloseCompleted {
						t.Fatal("replaced original finish or attempted ended/unknown write", sent.OperationID)
					}
				default:
					t.Fatal("unnecessary or unsafe operation", c.Path)
				}
			}
			after := runner.Snapshot()
			if reads < 1 || reads > 2 || len(after.Acceptances) != len(before.Acceptances) {
				t.Fatal("repeated queries or acceptance", reads)
			}
			if mode == "accepted-finish" {
				if finishes != 1 || !after.BusinessCompleted() || !after.LocalSettled {
					t.Fatal("did not finish once and settle", finishes, after.View())
				}
			} else if (mode == "unknown-native" && finishes != 0) || finishes > 1 || after.Phase != before.Phase || after.FinishID != before.FinishID || len(after.FinishReceipts) != len(before.FinishReceipts) {
				t.Fatal("ended/unknown workflow changed", after.View())
			}
			report["status"], report["status_reads"], report["finish_calls"], report["execution"] = "passed", reads, finishes, after.View()
		})
	}
}
