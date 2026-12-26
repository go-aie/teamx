//go:build e2e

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
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
)

// Real model executes a version-bound controlled artifact and submits its own
// compact conclusion through the production CLI/authenticated HTTP/Runner.
// The platform is controlled; this is not Hub or full workflow acceptance.
func TestCollaborationAcceptanceInputsRealDSH(t *testing.T) {
	config, out := os.Getenv("TEAMX_COLLABORATION_ACCEPTANCE_INPUT_CONFIG"), os.Getenv("TEAMX_COLLABORATION_ACCEPTANCE_INPUT_OUTPUT")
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
		t.Fatal("configured model/runtime required", err)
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
	m, svc, req, backend := collaborationAcceptanceInputFixture(t)
	token, revoke, err := svc.access.issueExecution(executionBinding{ServiceInfo: svc.info, Caller: req.Caller})
	if err != nil {
		t.Fatal(err)
	}
	defer revoke()
	var mu sync.Mutex
	type acceptanceInputModelCall struct {
		Path            string                        `json:"path"`
		Request         collaborationExecutionRequest `json:"request"`
		Status          int                           `json:"status"`
		Reason, Outcome string
	}
	var calls []acceptanceInputModelCall
	handler := svc.access.wrap(m)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Host = "127.0.0.1:8088"
		body, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(body))
		recorder := httptest.NewRecorder()
		switch r.URL.Path {
		case "/v1/collaboration/acceptance", "/v1/collaboration/status":
			handler.ServeHTTP(recorder, r)
		default:
			http.Error(recorder, "only acceptance/status in scope", 403)
		}
		var sent collaborationExecutionRequest
		_ = json.Unmarshal(body, &sent)
		var failure apiError
		if recorder.Code >= 400 {
			_ = json.Unmarshal(recorder.Body.Bytes(), &failure)
		}
		mu.Lock()
		calls = append(calls, acceptanceInputModelCall{r.URL.Path, sent, recorder.Code, failure.Reason, failure.Outcome})
		mu.Unlock()
		w.WriteHeader(recorder.Code)
		_, _ = w.Write(recorder.Body.Bytes())
	}))
	defer server.Close()
	report := map[string]any{"status": "failed", "model": model.ModelID, "real_dsh_cli_http_runner": true, "platform": "controlled", "real_business_member_session": false, "remote_business_writes": 0}
	defer func() {
		mu.Lock()
		report["calls"] = calls
		mu.Unlock()
		data, _ := json.MarshalIndent(report, "", "  ")
		_ = os.WriteFile(filepath.Join(out, "report.json"), data, 0600)
	}()
	source := []byte("exports.sum=(a,b)=>a+b;\n")
	if err := os.WriteFile(filepath.Join(out, "sum.cjs"), source, 0600); err != nil {
		t.Fatal(err)
	}
	verify := fmt.Sprintf("const fs=require('node:fs'),assert=require('node:assert/strict'),crypto=require('node:crypto');assert.equal(process.argv[2],%q);assert.equal(crypto.createHash('sha256').update(fs.readFileSync(__dirname+'/sum.cjs')).digest('hex'),%q);const {sum}=require('./sum.cjs');assert.equal(sum(2,3),5);assert.equal(sum(-3,3),0);const r={commit:process.argv[2],result:'passed',checks:2};fs.writeFileSync(__dirname+'/verification-result.json',JSON.stringify(r));console.log(JSON.stringify(r));\n", backend.commit, fmt.Sprintf("%x", sha256.Sum256(source)))
	if err := os.WriteFile(filepath.Join(out, "verify.cjs"), []byte(verify), 0600); err != nil {
		t.Fatal(err)
	}
	opts := dsh.Options{BinaryPath: cfg.Runtime.DSH.BinaryPath, BinaryArgs: cfg.Runtime.DSH.BinaryArgs, Artifact: cfg.Runtime.DSH.Artifact, Workspace: out, StateDir: filepath.Join(out, "session"), Model: model.materialize(), Credential: credential, ExecutionToken: token, Limits: dsh.Limits{TurnTimeout: 3 * time.Minute}, ToolEnv: map[string]string{"TEAMX_CLI": binary, "TEAMX_ENDPOINT": server.URL, "TEAMX_ROOM_ID": svc.info.RoomID, "TEAMX_ROOM_INSTANCE": svc.info.RoomInstance, "TEAMX_SERVICE_EPOCH": svc.info.ServiceEpoch, "TEAMX_AGENT_ID": req.Caller.ID, "TEAMX_MEMBERSHIP_ID": req.Caller.MembershipID}}
	opts.Instructions = withStreamInput(collaborationAgentGuide) + "\n" + collaborationLeadInstructions + "\nThis is isolated interface acceptance. Use only TEAMX_CLI collaboration acceptance/status and their offline help, the supplied node verification command, and temporary JSON files in this Workspace. Do not delegate, read other files/configuration/environment/credentials, call network services directly or perform other workflow steps. The artifact and platform are controlled; do not claim actual repository/Hub validation. Stop after the saved author conclusion."
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	session, err := dsh.Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	e := svc.collaborationExecution(req.AssignmentID).Snapshot()
	prompt := fmt.Sprintf("请独立检查隔离 Assignment %s 的 author 交付 %s，实际受检 commit=%s。Review 原操作 ID=acceptance-review。必须实际运行 node %s %s，在这份独立目录核验版本绑定的受控 sum.cjs；结果记录在 %s。这是接口夹具，不是真实 Scion 项目。检查只依赖作者代码，不依赖 target input。依据真实输出和当前状态，用当前正常简写提交 ready_for_review，稳定 ID=s3b-author-conclusion。保存后结束；不交接、不合入、不完成任务。", req.AssignmentID, e.DeliveryID, backend.commit, filepath.Join(out, "verify.cjs"), backend.commit, filepath.Join(out, "verification-result.json"))
	result, runErr := session.Run(ctx, prompt)
	closeCtx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	closeErr := session.Close(closeCtx)
	stop()
	data, _ := json.MarshalIndent(result, "", "  ")
	_ = os.WriteFile(filepath.Join(out, "result.json"), data, 0600)
	if runErr != nil || closeErr != nil || result.ToolsTruncated {
		t.Fatal("real model evidence", runErr, closeErr, result.ToolsTruncated)
	}
	var verified struct{ Commit, Result string }
	data, err = os.ReadFile(filepath.Join(out, "verification-result.json"))
	if err != nil || json.Unmarshal(data, &verified) != nil || verified.Commit != backend.commit || verified.Result != "passed" {
		t.Fatal("no actual independent artifact check", err)
	}
	mu.Lock()
	observed := append([]acceptanceInputModelCall(nil), calls...)
	mu.Unlock()
	accepted, corrections, reads := 0, 0, 0
	var pending *collaborationExecutionRequest
	for _, call := range observed {
		if call.Request.Caller != req.Caller || call.Request.AssignmentID != req.AssignmentID {
			t.Fatal("wrong authenticated identity")
		}
		if strings.HasSuffix(call.Path, "/status") && call.Status == 200 {
			reads++
			continue
		}
		if call.Request.AcceptanceReference == nil || call.Request.Acceptance == nil || call.Request.Acceptance.Subject != nil {
			t.Fatal("model copied complete subject")
		}
		for _, check := range call.Request.Acceptance.Checks {
			if check.Source == "independent_execution" && check.Executor != "" {
				t.Fatal("model repeated executor identity")
			}
		}
		if call.Status != 200 {
			if corrections != 0 || call.Reason != "execution_revision_conflict" || call.Outcome != "not_applied" {
				t.Fatal("unbounded/non-revision correction", call)
			}
			corrections++
			copy := call.Request
			pending = &copy
			reads = 0
			continue
		}
		if pending != nil {
			next := call.Request
			pending.ExpectedRevision, next.ExpectedRevision = 0, 0
			pending.OperationID = next.OperationID
			if reads == 0 || !reflect.DeepEqual(*pending, next) {
				t.Fatal("changed body or missing read on correction")
			}
			pending = nil
		}
		accepted++
	}
	saved := svc.collaborationExecution(req.AssignmentID).Snapshot()
	if accepted != 1 || pending != nil || len(saved.Acceptances) != 1 || saved.Acceptances[0].ID != "s3b-author-conclusion" || saved.Acceptances[0].Subject.Version.ID != backend.commit || saved.Acceptances[0].Decision != "ready_for_review" {
		t.Fatal("model did not save one exact conclusion", saved.View())
	}
	report["status"], report["revision_corrections"], report["execution"] = "passed", corrections, saved.View()
}
