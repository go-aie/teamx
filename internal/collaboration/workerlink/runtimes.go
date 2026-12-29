package workerlink

import (
	"context"
	"regexp"
	"slices"
	"sync"
)

// The offer is independent of tool negotiation and never changes the
// strict v1 pairing or Hello. An empty ID always means the original device.
const RuntimeHeader = "X-TeamX-Runtimes"
const RuntimeProtocol = "runtimes/v1"

// Claude is a named, text-member-only runtime. The original Hello still
// identifies the v1 transport. The server acknowledges additional backends
// independently of directory and tool negotiation.
const Claude = "claude"

const MaxRuntimes = 32

var runtimeName = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,47}$`)

func ValidRuntime(id string) bool { return runtimeName.MatchString(id) }

type Runtime struct {
	Backend    string
	Probe      func(context.Context, State) Report
	NeedsProbe func() bool
	Execute    Executor
}

func (c *Connector) executor(id string) Executor {
	if c.Runtimes != nil {
		return c.Runtimes[id].Execute
	}
	if id != "" {
		return nil
	}
	return c.Execute
}

// Only the heartbeat loop mutates the inventory. A slow login probe must
// not delay another instance's dispatch, heartbeat or outstanding exits.
type runtimeProbes struct {
	wg      sync.WaitGroup
	reports map[string]Report
	pending map[string]chan Report
	dirty   bool
}

func (p *runtimeProbes) refresh(ctx context.Context, runtimes map[string]Runtime, s State) bool {
	if p.reports == nil {
		p.reports = make(map[string]Report)
		p.pending = make(map[string]chan Report)
		p.dirty = true
	}
	force := !s.Recorded && !p.dirty
	for id, r := range runtimes {
		if r.Backend == Claude && !s.ClaudeMembers {
			continue
		}
		if ch := p.pending[id]; ch != nil {
			select {
			case report := <-ch:
				p.reports[id] = report
				delete(p.pending, id)
				p.dirty = true
			default:
			}
			continue
		}
		if _, ok := p.reports[id]; ok && !force && (r.NeedsProbe == nil || slices.ContainsFunc(s.Turns, func(t Turn) bool { return t.Runtime == id && !t.Reconcile }) || !r.NeedsProbe()) {
			continue
		}
		ch := make(chan Report, 1)
		p.pending[id] = ch
		backend := r.Backend
		if backend == "" {
			backend = "codex"
		}
		p.reports[id] = Report{Agent: backend, Failure: "checking"}
		p.dirty = true
		p.wg.Go(func() { ch <- r.Probe(ctx, s) })
	}
	return p.dirty || !s.Recorded
}
