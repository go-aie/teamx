//go:build e2e && darwin

package room

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/computer"
	"github.com/go-aie/teamx/internal/computer/browser"
	"github.com/go-aie/teamx/internal/computer/local"
)

func TestComputerBrowserRealLock(t *testing.T) {
	mode := os.Getenv("TEAMX_C9_COMBINED_SAFETY_REAL")
	combined := mode == "lock" || mode == "stop"
	if !combined && os.Getenv("TEAMX_C9_LOCK_REAL") != "1" {
		t.Skip("real lock and human unlock required")
	}
	cli := os.Getenv("TEAMX_COMPUTER_CLI")
	if !filepath.IsAbs(cli) {
		t.Fatal("isolated CLI required")
	}
	dir, err := os.MkdirTemp("/tmp", "teamx-lock-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	inst := browser.Installation{Dir: dir, Hosts: filepath.Join(dir, "profile/NativeMessagingHosts"), Binary: filepath.Join(filepath.Dir(cli), browser.Relay)}
	if err = inst.Install(); err != nil {
		t.Fatal(err)
	}
	control := filepath.Join(filepath.Dir(cli), "teamx-mac-control")
	if path := os.Getenv("TEAMX_C7_CONTROL"); filepath.IsAbs(path) {
		control = path
	}
	if !local.Desktop(control) {
		t.Fatal("unlock first")
	}
	d, err := local.OpenBrowser(filepath.Join(dir, "receipts"), control, inst)
	if err != nil {
		t.Fatal(err)
	}
	var app string
	if combined {
		app = filepath.Join(dir, "C6Fixture.app")
		build := exec.Command("python3", "-B", "-c", `import sys,pathlib,probe; probe.fixture_app(pathlib.Path(sys.argv[1]))`, dir)
		build.Dir = "../../packaging/computer/local"
		if out, e := build.CombinedOutput(); e != nil {
			t.Fatalf("fixture: %v %s", e, out)
		}
		fixture := exec.Command(filepath.Join(app, "Contents/MacOS/C6Fixture"))
		if e := fixture.Start(); e != nil {
			t.Fatal(e)
		}
		defer func() { _ = fixture.Process.Kill(); _ = fixture.Wait() }()
		desktop, e := local.OpenMac(t.Context(), filepath.Join(dir, "receipts"), filepath.Join(filepath.Dir(cli), "dsh"), control)
		if e != nil {
			t.Fatal(e)
		}
		d, e = local.Combine(desktop, d)
		if e != nil {
			t.Fatal(e)
		}
	}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<h1>Lock fixture</h1><p>TeamX search result LOCK</p><input aria-label="lock target" value="unchanged">`))
	}))
	defer site.Close()
	b := computer.Binding{Owner: computer.Owner{InstallationID: "lock", OwnerID: "owner", ComputerID: "space"}, Member: computer.Member{RoomID: "private", RoomInstance: "instance", AgentID: "A", MembershipID: "generation"}, Service: "isolated", Lease: "1"}
	scope := computer.Scope{Session: "lock-session", Turn: "1"}
	turn, err := d.Begin(t.Context(), b, scope, func() bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	defer turn.Stop(context.Background())
	chrome := exec.CommandContext(t.Context(), "node", "testdata/computer_worktab.cjs", dir, site.URL, "LOCK", "lock")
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
	call := func(id, tool string, args any) (json.RawMessage, error) {
		raw, _ := json.Marshal(args)
		return turn.Call(t.Context(), computer.Call{ID: id, Scope: scope, Tool: tool, Arguments: raw, ContractDigest: d.Contract().Digest})
	}
	if _, err = call("open", "browser_open", map[string]string{"url": site.URL + "/"}); err != nil {
		t.Fatal(err)
	}
	raw, err := call("read", "browser_read", map[string]string{})
	if err != nil {
		t.Fatal(err)
	}
	var result struct{ Content []struct{ Text string } }
	if json.Unmarshal(raw, &result) != nil || len(result.Content) != 1 {
		t.Fatal("read result")
	}
	// Read the ref from the exact observation returned to the caller.
	text := result.Content[0].Text
	var observation struct {
		Controls []struct{ Ref, Action string }
	}
	for i, c := range text {
		if c == '{' {
			err = json.Unmarshal([]byte(text[i:]), &observation)
			break
		}
	}
	if err != nil || len(observation.Controls) != 1 || observation.Controls[0].Action != "input" {
		t.Fatal("input ref", text)
	}
	ready := os.Getenv("TEAMX_C9_LOCK_READY")
	if ready != "" && !combined {
		if err = os.WriteFile(ready, []byte("ready"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	var nativeResult chan error
	var nativeStarted time.Time
	if combined {
		code := fmt.Sprintf(`const c6App = await cua.getApp(%q); const windows = (await c6App.getWindows()).filter(w => w.isOnScreen && w.bounds.width === 460 && w.title === "C6 Copy"); if(windows.length !== 1) throw new Error("fixture"); const c6Window = await c6App.getWindow(windows[0].windowId); inspect(await c6Window.getScreenshot())`, app)
		if _, err = call("desktop-observe", "cua_run_code", map[string]any{"code": code, "description": "Observe isolated C6Fixture before combined stop/lock test", "timeoutMs": 60000}); err != nil {
			t.Fatal(err)
		}
		started := filepath.Join(dir, "native-started")
		code = fmt.Sprintf(`const fs = await import("node:fs/promises"); await fs.writeFile(%q,"started"); await new Promise(resolve => setTimeout(resolve,30000)); await c6App.typeText("LATE"); await c6App.pressKey("Return")`, started)
		nativeResult = make(chan error, 1)
		nativeStarted = time.Now()
		go func() {
			_, e := call("desktop-inflight", "cua_run_code", map[string]any{"code": code, "description": "Isolated delayed input that must be cancelled by stop or lock", "timeoutMs": 60000})
			nativeResult <- e
		}()
		deadline := time.Now().Add(10 * time.Second)
		for {
			if _, e := os.Stat(started); e == nil {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("native pending program not observed")
			}
			time.Sleep(50 * time.Millisecond)
		}
	}
	deadline := time.Now()
	if mode == "stop" {
		t.Log("READY FOR LOCAL STOP BUTTON")
		if ready != "" {
			_ = os.WriteFile(ready, []byte("stop"), 0600)
		}
		deadline := time.Now().Add(25 * time.Second)
		for !d.Status(turn).Unknown && d.Status(turn).Reason != "turn_closed" {
			if time.Now().After(deadline) {
				t.Fatal("stop not observed before delayed input")
			}
			time.Sleep(100 * time.Millisecond)
		}
	} else {
		t.Log("READY FOR REAL LOCK")
		if combined && ready != "" {
			_ = os.WriteFile(ready, []byte("lock"), 0600)
		}
		deadline = time.Now().Add(2 * time.Minute)
		for local.Desktop(control) {
			if time.Now().After(deadline) {
				t.Fatal("lock not observed")
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Log("observed locked desktop")

	}
	deadline = time.Now().Add(10 * time.Second)
	for d.Status(turn).Reason != "turn_closed" && !d.Status(turn).Unknown {
		if time.Now().After(deadline) {
			t.Fatal("turn survived lock", d.Status(turn))
		}
		time.Sleep(50 * time.Millisecond)
	}
	if err = turn.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	args := map[string]string{"ref": observation.Controls[0].Ref, "text": "LATE INPUT MUST NOT APPEAR"}
	if _, err = call("late-locked", "browser_input", args); !computer.Is(err, computer.Stale) {
		t.Fatal("locked input admitted", err)
	}
	t.Log("stopped/locked turn closed and late browser input rejected")
	if mode == "stop" {
		if _, e := os.Stat(filepath.Join(dir, "receipts", "STOP")); e != nil {
			t.Fatal("stop did not persist in isolated device root", e)
		}
	}
	if combined {
		select {
		case e := <-nativeResult:
			if !computer.Is(e, computer.Unknown) {
				t.Fatal("native in-flight result", e)
			}
		case <-time.After(10 * time.Second):
			t.Fatal("native program survived")
		}
		if _, e := call("late-desktop", "cua_run_code", map[string]any{"code": `inspect("LATE")`}); !computer.Is(e, computer.Stale) {
			t.Fatal("late desktop admitted", e)
		}
		if err = turn.Stop(t.Context()); err != nil {
			t.Fatal(err)
		}
		var receipt struct {
			Saves  int
			Title  string
			Marker string
			Events []string
			Opened string
		}
		if readSnapshot(filepath.Join(dir, "receipt.json"), &receipt, 4096) != nil || receipt.Saves != 0 || receipt.Title != "C6 Copy" {
			t.Fatal("late desktop save", receipt)
		}
	}
	deadline = time.Now().Add(3 * time.Minute)
	for !local.Desktop(control) {
		if time.Now().After(deadline) {
			t.Fatal("unlock timeout")
		}
		time.Sleep(250 * time.Millisecond)
	}
	if _, err = call("late-unlocked", "browser_input", args); !computer.Is(err, computer.Stale) {
		t.Fatal("old turn resumed", err)
	}
	if err = os.WriteFile(filepath.Join(dir, "unlocked"), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if combined {
		// Keep the target app alive past the old program's planned write time.
		if remaining := time.Until(nativeStarted.Add(32 * time.Second)); remaining > 0 {
			time.Sleep(remaining)
		}
		var receipt struct {
			Saves  int
			Title  string
			Marker string
			Events []string
			Opened string
		}
		if readSnapshot(filepath.Join(dir, "receipt.json"), &receipt, 4096) != nil || receipt.Saves != 0 || receipt.Title != "C6 Copy" {
			t.Fatal("delayed desktop write survived cancellation", receipt)
		}
	}
	if err = chrome.Wait(); err != nil {
		t.Fatal(err)
	}
	t.Logf("PASS mode=%q combined=%t: closed turn, rejected late inputs, unchanged page and no replay", mode, combined)
}
