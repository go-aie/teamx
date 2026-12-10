//go:build integration || e2e

package room

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/inputstream"
)

// Real model and DSH/ACP, production CLI and formal input, controlled Gmail.
// Google sample evidence is separate and remains bounded by its opt-in test.
func TestGmailLabelSelectionRealDSHContinuation(t *testing.T) {
	config, out := os.Getenv("TEAMX_GMAIL_SELECTION_MODEL_CONFIG"), os.Getenv("TEAMX_GMAIL_SELECTION_MODEL_OUTPUT")
	if config == "" {
		t.Skip("explicit real DSH model configuration required")
	}
	if !filepath.IsAbs(config) || !filepath.IsAbs(out) {
		t.Fatal("absolute model config and fresh output required")
	}
	if e := os.Mkdir(out, 0700); e != nil {
		t.Fatal(e)
	}
	modelCfg, e := loadStartupConfig(config, true)
	if e != nil || modelCfg.Models == nil || modelCfg.Runtime == nil {
		t.Fatal("configured runtime and model required", e)
	}
	model, e := modelCfg.Models.resolve(modelSelection{Mode: "default"})
	if e != nil {
		t.Fatal(e)
	}
	credentials, e := newModelCredentials(filepath.Dir(config))
	if e != nil {
		t.Fatal(e)
	}
	credential, e := credentials.get(model.CredentialRef)
	if e != nil {
		t.Fatal(e)
	}
	legacy := os.Getenv("TEAMX_GMAIL_SELECTION_MODEL_PATH") == "legacy"
	t.Setenv("USER", humanCaller.ID)
	var server *httptest.Server
	var notificationWrites atomic.Int32
	var callsMu sync.Mutex
	calls := map[string]int{}
	m, svc, member, req, _ := gmailSelectionFixtureWithInputs(t, true, true, func(m *roomManager, svc *service) {
		server = browserTestServer(t, m, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if strings.HasPrefix(r.URL.Path, "/v1/platforms/") {
				callsMu.Lock()
				calls[r.URL.Path]++
				callsMu.Unlock()
			}
			if r.URL.Path == "/v1/platforms/member/notifications" {
				notificationWrites.Add(1)
			}
			m.ServeHTTP(w, r)
		}))
	})
	defer server.Close()
	m.config.endpoint = server.URL
	svc.endpoint = server.URL
	cli := productionFixtureCLI(t)
	access := m.config.access
	execution, revoke, e := access.issueExecution(executionBinding{ServiceInfo: svc.info, Caller: member.Caller})
	if e != nil {
		t.Fatal(e)
	}
	defer revoke()
	report := map[string]any{"status": "failed", "real_dsh": true, "model": model.ModelID, "gmail": "controlled metadata", "remote_writes": 0}
	report["legacy_complete_request"] = legacy
	defer func() {
		callsMu.Lock()
		defer callsMu.Unlock()
		report["request_counts"] = calls
		data, _ := json.MarshalIndent(report, "", "  ")
		_ = os.WriteFile(filepath.Join(out, "report.json"), data, 0600)
	}()
	opts := dsh.Options{BinaryPath: modelCfg.Runtime.DSH.BinaryPath, BinaryArgs: modelCfg.Runtime.DSH.BinaryArgs, Artifact: modelCfg.Runtime.DSH.Artifact, Workspace: out, Model: model.materialize(), Credential: credential, ExecutionToken: execution, Limits: dsh.Limits{TurnTimeout: 2 * time.Minute}, ToolEnv: map[string]string{"TEAMX_CLI": cli, "TEAMX_ENDPOINT": server.URL, "TEAMX_ROOM_ID": req.RoomID, "TEAMX_ROOM_INSTANCE": req.RoomInstance, "TEAMX_SERVICE_EPOCH": svc.info.ServiceEpoch, "TEAMX_AGENT_ID": member.Caller.ID, "TEAMX_MEMBERSHIP_ID": member.Caller.MembershipID}}
	var continuationToken string
	run := func(name, instructions, prompt string, options dsh.Options) dsh.TurnResult {
		t.Helper()
		options.StateDir = filepath.Join(out, name)
		options.Instructions = instructions
		ctx, cancel := context.WithTimeout(t.Context(), 3*time.Minute)
		defer cancel()
		session, e := dsh.Open(ctx, options)
		if e != nil {
			t.Fatal("real DSH open", e)
		}
		if options.InputBridge {
			binding, _ := json.Marshal(map[string]string{"token": continuationToken, "endpoint": server.URL})
			path := filepath.Join(options.StateDir, "input-execution.json")
			if e := os.WriteFile(path, binding, 0600); e != nil {
				t.Fatal(e)
			}
			defer os.Remove(path)
		}
		result, e := session.Run(ctx, prompt)
		closeCtx, stop := context.WithTimeout(context.Background(), 20*time.Second)
		ce := session.Close(closeCtx)
		stop()
		data, _ := json.Marshal(result)
		_ = os.WriteFile(filepath.Join(out, name+"-result.json"), data, 0600)
		if e != nil || ce != nil {
			t.Fatal("real DSH run", e, ce)
		}
		for _, call := range result.Tools {
			if call.Status == "failed" || strings.Contains(call.Output, "flag provided but not defined:") || strings.Contains(call.Output, "invalid room request") {
				t.Fatal("model command failed or guessed parameters", name, call.Title)
			}
		}
		return result
	}
	payload, _ := json.Marshal(map[string]any{"operation_id": req.OperationID, "source_seq": req.SourceSeq, "input": req.Input, "draft": req.Draft})
	first := run("create", unifiedAgentGuide()+"\nYou are the bound TeamX member. Use only the inherited \"$TEAMX_CLI\" environment variable for platform commands; do not overwrite it, use a system-installed teamx or invoke a skill tool. Read \"$TEAMX_CLI\" platforms skill --provider gmail --topic selection. Follow the user's original request and exact observed data. Create exactly one Gmail label selection card using the supplied original operation ID/source unchanged and frozen context/native draft, --notify inbox. Do not generate another ID. Do not submit or configure before the human chooses. Do not inspect other files, network, tools, credentials or mail; no other shell commands, web or delegation. End the turn once the card start receipt is confirmed.", "用户要求通过 Gmail 标签卡片选择接收规则，并保持暂停。Use this exact observed input and native initial draft to create the card:\n"+string(payload), opts)
	m.mu.Lock()
	created, err := m.readPlatformSelectionLocked(req.OperationID)
	m.mu.Unlock()
	if err != nil || created.Status != "waiting" {
		t.Fatal("model did not create the original card", err)
	}
	report["model_created_card"] = true
	report["creation_tool_calls"] = len(first.Tools)
	s := selectionCall(t, m, "status", selectionQuery(req, false), false)
	runGmailSelectionBrowser(t, server.URL, s, "opaque-work", filepath.Join(out, "browser"), false)
	m.deliverConnectNotifications(t.Context())
	snapshot, e := svc.store.LoadRoom()
	if e != nil {
		t.Fatal(e)
	}
	id := member.member()
	if e := svc.store.SaveAgent(AgentSnapshot{Version: formatVersion, MemberIdentity: id, InputStateRef: "input-state.json", TurnNumber: 1, Turn: &TurnRecord{Number: 1, Status: "running", SnapshotSeq: snapshot.LatestSeq}}); e != nil {
		t.Fatal(e)
	}
	storage, e := svc.inputStorage(id)
	if e != nil {
		t.Fatal(e)
	}
	reader, e := newInputSession(t.Context(), svc, storage, "gmail-selection-model", 1, false, func(ctx context.Context) error { return ctx.Err() })
	if e != nil {
		t.Fatal(e)
	}
	inputToken, revokeInput, e := access.issueInputBinding(reader)
	if e != nil {
		t.Fatal(e)
	}
	defer revokeInput()
	initial, revokeInitial := issueInboxCredential(t, access, svc, id, false)
	defer revokeInitial()
	opts.InputBridge = true
	opts.MCPServers = []dsh.MCPHTTPServer{mcpHTTPConfiguration(server.URL, initial)}
	opts.ToolEnv["TEAMX_INPUT_CONTRACT"] = inputstream.Contract
	continuationToken = inputToken

	catalog, e := reader.catalog(t.Context())
	if e != nil {
		t.Fatal(e)
	}
	directory, _, e := catalog.Directory()
	if e != nil {
		t.Fatal(e)
	}
	reader.rememberDirectory(directory)
	raw, _ := json.Marshal(directory)
	workflow := "query the original selection status from result_ref and follow that workflow to save or recover its original member receipt."
	if legacy {
		// Exercise the pre-C3a documented request without an old binary, different
		// model or changed service contract. This is comparison-only test input.
		workflow = "For this legacy comparison run, use the still-supported complete request instead of the new shortcut: query the original selection, inspect its deterministic application member receipt, and if absent merge only draft.native.label_filter into input.context.base_config. Call member notifications with --platform-id ID --platform-version V --notification-version FROZEN_VERSION --operation-id APPLICATION_ID --source-seq ORIGINAL_HUMAN_SEQ --notification-channel messages --notification-config COMPLETE_CONFIRMED_JSON --selection-operation-id SELECTION_ID --selection-result-version 1. Keep all original frozen values. Do not use --from-selection in this legacy comparison."
	}
	second := run("continue", "You are the original TeamX member continuing a human-confirmed Gmail label selection. First formally read the Room stream using inbox_read and locate user_selection/result_ref. Read the selected Gmail selection workflow with \"$TEAMX_CLI\" platforms skill --provider gmail --topic selection; "+workflow+" Preserve paused state. Verify actual completed member receipt and acknowledge that exact selection result. No second human confirmation. No other settings, platforms, mail reads, shell operations, network, files, web or delegation. Use only the formal input MCP tools and inherited \"$TEAMX_CLI\" platform commands required for this step. End privately with GMAIL_LABEL_SELECTION_APPLIED after actual receipt success.\n"+unifiedAgentGuide(), "Input directory (JSON):\n"+string(raw), opts)
	usedShortCommand := false
	usedCompleteCommand := false
	for _, call := range second.Tools {
		usedShortCommand = usedShortCommand || strings.Contains(call.Input, "--from-selection")
		usedCompleteCommand = usedCompleteCommand || strings.Contains(call.Input, "--notification-config")
		if !legacy && (strings.Contains(call.Input, "--notification-config") || strings.Contains(call.Input, "--selection-operation-id")) {
			t.Fatal("model still assembled the complete configuration request")
		}
	}
	if (!legacy && !usedShortCommand) || (legacy && (!usedCompleteCommand || usedShortCommand)) || notificationWrites.Load() != 1 {
		t.Fatal("model did not use the selected comparison path exactly once", notificationWrites.Load())
	}
	report["short_selection_command"] = usedShortCommand
	report["notification_submissions"] = notificationWrites.Load()
	m.mu.Lock()
	applied, e := m.readPlatformMemberLocked(selectionApplicationID(req.OperationID, 1))
	selected, se := m.readPlatformSelectionLocked(req.OperationID)
	m.mu.Unlock()
	if e != nil || se != nil || applied.Status != "completed" || !strings.Contains(second.Text, "GMAIL_LABEL_SELECTION_APPLIED") {
		t.Fatal("model did not apply the confirmed original receipt", e, se)
	}
	view, e := func() (platformSelectionView, error) {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.selectionViewLocked(selected)
	}()
	if e != nil || view.Application.State != "completed" {
		t.Fatal(e)
	}
	state, e := reader.storage.repository.State(reader.execution)
	if e != nil || state.Used != 0 || reader.storage.repository.Barrier(reader.execution) != nil {
		t.Fatal("formal input did not settle", e)
	}
	report["model_applied_confirmed_result"] = true
	report["continuation_tool_calls"] = len(second.Tools)
	report["formal_input_settled"] = true
	runGmailSelectionBrowser(t, server.URL, view, "opaque-work", filepath.Join(out, "browser"), true)
	report["status"] = "passed"
}
