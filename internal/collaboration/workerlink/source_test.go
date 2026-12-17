package workerlink

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSourceDelta(t *testing.T) {
	base := Tree{"old": {[]byte("data"), false}, "gone": {[]byte(""), false}, "keep": {[]byte("stable"), true}}
	target := Tree{"dir/new": {[]byte("data"), true}, "keep": base["keep"]}
	d := base.Diff(target)
	if len(d.Put) != 1 || len(d.Remove) != 2 {
		t.Fatal("unexpected upload")
	}
	server := t.TempDir()
	if err := base.Materialize(server); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(server, ".scion"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := Apply(t.Context(), server, filepath.Join(t.TempDir(), "stage"), base, d); err != nil {
		t.Fatal(err)
	}
	if got, e := Scan(server, true); e != nil || Digest(got) != d.Target {
		t.Fatal("server mismatch", e)
	}
	if err := Apply(t.Context(), server, filepath.Join(t.TempDir(), "stage"), base, d); !errors.Is(err, ErrSource) {
		t.Fatal("dirty baseline overwritten")
	}
	for _, bad := range []string{"../x", "/tmp/file", ".GIT/config", ".scion/data", "dir/.teamx/token", "dir/.env", "dir/new/child", "KEEP", "private.pem", "a\\b"} {
		target[bad] = File{[]byte("x"), false}
		if _, err := base.Target(base.Diff(target)); err == nil {
			t.Fatal(bad)
		}
		delete(target, bad)
	}
	d.Target = d.Base
	if _, err := base.Target(d); err == nil {
		t.Fatal("self-reported digest trusted")
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(server, "link")); err == nil {
		if _, e := Scan(server, true); e == nil {
			t.Fatal("link accepted")
		}
	}
}
