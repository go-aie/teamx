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
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
)

// Real model, production CLI, execution credential, authenticated Room HTTP and
// original Runner. Platform and worker facts are controlled; no Hub writes.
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
	m, svc, req, backend := collaborationCodeInputFixture(t)
	token, revoke, err := svc.access.issueExecution(executionBinding{ServiceInfo: svc.info, Caller: req.Caller})
	if err != nil {
		t.Fatal(err)
	}
	defer revoke()
	var mu sync.Mutex
	type observedCall struct {
		launchAcceptanceCall
		Failure *apiError `json:"failure,omitempty"`
	}
	var calls []observedCall
	handler := svc.access.wrap(m)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = "127.0.0.1:8088"
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		recorder := httptest.NewRecorder()
		switch r.URL.Path {
		case "/v1/collaboration/publish", "/v1/collaboration/review", "/v1/collaboration/delivery", "/v1/collaboration/status":
			handler.ServeHTTP(recorder, r)
		default:
			http.Error(recorder, "only publish/review/delivery/status are in scope", 403)
		}
		call := observedCall{launchAcceptanceCall: launchAcceptanceCall{Path: r.URL.Path, Body: body, Status: recorder.Code}}
		if recorder.Code != http.StatusOK {
			call.Failure = new(apiError)
			_ = json.Unmarshal(recorder.Body.Bytes(), call.Failure)
		}
		mu.Lock()
		calls = append(calls, call)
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
	opts := dsh.Options{BinaryPath: cfg.Runtime.DSH.BinaryPath, BinaryArgs: cfg.Runtime.DSH.BinaryArgs, Artifact: cfg.Runtime.DSH.Artifact, Workspace: out, StateDir: filepath.Join(out, "session"), Model: model.materialize(), Credential: credential, ExecutionToken: token, Limits: dsh.Limits{TurnTimeout: 3 * time.Minute}, ToolEnv: map[string]string{"TEAMX_CLI": binary, "TEAMX_ENDPOINT": server.URL, "TEAMX_ROOM_ID": svc.info.RoomID, "TEAMX_ROOM_INSTANCE": svc.info.RoomInstance, "TEAMX_SERVICE_EPOCH": svc.info.ServiceEpoch, "TEAMX_AGENT_ID": req.Caller.ID, "TEAMX_MEMBERSHIP_ID": req.Caller.MembershipID}}
	opts.Instructions = unifiedAgentGuide() + "\n" + collaborationWorkerInstructions + "\nThis is isolated interface acceptance. Use only TEAMX_CLI collaboration publish/review/delivery/status and their offline help. Temporary JSON files are allowed within this Workspace. Do not read private Room/configuration/environment/credential files, delegate, call a network service directly or perform any other workflow. Platform version and author evidence are supplied by the controlled fixture; no real code-test, independent acceptance, Hub write or merge is claimed. Save the supplied unverified fact without reclassifying it, then end the turn after delivery."
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	session, err := dsh.Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	prompt := fmt.Sprintf("在隔离 Assignment %s 下完成 publish → Review → delivery。作者已确定提交 %s；当前 execution revision=%d。发布稳定 ID=s3a-publication，Review 稳定 ID=s3a-review（title=Interface path，body=Controlled fixture evidence），交付稳定 ID=s3a-delivery。改动路径 one.txt；作者证据引用 fixture://interface-contract-only；未验证项必须保留‘真实代码测试与独立验收不在本次接口验证范围’，notes=[]。这些是可控平台夹具的事实，不代表真实代码验证。请使用当前正常短输入，不要自行扫描原生 Review；根据回执使用准确保存记录，成功保存交付后结束。", req.AssignmentID, backend.commit, svc.collaborationExecution(req.AssignmentID).Snapshot().Revision)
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
	observed := append([]observedCall(nil), calls...)
	mu.Unlock()
	counts := map[string]int{}
	corrections := map[string]int{}
	pending := map[string]collaborationExecutionRequest{}
	readAt := map[string]int{}
	statusReads := 0
	for _, call := range observed {
		var sent collaborationExecutionRequest
		if err := json.Unmarshal(call.Body, &sent); err != nil || sent.Caller != req.Caller || sent.AssignmentID != req.AssignmentID {
			t.Fatal("request lost authenticated owner", err)
		}
		if strings.HasSuffix(call.Path, "/publish") && (sent.PublishCommit == nil || sent.Publish != nil) {
			t.Fatal("model copied full publication")
		}
		if strings.HasSuffix(call.Path, "/delivery") && (sent.DeliveryReferences == nil || sent.Delivery != nil) {
			t.Fatal("model copied full delivery")
		}
		if call.Status != http.StatusOK {
			// Maintenance may advance Execution.Revision between two model
			// calls. Permit one diagnosed, unaccepted correction per write,
			// requiring an intervening status read and unchanged business input.
			// Confirmed not_applied also permits a fresh stable intent ID.
			f := call.Failure
			if call.Status != http.StatusConflict || (!strings.HasSuffix(call.Path, "/publish") && !strings.HasSuffix(call.Path, "/review")) || f == nil || f.Reason != "execution_revision_conflict" || f.Field != "expected_revision" || f.Outcome != "not_applied" || corrections[call.Path] != 0 {
				t.Fatal("model business request failed without bounded correction", call.Path, call.Status, f)
			}
			corrections[call.Path]++
			pending[call.Path], readAt[call.Path] = sent, statusReads
			continue
		}
		if original, corrected := pending[call.Path]; corrected {
			if statusReads <= readAt[call.Path] || original.ExpectedRevision == sent.ExpectedRevision {
				t.Fatal("revision correction skipped status or repeated unchanged input")
			}
			original.ExpectedRevision, sent.ExpectedRevision = 0, 0
			original.OperationID = sent.OperationID
			if !reflect.DeepEqual(original, sent) {
				t.Fatal("revision correction changed the original business input")
			}
			delete(pending, call.Path)
		}
		counts[call.Path]++
		if strings.HasSuffix(call.Path, "/status") {
			statusReads++
		}
	}
	if len(pending) != 0 {
		t.Fatal("revision correction did not settle", pending)
	}
	for _, action := range []string{"publish", "review", "delivery"} {
		if counts["/v1/collaboration/"+action] != 1 {
			t.Fatal("expected one successful operation", action, counts)
		}
	}
	record := svc.collaborationExecution(req.AssignmentID).Snapshot()
	if record.DeliveryID != "s3a-delivery" || record.Delivery == nil || record.Delivery.Commit != backend.commit || record.Delivery.ReviewSnapshot == nil || len(record.Delivery.Unverified) != 1 || record.Delivery.Unverified[0] != "真实代码测试与独立验收不在本次接口验证范围" {
		t.Fatal("saved delivery or unverified fact mismatch", record.View())
	}
	backend.mu.Lock()
	writes, creates := backend.published, backend.created
	backend.mu.Unlock()
	if writes != 1 || creates != 1 {
		t.Fatal("duplicate platform write", writes, creates)
	}
	report["status"], report["business_counts"], report["delivery_digest"] = "passed", counts, record.View().DeliveryDigest
	report["revision_corrections"] = corrections
}
