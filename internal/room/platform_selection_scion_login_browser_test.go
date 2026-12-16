//go:build e2e

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestScionNewSpaceAccountLoginBrowser(t *testing.T) {
	requirePlatformSelectionBrowser(t)
	t.Setenv("USER", humanCaller.ID)
	exe := scionSpacesProgram(t)
	t.Setenv("TEAMX_SCION_BIN", exe)
	s, endpoint, _ := startSpaceServerFixture(t, t.TempDir())
	a := waitSpaceState(t, s, s.initial.SpaceID, "ready")
	auth := loginScionSpace(t, endpoint, a, strings.Repeat("a", 32), "alice-pat")
	saveScionSpace(t, endpoint, a, strings.Repeat("c", 32), auth)
	credential := filepath.Join(a.roots.Data, "scion-profiles", auth.Profile.Profile, "credentials.json")
	before, err := os.ReadFile(credential)
	if err != nil {
		t.Fatal(err)
	}
	b := createReadyPlatformSpace(t, s, endpoint, strings.Repeat("b", 32))
	req := scionSpaceAccountRequest(t, endpoint, b, 0, "帮我接入 Scion")
	req.Input = &platformConnectInput{Provider: "scion", Name: "Scion"}
	var card platformConnectOperation
	if code := platformSpaceAgentHTTP(t, endpoint, b, req.ServiceInfo, req.Caller, "/v1/platforms/connect/start", req, &card); code != 200 || card.Status != "waiting" {
		t.Fatal(code, card.Status)
	}
	saved := checkScionConnectBrowser(t, b.manager, endpoint, b.SpaceID, exe, req, 2)
	after, err := os.ReadFile(credential)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("new Space login changed default credentials", err)
	}
	if _, err := os.Stat(filepath.Join(b.roots.Data, "scion-profiles", saved, "credentials.json")); err != nil {
		t.Fatal("new Space did not own credentials", err)
	}
}

func TestScionConnectLoginBrowser(t *testing.T) {
	requirePlatformSelectionBrowser(t)
	t.Setenv("USER", humanCaller.ID)
	m, room, svc, members := toolRoomFixture(t, 1)
	exe := setupScionLoginBrowser(t, m)
	id, _ := newOpaqueID()
	source, err := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: room.RoomIdentity, Caller: humanCaller, ClientMessageID: id, Text: "帮我接入 Scion"})
	if err != nil {
		t.Fatal(err)
	}
	mode := "inbox"
	req := platformConnectRequest{ServiceInfo: svc.info, Caller: agentCaller(members[0].AgentID, members[0].MembershipID), OperationID: id, SourceSeq: source.Seq, Message: "请登录 **Scion**。", Input: &platformConnectInput{Provider: "scion", Name: "Scion", Origin: "https://scion.invalid"}, Notify: &mode}
	connectHTTP(t, m, "start", req)
	server := browserTestServer(t, m)
	defer server.Close()
	checkScionConnectBrowser(t, m, server.URL, "", exe, req, 1)
}

func checkScionConnectBrowser(t *testing.T, m *roomManager, endpoint, space, exe string, req platformConnectRequest, expectedCalls int) string {
	t.Helper()
	// The CLI cannot finish until Chromium has closed the submitting page.
	gate := filepath.Join(filepath.Dir(exe), "page-closed")
	if err := os.WriteFile(filepath.Join(filepath.Dir(exe), "mode"), []byte("wait-for-close"), 0600); err != nil {
		t.Fatal(err)
	}
	name := "connect"
	if space != "" {
		name = "new-space"
	}
	runScionLoginBrowser(t, endpoint, name, map[string]any{"space_id": space, "room_id": req.RoomID, "room_instance": req.RoomInstance, "operation_id": req.OperationID, "guidance": req.Message != "", "gate": gate, "enterOrigin": req.Input.Origin == ""})
	n := waitConnectDelivery(t, m, req.OperationID)
	m.mu.Lock()
	defer m.mu.Unlock()
	ops, err := m.platformConnectOperationsLocked()
	selections, selErr := m.platformSelectionsLocked()
	file, loadErr := m.readPlatforms()
	if err != nil || selErr != nil || loadErr != nil || len(ops) != 1 || len(selections) != 0 || len(file.Platforms) != 1 {
		t.Fatal("unexpected operations or connections", err, selErr, loadErr, len(ops), len(selections), len(file.Platforms))
	}
	done, c := ops[0], file.Platforms[0]
	if done.ID != req.OperationID || done.RoomIdentity != req.RoomIdentity || done.Source.Seq != req.SourceSeq || done.Status != "completed" || done.ResultVersion != 1 || done.Account.ID.Value != "alice" || c.ID != done.PlatformID || c.Version != 2 || c.Version != done.Connection.Version || c.Validation.Status != "valid" || n.Event == nil || n.Event.ResultRef != "platforms/connect/"+done.ID || n.Event.SourceSeq != req.SourceSeq {
		t.Fatal("incorrect connection or Inbox result", done.Status, c.Version)
	}
	calls, err := os.ReadFile(filepath.Join(filepath.Dir(exe), "calls"))
	if err != nil || bytes.Count(calls, []byte("\n")) != expectedCalls {
		t.Fatal("unexpected login count", err)
	}
	return c.CLIProfile.Profile
}

func setupScionLoginBrowser(t *testing.T, m *roomManager) string {
	t.Helper()
	m.settings = settingsFromFile(t, writeStartupConfig(t, t.TempDir(), ""), true)
	m.settings.observe = func() { m.updates.mark(uiUpdate{Topic: "settings"}) }
	exe := scionAuthProgram(t)
	m.config.environment = append(m.config.environment, "TEAMX_SCION_BIN="+exe)
	return exe
}

func runScionLoginBrowser(t *testing.T, endpoint, name string, params map[string]any) {
	t.Helper()
	input, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	out := os.Getenv("TEAMX_SCION_LOGIN_OUTPUT")
	if out != "" {
		out = filepath.Join(out, name)
		if err := os.MkdirAll(out, 0700); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "node", "testdata/scion_account_login_browser.cjs", endpoint, string(input), out)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(output))
	} else {
		t.Log(string(output))
	}
}

func TestScionAccountSelectionLoginBrowser(t *testing.T) {
	requirePlatformSelectionBrowser(t)
	t.Setenv("USER", humanCaller.ID)
	for _, relogin := range []bool{false, true} {
		name := "legacy-waiting"
		if relogin {
			name = "relogin"
		}
		t.Run(name, func(t *testing.T) {
			m, room, svc, members := toolRoomFixture(t, 1)
			var exe string
			var old managedPlatform
			if relogin {
				exe = setupScionLoginBrowser(t, m)
				authID := strings.Repeat("a", 32)
				startScionAuth(t, m, exe, authID, "alice-pat")
				view := awaitScionAuth(t, m, authID)
				connectionID, _ := newOpaqueID()
				old = platformTestSave(t, m, managedPlatformRequest{ServiceEpoch: m.epoch, Caller: humanCaller, ID: connectionID, Name: "Scion", Provider: "scion", URL: "https://scion.invalid", CLIProfile: view.Profile})
				old = verifyScion(t, m, old)
				response := managerHTTP(m, "/v1/platforms/scion/logout", scionAuthRequest{ServiceEpoch: m.epoch, Caller: humanCaller, URL: old.URL, Profile: old.CLIProfile, Affected: []scionAuthPlatform{{ID: old.ID, Version: old.Version}}})
				if response.Code != 200 {
					t.Fatal(response.Code, response.Body.String())
				}
			}
			source, err := svc.room.Call[PostReceipt](t.Context(), PostMessage{RoomIdentity: room.RoomIdentity, Caller: humanCaller, ClientMessageID: "scion-login-request", Text: "接入 Scion"})
			if err != nil {
				t.Fatal(err)
			}
			id, _ := newOpaqueID()
			mode := "inbox"
			selectionCall(t, m, "start", platformSelectionRequest{ServiceInfo: svc.info, Caller: agentCaller(members[0].AgentID, members[0].MembershipID), OperationID: id, SourceSeq: source.Seq, Message: "请先登录 **Scion**，完成后我会继续帮你选择仓库。", Input: &platformSelectionInput{Provider: "scion", Kind: "account", Origin: "https://scion.invalid"}, Notify: &mode}, false)
			if !relogin {
				// Resume a persisted selection after restart with connect enabled.
				if err := m.close(); err != nil {
					t.Fatal(err)
				}
				m = testManager(t, m.store.dir, managerTestProfiles(t))
				eventLiveService(t, &eventHarness{m: m, room: room})
				exe = setupScionLoginBrowser(t, m)
			}
			server := browserTestServer(t, m)
			defer server.Close()
			runScionLoginBrowser(t, server.URL, name, map[string]any{"room_id": room.RoomID, "room_instance": room.RoomInstance, "operation_id": id, "guidance": true, "relogin": relogin})
			m.mu.Lock()
			done, err := m.readPlatformSelectionLocked(id)
			if err == nil {
				m.deliverPlatformSelectionLocked(t.Context(), id)
			}
			notification, notifyErr := m.readSelectionNotificationLocked(done)
			m.mu.Unlock()
			if err != nil || done.Status != "completed" || done.Account.ID.Value != "alice" || done.Source.Seq != source.Seq || done.ResultActor != humanCaller.Author {
				t.Fatal(done, err)
			}
			if notifyErr != nil || notification.Mode != "inbox" || notification.Event == nil || notification.Event.SourceSeq != source.Seq || notification.Receipt == nil {
				t.Fatal("selection result did not reach original Inbox", notification, notifyErr)
			}
			m.mu.Lock()
			file, loadErr := m.readPlatforms()
			m.mu.Unlock()
			if loadErr != nil {
				t.Fatal(loadErr)
			}
			count := 0
			for _, c := range file.Platforms {
				if c.Provider != "scion" {
					continue
				}
				count++
				if c.ID != done.Draft.PlatformID || c.Version != done.Draft.PlatformVersion || c.Validation.Status != "valid" || relogin && c.ID != old.ID {
					t.Fatal("incorrect saved connection", c, done)
				}
			}
			if count != 1 {
				t.Fatal("duplicate or missing Scion connection", count)
			}
			calls, err := os.ReadFile(filepath.Join(filepath.Dir(exe), "calls"))
			expected := 1
			if relogin {
				expected++
			}
			if err != nil || len(strings.Split(strings.TrimSpace(string(calls)), "\n")) != expected || strings.Contains(string(calls), "alice-pat") {
				t.Fatal("login repeated or token exposed", err)
			}
		})
	}
}
