package local

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/computer"
	"github.com/go-aie/teamx/internal/computer/browser"
	"github.com/go-aie/teamx/internal/persistence"
)

// Exercise real Chrome and Native Messaging, with an isolated local device
// and loopback-only pages. No desktop permissions or model are involved.
func TestBrowserTimedChrome(t *testing.T) {
	if os.Getenv("TEAMX_TEST_TIMED_CHROME") != "1" {
		t.Skip("opt in to isolated Chrome")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	dir, err := os.MkdirTemp("/tmp", "tx-consent-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	inst := browser.Installation{Dir: dir, Hosts: filepath.Join(dir, "profile", "NativeMessagingHosts"), Binary: filepath.Join(dir, "native")}
	if out, err := exec.CommandContext(ctx, "go", "build", "-o", inst.Binary, "../browser/native").CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	if err := inst.Install(); err != nil {
		t.Fatal(err)
	}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, "<p>turn %s</p>", r.URL.Path) }))
	defer site.Close()
	cmd := exec.CommandContext(ctx, "node", "testdata/timed_chrome.cjs", dir, site.URL)
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	d := &Device{root: t.TempDir(), worktab: &inst, contract: browser.Contract(), writer: persistence.NewWriter(persistence.DefaultOperations())}
	var consent browser.Consent
	defer consent.Revoke()
	first := begin(t, d, "space")
	for i := 1; i <= 2; i++ {
		turn := first
		if i == 2 {
			turn, err = d.Begin(ctx, first.binding, computer.Scope{Session: first.scope.Session, Turn: "2"}, func() bool { return true })
			if err != nil {
				t.Fatal(err)
			}
		}
		turn.ConfigureBrowser(&consent, 30)
		for _, op := range []string{"open", "read"} {
			args := map[string]string{}
			if op == "open" {
				args["url"] = fmt.Sprintf("%s/%d", site.URL, i)
			}
			raw, _ := json.Marshal(args)
			result, err := turn.Call(ctx, computer.Call{Scope: turn.scope, ID: fmt.Sprintf("%s-%d", op, i), Tool: "browser_" + op, Arguments: raw, ContractDigest: d.contract.Digest})
			if err != nil || op == "read" && !strings.Contains(string(result), fmt.Sprintf("turn /%d", i)) {
				t.Fatalf("turn %d %s: %s %v", i, op, result, err)
			}
		}
		if err := turn.Finish(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
}
