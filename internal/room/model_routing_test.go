package room

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/go-aie/teamx/builtin/modelrouting/opencsg"
	"github.com/go-aie/teamx/extension"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/app/extensions"
	"github.com/go-aie/teamx/internal/modelrouting"
)

func TestModelRoutingSelection(t *testing.T) {
	selected, err := extension.Compose(opencsg.Extension())
	if err != nil {
		t.Fatal(err)
	}
	plugin := extensions.Routing(selected)
	duplicate := opencsg.Extension()
	duplicate.Name = "second"
	if _, err := extension.Compose(opencsg.Extension(), duplicate); err == nil {
		t.Fatal("ambiguous routing providers accepted")
	}
	s, _, _ := modelTestService(t)
	s.probe = func(context.Context, dsh.Options) (dsh.ProbeResult, error) {
		t.Fatal("invalid route reached the probe")
		return dsh.ProbeResult{}, nil
	}
	base := ModelParameters{Protocol: "openai-completions", BaseURL: hostedGatewayBaseURL, ModelID: "auto", AutoProfile: "balanced"}
	for _, reason := range []string{"unavailable", "base_url", "protocol", "model_id", "invalid"} {
		params := base
		s.launcher.Routing = plugin
		switch reason {
		case "unavailable":
			s.launcher.Routing = modelrouting.Plugin{}
		case "base_url":
			params.BaseURL += "//"
		case "protocol":
			params.Protocol = "deepseek-messages"
		case "model_id":
			params.ModelID = "auto:balanced"
		case "invalid":
			params.AutoProfile = "unknown"
		}
		_, err := s.save(t.Context(), modelSave{Entry: modelEntry{ID: "auto", Name: "Auto", ModelParameters: params}, APIKey: "fixture"})
		var field *dsh.ModelConfigError
		if !errors.As(err, &field) || field.Field != "auto_profile" || field.Reason != reason {
			t.Fatalf("expected %s, got %v", reason, err)
		}
	}
	alternative := plugin
	alternative.BaseURL = "https://router.example/v1"
	if err := dsh.CheckRouting(base.materialize(), alternative); err == nil || !strings.Contains(modelChangeError(err), alternative.BaseURL) || strings.Contains(modelChangeError(err), base.BaseURL) {
		t.Fatal("diagnostic must name only the selected routing target", err)
	}
	base.BaseURL += "/"
	for _, profile := range []string{"economy", "balanced", "quality"} {
		base.AutoProfile = profile
		if err := dsh.CheckRouting(base.materialize(), plugin); err != nil {
			t.Fatal(err)
		}
	}
}

func TestModelRoutingFormOptions(t *testing.T) {
	selected, err := extension.Compose(opencsg.Extension())
	if err != nil {
		t.Fatal(err)
	}
	m, c, _ := onlineModelManagerWithEntries(t, "auto")
	defer c.cancel()
	for _, plugin := range []modelrouting.Plugin{{}, extensions.Routing(selected)} {
		config := freshAccessConfig(t, t.TempDir())
		config.routing = plugin
		setup, err := newFirstUse(t.Context(), config, newSystemSettings(config), &serverAccess{identity: &personalRegistration{}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		first, err := json.Marshal(setup.state(nil))
		if err != nil || setup.service != nil {
			t.Fatal("reading options must not open the launcher", err)
		}
		c.service.launcher.Routing = plugin
		online := managerHTTP(m, "/v1/models", nil)
		var want any
		if plugin.ID != "" {
			var choices []any
			for _, p := range plugin.Profiles {
				choices = append(choices, map[string]any{"label": p.Label, "value": p.Value, "description": p.Description})
			}
			want = map[string]any{
				"display_name": "OpenCSG Auto", "description": plugin.Description, "initial_profile": "balanced",
				"protocol": plugin.Protocol, "base_url": plugin.BaseURL, "model_id": plugin.ModelID, "profiles": choices,
			}
		}
		for _, data := range [][]byte{first, online.Body.Bytes()} {
			var fields map[string]any
			if err := json.Unmarshal(data, &fields); err != nil {
				t.Fatal(err)
			}
			if got, present := fields["model_routing"]; present != (want != nil) || !reflect.DeepEqual(got, want) {
				t.Fatal("unexpected public routing options")
			}
		}
	}
	entry := map[string]any{"id": "auto", "name": "auto", "protocol": "openai-completions", "model_id": "auto", "base_url": hostedGatewayBaseURL, "auto_profile": "balanced"}
	input := map[string]any{"caller": humanCaller, "service_epoch": m.epoch, "request_id": "route-check", "kind": "save", "expected_version": c.service.snapshot().Version, "entry": entry}
	for _, field := range []string{"headers", "plugin", "target", "model_routing"} {
		entry[field] = "override"
		response := managerHTTP(m, "/v1/models/change", input)
		delete(entry, field)
		if response.Code != http.StatusBadRequest || len(c.operations) != 0 {
			t.Fatal("accepted private routing input", field)
		}
	}
	c.service.launcher.Routing = modelrouting.Plugin{}
	response := managerHTTP(m, "/v1/models/change", input)
	var diagnostic apiError
	if response.Code != http.StatusBadRequest || json.Unmarshal(response.Body.Bytes(), &diagnostic) != nil || diagnostic.Field != "auto_profile" || len(c.operations) != 0 {
		t.Fatal("unavailable route admitted or missing field diagnostic", response.Body.String())
	}
}

func TestModelRoutingValidationAndUpgrade(t *testing.T) {
	selected, err := extension.Compose(opencsg.Extension())
	if err != nil {
		t.Fatal(err)
	}
	s, _, config := modelTestService(t)
	s.launcher.Routing = extensions.Routing(selected)
	entry := modelTestEntry("auto")
	entry.BaseURL = hostedGatewayBaseURL
	probes := 0
	verified := false
	s.probe = func(ctx context.Context, o dsh.Options) (dsh.ProbeResult, error) {
		probes++
		result, err := successfulModelProbe(ctx, o)
		if o.Model.AutoProfile != "" && verified {
			result.Routing = &dsh.RoutingProof{Verified: true, PluginSHA256: o.Routing.Digest()}
		}
		return result, err
	}
	save := func(want int) modelEntry {
		t.Helper()
		next, err := s.save(t.Context(), modelSave{Entry: entry, ExpectedVersion: s.snapshot().Version, APIKey: "fixture"})
		if err != nil || probes != want {
			t.Fatalf("probes=%d want=%d: %v", probes, want, err)
		}
		return next.Entries[0]
	}
	plain := save(1)
	entry = plain
	entry.AutoProfile = "balanced"
	if _, err := s.save(t.Context(), modelSave{Entry: entry, ExpectedVersion: 1}); err == nil || !reflect.DeepEqual(s.snapshot().Entries[0], plain) {
		t.Fatal("text and tool alone published the routed entry")
	}
	verified = true
	entry = save(3)
	if entry.Revision != plain.Revision+1 || entry.sameExecution(plain) || entry.executionDigest() == plain.executionDigest() {
		t.Fatal("profile not part of execution identity")
	}
	entry.Name = "renamed"
	entry = save(3)
	entry = save(3)
	config, err = loadStartupConfig(config.path, true)
	if err != nil || !reflect.DeepEqual(config.Models.Entries[0], entry) {
		t.Fatal("TOML round trip", err)
	}
	receiptPath := filepath.Join(filepath.Dir(s.credentials.dir), "model-validations", entry.executionDigest()+".json")
	before, err := os.ReadFile(receiptPath)
	if err != nil {
		t.Fatal(err)
	}
	var receipt modelValidation
	if err := readSnapshot(receiptPath, &receipt, maxPrivateFileBytes); err != nil || !currentValidation(entry, receipt, s.launcher.Routing) {
		t.Fatal("missing route proof", err)
	}
	upgraded := s.launcher.Routing
	upgraded.Source += "\n// new implementation"
	for _, plugin := range []modelrouting.Plugin{{}, upgraded} {
		config.routing = plugin
		e, err := loadModelExecution(config)
		if err != nil || e.hasValidation(entry.ID) {
			t.Fatal("incompatible entry or blocked catalog", err)
		}
		if _, err := e.projectValidation(dshProfile{}, entry, receipt); err == nil {
			t.Fatal("stale receipt projected")
		}
		after, err := os.ReadFile(receiptPath)
		if err != nil || !reflect.DeepEqual(before, after) {
			t.Fatal("audit changed", err)
		}
	}
	s.launcher.Routing = upgraded
	rename := entry
	rename.Name = "stale"
	if _, err := s.save(t.Context(), modelSave{Entry: rename, ExpectedVersion: s.snapshot().Version}); err == nil || probes != 3 {
		t.Fatal("rename silently revalidated or republished a stale provider")
	}
	entry = save(4)
	// A build without the provider can still save a different model
	// and explicitly clear a routed entry without loading its old plugin.
	s.launcher.Routing = modelrouting.Plugin{}
	other := modelTestEntry("fixed")
	next, err := s.save(t.Context(), modelSave{Entry: other, ExpectedVersion: s.snapshot().Version, APIKey: "fixture"})
	if err != nil || len(next.Entries) != 2 || !reflect.DeepEqual(next.Entries[0], entry) {
		t.Fatal("old route blocked independent model maintenance", err)
	}
	entry.AutoProfile = ""
	cleared := save(6)
	if !cleared.sameExecution(plain) || cleared.Revision != entry.Revision+1 {
		t.Fatal("clearing profile failed to restore default execution")
	}
	data, err := os.ReadFile(config.path)
	if err != nil || strings.Contains(string(data), "auto_profile") {
		t.Fatal("empty profile changed persisted configuration", err)
	}
}
