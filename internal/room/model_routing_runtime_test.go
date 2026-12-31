//go:build e2e

package room

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/builtin/modelrouting/opencsg"
	"github.com/go-aie/teamx/extension"
	"github.com/go-aie/teamx/internal/app/extensions"
	"github.com/go-aie/teamx/internal/modelrouting"
	"github.com/go-aie/teamx/internal/testutil"
)

// Only the upstream and its matching base URL are test-specific. Both the
// probe and the Room start the installed DSH with the production patch.
func TestAutoRoutingManagedRoom(t *testing.T) {
	if os.Getenv("TEAMX_AUTO_ROUTING_RUNTIME") != "1" || os.Getenv("TEAMX_DSH_BINARY_PATH") == "" {
		t.Skip("explicit local DSH required")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	installation, err := testutil.InstalledDSH(ctx)
	if err != nil {
		t.Fatal(err)
	}
	selected, err := extension.Compose(opencsg.Extension())
	if err != nil {
		t.Fatal(err)
	}
	plugin := extensions.Routing(selected)
	gateway, requests := routingGateway(t)
	plugin.BaseURL = gateway + "/v1"
	home := t.TempDir()
	args, _ := json.Marshal(installation.BinaryArgs)
	path := writeStartupConfig(t, home, fmt.Sprintf("[runtime.dsh]\nbinary_path = %q\nbinary_args = %s\n[models]\nschema_version = 1\n", installation.BinaryPath, args))
	deployment := personalDeployment(nil)
	deployment.factories.routing = plugin
	info, stop := startTestServer(t, []string{"--home", home, "--setup-model"}, serverOptions{deployment: &deployment})
	client := serverTestCLI(t, home, info.Endpoint)
	params := ModelParameters{Protocol: plugin.Protocol, ModelID: "auto", BaseURL: plugin.BaseURL, AutoProfile: "balanced"}
	entry := setupRoutedModel(t, ctx, client, plugin, params, "local-test")
	stop()
	checkRoutedReceipt(t, home, entry, plugin, installation.Version)
	restart := func() *roomManager {
		config, err := loadStartupConfig(path, true)
		if err != nil {
			t.Fatal(err)
		}
		config.routing = plugin
		config.Runtime.ManagedModels = true
		m := directTestManager(t, filepath.Join(home, "data"), config.Runtime)
		m.settings = newSystemSettings(config)
		m.config.models, err = loadModelExecution(config)
		if err != nil {
			t.Fatal(err)
		}
		m.modelControl, err = newModelController(ctx, m, config, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := m.modelControl.prepareRuntimeProfiles(ctx); err != nil {
			t.Fatal(err)
		}
		m.factory = newService
		return m
	}
	m := restart()
	room := createDirectConversation(t, m, directSelection("routed-member"))
	member := modelMember(t, m, room)
	svc := openRoomOK(t, m, room, "routed-open")
	checkProfile := func(want string) {
		t.Helper()
		rec := httptest.NewRecorder()
		m.serveModels(rec, httptest.NewRequest(http.MethodGet, "/v1/models", nil))
		var view struct {
			Members []modelMemberView `json:"members"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
			t.Fatal(err)
		}
		for _, v := range view.Members {
			if v.MemberIdentity == member && v.Actual != nil && v.Actual.AutoProfile == want {
				return
			}
		}
		t.Fatalf("missing frozen profile %s", want)
	}
	post := func(n uint64) MemberStatus {
		managedPost(t, m, svc, fmt.Sprintf("routed-%d", n))
		return waitMember(t, ctx, svc.target(member.MembershipID), member, func(s MemberStatus) bool { return !s.Active && (s.Agent.TurnNumber >= n || s.Paused) })
	}
	if status := post(1); status.Paused || requests.Load() != 5 {
		t.Fatal("tool turn failed")
	}
	checkProfile("balanced")
	entry.AutoProfile = "economy"
	failed := modelChange(t, m.modelControl, modelChangeInput{Kind: "save", Entry: entry})
	if failed.Committed || !strings.Contains(failed.Message, "重定向") || m.config.models.catalog().Entries[0].AutoProfile != "balanced" {
		t.Fatal("redirect changed model", failed.Message)
	}
	entry.AutoProfile = "quality"
	change := modelChange(t, m.modelControl, modelChangeInput{Kind: "save", Entry: entry})
	requireModelComplete(t, change)
	var workspace string
	for _, affected := range change.Members {
		if !affected.Rotate || affected.Target.Profile.Model.AutoProfile != "quality" {
			t.Fatal("default model change did not rotate a dependent member to quality")
		}
		if affected.MemberIdentity == member {
			workspace = affected.Target.Profile.Workspace
		}
	}
	if workspace == "" {
		t.Fatalf("profile change did not rotate the member (%d affected)", len(change.Members))
	}
	if status := post(2); status.Paused || requests.Load() != 10 {
		t.Fatal("rotated turn failed")
	}
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	m = restart()
	svc = openRoomOK(t, m, room, "routed-reopen")
	checkProfile("quality")
	failedTurn := post(3)
	if !failedTurn.Paused || failedTurn.Agent.Turn == nil || !strings.Contains(failedTurn.Agent.Turn.Error, "redirect rejected") || requests.Load() != 12 {
		t.Fatal("member redirect not reported or request replayed")
	}
	agentDir := filepath.Join(m.roomDir(room.RoomID), "agents", member.MembershipID)
	diagnostic, ok := savedToolDiagnostic(agentDir)
	completed := 0
	for _, tool := range diagnostic.Tools {
		if tool.Status == "completed" && strings.Contains(tool.Output, "ROUTED_TOOL_OK") {
			completed++
		}
	}
	if !ok || completed != 1 || !failedTurn.SessionResetRequired || failedTurn.Rotation != nil && failedTurn.Rotation.Phase != "completed" {
		t.Fatalf("tool or settlement evidence missing: %v, %d, reset=%t", ok, completed, failedTurn.SessionResetRequired)
	}
	if _, err := svc.control(ctx, apiRequest{AgentID: member.AgentID, MembershipID: member.MembershipID}, "enable"); err != nil {
		t.Fatal(err)
	}
	if status := post(4); status.Paused || requests.Load() != 13 {
		t.Fatal("new generation failed")
	}
	entry.AutoProfile = "economy"
	incomplete := modelChange(t, m.modelControl, modelChangeInput{Kind: "save", Entry: entry})
	if incomplete.Committed || !strings.Contains(incomplete.Message, "路由标识") || requests.Load() != 16 || m.config.models.catalog().Entries[0].AutoProfile != "quality" {
		t.Fatal("missing routing evidence", incomplete.Message)
	}
	if err := m.close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(workspace, "routed.txt"))
	if err != nil || string(data) != "xx" {
		t.Fatal("missing or replayed tool", err)
	}
}

func setupRoutedModel(t *testing.T, ctx context.Context, client cliClient, plugin modelrouting.Plugin, params ModelParameters, key string) modelEntry {
	t.Helper()
	var setup struct {
		Routing      *modelRoutingView `json:"model_routing"`
		RuntimeEpoch string            `json:"runtime_epoch"`
		Writable     bool              `json:"writable"`
		Required     bool              `json:"setup_required"`
		Operation    *setupOperation   `json:"operation"`
	}
	if err := client.request(ctx, "/v1/setup", nil, &setup); err != nil || !setup.Required || !setup.Writable || !reflect.DeepEqual(setup.Routing, modelRoutingOptions(plugin)) {
		t.Fatal("missing first-use routing options", err)
	}
	input := setupModelInput{RequestID: "routed-first-use", RuntimeEpoch: setup.RuntimeEpoch, APIKey: key, ModelParameters: params}
	var operation setupOperation
	if err := client.request(ctx, "/v1/setup/model", input, &operation); err != nil {
		t.Fatal(err)
	}
	if operation.ID != input.RequestID {
		t.Fatal("unexpected setup operation")
	}
	for setup.Required {
		select {
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		case <-time.After(100 * time.Millisecond):
		}
		if err := client.request(ctx, "/v1/setup", nil, &setup); err != nil {
			// The setup Space stops before its replacement starts. Poll only
			// the read-only status during that interval, never resubmit.
			if strings.HasPrefix(err.Error(), "space_unavailable:") {
				continue
			}
			t.Fatal(err)
		}
		if setup.Operation != nil && setup.Operation.ID != input.RequestID {
			t.Fatal("setup operation changed")
		}
		if setup.Operation != nil && setup.Operation.Status == "failed" {
			t.Fatal(setup.Operation.Code)
		}
	}
	return readRoutedModel(t, ctx, client, plugin, params)
}

func readRoutedModel(t *testing.T, ctx context.Context, client cliClient, plugin modelrouting.Plugin, params ModelParameters) modelEntry {
	t.Helper()
	var models struct {
		Routing *modelRoutingView `json:"model_routing"`
		Catalog modelCatalog      `json:"catalog"`
		States  map[string]struct {
			Credential bool `json:"credential_configured"`
			Validated  bool `json:"validated"`
		} `json:"entry_states"`
	}
	if err := client.request(ctx, "/v1/models", nil, &models); err != nil || !models.States["daily"].Validated || !models.States["daily"].Credential || !reflect.DeepEqual(models.Routing, modelRoutingOptions(plugin)) {
		t.Fatal("routing proof lost on Space activation", err)
	}
	if len(models.Catalog.Entries) != 1 || models.Catalog.Default != "daily" || models.Catalog.Entries[0].ID != "daily" || !reflect.DeepEqual(models.Catalog.Entries[0].ModelParameters, params) {
		t.Fatal("activated model differs from requested route or budget")
	}
	return models.Catalog.Entries[0]
}

func checkRoutedReceipt(t *testing.T, home string, entry modelEntry, plugin modelrouting.Plugin, version string) {
	t.Helper()
	var receipt modelValidation
	path := filepath.Join(home, "model-validations", entry.executionDigest()+".json")
	if err := readSnapshot(path, &receipt, maxPrivateFileBytes); err != nil {
		t.Fatal("missing probe receipt", err)
	}
	if !currentValidation(entry, receipt, plugin) || receipt.EntryID != entry.ID ||
		receipt.Revision != entry.Revision || receipt.Result.Identity.Version != version {
		t.Fatal("probe receipt does not match model, routing plugin or DSH version")
	}
}

// The request sequence is checked at the HTTP boundary, independently of
// the plugin's own receipt. Only synthetic ordinals are written to test logs.
func routingGateway(t *testing.T) (string, *atomic.Int32) {
	type step struct {
		profile       string
		session, turn int
		response      string
	}
	steps := []step{
		{"balanced", 0, 0, "text"}, {"balanced", 1, 0, "probe"}, {"balanced", 1, 2, "receipt"},
		{"balanced", 0, 0, "bash"}, {"balanced", 4, 4, "ok"},
		{"economy", 0, 0, "redirect"},
		{"quality", 0, 0, "text"}, {"quality", 7, 0, "probe"}, {"quality", 7, 8, "receipt"},
		{"quality", 0, 0, "ok"},
		{"quality", 0, 0, "bash"}, {"quality", 11, 11, "redirect"},
		{"quality", 0, 0, "ok"},
		{"economy", 0, 0, "text"}, {"economy", 14, 0, "probe"}, {"economy", 14, 0, "receipt"},
	}
	id := func(prefix string, n int) string {
		if n == 0 {
			return ""
		}
		return fmt.Sprintf("%s_%032x", prefix, n)
	}
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer local-test" {
			t.Error("wrong credential")
			w.WriteHeader(401)
			return
		}
		p, s, u := r.Header.Get("CSG-Router-Auto-Profile"), r.Header.Get("CSG-Router-Session-Id"), r.Header.Get("CSG-Router-Turn-Id")
		if r.URL.Path != "/v1/chat/completions" {
			if p+s+u != "" || (r.URL.Path != "/v1/tools/search" && r.URL.Path != "/v1/tools/fetch") {
				t.Error("unexpected destination or leaked routing headers")
			}
			fmt.Fprint(w, `{"results":[],"content":"example"}`)
			return
		}
		n := int(requests.Add(1))
		if n > len(steps) {
			t.Error("unexpected replay")
			w.WriteHeader(400)
			return
		}
		want := steps[n-1]
		var req struct {
			Model    string
			Messages []struct {
				Role    string
				Content any
			}
			Tools []struct{ Function struct{ Name string } }
		}
		if json.NewDecoder(r.Body).Decode(&req) != nil || req.Model != "auto" || len(req.Messages) == 0 || p != want.profile || s != id("ses", want.session) || u != id("turn", want.turn) {
			t.Errorf("request %d: model or routing mismatch", n)
			w.WriteHeader(400)
			return
		}
		t.Logf("request %d: %s S%d T%d %s", n, p, want.session, want.turn, want.response)
		last := req.Messages[len(req.Messages)-1]
		if n == 11 { // First member request after restart.
			var restored bool
			for _, message := range req.Messages {
				if message.Role == "assistant" && message.Content == "ROUTED_OK" {
					restored = true
				}
			}
			if !restored {
				t.Error("previous native conversation missing on resume")
			}
		}
		if want.response == "probe" && (len(req.Tools) != 1 || req.Tools[0].Function.Name != "teamx_probe") {
			t.Error("probe isolation lost")
		}
		if (want.turn != 0 || want.response == "receipt") && last.Role != "tool" {
			t.Error("missing tool result")
		}
		if want.turn != 0 && want.response != "receipt" && !strings.Contains(fmt.Sprint(last.Content), "ROUTED_TOOL_OK") {
			t.Error("member tool failed")
		}
		session := want.session
		if session == 0 {
			session = n
		}
		w.Header().Set("CSG-Router-Session-Id", id("ses", session))
		if n != 15 { // Omit the Turn on the last probe’s tool request.
			w.Header().Set("CSG-Router-Turn-Id", id("turn", n))
		}
		finish := "stop"
		delta := map[string]any{"role": "assistant", "content": "ROUTED_OK"}
		switch want.response {
		case "redirect":
			w.Header().Set("Location", "/rejected")
			w.WriteHeader(307)
			return
		case "text":
			delta["content"] = "TEAMX_TEXT_OK"
		case "receipt":
			delta["content"] = last.Content
		case "bash", "probe":
			name, args := "teamx_probe", "{}"
			if want.response == "bash" {
				name, args = "bash", `{"command":"printf x >> routed.txt && printf ROUTED_TOOL_OK","description":"local routing check"}`
			}
			finish = "tool_calls"
			delta = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": fmt.Sprintf("call-%d", n), "type": "function", "function": map[string]any{"name": name, "arguments": args}}}}
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, choice := range []any{map[string]any{"index": 0, "delta": delta, "finish_reason": nil}, map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": finish}} {
			data, _ := json.Marshal(map[string]any{"id": "local", "object": "chat.completion.chunk", "model": "auto", "choices": []any{choice}})
			fmt.Fprintf(w, "data: %s\n\n", data)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	t.Cleanup(server.Close)
	return server.URL, &requests
}
