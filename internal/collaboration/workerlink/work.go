package workerlink

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/go-aie/teamx/agent"
)

var ErrUnsettled = errors.New("original worker process settlement unknown")

const Execute = "codex-turn/v1"

// TurnTimeout bounds one remote Codex turn, including model and tool calls.
const TurnTimeout = time.Hour

type Job struct {
	ID, Assignment, Instructions, Call, Body, Parent string
	Binding                                          agent.ExecutionBinding
	Prompt                                           []agent.ContentBlock
	More, Resume                                     bool
}
type Event struct {
	Revision            uint64
	Operation, ID, Kind string
	Call, Body          string
	Args                []string
	Input               string
	Delta               *Delta
	Checked, Output     string
	Exit                int
	Result              agent.TurnResult
	Failure             string
}
type Reply struct {
	Revision        uint64
	Job             *Job
	Source          Tree
	Output, Failure string
}
type Send func(context.Context, Event) (Reply, error)
type Executor func(context.Context, Job, Send) (agent.TurnResult, error)

func (c *Connector) send(ctx context.Context, e Event) (Reply, error) {
	var v Reply
	b, err := json.Marshal(e)
	if err != nil || len(b) > MaxTransfer {
		return v, ErrSource
	}
	req, err := http.NewRequestWithContext(ctx, "POST", c.Origin+Prefix+"operation", bytes.NewReader(b))
	if err != nil {
		return v, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("X-Worker-Session", c.Session)
	resp, err := c.Client.Do(req)
	if err != nil {
		return v, errRetry
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		if resp.StatusCode >= 500 {
			return v, errRetry
		}
		return v, ErrAuthorization
	}
	b, err = io.ReadAll(io.LimitReader(resp.Body, MaxTransfer+1))
	if err != nil || len(b) > MaxTransfer || json.Unmarshal(b, &v) != nil {
		return v, errRetry
	}
	return v, nil
}
func (c *Connector) runJob(ctx context.Context, t Turn) {
	if t.Reconcile {
		result, err := c.Recover(t.ID, t.Assignment)
		if errors.Is(err, ErrUnsettled) {
			return
		}
		finish := Event{Operation: t.ID, ID: rand.Text(), Kind: "finish", Result: result}
		if err != nil {
			finish.Failure = "interrupted device turn"
		}
		_, _ = c.send(ctx, finish)
		return
	}
	id := t.ID
	send := func(ctx context.Context, e Event) (Reply, error) {
		e.Operation = id
		e.ID = rand.Text()
		for {
			v, err := c.send(ctx, e)
			if err != errRetry {
				return v, err
			}
			select {
			case <-ctx.Done():
				return v, ctx.Err()
			case <-time.After(time.Second):
			}
		}
	}
	v, err := send(ctx, Event{Kind: "claim"})
	if err != nil || v.Job == nil || v.Job.ID != id || v.Job.Assignment != t.Assignment {
		return
	}
	result, err := c.Execute(ctx, *v.Job, send)
	if errors.Is(err, ErrUnsettled) {
		return
	}
	e := Event{Kind: "finish", Result: result}
	if err != nil {
		e.Failure = "remote Codex turn failed; inspect original device and operation"
	}
	// Cancellation stops execution, but the device still owes a join receipt.
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	_, _ = send(finish, e)
}

type activeJob struct {
	turn   Turn
	cancel context.CancelFunc
	done   chan struct{}
	timer  *time.Timer
}

type activeJobs map[string]*activeJob

func (jobs activeJobs) stop() {
	for _, a := range jobs {
		a.timer.Stop()
		a.cancel()
	}
	for _, a := range jobs {
		<-a.done
	}
}

func (jobs activeJobs) update(ctx context.Context, c *Connector, turns []Turn) error {
	wanted := make(map[string]Turn, len(turns))
	assignments := make(map[string]bool, len(turns))
	if len(turns) > MaxWorkers {
		return ErrProtocol
	}
	for _, t := range turns {
		if len(t.ID) != 26 || assignments[t.Assignment] || wanted[t.ID].ID != "" {
			return ErrProtocol
		}
		if t.Reconcile {
			if c.Recover == nil {
				continue
			}
		} else if c.Execute == nil || len(turns) > c.Hello.MaxWorkers || c.Hello.MaxWorkers > 1 && t.Assignment == "" {
			return ErrProtocol
		}
		wanted[t.ID] = t
		assignments[t.Assignment] = true
	}
	// Never wait for a canceled process or a receipt upload on the heartbeat
	// loop. Retain its slot until the original goroutine has actually joined.
	busy := make(map[string]bool)
	for id, a := range jobs {
		select {
		case <-a.done:
			a.timer.Stop()
			a.cancel()
			delete(jobs, id)
		default:
			busy[a.turn.Assignment] = true
			if wanted[id] == a.turn {
				a.timer.Reset(20 * time.Second)
			} else {
				a.timer.Stop()
				a.cancel()
			}
			delete(wanted, id)
		}
	}
	for id, t := range wanted {
		// A lowered limit must still allow reconciliation of every old turn.
		if busy[t.Assignment] || !t.Reconcile && len(jobs) >= c.Hello.MaxWorkers {
			continue
		}
		use, cancel := context.WithCancel(ctx)
		a := &activeJob{turn: t, cancel: cancel, done: make(chan struct{}), timer: time.AfterFunc(20*time.Second, cancel)}
		jobs[id] = a
		go func() { defer close(a.done); c.runJob(use, t) }()
	}
	return nil
}
