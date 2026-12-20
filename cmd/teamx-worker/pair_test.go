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
	"testing"

	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/persistence"
)

func TestReplaceRevokedDevice(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "device.json")
	old := identity{Key: rand.Text(), Scope: link.Scope{Account: "alice", Space: "space", Execution: true, PerCollaboration: true}}
	fingerprint := link.Fingerprint(old.Key)
	// Drive the binding checks in order, then simulate an approval whose
	// response was lost before the new identity could be installed.
	legacy := true
	states := []link.BindingState{link.BindingActive, link.BindingExpired, "", link.BindingRevoked, link.BindingRevoked}
	next := identity{Key: rand.Text(), Scope: old.Scope, Isolated: true}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q link.PairRequest
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			t.Error(err)
			w.WriteHeader(400)
			return
		}
		out := link.PairResult{ID: q.ID, Scope: old.Scope}
		key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		switch {
		case q.Action == "binding" && q.ID == fingerprint && key == old.Key && len(states) > 0:
			if legacy && q.PairID != "" {
				w.WriteHeader(http.StatusBadRequest) // strict decoder on an older server
				return
			}
			if !legacy && states[0] == link.BindingExpired && q.PairID != "new" {
				t.Error("binding check lost the web application ID")
			}
			legacy = false
			out.Binding, states = states[0], states[1:]
			if out.Binding == "" {
				w.WriteHeader(http.StatusForbidden)
				return
			}
		case q.Action == "preview" && q.ID == "cancelled" && key != old.Key:
			w.WriteHeader(http.StatusForbidden)
			return
		case q.Action == "status" && q.ID == "next" && key == next.Key:
			out.Approved = true
		default:
			t.Errorf("unexpected %s", q.Action)
			w.WriteHeader(400)
			return
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer server.Close()
	old.Origin, next.Origin = server.URL, server.URL
	c := &link.Connector{Client: server.Client(), Origin: server.URL}
	writer := persistence.NewWriter(persistence.DefaultOperations())
	if err := writer.Save(path, old, 4096); err != nil {
		t.Fatal(err)
	}
	connect := func(pair string) (identity, error) { return deviceIdentity(t.Context(), c, dir, true, pair) }
	if got, err := connect("new"); err != nil || got != old {
		t.Fatal("active device must be reused", err)
	}
	if _, err := connect("new"); !errors.Is(err, errExpired) || !strings.Contains(err.Error(), "不会生成 8 位配对码") {
		t.Fatal("expired device must renew", err)
	}
	if _, err := connect("new"); err == nil || errors.Is(err, errDenied) {
		t.Fatal("ambiguous refusal must not rotate", err)
	}
	if _, err := connect("cancelled"); !errors.Is(err, errDenied) {
		t.Fatal("expected rejected application", err)
	}
	if got, err := connect(""); err != nil || got != old {
		t.Fatal("failed replacement changed old identity", err)
	}
	if err := writer.Save(filepath.Join(dir, "pairing.json"), pendingPair{next, "next"}, 4096); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got, err := connect("")
		if err != nil || got != next || got.executionRoot(dir) == old.executionRoot(dir) {
			t.Fatal("replacement must survive restart with isolated receipts", err)
		}
	}
	var archived identity
	if err := persistence.ReadJSON(filepath.Join(dir, "revoked-"+fingerprint+".json"), &archived, 4096); err != nil || archived != old {
		t.Fatal("old identity missing", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "pairing.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("pending approval not consumed", err)
	}
}
