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

const SourceTimeout = 5 * time.Minute
const sourceAttempts = 3

const Execute = "codex-turn/v1"

// TurnTimeout bounds one remote Codex turn, including model and tool calls.
const TurnTimeout = time.Hour

// MemberKey freezes one private conversation and generation for a single-slot grant.
func MemberKey(b agent.ExecutionBinding) string {
	if b.Probe || b.UserID == "" || b.SpaceID == "" || b.RoomID == "" || b.RoomInstance == "" || b.AgentID == "" || b.MembershipID == "" || b.Generation == "" {
		return ""
	}
	return "member:" + Digest(b)
}

const MemberCapability = "codex-member/r0"

func (s Scope) AllowsJob(j Job) bool {
	if s.Member == "" {
		return j.Member == "" && !j.BriefActivity
	}
	return s.Valid() && s.Account == j.Binding.UserID && s.Space == j.Binding.SpaceID && s.Member == j.Member && s.Member == MemberKey(j.Binding) &&
		j.Assignment == "" && j.Parent == "" && j.SourceDigest == "" && len(j.Call) == 26 && j.Instructions != ""
}

type Job struct {
	Member        string `json:",omitempty"`
	BriefActivity bool   `json:",omitempty"`
	// Older servers strictly decode finish receipts. Send timing only
	// when the server advertised support on this job.
	ToolTiming                                               bool `json:",omitempty"`
	ID, Assignment, Instructions, Call, Parent, SourceDigest string
	Binding                                                  agent.ExecutionBinding
	Prompt                                                   []agent.ContentBlock
	Resume                                                   bool
}
type Event struct {
	Request string `json:",omitempty"`
	// Receive may be called again for a fresh response after a transport error.
	Receive             func(io.Reader) error `json:"-"`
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
	Page            *agent.PageContent `json:",omitempty"`
	Revision        uint64
	Job             *Job
	Source          *Snapshot `json:"-"`
	Output, Failure string
}
type Send func(context.Context, Event) (Reply, error)
type Executor func(context.Context, Job, Send) (agent.TurnResult, error)

// Only an unsuccessful HTTP body read signals an interrupted transfer.
// A clean EOF with invalid gzip, tar or digest is a source failure.
type sourceBody struct {
	io.Reader
	interrupted bool
}

func (b *sourceBody) Read(p []byte) (int, error) {
	n, err := b.Reader.Read(p)
	if err != nil && err != io.EOF {
		b.interrupted = true
	}
	return n, err
}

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
	client := c.Client
	if e.Kind == "source" {
		download := *client
		download.Timeout = SourceTimeout
		client = &download
		req.Header.Set("Accept", ArchiveType)
	}
	resp, err := client.Do(req)
	if err != nil {
		return v, errRetry
	}
	defer resp.Body.Close()
	if e.Kind == "source" && resp.StatusCode == http.StatusNotAcceptable {
		return v, ErrSnapshotFormat
	}
	if resp.StatusCode != 200 {
		if retryableStatus(resp.StatusCode) {
			return v, errRetry
		}
		return v, ErrAuthorization
	}
	if e.Kind == "source" {
		if e.Receive == nil || resp.Header.Get("Content-Type") != ArchiveType {
			return v, ErrSource
		}
		body := sourceBody{Reader: resp.Body}
		err = e.Receive(&body)
		if body.interrupted && err == ErrSource {
			return v, errRetry
		}
		return v, err
	}
	b, err = io.ReadAll(io.LimitReader(resp.Body, MaxTransfer+1))
	if err != nil || len(b) > MaxTransfer || json.Unmarshal(b, &v) != nil {
		return v, errRetry
	}
	return v, nil
}
func (c *Connector) runJob(ctx context.Context, t Turn) {
	id := t.ID
	send := func(ctx context.Context, e Event) (Reply, error) {
		e.Operation = id
		e.ID = rand.Text()
		for attempt := 1; ; attempt++ {
			if err := ctx.Err(); err != nil {
				return Reply{}, err
			}
			v, err := c.send(ctx, e)
			if e.Kind == "activity" || err != errRetry || e.Kind == "source" && attempt >= sourceAttempts {
				return v, err
			}
			select {
			case <-ctx.Done():
				return v, ctx.Err()
			case <-time.After(time.Second):
			}
		}
	}
	var result agent.TurnResult
	var err error
	if t.Reconcile {
		result, err = c.Recover(t)
	} else {
		v, claimErr := send(ctx, Event{Kind: "claim"})
		if claimErr != nil || v.Job == nil || v.Job.ID != id || v.Job.Assignment != t.Assignment {
			return
		}
		if c.Hello.Scope.Member != "" && (!c.Hello.Scope.AllowsJob(*v.Job) || Digest(*v.Job) != t.Request) {
			return
		}
		result, err = c.Execute(ctx, *v.Job, send)
	}
	if errors.Is(err, ErrUnsettled) {
		return
	}
	e := Event{Kind: "finish", Request: t.Request, Result: result}
	if err != nil {
		e.Failure = TurnFailure(err)
	}
	// The heartbeat can stop advertising a turn as soon as finish commits,
	// even when its response was lost. Retry only the same receipt, including
	// on reconnect, independently of execution cancellation.
	finish, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	reply, err := send(finish, e)
	if c.OnReceipt != nil {
		c.OnReceipt(t, err == nil && reply.Failure == "")
	}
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
