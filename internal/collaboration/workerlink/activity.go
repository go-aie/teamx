package workerlink

import (
	"slices"
	"time"

	"github.com/go-aie/teamx/agent"
)

const MaxActivityEvents = 32

// ToolActivity projects a bounded, immutable summary for both live updates and
// finish. Only adapter-authored titles, states and durations cross this channel.
func ToolActivity(r agent.TurnResult, timing bool) agent.TurnResult {
	out := agent.TurnResult{EventsTruncated: r.EventsTruncated}
	var last uint64
	for _, e := range r.Events {
		t := e.Tool
		if e.Kind != "tool" || t == nil || e.Seq <= last || len(t.Title) == 0 || len(t.Title) > 48 {
			continue
		}
		switch t.Status {
		case "in_progress", "completed", "failed":
		default:
			continue
		}
		last = e.Seq
		if len(out.Events) == MaxActivityEvents {
			out.Events = out.Events[1:]
			out.EventsTruncated = true
		}
		tool := agent.ToolUpdate{Title: t.Title, Status: t.Status, ElapsedMS: t.ElapsedMS, Started: t.Started}
		if !tool.Started.IsZero() {
			tool.TrackTime(tool.Started, time.Now())
		}
		if !timing || tool.ElapsedMS < 0 || tool.ElapsedMS > TurnTimeout.Milliseconds() {
			tool.Started = time.Time{}
			tool.ElapsedMS = 0
		}
		out.Events = append(out.Events, agent.ActivityEvent{Seq: e.Seq, Kind: "tool", Tool: &tool})
	}
	return out
}

// MergeActivity uses the original sequence for status changes. A delayed
// start must not undo a terminal update. The finish receipt is authoritative.
func MergeActivity(previous, delta agent.TurnResult) agent.TurnResult {
	events := slices.Clone(previous.Events)
	for _, e := range ToolActivity(delta, true).Events {
		if e.Tool.Status == "in_progress" && e.Tool.ElapsedMS > 0 {
			e.Tool.Started = time.Now().Add(-time.Duration(e.Tool.ElapsedMS) * time.Millisecond)
		}
		i := slices.IndexFunc(events, func(old agent.ActivityEvent) bool { return old.Seq >= e.Seq })
		if i < 0 {
			events = append(events, e)
		} else if events[i].Seq == e.Seq && events[i].Tool.Status == "in_progress" {
			events[i] = e
		}
	}
	return ToolActivity(agent.TurnResult{Events: events, EventsTruncated: previous.EventsTruncated || delta.EventsTruncated}, true)
}

// FinishActivity keeps the existing final reply alongside the tool summary.
func FinishActivity(r agent.TurnResult, timing bool) agent.TurnResult {
	out := ToolActivity(r, timing)
	out.Text, out.TextTruncated, out.StopReason = r.Text, r.TextTruncated, r.StopReason
	return out
}
