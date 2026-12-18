package main

import (
	"context"
	"time"

	"github.com/go-aie/teamx/agent"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
)

// Sampling runs outside Codex's read loop. Slow or lost diagnostics never
// gate a tool call. The terminal receipt carries the retained summary.
func reportActivity(ctx context.Context, reader agent.ActivityReader, timing bool, send link.Send) {
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	// Bound each status to one attempt plus two later samples. A new
	// status supersedes any failed update without queuing old payloads.
	type delivery struct {
		status    string
		attempts  int
		confirmed bool
	}
	var sent map[uint64]delivery
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		r, ok := reader.Activity()
		if !ok {
			continue
		}
		delta := link.ToolActivity(r, timing)
		next := make(map[uint64]delivery, len(delta.Events))
		changed := delta.Events[:0]
		for _, e := range delta.Events {
			d := sent[e.Seq]
			if d.status != e.Tool.Status {
				d = delivery{status: e.Tool.Status}
			}
			if !d.confirmed && d.attempts < 3 {
				d.attempts++
				changed = append(changed, e)
			}
			next[e.Seq] = d
		}
		if len(changed) == 0 {
			continue
		}
		delta.Events = changed
		attempt, cancel := context.WithTimeout(ctx, 2*time.Second)
		reply, err := send(attempt, link.Event{Kind: "activity", Result: delta})
		cancel()
		if err == nil && reply.Failure == "" {
			for _, e := range changed {
				d := next[e.Seq]
				d.confirmed = true
				next[e.Seq] = d
			}
		}
		sent = next
	}
}
