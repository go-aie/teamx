package room

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/execution/command"
)

func TestScionMemberToolUsesDeploymentCA(t *testing.T) {
	t.Setenv("SCION_TLS_CA_FILE", "/agent/unselected.pem")
	m, room, svc, account, members, _ := scionRoomFixture(t)
	program := account.CLIProfile.Executable
	script, err := os.ReadFile(program)
	if err != nil {
		t.Fatal(err)
	}
	script = []byte(strings.Replace(string(script), "assert 'SCION_TOKEN' not in os.environ", "assert 'SCION_TOKEN' not in os.environ\nassert os.environ['SCION_TLS_CA_FILE']=='/deployment/selected.pem'\nassert os.environ['TEAMX_SCION_ISOLATED']=='1'", 1))
	if err = os.WriteFile(program, script, 0700); err != nil {
		t.Fatal(err)
	}
	m.config.environment = []string{"PATH=" + os.Getenv("PATH"), "TEAMX_SCION_BIN=" + program, "TEAMX_SCION_TLS_CA_FILE=/deployment/selected.pem"}
	// Consume the production catalog declaration, not the native profile helper
	// used by older fixtures: the regression was a divergent member declaration.
	for _, definition := range m.platformCatalog.Tools(func(string, string) string { return program }) {
		if definition.Provider == "scion" {
			m.toolCatalog[len(m.toolCatalog)-1].Environment = definition.Environment
		}
	}
	account = verifyScion(t, m, account)
	bindCLITool(t, m, room.RoomIdentity, members[0], account, "scion", 0)
	req := toolsRequest{ServiceInfo: svc.info, Caller: agentCaller(members[0].AgentID, members[0].MembershipID), Tool: account.ToolEntryID, Args: []string{"--json", "branch", "ls"}}
	m.mu.Lock()
	p, call, ctx, err := m.prepareToolLocked(t.Context(), req)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	defer m.finishPlatformCall(call)
	var output, diagnostic bytes.Buffer
	p.Output, p.Error = &output, &diagnostic
	if code := p.Run(ctx, req.Args); code != 23 || output.String() != "native-result\n" {
		t.Fatal(code, output.String(), diagnostic.String())
	}
}

// Explicit synthetic backend for existing account/Space component fixtures.
// It is not isolation evidence; the opt-in Linux tests use the actual SRT.
func scionFixtureCommand(ctx context.Context, r command.Request) command.Result {
	cmd := exec.CommandContext(ctx, r.Executable, r.Args...)
	cmd.Dir, cmd.Env, cmd.Stdin, cmd.Stdout, cmd.Stderr = r.Directory, r.Environment, r.Stdin, r.Stdout, r.Stderr
	err := cmd.Run()
	result := command.Result{ExitCode: 0, Settled: true}
	if err != nil {
		if cmd.ProcessState != nil {
			result.ExitCode = cmd.ProcessState.ExitCode()
		} else {
			result.ExitCode, result.Failure = -1, "fixture_start"
		}
	}
	return result
}

func TestScionRestrictedToolRequiresExplicitExecution(t *testing.T) {
	m, room, svc, c, members, _ := scionRoomFixture(t)
	c = verifyScion(t, m, c)
	bindCLITool(t, m, room.RoomIdentity, members[0], c, "scion", 0)
	m.config.hostTools.restricted = true
	m.config.platformTempRoot, _ = filepath.EvalSymlinks(t.TempDir())
	if err := os.Chmod(m.config.platformTempRoot, 0700); err != nil {
		t.Fatal(err)
	}
	m.config.environment = []string{"PATH=/usr/bin:/bin", "TEAMX_SCION_BIN=" + c.CLIProfile.Executable}
	req := toolsRequest{ServiceInfo: svc.info, Caller: agentCaller(members[0].AgentID, members[0].MembershipID), Tool: c.ToolEntryID, Args: []string{"--json", "repo", "ls"}}
	m.mu.Lock()
	_, _, _, err := m.prepareToolLocked(t.Context(), req)
	m.mu.Unlock()
	if err == nil || m.platformCalls.Len() != 0 {
		t.Fatal("missing isolation silently admitted native execution", err)
	}
	// An explicitly selected backend reaches preparation. It is not selected
	// merely because the executable is managed or the service runs on Linux.
	var calls [][]string
	m.config.commandExecution = func(ctx context.Context, r command.Request) command.Result {
		if filepath.Dir(r.Directory) != m.config.platformTempRoot {
			t.Error("verification left Space temporary root", r.Directory)
		}
		calls = append(calls, append([]string(nil), r.Args...))
		return scionFixtureCommand(ctx, r)
	}
	m.mu.Lock()
	p, call, ctx, err := m.prepareToolLocked(t.Context(), req)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	defer m.finishPlatformCall(call)
	var output, diagnostic bytes.Buffer
	p.Output, p.Error = &output, &diagnostic
	if code := p.Run(ctx, req.Args); code != 23 || len(calls) != 3 {
		t.Fatal(code, calls, diagnostic.String())
	}
	m.config.commandExecution = func(context.Context, command.Request) command.Result {
		return command.Result{ExitCode: -1, Failure: "sandbox_supervision", Settled: true}
	}
	m.mu.Lock()
	failed, failureCall, failureCtx, err := m.prepareToolLocked(t.Context(), req)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	defer m.finishPlatformCall(failureCall)
	output.Reset()
	diagnostic.Reset()
	failed.Output, failed.Error = &output, &diagnostic
	if code := failed.Run(failureCtx, req.Args); code != 125 || !strings.Contains(diagnostic.String(), "isolation failed during preparation") {
		t.Fatal("isolation was converted to credential rejection", code, diagnostic.String())
	}
}

func TestScionIsolatedCallRetainsCredentialsUntilSettlement(t *testing.T) {
	m, room, svc, c, members, _ := scionRoomFixture(t)
	c = verifyScion(t, m, c)
	bindCLITool(t, m, room.RoomIdentity, members[0], c, "scion", 0)
	m.config.hostTools.restricted = true
	m.config.platformTempRoot, _ = filepath.EvalSymlinks(t.TempDir())
	if err := os.Chmod(m.config.platformTempRoot, 0700); err != nil {
		t.Fatal(err)
	}
	m.config.environment = []string{"PATH=/usr/bin:/bin", "TEAMX_SCION_BIN=" + c.CLIProfile.Executable}
	started, cancelled, release := make(chan string, 1), make(chan struct{}), make(chan struct{})
	defer close(release)
	m.config.commandExecution = func(ctx context.Context, r command.Request) command.Result {
		if len(r.Args) > 0 && (r.Args[0] == "--version" || len(r.Args) > 1 && r.Args[1] == "whoami") {
			return scionFixtureCommand(ctx, r)
		}
		for _, item := range r.Environment {
			if path, ok := strings.CutPrefix(item, "SCION_CREDENTIALS_FILE="); ok {
				started <- path
			}
		}
		<-ctx.Done()
		close(cancelled)
		<-release
		return command.Result{ExitCode: -1, Signal: "15", Settled: true}
	}
	req := toolsRequest{ServiceInfo: svc.info, Caller: agentCaller(members[0].AgentID, members[0].MembershipID), Tool: c.ToolEntryID, Args: []string{"--json", "repo", "ls"}}
	m.mu.Lock()
	p, call, ctx, err := m.prepareToolLocked(t.Context(), req)
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	var output, diagnostic bytes.Buffer
	p.Output, p.Error = &output, &diagnostic
	done := make(chan int, 1)
	go func() { code := p.Run(ctx, req.Args); m.finishPlatformCall(call); done <- code }()
	var private string
	select {
	case private = <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("backend did not start")
	}
	call.Cancel()
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("backend was not cancelled")
	}
	if _, err := os.Stat(private); err != nil {
		t.Fatal("credentials removed before settlement", err)
	}
	m.mu.Lock()
	active := m.platformCalls.Len()
	m.mu.Unlock()
	if active != 1 {
		t.Fatal("Call finished before settlement", active)
	}
	select {
	case <-done:
		t.Fatal("execution returned without settlement")
	default:
	}
	// Send once and let the deferred close cover assertion failures.
	release <- struct{}{}
	select {
	case code := <-done:
		if code != 130 {
			t.Fatal(code, diagnostic.String())
		}
	case <-time.After(time.Second):
		t.Fatal("settled execution retained")
	}
	if _, err := os.Stat(private); !os.IsNotExist(err) {
		t.Fatal("settled private copy retained", err)
	}
}

// Select a synthetic backend through the same Space assembly used by SRT.
func scionConsumerIsolation(t *testing.T, m *roomManager, executable string) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	m.config.hostTools.restricted = true
	m.config.platformTempRoot = root
	m.config.environment = []string{"PATH=" + os.Getenv("PATH"), "TEAMX_SCION_BIN=" + executable}
	m.config.commandExecution = func(ctx context.Context, r command.Request) command.Result {
		if filepath.Dir(r.Directory) != root {
			t.Error("command escaped Space temporary root", r.Directory)
		}
		for _, entry := range r.Environment {
			if value, ok := strings.CutPrefix(entry, "SCION_CREDENTIALS_FILE="); ok {
				if filepath.Dir(filepath.Dir(value)) != root {
					t.Error("credential escaped Space temporary root", value)
				}
			}
		}
		return scionFixtureCommand(ctx, r)
	}
}
