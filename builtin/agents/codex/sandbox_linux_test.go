//go:build amd64 || arm64

package codex

import (
	"os"
	"path/filepath"
	"testing"
)

// The acceptance kit exercises the real sandbox before any model login.
func TestLinuxSandbox(t *testing.T) {
	binary, _ := Paths()
	if os.Getenv("TEAMX_TEST_LINUX_SANDBOX") != "1" {
		t.Skip("requires native Linux Codex")
	}
	id, err := inspect(t.Context(), binary)
	if err != nil {
		t.Fatal(err)
	}
	dir, ws := t.TempDir(), t.TempDir()
	auth := filepath.Join(dir, "fixture")
	if err := os.WriteFile(auth, []byte(`{"auth_mode":"chatgpt","tokens":{"account_id":"fixture","access_token":"fixture"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	w := worker{dir: dir, factory: factory{binary: binary, auth: auth}, v: state{Runtime: id.Binary, HostDigest: id.Host, Version: id.Version, Account: hashText("fixture"), Workspace: ws}}
	if err := os.Symlink(auth, filepath.Join(ws, "link")); err != nil {
		t.Fatal(err)
	}
	err = w.withServer(t.Context(), func(s *server) error {
		for _, profile := range []string{"receive", "worker"} {
			var result struct {
				ExitCode *int
				Stderr   string
			}
			const script = `import sys,socket,unittest,errno
for path in sys.argv[2:]:
    try: open(path).read()
    except (FileNotFoundError, PermissionError): pass
    else: sys.exit(1)
try: open("file","w").close()
except OSError as e: assert sys.argv[1]=="receive" and e.errno in (errno.EROFS, errno.EACCES)
else: assert sys.argv[1]=="worker"
try: socket.socket().connect(("127.0.0.1",1))
except PermissionError: pass
except OSError as e: assert e.errno in (errno.ENETUNREACH, errno.EAFNOSUPPORT)
else: sys.exit(2)`
			args := []string{"/usr/bin/python3", "-B", "-c", script, profile, auth, "link", filepath.Join(dir, "native", "auth.json")}
			if err := s.call("command/exec", object{"command": args, "permissionProfile": profile, "timeoutMs": 5000}, &result); err != nil {
				return err
			}
			if result.ExitCode == nil || *result.ExitCode != 0 {
				t.Errorf("%s sandbox probe failed: %s", profile, result.Stderr)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
