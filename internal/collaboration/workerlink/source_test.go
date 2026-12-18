package workerlink

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSourceDelta(t *testing.T) {
	base := Tree{"old": {[]byte("data"), false}, "gone": {[]byte(""), false}, "keep": {[]byte("stable"), true}}
	target := Tree{"dir/new": {[]byte("data"), true}, "keep": base["keep"]}
	server := t.TempDir()
	device := t.TempDir()
	if err := target.Materialize(device); err != nil {
		t.Fatal(err)
	}
	if err := base.Materialize(server); err != nil {
		t.Fatal(err)
	}
	original, err := Scan(server, true)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := Scan(device, false)
	if err != nil {
		t.Fatal(err)
	}
	undo, err := changed.Files.Diff(original)
	if err != nil {
		t.Fatal(err)
	}
	d, err := original.Files.Diff(changed)
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Put) != 1 || len(d.Remove) != 2 {
		t.Fatal("unexpected upload")
	}

	if err := os.Mkdir(filepath.Join(server, ".scion"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := Apply(t.Context(), server, filepath.Join(t.TempDir(), "stage"), original, d); err != nil {
		t.Fatal(err)
	}
	got, err := Scan(server, true)
	if err != nil || Digest(got.Files) != d.Target {
		t.Fatal("server mismatch", err)
	}
	restored, err := got.Target(undo)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := restored.WriteArchive(t.Context(), &buf); err != nil {
		t.Fatal(err)
	}
	if _, err := ReceiveArchive(&buf, t.TempDir(), d.Base); err != nil {
		t.Fatal("cannot recover original snapshot", err)
	}
	if err := os.WriteFile(filepath.Join(server, "keep"), []byte("mutate"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := restored.WriteArchive(t.Context(), &buf); !errors.Is(err, ErrSource) {
		t.Fatal("source changed after dispatch", err)
	}

	if err := Apply(t.Context(), server, filepath.Join(t.TempDir(), "stage"), original, d); !errors.Is(err, ErrSource) {
		t.Fatal("dirty baseline overwritten")
	}
	for _, bad := range []string{"../x", "/tmp/file", ".GIT/config", ".scion/data", "dir/.teamx/token", "dir/.env", "dir/new/child", "KEEP", "private.pem", "a\\b"} {
		d.Put[bad] = File{[]byte("x"), false}
		changed.Files[bad] = entry(d.Put[bad])
		d.Target = Digest(changed.Files)
		if _, err := original.Target(d); err == nil {
			t.Fatal(bad)
		}
		delete(d.Put, bad)
		delete(changed.Files, bad)
	}
	d.Target = d.Base
	if _, err := original.Target(d); err == nil {
		t.Fatal("self-reported digest trusted")
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(server, "link")); err == nil {
		if _, e := Scan(server, true); e == nil {
			t.Fatal("link accepted")
		}
	}
}

func TestRejectUnsafeArchive(t *testing.T) {
	for _, h := range []tar.Header{
		{Name: "../outside", Mode: 0600},
		{Name: ".scion/token", Mode: 0600},
		{Name: "link", Typeflag: tar.TypeSymlink, Linkname: "target", Mode: 0600},
		{Name: "mode", Mode: 04777},
	} {
		var b bytes.Buffer
		gz := gzip.NewWriter(&b)
		tw := tar.NewWriter(gz)
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := gz.Close(); err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		if _, err := ReceiveArchive(&b, dir, Digest(Manifest{})); err == nil {
			t.Fatal(h.Name)
		}
		if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
			t.Fatal("wrote unsafe entry", h.Name)
		}
	}
}
