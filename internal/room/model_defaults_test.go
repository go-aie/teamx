package room

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/app/deployment"
)

const hostedDefaultModel = "deepseek-v4.1-flash-1017"
const hostedGatewayBaseURL = "https://ai.space.opencsg.com/v1"

func hostedDefaultModelParameters() ModelParameters {
	return ModelParameters{
		Protocol: "openai-completions", BaseURL: hostedGatewayBaseURL, ModelID: hostedDefaultModel,
		InputModalities: []string{"text", "image"}, ContextWindow: dsh.DefaultContextWindow, MaxTokens: dsh.DefaultMaxTokens,
		ReasoningEffort: "off", Compat: dsh.ModelCompat{SupportsDeveloperRole: new(false)},
	}
}

func gatewayDefaultsForTest() *deploymentModel {
	return &deploymentModel{BaseURL: hostedGatewayBaseURL, ModelID: hostedDefaultModel, APIKeyURL: "https://console.example/keys"}
}

func TestHostedDefaultModelsUseEachOwnersQuotaAndOrdinaryCatalog(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "deployment-key-must-not-be-used")
	home := t.TempDir()
	s := renewableHost(t, home, newRenewableProviderFixture(), "")
	s.access.config.Deployment.Model = gatewayDefaultsForTest()
	s.access.gateway = &oauthModelGatewayFixture{}
	var mu sync.Mutex
	probed := map[string]int{}
	s.assembly.config.modelProbe = func(ctx context.Context, opts dsh.Options) (dsh.ProbeResult, error) {
		if opts.Model.ContextWindow != 1_000_000 || opts.Model.MaxTokens != 32768 {
			t.Errorf("unexpected preset token limits: %d/%d", opts.Model.ContextWindow, opts.Model.MaxTokens)
		}
		if opts.Credential == nil || !strings.HasPrefix(opts.Credential.Value, "gk_quota-for-") || opts.Model.BaseURL != hostedGatewayBaseURL || opts.Model.ModelID != hostedDefaultModel {
			t.Error("probe did not bind the owner's quota and default route")
			return dsh.ProbeResult{}, errors.New("wrong quota")
		}
		mu.Lock()
		probed[opts.Credential.Value]++
		mu.Unlock()
		return successfulModelProbe(ctx, opts)
	}
	refs := map[string]string{}
	for _, account := range []string{"alice", "bob"} {
		cookie, subject, space := codeLogin(t, s, account)
		enterAndPrepareGateway(t, s, cookie, space)
		runtime := waitSpaceState(t, s, space, "ready")
		models := runtime.manager.config.models
		entry, err := models.catalog().resolve(modelSelection{Mode: "default"})
		if err != nil || entry.ModelID != hostedDefaultModel || entry.BaseURL != hostedGatewayBaseURL || !models.hasValidation(entry.ID) {
			t.Fatal("default was not published through normal model validation", err)
		}
		if !reflect.DeepEqual(entry.ModelParameters, hostedDefaultModelParameters()) {
			t.Fatal("default model is missing advanced parameters", entry.ModelParameters)
		}
		credential, err := models.Credentials.get(entry.CredentialRef)
		if err != nil || credential.Value != "gk_quota-for-"+account {
			t.Fatal("runtime catalog is bound to another quota", err)
		}
		refs[account] = entry.CredentialRef
		if account == "bob" {
			if _, err := models.Credentials.get(refs["alice"]); err == nil {
				t.Fatal("another owner's credential reference resolved")
			}
		}
		response := hostedRequest(s, spaceRoute(space)+"/v1/models", nil, cookie, "")
		if response.Code != 200 || strings.Contains(response.Body.String(), "gk_quota-for-") || !strings.Contains(response.Body.String(), gatewayDefaultsForTest().APIKeyURL) {
			t.Fatal("model management is unavailable or exposed a key", response.Code)
		}
		for _, path := range []string{filepath.Join(home, "users.json"), filepath.Join(runtime.roots.Home, "config.toml")} {
			data, err := os.ReadFile(path)
			if err != nil || strings.Contains(string(data), "gk_quota-for-") {
				t.Fatal("model key escaped private credential storage", err)
			}
		}
		info, err := os.Stat(s.access.users.gatewayPath(subject.UserID))
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatal("bootstrap key is not private", err)
		}
		// A later login reuses the saved key without replacing user settings
		// or revalidating an already configured model catalog.
		_, _, same := codeLogin(t, s, account)
		if same != space || !reflect.DeepEqual(models.catalog().Entries, []modelEntry{entry}) {
			t.Fatal("repeat login changed the user's model settings")
		}
		// Extra Spaces use this same owner's credential, never another owner.
		id, _ := newOpaqueID()
		if w := hostedRequest(s, "/v1/spaces", spaceChangeInput{RequestID: id, Name: "工作"}, cookie, ""); w.Code != 202 {
			t.Fatal("new Space failed", w.Code)
		}
		extra := waitSpaceState(t, s, id, "ready")
		extraEntry, _ := extra.manager.config.models.catalog().resolve(modelSelection{Mode: "default"})
		if !reflect.DeepEqual(extraEntry.ModelParameters, hostedDefaultModelParameters()) {
			t.Fatal("additional Space lost advanced defaults", extraEntry.ModelParameters)
		}
		extraKey, err := extra.manager.config.models.Credentials.get(extraEntry.CredentialRef)
		if err != nil || extraKey.Value != credential.Value {
			t.Fatal("extra Space charged a different owner", err)
		}
	}
	mu.Lock()
	if probed["gk_quota-for-alice"] != 2 || probed["gk_quota-for-bob"] != 2 || len(probed) != 2 {
		mu.Unlock()
		t.Fatal("unexpected model probes", probed)
	}
	mu.Unlock()
	if err := s.closeWithTimeout(); err != nil {
		t.Fatal(err)
	}
	restored := renewableHost(t, home, newRenewableProviderFixture(), "")
	for _, record := range restored.directory.Spaces {
		restored.start(record, nil, spaceAddress("127.0.0.1:8088"))
		runtime := waitSpaceState(t, restored, record.ID, "ready")
		entry, _ := runtime.manager.config.models.catalog().resolve(modelSelection{Mode: "default"})
		if !reflect.DeepEqual(entry.ModelParameters, hostedDefaultModelParameters()) {
			t.Fatal("restart lost the saved advanced defaults", entry.ModelParameters)
		}
		key, err := runtime.manager.config.models.Credentials.get(entry.CredentialRef)
		owner, _ := restored.access.users.user(record.OwnerUserID)
		// Neither Hub nor the public preset is configured after restart.
		changed := entry
		changed.BaseURL = "https://other.example/v1"
		if _, err := runtime.manager.modelControl.submit(modelChangeInput{Kind: "save", RequestID: "change-gateway", Entry: changed, ExpectedVersion: runtime.manager.config.models.catalog().Version}, owner.ID); !errors.Is(err, ErrRequest) {
			t.Fatal("editing a provisioned model reused its key on another gateway", err)
		}
		// A login-only entry can open the existing Space. The stored owner
		// key cannot seed a new model or follow the model to another address.
		access := &serverAccess{config: restored.access.config, users: restored.access.users, space: SpaceContext{OwnerUserID: owner.ID}}
		access.config.login.Gateway = deployment.Gateway{}
		access.config.Deployment.Model = gatewayDefaultsForTest()
		if _, saved, watch := access.defaultModelSource(); saved != "" || watch != nil {
			t.Fatal("login without gateway reused a stored owner key")
		}
		models := runtime.manager.config.models
		control := modelController{manager: &roomManager{config: serviceConfig{access: access, models: models}}}
		if _, e := control.submit(modelChangeInput{Kind: "save", RequestID: "change-without-gateway", Entry: changed, ExpectedVersion: models.catalogVersion()}, owner.ID); !errors.Is(e, ErrRequest) || !strings.Contains(e.Error(), "api_key") {
			t.Fatal("missing gateway allowed address change without a replacement key", e)
		}
		if err != nil || key.Value != "gk_quota-for-"+owner.Identity.Subject {
			t.Fatal("restart changed credential ownership", err)
		}
	}
}

func TestHostedGatewayArrivalUsesExistingSetupAndPreservesCustomModels(t *testing.T) {
	s := hostedFixture(t, t.TempDir())
	s.access.config.Deployment.Model = gatewayDefaultsForTest()
	cookie, subject, space := hostedLogin(t, s, "alice")
	waitSpaceState(t, s, space, "setup_required")
	w := hostedRequest(s, spaceRoute(space)+"/v1/setup", nil, cookie, "")
	var setup struct {
		Model    ModelParameters  `json:"model"`
		Defaults *deploymentModel `json:"model_defaults"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &setup) != nil || !reflect.DeepEqual(setup.Defaults, gatewayDefaultsForTest()) || !reflect.DeepEqual(setup.Model, hostedDefaultModelParameters()) {
		t.Fatal("first use lost deployment settings", w.Code)
	}
	// This Space already existed before the user's first Gateway key arrived.
	if err := s.access.users.saveGatewayKey(subject.UserID, "gk_alice-initial"); err != nil {
		t.Fatal(err)
	}
	runtime := waitSpaceState(t, s, space, "ready")
	service := runtime.manager.modelControl.service
	_, bob, bobSpace := hostedLogin(t, s, "bob")
	if err := s.access.users.saveGatewayKey(bob.UserID, "gk_bob"); err != nil {
		t.Fatal(err)
	}
	bobRuntime := waitSpaceState(t, s, bobSpace, "ready")
	bobBefore := bobRuntime.manager.config.models.catalog()
	custom := modelTestEntry("custom")
	requireModelComplete(t, modelChange(t, runtime.manager.modelControl, modelChangeInput{Kind: "save", Entry: custom, APIKey: "own-custom-key"}))
	before, err := os.ReadFile(service.document.path)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.access.users.saveGatewayKey(subject.UserID, "gk_alice-new"); err != nil {
		t.Fatal(err)
	}
	hostedLogin(t, s, "alice")
	after, _ := os.ReadFile(service.document.path)
	if string(before) != string(after) || len(runtime.manager.config.models.catalog().Entries) != 2 {
		t.Fatal("login overwrote a user's customized model settings")
	}
	if !reflect.DeepEqual(bobBefore, bobRuntime.manager.config.models.catalog()) {
		t.Fatal("one user's model edits changed another user's configuration")
	}
	if w := hostedRequest(s, spaceRoute(space)+"/v1/models", nil, cookie, ""); w.Code != 200 {
		t.Fatal("existing model settings became unavailable")
	}
}

func TestHostedDefaultValidationFailureStaysInSetupAndCanRetry(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "deployment-key-must-not-be-used")
	home := t.TempDir()
	s := renewableHost(t, home, newRenewableProviderFixture(), "")
	s.access.config.Deployment.Model = gatewayDefaultsForTest()
	var fail atomic.Bool
	var probes atomic.Int32
	fail.Store(true)
	probe := func(ctx context.Context, opts dsh.Options) (dsh.ProbeResult, error) {
		probes.Add(1)
		if fail.Load() {
			return dsh.ProbeResult{}, errors.New("user quota exhausted")
		}
		if opts.Credential == nil || opts.Credential.Value != "gk_quota-for-alice" {
			return dsh.ProbeResult{}, errors.New("wrong quota")
		}
		return successfulModelProbe(ctx, opts)
	}
	s.assembly.config.modelProbe = probe
	gateway := &oauthModelGatewayFixture{}
	s.access.gateway = gateway
	cookie, subject, space := codeLogin(t, s, "alice")
	enterDefaultSpace(t, s, cookie, space)
	runtime := waitSpaceState(t, s, space, "setup_required")
	var tabs sync.WaitGroup
	for range 2 {
		tabs.Go(func() {
			if w := requestGateway(s, cookie, subject.UserID, runtime); w.Code != 200 || !strings.Contains(w.Body.String(), "operation_id") {
				t.Error("concurrent setup lost the validation operation", w.Code)
			}
		})
	}
	tabs.Wait()
	if gateway.calls.Load() != 1 {
		t.Fatal("concurrent tabs fetched multiple credentials")
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		w := hostedRequest(s, spaceRoute(space)+"/v1/setup", nil, cookie, "")
		if w.Code == 200 && strings.Contains(w.Body.String(), `"status":"failed"`) {
			if !strings.Contains(w.Body.String(), hostedDefaultModel) || strings.Contains(w.Body.String(), "gk_quota-for-alice") {
				t.Fatal("setup lost the default or leaked the key")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("validation failure was not shown in the ordinary setup UI")
		}
		time.Sleep(10 * time.Millisecond)
	}
	// No catalog was published using the deployment environment as a fallback.
	owner, _ := s.access.users.user(subject.UserID)
	config, err := readStartupConfig(filepath.Join(owner.DefaultSpace.Roots.Home, "config.toml"), true, false)
	if err != nil || len(config.Models.Entries) != 0 {
		t.Fatal("failed validation published a model", err)
	}
	if err := s.closeWithTimeout(); err != nil {
		t.Fatal(err)
	}
	s = renewableHost(t, home, newRenewableProviderFixture(), "")
	s.access.config.Deployment.Model = gatewayDefaultsForTest()
	s.assembly.config.modelProbe = probe
	cookie, _, same := codeLogin(t, s, "alice")
	if same != space {
		t.Fatal("restart changed the Space")
	}
	s.start(spaceRecordForTest(t, s, space), nil, spaceAddress("127.0.0.1:8088"))
	waitSpaceState(t, s, space, "setup_required")
	var state struct {
		Version              uint64          `json:"version"`
		CredentialConfigured bool            `json:"credential_configured"`
		Operation            *setupOperation `json:"operation"`
	}
	w := hostedRequest(s, spaceRoute(space)+"/v1/setup", nil, cookie, "")
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &state) != nil || state.Operation == nil || state.Operation.Status != "failed" || !state.CredentialConfigured || probes.Load() != 1 {
		t.Fatal("restart replayed failed automatic setup or lost retry state", w.Code, state, probes.Load())
	}
	input := setupModelInput{RequestID: "retry-own-model", ExpectedVersion: state.Version, ModelParameters: ModelParameters{Protocol: "openai-completions", BaseURL: hostedGatewayBaseURL, ModelID: hostedDefaultModel}}
	changed := input
	changed.BaseURL = "https://other.example/v1"
	if w := hostedRequest(s, spaceRoute(space)+"/v1/setup/model", changed, cookie, ""); w.Code != 400 || !strings.Contains(w.Body.String(), `"field":"api_key"`) || probes.Load() != 1 {
		t.Fatal("changed gateway reused a prefilled key", w.Code)
	}
	fail.Store(false)
	if w := hostedRequest(s, spaceRoute(space)+"/v1/setup/model", input, cookie, ""); w.Code != 202 {
		t.Fatal("ordinary setup retry unavailable", w.Code)
	}
	waitSpaceState(t, s, space, "ready")
	if probes.Load() != 2 {
		t.Fatal("explicit retry did not validate exactly once", probes.Load())
	}
}

func TestHostedMissingGatewayKeyCannotUseDeploymentQuota(t *testing.T) {
	t.Setenv("OPENAI_API_KEY", "deployment-key-must-not-be-used")
	s := hostedFixtureWithProvider(t, t.TempDir(), externalAuthConfig{Provider: "opencsg", Issuer: "https://opencsg.example", ClientID: "teamx-client", AllowAllAuthenticated: true, HubOrigin: "https://hub.example"}, codeProviderFixture{})
	s.access.config.Deployment.Model = gatewayDefaultsForTest()
	cookie, subject, space := codeLogin(t, s, "alice")
	enterDefaultSpace(t, s, cookie, space)
	runtime := waitSpaceState(t, s, space, "setup_required")
	w := requestGateway(s, cookie, subject.UserID, runtime)
	if w.Code != 503 || !strings.Contains(w.Body.String(), "model_key_unavailable") || runtime.State() != "setup_required" {
		t.Fatal("identity-only provider supplied a fallback credential", w.Code)
	}
}

func TestDeploymentModelPrefillWithoutGatewayCredential(t *testing.T) {
	const base = "https://models.example/v1"
	for _, tc := range []struct {
		name, provider string
		model          *deploymentModel
		want           ModelParameters
	}{
		{"absent", "opencsg", nil, ModelParameters{}},
		{"local preset", "local", gatewayDefaultsForTest(), hostedDefaultModelParameters()},
		{"address", "local", &deploymentModel{BaseURL: base}, ModelParameters{Protocol: "openai-completions", BaseURL: base}},
		{"model", "local", &deploymentModel{ModelID: "example"}, ModelParameters{Protocol: "openai-completions", ModelID: "example"}},
		{"other gateway", "opencsg", &deploymentModel{BaseURL: base, ModelID: hostedDefaultModel}, ModelParameters{Protocol: "openai-completions", BaseURL: base, ModelID: hostedDefaultModel}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := &serverAccess{users: &hostedUsers{}}
			a.config.Deployment.Mode = "multi-user"
			a.config.Deployment.Model = tc.model
			auth := externalAuthConfig{Provider: tc.provider}
			if tc.provider == "opencsg" {
				auth.Issuer, auth.ClientID, auth.AllowAllAuthenticated = "https://issuer.example", "test-client", true
			}
			a.config.Deployment.Authentication = auth
			if err := a.config.resolveLogin(testApplication().Deployment); err != nil {
				t.Fatal(err)
			}
			if _, key, changed := a.defaultModelSource(); key != "" || changed != nil {
				t.Fatal("unrelated login or destination subscribed to owner credentials")
			}
			f := &firstModelSetup{service: &modelService{document: &configDocument{}}}
			f.initializeModelDefaults(t.Context(), a)
			if !reflect.DeepEqual(f.prefill, tc.want) || f.prefillKey != "" || f.operation != nil {
				t.Fatal("unexpected prefill or automatic validation", f.prefill)
			}
		})
	}
}
