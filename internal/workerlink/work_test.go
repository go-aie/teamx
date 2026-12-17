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
