package dsh

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/go-aie/teamx/agent"
)

func TestGatewayWebUsesOnlyModelRouteAndCredential(t *testing.T) {
	opts := Options{
		Model:       ModelConfig{Protocol: "openai-completions", BaseURL: "https://gateway.example/team/v1/", APIKeyEnv: "MODEL_KEY"},
		Environment: []string{"DEEPSEEK_API_KEY=unrelated", "MODEL_KEY=fixture"},
	}
	opts.Model.WebTools = agent.WebTools{Search: true, Fetch: true}
	env := strings.Join(environment(opts), "\n")
	if strings.Contains(env, "unrelated") || !strings.Contains(env, "MODEL_KEY=fixture") {
		t.Fatal("gateway inherited an unrelated key or lost its model key")
	}
	web := func() map[string]any {
		config := map[string]any{}
		for _, patch := range profile(opts) {
			if id, _ := patch["id"].(string); strings.HasPrefix(id, "web") {
				config[id] = patch["config"]
			}
		}
		return config
	}
	const base = "https://gateway.example/team/v1/tools"
	want := map[string]any{
		"web": map[string]any{"fetchProvider": "deepseek-fetch-api"},
		"web-deepseek-api": map[string]any{
			"searchBaseURL": base, "searchApiKeyEnv": "MODEL_KEY",
			"fetchBaseURL": base, "fetchApiKeyEnv": "MODEL_KEY",
		},
	}
	if got := web(); !reflect.DeepEqual(got, want) {
		t.Fatal("wrong web configuration", got)
	}
	opts.Model.WebTools.Fetch = false
	if got := web(); len(got) != 1 || !reflect.DeepEqual(got["web-deepseek-api"], map[string]any{"searchBaseURL": base, "searchApiKeyEnv": "MODEL_KEY"}) {
		t.Fatal("search-only gateway changed fetch", got)
	}
	opts.Model.WebTools = agent.WebTools{Fetch: true}
	if got := web(); len(got) != 2 || !reflect.DeepEqual(got["web-deepseek-api"], map[string]any{"fetchBaseURL": base, "fetchApiKeyEnv": "MODEL_KEY"}) {
		t.Fatal("fetch-only gateway changed search", got)
	}
	opts.Model.WebTools = agent.WebTools{}
	if len(web()) != 0 || !strings.Contains(strings.Join(environment(opts), "\n"), "DEEPSEEK_API_KEY=unrelated") {
		t.Fatal("overrode DSH defaults on an ordinary third-party route")
	}
	opts.Model.WebTools = agent.WebTools{Search: true, Fetch: true}
	opts.ExecutionBinding.Probe = true
	if len(web()) != 0 {
		t.Fatal("probe configured web tools")
	}
	opts.ExecutionBinding.Probe = false
	opts.Model.Protocol = "deepseek-messages"
	if len(web()) != 0 {
		t.Fatal("overrode native DeepSeek providers")
	}
	for _, url := range []string{"", "https://api.deepseek.com/anthropic/"} {
		opts.Model.BaseURL = url
		if got := web(); !reflect.DeepEqual(got["web-search-deepseek"], map[string]any{"baseURL": "https://api.deepseek.com/anthropic/v1", "apiKeyEnv": "MODEL_KEY"}) {
			t.Fatal("missing official search key binding", got)
		}
	}
}

func TestBoundCredentialOverridesAmbientAndRetainsRecoveryVersion(t *testing.T) {
	for _, ambient := range []string{"", "wrong-host-key"} {
		t.Run(ambient, func(t *testing.T) {
			first := fixtureOptions(t)
			second := first
			second.StateDir = filepath.Join(filepath.Dir(first.StateDir), "second")
			t.Setenv(first.Model.APIKeyEnv, ambient)
			first.Credential = &Credential{Ref: "version-A", Value: "private-bound-key-A"}
			second.Credential = &Credential{Ref: "version-B", Value: "private-bound-key-B"}
			for _, opts := range []Options{first, second} {
				session, err := Open(context.Background(), opts)
				if err != nil {
					t.Fatal(err)
				}
				result, err := session.Run(context.Background(), opts.Credential.Value)
				if err != nil || strings.Contains(result.Text, opts.Credential.Value) || !strings.Contains(result.Text, "[REDACTED]") {
					t.Fatal("bound key not redacted", err)
				}
				if err := session.Close(context.Background()); err != nil {
					t.Fatal(err)
				}
				wrong := opts
				value := *opts.Credential
				value.Ref += "changed"
				wrong.Credential = &value
				if err := CheckResumeConfig(wrong); err == nil {
					t.Fatal("changed credential version restored")
				}
				restored, err := Resume(context.Background(), opts)
				if err != nil {
					t.Fatal(err)
				}
				if err := restored.Close(context.Background()); err != nil {
					t.Fatal(err)
				}
				body, _ := json.Marshal(opts)
				if strings.Contains(string(body), "private-bound-key") {
					t.Fatal("credential serialized")
				}
				for _, name := range []string{"backend.json", "home/cordis.patch.yml"} {
					data, err := os.ReadFile(filepath.Join(opts.StateDir, name))
					if err != nil || strings.Contains(string(data), "private-bound-key") {
						t.Fatal("credential materialized", err)
					}
				}
			}
		})
	}
	opts := fixtureOptions(t)
	opts.Credential = &Credential{}
	if _, err := Open(context.Background(), opts); err == nil {
		t.Fatal("empty binding fell back to process environment")
	}
}

func TestProbeEnvironmentExcludesBusinessAuthority(t *testing.T) {
	t.Setenv("PLATFORM_SECRET", "do-not-copy")
	t.Setenv("OPENAI_API_KEY", "ambient-key")
	t.Setenv("TEAMX_EXECUTION_TOKEN", "do-not-copy")
	opts := Options{StateDir: t.TempDir(), Workspace: t.TempDir(), Model: ModelConfig{APIKeyEnv: "OPENAI_API_KEY"}, Credential: &Credential{Value: "bound-key"}, probe: &probeOptions{}}
	env := strings.Join(environment(opts), "\n")
	if strings.Contains(env, "do-not-copy") || strings.Contains(env, "ambient-key") || !strings.Contains(env, "OPENAI_API_KEY=bound-key") {
		t.Fatal("probe inherited authority")
	}
}

func TestProbeDiagnosticsAreClassifiedAndRedacted(t *testing.T) {
	for _, test := range []struct{ message, code string }{
		{"request failed ENOTFOUND secret-key", "dns"},
		{"ECONNREFUSED secret-key", "connection"},
		{"UNABLE_TO_VERIFY_LEAF_SIGNATURE secret-key", "tls"},
		{"ETIMEDOUT secret-key", "timeout"},
		{"HTTP 401 secret-key", "authentication"},
		{"HTTP 404 secret-key", "route_model_access"},
		{"HTTP 429 secret-key", "rate_limited"},
		{"429 capacity_exceeded tpm_exceeded secret-key", "rate_limited"},
		{"429 insufficient_quota rate_limit_error secret-key", "quota_exceeded"},
		{"HTTP 500 secret-key", "upstream_5xx"},
		{"HTTP 400 secret-key", "parameters_roles"},
		{"unstructured secret-key", "tool_acp"},
	} {
		err := probeFailure("text", &rpcError{Code: -32603, Message: test.message})
		diagnostic := err.(*ProbeError)
		if diagnostic.Code != test.code || strings.Contains(err.Error(), "secret-key") {
			t.Fatal(test.code, err)
		}
	}
}
