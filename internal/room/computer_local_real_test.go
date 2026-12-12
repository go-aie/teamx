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

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/computer/browser"
)

func TestComputerLocalRealPrivateChat(t *testing.T) {
	fullCatalog := os.Getenv("TEAMX_C9_FULL_CATALOG") == "1"
	failureMode := os.Getenv("TEAMX_C9_BROWSER_FAILURE")
	if failureMode != "" && (!fullCatalog || failureMode != "deny" && failureMode != "unknown") {
		t.Fatal("failure acceptance requires full catalog and deny/unknown mode")
	}
	controlled := fullCatalog || os.Getenv("TEAMX_C9_CONTROLLED_ENV") == "1"
	mixed := os.Getenv("TEAMX_C9_MIXED_REAL") == "1"
	combinedWeb := os.Getenv("TEAMX_C9_COMBINED_WEB_REAL") == "1"
	combinedDesktop := os.Getenv("TEAMX_C9_COMBINED_DESKTOP_REAL") == "1"
	web := os.Getenv("TEAMX_C9_BROWSER_REAL") == "1" || combinedWeb || mixed
	toolsOnly := os.Getenv("TEAMX_C7_MAC_REAL") == "tools"
	if !web && !combinedDesktop && !toolsOnly && os.Getenv("TEAMX_C7_MAC_REAL") != "1" {
		t.Skip("opt-in Mac private chat with human confirmation")
	}
	root := t.TempDir()
	if path := os.Getenv("TEAMX_C9_ARTIFACT_DIR"); filepath.IsAbs(path) {
		root = path
		if err := os.MkdirAll(root, 0700); err != nil {
			t.Fatal(err)
		}
	}
	app := filepath.Join(root, "C6Fixture.app")
	if (!web || mixed) && !toolsOnly {
		build := exec.Command("python3", "-B", "-c", `import sys,pathlib,probe; probe.fixture_app(pathlib.Path(sys.argv[1]))`, root)
		build.Dir = "../../packaging/computer/local"
		if out, err := build.CombinedOutput(); err != nil {
			t.Fatalf("fixture: %s", out)
		}

		fixture := exec.Command(filepath.Join(app, "Contents/MacOS/C6Fixture"))
		if mixed {
			fixture.Args = append(fixture.Args, "--open-file")
		}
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
	if fullCatalog && combinedDesktop {
		role = strings.Replace(role, "Use only input and CUA tools. No shell, files or other tools.", "Use the discovered tools for this task.", 1)
		role = strings.Replace(role, "Return the verified title privately.", "Report the verified title to the user in the conversation.", 1)
	}
	if toolsOnly {
		role = "Reply privately with OK. Do not use computer or other action tools."
	}
	var site *httptest.Server
	marker := newComputerID()[:10]
	if web {
		role = "Use only TeamX input and browser tools. Open the requested search URL once, read once, then give a private answer with the exact result code and a short summary. Never retry the search."
		if combinedWeb {
			role = "Complete the user's search task with the discovered tools. Summarize the supplied page evidence and exact result code. Do not invent additional work or replay uncertain actions."
		}
		site = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if mixed && r.URL.Path == "/report.txt" {
				w.Header().Set("Content-Type", "text/plain")
				fmt.Fprint(w, "TEAMX_MIXED_"+marker)
				return
			}
			if r.URL.RequestURI() != "/search?q=TeamX" {
				http.NotFound(w, r)
				return
			}
			if mixed {
				fmt.Fprint(w, `<h1>Download fixture</h1><p>Download report.txt and open it in the test application.</p><a download="report.txt" href="/report.txt">Download report.txt</a>`)
			} else {
				fmt.Fprintf(w, `<h1>TeamX search results</h1><p>TeamX search result %s</p>
<p>TeamX lets an assistant use a dedicated background browser tab while the user continues chatting.</p>
<p>Browser site access and desktop application access require separate consent.</p>
<p>Stopping access closes the active turn; an unknown operation must be checked before a new attempt.</p>`, marker)
			}
		}))
		defer site.Close()
	}
	cfg, entry, credential := inputAcceptanceModel(t)
	if web || combinedDesktop {
		cfg.Runtime.DSH.BinaryPath = filepath.Join(filepath.Dir(os.Getenv("TEAMX_COMPUTER_CLI")), "dsh")
	}
	sourceModel := entry.materialize()
	sourceModel.APIKeyEnv = "TEAMX_COMPUTER_ACCEPTANCE_MODEL_KEY"
	t.Setenv(sourceModel.APIKeyEnv, credential.Value)
	upstream, err := url.Parse(sourceModel.BaseURL)
	if err != nil {
		t.Fatal(err)
	}

	var browserOpens, browserReads, cuaRequests atomic.Int32
	var observed atomic.Bool
	var published atomic.Bool
	var images atomic.Int64
	var catalog, disabled, removed, leaked atomic.Bool
	var guardedCalls atomic.Int32
	var modelRequests atomic.Int32
	t.Cleanup(func() {
		if path := os.Getenv("TEAMX_C9_ARTIFACT_DIR"); !filepath.IsAbs(path) {
			return
		}
		summary := map[string]any{"full_catalog": fullCatalog, "controlled_env": controlled, "failure_mode": failureMode, "test_failed": t.Failed(), "browser_open_attempts": browserOpens.Load(), "browser_read_attempts": browserReads.Load(), "cua_attempts": cuaRequests.Load(), "blocked_responses": guardedCalls.Load(), "model_requests": modelRequests.Load(), "marker_observed": observed.Load(), "published": published.Load()}
		if err := os.WriteFile(filepath.Join(root, "acceptance-result.json"), mustComputerModelJSON(summary), 0600); err != nil {
			t.Error(err)
		}
	})
	proxy := &httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		p.Out.URL.Scheme = upstream.Scheme
		p.Out.URL.Host = upstream.Host
		p.Out.Host = upstream.Host
		if controlled {
			p.Out.Header.Del("Accept-Encoding")
		}
		parts := strings.SplitN(strings.TrimPrefix(p.In.URL.Path, "/"), "/", 2)
		if len(parts) == 2 {
			p.Out.URL.Path = "/" + parts[1]
		}
	}}
	if controlled {
		proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
			t.Logf("model response rejected before execution: %v", err)
			http.Error(w, "acceptance_response_rejected", http.StatusBadRequest)
		}
		proxy.ModifyResponse = func(response *http.Response) error {
			if response.StatusCode != http.StatusOK {
				return nil
			}
			data, err := io.ReadAll(io.LimitReader(response.Body, (8<<20)+1))
			_ = response.Body.Close()
			if err != nil || len(data) > 8<<20 {
				return fmt.Errorf("model response unavailable or too large")
			}
			if path := os.Getenv("TEAMX_C9_ARTIFACT_DIR"); filepath.IsAbs(path) {
				if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("model-response-%03d.data", modelRequests.Load())), data, 0600); err != nil {
					return err
				}
			}
			calls, err := computerAcceptanceModelCalls(data, strings.Contains(response.Header.Get("Content-Type"), "text/event-stream"))
			if err != nil {
				return err
			}
			allowed, _ := response.Request.Context().Value(computerAcceptanceCatalogKey{}).(map[string]bool)
			for _, call := range calls {
				if !allowed[call.Function.Name] {
					guardedCalls.Add(1)
					return fmt.Errorf("unadvertised tool %q", call.Function.Name)
				}
				// Reject the entire response before releasing even its first tool call.
				if err := computerAcceptanceAllowCall(call, filepath.Join(root, "A")); err != nil {
					guardedCalls.Add(1)
					t.Log(err)
					return err
				}
			}
			response.Body = io.NopCloser(bytes.NewReader(data))
			response.ContentLength = int64(len(data))
			response.Header.Set("Content-Length", fmt.Sprint(len(data)))
			return nil
		}
	}

	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		var body map[string]json.RawMessage
		var tools []json.RawMessage
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<20)).Decode(&body) != nil || json.Unmarshal(body["tools"], &tools) != nil {
			http.Error(w, "tools", 400)
			return
		}
		if path := os.Getenv("TEAMX_C9_ARTIFACT_DIR"); filepath.IsAbs(path) {
			sequence := modelRequests.Add(1)
			if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("model-request-%03d.json", sequence)), mustComputerModelJSON(body), 0600); err != nil {
				http.Error(w, "record model request", 500)
				return
			}
		}
		var keep []json.RawMessage
		var names []string
		for _, item := range tools {
			var d struct{ Function struct{ Name string } }
			if json.Unmarshal(item, &d) != nil {
				continue
			}
			name := d.Function.Name
			if fullCatalog {
				names = append(names, name)
			}
			if disabled.Load() && (strings.Contains(name, "cua_") || strings.HasSuffix(name, "computer_status")) {
				leaked.Store(true)
			}
			if web && !combinedWeb && !mixed && strings.Contains(name, "cua_") {
				leaked.Store(true)
			}
			if regexp.MustCompile(`^mcp__teamx__(browser_open|browser_read|browser_click|browser_input|browser_download|cua_run_code|cua_get_api_reference|cua_reset|computer_status|inbox_list|inbox_read|history_list|history_read)$`).MatchString(name) {
				keep = append(keep, item)
				if !fullCatalog {
					names = append(names, name)
				}
				if web && strings.HasSuffix(name, "browser_read") || !web && strings.HasSuffix(name, "cua_run_code") {
					catalog.Store(true)
				}
			}
		}
		if web && bytes.Contains(body["messages"], []byte(marker)) {
			if !observed.Swap(true) {
				t.Log("verified search marker in model input")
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
			http.Error(w, "missing computer tools", 400)
			return
		}
		if !fullCatalog {
			body["tools"], _ = json.Marshal(keep)
		}
		if controlled {
			allowed := map[string]bool{}
			for _, name := range names {
				allowed[name] = true
			}
			r = r.WithContext(context.WithValue(r.Context(), computerAcceptanceCatalogKey{}, allowed))
		}
		if path := os.Getenv("TEAMX_C9_ARTIFACT_DIR"); filepath.IsAbs(path) {
			if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("model-forwarded-%03d.json", modelRequests.Load())), mustComputerModelJSON(body), 0600); err != nil {
				http.Error(w, "record forwarded request", 500)
				return
			}
		}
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
		Opened        string
		Saves         int
		Events        []string
	}
	receiptPath := filepath.Join(root, "receipt.json")
	savePattern := regexp.MustCompile(`^inspect\( *["']([0-9A-F]{8})["'] *\);?$`)
	var refused atomic.Int32
	var step atomic.Int32
	var downloaded atomic.Value
	var desktopProgram string
	if mixed {
		role = `Complete the user task with discovered TeamX tools, respecting separate local permissions. The safe test adapter accepts only inspect("OPEN_DOWNLOADED") as cua_run_code after a verified download; it substitutes a fixed program that opens that exact downloaded file in C6Fixture and returns its screenshot. Never retry downloads or file opens. Read the original work page again after the desktop step. Reply privately with the exact file content read from the screenshot.`
		if fullCatalog {
			role = strings.Replace(role, "Reply privately with", "Report to the user in the conversation", 1)
		}
	}
	var svc *service
	localAPI := computerAcceptanceAPI(access, func() *service { return svc })
	endpoint := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mcp" {
			localAPI.ServeHTTP(w, r)
			return
		}
		if r.Method == "POST" {
			raw, _ := io.ReadAll(io.LimitReader(r.Body, 128<<10+1))
			r.Body = io.NopCloser(bytes.NewReader(raw))
			var q struct {
				Method string
				Params struct {
					Name      string
					Arguments struct{ Code, Description, URL string }
				}
			}
			if json.Unmarshal(raw, &q) != nil {
				refused.Add(1)
				http.Error(w, "request", 400)
				return
			}
			if q.Method == "tools/call" {
				t.Log("TeamX MCP", q.Params.Name)
				switch q.Params.Name {
				case "browser_open":
					browserOpens.Add(1)
				case "browser_read":
					browserReads.Add(1)
				}
				if strings.HasPrefix(q.Params.Name, "cua_") {
					cuaRequests.Add(1)
				}
				switch q.Params.Name {
				case "inbox_list", "inbox_read", "history_read", "history_list", "computer_status", "cua_get_api_reference":
				case "browser_download":
					if !mixed || !step.CompareAndSwap(1, 2) {
						refused.Add(1)
						http.Error(w, "download fixture only", 403)
						return
					}
				case "browser_open", "browser_read":
					if mixed && q.Params.Name == "browser_read" && step.Load() >= 1 {
						step.CompareAndSwap(3, 4)
						break
					}
					if !web || !(q.Params.Name == "browser_open" && q.Params.Arguments.URL == site.URL+"/search?q=TeamX" && step.CompareAndSwap(0, 1) || q.Params.Name == "browser_read" && (step.CompareAndSwap(1, 2) || step.Load() == 2)) {
						refused.Add(1)
						http.Error(w, "fixture only", 403)
						return
					}
				case "cua_run_code":
					if mixed {
						path, _ := downloaded.Load().(string)
						content, e := os.ReadFile(path)
						if strings.TrimSuffix(strings.TrimSpace(q.Params.Arguments.Code), ";") != `inspect("OPEN_DOWNLOADED")` || e != nil || string(content) != "TEAMX_MIXED_"+marker || !step.CompareAndSwap(2, 3) {
							refused.Add(1)
							http.Error(w, "verified downloaded file required", 403)
							return
						}
						desktopProgram = fmt.Sprintf(`const c6App = await cua.getApp(%q); const c6Windows = (await c6App.getWindows()).filter(w => w.isOnScreen && w.bounds.width === 460 && w.title === "C6 Copy"); if(c6Windows.length !== 1) throw new Error("fixture"); const c6Window = await c6App.getWindow(c6Windows[0].windowId); await c6App.typeText(%q); await c6App.pressKey("Return"); inspect(await c6Window.getScreenshot())`, app, path)
						var msg map[string]json.RawMessage
						_ = json.Unmarshal(raw, &msg)
						msg["params"], _ = json.Marshal(map[string]any{"name": "cua_run_code", "arguments": map[string]any{"code": desktopProgram, "description": "Open verified downloaded report.txt in test C6Fixture", "timeoutMs": 60000}})
						data, _ := json.Marshal(msg)
						r.Body = io.NopCloser(bytes.NewReader(data))
						r.ContentLength = int64(len(data))
						r.Header.Set("Content-Length", fmt.Sprint(len(data)))
						break
					}
					if toolsOnly || web {
						refused.Add(1)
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
						refused.Add(1)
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
					refused.Add(1)
					http.Error(w, "fixture only", 403)
					return
				}
			}
		}
		if mixed {
			out := httptest.NewRecorder()
			access.serveMCP(out, r)
			if bytes.Contains(out.Body.Bytes(), []byte(`"isError":true`)) {
				t.Logf("mixed tool error: %s", out.Body.String())
			}
			if bytes.Contains(out.Body.Bytes(), []byte("Verified completed download")) {
				var envelope struct {
					Result struct{ Content []struct{ Text string } }
				}
				_ = json.Unmarshal(out.Body.Bytes(), &envelope)
				if len(envelope.Result.Content) == 1 {
					text := envelope.Result.Content[0].Text
					if i := strings.Index(text, "{"); i >= 0 {
						var receipt struct{ Path string }
						if json.Unmarshal([]byte(text[i:]), &receipt) == nil {
							downloaded.Store(receipt.Path)
						}
					}
				}
			}
			for key, values := range out.Header() {
				w.Header()[key] = values
			}
			w.WriteHeader(out.Code)
			_, _ = w.Write(out.Body.Bytes())
			return
		}
		access.serveMCP(w, r)
	}))
	endpoint.Config.WriteTimeout = 15 * time.Second
	access.internal = "http://" + endpoint.Listener.Addr().String()
	access.public = access.internal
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
	if controlled {
		serviceConfig.environment = []string{"PATH=/usr/bin:/bin", "HOME=" + root, sourceModel.APIKeyEnv + "=" + credential.Value}
	}
	svc, err = newService(filepath.Join(root, "room"), state.RoomID, serviceConfig)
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
		t.Fatal("packaged Mac runtime required")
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
	mac.root = filepath.Join(root, "desktop")
	var chrome *exec.Cmd
	if web {
		dir, err := os.MkdirTemp("/tmp", "teamx-web-")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(dir)
		if os.Getenv("TEAMX_C9_REQUIRE_DENIED") == "1" {
			executable := filepath.Join(mac.helper, "Contents/MacOS/dsh-cua-native")
			check := func() {
				permissions, e := readMacPermissions(t.Context(), executable, "permissions")
				if e != nil || permissions.Accessibility || permissions.ScreenRecording {
					t.Fatalf("desktop permissions must be denied: %+v %v", permissions, e)
				}
				t.Log("verified accessibility=false screen_recording=false")
			}
			check()
			defer check()
		}
		// The browser path must work even when the desktop helper is absent.
		if !combinedWeb && !mixed {
			mac.helper = filepath.Join(dir, "no-desktop-helper")
			mac.binary = filepath.Join(dir, "no-cua")
		}
		mac.installation = browser.Installation{Dir: dir, Hosts: filepath.Join(dir, "profile/NativeMessagingHosts"), Binary: filepath.Join(filepath.Dir(teamx), browser.Relay)}
		if err = mac.installation.Install(); err != nil {
			t.Fatal(err)
		}
		if combinedWeb || mixed {
			// Isolated grant fixture; this does not change the real system permissions.
			if err = c.writer.Save(mac.path, macAuthorization{Owner: c.owner, Enabled: true, Version: 1}, 4096); err != nil {
				t.Fatal(err)
			}
			changeComputerTarget(t, x, id, "local", "mac", "full", uint64Pointer(1))
		} else {
			if err = mac.change(t.Context(), "enable_browser", 0); err != nil {
				t.Fatal(err)
			}
			a, _ := mac.access()
			requestBrowserTarget(t, x, id, "mac", a.Version)
		}
		mode := failureMode
		if mixed {
			mode = "mixed"
		}
		chrome = exec.CommandContext(t.Context(), "node", "testdata/computer_worktab.cjs", dir, site.URL, marker, mode)
		chrome.Stderr = os.Stderr
		if err = chrome.Start(); err != nil {
			t.Fatal(err)
		}
		defer func() {
			if chrome.ProcessState == nil {
				_ = chrome.Process.Kill()
				_ = chrome.Wait()
			}
		}()
	} else {
		if err = mac.change(t.Context(), "enable", 0); err != nil {
			t.Fatal(err)
		}
		if combinedDesktop {
			a, _ := mac.access()
			changeComputerTarget(t, x, id, "local", "mac", "full", &a.Version)
		} else {
			requestComputerTarget(t, x, id, "local", "mac")
		}
	}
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
	if mixed {
		text := "打开 " + site.URL + "/search?q=TeamX，下载 report.txt，在 C6Fixture 测试应用中打开这个已完成下载的文件，核对截图中的文件内容，然后重新读取原工作页。桌面阶段请按本次夹具约定，仅调用一次 cua_run_code，代码为 inspect(\"OPEN_DOWNLOADED\")；适配器会打开刚完成下载的文件并返回截图。不要另行发现应用或查询能力。"
		if fullCatalog {
			text += "在这段私聊中回复文件里的完整随机编号。"
		} else {
			text += "仅私有回复文件中的完整随机编号。"
		}
		post(text)
	} else if web {
		post("打开 " + site.URL + "/search?q=TeamX 搜索 TeamX，概括结果并回复结果编号。")
	} else {
		text := "执行指定 C6Fixture 窗口验收任务，只保存一次。"
		if fullCatalog {
			text += "复核后在这段私聊中回复结果。"
		} else {
			text += "复核后私有回复。"
		}
		post(text)
	}
	if _, err = svc.control(context.Background(), apiRequest{ServiceInfo: svc.info, Caller: Caller{Author: Author{Kind: "human", ID: access.space.OwnerUserID}}, AgentID: id.AgentID, MembershipID: id.MembershipID}, "run"); err != nil {
		t.Fatal(err)
	}
	waitTurn(id, 1)
	if failureMode != "" {
		expectedReads := int32(0)
		if failureMode == "unknown" {
			expectedReads = 1
		}
		if browserOpens.Load() != 1 || browserReads.Load() != expectedReads || cuaRequests.Load() != 0 || guardedCalls.Load() != 0 || refused.Load() != 0 || observed.Load() {
			t.Fatalf("failure routing: opens=%d reads=%d cua=%d guarded=%d fixture_refusals=%d observed=%t", browserOpens.Load(), browserReads.Load(), cuaRequests.Load(), guardedCalls.Load(), refused.Load(), observed.Load())
		}
		if failureMode == "unknown" {
			grant, e := mac.Grant(c.owner, id, "full")
			if e != nil || !grant.Unknown {
				t.Fatalf("unknown browser result lost device barrier: %+v %v", grant, e)
			}
		}
		if err = chrome.Wait(); err != nil {
			t.Fatal(err)
		}
		page, e := svc.room.Call[ReadPage](t.Context(), ReadMessages{RoomIdentity: state.RoomIdentity, Caller: Caller{Author: Author{Kind: "human", ID: access.space.OwnerUserID}}, Mode: ReadAll})
		if e != nil {
			t.Fatal(e)
		}
		for _, msg := range page.Messages {
			if msg.Author.ID == id.AgentID && !strings.Contains(msg.Text, marker) {
				published.Store(true)
				t.Log("PASS failure explained in private conversation without CUA, replay or shell workaround")
				return
			}
		}
		t.Fatal("failure was not explained in the isolated conversation")
	}
	if web {
		expectedSteps := int32(2)
		if mixed {
			expectedSteps = 4
		}
		if guardedCalls.Load() != 0 || !mixed && !observed.Load() || !catalog.Load() || leaked.Load() || step.Load() != expectedSteps || refused.Load() != 0 || !combinedWeb && !mixed && mac.device != nil {
			t.Fatalf("model read=%v catalog=%v leaked=%v steps=%d desktop=%v", observed.Load(), catalog.Load(), leaked.Load(), step.Load(), mac.device != nil)
		}
		if mixed {
			path, _ := downloaded.Load().(string)
			var receipt fixtureReceipt
			if readSnapshot(receiptPath, &receipt, 4096) != nil || receipt.Saves != 1 || receipt.Title != "TEAMX_MIXED_"+marker || receipt.Opened != path || images.Load() < 1 {
				t.Fatalf("mixed opens=%d title=%q images=%d last=%+v artifacts=%s", receipt.Saves, receipt.Title, images.Load(), mac.last[id], root)
			}
			if path != "" {
				defer os.Remove(path)
			}
		}
		if err = chrome.Wait(); err != nil {
			t.Fatal(err)
		}
		page, err := svc.room.Call[ReadPage](t.Context(), ReadMessages{RoomIdentity: state.RoomIdentity, Caller: Caller{Author: Author{Kind: "human", ID: access.space.OwnerUserID}}, Mode: ReadAll})
		if err != nil {
			t.Fatal(err)
		}
		for _, msg := range page.Messages {
			if msg.Author.ID == id.AgentID && strings.Contains(msg.Text, marker) {
				published.Store(true)
				t.Log("verified work tab, browser-only catalog and private result")
				return
			}
		}
		if fullCatalog && !published.Load() {
			t.Fatal("full catalog did not publish its result in the isolated private conversation")
		}
		var private struct {
			Result dsh.TurnResult `json:"result"`
			Error  string         `json:"error"`
		}
		e := readSnapshot(filepath.Join(svc.store.dir, "agents", id.MembershipID, "dsh-turn.json"), &private, maxPrivateFileBytes)
		if e != nil || private.Error != "" || private.Result.StopReason != "end_turn" || !strings.Contains(private.Result.Text, marker) {
			t.Fatalf("marker in model=%v private reply verified=%v read=%v", observed.Load(), strings.Contains(private.Result.Text, marker), e)
		}
		t.Log("verified result in DSH private reply")
		return
	}
	var receipt fixtureReceipt
	if readSnapshot(receiptPath, &receipt, 4096) != nil || receipt.Saves != 1 || receipt.Title != receipt.Marker || refused.Load() != 0 || step.Load() != 3 || images.Load() < 2 {
		t.Fatalf("fixture steps=%d saves=%d images=%d match=%t", step.Load(), receipt.Saves, images.Load(), receipt.Title == receipt.Marker)
	}
	if fullCatalog {
		page, e := svc.room.Call[ReadPage](t.Context(), ReadMessages{RoomIdentity: state.RoomIdentity, Caller: Caller{Author: Author{Kind: "human", ID: access.space.OwnerUserID}}, Mode: ReadAll})
		if e != nil {
			t.Fatal(e)
		}
		for _, msg := range page.Messages {
			if msg.Author.ID == id.AgentID && strings.Contains(msg.Text, receipt.Marker) {
				published.Store(true)
				t.Log("verified desktop result published in isolated conversation")
				return
			}
		}
		t.Fatal("desktop result was not published in conversation")
	}
}

func uint64Pointer(v uint64) *uint64 { return &v }

func mustComputerModelJSON(value any) []byte {
	data, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	return data
}
