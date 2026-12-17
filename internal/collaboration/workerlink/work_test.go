package workerlink

import (
	"context"
	"crypto/rand"
	"errors"
	"testing"

	"github.com/go-aie/teamx/agent"
)

func TestDeviceRejectsDuplicateAndExcessTurns(t *testing.T) {
	jobs := make(activeJobs)
	defer jobs.stop()
	c := Connector{Hello: Hello{MaxWorkers: 2}, Execute: func(context.Context, Job, Send) (agent.TurnResult, error) { return agent.TurnResult{}, nil }}
	a, b, d := Turn{ID: rand.Text(), Assignment: "first"}, Turn{ID: rand.Text(), Assignment: "second"}, Turn{ID: rand.Text(), Assignment: "third"}
	for _, turns := range [][]Turn{{a, a}, {a, {ID: b.ID, Assignment: a.Assignment}}, {a, b, d}} {
		if err := jobs.update(t.Context(), &c, turns); !errors.Is(err, ErrProtocol) || len(jobs) != 0 {
			t.Fatal("invalid claims started", err)
		}
	}
}

func TestWorkerOrigin(t *testing.T) {
	for _, origin := range []string{"https://teamx.example", "https://teamx.example:8080", "http://127.0.0.1:8088", "http://[::1]:8088"} {
		if !ValidOrigin(origin) {
			t.Fatal("rejected", origin)
		}
	}
	for _, origin := range []string{"http://localhost:8088", "http://192.168.1.5", "http://127.0.0.1.example", "http://0.0.0.0", "http://127.0.0.1@external", "https://teamx.example/", "https://teamx.example?q", "https://teamx.example#fragment", "https://teamx.example;id"} {
		if ValidOrigin(origin) {
			t.Fatal("accepted", origin)
		}
	}
}

func TestWorkerRepositoryRestriction(t *testing.T) {
	s := Scope{Account: "owner", Space: "private", Execution: true, Repository: "a"}
	if !s.AllowsRepository("a") || s.AllowsRepository("b") {
		t.Fatal("fixed grant must remain restricted to its original repository")
	}
	s.PerCollaboration = true
	if s.Valid() {
		t.Fatal("ambiguous grant")
	}
	s.Repository, s.PerCollaboration = "", false
	if s.Valid() {
		t.Fatal("missing repository must not implicitly expand an existing grant")
	}
}
