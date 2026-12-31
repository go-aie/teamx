//go:build e2e

package dsh

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
)

// Use a separate launcher layer so that Close and Resume see the same
// unmodified managed files. This is not product plugin digest verification.
type routingRuntime struct {
	nativeExecution
	profile, trace                         string
	internalRetry, fail, peer, inputBridge bool
}

func (f *routingRuntime) Start(ctx context.Context, r agent.ExecutionRequest, failed func(error)) (agent.Execution, error) {
	if len(r.Args) == 0 || r.Args[len(r.Args)-1] != "acp" {
		return f.nativeExecution.Start(ctx, r, failed)
	}
	path := filepath.Join(r.StateDir, "home", "cordis.patch.yml")
	body, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var patches []map[string]any
	if err := json.Unmarshal(body, &patches); err != nil {
		return nil, err
	}
	var route map[string]any
	var ready []string
	for _, patch := range patches {
		if patch["id"] == "acp" && patch["inject"] != nil {
			for _, dependency := range patch["inject"].([]any) {
				ready = append(ready, dependency.(string))
			}
		}
		if patch["id"] == "llm-pi-ai" {
			route = patch["config"].(map[string]any)["providers"].(map[string]any)["teamx"].(map[string]any)
		}
	}
	if err := shortenProbeBackoff(route); err != nil {
		return nil, err
	}
	entry := route["models"].([]any)[0].(map[string]any)
	model := entry["id"]
	// TeamX normally leaves the request deadline to DSH. Exercise an
	// explicit provider timeout in both halves of the comparison.
	if route["reasoning"] != nil {
		route["timeoutMs"] = 17000
	}
	evidence, err := filepath.Abs("testdata/routing_evidence.mjs")
	if err != nil {
		return nil, err
	}
	plugins := []map[string]any{{
		"id": "routing-evidence", "name": evidence, "config": map[string]any{"trace": f.trace, "entry": entry, "fail": f.fail, "peer": f.peer, "enabled": f.profile != ""},
	}}
	dependency := "teamxProbeReady"
	if f.inputBridge {
		dependency = "teamxInputBridgeReady"
	}
	if !slices.Contains(ready, "acpAppStartup") || !slices.Contains(ready, dependency) {
		return nil, errors.New("missing managed ACP dependencies")
	}
	ready = append(ready, "routingEvidenceReady")
	provider := map[string]any{"id": "llm-pi-ai"}
	if f.profile == "" {
		provider["config"] = map[string]any{"providers": map[string]any{"teamx": route}}
	} else {
		provider["disabled"] = true
		plugin := filepath.Join(r.StateDir, "provider.mjs")
		if err := routingFile(plugin, "../../../builtin/modelrouting/opencsg/provider.mjs"); err != nil {
			return nil, err
		}
		if f.internalRetry {
			plugin = filepath.Join(r.StateDir, "retry.mjs")
			if err := routingFile(plugin, "testdata/routing_retry.mjs"); err != nil {
				return nil, err
			}
		}
		ready = append(ready, "teamxRoutingReady")
		plugins = append(plugins, map[string]any{
			"id": "llm-opencsg-auto", "name": plugin, "config": map[string]any{"route": route, "profile": f.profile},
		})
	}
	overlay := []map[string]any{provider, {"insert": plugins}, {"id": "acp", "inject": ready, "config": map[string]any{"provider": "teamx", "model": model}}}
	data, err := json.Marshal(overlay)
	if err != nil {
		return nil, err
	}
	patch := filepath.Join(r.StateDir, "routing.patch.yml")
	if err := routingBytes(patch, data); err != nil {
		return nil, err
	}
	r.Args = append(r.Args, "--patch", patch)
	return f.nativeExecution.Start(ctx, r, failed)
}

func routingFile(path, source string) error {
	data, err := os.ReadFile(source)
	if err != nil {
		return err
	}
	return routingBytes(path, data)
}

func routingBytes(path string, data []byte) error {
	if existing, err := os.ReadFile(path); err == nil {
		if !bytes.Equal(existing, data) {
			return errors.New("routing fixture changed on resume")
		}
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	return os.WriteFile(path, data, 0600)
}

const (
	autoProfile    = "CSG-Router-Auto-Profile"
	autoSession    = "CSG-Router-Session-Id"
	autoTurn       = "CSG-Router-Turn-Id"
	routingReceipt = "ROUTING_TOOL_OK"
)

type routingIDs struct{ session, turn int }

// Compare exact values, but only render fixture numbers or an invalid marker.
func checkRoutingHeaders(t *testing.T, r *http.Request, target string, expected string, want routingIDs) {
	t.Helper()
	read := func(name, prefix string) int {
		values := r.Header.Values(name)
		if len(values) == 0 {
			return 0
		}
		if len(values) == 1 {
			for i := 1; i <= 5; i++ {
				if values[0] == fmt.Sprintf("%s_%032x", prefix, i) {
					return i
				}
			}
		}
		return -1
	}
	profile := r.Header.Values(autoProfile)
	enabled := expected != ""
	if !enabled {
		want = routingIDs{}
	}
	got := routingIDs{read(autoSession, "ses"), read(autoTurn, "turn")}
	label := ""
	if len(profile) > 0 {
		label = "invalid"
		if slices.Equal(profile, []string{expected}) && enabled {
			label = expected
		}
	}
	t.Logf("%s %s [profile S T] want=[%q %d %d] got=[%q %d %d]", target, r.Method, expected, want.session, want.turn, label, got.session, got.turn)
	if want != got || label != expected {
		t.Errorf("%s routing headers mismatch", target)
	}
}

type routingCase struct {
	name, profile, model                string
	status                              int
	crossOrigin, noLocation, textOnly   bool
	noIDs, changeSession, internalRetry bool
	failACP, offline                    bool
}

func routingLauncher(t *testing.T) Options {
	t.Helper()
	if os.Getenv("TEAMX_AUTO_ROUTING_RUNTIME") != "1" {
		t.Skip("explicit routing experiment and Node/DSH launcher required")
	}
	var args []string
	if err := json.Unmarshal([]byte(os.Getenv("TEAMX_DSH_BINARY_ARGS")), &args); err != nil {
		t.Fatal(err)
	}
	node := os.Getenv("TEAMX_DSH_BINARY_PATH")
	if !filepath.IsAbs(node) || len(args) != 1 || !filepath.IsAbs(args[0]) {
		t.Fatal("provide absolute Node and DSH bin.js paths")
	}
	version := exec.CommandContext(t.Context(), node, "-p", `[process.platform, process.arch, process.version, process.versions.undici,
		...['@deepseek-ai/dsh','@earendil-works/pi-ai','openai'].map(pkg => require(require('node:module').findPackageJSON(pkg,process.argv[1])).version)].join(' ')`, args[0])
	version.Env = []string{}
	info, err := version.Output()
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("Node/Undici/DSH/pi-ai/OpenAI via Node bin.js --profile acp %s", strings.TrimSpace(string(info)))
	return Options{BinaryPath: node, BinaryArgs: args}
}

func routingOptions(t *testing.T, opts Options, url, profile, key string) Options {
	root := t.TempDir()
	opts.Execution = &routingRuntime{profile: profile, trace: filepath.Join(root, "events")}
	if opts.Workspace == "" {
		opts.Workspace = t.TempDir()
	}
	opts.StateDir = filepath.Join(root, "state")
	opts.Model.Protocol, opts.Model.ModelID, opts.Model.BaseURL, opts.Model.APIKeyEnv = "openai-completions", "auto", url+"/v1", "TEAMX_ROUTING_KEY"
	opts.Environment = []string{"PATH=" + os.Getenv("PATH"), "OPENAI_API_KEY=wrong-ambient-key"}
	opts.Credential = &Credential{Value: key, Ref: "local"}
	opts.probe = &probeOptions{receipt: routingReceipt}
	opts.ExecutionBinding.Probe = true
	return opts
}

func TestAutoRoutingTransport(t *testing.T) {
	opts := routingLauncher(t)
	node, args := opts.BinaryPath, opts.BinaryArgs
	t.Run("provider-contract", func(t *testing.T) {
		state := t.TempDir()
		if err := routingFile(filepath.Join(state, "provider.mjs"), "../../../builtin/modelrouting/opencsg/provider.mjs"); err != nil {
			t.Fatal(err)
		}
		check := exec.CommandContext(t.Context(), node, "testdata/routing_contract.mjs", args[0], state)
		check.Env = []string{"HOME=" + state, "OPENAI_API_KEY=wrong-ambient-key"}
		if out, err := check.CombinedOutput(); err != nil {
			t.Fatalf("provider contract: %v\n%s", err, out)
		}
	})
	t.Run("equivalence", func(t *testing.T) {
		opts := opts
		opts.Workspace = t.TempDir()
		opts.Model = ModelConfig{ContextWindow: 131072, MaxTokens: 8192, ReasoningEffort: "medium", InputModalities: []string{"text", "image"}, Compat: ModelCompat{SupportsDeveloperRole: new(false)}}
		baseline := runRoutingCase(t, opts, routingCase{status: 429})
		selected := runRoutingCase(t, opts, routingCase{profile: "balanced", status: 429})
		if !reflect.DeepEqual(baseline.model, selected.model) {
			t.Error("resolved model or retry policy differs")
		}
		for i, want := range baseline.requests {
			got := selected.requests[i]
			if got == nil || want == nil {
				t.Fatalf("send %d missing", i+1)
			}
			for key, value := range want {
				if !reflect.DeepEqual(value, got[key]) {
					t.Errorf("send %d: differing %s", i+1, key)
				}
			}
			if len(want) != len(got) {
				t.Error("different request fields")
			}
		}
	})
	cases := []routingCase{
		{name: "rate-limit", status: 429},
		{name: "rate-limit-without-ids", status: 429, noIDs: true},
		{name: "retryable-service-error", status: 503},
		{name: "disconnect-before-headers"},
		{name: "disconnect-during-stream", status: 200},
	}
	for _, code := range []int{302, 307, 308} {
		cases = append(cases, routingCase{name: fmt.Sprintf("cross-origin-%d", code), status: code, crossOrigin: true}, routingCase{name: fmt.Sprintf("same-origin-%d", code), status: code})
	}
	for _, test := range cases {
		t.Run("baseline/"+test.name, func(t *testing.T) { runRoutingCase(t, opts, test) })
	}
	t.Run("baseline/fixed", func(t *testing.T) { runRoutingCase(t, opts, routingCase{model: "fixed", status: 429}) })
	cases = append(cases,
		routingCase{name: "economy", profile: "economy", status: 429},
		routingCase{name: "quality", profile: "quality", status: 429},
		routingCase{name: "session-change-without-turn", status: 429, changeSession: true},
		routingCase{name: "internal-retry-429", status: 429, internalRetry: true},
		routingCase{name: "internal-retry-503", status: 503, internalRetry: true},
		routingCase{name: "text-redirect", status: 307, textOnly: true, crossOrigin: true},
		routingCase{name: "missing-location", status: 302, noLocation: true},
		routingCase{name: "network-failure", offline: true},
		routingCase{name: "unrelated-acp-error", failACP: true},
	)
	for _, test := range cases {
		if test.profile == "" {
			test.profile = "balanced"
		}
		t.Run("plugin/"+test.name, func(t *testing.T) { runRoutingCase(t, opts, test) })
	}
}

type routingStep struct {
	want   routingIDs
	status int
	reply  routingIDs
}

func (test routingCase) redirect() bool { return test.status >= 300 && test.status < 400 }
func (test routingCase) rejected() bool {
	return test.redirect() && test.profile != "" || test.failACP || test.offline
}

func (test routingCase) steps() []routingStep {
	steps := []routingStep{
		{routingIDs{}, 200, routingIDs{1, 1}},
		{routingIDs{1, 0}, 200, routingIDs{1, 2}},
		{routingIDs{1, 2}, test.status, routingIDs{1, 3}},
		{routingIDs{1, 3}, 200, routingIDs{1, 4}},
		{routingIDs{1, 0}, 200, routingIDs{2, 0}},
		{routingIDs{}, 200, routingIDs{3, 5}},
	}
	switch {
	case test.failACP:
		return nil
	case test.offline:
		return make([]routingStep, modelRequestMaxRetries+1)
	case test.textOnly:
		return []routingStep{{routingIDs{}, test.status, routingIDs{1, 3}}}
	case test.redirect():
		return steps[:3]
	case test.noIDs || test.status == 0:
		steps[2].reply = routingIDs{}
		steps[3].want.turn = 2
	case test.changeSession:
		steps[2].reply = routingIDs{2, 0}
		steps[3].want = routingIDs{2, 0}
		steps[3].reply = routingIDs{2, 4}
		steps[4].want.session = 2
	}
	return steps
}

type routingSample struct {
	model    map[string]any
	requests []map[string]any
}

func runRoutingCase(t *testing.T, opts Options, test routingCase) routingSample {
	t.Helper()
	const path = "/v1/chat/completions"
	steps := test.steps()
	sample := routingSample{}
	if opts.Model.ReasoningEffort != "" {
		sample.requests = make([]map[string]any, len(steps))
	}
	model := test.model
	if model == "" {
		model = "auto"
	}
	var requests, targets, web atomic.Int32
	var fresh atomic.Bool
	target := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targets.Add(1)
		checkRoutingHeaders(t, r, "redirect target", "", routingIDs{})
		routingReply(w, false, model)
	})
	location := "/other"
	if test.crossOrigin {
		other := httptest.NewServer(target)
		defer other.Close()
		location = other.URL + path
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/other" {
			target.ServeHTTP(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer routing-fixture" {
			t.Error("wrong credential")
			w.WriteHeader(401)
			return
		}
		if r.URL.Path == "/v1/tools/search" || r.URL.Path == "/v1/tools/fetch" {
			web.Add(1)
			checkRoutingHeaders(t, r, r.URL.Path, "", routingIDs{})
			fmt.Fprint(w, `{"results":[],"content":"fixture"}`)
			return
		}
		var req struct {
			Model    string
			Tools    []struct{ Function struct{ Name string } }
			Messages []struct {
				Role    string
				Content any
			}
		}
		body, err := io.ReadAll(r.Body)
		if err != nil || r.URL.RequestURI() != path || r.Method != "POST" || json.Unmarshal(body, &req) != nil || req.Model != model || len(req.Messages) == 0 ||
			len(req.Tools) != 1 || req.Tools[0].Function.Name != "teamx_probe" || r.Header.Get("X-Test-Prepared") != "yes" {
			t.Error("unexpected inference request or tool declaration")
			w.WriteHeader(400)
			return
		}
		n := int(requests.Add(1))
		if fresh.Load() {
			checkRoutingHeaders(t, r, "fresh session", test.profile, routingIDs{})
			routingReply(w, false, model)
			return
		}
		if n > len(steps) {
			t.Error("unexpected replay")
			w.WriteHeader(400)
			return
		}
		step := steps[n-1]
		checkRoutingHeaders(t, r, fmt.Sprintf("request %d", n), test.profile, step.want)
		if sample.requests != nil {
			var request map[string]any
			if err := json.Unmarshal(body, &request); err != nil {
				t.Error(err)
				return
			}
			if req.Messages[0].Role != "system" || request["reasoning_effort"] != "medium" ||
				(request["max_tokens"] != float64(8192) && request["max_completion_tokens"] != float64(8192)) {
				t.Error("token limit, reasoning or developer compatibility lost")
			}
			headers := r.Header.Clone()
			for _, name := range []string{autoProfile, autoSession, autoTurn, "Authorization", "Content-Length"} {
				headers.Del(name)
			}
			request["headers"] = headers
			if headers.Get("X-Stainless-Timeout") != "17" {
				t.Error("request timeout lost")
			}
			sample.requests[n-1] = request
		}
		if !test.offline && (n == 3 || n == 4) {
			last := req.Messages[len(req.Messages)-1]
			if last.Role != "tool" || last.Content != routingReceipt {
				t.Error("missing original tool result")
			}
		}
		step.reply.set(w)
		if n == 3 || test.textOnly || test.offline {
			switch {
			case test.redirect():
				if !test.noLocation {
					w.Header().Set("Location", location)
				}
				w.WriteHeader(test.status)
				fmt.Fprint(w, "redirect-private-body")
			case test.status == 0 || test.status == 200:
				if test.status == 200 {
					w.Header().Set("Content-Type", "text/event-stream")
					fmt.Fprint(w, "data: {")
					w.(http.Flusher).Flush()
				}
				panic(http.ErrAbortHandler)
			default:
				w.Header().Set("Content-Type", "application/json")
				w.Header().Set("X-Should-Retry", "true")
				w.WriteHeader(test.status)
				fmt.Fprint(w, `{"error":{"message":"temporary","type":"server_error"}}`)
			}
			return
		}
		routingReply(w, n == 2, model)
	}))
	defer server.Close()
	opts = routingOptions(t, opts, server.URL, test.profile, "routing-fixture")
	opts.Model.ModelID = model
	runtime := opts.Execution.(*routingRuntime)
	runtime.internalRetry, runtime.fail = test.internalRetry, test.failACP
	opts.Instructions = "Reply ROUTING_OK. Use teamx_probe only when requested."
	ctx, cancel := context.WithTimeout(t.Context(), 45*time.Second)
	defer cancel()
	defer func() {
		t.Logf("inference=%d web=%d redirected=%d", requests.Load(), web.Load(), targets.Load())
		wantWeb, wantTargets, wantRequests := 2, 0, len(steps)
		if test.textOnly || test.failACP || test.offline {
			wantWeb = 0
		}
		if test.redirect() && test.profile == "" {
			wantTargets = 1
		}
		if test.rejected() {
			wantRequests++
		}
		if int(requests.Load()) != wantRequests || int(web.Load()) != wantWeb || int(targets.Load()) != wantTargets {
			t.Error("unexpected request counts")
		}
		if test.profile == "" {
			for _, file := range []string{runtime.trace, filepath.Join(opts.StateDir, "provider.mjs")} {
				if _, err := os.Stat(file); !os.IsNotExist(err) {
					t.Error("ordinary route loaded plugin or emitted events")
				}
			}
			return
		}
		body, err := os.ReadFile(runtime.trace)
		if err != nil {
			t.Error(err)
			return
		}
		var expected []string
		for i, step := range steps {
			if !test.internalRetry || i != 3 {
				expected = append(expected, "stream")
			}
			expected = append(expected, "fetch")
			if step.status != 0 {
				expected = append(expected, fmt.Sprint(step.status))
			}
		}
		if test.rejected() {
			expected = append(expected, "stream", "fetch", "200")
		}
		got := strings.Fields(string(body))
		t.Logf("events %v", got)
		if !slices.Equal(got, expected) {
			t.Errorf("want %v", expected)
		}
	}()
	runRoutingSession(t, ctx, opts, test, false, false)
	if test.rejected() {
		if !errors.Is(CheckResumeConfig(opts), ErrRecoveryUnsupported) {
			t.Fatal("failed session resumable")
		}
		if err := CheckReset(opts.StateDir); err != nil {
			t.Fatal(err)
		}
		fresh.Store(true)
		opts.StateDir = filepath.Join(filepath.Dir(opts.StateDir), "fresh")
		opts.Workspace = t.TempDir()
		runtime.fail = false
		runRoutingSession(t, ctx, opts, test, false, true)
	} else if !test.redirect() {
		if err := CheckResumeConfig(opts); err != nil {
			t.Fatal(err)
		}
		runRoutingSession(t, ctx, opts, test, true, false)
	}
	data, err := os.ReadFile(runtime.trace + ".model")
	if err != nil || json.Unmarshal(data, &sample.model) != nil {
		t.Fatal("missing model evidence", err)
	}
	return sample
}

func runRoutingSession(t *testing.T, ctx context.Context, opts Options, test routingCase, resume, fresh bool) {
	open := Open
	if resume {
		open = Resume
	}
	s, err := open(ctx, opts)
	if err != nil {
		if s != nil {
			t.Logf("open cleanup settled=%t", CleanupSettled(s.Close(context.Background())))
		}
		t.Fatal(err)
	}
	t.Logf("DSH %s resume=%t fresh=%t", s.reference.Artifact.Version, resume, fresh)
	rejected := test.rejected() && !fresh
	defer func() {
		err := s.Close(context.Background())
		t.Logf("cleanup settled=%t", CleanupSettled(err))
		if !CleanupSettled(err) || rejected != errors.Is(err, ErrRecoveryUnsupported) || !rejected && err != nil {
			t.Errorf("close: %v", err)
		}
	}()
	prompts := []string{"Reply ROUTING_OK", "Call teamx_probe once, then reply ROUTING_OK", "Reply ROUTING_OK"}
	if test.redirect() {
		prompts = prompts[:2]
	}
	if resume || fresh || test.textOnly || test.offline || test.failACP {
		prompts = prompts[:1]
	}
	for i, prompt := range prompts {
		result, err := s.Run(ctx, prompt)
		completed := 0
		for _, tool := range result.Tools {
			if tool.Status == "completed" && strings.Contains(tool.Output, routingReceipt) {
				completed++
			}
		}
		reported := slices.ContainsFunc(result.Events, func(e agent.ActivityEvent) bool {
			return e.Tool != nil && e.Tool.Status == "completed" && strings.Contains(e.Tool.Output, routingReceipt)
		})
		if i == 1 && (completed != 1 || !reported) || i != 1 && len(result.Tools) > 0 {
			t.Fatalf("turn %d completed tools=%d", i+1, completed)
		}
		if rejected && i == len(prompts)-1 {
			var rpc *rpcError
			if !errors.Is(err, ErrUncertain) || !errors.As(err, &rpc) || rpc.Code != -32603 || result.Text != "" {
				t.Fatalf("expected uncertain ACP failure, got %v", err)
			}
			detail := rpc.Message + string(rpc.Data)
			reason := strings.Contains(detail, "OPENCSG_AUTO_REDIRECT_REJECTED")
			t.Logf("ACP %d redirect refusal=%t completed=%d", rpc.Code, reason, completed)
			if reason != test.redirect() || strings.Contains(detail, "redirect-private-body") || strings.Contains(detail, "/other") {
				t.Fatal("incorrect or unsafe refusal reason")
			}
			if _, err := s.Run(ctx, "Reply ROUTING_OK"); !errors.Is(err, ErrUnavailable) {
				t.Fatal("disabled session accepted input")
			}
			return
		}
		if err != nil || result.Text != "ROUTING_OK" {
			t.Fatalf("turn %d marker=%t err=%v", i+1, result.Text == "ROUTING_OK", err)
		}
	}
}

func (ids routingIDs) set(w http.ResponseWriter) {
	if ids.session != 0 {
		w.Header().Set(autoSession, fmt.Sprintf("ses_%032x", ids.session))
	}
	if ids.turn != 0 {
		w.Header().Set(autoTurn, fmt.Sprintf("turn_%032x", ids.turn))
	}
}

func routingReply(w http.ResponseWriter, tool bool, model string) {
	name := ""
	if tool {
		name = "teamx_probe"
	}
	routingCompletion(w, name, model)
}

func routingCompletion(w http.ResponseWriter, tool, model string) {
	w.Header().Set("Content-Type", "text/event-stream")
	delta, finish := `"content":"ROUTING_OK"`, "stop"
	if tool != "" {
		delta, finish = fmt.Sprintf(`"tool_calls":[{"index":0,"id":"probe-call","type":"function","function":{"name":%q,"arguments":"{}"}}]`, tool), "tool_calls"
	}
	const chunk = `data: {"id":"fixture","object":"chat.completion.chunk","model":%q,"choices":[{"index":0,"delta":{%s},"finish_reason":%s}]}` + "\n\n"
	fmt.Fprintf(w, chunk, model, `"role":"assistant",`+delta, "null")
	fmt.Fprintf(w, chunk, model, "", fmt.Sprintf("%q", finish))
	fmt.Fprint(w, "data: [DONE]\n\n")
}
