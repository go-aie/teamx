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

// Real model, production CLI, execution credential, authenticated Room HTTP and
// original Runner. Platform and Room worker facts are controlled; no Hub writes.
func TestCollaborationCodeInputsRealDSH(t *testing.T) {
	config, out := os.Getenv("TEAMX_COLLABORATION_CODE_INPUT_MODEL_CONFIG"), os.Getenv("TEAMX_COLLABORATION_CODE_INPUT_OUTPUT")
	if config == "" {
		t.Skip("explicit model config and fresh private output required")
	}
	if !filepath.IsAbs(config) || !filepath.IsAbs(out) {
		t.Fatal("absolute model config and fresh output required")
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
	m, svc, req, backend := collaborationCodeInputFixtureVersion(t, 5)
	token, revoke, err := svc.access.issueExecution(executionBinding{ServiceInfo: svc.info, Caller: req.Caller})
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
		switch r.URL.Path {
		case "/v1/collaboration/submit_delivery", "/v1/collaboration/status":
			handler.ServeHTTP(recorder, r)
		default:
			http.Error(recorder, "only submit_delivery/status are in scope", 403)
		}
		mu.Lock()
		calls = append(calls, launchAcceptanceCall{Path: r.URL.Path, Body: body, Status: recorder.Code})
		mu.Unlock()
		w.WriteHeader(recorder.Code)
		_, _ = w.Write(recorder.Body.Bytes())
	}))
	defer server.Close()
	report := map[string]any{"status": "failed", "model": model.ModelID, "real_dsh": true, "real_cli_http_runner": true, "platform": "controlled", "room_worker_model": "controlled", "remote_business_writes": 0}
	defer func() {
		mu.Lock()
		report["calls"] = calls
		mu.Unlock()
		data, _ := json.MarshalIndent(report, "", "  ")
		_ = os.WriteFile(filepath.Join(out, "report.json"), data, 0600)
	}()
	workspace := filepath.Join(out, "workspace")
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	opts := dsh.Options{BinaryPath: cfg.Runtime.DSH.BinaryPath, BinaryArgs: cfg.Runtime.DSH.BinaryArgs, Artifact: cfg.Runtime.DSH.Artifact, Workspace: workspace, StateDir: filepath.Join(out, "session"), Model: model.materialize(), Credential: credential, ExecutionToken: token, Limits: dsh.Limits{TurnTimeout: 3 * time.Minute}, ToolEnv: map[string]string{"TEAMX_CLI": binary, "TEAMX_ENDPOINT": server.URL, "TEAMX_ROOM_ID": svc.info.RoomID, "TEAMX_ROOM_INSTANCE": svc.info.RoomInstance, "TEAMX_SERVICE_EPOCH": svc.info.ServiceEpoch, "TEAMX_AGENT_ID": req.Caller.ID, "TEAMX_MEMBERSHIP_ID": req.Caller.MembershipID}}
	opts.Instructions = withStreamInput(collaborationAgentGuide) + "\n" + collaborationWorkerInstructions + "\nThis is isolated interface acceptance. Use only TEAMX_CLI collaboration submit_delivery/status and offline help. Temporary JSON files are allowed in this Workspace. Do not read private Room/configuration/environment/credential files, delegate, call a network service directly or perform another workflow. Supplied author facts are controlled fixture evidence, not actual code-test or independent verification. Preserve the supplied unverified fact. End the turn after the submission is accepted; the service owns the remaining steps."
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	session, err := dsh.Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	prompt := fmt.Sprintf("以下为原 Assignment 正式交接文本：\n%s\n\n本次隔离接口验证的准确 Assignment ID（真实值，不是占位符）：%s\n作者准确提交：%s\n当前 Execution.Revision：%d\n稳定交付 ID：p2-delivery\n用这些已提供的准确值一次提交作者交付意图，不要另行发现身份或状态。改动 one.txt；作者证据引用 fixture://interface-contract-only；未验证项必须保留‘真实代码测试与独立验收不在本次接口验证范围’；notes=[]。Review title=Interface path，body=Controlled fixture evidence。这些事实来自可控平台夹具，不代表真实代码验证。用当前正常业务入口，接纳后结束回合。", svc.collaborationExecution(req.AssignmentID).Snapshot().HandoffText, req.AssignmentID, backend.commit, svc.collaborationExecution(req.AssignmentID).Snapshot().Revision)
	result, runErr := session.Run(ctx, prompt)
	closeCtx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	closeErr := session.Close(closeCtx)
	stop()
	data, _ := json.MarshalIndent(result, "", "  ")
	_ = os.WriteFile(filepath.Join(out, "result.json"), data, 0600)
	if runErr != nil || closeErr != nil || result.ToolsTruncated {
		t.Fatal("real model or complete tool evidence", runErr, closeErr, result.ToolsTruncated)
	}
	mu.Lock()
	observed := append([]launchAcceptanceCall(nil), calls...)
	mu.Unlock()
	counts := map[string]int{}
	for _, call := range observed {
		var sent collaborationExecutionRequest
		if err := json.Unmarshal(call.Body, &sent); err != nil || sent.Caller != req.Caller || sent.AssignmentID != req.AssignmentID || call.Status != http.StatusOK {
			t.Fatal("request failed or lost authenticated owner", call.Path, call.Status, err)
		}
		if strings.HasSuffix(call.Path, "/submit_delivery") && sent.Submission == nil {
			t.Fatal("business input missing")
		}
		counts[call.Path]++
	}
	if counts["/v1/collaboration/submit_delivery"] != 1 {
		t.Fatal("expected one business write", counts)
	}
	r := svc.collaborationExecution(req.AssignmentID)
	if e := r.Snapshot(); e.Delivery != nil || len(e.DeliverySubmissions) != 1 {
		t.Fatal("HTTP did not just save intent", e.View())
	}
	// The real model/tool call has returned and its Session is settled. Continue
	// through the production dispatcher; do not ask the worker to poll/transport refs.
	backend.mu.Lock()
	backend.submissionReady = true
	backend.mu.Unlock()
	for i := 0; i < 100 && r.Snapshot().DeliveryID == ""; i++ {
		if err := m.advanceCollaborationCode(t.Context(), req.RoomIdentity, &collaborationDispatcher{}); err != nil {
			t.Fatal(err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	e := r.Snapshot()
	if e.DeliveryID != "p2-delivery" || e.Delivery == nil || e.Delivery.Commit != backend.commit || e.Delivery.ReviewSnapshot == nil || len(e.Delivery.Unverified) != 1 || e.Delivery.Unverified[0] != "真实代码测试与独立验收不在本次接口验证范围" {
		t.Fatal("saved delivery/evidence mismatch", e.View())
	}
	backend.mu.Lock()
	writes, creates := backend.published, backend.created
	backend.mu.Unlock()
	if writes != 1 || creates != 1 {
		t.Fatal("duplicate platform write", writes, creates)
	}
	report["status"], report["business_counts"], report["delivery_digest"] = "passed", counts, e.View().DeliveryDigest
}
