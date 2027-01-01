//go:build integration || e2e

package room

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func TestLocalAccountsCLIAndIndependentModels(t *testing.T) {
	home := t.TempDir()
	auth := externalAuthConfig{Provider: "local"}
	s, path, stop := startConfiguredHostedServer(t, home, auth)
	cli := func(args ...string) localCredential {
		t.Helper()
		var out bytes.Buffer
		if err := runUserManagement(append(args, "--config", path), &out, io.Discard); err != nil {
			t.Fatal(err)
		}
		var credential localCredential
		if json.Unmarshal(out.Bytes(), &credential) != nil || !validAccessToken(credential.Token) {
			t.Fatal("missing issued token")
		}
		return credential
	}
	type owner struct {
		credential localCredential
		cookie     *http.Cookie
		space      string
	}
	var owners []owner
	for _, name := range []string{"alice", "bob"} {
		credential := cli("create", "--name", name)
		cookie, id := loginAccount(t, s, credential)
		waitSpaceState(t, s, id, "setup_required")
		input := setupModelInput{RequestID: "setup-" + name, ExpectedVersion: 1, ModelParameters: modelTestEntry("model-" + name).ModelParameters, APIKey: "key-" + name}
		w := hostedRequest(s, spaceRoute(id)+"/v1/setup/model", input, cookie, "")
		if w.Code != 202 {
			t.Fatal("model setup", w.Code, w.Body.String())
		}
		waitSpaceState(t, s, id, "ready")
		owners = append(owners, owner{credential, cookie, id})
	}
	if owners[0].credential.Token == owners[1].credential.Token || owners[0].space == owners[1].space {
		t.Fatal("merged identities")
	}
	var out bytes.Buffer
	if err := runUserManagement([]string{"create", "--name", "alice", "--config", path}, &out, io.Discard); err == nil || !strings.Contains(err.Error(), "already exists") || out.Len() != 0 {
		t.Fatal("duplicate account not reconciled", err)
	}
	// A broken output pipe loses only the receipt, never the account or its
	// recovery key. The CLI must direct the operator to reconcile before retry.
	if err := runUserManagement([]string{"create", "--name", "lost", "--config", path}, failedOutput{}, io.Discard); err == nil || !strings.Contains(err.Error(), "access users list") {
		t.Fatal("missing recovery guidance after lost output", err)
	}
	if err := runUserManagement([]string{"list", "--config", path}, &out, io.Discard); err != nil || !strings.Contains(out.String(), `"name":"lost"`) || strings.Contains(out.String(), "token") {
		t.Fatal("unable to reconcile account without exposing token", err)
	}
	stop()
	// Re-express this installation with a profile while retaining users,
	// sessions, Space identities and each owner's credentials.
	var doc map[string]any
	if err := toml.Unmarshal([]byte(managedProfile+localLoginInstance), &doc); err != nil {
		t.Fatal(err)
	}
	s, path, _ = startHostedWithConfig(t, home, doc)
	for i, o := range owners {
		if w := hostedRequest(s, "/v1/access/session", nil, o.cookie, ""); w.Code != 200 {
			t.Fatal("lost session after restart")
		}
		cookie, id := loginAccount(t, s, o.credential)
		if id != o.space {
			t.Fatal("lost space after restart")
		}
		other := owners[1-i]
		if w := hostedRequest(s, spaceRoute(other.space)+"/v1/setup", nil, cookie, ""); w.Code != 403 {
			t.Fatal("foreign model exposed", w.Code)
		}
		if w := hostedRequest(s, "/v1/spaces", nil, cookie, ""); w.Code != 200 || !strings.Contains(w.Body.String(), id) || strings.Contains(w.Body.String(), other.space) {
			t.Fatal("foreign space in user directory")
		}
		r := waitSpaceState(t, s, id, "ready")
		c, err := readStartupConfig(filepath.Join(r.roots.Home, "config.toml"), true, false)
		if err != nil || c.Models == nil {
			t.Fatal("lost model", err)
		}
		model, err := c.Models.resolve(modelSelection{Mode: "default"})
		if err != nil || model.ModelID != "model-"+o.credential.Name {
			t.Fatal("wrong model", err)
		}
		key, err := (&modelCredentials{dir: filepath.Join(r.roots.Home, "model-credentials")}).get(model.CredentialRef)
		if err != nil || key.Value != "key-"+o.credential.Name {
			t.Fatal("wrong model credential", err)
		}
	}
	reset := cli("reset", "--user", owners[0].credential.ID)
	if _, id := loginAccount(t, s, reset); id != owners[0].space {
		t.Fatal("reset changed space")
	}
	waitSpaceState(t, s, owners[0].space, "ready")
	if hostedRequest(s, "/v1/access/session", nil, owners[1].cookie, "").Code != 200 {
		t.Fatal("reset affected another account")
	}
	// A never-opened account still owns a reserved name, but no published Space.
	unused := cli("create", "--name", "unused")
	manage := func(args ...string) error {
		return runUserManagement(append(args, "--config", path), io.Discard, io.Discard)
	}
	if err := manage("disable", "--user", unused.ID); err != nil {
		t.Fatal(err)
	}
	if manage("delete", "--user", unused.ID) == nil {
		t.Fatal("missing name confirmation")
	}
	if err := manage("delete", "--user", unused.ID, "--name", unused.Name); err != nil {
		t.Fatal(err)
	}
	if next := cli("create", "--name", unused.Name); next.ID == unused.ID {
		t.Fatal("deleted account identity reused")
	}
}
