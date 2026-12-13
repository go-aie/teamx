package browser

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/go-aie/teamx/internal/computer/browser/registration"
)

func TestBrowserRegistration(t *testing.T) {
	root := t.TempDir()
	i := Installation{Dir: filepath.Join(root, "private"), Hosts: filepath.Join(root, "Chrome", "NativeMessagingHosts"), Binary: filepath.Join(root, "binary")}
	if err := os.WriteFile(i.Binary, []byte("relay"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := i.install(""); err != nil {
		t.Fatal(err)
	}
	if registration.StoreID == "" && (!i.Installed() || i.NeedsUpdate() || registration.Held(i.Dir, registration.Presence)) {
		t.Fatal("expected prepared, disconnected installation")
	}
	probe := filepath.Join(i.Hosts, host+".status.json")
	if err := os.Remove(probe); err != nil {
		t.Fatal(err)
	}
	if !i.NeedsUpdate() {
		t.Fatal("legacy installation needs the status host")
	}
	const id = "abcdefghijklmnopabcdefghijklmnop"
	external := filepath.Join(root, "Chrome", "External Extensions", id+".json")
	if err := i.install(id); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{probe, filepath.Join(i.Hosts, host+".json")} {
		raw, err := os.ReadFile(p)
		if err != nil || !bytes.Contains(raw, []byte(registration.Origin(id))) || bytes.Contains(raw, []byte(registration.Origin(""))) {
			t.Fatalf("incorrect store identity: %s %v", raw, err)
		}
	}
	raw, err := os.ReadFile(external)
	if err != nil || string(raw) != `{"external_update_url":"https://clients2.google.com/service/update2/crx"}` {
		t.Fatalf("invalid store registration %q %v", raw, err)
	}
	if err := i.install(id); err != nil {
		t.Fatal(err)
	}
	other := i
	other.Dir = filepath.Join(root, "other")
	if err := other.install(id); err == nil {
		t.Fatal("replaced another installation")
	}
	if err := os.WriteFile(external, []byte("foreign"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := i.install(id); err == nil {
		t.Fatal("overwrote external settings")
	}
}
