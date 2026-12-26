//go:build darwin || (linux && (amd64 || arm64))

package codex

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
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
		got := appServerEnv(t.Context(), "/worker", "/worker/native")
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
	w.v = state{Thread: "original", Runtime: hashText("binary"), HostDigest: hashText("host"), Version: "0.179.0", Model: Model, ConfigDigest: hashText(config), Workspace: "approved", Assignment: "assignment", Binding: agent.ExecutionBinding{Generation: filepath.Base(dir)}}
	if err := w.save(); err != nil {
		t.Fatal(err)
	}
	binary := filepath.Join(dir, "codex")
	for path, data := range map[string]string{binary: "binary", hostPath(binary): "host"} {
		if err := os.WriteFile(path, []byte(data), 0700); err != nil {
			t.Fatal(err)
		}
	}
	f := factory{binary: binary}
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
	// The only supported config upgrade pins the workspace as the project root.
	old, ok := strings.CutPrefix(config, "project_root_markers = []\n")
	if !ok {
		t.Fatal("workspace root is not pinned")
	}
	if DefaultSelection().sessionConfigDigest(hashText(old+"unexpected = true\n")) != "" {
		t.Fatal("unexpected configuration accepted")
	}
	w.v.ConfigDigest = hashText(old)
	if err = w.save(); err != nil {
		t.Fatal(err)
	}
	if saved, err := read(dir); err != nil || saved.ConfigDigest != hashText(config) || saved.Thread != w.v.Thread {
		t.Fatal("legacy session was not restored", err)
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
	if err = os.WriteFile(binary, []byte("upgrade"), 0700); err != nil {
		t.Fatal(err)
	}
	if f.CheckResume(dir) != ErrRuntime || f.CheckReset(dir) != nil {
		t.Fatal("upgrade must block resume but allow settlement")
	}
	if err = os.WriteFile(binary, []byte("binary"), 0700); err != nil {
		t.Fatal(err)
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
			w.v = state{Thread: "original", Runtime: hashText("binary"), HostDigest: hashText("host"), Version: "0.179.0", Model: Model, ConfigDigest: hashText(config), Assignment: "assignment", Binding: agent.ExecutionBinding{Generation: filepath.Base(dir)}, Active: true}
			page := &agent.RoomPage{Call: "call", Confirm: func(context.Context, string, string) error { return tc.rejection }}
			if err := w.confirmPage(t.Context(), native, "receive", page, agent.PageContent{Body: "answer", More: tc.more}); err != tc.rejection {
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

// A successful receive does not authorize a different installation or
// account to consume the pending work, even within the same open session.
func TestPendingWorkRechecksIdentity(t *testing.T) {
	dir := t.TempDir()
	w := worker{dir: dir, timeout: time.Second, writer: persistence.NewWriter(persistence.DefaultOperations())}
	w.binary, w.auth = filepath.Join(dir, "codex"), filepath.Join(dir, "auth.json")
	w.v = state{
		Thread: "original", Turn: "receive", Call: "call", BodySHA256: hashText("page"), PendingWork: true,
		Account: hashText("owner"), Runtime: hashText("binary"), HostDigest: hashText("host"), Version: "0.179.0",
		Model: Model, ConfigDigest: hashText(config), Binding: agent.ExecutionBinding{Generation: filepath.Base(dir)},
	}
	var err error
	if w.owner, err = lock(dir); err != nil {
		t.Fatal(err)
	}
	defer w.owner.Close()
	write := func(path, data string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(data), 0700); err != nil {
			t.Fatal(err)
		}
	}
	original := w.v
	write(hostPath(w.binary), "host")
	for _, tc := range []struct{ account, token, binary string }{
		{"other", "opaque", "binary"},
		{"owner", "header.eyJleHAiOjF9.signature", "binary"}, // exp = 1
		{"owner", "opaque", "upgrade"},
	} {
		write(w.auth, `{"auth_mode":"chatgpt","tokens":{"account_id":"`+tc.account+`","access_token":"`+tc.token+`"}}`)
		write(w.binary, tc.binary)
		if _, err := w.RunPrompt(t.Context(), nil); err == nil || errors.Is(err, errProof) {
			t.Fatal("expected denial before attaching the work thread", err)
		}
		if _, err := os.Stat(filepath.Join(dir, "native")); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("prepared an app-server with the changed identity")
		}
		saved, err := read(dir)
		if err != nil || saved != original {
			t.Fatal("lost pending work after identity change", err)
		}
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
	pins := runtimeID{Binary: hashText("binary"), Host: hashText("host")}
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

func TestHostPaths(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("CODEX_HOME", "")
	t.Setenv("TEAMX_CODEX_BINARY", "")
	t.Setenv("TEAMX_CODEX_AUTH", "")
	t.Setenv("PATH", home)
	if p, err := ReadPreferences(); err != nil || p.Selection != DefaultSelection() || p.ModelFromFile || p.EffortFromFile {
		t.Fatal(p, err)
	}
	if err := os.Mkdir(filepath.Join(home, ".codex"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".codex/config.toml"), []byte(`model = "gpt-6.1-terra"`), 0600); err != nil {
		t.Fatal(err)
	}
	if p, err := ReadPreferences(); err != nil || p.Model != "gpt-6.1-terra" || p.Effort != DefaultEffort || !p.ModelFromFile || p.EffortFromFile {
		t.Fatal(p, err)
	}
	path := filepath.Join(home, "codex")
	if err := os.WriteFile(path, []byte("#!/bin/sh\necho codex-cli 0.179.0"), 0700); err != nil {
		t.Fatal(err)
	}
	if b, a := Paths(); b != path || a != filepath.Join(home, ".codex/auth.json") {
		t.Fatal(b, a)
	}
	expired, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	if _, err := Preflight(expired, path, ""); !errors.Is(err, ErrRuntimeTimeout) || !strings.Contains(err.Error(), "codex ") {
		t.Fatal("runtime timeout", err)
	}
	if err := verifyNative(t.Context(), hostPath(path), "codex-code-mode-host", ErrCodeModeHost); !errors.Is(err, ErrCodeModeHost) || !strings.Contains(err.Error(), "文件不存在") {
		t.Fatal("missing companion", err)
	}
	if _, err := inspect(t.Context(), path); !errors.Is(err, ErrRuntime) || errors.Is(err, ErrRuntimeTimeout) {
		t.Fatal("accepted wrapper", err)
	}
	t.Setenv("CODEX_HOME", home)
	current := filepath.Join(home, "packages/app-server-daemon/current/bin/codex")
	if err := os.MkdirAll(filepath.Dir(current), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(current, []byte("native"), 0700); err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(current)
	if b, a := Paths(); b != real || a != filepath.Join(home, "auth.json") {
		t.Fatal(b, a)
	}
	t.Setenv("TEAMX_CODEX_BINARY", "missing")
	t.Setenv("TEAMX_CODEX_AUTH", "invalid")
	if b, a := Paths(); b != "missing" || a != "invalid" {
		t.Fatal(b, a)
	}
	file := filepath.Join(home, "config.toml")
	write := func(data string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(`model_reasoning_effort = "high"
project_root_markers = [".git"]
default_permissions = "worker"
[features]
hooks = true
plugins = true
[permissions.receive.network]
enabled = true
[mcp_servers.secret]
command = "/private"
[profiles.personal]
model = "private"
model_provider = "private"`)
	p, err := ReadPreferences()
	if err != nil || p.Model != Model || p.Effort != "high" || p.ModelFromFile || !p.EffortFromFile {
		t.Fatal(p, err)
	}
	if p.Selection.config(config) != strings.Replace(config, `"low"`, `"high"`, 1) {
		t.Fatal("inherited an unrelated setting")
	}
	for _, bad := range []string{`model = 1`, `model = ""`, `model_reasoning_effort = false`, `model_reasoning_effort = "secret"`, `model = "gpt-6.1-sol\"\n[features]\nhooks = true"`, `model = "gpt-6.1-sol"
model_provider = "secret"`, `model_reasoning_effort = "high"
openai_base_url = "secret"`, `model_reasoning_effort = "high"
profile = "secret"
[profiles.secret]
model_provider = "secret"`, `model = "secret`} {
		write(bad)
		if _, e := ReadPreferences(); e == nil || !strings.Contains(e.Error(), file) || strings.Contains(e.Error(), "secret") {
			t.Fatal("missing or unsafe error", e)
		}
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(file, 0700); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadPreferences(); err == nil {
		t.Fatal("non-file treated as missing")
	}
}

func TestNativeNPMDiscovery(t *testing.T) {
	if runtime.GOOS != "darwin" || runtime.GOARCH != "arm64" {
		t.Skip("Apple Silicon package layout")
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root)
	t.Setenv("CODEX_HOME", root)
	t.Setenv("TEAMX_CODEX_BINARY", "")
	pkg := filepath.Join(root, "node_modules/@openai/codex")
	js := filepath.Join(pkg, "bin/codex.js")
	native := filepath.Join(pkg, "node_modules/@openai/codex-darwin-arm64/vendor/aarch64-apple-darwin/bin/codex")
	for _, file := range []string{js, native} {
		if err := os.MkdirAll(filepath.Dir(file), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, nil, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(js, filepath.Join(root, "codex")); err != nil {
		t.Fatal(err)
	}
	if b, _ := Paths(); b != native {
		t.Fatal(b)
	}
}

func TestLoginChanged(t *testing.T) {
	path := filepath.Join(t.TempDir(), "auth.json")
	changed := LoginChanged(path)
	if changed() {
		t.Fatal("unchanged missing login")
	}
	write := func(access string) {
		if err := os.WriteFile(path, []byte(`{"auth_mode":"chatgpt","tokens":{"account_id":"fixture","access_token":"`+access+`"}}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("a")
	if !changed() {
		t.Fatal("initial login missed")
	}
	changed = LoginChanged(path)
	write("a")
	if changed() {
		t.Fatal("same login triggered a new probe")
	}
	write("b")
	if !changed() {
		t.Fatal("replacement login missed")
	}
}

func isolatedLaunch(t *testing.T) (CheckedRuntime, agent.Launch) {
	t.Helper()
	root := t.TempDir()
	dir := filepath.Join(root, "generation")
	binary, auth := filepath.Join(root, "codex"), filepath.Join(root, "auth.json")
	// These files match the checked digests but cannot run an app-server.
	// Opening and resuming must not launch one before the first real page.
	for path, data := range map[string]string{binary: "binary", hostPath(binary): "host", auth: `{"auth_mode":"chatgpt","tokens":{"account_id":"fixture","access_token":"test"}}`} {
		if err := os.WriteFile(path, []byte(data), 0700); err != nil {
			t.Fatal(err)
		}
	}
	r := CheckedRuntime{binary: binary, auth: auth, id: runtimeID{Binary: hashText("binary"), Host: hashText("host"), Version: "0.179.0"}}
	return r, agent.Launch{Workspace: t.TempDir(), StateDir: dir, ExecutionBinding: agent.ExecutionBinding{Generation: filepath.Base(dir)}}
}

func TestAwaitingFirstPage(t *testing.T) {
	r, l := isolatedLaunch(t)
	want := Selection{"gpt-6.1-terra", "high"}
	r.choice = want
	bind := func(agent.Launch) CLI { return nil }
	f := r.ForSession(want).Factory(bind)
	l.ToolEnv = map[string]string{"TEAMX_ASSIGNMENT_ID": "a"}
	dir := l.StateDir
	if _, err := r.ForSession(DefaultSelection()).Factory(bind).Open(t.Context(), l, false); err == nil {
		t.Fatal("started an unconfirmed target")
	}
	var w *worker
	for _, resume := range []bool{false, true} {
		c, err := f.Open(t.Context(), l, resume)
		if err != nil {
			t.Fatal(err)
		}
		w = c.(*worker)
		if w.v.selection() != want || w.v.ConfigDigest != hashText(want.config(newSessionConfig())) {
			t.Fatal("lost frozen assignment configuration")
		}
		if _, err = w.RunPrompt(t.Context(), nil); err != errProof {
			t.Fatal("work before page confirmation", err)
		}
		if !resume {
			page := &agent.RoomPage{Call: "original", Read: func(context.Context) (agent.PageContent, error) {
				t.Fatal("failed app-server startup requested input")
				return agent.PageContent{}, errProof
			}, Confirm: func(context.Context, string, string) error { return errProof }}
			if _, err = w.RunPage(t.Context(), nil, page); err == nil || !w.v.AwaitingPage || w.v.Active {
				t.Fatal("startup failure did not settle", err)
			}
		}
		if err = w.Close(t.Context()); err != nil {
			t.Fatal(err)
		}
		if !resume {
			r.choice = DefaultSelection()
			if _, err := r.ForSession(r.choice).Factory(bind).Open(t.Context(), l, true); err == nil {
				t.Fatal("wrong target resumed")
			}
			f = r.ForSession(want).Factory(bind)
		}
	}
	for _, change := range []func(*state){
		func(s *state) { s.Effort = "low" },
		func(s *state) { s.Model = Model },
		func(s *state) { s.ConfigDigest = hashText(config) },
		func(s *state) { s.AwaitingPage = false },
		func(s *state) { s.Thread = "old" },
		func(s *state) { s.Active = true },
		func(s *state) { s.PendingWork = true },
		func(s *state) { s.Ready = true },
		func(s *state) { s.Call = "old" },
	} {
		original := w.v
		change(&w.v)
		if err := w.save(); err != nil {
			t.Fatal(err)
		}
		if _, err := read(dir); err == nil {
			t.Fatal("accepted inconsistent or unsettled session")
		}
		w.v = original
	}
}

func TestInjectedPageRecovery(t *testing.T) {
	for _, more := range []bool{true, false} {
		r, l := isolatedLaunch(t)
		r.choice = Selection{Model, "high"}
		r.id.Version = "1.2.3-alpha.1"
		l.ExecutionBinding.MembershipID = "member"
		ctx := t.Context()
		send := func(context.Context, string, string) (string, error) { return "", errProof }
		f := r.MemberFactory(send)
		l.ToolEnv = map[string]string{"TEAMX_ASSIGNMENT_ID": "a"}
		if _, err := f.Open(ctx, l, false); err == nil {
			t.Fatal("member factory accepted an assignment")
		}
		l.ToolEnv = nil
		open := func(resume bool) *worker {
			c, err := f.Open(ctx, l, resume)
			if err != nil {
				t.Fatal(err)
			}
			return c.(*worker)
		}
		w := open(false)
		w.v.Thread, w.v.AwaitingPage = "thread", false
		page := agent.PageContent{Body: "body", More: more}
		// The request was written but the app-server did not return a response.
		s := &server{in: io.Discard, lines: bufio.NewScanner(strings.NewReader(""))}
		if err := w.injectPage(s, "call", page); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Fatal(err)
		}
		if err := w.Close(ctx); err != nil {
			t.Fatal(err)
		}
		if r.Factory(nil).CheckResume(l.StateDir) == nil {
			t.Fatal("changed delivery method")
		}
		other := r
		other.id.Version = "0.178.0"
		if _, err := other.MemberFactory(send).Open(ctx, l, true); err == nil {
			t.Fatal("changed CLI resumed an existing generation")
		}
		r.choice = DefaultSelection()
		f = r.MemberFactory(send)
		w = open(true)
		if w.v.selection() != (Selection{Model, "high"}) || w.v.Thread != "thread" {
			t.Fatal("resumed member adopted new preferences")
		}
		if w.v.More != more || !w.v.AwaitingProof || w.v.admitInjection("other", nil) == nil || w.v.admitInjection("call", nil) != nil {
			t.Fatal("uncertain delivery lost or superseded")
		}
		if _, err := w.RunPrompt(ctx, nil); err != errProof {
			t.Fatal("unconfirmed work", err)
		}
		if _, err := w.rolloutBody("call", false); err == nil {
			t.Fatal("accepted missing proof")
		}
		dir := filepath.Join(w.dir, "native", "sessions", "2026", "12", "22")
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		log := `{"type":"session_meta","payload":{"id":"thread","cli_version":"` + r.Version() + `"}}
{"type":"response_item","payload":{"id":"call","type":"message","role":"user","content":[{"type":"input_text","text":"body"}]}}
`
		write := func(data string) {
			if err := os.WriteFile(filepath.Join(dir, "rollout-test-thread.jsonl"), []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
		}
		confirmed := 0
		p := &agent.RoomPage{Call: "call", Confirm: func(_ context.Context, call, body string) error {
			if call != "call" || body != page.Body {
				t.Fatal("wrong original input")
			}
			confirmed++
			return nil
		}}
		input := receivedPage{call: p.Call}
		write(strings.Replace(log, r.Version(), other.Version(), 1))
		if err := w.confirmDelivery(ctx, p, &input); !errors.Is(err, errProof) || confirmed != 0 || !w.v.AwaitingProof {
			t.Fatal("confirmed history from another CLI", err)
		}
		write(log + `{"type":"event_msg","payload":{"type":"thread_settings_applied"}}` + "\n")
		savedDigest, err := w.historyDigest()
		w.v.HistorySHA256 = savedDigest
		if err != nil || w.checkHistory() != nil {
			t.Fatal("original history", err)
		}
		write(log)
		if w.checkHistory() == nil {
			t.Fatal("accepted deletion of a complete native record")
		}
		w.v.HistorySHA256, err = w.historyDigest()
		if err != nil {
			t.Fatal(err)
		}
		if err := w.confirmDelivery(ctx, p, &input); err != nil || confirmed != 1 {
			t.Fatal("expected one confirmation", err)
		}
		if err := w.save(); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(ctx); err != nil {
			t.Fatal(err)
		}
		w = open(true)
		native := thread{ID: "thread"}
		if w.v.beginWork(native) == nil {
			t.Fatal("accepted injection as receive turn")
		}
		if more {
			if w.v.admitInjection("next", nil) != nil || w.v.admitInjection("call", nil) == nil || w.beginReceivedWork(ctx, native, "call", page.Body, "") == nil {
				t.Fatal("wrong continuation for non-final page")
			}
		} else {
			write(strings.Replace(log, `"body"`, `"edited"`, 1))
			if w.beginReceivedWork(ctx, native, "call", page.Body, "") == nil || w.v.Ready {
				t.Fatal("accepted altered native proof")
			}
			write(log)
			w.authorize = func(context.Context) error { return context.Canceled }
			if err := w.beginReceivedWork(ctx, native, "call", page.Body, ""); err != context.Canceled || w.v.Ready || !w.v.PendingWork {
				t.Fatal("revoked recovery released work", err)
			}
			w.authorize = nil
			closed := &agent.ClosedPage{Call: "call", BodySHA256: hashText(page.Body)}
			if w.v.admitInjection("next", closed) != nil || w.v.admitInjection("call", closed) == nil {
				t.Fatal("only a new page may follow a closed work item")
			}
			closed.BodySHA256 = hashText("other")
			if w.v.admitInjection("next", closed) == nil {
				t.Fatal("wrong page receipt")
			}
			if w.v.admitInjection("next", nil) == nil || w.beginReceivedWork(ctx, native, "call", page.Body, "") != nil || w.v.admitInjection("call", nil) != ErrWorkReleased {
				t.Fatal("wrong continuation for final page")
			}
		}
		if err := w.Close(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

// No app-server is available here. Only a settled, fully bound checkpoint
// can distinguish a missing file from an unreadable or changed history.
func TestMemberPageRecovery(t *testing.T) {
	r, l := isolatedLaunch(t)
	r.choice, r.account = DefaultSelection(), hashText("fixture")
	l.ExecutionBinding.MembershipID, l.Instructions = "member", "role"
	f := r.ForSession(r.choice).RoomMemberFactory("next", nil, func(context.Context, string, string, string) (string, error) { return "", errProof }, nil).(factory)
	c, err := f.Open(t.Context(), l, false)
	if err != nil {
		t.Fatal(err)
	}
	w := c.(*worker)
	w.v.AwaitingPage, w.v.Thread = false, "thread"
	if err := w.bindPage("call", agent.PageContent{Body: "body"}, nil); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(w.dir, "native", "sessions", "2026", "12", "26", "rollout-test-thread.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	log := []byte(`{"type":"session_meta","payload":{"id":"thread","cli_version":"0.179.0"}}
{"type":"response_item","payload":{"id":"call","type":"message","role":"user","content":[{"type":"input_text","text":"body"}]}}
`)
	if err := os.WriteFile(path, log, 0600); err != nil {
		t.Fatal(err)
	}
	w.v.HistorySHA256, err = w.historyDigest()
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	original := w.v
	p := PageRecovery{Binding: l.ExecutionBinding, StateDir: w.dir, Workspace: l.Workspace, Call: "call", BodyDigest: hashText("body"), RoleDigest: hashText("role")}
	check := func(t *testing.T, wantOK, wantMissing bool) {
		t.Helper()
		if err := w.save(); err != nil {
			t.Fatal(err)
		}
		_, missing, err := f.RecoverPage(p, func(context.Context) error { t.Fatal("authorized before receipt"); return nil })
		if (err == nil) != wantOK || missing != wantMissing {
			t.Fatal("unexpected recovery", missing, err)
		}
	}
	check(t, true, false)
	for name, change := range map[string]func(*state){
		"active":         func(s *state) { s.Active = true },
		"released":       func(s *state) { s.AwaitingProof, s.Ready = false, true },
		"later page":     func(s *state) { s.More = true },
		"account":        func(s *state) { s.Account = "other" },
		"identity":       func(s *state) { s.Binding.UserID = "other" },
		"workspace":      func(s *state) { s.Workspace += "other" },
		"installation":   func(s *state) { s.HostDigest = hashText("other") },
		"role":           func(s *state) { s.Instructions += "other" },
		"tools":          func(s *state) { s.ToolDigest = hashText("other") },
		"call":           func(s *state) { s.Call = "other" },
		"body":           func(s *state) { s.BodySHA256 = hashText("other") },
		"history":        func(s *state) { s.HistorySHA256 = hashText("other") },
		"old checkpoint": func(s *state) { s.Rollout = "" },
		"effort":         func(s *state) { s.Effort = "high"; s.ConfigDigest = hashText(s.selection().config(newSessionConfig())) },
	} {
		t.Run(name, func(t *testing.T) {
			w.v = original
			change(&w.v)
			check(t, false, false)
		})
	}
	w.v = original
	w.v.AwaitingProof, w.v.Ready = false, true
	p.Released = true
	check(t, true, false)
	p.Supplemental = true
	check(t, false, false)
	p.Supplemental = false
	if err := os.WriteFile(path, log[:len(log)/2], 0600); err != nil {
		t.Fatal(err)
	}
	check(t, false, false)
	other := path + ".other.jsonl"
	if err := os.Rename(path, other); err != nil {
		t.Fatal(err)
	}
	check(t, false, false)
	if err := os.Remove(other); err != nil {
		t.Fatal(err)
	}
	check(t, true, true)
	w.v, p.Released = original, false
	check(t, true, true)
	if err := os.Symlink("unavailable", path); err != nil {
		t.Fatal(err)
	}
	check(t, false, false)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Dir(path)); err != nil {
		t.Fatal(err)
	}
	check(t, false, false)
}
