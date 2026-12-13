package local

import (
	"bufio"
	"context"
	"encoding/base64"
	"fmt"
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
		label := fmt.Sprintf("%q · %q", t.binding.Member.AgentID, t.binding.Member.RoomID)
		if t.device.desktop.Digest != "" {
			label = "网页使用 Chrome 工作页，桌面另行确认 · " + label
		} else if t.tab != nil {
			label = "Chrome 工作页 · 如需授权请打开扩展 · " + label
		}
		cmd := control(t.ctx, path, "monitor", label)
		cmd.Env = append(cmd.Env, "TEAMX_LOCAL_STOP_ROOT="+t.device.root)
		out, err := cmd.StdoutPipe()
		if err != nil || cmd.Start() != nil {
			return false
		}
		timeout := time.AfterFunc(5*time.Second, t.cancel)
		line, err := bufio.NewReader(out).ReadString('\n')
		timeout.Stop()
		go func() { _ = cmd.Wait(); t.cancel() }()
		return err == nil && line == "ready\n" && t.ctx.Err() == nil
	}
}
