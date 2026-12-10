//go:build linux && integration

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/platform/notification"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/agent/srt"
	"github.com/go-aie/teamx/internal/execution/command"
	"github.com/go-aie/teamx/internal/platform"
	"github.com/go-aie/teamx/internal/platform/scion"
)

// A real HTTP tools/run with the actual managed wrapper/scn and synthetic gRPC.
// Login/connection verification deliberately retain their operator-native path;
// the admitted tool's own version, whoami and business command must all use SRT.
func TestScionCommandFormalToolRead(t *testing.T) {
	scionCommandFormalToolRead(t, false)
}

func scionCommandFormalToolRead(t *testing.T, budget bool) {
	scionCommandAcceptance(t, budget, false)
}

func scionCommandAcceptance(t *testing.T, budget, workspace bool) {
	manifest := os.Getenv("TEAMX_COMMAND_TEST_CONFIG")
	if manifest == "" {
		t.Skip("set TEAMX_COMMAND_TEST_CONFIG for isolated Linux acceptance")
	}
	config, err := srt.ReadConfig(manifest)
	if err != nil {
		t.Fatal(err)
	}
	helper := os.Getenv("TEAMX_COMMAND_TEST_HELPER")
	bin := os.Getenv("TEAMX_COMMAND_TEST_SCION_BIN")
	fixtureDir := t.TempDir()
	certPath := os.Getenv("TEAMX_COMMAND_TEST_CERT")
	for name, path := range map[string]string{"cert.pem": certPath, "key.pem": os.Getenv("TEAMX_COMMAND_TEST_KEY")} {
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fixtureDir, name), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	fixture := exec.Command(config.Node.Path, "../../scripts/scion_execution_probe/fixture.mjs", fixtureDir, "::1")
	var fixtureErr bytes.Buffer
	fixture.Stderr = &fixtureErr
	if err := fixture.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = fixture.Process.Signal(os.Interrupt); _ = fixture.Wait() }()
	var endpoints map[string]string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		data, e := os.ReadFile(filepath.Join(fixtureDir, "endpoints.json"))
		if e == nil && json.Unmarshal(data, &endpoints) == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if endpoints["http"] == "" {
		t.Fatal("fixture unavailable", fixtureErr.String())
	}
	origin := strings.Replace(endpoints["https"], "localhost", "r1a1.localhost", 1)
	m, room, svc, _, members := cliToolFixture(t, "exit 0")
	m.config.environment = []string{"PATH=/usr/bin:/bin"}
	profile := &platform.CLIProfile{Version: 1, Brand: "scion", Profile: strings.Repeat("c", 32), CLIVersion: scion.CLIVersion, Executable: filepath.Join(bin, "scn")}
	credentialDir := filepath.Join(m.store.dir, "scion-profiles", profile.Profile)
	if err := os.MkdirAll(credentialDir, 0700); err != nil {
		t.Fatal(err)
	}
	data, _ := json.Marshal(map[string]string{origin: "r0-synthetic-token"})
	if err := os.WriteFile(filepath.Join(credentialDir, "credentials.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	m.toolCatalog = append(m.toolCatalog, scion.Definition(profile.Executable))
	// Controlled operator bootstrap with the fixture CA. The product's
	// login/discover path remains native and is outside this tool-only unit.
	provider := m.connectionProviders["scion"]
	provider.VerifyProfile = func(ctx context.Context, origin string, p platform.CLIProfile) platform.Validation {
		credential := filepath.Join(credentialDir, "credentials.json")
		return scion.VerifyWithRun(ctx, origin, p, credential, scion.Definition(profile.Executable), func(ctx context.Context, args ...string) ([]byte, error) {
			cmd := exec.CommandContext(ctx, profile.Executable, args...)
			cmd.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + fixtureDir, "SCION_TLS_CA_FILE=" + certPath}
			values := scion.Values(origin, credential)
			for key, field := range scion.Definition(profile.Executable).Environment {
				cmd.Env = append(cmd.Env, key+"="+values[field])
			}
			var diagnostic bytes.Buffer
			cmd.Stderr = &diagnostic
			out, err := cmd.Output()
			if err != nil {
				t.Logf("synthetic bootstrap %v failed: %v stderr=%s stdout=%s", args, err, diagnostic.String(), string(out))
			}
			return out, err
		})
	}
	m.connectionProviders["scion"] = provider
	c := platformTestSave(t, m, managedPlatformRequest{ServiceEpoch: m.epoch, Caller: humanCaller, ID: strings.Repeat("d", 32), Name: "Scion", Provider: "scion", URL: origin, CLIProfile: profile})
	c = verifyScion(t, m, c)
	bindCLITool(t, m, room.RoomIdentity, members[0], c, "scion", 0)
	root := filepath.Join(m.store.dir, "platform-tmp")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	config.PrivateRoots = append(config.PrivateRoots, m.store.dir)
	config.Endpoints = append(config.Endpoints, origin)
	factory := srt.New(config)
	if err := factory.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	actual := factory.Commands("owner", "space", root, helper)
	var mu sync.Mutex
	var commands [][]string
	m.config.commandExecution = func(ctx context.Context, r command.Request) command.Result {
		mu.Lock()
		commands = append(commands, append([]string(nil), r.Args...))
		mu.Unlock()
		var out, diagnostic bytes.Buffer
		if r.Stdout != nil {
			r.Stdout = io.MultiWriter(r.Stdout, &out)
		}
		if r.Stderr != nil {
			r.Stderr = io.MultiWriter(r.Stderr, &diagnostic)
		}
		result := actual(ctx, r)
		if workspace || result.Failure != "" || result.ExitCode != 0 {
			t.Logf("synthetic command %v: %+v stdout=%s stderr=%s", r.Args, result, out.String(), diagnostic.String())
		}
		return result
	}
	m.config.hostTools.restricted = true
	m.config.platformTempRoot, m.config.platformBinDir = root, bin
	m.config.environment = []string{"PATH=/usr/bin:/bin", "TEAMX_SCION_TLS_CA_FILE=" + certPath, "MODEL_API_KEY=synthetic", "SCION_TOKEN=synthetic", "SCION_PROXY=off", "NO_PROXY=*"}
	m.toolCatalog = nil
	server := httptest.NewServer(m)
	defer server.Close()
	if workspace {
		m.factory = controlledActivationFactory(nil, nil)
		m.config.endpoint, m.config.cliPath = server.URL, helper
		// The controlled activation still checks its host model environment.
		// Commands must filter this synthetic key along with every model secret.
		saved, _ := readManagedRoom(t, m, room)
		m.config.environment = append(m.config.environment, saved.Runtime.Model.APIKeyEnv+"=offline-test-only")
		m.config.workspaceCommands = func(path string) command.Run {
			run := factory.WorkspaceCommands("owner", "space", root, helper, path)
			return func(ctx context.Context, r command.Request) command.Result {
				start := time.Now()
				result := run(ctx, r)
				t.Logf("R21 member command args=%v elapsed_ms=%d result=%+v", r.Args, time.Since(start).Milliseconds(), result)
				return result
			}
		}
		scionWorkspaceSRTWorkflow(t, m, room, c, fixtureDir)
		return
	}
	if budget {
		scionCommandBudget(t, m, room, svc, c, members[0], server.URL, root, fixtureDir, actual)
		return
	}
	var stdout, stderr bytes.Buffer
	cli := exec.CommandContext(t.Context(), helper, "tools", "run", c.ToolEntryID, "--json", "repo", "ls")
	cli.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + fixtureDir}
	bound := cliToolEnv(server.URL, svc, members[0])
	for _, key := range []string{"TEAMX_ENDPOINT", "TEAMX_ROOM_ID", "TEAMX_ROOM_INSTANCE", "TEAMX_SERVICE_EPOCH", "TEAMX_AGENT_ID", "TEAMX_MEMBERSHIP_ID"} {
		cli.Env = append(cli.Env, key+"="+bound(key))
	}
	cli.Stdout, cli.Stderr = &stdout, &stderr
	if err := cli.Run(); err != nil || !strings.Contains(stdout.String(), "scion.cli.repos/v1") {
		t.Fatal(err, stdout.String(), stderr.String())
	}
	mu.Lock()
	observed := append([][]string(nil), commands...)
	mu.Unlock()
	if len(observed) != 3 || strings.Join(observed[0], " ") != "--version" || strings.Join(observed[1], " ") != "--json whoami "+origin || strings.Join(observed[2], " ") != "--json repo ls" {
		t.Fatal(observed)
	}
	if m.platformCalls.Len() != 0 {
		t.Fatal("tool Call released before settlement or leaked")
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 0 {
		t.Fatal("private materials retained after settled read", entries, err)
	}
	// R1a.2: actual SRT behind the public account HTTP entry and controlled
	// notification/service-private consumers, using the same wrapper and account.
	id := MemberIdentity{RoomIdentity: room.RoomIdentity, AgentID: members[0].AgentID, MembershipID: members[0].MembershipID}
	t.Run("account-http", func(t *testing.T) {
		response := managerHTTP(m, "/v1/platform/scion/repositories", scionRepositoriesRequest{ServiceEpoch: m.epoch, RoomIdentity: room.RoomIdentity, Caller: humanCaller, PlatformID: c.ID, PlatformVersion: c.Version, Target: platformMemberTarget(id)})
		if response.Code != 200 {
			t.Fatal(response.Code, response.Body.String())
		}
	})
	m.mu.Lock()
	account, _, err := m.resolvePlatformAccountLocked(room.RoomIdentity, c.ID, "scion")
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	t.Run("notification", func(t *testing.T) {
		data, err := m.executeNotificationAccount(t.Context(), notificationAccessForAccount(notification.Key{Owner: room.RoomIdentity, Source: scion.WorkitemsSourceID}, platformMemberTarget(id), account), "--json", "--repo", "fixture/repo", "review", "ls")
		if err != nil || !strings.Contains(string(data), "scion.cli.reviews/v1") {
			t.Fatal(err, string(data))
		}
	})
	t.Run("prepared-rest", func(t *testing.T) {
		m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Scheme+"://"+r.URL.Host != origin || r.Method != "GET" || r.Header.Get("Authorization") != "Bearer r0-synthetic-token" {
				t.Error("REST target or account changed")
			}
			name := "rest-list"
			if strings.HasSuffix(r.URL.Path, "/1") {
				name = "rest-show"
			}
			data, err := os.ReadFile("../platform/scion/testdata/tasks/" + name + ".json")
			if err != nil {
				return nil, err
			}
			return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(data))}, nil
		})
		binding := scionConsumerTaskBinding(t, m, collaborationCreateRequest{collaborationSelection: collaborationSelection{Source: room.RoomIdentity, Root: taskapi.TaskRef{Provider: "scion", Instance: origin, Scope: "fixture/repo", NativeID: "1"}, PlatformID: c.ID}})
		if _, err := binding.ReadScope(t.Context(), taskapi.Scope{Root: binding.definition.Root, Limit: 2}); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("identity", func(t *testing.T) {
		result := provider.Runtime.VerifyIdentity(t.Context(), m.platformExecutionEnvironment(), origin, *profile)
		if result.Status != "valid" {
			t.Fatal(result)
		}
	})
	mu.Lock()
	observed = append([][]string(nil), commands...)
	mu.Unlock()
	// Tool, account and notification each run three commands; REST does two
	// preparations of two commands; identity does two. No CLI replaces Go REST.
	if len(observed) != 15 {
		t.Fatal("consumer command inventory", observed)
	}
	for _, start := range []int{0, 3, 6, 9, 11, 13} {
		if strings.Join(observed[start], " ") != "--version" || strings.Join(observed[start+1], " ") != "--json whoami "+origin {
			t.Fatal("verification bypassed shared backend", observed)
		}
	}
	entries, err = os.ReadDir(root)
	if err != nil || len(entries) != 0 || m.platformCalls.Len() != 0 {
		t.Fatal("consumer resources retained", entries, err)
	}

	t.Log("formal tools/run: wrapper version + whoami + repo ls entered SRT; native wrapper checks retained; Call and credentials settled")
}
