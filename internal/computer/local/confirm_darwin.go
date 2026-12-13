package local

import (
	"bufio"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"time"

	"github.com/go-aie/teamx/internal/computer"
	"github.com/go-aie/teamx/internal/computer/browser"
	"github.com/go-aie/teamx/internal/persistence"
)

func control(ctx context.Context, path, mode, message string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, mode)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	cmd.Stdin = strings.NewReader(base64.StdEncoding.EncodeToString([]byte(message)) + "\n")
	return cmd
}

func Desktop(path string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	return control(ctx, path, "status", "").Run() == nil
}

func Authenticate(ctx context.Context, path, message string) bool {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	return control(ctx, path, "confirm", message).Run() == nil && ctx.Err() == nil
}

func OpenMac(ctx context.Context, root, binary, path string) (*Device, error) {
	d, err := Open(ctx, root, binary, func(ctx context.Context, b computer.Binding, s computer.Scope, question string) bool {
		message := fmt.Sprintf("TeamX 工作空间 %.8s · 私聊 %q · 成员 %q · 回合 %s\n", b.Owner.ComputerID, b.Member.RoomID, b.Member.AgentID, s.Turn)
		if question == "" {
			message += "允许本回合在此 Mac 执行高权限程序？可读文件、启动进程、联网及操作桌面。截图和结果可能留在 TeamX 历史并发送给模型。"
			if summary, _ := ctx.Value(taskSummaryKey{}).(string); summary != "" {
				message += fmt.Sprintf("\n模型提供的任务说明（未经核实）%q", summary)
			}
		} else {
			message += fmt.Sprintf("仅本回合允许以下程序申请的权限？\n%q", question)
		}
		return Authenticate(ctx, path, message)
	})
	if err != nil {
		return nil, err
	}
	d.monitor = macMonitor(path)
	return d, nil
}

func OpenBrowser(root, path string, installation browser.Installation) (*Device, error) {
	if err := persistence.MakeDurableDir(root); err != nil {
		return nil, err
	}
	return &Device{root: root, contract: browser.Contract(), worktab: &installation, monitor: macMonitor(path), writer: persistence.NewWriter(persistence.DefaultOperations())}, nil
}

func macMonitor(path string) func(*Turn) bool {
	return func(t *Turn) bool {
		label := fmt.Sprintf("成员 %q · 回合 %s\n私聊 %q", t.binding.Member.AgentID, t.scope.Turn, t.binding.Member.RoomID)
		cmd := exec.CommandContext(t.ctx, path, "monitor")
		cmd.Env = []string{"PATH=/usr/bin:/bin", "TEAMX_LOCAL_STOP_ROOT=" + t.device.root,
			"TEAMX_MONITOR_ICON=" + base64.StdEncoding.EncodeToString(browser.BrandIcon())}
		in, err := cmd.StdinPipe()
		if err != nil {
			return false
		}
		// EOF lets the panel fade out. Bound shutdown even with an older helper.
		cmd.Cancel = in.Close
		cmd.WaitDelay = 500 * time.Millisecond
		out, err := cmd.StdoutPipe()
		if err != nil || cmd.Start() != nil {
			in.Close()
			return false
		}
		timeout := time.AfterFunc(5*time.Second, t.cancel)
		go t.writeMonitor(in, label)
		line, err := bufio.NewReader(out).ReadString('\n')
		timeout.Stop()
		go func() { _ = cmd.Wait(); t.cancel() }()
		return err == nil && line == "ready\n" && t.ctx.Err() == nil
	}
}

// The monitor observes only atomic turn state. It never waits for the call
// mutex, which is held throughout interactive approval.
func (t *Turn) writeMonitor(in io.Writer, label string) {
	if _, err := fmt.Fprintln(in, base64.StdEncoding.EncodeToString([]byte(label))); err != nil {
		t.cancel()
		return
	}
	tick := time.NewTicker(150 * time.Millisecond)
	defer tick.Stop()
	previous := ""
	// The first call is still acquiring its lease until the helper says ready.
	for {
		select {
		case <-t.ctx.Done():
			return
		case <-tick.C:
		}
		state := t.device.Status(t).Reason
		if state == "" {
			state = "waiting"
		}
		if state != previous {
			if _, err := fmt.Fprintln(in, state); err != nil {
				t.cancel()
				return
			}
			previous = state
		}
	}
}
