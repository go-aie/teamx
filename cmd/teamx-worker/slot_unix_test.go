//go:build darwin || (linux && (amd64 || arm64))

package main

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/persistence"
)

func TestDuplicateWorkerStart(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	slot, err := lockDevice(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer slot.Close()

	err = run(t.Context(), []string{"connect", "http://127.0.0.1:8088", "--state", dir})
	if err == nil || !strings.Contains(err.Error(), "Worker 已在运行") || !strings.Contains(err.Error(), "--max-workers") {
		t.Fatalf("unexpected duplicate start error: %v", err)
	}
	key := rand.Text()
	scope := link.Scope{Account: "alice", Space: "private", Execution: true, PerCollaboration: true}
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var q link.PairRequest
		if r.URL.Path != link.Prefix+"pair" || r.Header.Get("Authorization") != "Bearer "+key ||
			json.NewDecoder(r.Body).Decode(&q) != nil || q.Action != "binding" || q.ID != link.Fingerprint(key) || q.PairID != "current" {
			t.Error("duplicate may only check the current application with the original device key")
			w.WriteHeader(http.StatusForbidden)
			return
		}
		json.NewEncoder(w).Encode(link.PairResult{ID: q.ID, Scope: scope, Binding: link.BindingActive})
	}))
	defer server.Close()
	writer := persistence.NewWriter(persistence.DefaultOperations())
	for _, origin := range []string{"https://other.example", server.URL} {
		if err := writer.Save(filepath.Join(dir, "device.json"), identity{Origin: origin, Key: key, Scope: scope}, 4096); err != nil {
			t.Fatal(err)
		}
		err := run(t.Context(), []string{"connect", server.URL, "--state", dir, "--pair", "current"})
		if !errors.Is(err, errWorkerRunning) || origin != server.URL && calls.Load() != 0 {
			t.Fatal("duplicate must respect the device lock and original origin", err)
		}
	}
	if calls.Load() != 1 {
		t.Fatal("expected one binding check", calls.Load())
	}
	if _, err := lockDevice(filepath.Join(dir, "missing")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("lost directory error: %v", err)
	}
}
