package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
)

type progress struct {
	emit  func(string)
	quiet bool
}

// A stalled terminal must not block heartbeat, tool execution or settlement.
// Connector.Run joins its jobs before the caller drains the queue.
func terminalProgress(out io.Writer, quiet bool) (progress, func()) {
	lines := make(chan string, 128)
	done := make(chan struct{})
	go func() {
		defer close(done)
		for line := range lines {
			fmt.Fprintln(out, line)
		}
	}()
	emit := func(message string) {
		select {
		case lines <- time.Now().Format("15:04:05  ") + message:
		default:
		}
	}
	return progress{emit: emit, quiet: quiet}, func() {
		close(lines)
		select {
		case <-done:
		case <-time.After(time.Second):
		}
	}
}

func (p progress) print(id, message string, warning bool) {
	if p.quiet && !warning {
		return
	}
	if id != "" {
		message = "[" + link.Fingerprint(id)[:6] + "] " + message
	}
	p.emit(message)
}

func (p progress) receipt(t link.Turn, confirmed bool) {
	// Normal completion already has a duration line. Only a failed
	// confirmation or a later recovery needs its own notification.
	if confirmed && !t.Reconcile {
		return
	}
	message := "本轮回执"
	if t.Reconcile {
		message = "补传的回执"
	}
	if confirmed {
		p.print(t.ID, "服务端已收到"+message, false)
	} else {
		p.print(t.ID, message+"未获服务端确认", true)
	}
}

// CLI calls and the idle reminder run concurrently.
type turnProgress struct {
	progress
	id    string
	start time.Time
	mu    sync.Mutex
	last  time.Time
}

func (p progress) begin(id string) *turnProgress {
	now := time.Now()
	return &turnProgress{progress: p, id: id, start: now, last: now}
}

func (t *turnProgress) line(message string, warning bool) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.last = time.Now()
	t.print(t.id, message, warning)
}

func (t *turnProgress) remind(ctx context.Context) {
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			t.mu.Lock()
			if now.Sub(t.last) >= 2*time.Minute {
				t.print(t.id, fmt.Sprintf("本轮仍在执行，已耗时 %s", now.Sub(t.start).Round(time.Second)), false)
				t.last = now
			}
			t.mu.Unlock()
		}
	}
}

func (t *turnProgress) end(err error) {
	message := "本轮执行结束"
	if _, isolated := err.(*link.Isolation); isolated {
		message = "执行中断，旧工作区已隔离"
	} else if errors.Is(err, link.ErrUnsettled) {
		message = "本轮结果待核对"
	} else if errors.Is(err, context.Canceled) {
		message = "本轮已取消"
	} else if err != nil {
		switch link.TurnFailure(err) {
		case "worker_snapshot_format":
			message = "源码快照格式不兼容"
		case "worker_snapshot_download":
			message = "源码下载失败"
		case "worker_snapshot_invalid":
			message = "源码快照无效"
		case "worker_workspace_failed":
			message = "工作区准备失败"
		case "worker_authorization_failed":
			message = "设备授权失败"
		case "worker_turn_timeout":
			message = "本轮执行超时"
		default:
			message = "本轮执行失败"
		}
	}
	t.line(fmt.Sprintf("%s，耗时 %s", message, time.Since(t.start).Round(time.Millisecond)), err != nil)
}
