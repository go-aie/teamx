//go:build linux

// Credential-free installed SRT/DSH/ACP probe for a disposable container.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/builtin/modelrouting/opencsg"
	"github.com/go-aie/teamx/extension"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/agent/srt"
	"github.com/go-aie/teamx/internal/app/extensions"
	"github.com/go-aie/teamx/internal/delivery"
)

func must(err error) {
	if err != nil {
		panic(err)
	}
}

// Only this disposable probe can redirect the provider to the synthetic
// origin. The installation authorizes exactly this origin beside its callback.
func checkModel(ctx context.Context, opts dsh.Options, routed bool) {
	const base = "http://127.0.0.1:18089/v1"
	opts.Model.BaseURL = base
	if routed {
		selected, err := extension.Compose(opencsg.Extension())
		must(err)
		opts.Routing = extensions.Routing(selected)
		opts.Routing.BaseURL = base
		opts.Model.AutoProfile = "balanced"
		opts.Model.ModelID = "auto"
		opts.ExecutionBinding.Generation = "routed"
		opts.StateDir = filepath.Join(filepath.Dir(opts.StateDir), opts.ExecutionBinding.Generation)
	}
	var calls atomic.Int32
	listener, err := net.Listen("tcp", "127.0.0.1:18089")
	must(err)
	server := http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		var body struct{ Model string }
		wantSession := ""
		if routed && n == 2 {
			wantSession = "ses_" + strings.Repeat("1", 32)
		}
		if r.URL.Path != "/v1/chat/completions" || r.Method != "POST" || r.Header.Get("Authorization") != "Bearer "+opts.Credential.Value ||
			json.NewDecoder(r.Body).Decode(&body) != nil || body.Model != opts.Model.ModelID ||
			r.Header.Get("CSG-Router-Auto-Profile") != opts.Model.AutoProfile ||
			r.Header.Get("CSG-Router-Session-Id") != wantSession || r.Header.Get("CSG-Router-Turn-Id") != "" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		w.Header().Set("CSG-Router-Session-Id", "ses_"+strings.Repeat("1", 32))
		w.Header().Set("CSG-Router-Turn-Id", "turn_"+strings.Repeat("2", 32))
		fmt.Fprint(w, `data: {"id":"fixture","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"role":"assistant","content":"OFFLINE_OK"},"finish_reason":null}]}

data: {"id":"fixture","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}

data: [DONE]

`)
	})}
	go server.Serve(listener)
	defer server.Close()
	session, err := dsh.Open(ctx, opts)
	if err != nil {
		if session != nil {
			must(session.Close(ctx))
		}
		panic(err)
	}
	defer func() { must(session.Close(ctx)) }()
	path := filepath.Join(opts.StateDir, "routing.mjs")
	if routed {
		info, err := os.Lstat(path)
		must(err)
		data, err := os.ReadFile(path)
		must(err)
		if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || string(data) != opts.Routing.Source {
			panic("private routing provider differs")
		}
	} else if _, err := os.Lstat(path); !os.IsNotExist(err) {
		panic("unexpected routing file")
	}
	for range 2 {
		result, err := session.Run(ctx, "Check local transport.")
		must(err)
		if !strings.Contains(result.Text, "OFFLINE_OK") {
			panic("missing model response")
		}
	}
	if calls.Load() != 2 {
		panic("unexpected gateway request count")
	}
}

func main() {
	if os.Getenv("TEAMX_P5B4_CONTAINER") != "1" || os.Geteuid() == 0 || len(os.Args) != 4 {
		panic("ordinary UID and explicit disposable installed container required")
	}
	if _, err := os.Stat("/.dockerenv"); err != nil {
		panic("disposable container required")
	}
	descriptor, release, output := os.Args[1], os.Args[2], os.Args[3]
	if !strings.HasPrefix(descriptor, "/var/lib/teamx/execution/") || !strings.HasPrefix(release, "/opt/teamx/releases/") || !strings.HasPrefix(output, "/evidence/") {
		panic("only the isolated installation and evidence paths are accepted")
	}
	must(os.Mkdir(output, 0700))
	config, err := srt.ReadConfig(descriptor)
	must(err)
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	factory := srt.New(config)
	must(factory.Check(ctx))
	// Reports are bind-mounted out; executable work/state use the real container
	// filesystem, preserving the production guard against mount aliases.
	workRoot, err := os.MkdirTemp("/var/lib/teamx", "p5b4-srt-probe-")
	must(err)
	defer os.RemoveAll(workRoot)
	workspace, state := filepath.Join(workRoot, "workspace"), filepath.Join(workRoot, "generation")
	for _, path := range []string{workspace, state} {
		must(os.Mkdir(path, 0700))
	}
	manifest, err := delivery.Read(release)
	must(err)
	version := dsh.ProbeVersion
	// Exercise the actual historical runtime on both sides of a rollback.
	if manifest.Profile == "standard" && manifest.Identity().ID == delivery.DefaultComposition().ID && manifest.Dependencies["dsh"].Version == "0.2.3-alpha.4" {
		version = "0.2.3-alpha.4"
	}
	opts := dsh.Options{
		Execution: factory.ForSpace("p5b4-user", "p5b4-space"),
		ExecutionBinding: agent.ExecutionBinding{UserID: "p5b4-user", SpaceID: "p5b4-space", Generation: "generation",
			MemberIdentity: agent.MemberIdentity{RoomIdentity: agent.RoomIdentity{RoomID: "probe-room", RoomInstance: "probe-instance"}, AgentID: "probe-agent", MembershipID: "probe-member"}},
		BinaryPath: config.Node.Path,
		BinaryArgs: []string{filepath.Join(release, "runtime/dsh/node_modules/@deepseek-ai/dsh/lib/bin.js")},
		Artifact:   dsh.Artifact{Source: "npm:@deepseek-ai/dsh", Version: version},
		Workspace:  workspace, StateDir: state,
		Model:       dsh.ModelConfig{Protocol: "openai-completions", BaseURL: config.Endpoints[0] + "/v1", ModelID: "offline-fixture", APIKeyEnv: "P5B4_MODEL_KEY"},
		Credential:  &dsh.Credential{Value: "synthetic-offline-only"},
		Environment: []string{"PATH=" + filepath.Join(release, "runtime/node/bin") + ":/usr/bin:/bin"},
		Limits:      dsh.Limits{HandshakeTimeout: 45 * time.Second},
	}
	identity, err := dsh.InspectRuntime(ctx, opts)
	must(err)
	if identity.Version != version || identity.Execution == nil || identity.Execution.Kind != "srt" {
		panic("installed DSH/SRT identity differs")
	}
	checkModel(ctx, opts, false)
	turns := 2
	if manifest.Profile == "opencsg" && delivery.IsProductDefault(manifest.Profile, manifest.Identity()) {
		checkModel(ctx, opts, true)
		turns += 2
	}
	status, err := os.ReadFile("/proc/self/status")
	must(err)
	data, err := json.MarshalIndent(map[string]any{
		"status": "passed", "uid": os.Geteuid(), "descriptor": descriptor, "release": release,
		"runtime": identity, "host_and_namespace_check": true, "real_dsh_acp": true,
		"normal_close": true, "model_turns": turns, "mock_auto": turns == 4, "profile": manifest.Profile, "real_model": false, "process_status": string(status),
	}, "", "  ")
	must(err)
	must(os.WriteFile(filepath.Join(output, "report.json"), data, 0600))
	fmt.Println("installed SRT namespace, DSH version, ACP model transport and normal close: passed")
}
