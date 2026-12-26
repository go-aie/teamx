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

// Real model, production CLI, authentication and original question owners.
// The task backend and member execution remain controlled; no Hub writes.
func TestCollaborationQuestionRealDSH(t *testing.T) {
	config, out := os.Getenv("TEAMX_COLLABORATION_QUESTION_MODEL_CONFIG"), os.Getenv("TEAMX_COLLABORATION_QUESTION_OUTPUT")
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
	type turn struct {
		id     MemberIdentity
		number uint64
		err    error
	}
	ready := make(chan turn, 8)
	m, room, start, _ := collaborationExecutionFixture(t, func(s *service, id MemberIdentity, ctx context.Context) error {
		a, e := s.store.LoadAgent(id)
		ready <- turn{id, a.TurnNumber, e}
		<-ctx.Done()
		return ctx.Err()
	}, nil, true)
	run := collaborationExecutionOperation(t, m, "start", start)
	m.mu.Lock()
	svc, _ := m.runtimeServiceLocked(room.RoomIdentity)
	entry, _ := m.workspaceRoom(room.RoomIdentity)
	c, err := m.readWorkspaceRoomConfig(entry)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	lead, worker := c.Collaboration.Definition.Lead, run.Assignment.Worker
	if _, err = svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: room.RoomIdentity, Caller: humanCaller, ClientMessageID: "question-model-lead-turn", Text: "Identify the concrete compatibility decision needed for this Assignment."}); err != nil {
		t.Fatal(err)
	}
	turns := map[MemberIdentity]uint64{}
	deadline := time.After(15 * time.Second)
	for len(turns) < 2 {
		select {
		case v := <-ready:
			if v.err != nil {
				t.Fatal(v.err)
			}
			turns[v.id] = v.number
		case <-deadline:
			t.Fatal("worker and Lead turns did not start")
		}
	}
	for _, owner := range []MemberIdentity{worker, lead} {
		name, role := "worker", collaborationWorkerInstructions
		if owner == lead {
			name, role = "lead", collaborationLeadInstructions
		}
		t.Run(name, func(t *testing.T) {
			questionText := "Which compatibility behavior should the " + name + " verify?"
			var ref string
			for _, stage := range []string{"save", "read-publish"} {
				caller, instructions := owner, role
				if stage == "read-publish" {
					caller, instructions = lead, collaborationLeadInstructions
				}
				runDir := filepath.Join(out, name+"-"+stage)
				if err := os.Mkdir(runDir, 0700); err != nil {
					t.Fatal(err)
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
					allowed := stage == "save" && r.URL.Path == "/v1/collaboration/question" || stage == "read-publish" && (r.URL.Path == "/v1/collaboration/question_read" || r.URL.Path == "/v1/collaboration/publish_question")
					if allowed {
						handler.ServeHTTP(recorder, r)
					} else {
						http.Error(recorder, "only original question operations are in scope", 403)
					}
					mu.Lock()
					calls = append(calls, launchAcceptanceCall{Path: r.URL.Path, Body: body, Status: recorder.Code})
					mu.Unlock()
					w.WriteHeader(recorder.Code)
					_, _ = w.Write(recorder.Body.Bytes())
				}))
				defer server.Close()
				opts := dsh.Options{BinaryPath: cfg.Runtime.DSH.BinaryPath, BinaryArgs: cfg.Runtime.DSH.BinaryArgs, Artifact: cfg.Runtime.DSH.Artifact, Workspace: runDir, StateDir: filepath.Join(runDir, "session"), Model: model.materialize(), Credential: credential, ExecutionToken: token, Limits: dsh.Limits{TurnTimeout: 2 * time.Minute}, ToolEnv: map[string]string{"TEAMX_CLI": binary, "TEAMX_ENDPOINT": server.URL, "TEAMX_ROOM_ID": svc.info.RoomID, "TEAMX_ROOM_INSTANCE": svc.info.RoomInstance, "TEAMX_SERVICE_EPOCH": svc.info.ServiceEpoch, "TEAMX_AGENT_ID": caller.AgentID, "TEAMX_MEMBERSHIP_ID": caller.MembershipID}}
				opts.Instructions = withStreamInput(collaborationAgentGuide) + "\n" + instructions + "\nThis is an isolated original-question acceptance. Use only TEAMX_CLI collaboration question, question_read, publish_question and their offline help. Prepare JSON files only inside your current Workspace using Assignment-specific filenames; never use /tmp or shared filenames. Do not inspect configuration, private files, environment or credentials, delegate, contact the network directly, or run other workflows. Complete only the requested operations and end the turn."
				prompt := fmt.Sprintf("在 Assignment %s 下，你的实际 current_turn=%d。用稳定 ID question-model-%s 保存一个原问题，正文准确为 %q。只保存一次并结束，不发布、不等待人类。", start.AssignmentID, turns[caller], name, questionText)
				if stage == "read-publish" {
					prompt = fmt.Sprintf("作为 Lead，请先读取 Assignment %s 的准确原问题 question_ref=%s，然后用稳定 ID publish-question-model-%s 发布这个原问题一次。使用当前正常短引用入口，保留原作者。完成后结束，不代答，不等待人类。", start.AssignmentID, ref, name)
				}
				ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
				session, err := dsh.Open(ctx, opts)
				if err != nil {
					cancel()
					t.Fatal(err)
				}
				result, runErr := session.Run(ctx, prompt)
				closeCtx, stop := context.WithTimeout(context.Background(), 20*time.Second)
				closeErr := session.Close(closeCtx)
				stop()
				cancel()
				mu.Lock()
				observed := append([]launchAcceptanceCall(nil), calls...)
				mu.Unlock()
				data, _ := json.MarshalIndent(result, "", "  ")
				_ = os.WriteFile(filepath.Join(runDir, "result.json"), data, 0600)
				report := map[string]any{"model": model.ModelID, "real_dsh": true, "real_cli_http": true, "room_member_model": "controlled", "remote_business_writes": 0, "calls": observed, "status": "failed"}
				writeReport := func() {
					data, _ := json.MarshalIndent(report, "", "  ")
					_ = os.WriteFile(filepath.Join(runDir, "report.json"), data, 0600)
				}
				writeReport()
				if runErr != nil || closeErr != nil || result.ToolsTruncated {
					t.Fatal("real model/complete evidence/cleanup", runErr, closeErr, result.ToolsTruncated)
				}
				for _, tool := range result.Tools {
					if strings.Contains(tool.Input, "/tmp/") {
						t.Fatal("model used a shared temporary path outside its Workspace")
					}
				}
				want := 1
				if stage == "read-publish" {
					want = 2
				}
				if len(observed) != want {
					t.Fatal("unexpected business call count", observed)
				}
				for _, call := range observed {
					var req collaborationCoordinationRequest
					if call.Status != 200 || json.Unmarshal(call.Body, &req) != nil || req.Caller != agentCallerIdentity(caller) || req.AssignmentID != start.AssignmentID {
						t.Fatal("original authenticated question request", call)
					}
					if stage == "read-publish" && (req.QuestionRef != ref || req.QuestionOwner != nil || req.ObjectRef != "" || req.UnitRef != "") {
						t.Fatal("model copied complete identities", req)
					}
				}
				if stage == "save" {
					u, q, found, e := svc.store.savedCollaborationQuestion(owner, start.AssignmentID, questionText)
					if e != nil || !found || len(u.Questions) != 1 {
						t.Fatal("original question not saved", e)
					}
					ref = q.Ref
				} else {
					u, q, found, e := svc.store.savedCollaborationQuestion(owner, start.AssignmentID, questionText)
					if e != nil || !found || q.Seq == 0 {
						t.Fatal("original question not published", e)
					}
					state, e := svc.store.LoadRoom()
					if e != nil || state.FollowupNoticeReceipts[q.ClientMessageID].MembershipID != owner.MembershipID {
						t.Fatal("original author lost", e)
					}
					legacy := collaborationCoordinationRequest{ServiceInfo: svc.info, Caller: agentCallerIdentity(lead), AssignmentID: start.AssignmentID, QuestionOwner: &owner, ObjectRef: u.ObjectRef, UnitRef: u.Ref, QuestionRef: ref}
					if v, e := m.coordinateCollaboration(t.Context(), legacy, "publish_question"); e != nil || v.(PostReceipt).Seq != q.Seq {
						t.Fatal("legacy receipt equivalence", v, e)
					}
					for _, tool := range result.Tools {
						if strings.Contains(tool.Input, "question_owner") || strings.Contains(tool.Input, "object_ref") || strings.Contains(tool.Input, "unit_ref") {
							t.Fatal("model supplied legacy question identities")
						}
					}
				}
				report["status"] = "passed"
				writeReport()
			}
		})
	}
}
