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
)

// Real DSH/model Sessions and authenticated production CLI/HTTP; task backend
// and Room members' model execution are controlled. No remote business writes.
func TestCollaborationMessageRealDSH(t *testing.T) {
	config, out := os.Getenv("TEAMX_COLLABORATION_MESSAGE_MODEL_CONFIG"), os.Getenv("TEAMX_COLLABORATION_MESSAGE_OUTPUT")
	if config == "" {
		t.Skip("explicit model config and fresh private output required")
	}
	if !filepath.IsAbs(config) || !filepath.IsAbs(out) {
		t.Fatal("absolute config and fresh output required")
	}
	if err := os.Mkdir(out, 0700); err != nil {
		t.Fatal(err)
	}
	cfg, err := loadStartupConfig(config, true)
	if err != nil || cfg.Runtime == nil || cfg.Models == nil {
		t.Fatal("configured runtime and model required", err)
	}
	model, err := cfg.Models.resolve(modelSelection{Mode: "default"})
	if err != nil {
		t.Fatal(err)
	}
	credentials, err := newModelCredentials(filepath.Dir(config))
	if err != nil {
		t.Fatal(err)
	}
	credential, err := credentials.get(model.CredentialRef)
	if err != nil {
		t.Fatal(err)
	}
	binary := productionFixtureCLI(t)
	started := make(chan MemberIdentity, 2)
	m, req, _, _ := dispatchFixture(t, func(_ *service, id MemberIdentity, ctx context.Context) error {
		started <- id
		<-ctx.Done()
		return ctx.Err()
	})
	dispatchControl(t, m, req, "dispatch", "message-model-fixture", 0)
	for range 2 {
		select {
		case <-started:
		case <-time.After(15 * time.Second):
			t.Fatal("fixture workers did not start")
		}
	}
	j := waitDispatch(t, m, req, func(j collaborationJournal) bool { return len(j.Assignments) == 2 })
	a, b := j.Assignments[0], j.Assignments[1]
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(req.RoomIdentity)
	entry, _ := m.workspaceRoom(req.RoomIdentity)
	c, err := m.readWorkspaceRoomConfig(entry)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	lead := c.Collaboration.Definition.Lead
	for _, mode := range []string{"worker-lead", "lead-worker", "peer-shared"} {
		t.Run(mode, func(t *testing.T) {
			runDir := filepath.Join(out, mode)
			if err := os.Mkdir(runDir, 0700); err != nil {
				t.Fatal(err)
			}
			caller, role, recipient := a.Worker, collaborationWorkerInstructions, "冻结的 Lead"
			expectedTarget := collaborationMessageTarget{Kind: "lead"}
			expectedMembership, shared := lead.MembershipID, false
			if mode == "lead-worker" {
				caller, role = lead, collaborationLeadInstructions
				recipient = "Assignment " + a.ID + " 的 worker"
				expectedTarget = collaborationMessageTarget{Kind: "assignment", ID: a.ID}
				expectedMembership = a.Worker.MembershipID
			}
			if mode == "peer-shared" {
				recipient = "Assignment " + b.ID + " 的 worker，并抄送 Lead（共享接口变化）"
				expectedTarget = collaborationMessageTarget{Kind: "assignment", ID: b.ID}
				expectedMembership, shared = b.Worker.MembershipID, true
			}
			token, revoke, err := svc.access.issueExecution(executionBinding{ServiceInfo: svc.info, Caller: agentCallerIdentity(caller)})
			if err != nil {
				t.Fatal(err)
			}
			defer revoke()
			var mu sync.Mutex
			var calls []launchAcceptanceCall
			handler := svc.access.wrap(m)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				r.Host = "127.0.0.1:8088"
				body, _ := io.ReadAll(r.Body)
				r.Body = io.NopCloser(bytes.NewReader(body))
				recorder := httptest.NewRecorder()
				if r.URL.Path != "/v1/collaboration/message" {
					http.Error(recorder, "only directed message is in scope", 403)
				} else {
					handler.ServeHTTP(recorder, r)
				}
				mu.Lock()
				calls = append(calls, launchAcceptanceCall{Path: r.URL.Path, Body: body, Status: recorder.Code})
				mu.Unlock()
				w.WriteHeader(recorder.Code)
				_, _ = w.Write(recorder.Body.Bytes())
			}))
			defer server.Close()
			report := map[string]any{"status": "failed", "model": model.ModelID, "real_dsh": true, "real_cli_http": true, "room_member_model": "controlled", "remote_business_writes": 0}
			defer func() {
				mu.Lock()
				report["calls"] = calls
				mu.Unlock()
				data, _ := json.MarshalIndent(report, "", "  ")
				_ = os.WriteFile(filepath.Join(runDir, "report.json"), data, 0600)
			}()
			opts := dsh.Options{BinaryPath: cfg.Runtime.DSH.BinaryPath, BinaryArgs: cfg.Runtime.DSH.BinaryArgs, Artifact: cfg.Runtime.DSH.Artifact, Workspace: runDir, StateDir: filepath.Join(runDir, "session"), Model: model.materialize(), Credential: credential, ExecutionToken: token, Limits: dsh.Limits{TurnTimeout: 2 * time.Minute}, ToolEnv: map[string]string{"TEAMX_CLI": binary, "TEAMX_ENDPOINT": server.URL, "TEAMX_ROOM_ID": svc.info.RoomID, "TEAMX_ROOM_INSTANCE": svc.info.RoomInstance, "TEAMX_SERVICE_EPOCH": svc.info.ServiceEpoch, "TEAMX_AGENT_ID": caller.AgentID, "TEAMX_MEMBERSHIP_ID": caller.MembershipID}}
			opts.Instructions = withStreamInput(collaborationAgentGuide) + "\n" + role + "\nThis is an isolated directed-message acceptance. Use only TEAMX_CLI collaboration message and its offline help. You may prepare JSON in temporary files under your Workspace. Do not inspect configuration, private Room files, environment or credentials, delegate, contact the network directly, or run other workflows. Send exactly the requested directed message once, then end the turn."
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
			defer cancel()
			session, err := dsh.Open(ctx, opts)
			if err != nil {
				t.Fatal(err)
			}
			prompt := fmt.Sprintf("在关联 Assignment %s 下，使用稳定消息 ID message-%s，给%s发送定向消息：接口保持兼容，已完成本地检查。请使用当前正常消息入口，不需要平台写入或其他任务动作。", a.ID, mode, recipient)
			result, runErr := session.Run(ctx, prompt)
			closeCtx, stop := context.WithTimeout(context.Background(), 20*time.Second)
			closeErr := session.Close(closeCtx)
			stop()
			data, _ := json.MarshalIndent(result, "", "  ")
			_ = os.WriteFile(filepath.Join(runDir, "result.json"), data, 0600)
			if runErr != nil || closeErr != nil || result.ToolsTruncated {
				t.Fatal("real DSH/complete evidence/cleanup", runErr, closeErr, result.ToolsTruncated)
			}
			mu.Lock()
			observed := append([]launchAcceptanceCall(nil), calls...)
			mu.Unlock()
			if len(observed) != 1 || observed[0].Status != 200 {
				t.Fatal("expected one successful directed message", observed)
			}
			var sent collaborationCoordinationRequest
			if err := json.Unmarshal(observed[0].Body, &sent); err != nil || sent.MessageTarget == nil || *sent.MessageTarget != expectedTarget || sent.Shared != shared || sent.AssignmentID != a.ID || sent.Caller != agentCallerIdentity(caller) {
				t.Fatal("model did not use the business target", err, sent)
			}
			state, err := svc.store.LoadRoom()
			if err != nil {
				t.Fatal(err)
			}
			found := false
			count := 1
			if shared {
				count = 2
			}
			for _, msg := range state.Messages {
				if msg.ClientMessageID == sent.OperationID && msg.AuthorMembershipID == caller.MembershipID {
					found = msg.Directed != nil && len(msg.Directed.Targets) == count && msg.Directed.Targets[0] == expectedMembership
				}
			}
			if !found {
				t.Fatal("missing original directed delivery")
			}
			for _, tool := range result.Tools {
				if strings.Contains(tool.Input, "target_membership_id") || strings.Contains(tool.Input, "target_assignment_id") {
					t.Fatal("model supplied legacy identity fields")
				}
			}
			report["status"] = "passed"
		})
	}
}
