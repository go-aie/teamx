package srt

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func TestProtectedReadAheadPreservesOriginalDigest(t *testing.T) {
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for i := range 97 {
		path := filepath.Join(root, fmt.Sprintf("%03d", i))
		data := bytes.Repeat([]byte{byte(i)}, i*4096)
		if err := os.WriteFile(path, data, 0600|os.FileMode(i%2)*0100); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(root, "empty"), 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink("001", link); err != nil {
		t.Fatal(err)
	}
	check := func(string, os.FileInfo) error { return nil }
	want, err := DigestPath(root)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := digestProtectedTree(root, check); err != nil || got != want {
		t.Fatal("read-ahead changed legacy bytes", got, want, err)
	}
	denied := errors.New("protected path denied")
	if _, err := digestProtectedTree(root, func(path string, _ os.FileInfo) error {
		if filepath.Base(path) == "095" {
			return denied
		}
		return nil
	}); !errors.Is(err, denied) {
		t.Fatal("late protection failure accepted", err)
	}
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Fatal(err)
	}
	if _, err := digestProtectedTree(root, check); err == nil {
		t.Fatal("escaping symlink accepted")
	}
}
