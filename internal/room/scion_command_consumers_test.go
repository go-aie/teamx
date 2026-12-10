package room

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/app/collaboration"
	"github.com/go-aie/teamx/internal/app/collaboration/taskapi"
	"github.com/go-aie/teamx/internal/execution/command"
)

// Controlled service-private consumer, without opening collaboration admission
// or constructing a worker/claim on any real provider.
func scionConsumerTaskBinding(t *testing.T, m *roomManager, req collaborationCreateRequest) *collaborationTaskBinding {
	t.Helper()
	m.mu.Lock()
	account, _, err := m.resolvePlatformAccountLocked(req.Source, req.PlatformID, "scion")
	m.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	source, ok := m.platformCatalog.TaskSource("scion")
	if !ok {
		t.Fatal("Scion task source missing")
	}
	return &collaborationTaskBinding{m: m, account: account, source: source,
		definition: collaboration.Definition{Lead: MemberIdentity{RoomIdentity: req.Source}, Root: req.Root, PlatformID: req.PlatformID},
		private:    collaborationPrivateClaims{m: m, owner: req.Source, assignment: "consumer"}}
}

func TestScionIsolatedPrivateConsumersAndConcurrentRenewal(t *testing.T) {
	m, req, dir := collaborationMembersFixture(t)
	scionConsumerIsolation(t, m, filepath.Join(dir, "scn"))
	binding := scionConsumerTaskBinding(t, m, req)
	task := req.Root
	task.NativeID = "2"
	native := m.config.commandExecution
	var mu sync.Mutex
	var commands []string
	slow, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	m.config.commandExecution = func(ctx context.Context, r command.Request) command.Result {
		mu.Lock()
		commands = append(commands, strings.Join(r.Args, " "))
		mu.Unlock()
		if len(r.Args) < 4 || r.Args[1] != "--repo" {
			return native(ctx, r)
		}
		args := r.Args[3:]
		var data []byte
		var err error
		switch args[0] {
		case "issue":
			name := args[1]
			if len(args) > 2 && args[1] == "claim" {
				switch args[2] {
				case "heartbeat", "complete", "release", "submit", "resume", "release-submission":
					name = args[2]
				}
			}
			data, err = os.ReadFile("../platform/scion/testdata/tasks/" + name + ".json")
		case "rev-parse":
			if args[1] == "c1bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" {
				close(slow)
				select {
				case <-release:
				case <-ctx.Done():
				}
			}
			data = fmt.Appendf(nil, `{"schema":"scion.cli.rev-parse/v1","id":%q}`, args[1])
		case "branch":
			data = []byte(`{"schema":"scion.cli.branches/v1","repo":"fixture/repo","branches":[{"name":"task","changeset":"c1aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"}]}`)
		case "review":
			data = []byte(`{"schema":"scion.cli.review/v1","repo":"fixture/repo","head":"c1aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa","number":3,"revision":1,"state":"open"}`)
		default:
			t.Error("unexpected service command", r.Args)
		}
		if err != nil {
			t.Error(err)
			return command.Result{ExitCode: -1, Failure: "fixture", Settled: true}
		}
		_, err = r.Stdout.Write(data)
		if err != nil {
			t.Error(err)
		}
		return command.Result{ExitCode: 0, Settled: true}
	}
	claim, err := binding.Acquire(t.Context(), taskapi.AcquireRequest{Task: task, RequestID: "claim", AgentLabel: "worker"})
	if err != nil {
		t.Fatal(err)
	}
	slowDone := make(chan error, 1)
	go func() {
		slowDone <- binding.VerifyVersion(t.Context(), task, "c1bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb")
	}()
	select {
	case <-slow:
	case err := <-slowDone:
		t.Fatal("slow verification failed", err)
	case <-time.After(5 * time.Second):
		t.Fatal("slow verification did not start")
	}
	renewDone := make(chan error, 1)
	go func() {
		_, err := binding.Renew(t.Context(), taskapi.RenewRequest{Task: task, ClaimRef: claim.ClaimRef})
		renewDone <- err
	}()
	select {
	case err := <-renewDone:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("slow business blocked independent renewal")
	}
	select {
	case err := <-slowDone:
		t.Fatal("slow business unexpectedly settled", err)
	default:
	}
	release <- struct{}{}
	if err := <-slowDone; err != nil {
		t.Fatal(err)
	}
	for _, action := range []taskapi.Action{taskapi.Complete, taskapi.Release, taskapi.Submit, taskapi.Resume, taskapi.ReleaseSubmission} {
		review := ""
		if action == taskapi.Submit {
			review = "3"
		}
		if _, err := binding.Transition(t.Context(), taskapi.TransitionRequest{Task: task, ClaimRef: claim.ClaimRef, RequestID: "transition", Action: action, ReviewID: review}); err != nil {
			t.Fatal(action, err)
		}
	}
	if _, err := binding.VerifyDelivery(t.Context(), task, taskapi.Delivery{Base: "c1aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Commit: "c1aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Branch: "task", ReviewID: "3"}); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	versions, identities, businesses := 0, 0, 0
	for _, cmd := range commands {
		switch {
		case cmd == "--version":
			versions++
		case strings.HasPrefix(cmd, "--json whoami "):
			identities++
		default:
			businesses++
		}
	}
	if versions != businesses || identities != businesses || businesses != 12 {
		t.Fatal("private consumers skipped same-backend verification", versions, identities, businesses, commands)
	}
	m.mu.Lock()
	active := m.platformCalls.Len()
	m.mu.Unlock()
	if active != 0 {
		t.Fatal("service Call leaked", active)
	}
	entries, err := os.ReadDir(m.config.platformTempRoot)
	if err != nil || len(entries) != 0 {
		t.Fatal("service credentials retained", entries, err)
	}
}
