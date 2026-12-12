//go:build e2e && darwin

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestComputerLocalRealPrivateChat(t *testing.T) {
	toolsOnly := os.Getenv("TEAMX_C7_MAC_REAL") == "tools"
	if !toolsOnly && os.Getenv("TEAMX_C7_MAC_REAL") != "1" {
		t.Skip("opt-in Mac private chat with human confirmation")
	}
	root := t.TempDir()
	app := filepath.Join(root, "C6Fixture.app")
	if !toolsOnly {
		build := exec.Command("python3", "-B", "-c", `import sys,pathlib,probe; probe.fixture_app(pathlib.Path(sys.argv[1]))`, root)
		build.Dir = "../../packaging/computer/local"
		if out, err := build.CombinedOutput(); err != nil {
			t.Fatalf("fixture: %s", out)
		}

		fixture := exec.Command(filepath.Join(app, "Contents/MacOS/C6Fixture"))
		if err := fixture.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() { _ = fixture.Process.Kill(); _ = fixture.Wait() }()
	}
	open := fmt.Sprintf(`const c6App = await cua.getApp(%q); const c6Windows = (await c6App.getWindows()).filter(w => w.isOnScreen && w.bounds.width === 460 && w.title === "C6 Copy"); if(c6Windows.length !== 1) throw new Error("fixture"); const c6Window = await c6App.getWindow(c6Windows[0].windowId); inspect(await c6Window.getScreenshot())`, app)
	save := `await c6App.typeText("XXXXXXXX"); await c6App.pressKey("Return")`
	verify := `inspect(await c6Window.getScreenshot())`
	role := `You are operating a synthetic C6Fixture window via TeamX MCP. Use only input and CUA tools. No shell, files or other tools. The test adapter accepts exactly three cua_run_code calls with a short description and the following code strings. It substitutes a fixed safe fixture program for each string.
1. inspect("OBSERVE") to take the first window screenshot.
2. inspect("XXXXXXXX") to save once, replacing XXXXXXXX with the eight uppercase hexadecimal characters shown after the arrow next to Copy title. Do not add other characters. Never retry the save.
3. inspect("VERIFY") to check the updated title in a new screenshot.
Return the verified title privately.`
	if toolsOnly {
		role = "Reply privately with OK. Do not use computer or other action tools."
	}
	cfg, entry, credential := inputAcceptanceModel(t)
	sourceModel := entry.materialize()
	sourceModel.APIKeyEnv = "TEAMX_COMPUTER_ACCEPTANCE_MODEL_KEY"
	t.Setenv(sourceModel.APIKeyEnv, credential.Value)
	upstream, err := url.Parse(sourceModel.BaseURL)
	if err != nil {
		t.Fatal(err)
	}

	var images atomic.Int64
	var catalog, disabled, removed, leaked atomic.Bool
	proxy := &httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		p.Out.URL.Scheme = upstream.Scheme
		p.Out.URL.Host = upstream.Host
		p.Out.Host = upstream.Host
		parts := strings.SplitN(strings.TrimPrefix(p.In.URL.Path, "/"), "/", 2)
		if len(parts) == 2 {
			p.Out.URL.Path = "/" + parts[1]
		}
	}}
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		var body map[string]json.RawMessage
		var tools []json.RawMessage
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<20)).Decode(&body) != nil || json.Unmarshal(body["tools"], &tools) != nil {
			http.Error(w, "tools", 400)
			return
		}
		var keep []json.RawMessage
		var names []string
		for _, item := range tools {
			var d struct{ Function struct{ Name string } }
			if json.Unmarshal(item, &d) != nil {
				continue
			}
			name := d.Function.Name
			if disabled.Load() && (strings.Contains(name, "cua_") || strings.HasSuffix(name, "computer_status")) {
				leaked.Store(true)
			}
			if regexp.MustCompile(`^mcp__teamx__(cua_run_code|cua_get_api_reference|cua_reset|computer_status|inbox_list|inbox_read|history_list|history_read)$`).MatchString(name) {
				keep = append(keep, item)
				names = append(names, name)
				if strings.HasSuffix(name, "cua_run_code") {
					catalog.Store(true)
				}
			}
		}
		var messages any
		_ = json.Unmarshal(body["messages"], &messages)
		n := computerImageParts(messages)
		if int64(n) > images.Load() {
			images.Store(int64(n))
		}
		t.Logf("model revoked=%t tools=%v images=%d", disabled.Load(), names, n)
		if disabled.Load() {
			removed.Store(true)
		}
		if !catalog.Load() {
			http.Error(w, "no CUA", 400)
			return
		}
		body["tools"], _ = json.Marshal(keep)
		data, _ := json.Marshal(body)
		r.Body = io.NopCloser(bytes.NewReader(data))
		r.ContentLength = int64(len(data))
		r.Header.Set("Content-Length", fmt.Sprint(len(data)))
		proxy.ServeHTTP(w, r)
	}))
	defer gateway.Close()
	state := historyRoom(0, "")
	state.InputLog = &roomLogRoot{Version: 1}
	state.IsDirect = true
	store, err := OpenStore(filepath.Join(root, "room"), state.RoomID)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.SaveRoom(state); err != nil {
		t.Fatal(err)
	}
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	access, _, _ := accessFixture(t)

	// Model output is data only. Never forward arbitrary code or options
	// to the user's desktop, even if the model emits additional statements.
	type fixtureReceipt struct {
		Marker, Title string
		Saves         int
		Events        []string
	}
	receiptPath := filepath.Join(root, "receipt.json")
	savePattern := regexp.MustCompile(`^inspect\( *["']([0-9A-F]{8})["'] *\);?$`)
	var step atomic.Int32
	endpoint := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			raw, _ := io.ReadAll(io.LimitReader(r.Body, 128<<10+1))
			r.Body = io.NopCloser(bytes.NewReader(raw))
			var q struct {
				Method string
				Params struct {
					Name      string
					Arguments struct{ Code, Description string }
				}
			}
			if json.Unmarshal(raw, &q) != nil {
				http.Error(w, "request", 400)
				return
			}
			if q.Method == "tools/call" {
				t.Log("TeamX MCP", q.Params.Name)
				switch q.Params.Name {
				case "inbox_list", "inbox_read", "history_read", "history_list", "computer_status", "cua_get_api_reference":
				case "cua_run_code":
					if toolsOnly {
						http.Error(w, "tools only", 403)
						return
					}
					code := strings.TrimSpace(q.Params.Arguments.Code)
					pos := step.Load()
					var program string
					switch pos {
					case 0:
						if strings.TrimSuffix(code, ";") == `inspect("OBSERVE")` {
							program = open
						}
					case 1:
						var receipt fixtureReceipt
						if match := savePattern.FindStringSubmatch(code); len(match) == 2 && readSnapshot(receiptPath, &receipt, 4096) == nil && receipt.Saves == 0 && receipt.Marker == match[1] {
							program = strings.Replace(save, "XXXXXXXX", match[1], 1)
						}
					case 2:
						if strings.TrimSuffix(code, ";") == `inspect("VERIFY")` {
							program = verify
						}
					}
					if program == "" || !step.CompareAndSwap(pos, pos+1) {
						t.Logf("fixture refused step %d", pos)
						http.Error(w, "fixture only", 403)
						return
					}
					var msg map[string]json.RawMessage
					_ = json.Unmarshal(raw, &msg)
					msg["params"], _ = json.Marshal(map[string]any{"name": "cua_run_code", "arguments": map[string]any{"code": program, "description": "C6Fixture acceptance", "timeoutMs": 60000}})
					data, _ := json.Marshal(msg)
					r.Body = io.NopCloser(bytes.NewReader(data))
					r.ContentLength = int64(len(data))
					r.Header.Set("Content-Length", fmt.Sprint(len(data)))
				default:
					http.Error(w, "fixture only", 403)
					return
				}
			}
		}
		access.serveMCP(w, r)
	}))
	endpoint.Config.WriteTimeout = 15 * time.Second
	endpoint.Start()
	defer endpoint.Close()
	profiles := map[string]dshProfile{}
	for _, member := range state.Members {
		model := sourceModel.Clone()
		model.BaseURL = gateway.URL + "/" + member.AgentID + upstream.Path
		workspace := filepath.Join(root, member.AgentID)
		if err = os.Mkdir(workspace, 0700); err != nil {
			t.Fatal(err)
		}
		profiles[member.Runner.Profile] = dshProfile{BinaryPath: cfg.Runtime.DSH.BinaryPath, BinaryArgs: cfg.Runtime.DSH.BinaryArgs, Artifact: cfg.Runtime.DSH.Artifact, Workspace: workspace, Model: model, Instructions: role}
	}
	cli := os.Getenv("TEAMX_COMPUTER_CLI")
	if !filepath.IsAbs(cli) {
		t.Fatal("isolated real TeamX CLI path required")
	}
	if _, err := os.Stat(cli); err != nil {
		t.Fatal(err)
	}
	settings := settingsFromFile(t, filepath.Join(root, "config.toml"), false)
	serviceConfig := serviceConfig{endpoint: endpoint.URL, cliPath: cli, access: access, settings: settings, unifiedInputs: true, dshProfiles: profiles, dshTurnTimeout: 3 * time.Minute, maxTurns: 8}
	svc, err := newService(filepath.Join(root, "room"), state.RoomID, serviceConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
		defer cancel()
		if err := svc.close(ctx); err != nil {
			t.Error(err)
		}
	}()
	c, err := newComputerController(context.Background(), cfg, settings, svc.info, "isolated-agent-acceptance", access.space.OwnerUserID, func(MemberIdentity) (bool, error) { return true, nil })

	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.writer.Close(context.Background()); _ = unlockDirectory(c.lock); c.cancel() }()
	var saved managedRoomConfig
	saved.Version = managedConfigVersion
	saved.RoomIdentity = state.RoomIdentity
	for _, m := range state.Members {
		saved.Members = append(saved.Members, managedMember{MemberState: m})
	}
	if err = svc.store.save(filepath.Join(svc.store.dir, "room-config.json"), saved, maxPrivateFileBytes); err != nil {
		t.Fatal(err)
	}

	x, err := newComputerMembers(c, nil, svc)
	if err != nil {
		t.Fatal(err)
	}
	c.members = x
	settings.computer = c
	defer func() { _ = svc.close(context.Background()); c.cancel(); _ = x.host.Close(context.Background()) }()
	id := MemberIdentity{RoomIdentity: state.RoomIdentity, AgentID: "A", MembershipID: "generation-A"}
	mac, ok := x.local.(*macComputer)
	if !ok {
		t.Fatal("packaged CUA required")
	}
	// The test process runs from the Go build cache, outside the CLI directory.
	teamx, err := spaceCLIPath(cli)
	if err != nil {
		t.Fatal(err)
	}
	mac.control = filepath.Join(filepath.Dir(teamx), "teamx-mac-control")
	if path := os.Getenv("TEAMX_C7_CONTROL"); filepath.IsAbs(path) {
		mac.control = path
	}
	if toolsOnly {
		mac.root = filepath.Join(root, "desktop")
	}
	if err = mac.change(t.Context(), "enable", 0); err != nil {
		t.Fatal(err)
	}
	requestComputerTarget(t, x, id, "local", "mac")
	post := func(text string) {
		t.Helper()
		_, err := svc.room.Call[PostReceipt](context.Background(), PostMessage{RoomIdentity: state.RoomIdentity, Caller: Caller{Author: Author{Kind: "human", ID: access.space.OwnerUserID}}, ClientMessageID: newComputerID(), Text: text})
		if err != nil {
			t.Fatal(err)
		}
	}
	waitTurn := func(id MemberIdentity, turn uint64) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
		defer cancel()
		status := waitMember(t, ctx, svc.target(id.MembershipID), id, func(s MemberStatus) bool { return !s.Active && s.Agent.TurnNumber >= turn })
		if status.Agent.Turn == nil || status.Agent.Turn.Status != "completed" {
			t.Fatalf("%s turn: %+v", id.AgentID, status)
		}
	}
	if toolsOnly {
		for i := 0; i < 2; i++ {
			if i == 1 {
				accessState, err := mac.access()
				if err != nil {
					t.Fatal(err)
				}
				if err = mac.change(t.Context(), "disable", accessState.Version); err != nil {
					t.Fatal(err)
				}
				deadline := time.Now().Add(30 * time.Second)
				for {
					x.advance()
					pref, err := x.preference(id, x.memberDirectory(id))
					if err == nil && pref.ComputerTarget == "off" && !x.memberPending(id) {
						break
					}
					if time.Now().After(deadline) {
						t.Fatal("revocation pending")
					}
					time.Sleep(50 * time.Millisecond)
				}
				disabled.Store(true)
			}
			nextTurn := inspectMember(t, t.Context(), svc.target(id.MembershipID), id).Agent.TurnNumber + 1
			post(fmt.Sprintf("仅回复 OK %d，不要使用电脑。", i))
			if _, err = svc.control(context.Background(), apiRequest{ServiceInfo: svc.info, Caller: Caller{Author: Author{Kind: "human", ID: access.space.OwnerUserID}}, AgentID: id.AgentID, MembershipID: id.MembershipID}, "run"); err != nil {
				t.Fatal(err)
			}
			waitTurn(id, nextTurn)
		}
		if !catalog.Load() || !removed.Load() || leaked.Load() {
			t.Fatalf("missing or stale model tools: enabled=%t sawRevokedRequest=%t leaked=%t", catalog.Load(), removed.Load(), leaked.Load())
		}
		return
	}
	post("执行指定 C6Fixture 窗口验收任务，只保存一次，复核后私有回复。")
	if _, err = svc.control(context.Background(), apiRequest{ServiceInfo: svc.info, Caller: Caller{Author: Author{Kind: "human", ID: access.space.OwnerUserID}}, AgentID: id.AgentID, MembershipID: id.MembershipID}, "run"); err != nil {
		t.Fatal(err)
	}
	waitTurn(id, 1)
	var receipt fixtureReceipt
	if readSnapshot(receiptPath, &receipt, 4096) != nil || receipt.Saves != 1 || receipt.Title != receipt.Marker || step.Load() != 3 || images.Load() < 2 {
		t.Fatalf("fixture steps=%d saves=%d images=%d match=%t", step.Load(), receipt.Saves, images.Load(), receipt.Title == receipt.Marker)
	}
}
