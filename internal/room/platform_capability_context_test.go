package room

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/go-aie/teamx/guidance"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/platform/gitlaboauth"
)

// Drive the real adapter turn lifecycle: preparation alone and failed model
// calls must not acknowledge capability supply. Recovery and rotation re-supply
// facts without touching the saved member role or execution/model snapshots.
func TestPlatformCapabilitySupplyFailureRecoveryAndRotation(t *testing.T) {
	h := newInboxHarness(t, InboxLimits{})
	inboxCall[InboxReceipt](t, h, h.receive("capabilities"))
	inboxRunning(t, h, 1, 1)
	views := []platforms.GuidanceView{{Provider: "sample", Label: "Sample", Summary: "Selected capability", Allowed: true, Onboarding: &guidance.Onboarding{Label: "Connect", Request: "Connect Sample"}}}
	var prompts []string
	fail := false
	opts := adapterOptions(h.store, h.id)
	b := dshBackend{store: h.store, profile: dshProfile{Instructions: "Saved custom role with historical platform text"}, platformGuidance: func() []platforms.GuidanceView { return views },
		open: func(_ context.Context, options dsh.Options) (dshComponent, error) {
			if !strings.Contains(options.Instructions, "Saved custom role with historical platform text") || strings.Contains(options.Instructions, "Selected capability") {
				t.Fatal("dynamic facts changed fixed instructions")
			}
			return &adapterComponent{run: func(_ context.Context, prompt string) (dsh.TurnResult, error) {
				prompts = append(prompts, prompt)
				if fail {
					return dsh.TurnResult{}, errors.New("model rejected prompt")
				}
				return dsh.TurnResult{}, nil
			}}, nil
		},
	}
	session, err := b.OpenSession(h.ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	run := func(want bool) {
		t.Helper()
		if err := session.Run(h.ctx, UnreadChanged{MemberIdentity: h.id}); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(prompts[len(prompts)-1], "Current integration capabilities"); got != want {
			t.Fatalf("supply=%v want=%v: %s", got, want, prompts[len(prompts)-1])
		}
	}
	run(true)
	run(false)
	// Changes to UI-only copy must not put an unchanged capability list back in
	// model context. A changed decision fact must still replace the old list.
	views[0].Tasks = []string{"configuration"}
	views[0].Onboarding.Label = "New button label"
	views[0].Onboarding.Request = "New suggested human request"
	run(false)
	views[0].Summary = "Changed capability"
	run(true)
	run(false)
	views[0].Onboarding = nil
	run(true)
	if !strings.Contains(prompts[len(prompts)-1], "no onboarding path") {
		t.Fatal("supported platform without onboarding lost its restriction")
	}
	views[0].Allowed = false
	views[0].Reason = "Unavailable in deployment"
	run(true)
	run(false)
	if strings.Contains(prompts[len(prompts)-2], "onboarding available") || !strings.Contains(prompts[len(prompts)-2], views[0].Reason) {
		t.Fatal("disabled platform still recommends onboarding")
	}
	fail = true
	if err := session.Run(h.ctx, UnreadChanged{MemberIdentity: h.id}); err == nil {
		t.Fatal("expected failed prompt")
	}
	fail = false
	run(true)
	views = []platforms.GuidanceView{}
	run(true)
	if !strings.Contains(prompts[len(prompts)-1], "None selected;") || strings.Contains(prompts[len(prompts)-1], "Changed capability") {
		t.Fatal("empty selection did not replace old capabilities")
	}
	run(false)
	if err := session.Close(h.ctx); err != nil {
		t.Fatal(err)
	}
	b.recover = true
	session, err = b.OpenSession(h.ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	run(true)
	if err := session.Close(h.ctx); err != nil {
		t.Fatal(err)
	}
	rotated, err := rotateAdapterForTest(b, opts, true)
	if err != nil {
		t.Fatal(err)
	}
	session, err = rotated.(dshBackend).OpenSession(h.ctx, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close(h.ctx)
	run(true)
}

func TestPlatformCapabilityProjectionKeepsDecisionFacts(t *testing.T) {
	views := []platforms.GuidanceView{
		{Provider: "sample", Label: "Sample", Summary: "Read messages", Allowed: true,
			Tasks: []string{"UI_TASK_MARKER"}, Onboarding: &guidance.Onboarding{Label: "UI_LABEL_MARKER", Request: "UI_REQUEST_MARKER"}},
		{Provider: "disabled", Label: "Disabled", Summary: "Read projects", Reason: "Ask administrator",
			Onboarding: &guidance.Onboarding{Label: "STALE_UI_MARKER", Request: "STALE_UI_MARKER"}},
		{Provider: "read-only", Summary: "Local history", Allowed: true},
	}
	text, _ := platformCapabilityContext(views)
	for _, fact := range []string{"complete replacement", "deployment support only", "Sample (sample): Read messages [onboarding available]", "Disabled (disabled): Read projects [unavailable: Ask administrator]", "read-only: Local history [no onboarding path]"} {
		if !strings.Contains(text, fact) {
			t.Fatalf("missing decision fact %q: %s", fact, text)
		}
	}
	if strings.Contains(text, "_MARKER") {
		t.Fatal("UI-only metadata entered Agent context", text)
	}
	empty, emptyDigest := platformCapabilityContext(nil)
	_, sliceDigest := platformCapabilityContext([]platforms.GuidanceView{})
	if emptyDigest != sliceDigest || !strings.Contains(empty, "None selected;") || !strings.Contains(empty, "general chat, files, Calendar and execution controls remain available") {
		t.Fatal("empty selection changed meaning", empty)
	}
}

func TestPlatformIdentityUsesDeclaredLabelAndHistoricalFallback(t *testing.T) {
	identities := []platformHumanIdentity{identityContextFixture("new-provider", "https://native.invalid", "native:subject", "self", "name")}
	text, _ := platformIdentityContext(identities, map[string]string{"new-provider": "Declared name"})
	if !strings.Contains(text, "Declared name /") {
		t.Fatal(text)
	}
	text, _ = platformIdentityContext(identities, nil)
	if !strings.Contains(text, "new-provider /") {
		t.Fatal("historical provider lost its identity", text)
	}
}

func TestSingleRoomCapabilityProjectionUsesSelectedDeployment(t *testing.T) {
	for _, tc := range []struct {
		name            string
		empty, disabled bool
	}{{name: "selected"}, {name: "disabled", disabled: true}, {name: "empty", empty: true}} {
		t.Run(tc.name, func(t *testing.T) {
			dir, id := recoveryFixture(t)
			config := recoveryConfig()
			config.platformCatalog = defaultPlatformCatalog()
			if tc.empty {
				config.platformCatalog = emptyPlatformCatalog()
			}
			if tc.disabled {
				config.setApplicationSource("gitlab", gitlaboauth.Disabled{})
			}
			svc, err := newService(dir, id.RoomID, config)
			if err != nil {
				t.Fatal(err)
			}
			defer closeService(t, svc)
			expected := svc.currentPlatformGuidance()
			if tc.empty && len(expected) != 0 || !tc.empty && len(expected) != 4 {
				t.Fatal(expected)
			}
			for _, p := range expected {
				if p.Provider == "gitlab" && (p.Allowed == tc.disabled || tc.disabled && (p.Reason == "" || p.Onboarding != nil)) {
					t.Fatal(p)
				}
			}
			w := httptest.NewRecorder()
			if !svc.serveUI(w, httptest.NewRequest("GET", "/v1/ui", nil)) {
				t.Fatal("UI not served")
			}
			var ui struct {
				Providers []platforms.GuidanceView `json:"platform_guidance"`
			}
			// Public notification config is an interface: compare its JSON
			// projection, not concrete native config structs against decoded maps.
			encoded, err := json.Marshal(expected)
			if err != nil {
				t.Fatal(err)
			}
			var projected []platforms.GuidanceView
			if json.Unmarshal(encoded, &projected) != nil || json.Unmarshal(w.Body.Bytes(), &ui) != nil || !reflect.DeepEqual(ui.Providers, projected) {
				t.Fatal(w.Body.String())
			}
			backend := svc.memberBackend(RunnerConfig{Kind: "dsh", Profile: "fixture-fail,ignore"})
			if backend.platformGuidance == nil || !reflect.DeepEqual(backend.platformGuidance(), expected) {
				t.Fatal("Session backend lost service selection")
			}
		})
	}
}
