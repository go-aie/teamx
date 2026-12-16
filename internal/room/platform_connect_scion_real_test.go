//go:build e2e && (darwin || linux)

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// Run unchanged on the discovery baseline and candidate. Only the expected
// first card differs. No result is injected into the Agent's conversation.
func TestScionConnectRealDSH(t *testing.T) {
	out := os.Getenv("TEAMX_SCION_CONNECT_OUTPUT")
	if out == "" {
		t.Skip("requires a real model and fresh acceptance directory")
	}
	if !filepath.IsAbs(out) {
		t.Fatal("absolute output required")
	}
	if err := os.Mkdir(out, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("USER", humanCaller.ID)
	mode := os.Getenv("TEAMX_SCION_CONNECT_CASE")
	prompt := "帮我接入 Scion"
	switch mode {
	case "account":
		prompt = "帮我接入 Scion，只连接账号，不开工具和通知"
	case "", "multiple", "cancel":
	default:
		t.Fatal("unknown case")
	}
	report := map[string]any{"prompt": prompt, "case": mode}
	defer imageRealReport(t, out, report)
	profile := settingsRealProfile(t, os.Getenv("TEAMX_SETTINGS_CONFIG"), t.TempDir())
	report["model"] = profile.Model.ModelID
	usage, base := observeInputModel(t, profile.Model.BaseURL)
	profile.Model.BaseURL = base
	exe := scionSpacesProgram(t)
	m := testManager(t, t.TempDir(), managerTestProfiles(t))
	m.config.environment = append(os.Environ(), "TEAMX_SCION_BIN="+exe)
	m.config.unifiedInputs = true
	m.toolCatalog = nil
	m.defaultRuntime = testTeamDefinition(t).Runtime
	ensureAssistant(t, m)
	room := assistantSummary(t, m)
	_, snap := readManagedRoom(t, m, room)
	var selected string
	if mode == "multiple" {
		for _, name := range []string{"alice", "bob"} {
			key, _ := newOpaqueID()
			startScionAuth(t, m, exe, key, name+"-pat")
			view := awaitScionAuth(t, m, key)
			selected, _ = newOpaqueID()
			verifyScion(t, m, platformTestSave(t, m, managedPlatformRequest{ServiceEpoch: m.epoch, Caller: humanCaller, ID: selected, Name: name, Provider: "scion", URL: "https://scion.invalid", CLIProfile: view.Profile}))
		}
	}
	// Never capture human login bodies.
	var mu sync.Mutex
	var paths, rejected []string
	server := browserTestServer(t, m, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/v1/platforms/") || r.Method != "POST" {
			m.ServeHTTP(w, r)
			return
		}
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		observed := &collaborationStatusWriter{ResponseWriter: w, status: http.StatusOK}
		m.ServeHTTP(observed, r)
		if observed.status >= 400 {
			mu.Lock()
			rejected = append(rejected, fmt.Sprintf("%s %d", r.URL.Path, observed.status))
			mu.Unlock()
		}
	}))
	t.Cleanup(server.Close)
	svc, id, post, wait := startScionRealAssistant(t, m, room, snap.Members[0], profile, server.URL)
	defer func() {
		mu.Lock()
		report["paths"] = append([]string{}, paths...)
		report["rejected"] = append([]string{}, rejected...)
		mu.Unlock()
		usage.mu.Lock()
		report["model_requests"], report["input_bytes"], report["usage"] = usage.Requests, usage.InputBytes, usage.Usage
		usage.mu.Unlock()
		calls, _ := os.ReadFile(filepath.Join(filepath.Dir(exe), "calls"))
		report["logins_including_setup"] = bytes.Count(calls, []byte("\n"))
		s, err := svc.store.LoadRoom()
		if err != nil {
			t.Error(err)
		}
		report["messages"] = s.Messages
		// A private model response or the system card summary cannot tell the
		// human whether the independent tool and notification steps succeeded.
		var resultSeq, replySeq uint64
		for _, msg := range s.Messages {
			if msg.Event != nil {
				resultSeq = msg.Seq
			}
			if msg.Author.Kind == "agent" && msg.Author.ID == id.AgentID && strings.TrimSpace(msg.Text) != "" {
				replySeq = msg.Seq
			}
		}
		report["visible_reply"] = replySeq > resultSeq
		if replySeq <= resultSeq {
			t.Error("missing visible reply after the final result")
		}
		m.mu.Lock()
		defer m.mu.Unlock()
		file, err := m.readPlatforms()
		if err != nil {
			t.Error(err)
			return
		}
		report["connections"] = len(file.Platforms)
		for _, c := range file.Platforms {
			v, err := m.platformMemberViewLocked(t.Context(), platformMemberRequest{ServiceInfo: svc.info, Caller: agentCallerIdentity(id), Input: &platformMemberInput{PlatformID: c.ID, PlatformVersion: c.Version}})
			if err != nil {
				t.Error(err)
				continue
			}
			enabled := v.Scion != nil && v.Scion.Enabled
			report["account_"+c.Validation.Account.ID.Value] = map[string]any{"valid": c.Validation.Status == "valid", "tool": v.ToolEnabled, "notifications": enabled}
			want := mode != "account" && mode != "cancel" && (selected == "" || selected == c.ID)
			if c.Validation.Status != "valid" || v.ToolEnabled != want || enabled != want || enabled && v.Scion.Repository != "Owner/repo" {
				t.Error("unexpected member state", c.Name, v.ToolEnabled, enabled)
			}
		}
		want := 1
		if mode == "multiple" {
			want = 2
		}
		if mode == "cancel" {
			want = 0
		}
		if len(file.Platforms) != want || bytes.Count(calls, []byte("\n")) != want {
			t.Error("unexpected connections or logins")
		}
	}()
	source := post(prompt)
	card := func(kind string) (string, string) {
		t.Helper()
		m.mu.Lock()
		defer m.mu.Unlock()
		ops, e := m.platformConnectOperationsLocked()
		picks, err := m.platformSelectionsLocked()
		if e != nil || err != nil {
			t.Fatal(e, err)
		}
		var ids []string
		family := "selection"
		if kind == "account" {
			for _, op := range ops {
				if op.Source.Seq == source.Seq && op.Input.Provider == "scion" {
					ids = append(ids, op.ID)
					family = "connect"
				}
			}
		}
		for _, p := range picks {
			if p.Source.Seq == source.Seq && p.Input.Provider == "scion" && p.Input.Kind == kind {
				ids = append(ids, p.ID)
			}
		}
		if len(ids) != 1 {
			t.Fatal("expected one card", kind, len(ids))
		}
		return ids[0], family
	}
	submit := func(kind, op string) {
		t.Helper()
		data, _ := json.Marshal(map[string]string{"room_id": room.RoomID, "room_instance": room.RoomInstance, "operation_id": op, "kind": kind, "selected": selected})
		ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
		defer cancel()
		if b, err := exec.CommandContext(ctx, "node", "testdata/scion_onboarding_browser.cjs", server.URL, string(data)).CombinedOutput(); err != nil {
			t.Fatal(err, string(b))
		}
		wait()
	}
	op, family := card("account")
	report["first_card"] = family
	if (family == "selection") != (mode == "multiple" || os.Getenv("TEAMX_SCION_CONNECT_BASELINE") == "1") {
		t.Error("wrong first card", family)
	}
	if mode == "cancel" {
		post("取消刚才的接入")
	} else {
		submit("account", op)
		if mode != "account" {
			repo, _ := card("repositories")
			submit("repositories", repo)
		}
	}
	// A later repository selection has a different result reference. Receiving
	// both events does not prove that the model acknowledged each result.
	m.mu.Lock()
	defer m.mu.Unlock()
	ops, err := m.platformConnectOperationsLocked()
	picks, pickErr := m.platformSelectionsLocked()
	if err != nil || pickErr != nil {
		t.Fatal(err, pickErr)
	}
	report["cards"] = len(ops) + len(picks)
	wantCards := 1
	if mode == "" || mode == "multiple" {
		wantCards++
	}
	if len(ops)+len(picks) != wantCards {
		t.Error("unexpected number of cards")
	}
	check := func(kind, status string, version uint64, n platformOperationNotification, err error) {
		report[kind+"_handled"] = n.HandledVersion
		want := "completed"
		if mode == "cancel" {
			want = "cancelled"
		}
		if err != nil || status != want || version != 1 || n.RoomReceipt == nil || n.Mode != "inbox" {
			t.Error("unexpected result", kind, status, err)
		}
		if mode != "cancel" && n.HandledVersion != version {
			t.Error("unacknowledged result", kind)
		}
	}
	for _, o := range ops {
		n, e := m.readConnectNotificationLocked(o)
		check("connect", o.Status, o.ResultVersion, n, e)
	}
	for _, p := range picks {
		n, e := m.readSelectionNotificationLocked(p)
		check(p.Input.Kind, p.Status, p.ResultVersion, n, e)
	}
	report["status"] = "passed"
}
