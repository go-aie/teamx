//go:build linux

// Credential-free installed SRT/DSH/ACP probe for a disposable container.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/agent/srt"
)

func must(err error) {
	if err != nil {
		panic(err)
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
	opts := dsh.Options{
		Execution: factory.ForSpace("p5b4-user", "p5b4-space"),
		ExecutionBinding: agent.ExecutionBinding{UserID: "p5b4-user", SpaceID: "p5b4-space", Generation: "generation",
			MemberIdentity: agent.MemberIdentity{RoomIdentity: agent.RoomIdentity{RoomID: "probe-room", RoomInstance: "probe-instance"}, AgentID: "probe-agent", MembershipID: "probe-member"}},
		BinaryPath: config.Node.Path,
		BinaryArgs: []string{filepath.Join(release, "runtime/dsh/node_modules/@deepseek-ai/dsh/lib/bin.js")},
		Artifact:   dsh.Artifact{Source: "npm:@deepseek-ai/dsh", Version: dsh.ProbeVersion},
		Workspace:  workspace, StateDir: state,
		Model:       dsh.ModelConfig{Protocol: "openai-completions", BaseURL: config.Endpoints[0] + "/v1", ModelID: "offline-fixture", APIKeyEnv: "P5B4_MODEL_KEY"},
		Credential:  &dsh.Credential{Value: "synthetic-offline-only"},
		Environment: []string{"PATH=" + filepath.Join(release, "runtime/node/bin") + ":/usr/bin:/bin"},
		Limits:      dsh.Limits{HandshakeTimeout: 45 * time.Second},
	}
	identity, err := dsh.InspectRuntime(ctx, opts)
	must(err)
	if identity.Version != dsh.ProbeVersion || identity.Execution == nil || identity.Execution.Kind != "srt" {
		panic("installed DSH/SRT identity differs")
	}
	session, err := dsh.Open(ctx, opts)
	if err != nil {
		if session != nil {
			_ = session.Close(context.Background())
		}
		panic(err)
	}
	must(session.Close(ctx))
	status, err := os.ReadFile("/proc/self/status")
	must(err)
	data, err := json.MarshalIndent(map[string]any{
		"status": "passed", "uid": os.Geteuid(), "descriptor": descriptor, "release": release,
		"runtime": identity, "host_and_namespace_check": true, "real_dsh_acp": true,
		"normal_close": true, "model_turns": 0, "real_model": false, "process_status": string(status),
	}, "", "  ")
	must(err)
	must(os.WriteFile(filepath.Join(output, "report.json"), data, 0600))
	fmt.Println("installed SRT namespace, DSH version, ACP handshake and normal close: passed")
}
