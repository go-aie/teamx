//go:build integration && linux

package room

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/agent/srt"
)

// Reuses the hosted scenario and the installed-runtime probe's pinned SRT
// inputs. No installer, daemon changes, remote account or model turn.
func TestPlatformHostedLinuxSRT(t *testing.T) {
	release, output := os.Getenv("TEAMX_HOSTED_RELEASE"), os.Getenv("TEAMX_HOSTED_OUTPUT")
	if release == "" {
		t.Skip("explicit disposable Linux runtime required")
	}
	if os.Geteuid() == 0 || os.Getenv("TEAMX_M32L_CONTAINER") != "1" || !filepath.IsAbs(release) || !filepath.IsAbs(output) || !filepath.IsAbs(os.Getenv("TEAMX_HOSTED_CLI")) {
		t.Fatal("ordinary UID, isolated container and absolute inputs required")
	}
	if _, e := os.Stat("/.dockerenv"); e != nil {
		t.Fatal(e)
	}
	if e := os.Mkdir(output, 0700); e != nil {
		t.Fatal(e)
	}
	report := map[string]any{"status": "failed", "uid": os.Geteuid(), "real_srt": true, "real_model": false, "model_turns": 0, "release": release}
	t.Cleanup(func() {
		if !t.Failed() {
			report["status"] = "passed"
		}
		data, _ := json.MarshalIndent(report, "", "  ")
		if e := os.WriteFile(filepath.Join(output, "report.json"), data, 0600); e != nil {
			t.Error(e)
		}
	})
	var config srt.Config
	testPlatformHostedAssembly(t, func(s *spaceServer, home string) {
		var e error
		config, e = srt.InstalledConfig(release, []string{home}, []string{"https://fixture.invalid"})
		if e != nil {
			t.Fatal(e)
		}
		data, _ := json.MarshalIndent(config, "", "  ")
		manifest := filepath.Join(home, "srt.json")
		if e = os.WriteFile(manifest, data, 0600); e != nil {
			t.Fatal(e)
		}
		startup := s.access.config
		startup.Deployment.Execution.Kind = "srt"
		startup.Deployment.Execution.Manifest = manifest
		// Use the original selection gate, including actual host/namespace and
		// fixed launcher inspection. Authentication is the controlled provider
		// already used by the hosted scenario, never a replacement launcher.
		launcher := *testTeamDefinition(t).Runtime
		launcher.DSH.BinaryPath = config.Node.Path
		launcher.DSH.BinaryArgs = []string{filepath.Join(release, "runtime/dsh/node_modules/@deepseek-ai/dsh/lib/bin.js")}
		launcher.DSH.Artifact = dsh.Artifact{Source: "npm:@deepseek-ai/dsh", Version: dsh.ProbeVersion}
		startup.Runtime = &launcher
		if e = selectAgentExecution(t.Context(), &startup); e != nil {
			t.Fatal("production deployment selection", e)
		}
		s.assembly.config.execution = startup.execution
		// Space setup uses the controlled probe; all execution checks below use
		// the actual factory selected above and then bound by SpaceRuntime.
		report["srt_inputs"] = config
	}, func(a, b *SpaceRuntime) {
		rows := []any{}
		for _, pair := range [][2]*SpaceRuntime{{a, b}, {b, a}} {
			r, other := pair[0], pair[1]
			svc := waitSpaceAssistant(t, r)
			snap, e := svc.store.LoadRoom()
			if e != nil {
				t.Fatal(e)
			}
			member := snap.Members[0]
			workspace := t.TempDir()
			state := filepath.Join(r.roots.Home, "srt-probe-generation")
			for _, p := range []string{state, filepath.Join(state, "home"), filepath.Join(state, "agents")} {
				if e = os.MkdirAll(p, 0700); e != nil {
					t.Fatal(e)
				}
			}
			secret := filepath.Join(other.roots.Home, "synthetic-private")
			if e = os.WriteFile(secret, []byte("other-space-secret"), 0600); e != nil {
				t.Fatal(e)
			}
			binding := agent.ExecutionBinding{UserID: r.OwnerUserID, SpaceID: r.SpaceID, Generation: filepath.Base(state), MemberIdentity: agent.MemberIdentity{RoomIdentity: svc.info.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}}
			js := `const fs=require('fs');let denied=false;try{fs.readFileSync(process.argv[1])}catch{denied=true}fs.writeFileSync('owned','local-workspace');console.log(JSON.stringify({denied,private_env:process.env.TEAMX_M32L_PRIVATE??null,uid:process.getuid(),status:fs.readFileSync('/proc/self/status','utf8')}));`
			req := agent.ExecutionRequest{BinaryPath: config.Node.Path, Args: []string{"-e", js, secret}, Workspace: workspace, StateDir: state, Binding: binding, Endpoints: config.Endpoints, Environment: []string{"PATH=/usr/bin:/bin"}}
			id, e := r.config.execution.Identify(req)
			if e != nil || id.Kind != "srt" {
				t.Fatal("Space execution", e)
			}
			wrong := req
			wrong.Binding.SpaceID = other.SpaceID
			if _, e = r.config.execution.Identify(wrong); e == nil {
				t.Fatal("foreign Space execution binding accepted")
			}
			wrong = req
			wrong.BinaryPath = "/bin/sh"
			if _, e = r.config.execution.Identify(wrong); e == nil {
				t.Fatal("unfrozen program accepted")
			}
			ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
			p, e := r.config.execution.Start(ctx, req, func(error) {})
			if p == nil {
				cancel()
				t.Fatal("SRT start", e)
			}
			p.Stdin().Close()
			raw, readErr := io.ReadAll(p.Stdout())
			p.Stop(time.Second)
			cancel()
			var observed struct {
				Denied     bool
				PrivateEnv any `json:"private_env"`
				UID        int
				Status     string
			}
			if e != nil || readErr != nil || p.Result() != nil || json.Unmarshal(raw, &observed) != nil || !observed.Denied || observed.PrivateEnv != nil || observed.UID != os.Geteuid() || !strings.Contains(observed.Status, "NoNewPrivs:\t1") || !strings.Contains(observed.Status, "CapEff:\t0000000000000000") {
				diag, _ := p.Diagnostic()
				t.Fatal("SRT observation", e, readErr, p.Result(), string(raw), diag)
			}
			if data, e := os.ReadFile(filepath.Join(workspace, "owned")); e != nil || string(data) != "local-workspace" {
				t.Fatal("workspace write", e)
			}
			row := map[string]any{"space": r.SpaceContext, "identity": id, "member": binding.MemberIdentity, "state": state, "workspace": workspace, "observation": observed, "foreign_binding_rejected": true, "unfrozen_program_rejected": true, "real_acp_normal_close": false}
			rows = append(rows, row)
			report["spaces"] = rows
			// Real DSH/ACP start and normal close, zero prompts/model turns.
			// The preceding raw process is not a recoverable ACP session. Give
			// the new session its own generation through the normal DSH owner.
			state = filepath.Join(r.roots.Home, "srt-acp-generation")
			binding.Generation = filepath.Base(state)
			opts := dsh.Options{Execution: r.config.execution, ExecutionBinding: binding, BinaryPath: config.Node.Path, BinaryArgs: []string{filepath.Join(release, "runtime/dsh/node_modules/@deepseek-ai/dsh/lib/bin.js")}, Artifact: dsh.Artifact{Source: "npm:@deepseek-ai/dsh", Version: dsh.ProbeVersion}, Workspace: workspace, StateDir: state, Model: dsh.ModelConfig{Protocol: "openai-completions", BaseURL: config.Endpoints[0] + "/v1", ModelID: "offline", APIKeyEnv: "M32L_MODEL_KEY"}, Credential: &dsh.Credential{Value: "synthetic-only"}, Environment: []string{"PATH=/usr/bin:/bin"}, Limits: dsh.Limits{HandshakeTimeout: 30 * time.Second}}
			session, e := dsh.Open(t.Context(), opts)
			if session != nil {
				defer session.Close(context.Background())
			}
			if e != nil {
				t.Fatal("real ACP", e)
			}
			if e = session.Close(t.Context()); e != nil {
				t.Fatal("ACP settlement", e)
			}
			row["acp_state"] = state
			row["real_acp_normal_close"] = true
		}
		report["spaces"] = rows
	})
}
