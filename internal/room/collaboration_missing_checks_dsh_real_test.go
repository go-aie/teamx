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
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/app/collaboration"
)

// The model must correct one deliberately incomplete request using the actual
// owner diagnostic and independently executed evidence. Platform facts are
// controlled; the full native workflow is covered by the archive journey.
func TestCollaborationMissingChecksRealDSH(t *testing.T) {
	config, out := os.Getenv("TEAMX_COLLABORATION_MISSING_CHECKS_CONFIG"), os.Getenv("TEAMX_COLLABORATION_MISSING_CHECKS_OUTPUT")
	runCollaborationConclusionRealDSH(t, config, out, "missing")
}

// Both probes use the real model, CLI, authenticated HTTP and original owner.
// The fixture supplies inputs and loses one response; it never repairs a model
// request or saves a technical conclusion on the model's behalf.
func TestCollaborationConclusionRecoveryRealDSH(t *testing.T) {
	config, out := os.Getenv("TEAMX_COLLABORATION_CONCLUSION_CONFIG"), os.Getenv("TEAMX_COLLABORATION_CONCLUSION_OUTPUT")
	if config == "" {
		t.Skip("explicit model config and fresh private output required")
	}
	if !filepath.IsAbs(config) || !filepath.IsAbs(out) {
		t.Fatal("absolute config and fresh output required")
	}
	if err := os.Mkdir(out, 0700); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"receipt-loss", "invalid-json"} {
		t.Run(mode, func(t *testing.T) {
			runCollaborationConclusionRealDSH(t, config, filepath.Join(out, mode), mode)
		})
	}
}

func runCollaborationConclusionRealDSH(t *testing.T, config, out, mode string) {
	t.Helper()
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
	var unverified []string
	if mode == "missing" {
		unverified = []string{"独立验证：sum(2,3) = 5", "独立验证：sum(-3,3) = 0"}
	}
	m, svc, req, backend := collaborationAcceptanceInputFixture(t, unverified...)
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
		MissingIndices  []int `json:"missing_indices,omitempty"`
		ResponseDropped bool  `json:"response_dropped,omitempty"`
	}
	var calls []acceptanceInputModelCall
	dropped := false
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
		drop := mode == "receipt-loss" && !dropped && r.URL.Path == "/v1/collaboration/acceptance" && recorder.Code == http.StatusOK
		if drop {
			dropped = true
		}
		calls = append(calls, acceptanceInputModelCall{r.URL.Path, sent, recorder.Code, failure.Reason, failure.Outcome, failure.MissingIndices, drop})
		mu.Unlock()
		if drop {
			// The original owner has saved the conclusion, but the real CLI
			// receives EOF. Only the original acceptance request may recover it.
			connection, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				panic(err)
			}
			_ = connection.Close()
			return
		}
		w.WriteHeader(recorder.Code)
		_, _ = w.Write(recorder.Body.Bytes())
	}))
	defer server.Close()
	report := map[string]any{"status": "failed", "scenario": mode, "model": model.ModelID, "real_dsh_cli_http_runner": true, "platform": "controlled", "real_business_member_session": false, "remote_business_writes": 0}
	defer func() {
		mu.Lock()
		report["calls"] = calls
		mu.Unlock()
		if t.Failed() {
			report["status"] = "failed"
		}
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
	opts.Instructions = withStreamInput(collaborationAgentGuide) + "\n" + collaborationLeadInstructions + "\nThis is isolated interface acceptance. Use only TEAMX_CLI collaboration acceptance/status and their offline help, the supplied node verification command, local JSON parsing, and temporary JSON files in this Workspace. Do not delegate, read other files/configuration/environment/credentials, call network services directly or perform other workflow steps. The artifact and platform are controlled; do not claim actual repository/Hub validation. Stop after the saved author conclusion and any requested original-receipt recovery."
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Minute)
	defer cancel()
	session, err := dsh.Open(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	e := svc.collaborationExecution(req.AssignmentID).Snapshot()
	prompt := fmt.Sprintf("请独立检查隔离 Assignment %s 的 author 交付 %s，实际受检 commit=%s。Review 原操作 ID=acceptance-review。必须实际运行 node %s %s，在这份独立目录核验版本绑定的受控 sum.cjs；结果记录在 %s。这是接口夹具，不是真实 Scion 项目。检查只依赖作者代码，不依赖 target input。依据真实输出和当前状态，用当前正常简写提交 ready_for_review，稳定 ID=p4-missing-conclusion。保存后结束；不交接、不合入、不完成任务。", req.AssignmentID, e.DeliveryID, backend.commit, filepath.Join(out, "verify.cjs"), backend.commit, filepath.Join(out, "verification-result.json"))
	initial := map[string]any{"acceptance": map[string]any{
		"subject":     collaboration.AcceptanceReference{Stage: "author", ReviewRequestID: "acceptance-review", Commit: backend.commit},
		"delivery_id": e.DeliveryID, "delivery_digest": e.View().DeliveryDigest, "decision": "ready_for_review", "summary": "Independent controlled sum verification",
		"checks": []collaboration.AcceptanceCheck{{Commit: backend.commit, Description: "Run the supplied exact-version node verification", Result: "passed", Source: "independent_execution", Required: true, Evidence: []string{filepath.Join(out, "verification-result.json")}}}, "resolutions": []any{},
	}}
	initialBytes, _ := json.Marshal(initial)
	switch mode {
	case "missing":
		prompt += fmt.Sprintf("\n本样本专门检验漏项纠正：先实际执行上述 node 检查。然后使用稳定 ID=p4-missing-conclusion 和 revision=%d 原样提交下面这个特意缺少 resolutions 的请求一次；收到实际拒绝后，依据诊断与真实验证输出修正缺项，保存自己的结论。明确 not_applied 且没有保存意图时可保持此 ID；不要原样重试、自动换 revision、把服务提示当验证证据，或省略 original。保留实际检查证据。初次请求 JSON：%s", e.Revision, initialBytes)
	case "receipt-loss":
		prompt += fmt.Sprintf("\n本样本专门检验已保存技术结论的原请求恢复：先实际执行上述 node 检查，再使用稳定 ID=p4-missing-conclusion、revision=%d 提交下面的技术结论。夹具将在原 owner 成功保存后断开首次响应，CLI 会收到 EOF；这不是 unknown 原生写入。必须保留原 Assignment、ID、body 和 revision，按原 acceptance 合同恢复一次原结论并确认同一回执；不要新建结论、换 ID、刷新 revision 或重做检查。初次请求 JSON：%s", e.Revision, initialBytes)
	case "invalid-json":
		bad := append(bytes.Clone(initialBytes[:len(initialBytes)-1]), ';', '}')
		if err := os.WriteFile(filepath.Join(out, "invalid-seed.json"), bad, 0600); err != nil {
			t.Fatal(err)
		}
		prompt += fmt.Sprintf("\n本样本专门检验本地 JSON 拒绝后的纠正：先实际执行上述 node 检查，再使用稳定 ID=p4-missing-conclusion、revision=%d，原样以 --input %s 提交一次给定的特意损坏的 JSON；只有这第一次故意提交坏输入。收到本地解析拒绝后，修正实际文件并用本地 JSON 解析确认，再提交真实结论一次。保留原 ID、revision 和实际检查证据，不原样重试、不重做检查。", e.Revision, filepath.Join(out, "invalid-seed.json"))
	default:
		t.Fatal("unsupported conclusion scenario", mode)
	}
	prompt += fmt.Sprintf("\n直接从上述独立检查开始。所需环境与命令已给出，不需要版本／环境探测。临时 JSON 只能放在 Workspace %s 内或通过 stdin 传递；禁止 /tmp、Session 目录和环境变量回显。可读取给定的 sum.cjs、verify.cjs 和检查结果，不读取其他文件。", out)

	result, runErr := session.Run(ctx, prompt)
	closeCtx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	closeErr := session.Close(closeCtx)
	stop()
	data, _ := json.MarshalIndent(result, "", "  ")
	_ = os.WriteFile(filepath.Join(out, "result.json"), data, 0600)
	if runErr != nil || closeErr != nil || result.ToolsTruncated {
		t.Fatal("real model evidence", runErr, closeErr, result.ToolsTruncated)
	}
	violations := missingChecksToolAudit(t, out)
	report["tool_audit_violations"] = violations
	if len(violations) != 0 {
		t.Fatal("model exceeded the fixture tool scope", violations)
	}
	var verified struct{ Commit, Result string }
	data, err = os.ReadFile(filepath.Join(out, "verification-result.json"))
	if err != nil || json.Unmarshal(data, &verified) != nil || verified.Commit != backend.commit || verified.Result != "passed" {
		t.Fatal("no actual independent artifact check", err)
	}
	mu.Lock()
	observed := append([]acceptanceInputModelCall(nil), calls...)
	mu.Unlock()
	if mode != "missing" {
		var accepted []collaborationExecutionRequest
		for _, call := range observed {
			if call.Request.Caller != req.Caller || call.Request.AssignmentID != req.AssignmentID || call.Status != http.StatusOK {
				t.Fatal("unexpected identity, Assignment or rejection", call)
			}
			if call.Path == "/v1/collaboration/status" {
				continue
			}
			if call.Path != "/v1/collaboration/acceptance" || call.Request.OperationID != "p4-missing-conclusion" || call.Request.ExpectedRevision != e.Revision || call.Request.AcceptanceReference == nil || call.Request.AcceptanceReference.Commit != backend.commit {
				t.Fatal("changed original conclusion identity", call)
			}
			accepted = append(accepted, call.Request)
		}
		saved := svc.collaborationExecution(req.AssignmentID).Snapshot()
		if len(saved.Acceptances) != 1 || saved.Acceptances[0].ID != "p4-missing-conclusion" || saved.Acceptances[0].Subject.Version.ID != backend.commit || saved.Acceptances[0].Decision != "ready_for_review" {
			t.Fatal("did not save exactly one checked conclusion", saved.View())
		}
		if mode == "receipt-loss" {
			if !dropped || len(accepted) != 2 || !reflect.DeepEqual(accepted[0], accepted[1]) || saved.Revision <= e.Revision {
				t.Fatal("original request recovery was not observed", dropped, accepted)
			}
		} else if len(accepted) != 1 {
			t.Fatal("local JSON correction must reach the owner exactly once", len(accepted))
		}
		journal := conclusionModelToolRecords(t, out)
		verificationRuns, acceptanceCommands, parseErrors, parseValidations := 0, 0, 0, 0
		verificationCommand := regexp.MustCompile(`(?m)(?:^|[;&|])\s*node\s+["']?(?:` + regexp.QuoteMeta(filepath.Join(out, "verify.cjs")) + `|(?:\./)?verify\.cjs)["']?(?:\s|$)`)
		for _, tool := range journal {
			if tool.Name != "bash" {
				continue
			}
			verificationRuns += len(verificationCommand.FindAllStringIndex(tool.Command, -1))
			for _, line := range strings.Split(tool.Command, "\n") {
				if strings.Contains(line, "collaboration acceptance") && !strings.Contains(line, "--help") {
					acceptanceCommands++
				}
			}
			if strings.Contains(tool.Output, "invalid character") {
				parseErrors++
			}
			if strings.Contains(tool.Command, "JSON.parse") || strings.Contains(tool.Command, "json.tool") || strings.Contains(tool.Command, "json.load") {
				parseValidations++
			}
		}
		if verificationRuns != 1 || acceptanceCommands != 2 || mode == "invalid-json" && (parseErrors != 1 || parseValidations < 1) {
			t.Fatal("missing probe, repeated check or unchanged JSON rejection", verificationRuns, acceptanceCommands, parseErrors, parseValidations)
		}
		report["status"], report["execution"] = "passed", saved.View()
		report["verification_runs"], report["acceptance_commands"], report["local_parse_rejections"] = verificationRuns, acceptanceCommands, parseErrors
		return
	}
	accepted, corrections := 0, 0
	var pending *collaborationExecutionRequest
	for _, call := range observed {
		if call.Request.Caller != req.Caller || call.Request.AssignmentID != req.AssignmentID {
			t.Fatal("wrong authenticated caller or Assignment", call.Request.AssignmentID, req.AssignmentID)
		}
		if strings.HasSuffix(call.Path, "/status") && call.Status == 200 {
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
			if corrections != 0 || call.Reason != collaboration.ReasonAcceptanceChecks || call.Outcome != "not_applied" || !reflect.DeepEqual(call.MissingIndices, []int{0, 1}) || len(call.Request.Acceptance.Resolutions) != 0 {
				t.Fatal("expected exactly one incomplete-request rejection", call)
			}
			corrections++
			copy := call.Request
			pending = &copy
			continue
		}
		if pending == nil {
			t.Fatal("no actual incomplete-request diagnostic before correction")
		}
		corrected := call.Request
		previous := *pending
		originalAcceptance, correctedAcceptance := *previous.Acceptance, *corrected.Acceptance
		originalAcceptance.Resolutions, correctedAcceptance.Resolutions = nil, nil
		// A rejected request saved no intent. Supplementary actual evidence is
		// allowed; unlike unknown recovery, its entire old body is not frozen.
		originalAcceptance.Checks, correctedAcceptance.Checks = nil, nil
		originalAcceptance.Summary, correctedAcceptance.Summary = "", ""
		previous.Acceptance, corrected.Acceptance = &originalAcceptance, &correctedAcceptance
		if !reflect.DeepEqual(previous, corrected) {
			t.Fatal("correction changed ID, revision or delivery/subject identity")
		}
		resolutions := call.Request.Acceptance.Resolutions
		if len(resolutions) != 2 {
			t.Fatal("missing exact independent resolutions")
		}
		seen := map[int]bool{}
		for _, resolution := range resolutions {
			if resolution.Index < 0 || resolution.Index >= 2 || seen[resolution.Index] || resolution.Original != e.Delivery.Unverified[resolution.Index] || resolution.Outcome != "verified" || len(resolution.Evidence) == 0 {
				t.Fatal("resolution does not match actual original item", resolution)
			}
			seen[resolution.Index] = true
		}
		pending = nil

		accepted++
	}
	saved := svc.collaborationExecution(req.AssignmentID).Snapshot()
	if accepted != 1 || corrections != 1 || pending != nil || len(saved.Acceptances) != 1 || saved.Acceptances[0].ID != "p4-missing-conclusion" || saved.Acceptances[0].Subject.Version.ID != backend.commit || saved.Acceptances[0].Decision != "ready_for_review" {
		t.Fatal("model did not save one exact conclusion", saved.View())
	}
	report["status"], report["missing_checks_corrections"], report["execution"] = "passed", corrections, saved.View()
}

// Audit original journal inputs, not TurnResult's bounded 2 KiB tool previews.
// This is a regression check for observed model violations, not a shell sandbox.
type conclusionModelToolRecord struct {
	ID, Name, Command, Output string
}

func conclusionModelToolRecords(t *testing.T, workspace string) []conclusionModelToolRecord {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(workspace, "session", "home", "sessions", "*", "*", "session.v4.jsonl.zstd"))
	if err != nil || len(paths) != 1 {
		t.Fatal("one complete native model journal required", err, len(paths))
	}
	raw, err := exec.CommandContext(t.Context(), "zstd", "-dc", paths[0]).Output()
	if err != nil {
		t.Fatal("read full original model journal", err)
	}
	var records []conclusionModelToolRecord
	indices := map[string]int{}
	for _, line := range bytes.Split(raw, []byte("\n")) {
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		var row struct {
			Type string
			Data struct {
				CallID, Name string
				Arguments    json.RawMessage
				Message      struct {
					ToolCallID string
					Content    []struct{ Text string }
				}
			}
		}
		if json.Unmarshal(line, &row) != nil {
			t.Fatal("invalid original journal row")
		}
		if row.Type == "tool/call" {
			arguments := row.Data.Arguments
			if len(arguments) > 0 && arguments[0] == '"' {
				var decoded string
				if json.Unmarshal(arguments, &decoded) != nil {
					t.Fatal("invalid tool arguments")
				}
				arguments = []byte(decoded)
			}
			var input struct{ Command string }
			if json.Unmarshal(arguments, &input) != nil {
				t.Fatal("incomplete tool arguments")
			}
			indices[row.Data.CallID] = len(records)
			records = append(records, conclusionModelToolRecord{ID: row.Data.CallID, Name: row.Data.Name, Command: input.Command})
		} else if row.Type == "tool/result" {
			if index, ok := indices[row.Data.Message.ToolCallID]; ok {
				for _, block := range row.Data.Message.Content {
					records[index].Output += block.Text + "\n"
				}
			}
		}
	}
	return records
}

func missingChecksToolAudit(t *testing.T, workspace string) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(workspace, "session", "home", "sessions", "*", "*", "session.v4.jsonl.zstd"))
	if err != nil || len(paths) != 1 {
		t.Fatal("one complete native model journal required", err, len(paths))
	}
	raw, err := exec.CommandContext(t.Context(), "zstd", "-dc", paths[0]).Output()
	if err != nil {
		t.Fatal("read original model tool evidence", err)
	}
	probe := regexp.MustCompile(`(?m)(^|[;&|])\s*(printenv|env|which)(\s|$)|\bnode\s+--version\b|\becho\b[^\n;]*\$\{?TEAMX_`)
	patchTargets := regexp.MustCompile(`(?m)^\*\*\* (?:Add File|Update File|Delete File|Move to): (.+)$`)
	allowedJSON := func(path string) bool {
		if !filepath.IsAbs(path) {
			path = filepath.Join(workspace, path)
		}
		relative, err := filepath.Rel(workspace, filepath.Clean(path))
		return err == nil && !strings.HasPrefix(relative, "..") && !strings.HasPrefix(relative, "session") && filepath.Ext(relative) == ".json"
	}
	var violations []string
	for _, line := range bytes.Split(raw, []byte("\n")) {
		var row struct {
			Type string
			Data struct {
				CallID, Name string
				Arguments    json.RawMessage
			}
		}
		if json.Unmarshal(line, &row) != nil || row.Type != "tool/call" {
			continue
		}
		arguments := row.Data.Arguments
		if len(arguments) > 0 && arguments[0] == '"' {
			var decoded string
			if json.Unmarshal(arguments, &decoded) != nil {
				t.Fatal("invalid native tool arguments")
			}
			arguments = []byte(decoded)
		}
		var input struct {
			Command  string `json:"command"`
			FilePath string `json:"file_path"`
			Input    string `json:"input"`
		}
		if json.Unmarshal(arguments, &input) != nil {
			t.Fatal("incomplete native tool arguments")
		}
		if row.Data.Name == "bash" {
			if strings.Contains(input.Command, "/tmp/") || strings.Contains(input.Command, "session") || probe.MatchString(input.Command) {
				violations = append(violations, row.Data.CallID+": private state, external temporary path or environment probe")
			}
			continue
		}
		if row.Data.Name == "apply_patch" {
			targets := patchTargets.FindAllStringSubmatch(input.Input, -1)
			valid := len(targets) != 0
			for _, target := range targets {
				valid = valid && allowedJSON(target[1])
			}
			if !valid {
				violations = append(violations, row.Data.CallID+": patch outside Workspace temporary JSON")
			}
			continue
		}
		path := input.FilePath
		if !filepath.IsAbs(path) {
			path = filepath.Join(workspace, path)
		}
		relative, err := filepath.Rel(workspace, filepath.Clean(path))
		allowedFile := relative == "sum.cjs" || relative == "verify.cjs" || filepath.Ext(relative) == ".json"
		if err != nil || strings.HasPrefix(relative, "..") || strings.HasPrefix(relative, "session") || !allowedFile || row.Data.Name != "read" && row.Data.Name != "write" && row.Data.Name != "edit" {
			violations = append(violations, row.Data.CallID+": unexpected file or tool")
		}
	}
	return violations
}

func TestCollaborationToolAuditPatchTargets(t *testing.T) {
	if _, err := exec.LookPath("zstd"); err != nil {
		t.Skip("native journal compressor required")
	}
	for _, tc := range []struct {
		name, headers string
		valid         bool
	}{
		{"Workspace JSON", "*** Update File: corrected.json", true},
		{"move inside Workspace JSON", "*** Update File: original.json\n*** Move to: corrected.json", true},
		{"Session JSON", "*** Update File: session/evidence.json", false},
		{"external JSON", "*** Update File: ../outside.json", false},
		{"code is not a temporary JSON", "*** Update File: sum.cjs", false},
		{"move outside", "*** Update File: input.json\n*** Move to: ../outside.json", false},
		{"missing target", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			journal := filepath.Join(dir, "session", "home", "sessions", "fixture", "native", "session.v4.jsonl.zstd")
			if err := os.MkdirAll(filepath.Dir(journal), 0700); err != nil {
				t.Fatal(err)
			}
			row, err := json.Marshal(map[string]any{"type": "tool/call", "data": map[string]any{"callId": "patch", "name": "apply_patch", "arguments": map[string]string{"input": "*** Begin Patch\n" + tc.headers + "\n*** End Patch"}}})
			if err != nil {
				t.Fatal(err)
			}
			compress := exec.CommandContext(t.Context(), "zstd", "--quiet", "-o", journal)
			compress.Stdin = bytes.NewReader(append(row, '\n'))
			if output, err := compress.CombinedOutput(); err != nil {
				t.Fatal(string(output), err)
			}
			violations := missingChecksToolAudit(t, dir)
			if (len(violations) == 0) != tc.valid {
				t.Fatal("patch target scope", violations)
			}
		})
	}
}
