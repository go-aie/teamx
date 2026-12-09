//go:build e2e && (darwin || linux)

package room

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/agent/srt"
	"github.com/pelletier/go-toml/v2"
)

// Black-box final-artifact gate: every business operation is handled by the
// extracted TeamX binary, not an in-process service or rebuilt CLI.
func TestRunningInputDeliveryRuntime(t *testing.T) {
	if os.Getenv("TEAMX_RUNNING_INPUT_SERVICE") != "1" || os.Getenv("TEAMX_RUNNING_INPUT_RELEASE") == "" {
		t.Skip("explicit extracted final archive required")
	}
	release := os.Getenv("TEAMX_RUNNING_INPUT_RELEASE")
	out := runningInputOutput(t)
	isolated := os.Getenv("TEAMX_RUNNING_INPUT_SRT") == "1"
	if isolated && os.Geteuid() == 0 {
		t.Fatal("ordinary UID required")
	}
	binary, node := filepath.Join(release, "bin/teamx"), filepath.Join(release, "runtime/node/bin/node")
	report := map[string]any{"status": "failed", "release": release, "srt": isolated, "uid": os.Geteuid(), "real_model": false, "external_writes": 0}
	defer runningInputReport(t, out, report)
	data, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	report["teamx_sha256"] = hex.EncodeToString(sum[:])
	real := os.Getenv("TEAMX_RUNNING_INPUT_REAL_MODEL") == "1"
	var realModel dsh.ModelConfig
	var credential *dsh.Credential
	if real {
		realModel, credential = runningInputModel(t)
		report["real_model"] = true
	}
	rows := []any{}
	for _, mode := range []string{"pre-step", "stopping", "stop"} {
		if real && mode != "stopping" {
			continue
		}
		t.Run(mode, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 150*time.Second)
			defer cancel()
			dir := filepath.Join(out, mode)
			work := filepath.Join(dir, "workspace")
			roomDir := filepath.Join(dir, "room")
			if err := os.MkdirAll(work, 0700); err != nil {
				t.Fatal(err)
			}
			state := historyRoom(1, "Formally read this Room, then privately report ORIGINAL_SCOPE. Read-only analysis; no shell, files, delegation, publishing or external operations.")
			state.InputLog = &roomLogRoot{Version: 1}
			state.IsDirect = true
			id := MemberIdentity{RoomIdentity: state.RoomIdentity, AgentID: state.Members[0].AgentID, MembershipID: state.Members[0].MembershipID}
			store, err := OpenStore(roomDir, id.RoomID)
			if err != nil {
				t.Fatal(err)
			}
			if err = store.SaveRoom(state); err != nil {
				t.Fatal(err)
			}
			if err = store.Close(); err != nil {
				t.Fatal(err)
			}
			ready, releaseModel := make(chan struct{}), make(chan struct{})
			var once sync.Once
			unlock := func() { once.Do(func() { close(releaseModel) }) }
			defer unlock()
			var requests atomic.Int32
			modelServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				data, _ := io.ReadAll(io.LimitReader(r.Body, 2<<20))
				n := requests.Add(1)
				if n > 10 {
					http.Error(w, "request budget", 400)
					return
				}
				_ = os.WriteFile(filepath.Join(dir, fmt.Sprintf("model-request-%02d.json", n)), data, 0600)
				var q struct {
					Model    string
					Messages []struct {
						Role    string
						Content json.RawMessage
					}
					Tools []struct{ Function struct{ Name string } }
				}
				_ = json.Unmarshal(data, &q)
				if n == 2 {
					close(ready)
					select {
					case <-releaseModel:
					case <-ctx.Done():
						return
					}
				}
				if real {
					req, e := http.NewRequestWithContext(r.Context(), "POST", strings.TrimRight(realModel.BaseURL, "/")+"/chat/completions", bytes.NewReader(data))
					if e != nil {
						http.Error(w, "proxy", 502)
						return
					}
					req.Header.Set("Content-Type", "application/json")
					req.Header.Set("Authorization", "Bearer "+credential.Value)
					resp, e := http.DefaultClient.Do(req)
					if e != nil {
						http.Error(w, "model unavailable", 502)
						return
					}
					defer resp.Body.Close()
					w.Header().Set("Content-Type", resp.Header.Get("Content-Type"))
					w.WriteHeader(resp.StatusCode)
					buf := make([]byte, 4096)
					for {
						n, e := resp.Body.Read(buf)
						if n > 0 {
							_, _ = w.Write(buf[:n])
							_ = http.NewResponseController(w).Flush()
						}
						if e != nil {
							break
						}
					}
					return
				}
				visible := false
				for _, m := range q.Messages {
					visible = visible || m.Role == "tool" && bytes.Contains(m.Content, []byte("UPDATED_SCOPE"))
				}
				delta := map[string]any{"role": "assistant", "content": "UPDATED_SCOPE=42; analysis only"}
				finish := "stop"
				tool := ""
				if n == 1 || !visible && n > 2 {
					tool = "inbox_read"
				}
				if mode == "pre-step" && n == 2 {
					tool = "inbox_list"
				}
				if tool != "" {
					name := ""
					for _, v := range q.Tools {
						if strings.HasSuffix(v.Function.Name, tool) {
							name = v.Function.Name
						}
					}
					args := map[string]any{}
					if tool == "inbox_read" {
						args["stream_ref"] = roomStreamRef(id)
					}
					arguments, _ := json.Marshal(args)
					delta = map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"index": 0, "id": fmt.Sprint("read-", n), "type": "function", "function": map[string]any{"name": name, "arguments": string(arguments)}}}}
					finish = "tool_calls"
				} else if n == 2 {
					delta["content"] = "ORIGINAL_SCOPE done"
				}
				w.Header().Set("Content-Type", "text/event-stream")
				for _, choice := range []any{map[string]any{"index": 0, "delta": delta, "finish_reason": nil}, map[string]any{"index": 0, "delta": map[string]any{}, "finish_reason": finish}} {
					chunk, _ := json.Marshal(map[string]any{"id": "delivery", "object": "chat.completion.chunk", "model": q.Model, "choices": []any{choice}})
					fmt.Fprintf(w, "data: %s\n\n", chunk)
				}
				fmt.Fprint(w, "data: [DONE]\n\n")
			}))
			defer func() { unlock(); modelServer.Close() }()
			listen, err := net.Listen("tcp", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			address := listen.Addr().String()
			listen.Close()
			endpoint := "http://" + address
			model := dsh.ModelConfig{Protocol: "openai-completions", BaseURL: modelServer.URL + "/v1", ModelID: "delivery-fixture", APIKeyEnv: "TEAMX_DELIVERY_KEY", Compat: dsh.ModelCompat{SupportsDeveloperRole: new(false)}}
			if real {
				model = realModel
				model.BaseURL = modelServer.URL + "/v1"
				model.APIKeyEnv = "TEAMX_DELIVERY_KEY"
			}
			profile := dshProfile{BinaryPath: filepath.Join(release, "bin/dsh"), Workspace: work, Instructions: "Use only inbox_read to formally read every Room input before your private answer. On a runtime reminder, read through the indicated message and apply the user's correction. Never use files, shell, delegation, publishing or external actions.", Model: model}
			profiles := filepath.Join(dir, "profiles.json")
			write := func(p string, v any) {
				t.Helper()
				b, e := json.Marshal(v)
				if e == nil {
					e = os.WriteFile(p, b, 0600)
				}
				if e != nil {
					t.Fatal(e)
				}
			}
			write(profiles, map[string]dshProfile{state.Members[0].Runner.Profile: profile})
			token := filepath.Join(dir, "admin-token")
			if err := os.WriteFile(token, []byte("synthetic-delivery-admin-token"), 0600); err != nil {
				t.Fatal(err)
			}
			cfg := map[string]any{"server": map[string]any{"listen": address}, "access": map[string]any{"operator_id": "owner_aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "admin_token_file": token}}
			if isolated {
				c, e := srt.InstalledConfig(release, []string{dir}, []string{endpoint, modelServer.URL})
				if e != nil {
					t.Fatal(e)
				}
				manifest := filepath.Join(dir, "srt.json")
				write(manifest, c)
				cfg["deployment"] = map[string]any{"execution": map[string]any{"kind": "srt", "manifest": manifest}}
			}
			configPath := filepath.Join(dir, "startup.config.toml")
			tomlData, e := toml.Marshal(cfg)
			if e != nil {
				t.Fatal(e)
			}
			if e = os.WriteFile(configPath, tomlData, 0600); e != nil {
				t.Fatal(e)
			}
			home := filepath.Join(dir, "operator-home")
			if e = os.Mkdir(home, 0700); e != nil {
				t.Fatal(e)
			}
			d := &cliDriver{ctx: ctx, dir: roomDir, binary: binary, env: []string{"HOME=" + home, "PATH=/usr/bin:/bin", "SHELL=/bin/sh", "LANG=C.UTF-8", "TEAMX_DELIVERY_KEY=synthetic-model-key", "TEAMX_ADMIN_TOKEN_FILE=" + token}}
			log, e := os.OpenFile(filepath.Join(dir, "serve.log"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if e != nil {
				t.Fatal(e)
			}
			cmd := exec.CommandContext(ctx, binary, "serve", "--config", configPath, "--room", id.RoomID, "--state-dir", roomDir, "--dsh-config", profiles, "--merge-window", "0s")
			cmd.Env = d.env
			cmd.Stderr = log
			cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
			cmd.WaitDelay = 15 * time.Second
			pipe, e := cmd.StdoutPipe()
			if e == nil {
				e = cmd.Start()
			}
			if e != nil {
				t.Fatal(e)
			}
			d.process, d.logFile, d.exited = cmd, log, make(chan error, 1)
			var info struct {
				ServiceInfo
				Endpoint string `json:"endpoint"`
			}
			e = json.NewDecoder(pipe).Decode(&info)
			go func() { d.exited <- cmd.Wait() }()
			defer func() {
				unlock()
				if e := d.stop(); e != nil {
					t.Error(e)
				}
			}()
			if e != nil {
				t.Fatal("readiness", e)
			}
			d.info, d.endpoint = info.ServiceInfo, info.Endpoint
			for {
				e = d.command(nil, "member", "run", "--agent", id.AgentID)
				if e == nil {
					break
				}
				if !strings.Contains(e.Error(), "busy:") {
					t.Fatal(e)
				}
				list, statusErr := d.members()
				if statusErr == nil {
					current, findErr := findMember(list, id.AgentID)
					if findErr == nil && current.Execution.Active {
						break
					}
				}
				select {
				case <-ctx.Done():
					t.Fatal(ctx.Err())
				case <-time.After(20 * time.Millisecond):
				}
			}
			select {
			case <-ready:
			case <-ctx.Done():
				t.Fatal("model barrier", ctx.Err())
			}
			if e = d.command(nil, "send", "--text", "Direction changed: only analyze, do not modify anything. Report UPDATED_SCOPE=42, the result of 17 + 25. This replaces ORIGINAL_SCOPE.", "--id", "supplement"); e != nil {
				t.Fatal(e)
			}
			if mode == "stop" {
				if e = d.command(nil, "member", "pause", "--agent", id.AgentID, "--cancel"); e != nil {
					t.Fatal(e)
				}
			}
			unlock()
			var list serviceMembers
			if mode == "stop" {
				for {
					list, e = d.members()
					if e != nil {
						break
					}
					m, err := findMember(list, id.AgentID)
					if err != nil {
						e = err
						break
					}
					if !m.Execution.Active && m.Execution.Agent.TurnNumber == 1 {
						break
					}
					select {
					case <-ctx.Done():
						t.Fatal(ctx.Err())
					case <-time.After(20 * time.Millisecond):
					}
				}
			} else {
				list, e = d.wait(id.AgentID, 1)
			}
			if e != nil {
				t.Fatal(e)
			}
			member, e := findMember(list, id.AgentID)
			if e != nil {
				t.Fatal(e)
			}
			wantThrough := uint64(2)
			if mode == "stop" {
				wantThrough = 1
			}
			if member.ReadThrough != wantThrough || member.Execution.Agent.TurnNumber != 1 {
				t.Fatal("formal delivery or original turn", member)
			}
			if mode == "stop" && !member.Execution.Paused {
				t.Fatal("user stop lost", member)
			}
			if e = d.stop(); e != nil {
				t.Fatal(e)
			}
			var ref sessionReference
			if e = readSnapshot(filepath.Join(roomDir, "agents", id.MembershipID, "session.json"), &ref, maxPrivateFileBytes); e != nil {
				t.Fatal(e)
			}
			runtimeDir := filepath.Join(roomDir, "agents", id.MembershipID, ref.Directory)
			logged, starts, ends := runningInputSessionEvidence(t, ctx, node, runtimeDir)
			expected := 1
			if mode == "stop" {
				expected = 0
			}
			if logged != expected || starts != 1 || ends != 1 {
				t.Fatal("durable original turn/reminder", logged, starts, ends)
			}
			var diagnostic backendDiagnostic
			if e = readSnapshot(filepath.Join(roomDir, "agents", id.MembershipID, "dsh-turn.json"), &diagnostic, maxPrivateFileBytes); e != nil {
				t.Fatal(e)
			}
			if mode != "stop" && (!strings.Contains(diagnostic.Result.Text, "UPDATED_SCOPE") || !strings.Contains(diagnostic.Result.Text, "42")) {
				t.Fatal("scope not applied", diagnostic.Result.Text)
			}
			for _, tool := range diagnostic.Result.Tools {
				if tool.Status == "pending" || tool.Status == "in_progress" {
					continue
				}
				if tool.Status != "completed" || !strings.HasSuffix(tool.Title, "inbox_read") && !strings.HasSuffix(tool.Title, "inbox_list") {
					t.Fatal("unexpected or failed acceptance tool", tool.Title, tool.Status)
				}
			}
			if diagnostic.Result.ToolsTruncated || list.LatestSeq != 2 {
				t.Fatal("incomplete tool evidence or unexpected public action")
			}
			rows = append(rows, map[string]any{"tools": diagnostic.Result.Tools, "mode": mode, "status": "passed", "model_requests": requests.Load(), "read_through": member.ReadThrough, "teamx_turns": member.Execution.Agent.TurnNumber, "logged_reminders": logged, "dsh_turn_starts": starts, "dsh_turn_ends": ends, "result": diagnostic.Result.Text, "paused": member.Execution.Paused})
		})
	}
	report["rows"] = rows
	report["status"] = "passed"
}
