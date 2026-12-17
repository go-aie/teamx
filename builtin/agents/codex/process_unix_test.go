//go:build darwin || (linux && (amd64 || arm64))

package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/persistence"
)

func TestAppServerEnv(t *testing.T) {
	t.Setenv("TEAMX_ADMIN_TOKEN", "private")
	t.Setenv("OPENAI_API_KEY", "private")
	t.Setenv("CODEX_HOME", "/host")
	want := []string{"PATH=/usr/bin:/bin", "HOME=/worker", "CODEX_HOME=/worker/native"}
	for _, key := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy", "SSL_CERT_FILE"} {
		t.Setenv(key, "test-"+key)
		want = append(want, key+"=test-"+key)
	}
	for _, dir := range []string{"", "/certs"} {
		t.Setenv("SSL_CERT_DIR", dir)
		if dir != "" {
			want = append(want, "SSL_CERT_DIR="+dir)
		}
		got := appServerEnv("/worker", "/worker/native")
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatal("unexpected app-server environment")
		}
	}
}

func TestCancellationJoinsGroup(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-c", "sleep 30 & echo started; wait")
	group(cmd)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	started := bufio.NewScanner(stdout).Scan()
	cancel()
	if cmd.Wait() == nil || !started || !settled(cmd.Process.Pid) {
		t.Fatal("worker child still active or cancellation not observed")
	}
}

func TestClosedSessionChecks(t *testing.T) {
	dir := t.TempDir()
	w := worker{dir: dir, writer: persistence.NewWriter(persistence.DefaultOperations())}
	w.v = state{Thread: "original", Runtime: pinned.binary, Model: Model, ConfigDigest: hashText(config), Workspace: "approved", Assignment: "assignment", Binding: agent.ExecutionBinding{Generation: filepath.Base(dir)}}
	if err := w.save(); err != nil {
		t.Fatal(err)
	}
	f := factory{}
	owner, err := lock(dir)
	if err != nil {
		t.Fatal(err)
	}
	if f.CheckReset(dir) == nil {
		t.Fatal("live thread considered settled")
	}
	owner.Close()
	if err = f.CheckResume(dir); err != nil {
		t.Fatal(err)
	}
	l := agent.Launch{ExecutionBinding: w.v.Binding, Workspace: w.v.Workspace, StateDir: dir, ToolEnv: map[string]string{"TEAMX_ASSIGNMENT_ID": "assignment"}}
	if err = f.CheckResumeConfig(l); err != nil {
		t.Fatal(err)
	}
	l.ToolEnv["TEAMX_ASSIGNMENT_ID"] = "other"
	if f.CheckResumeConfig(l) == nil {
		t.Fatal("resumed for a different assignment")
	}
	l.ToolEnv["TEAMX_ASSIGNMENT_ID"] = w.v.Assignment
	l.ExecutionBinding.MembershipID = "another"
	if f.CheckResumeConfig(l) == nil {
		t.Fatal("resumed for a different member")
	}
	w.v.Active = true
	if err = w.save(); err != nil {
		t.Fatal(err)
	}
	if f.CheckReset(dir) == nil || f.CheckResume(dir) == nil {
		t.Fatal("unsettled generation accepted")
	}
}

func TestPauseAfterPageConfirmation(t *testing.T) {
	var native thread
	if err := json.Unmarshal([]byte(`{"id":"original","turns":[{"id":"receive","items":[{"type":"userMessage","clientId":"call","content":[{"type":"text","text":"answer"}]}]}]}`), &native); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name      string
		more      bool
		rejection error
	}{
		{"unconfirmed", false, context.Canceled}, {"another page", true, nil}, {"confirmed", false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			w := worker{dir: dir, writer: persistence.NewWriter(persistence.DefaultOperations())}
			w.v = state{Thread: "original", Runtime: pinned.binary, Model: Model, ConfigDigest: hashText(config), Assignment: "assignment", Binding: agent.ExecutionBinding{Generation: filepath.Base(dir)}, Active: true}
			page := &agent.RoomPage{Call: "call", Body: "answer", More: tc.more, Confirm: func(context.Context, string, string) error { return tc.rejection }}
			if err := w.confirmPage(t.Context(), native, "receive", page); err != tc.rejection {
				t.Fatal(err)
			}
			// Same checkpoint as RunPage after the receive process has exited.
			w.v.Active = false
			if err := w.save(); err != nil {
				t.Fatal(err)
			}
			saved, err := read(dir)
			if err != nil {
				t.Fatal(err)
			}
			changed := native
			changed.ID = "other"
			if saved.beginWork(changed) == nil {
				t.Fatal("wrong thread")
			}
			native.Turns[0].Items[0].Content[0].Text = "changed"
			if saved.beginWork(native) == nil {
				t.Fatal("wrong body")
			}
			native.Turns[0].Items[0].Content[0].Text = "answer"
			if (saved.beginWork(native) == nil) != (tc.rejection == nil && !tc.more) {
				t.Fatal("wrong continuation admission")
			}
		})
	}
}

func TestExitedParentDoesNotSettleTools(t *testing.T) {
	// A crashed app-server can leave a live tool in its process group.
	cmd := exec.CommandContext(t.Context(), "/bin/sh", "-c", "sleep 30 & kill -KILL $$")
	group(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	parentFailed := cmd.Wait() != nil
	premature := settled(cmd.Process.Pid)
	if !parentFailed || premature {
		t.Error("lost track of surviving tool")
	}
	if err := cmd.Cancel(); err != nil || !settled(cmd.Process.Pid) {
		t.Fatal("tool cleanup failed", err)
	}
}

func TestRuntimeNeedsMatchingToolHost(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "codex")
	host := filepath.Join(dir, "codex-code-mode-host")
	pins := runtimePins{binary: hashText("binary"), host: hashText("host")}
	if err := os.WriteFile(binary, []byte("binary"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := pins.check(binary); err != ErrCodeModeHost {
		t.Fatal("missing host", err)
	}
	for _, data := range []string{"wrong", "host"} {
		if err := os.WriteFile(host, []byte(data), 0700); err != nil {
			t.Fatal(err)
		}
		if err := pins.check(binary); (err == nil) != (data == "host") {
			t.Fatal(data, err)
		}
	}
	if err := os.Chmod(host, 0600); err != nil {
		t.Fatal(err)
	}
	if err := pins.check(binary); err != ErrCodeModeHost {
		t.Fatal("non-executable host", err)
	}
}
