package codex

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/persistence"
)

func TestMacSessionPath(t *testing.T) {
	for _, settings := range []string{config, pythonConfig()} {
		previous := strings.TrimPrefix(settings, "project_root_markers = []\n")
		for _, saved := range []string{settings, previous} {
			w := worker{v: state{ConfigDigest: DefaultSelection().sessionConfigDigest(hashText(saved))}}
			got, _, err := w.appServerSettings(t.Context(), t.TempDir())
			if err != nil || got != settings || w.v.ConfigDigest != hashText(settings) {
				t.Fatal("saved PATH not preserved", err)
			}
		}
	}
	if DefaultSelection().sessionConfigDigest(hashText("other")) != "" || !strings.Contains(pythonConfig(), `PATH = "`+pythonBin+`:/usr/bin:/bin"`) {
		t.Fatal("unexpected sandbox configuration")
	}
}

func TestMacPythonSandbox(t *testing.T) {
	if os.Getenv("TEAMX_TEST_MAC_PYTHON") != "1" {
		t.Skip("requires native Codex and Command Line Tools Python")
	}
	binary, _ := Paths()
	root := t.TempDir()
	auth := filepath.Join(root, "fixture")
	if err := os.WriteFile(auth, []byte(`{"auth_mode":"chatgpt","tokens":{"account_id":"fixture","access_token":"fixture"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "test_base.py"), []byte("import unittest\nclass Base(unittest.TestCase):\n def test_value(self): self.assertEqual(7,7)\n"), 0600); err != nil {
		t.Fatal(err)
	}
	f := factory{binary: binary, auth: auth, bind: func(agent.Launch) CLI { return nil }}
	l := agent.Launch{Workspace: ws, StateDir: filepath.Join(root, "probe"), ExecutionBinding: agent.ExecutionBinding{Generation: "probe", Probe: true}, ToolEnv: map[string]string{"TEAMX_ASSIGNMENT_ID": "probe"}}
	c, err := f.Open(t.Context(), l, false)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close(t.Context())
	w := c.(*worker)
	err = w.withServer(t.Context(), func(s *server) error {
		if !w.usesFrameworkPython() {
			t.Fatal("framework unavailable")
		}
		for _, profile := range []string{"worker", "receive"} {
			var result struct {
				ExitCode *int
				Stderr   string
			}
			if err := s.call("command/exec", object{"command": []string{"python3", "-B", "-m", "unittest", "discover", "-s", ".", "-p", "test_base.py", "-v"}, "permissionProfile": profile, "timeoutMs": 5000}, &result); err != nil {
				return err
			}
			if result.ExitCode == nil || (*result.ExitCode == 0) != (profile == "worker") || profile == "worker" && !strings.Contains(result.Stderr, "Ran 1 test") {
				t.Errorf("%s: unexpected Python access: %s", profile, result.Stderr)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A failed interpreter may fall back before the first thread. A broken
// app-server connection must not retry the caller or change its configuration.
func TestMacPythonFallback(t *testing.T) {
	for _, tc := range []struct {
		name, reply string
		fallback    bool
	}{
		{"unavailable", `{"id":2,"result":{"exitCode":1}}`, true},
		{"missing result", `{"id":2,"result":{}}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			binary, auth := filepath.Join(dir, "codex"), filepath.Join(dir, "fixture")
			const script = `#!/bin/sh
read -r init
echo '{"id":1,"result":{}}'
read -r initialized
read -r probe
echo '`
			for path, data := range map[string]string{binary: script + tc.reply + "'\n", hostPath(binary): "host", auth: `{"auth_mode":"chatgpt","tokens":{"account_id":"fixture","access_token":"fixture"}}`} {
				if err := os.WriteFile(path, []byte(data), 0700); err != nil {
					t.Fatal(err)
				}
			}
			w := worker{dir: dir, factory: factory{binary: binary, auth: auth}, writer: persistence.NewWriter(persistence.DefaultOperations())}
			w.v = state{Runtime: executableDigest(binary), HostDigest: executableDigest(hostPath(binary)), Version: "0.179.0", Model: Model, Binding: agent.ExecutionBinding{Generation: filepath.Base(dir)}, Workspace: t.TempDir(), Account: hashText("fixture"), AwaitingPage: true, ConfigDigest: hashText(pythonConfig())}
			calls := 0
			err := w.withServer(t.Context(), func(*server) error { calls++; return nil })
			if !tc.fallback {
				if err == nil || calls != 0 || !w.usesFrameworkPython() {
					t.Fatal("failed RPC changed session", err)
				}
				return
			}
			saved, e := read(dir)
			if err != nil || calls != 1 || e != nil || saved.ConfigDigest != hashText(config) {
				t.Fatal("fallback not saved", calls, err, e)
			}
		})
	}
}
