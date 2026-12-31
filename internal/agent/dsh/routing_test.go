package dsh

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/go-aie/teamx/internal/modelrouting"
)

func TestRoutingResumeRequiresFrozenProvider(t *testing.T) {
	opts := fixtureOptions(t)
	opts.Credential = &Credential{Ref: "local", Value: "local-key"}
	opts.InputBridge = true
	plain, digest := profile(opts), configDigest(opts)
	opts.Routing = modelrouting.Plugin{ID: "fixture", Ready: "fixtureReady", Source: "// provider", Protocol: opts.Model.Protocol, BaseURL: opts.Model.BaseURL, ModelID: opts.Model.ModelID, Profiles: []modelrouting.Profile{{Value: "balanced"}}}
	if !reflect.DeepEqual(plain, profile(opts)) || digest != configDigest(opts) {
		t.Fatal("unselected provider changed the old Session")
	}
	opts.Model.AutoProfile = "balanced"
	session := openFixture(t, opts)
	if err := session.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := CheckResumeConfig(opts); err != nil {
		t.Fatal(err)
	}
	var ready any
	for _, patch := range profile(opts) {
		if patch["id"] == "acp" {
			ready = patch["inject"]
		}
	}
	if !reflect.DeepEqual(ready, []string{"acpAppStartup", "teamxInputBridgeReady", "fixtureReady"}) {
		t.Fatal("missing ACP dependency", ready)
	}
	original, err := os.ReadFile(filepath.Join(opts.StateDir, "backend.json"))
	if err != nil {
		t.Fatal(err)
	}
	reject := func(o Options) {
		t.Helper()
		if err := CheckResumeConfig(o); !errors.Is(err, ErrRecoveryUnsupported) {
			t.Fatal("preflight accepted a mismatch", err)
		}
		if resumed, err := Resume(t.Context(), o); resumed != nil || err == nil {
			t.Fatal("resumed with changed provider", err)
		}
		after, err := os.ReadFile(filepath.Join(opts.StateDir, "backend.json"))
		if err != nil || !bytes.Equal(original, after) {
			t.Fatal("mismatch consumed settlement evidence", err)
		}
	}
	changed := opts
	changed.Routing.Source += " updated"
	reject(changed)
	changed.Routing = modelrouting.Plugin{}
	reject(changed)
	for _, path := range []string{opts.routingPath(), filepath.Join(opts.StateDir, "home", "cordis.patch.yml")} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if info, err := os.Stat(path); err != nil || info.Mode().Perm()&0077 != 0 {
			t.Fatal("non-private routing configuration", err)
		}
		if err := os.WriteFile(path, []byte(strings.Repeat("x", len(data))), 0600); err != nil {
			t.Fatal(err)
		}
		reject(opts)
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := CheckResumeConfig(opts); err != nil {
		t.Fatal(err)
	}
}
