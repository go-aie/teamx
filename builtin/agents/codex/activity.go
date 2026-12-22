package codex

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/go-aie/teamx/agent"
)

const maxActivityEvents = 48

// One writer (the app-server reader), concurrent private activity readers.
// Native item IDs and raw tool payloads never enter the diagnostic events.
type turnActivity struct {
	mu        sync.Mutex
	observe   func()
	measure   func(string, time.Duration)
	seq       uint64
	ids       []string
	events    []agent.ActivityEvent
	truncated bool
}

func (w *worker) Activity() (agent.TurnResult, bool) {
	a := w.activity.Load()
	if a == nil {
		return agent.TurnResult{}, false
	}
	r := a.snapshot()
	return r, len(r.Events) > 0
}

func (a *turnActivity) snapshot() agent.TurnResult {
	a.mu.Lock()
	defer a.mu.Unlock()
	return agent.TurnResult{Events: slices.Clone(a.events), EventsTruncated: a.truncated}
}

func (a *turnActivity) update(id string, event agent.ActivityEvent, delta bool) {
	if a == nil || id == "" || len(id) > 256 {
		return
	}
	a.mu.Lock()
	i := slices.Index(a.ids, id)
	if i < 0 {
		if len(a.events) == maxActivityEvents {
			a.events = a.events[1:]
			a.ids = a.ids[1:]
			a.truncated = true
		}
		a.seq++
		i = len(a.events)
		a.ids = append(a.ids, id)
		a.events = append(a.events, agent.ActivityEvent{Seq: a.seq})
	}
	old := a.events[i]
	event.Seq = old.Seq
	if event.Tool != nil {
		event.Tool.ID = fmt.Sprint(event.Seq)
		var start time.Time
		if old.Tool != nil {
			start = old.Tool.Started
		}
		event.Tool.TrackTime(start, time.Now())
	} else {
		if delta {
			if old.TextTruncated {
				a.mu.Unlock()
				return
			}
			event.Text = old.Text + event.Text
		}
		if len(event.Text) > 64<<10 {
			event.Text = strings.ToValidUTF8(event.Text[:64<<10], "")
			event.TextTruncated = true
		}
	}
	a.events[i] = event
	// Keep the entire retained text within the private diagnostic budget.
	size := 0
	for j := len(a.events) - 1; j >= 0; j-- {
		size += len(a.events[j].Text)
		if size > 64<<10 {
			a.events = a.events[j+1:]
			a.ids = a.ids[j+1:]
			a.truncated = true
			break
		}
	}
	a.mu.Unlock()
	if a.observe != nil {
		a.observe()
	}
}

// Only identify familiar commands. Paths, arguments, scripts, stdout and
// stderr may contain workspace content or credentials.
func commandTitle(command string) string {
	fields := strings.Fields(command)
	if len(fields) > 2 && (fields[1] == "-lc" || fields[1] == "-c") {
		fields = fields[2:]
	}
	if len(fields) > 0 {
		name := strings.Trim(fields[0], "'\"")
		if len(fields) > 1 {
			pair := name + " " + strings.Trim(fields[1], "'\"")
			switch pair {
			case "git diff", "git status", "git log", "git show", "go test", "go build", "go vet", "npm test", "npm run", "cargo test", "cargo build":
				return pair
			}
		}
		switch name {
		case "git", "go", "rg", "ls", "cat", "sed", "find", "make", "pytest", "node", "npm", "python3", "cargo":
			return name
		}
	}
	return "执行命令"
}

func collaborationTitle(args []string) string {
	title := "协作"

	if len(args) > 3 && args[0] == "status" && args[1] == "--check" && args[2] == "--" {
		title = "检查 · " + commandTitle(strings.Join(args[3:], " "))
	} else if len(args) > 0 {
		switch args[0] {
		case "status", "message", "question", "checkpoint", "submit_delivery":
			title += " · " + args[0]
		}
	}
	return title
}

func (a *turnActivity) tool(id, title, status, output string) {
	a.update("tool:"+id, agent.ActivityEvent{Kind: "tool", Tool: &agent.ToolUpdate{Title: title, Status: status, Output: output}}, false)
}

func (a *turnActivity) item(m packet, thread, turn string, r *agent.TurnResult) {
	var v struct {
		ThreadID, TurnID, ItemID, Delta string
		Item                            struct {
			ID, Type, Text, Status, Command string
			ExitCode                        *int
			DurationMS                      int64
		}
	}
	if json.Unmarshal(m.Params, &v) != nil || v.ThreadID != thread || v.TurnID != turn {
		return
	}
	if m.Method == "item/agentMessage/delta" {
		if v.ItemID != "" && v.Delta != "" {
			a.update("text:"+v.ItemID, agent.ActivityEvent{Kind: "text", Text: v.Delta}, true)
		}
		return
	}
	item := v.Item
	done := m.Method == "item/completed"
	if item.Type == "agentMessage" && done {
		r.Text = item.Text
		r.TextTruncated = len(r.Text) > 65536
		if r.TextTruncated {
			r.Text = strings.ToValidUTF8(r.Text[:65536], "")
		}
		if item.ID != "" {
			a.update("text:"+item.ID, agent.ActivityEvent{Kind: "text", Text: r.Text, TextTruncated: r.TextTruncated}, false)
		}
		return
	}
	if item.ID == "" {
		return
	}
	var title, output string
	switch item.Type {
	case "commandExecution":
		title = commandTitle(item.Command)
		if done && item.ExitCode != nil {
			output = fmt.Sprintf("退出码 %d", *item.ExitCode)
			if a != nil && a.measure != nil && *item.ExitCode == 0 {
				a.measure("command", time.Duration(item.DurationMS)*time.Millisecond)
			}
		}
	case "fileChange":
		title = "修改文件"
	case "mcpToolCall":
		title = "MCP"
	case "webSearch":
		title = "网页搜索"
	case "imageView":
		title = "查看图片"
	default:
		return
	}
	status := "in_progress"
	if done {
		status = "completed"
		if item.Status == "failed" || item.Status == "declined" || item.ExitCode != nil && *item.ExitCode != 0 {
			status = "failed"
		}
	}
	a.tool(item.ID, title, status, output)
}
