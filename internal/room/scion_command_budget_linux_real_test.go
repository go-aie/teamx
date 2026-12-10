//go:build linux && integration

package room

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/app/platforms"
	"github.com/go-aie/teamx/internal/execution/command"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/go-aie/teamx/internal/platform/scion"
)

// Explicitly selected, bounded measurements against synthetic services. A first
// sample does not imply that the host's filesystem/page caches have been dropped.
func TestScionCommandBudget(t *testing.T) {
	scionCommandFormalToolRead(t, true)
}

type scionBudgetCommand struct {
	Kind      string  `json:"kind"`
	ElapsedMS float64 `json:"elapsed_ms"`
	Settled   bool    `json:"settled"`
}

func scionCommandBudget(t *testing.T, m *roomManager, room roomSummary, svc *service, c managedPlatform, member MemberState, endpoint, root, fixtureDir string, actual command.Run) {
	t.Helper()
	var mu sync.Mutex
	var events []scionBudgetCommand
	m.config.commandExecution = func(ctx context.Context, r command.Request) command.Result {
		kind := "business"
		if len(r.Args) == 1 && r.Args[0] == "--version" {
			kind = "version"
		} else if len(r.Args) > 1 && r.Args[1] == "whoami" {
			kind = "whoami"
		}
		start := time.Now()
		result := actual(ctx, r)
		mu.Lock()
		events = append(events, scionBudgetCommand{kind, float64(time.Since(start).Microseconds()) / 1000, result.Settled})
		mu.Unlock()
		if result.Failure != "" || result.ExitCode != 0 || !result.Settled {
			t.Errorf("budget command %s failed: %+v", kind, result)
		}
		return result
	}
	id := MemberIdentity{RoomIdentity: room.RoomIdentity, AgentID: member.AgentID, MembershipID: member.MembershipID}
	m.mu.Lock()
	account, _, err := m.resolvePlatformAccountLocked(room.RoomIdentity, c.ID, "scion")
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	// REST remains in Go. Only its version/whoami preparation enters SRT.
	m.platformHTTP = workspaceHTTPFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme+"://"+r.URL.Host != c.URL || r.Method != "GET" || r.Header.Get("Authorization") != "Bearer r0-synthetic-token" {
			return nil, fmt.Errorf("REST target or account changed")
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
	binding := scionConsumerTaskBinding(t, m, collaborationCreateRequest{collaborationSelection: collaborationSelection{
		Source: room.RoomIdentity, Root: taskapi.TaskRef{Provider: "scion", Instance: c.URL, Scope: "fixture/repo", NativeID: "1"}, PlatformID: c.ID,
	}})
	toolRead := func(ctx context.Context) error {
		cli := exec.CommandContext(ctx, os.Getenv("TEAMX_COMMAND_TEST_HELPER"), "tools", "run", c.ToolEntryID, "--json", "repo", "ls")
		cli.Env = []string{"PATH=/usr/bin:/bin", "HOME=" + fixtureDir}
		bound := cliToolEnv(endpoint, svc, member)
		for _, key := range []string{"TEAMX_ENDPOINT", "TEAMX_ROOM_ID", "TEAMX_ROOM_INSTANCE", "TEAMX_SERVICE_EPOCH", "TEAMX_AGENT_ID", "TEAMX_MEMBERSHIP_ID"} {
			cli.Env = append(cli.Env, key+"="+bound(key))
		}
		out, err := cli.CombinedOutput()
		if err != nil || !bytes.Contains(out, []byte("scion.cli.repos/v1")) {
			return fmt.Errorf("formal CLI: %v %s", err, out)
		}
		return nil
	}
	accountRead := func(context.Context) error {
		response := managerHTTP(m, "/v1/platform/scion/repositories", scionRepositoriesRequest{ServiceEpoch: m.epoch, RoomIdentity: room.RoomIdentity, Caller: humanCaller, PlatformID: c.ID, PlatformVersion: c.Version, Target: platformMemberTarget(id)})
		if response.Code != 200 {
			return fmt.Errorf("account HTTP: %d %s", response.Code, response.Body.String())
		}
		return nil
	}
	notificationRead := func(ctx context.Context) error {
		data, err := m.executeNotificationAccount(ctx, notificationAccessForAccount(notification.Key{Owner: room.RoomIdentity, Source: scion.WorkitemsSourceID}, platformMemberTarget(id), account), "--json", "--repo", "fixture/repo", "review", "ls")
		if err != nil || !bytes.Contains(data, []byte("scion.cli.reviews/v1")) {
			return fmt.Errorf("notification: %v %s", err, data)
		}
		return nil
	}
	serviceRead := func(ctx context.Context) error {
		_, err := binding.ReadScope(ctx, taskapi.Scope{Root: binding.definition.Root, Limit: 2})
		return err
	}
	// Exercise the service-private account Call/Execute without fabricating a
	// live claim or enabling workers. Adapter-specific mutations are covered by
	// TestScionIsolatedPrivateConsumersAndConcurrentRenewal.
	serviceCLI := func(ctx context.Context) error {
		return binding.call(ctx, func(ctx context.Context, a platforms.SelectionAccess) error {
			data, err := a.Execute(ctx, "--json", "repo", "ls")
			if err != nil || !bytes.Contains(data, []byte("scion.cli.repos/v1")) {
				return fmt.Errorf("service CLI: %v %s", err, data)
			}
			return nil
		})
	}
	identity := func(ctx context.Context) error {
		v := m.connectionProviders["scion"].Runtime.VerifyIdentity(ctx, m.platformExecutionEnvironment(), c.URL, *account.CLIProfile)
		if v.Status != "valid" {
			return fmt.Errorf("identity: %s %s", v.Status, v.ErrorCode)
		}
		return nil
	}
	settled := func() {
		t.Helper()
		m.mu.Lock()
		active := m.platformCalls.Len()
		m.mu.Unlock()
		entries, err := os.ReadDir(root)
		if err != nil || len(entries) != 0 || active != 0 {
			t.Fatal("resources not settled", active, entries, err)
		}
	}
	report := func(v any) {
		t.Helper()
		data, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		t.Log("R1B " + string(data))
	}
	type sample struct {
		Path         string               `json:"path"`
		Sample       int                  `json:"sample"`
		ElapsedMS    float64              `json:"elapsed_ms"`
		VerifyMS     float64              `json:"verify_ms"`
		BusinessMS   float64              `json:"business_ms"`
		Preparations int                  `json:"preparations"`
		Commands     []scionBudgetCommand `json:"commands"`
	}
	for _, path := range []struct {
		name         string
		run          func(context.Context) error
		preparations int
		businesses   int
	}{
		{"tool-cli", toolRead, 1, 1}, {"account-http", accountRead, 1, 1},
		{"notification", notificationRead, 1, 1}, {"service-cli", serviceCLI, 1, 1},
		{"service-rest", serviceRead, 2, 0}, {"identity", identity, 1, 0},
	} {
		for n := 0; n < 6; n++ {
			mu.Lock()
			events = nil
			mu.Unlock()
			start := time.Now()
			ctx, cancel := context.WithTimeout(t.Context(), scion.TaskQueryTimeout)
			err := path.run(ctx)
			cancel()
			elapsed := time.Since(start)
			if err != nil || elapsed >= scion.TaskQueryTimeout {
				t.Fatalf("%s sample %d exceeded current query budget: %v %v", path.name, n, elapsed, err)
			}
			mu.Lock()
			observed := append([]scionBudgetCommand(nil), events...)
			mu.Unlock()
			s := sample{Path: path.name, Sample: n, ElapsedMS: float64(elapsed.Microseconds()) / 1000, Preparations: path.preparations, Commands: observed}
			versions, identities, businesses := 0, 0, 0
			var verification float64
			for _, event := range observed {
				switch event.Kind {
				case "version":
					versions++
					verification = event.ElapsedMS
					s.VerifyMS += event.ElapsedMS
				case "whoami":
					identities++
					verification += event.ElapsedMS
					s.VerifyMS += event.ElapsedMS
					if verification >= 8000 {
						t.Fatal("verification exceeded unchanged 8s budget", verification)
					}
				default:
					businesses++
					s.BusinessMS += event.ElapsedMS
				}
			}
			if versions != path.preparations || identities != path.preparations || businesses != path.businesses {
				t.Fatal("per-call verification changed", path.name, observed)
			}
			settled()
			report(s)
		}
	}
	// Isolate the fixed SRT launch/settlement floor with a protected /usr/bin/true
	// copy in this disposable release. Every measurement includes cleanup.
	private, err := os.MkdirTemp(root, "budget-")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(private, 0700); err != nil {
		t.Fatal(err)
	}
	for n := 0; n < 6; n++ {
		start := time.Now()
		result := actual(t.Context(), command.Request{Executable: filepath.Join(os.Getenv("TEAMX_COMMAND_TEST_SCION_BIN"), "r1b-true"), Directory: private, ReadPaths: []string{private}, WritePaths: []string{private}, Stdout: io.Discard, Stderr: io.Discard})
		if result.Failure != "" || result.ExitCode != 0 || !result.Settled {
			t.Fatal("SRT floor", result)
		}
		report(map[string]any{"path": "srt-floor", "sample": n, "elapsed_ms": float64(time.Since(start).Microseconds()) / 1000})
	}
	if err := os.RemoveAll(private); err != nil {
		t.Fatal(err)
	}
	// The fixture delays only ListReviews. Wait until the slow business request
	// has reached it, then run three independent consumers with a bound of four.
	if err := os.WriteFile(filepath.Join(fixtureDir, "delay-reviews-ms"), []byte("7000"), 0600); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(filepath.Join(fixtureDir, "requests.json"))
	if err != nil {
		t.Fatal(err)
	}
	var requests []map[string]any
	if err := json.Unmarshal(before, &requests); err != nil {
		t.Fatal(err)
	}
	previous := len(requests)
	slowDone := make(chan error, 1)
	go func() { slowDone <- notificationRead(t.Context()) }()
	deadline := time.Now().Add(8 * time.Second)
	ready := false
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(filepath.Join(fixtureDir, "requests.json"))
		if err == nil && json.Unmarshal(data, &requests) == nil && len(requests) > previous {
			for _, request := range requests[previous:] {
				ready = ready || request["method"] == "ListReviews"
			}
		}
		if ready {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !ready {
		t.Fatal("slow notification never reached fixture")
	}
	type concurrentResult struct {
		Path      string  `json:"path"`
		ElapsedMS float64 `json:"elapsed_ms"`
		Err       error   `json:"-"`
	}
	done := make(chan concurrentResult, 3)
	for name, run := range map[string]func(context.Context) error{"tool": toolRead, "account": accountRead, "service-rest": serviceRead} {
		go func() {
			start := time.Now()
			ctx, cancel := context.WithTimeout(t.Context(), scion.TaskQueryTimeout)
			defer cancel()
			err := run(ctx)
			done <- concurrentResult{name, float64(time.Since(start).Microseconds()) / 1000, err}
		}()
	}
	for range 3 {
		result := <-done
		if result.Err != nil || result.ElapsedMS >= float64(scion.TaskQueryTimeout.Milliseconds()) {
			t.Error("bounded concurrent consumer failed", result)
		}
		report(map[string]any{"path": "concurrent-" + result.Path, "elapsed_ms": result.ElapsedMS, "parallel_limit": 4})
	}
	select {
	case err := <-slowDone:
		t.Fatal("slow business settled before independent consumers", err)
	default:
	}
	if err := <-slowDone; err != nil {
		t.Fatal(err)
	}
	settled()
}
