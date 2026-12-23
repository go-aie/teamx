//go:build e2e

package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"runtime"
	"strings"
	"time"

	"github.com/go-aie/teamx/agent"
)

// Exercise the same factory and RunPage as an uninstrumented member.
// Only the comparison driver can switch individual optimizations off.
func (r CheckedRuntime) MeasuredMemberFactory(mode, request string, send func(context.Context, string, string) (string, error)) agent.Factory {
	f := r.MemberFactory(send).(factory)
	switch mode {
	case "":
		f.inject, f.reuse = false, false
	case "inject":
		f.reuse = false
	case "reuse":
		f.inject = false
	case "combined":
	default:
		panic("unknown Codex measurement mode")
	}
	if mode == "combined" {
		f.request = request
	}
	if os.Getenv("TEAMX_R0C10_PROBE") == "1" {
		f.measureScan = measureScan
	}
	var stats SendStats
	f.observeTurn = stats.observe
	f.measure = func(name string, d time.Duration) {
		MeasurePhase(name, d)
		if name == "work" {
			stats.Report()
			if f.measureScan != nil {
				fmt.Printf("context max_input=%d\n", stats.MaxInput)
			}
		}
	}
	return f
}

// Each measurement brackets one real file scan in the single-slot device.
// TotalAlloc includes concurrent Go activity. Neither sample is peak RSS.
func measureScan() func(int64) {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	start := time.Now()
	return func(size int64) {
		elapsed := time.Since(start)
		runtime.ReadMemStats(&after)
		fmt.Printf("scan bytes=%d us=%d allocated=%d heap=%d\n", size, elapsed.Microseconds(), after.TotalAlloc-before.TotalAlloc, after.HeapAlloc)
	}
}

// MemberThread verifies the settled checkpoint independently of the transport receipt.
func MemberThread(dir string, b agent.ExecutionBinding, call, digest string, ready, injected bool) (string, error) {
	v, err := settledState(dir)
	if err != nil {
		return "", err
	}
	if v.Binding != b || v.Assignment != "" || v.Thread == "" || (v.Turn == "") != injected || v.Call != call || v.BodySHA256 != digest || digest == "" || v.Ready != ready || v.AwaitingProof || v.PendingWork {
		return "", errProof
	}
	return hashText(v.Thread), nil
}

// Count usage updates with a changed thread total, not model HTTP requests.
// Last is the increment. Total includes previous turns on a resumed thread.
type usage struct{ InputTokens, OutputTokens, CachedInputTokens int }

// SendStats reports only counts and timings. Tool arguments and IDs stay local.
type SendStats struct {
	Steps, Failed, Input, Output, Cached, MaxInput int
	ToolTime                                       time.Duration
	Timed, Updates, Commands, Expected             int
	Invalid                                        bool
	started                                        map[string]time.Time
	total                                          usage
}

func (stats *SendStats) observe(m packet, thread, turn string) {
	switch m.Method {
	case "item/started", "item/completed":
		var v struct {
			ThreadID, TurnID string
			Item             struct {
				ID, Type, Status, Command string
				Success                   *bool
				ExitCode                  *int
			}
		}
		if json.Unmarshal(m.Params, &v) != nil || v.TurnID != turn || v.ThreadID != thread {
			stats.Invalid = true
			return
		}
		i := v.Item
		switch i.Type {
		case "userMessage", "agentMessage", "reasoning":
			return
		}
		// Measure both transports with the same app-server clock boundary.
		// Some native command items omit durationMs.
		if m.Method == "item/started" {
			if stats.started == nil {
				stats.started = make(map[string]time.Time)
			}
			stats.started[i.ID] = time.Now()
			return
		}
		stats.Steps++
		if i.Type == "commandExecution" {
			stats.Commands++
			if i.ExitCode != nil && *i.ExitCode == 0 && baselineCommand(i.Command) {
				stats.Expected++
			}
		}
		if begin, ok := stats.started[i.ID]; ok && i.ID != "" {
			stats.ToolTime += time.Since(begin)
			stats.Timed++
			delete(stats.started, i.ID)
		}
		if i.Status == "failed" || i.ExitCode != nil && *i.ExitCode != 0 || i.Success != nil && !*i.Success {
			stats.Failed++
		}
	case "thread/tokenUsage/updated":
		var v struct {
			ThreadID, TurnID string
			TokenUsage       struct {
				Total, Last usage
			}
		}
		if json.Unmarshal(m.Params, &v) == nil && v.ThreadID == thread && v.TurnID == turn {
			u := v.TokenUsage.Total
			if u == stats.total {
				return
			}
			stats.total = u
			last := v.TokenUsage.Last
			stats.Updates++
			stats.Input += last.InputTokens
			stats.MaxInput = max(stats.MaxInput, last.InputTokens)
			stats.Cached += last.CachedInputTokens
			stats.Output += last.OutputTokens
		}
	}
}

func baselineCommand(command string) bool {
	return command == "printf 71" || strings.HasSuffix(command, " -c 'printf 71'") ||
		strings.HasSuffix(command, " -lc 'printf 71'")
}

func (s SendStats) Report() {
	fmt.Printf("native updates=%d input=%d cached=%d output=%d steps=%d failed=%d commands=%d expected=%d timed=%d tool_us=%d invalid=%t\n", s.Updates, s.Input, s.Cached, s.Output, s.Steps, s.Failed, s.Commands, s.Expected, s.Timed, s.ToolTime.Microseconds(), s.Invalid)
}

func MeasurePhase(name string, d time.Duration) { fmt.Printf("phase %s %d\n", name, d.Microseconds()) }

// MemberExit checks a joined minimal turn without opening an app-server.
// The transport request digest covers the operation, generation and input call.
func MemberExit(dir, request string) (agent.ExecutionBinding, error) {
	owner, err := lock(dir)
	if err != nil {
		return agent.ExecutionBinding{}, err
	}
	defer owner.Close()
	v, err := read(dir)
	if err != nil || !sha256Digest.MatchString(request) || v.ExitedRequest != request || !v.injected() || !v.Ready || v.HistorySHA256 == "" {
		return agent.ExecutionBinding{}, errProof
	}
	w := worker{v: v, dir: dir}
	if err = w.checkHistory(); err != nil {
		return agent.ExecutionBinding{}, err
	}
	return v.Binding, nil
}
