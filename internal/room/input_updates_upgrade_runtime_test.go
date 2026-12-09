//go:build e2e && (darwin || linux)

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
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/testutil"
)

// A real installed Session is settled under the preceding input contract. The
// production service must replace its generation before accepting new inputs.
// No backend.json, digest or settlement evidence is rewritten by the test.
func TestRunningInputUpgradeRuntime(t *testing.T) {
	if os.Getenv("TEAMX_RUNNING_INPUT_SERVICE") != "1" {
		t.Skip("opt-in installed DSH upgrade acceptance")
	}
	out := runningInputOutput(t)
	report := map[string]any{"status": "failed", "external_writes": 0}
	defer runningInputReport(t, out, report)
	ctx, cancel := context.WithTimeout(t.Context(), 120*time.Second)
	defer cancel()
	installation, err := testutil.InstalledDSH(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEAMX_RUNNING_UPGRADE_KEY", "synthetic-upgrade")
	workspace := filepath.Join(out, "workspace")
	if err := os.Mkdir(workspace, 0700); err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	modelServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(io.LimitReader(r.Body, 2<<20))
		n := requests.Add(1)
		if n > 6 {
			http.Error(w, "request budget", 400)
			return
		}
		_ = os.WriteFile(filepath.Join(out, fmt.Sprintf("model-%02d.json", n)), data, 0600)
		var q struct {
			Model    string
			Messages []struct {
				Role    string
				Content json.RawMessage
			}
			Tools []struct{ Function struct{ Name string } }
		}
		_ = json.Unmarshal(data, &q)
		visible := false
		for _, m := range q.Messages {
			if m.Role == "tool" && bytes.Contains(m.Content, []byte("UPGRADE_INPUT")) {
				visible = true
			}
		}
		delta := map[string]any{"role": "assistant", "content": "UPGRADE_OK"}
		finish := "stop"
		if !visible {
			name := ""
			for _, v := range q.Tools {
				if strings.HasSuffix(v.Function.Name, "inbox_read") {
					name = v.Function.Name
				}
			}
			id := MemberIdentity{RoomIdentity: RoomIdentity{RoomID: "design-review", RoomInstance: "room-1"}, AgentID: "A", MembershipID: "generation-A"}
			args, _ := json.Marshal(map[string]any{"stream_ref": roomStreamRef(id)})
			delta = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": fmt.Sprint("read-", n), "type": "function", "function": map[string]any{"name": name, "arguments": string(args)}}}}
			finish = "tool_calls"
		}
		w.Header().Set("Content-Type", "text/event-stream")
		for _, choice := range []any{map[string]any{"index": 0, "delta": delta, "finish_reason": nil}, map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": finish}} {
			chunk, _ := json.Marshal(map[string]any{"id": "upgrade-fixture", "object": "chat.completion.chunk", "model": q.Model, "choices": []any{choice}})
			fmt.Fprintf(w, "data: %s\n\n", chunk)
		}
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer modelServer.Close()
	profile := dshProfile{BinaryPath: installation.BinaryPath, BinaryArgs: installation.BinaryArgs, Workspace: workspace, Instructions: "Only formally read Room inputs with inbox_read and privately report UPGRADE_OK. No files, shell, delegation or external actions.", Model: dsh.ModelConfig{Protocol: "openai-completions", BaseURL: modelServer.URL + "/v1", ModelID: "upgrade-fixture", APIKeyEnv: "TEAMX_RUNNING_UPGRADE_KEY", Compat: dsh.ModelCompat{SupportsDeveloperRole: new(false)}}}
	dir := filepath.Join(out, "room")
	store, err := OpenStore(dir, "design-review")
	if err != nil {
		t.Fatal(err)
	}
	state := historyRoom(1, "UPGRADE_INPUT: read this saved input after upgrading")
	state.InputLog = &roomLogRoot{Version: 1}
	state.IsDirect = true
	if err := store.SaveRoom(state); err != nil {
		t.Fatal(err)
	}
	id := MemberIdentity{RoomIdentity: state.RoomIdentity, AgentID: "A", MembershipID: "generation-A"}
	oldProfile := profile
	if previous := os.Getenv("TEAMX_RUNNING_INPUT_PREVIOUS_RELEASE"); previous != "" {
		if !filepath.IsAbs(previous) {
			t.Fatal("absolute previous release required")
		}
		oldProfile.BinaryPath = filepath.Join(previous, "bin/dsh")
		oldProfile.BinaryArgs = nil
		report["previous_release"] = previous
	}
	oldBackend := dshBackend{store: store, profile: oldProfile}
	opts := adapterOptions(store, id)
	old, err := oldBackend.OpenSession(ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	if err = old.Close(ctx); err != nil {
		t.Fatal(err)
	}
	refPath, _ := store.dshPath(id, "session.json", false)
	var oldRef sessionReference
	if err = readSnapshot(refPath, &oldRef, maxPrivateFileBytes); err != nil {
		t.Fatal(err)
	}
	oldDir := filepath.Join(filepath.Dir(refPath), oldRef.Directory)
	evidence, err := os.ReadFile(filepath.Join(oldDir, "backend.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SaveAgent(AgentSnapshot{Version: formatVersion, MemberIdentity: id, TurnNumber: 1, LastOfferedUnreadSeq: 1, Turn: &TurnRecord{Number: 1, Status: "completed", OfferedUnreadSeq: 1, SnapshotSeq: 1}}); err != nil {
		t.Fatal(err)
	}
	if err := store.saveScheduling(memberScheduling{Version: formatVersion, MemberIdentity: id, Enabled: true, Used: 1}); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	access, _, _ := accessFixture(t)
	access.disabled = true
	bindFixtureAccessSubject(access, humanCaller.ID)
	var serving atomic.Pointer[service]
	var previousToken atomic.Value
	accessHandler := access.wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if svc := serving.Load(); svc != nil {
			svc.ServeHTTP(w, r)
		} else {
			http.Error(w, "starting", 503)
		}
	}))
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mcp" && r.Header.Get("X-Teamx-Call") != "" {
			previousToken.Store(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		}
		accessHandler.ServeHTTP(w, r)
	}))
	endpoint := "http://" + server.Listener.Addr().String()
	access.internal, access.public = endpoint, endpoint
	access.activeListen = server.Listener.Addr().String()
	server.Start()
	defer server.Close()
	cfg := serviceConfig{unifiedInputs: true, persistentScheduling: true, access: access, endpoint: endpoint, cliPath: runningInputCLI(t), maxTurns: 4, inboxMode: "mcp", dshTurnTimeout: time.Minute, dshProfiles: map[string]dshProfile{"fixture-ignore": profile}}
	attach := func(s *service, state RoomSnapshot) error {
		if err := s.loadMembers(state); err != nil {
			return err
		}
		return s.attachMembers(state)
	}
	svc, err := startService(dir, id.RoomID, cfg, attach)
	if err != nil {
		t.Fatal(err)
	}
	serving.Store(svc)
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := svc.close(c); err != nil {
			t.Error(err)
		}
	}()
	if len(svc.recovered) != 1 || svc.recovered[0].backendResume || !strings.Contains(svc.recovered[0].blocked, "requires settled Session rotation") {
		t.Fatal("incompatible old Session bypassed recovery", svc.recovered)
	}
	if err := svc.resumeMembers(ctx); err != nil {
		t.Fatal(err)
	}
	status := waitMember(t, ctx, svc.target(id.MembershipID), id, func(s MemberStatus) bool { return !s.Active && s.Agent.TurnNumber >= 2 })
	if status.Agent.TurnNumber != 2 || status.Agent.Turn.Status != "completed" {
		t.Fatal(status)
	}
	var ref sessionReference
	if err := readSnapshot(refPath, &ref, maxPrivateFileBytes); err != nil {
		t.Fatal(err)
	}
	if ref.Directory == oldRef.Directory {
		t.Fatal("old generation reused")
	}
	after, err := os.ReadFile(filepath.Join(oldDir, "backend.json"))
	if err != nil || !bytes.Equal(evidence, after) {
		t.Fatal("old evidence rewritten", err)
	}
	room, _ := svc.store.LoadRoom()
	if room.Members[0].ReadThrough != 1 {
		t.Fatal("saved input lost", room.Members)
	}
	// Paused unread input survives restart; an old execution cannot consume it.
	if _, err := svc.control(ctx, apiRequest{AgentID: id.AgentID, MembershipID: id.MembershipID}, "pause"); err != nil {
		t.Fatal(err)
	}
	runningInputPost(t, ctx, endpoint, apiRequest{ServiceInfo: svc.info, Caller: humanCaller, ClientMessageID: "before-restart", Text: "UPGRADE_INPUT: still unread at restart"})
	if err := svc.close(ctx); err != nil {
		t.Fatal(err)
	}
	token, ok := previousToken.Load().(string)
	if !ok || token == "" {
		t.Fatal("execution token was not observed")
	}
	checkOldToken := func() {
		req, _ := http.NewRequestWithContext(ctx, "POST", endpoint+"/v1/agent/input-updates", strings.NewReader(`{"after_seq":"0"}`))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != 401 {
			t.Fatal("closed execution remained valid", resp.StatusCode)
		}
	}
	checkOldToken()
	// A second real service start retains the migrated generation and cursor.
	second, err := startService(dir, id.RoomID, cfg, attach)
	if err != nil {
		t.Fatal(err)
	}
	serving.Store(second)
	checkOldToken()
	defer func() {
		c, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if err := second.close(c); err != nil {
			t.Error(err)
		}
	}()
	if err := second.resumeMembers(ctx); err != nil {
		t.Fatal(err)
	}
	recovered, _ := second.store.LoadRoom()
	var restartedRef sessionReference
	if err := readSnapshot(refPath, &restartedRef, maxPrivateFileBytes); err != nil {
		t.Fatal(err)
	}
	if restartedRef.Directory != ref.Directory || recovered.Members[0].ReadThrough != 1 || recovered.LatestSeq != 2 {
		t.Fatal("restart discarded generation/cursor", restartedRef, recovered.Members)
	}
	after, err = os.ReadFile(filepath.Join(oldDir, "backend.json"))
	if err != nil || !bytes.Equal(evidence, after) {
		t.Fatal("restart changed old evidence", err)
	}
	report["status"] = "passed"
	report["generation_replaced"] = true
	report["old_evidence_preserved"] = true
	report["restart_preserved_generation_and_read_through"] = true
	report["old_token_rejected"] = true
	report["unread_preserved_on_restart"] = true
	report["read_through"] = 1
	report["model_requests"] = requests.Load()
}
