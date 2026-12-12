package room

import (
	"bufio"
	"context"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strconv"
	"time"

	"github.com/go-aie/teamx/internal/computer/local"
)

// Keep the native guide's owning connection alive until this permission is
// observed or the caller leaves. No model tools or caller-provided frames.
func (m *macComputer) permissions(ctx context.Context, action string, version uint64) (macPermissions, error) {
	a, err := m.access()
	if err != nil || a.Version != version {
		return macPermissions{}, ErrConflict
	}
	if !local.Desktop(m.control) || !m.verified(ctx) {
		return macPermissions{}, ErrBusy
	}
	return readMacPermissions(ctx, filepath.Join(m.helper, "Contents/MacOS/dsh-cua-native"), action)
}

func readMacPermissions(parent context.Context, executable, action string) (macPermissions, error) {
	var permission, label string
	switch action {
	case "permissions":
	case "request_accessibility":
		permission, label = "accessibility", "辅助功能"
	case "request_screen_recording":
		permission, label = "screenRecording", "屏幕录制"
	default:
		return macPermissions{}, ErrRequest
	}
	timeout := 10 * time.Second
	if permission != "" {
		timeout = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(parent, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, executable)
	cmd.Env = []string{"PATH=/usr/bin:/bin"}
	in, err := cmd.StdinPipe()
	if err != nil {
		return macPermissions{}, err
	}
	defer func() {
		_ = in.Close()
		if cmd.Process != nil {
			_ = cmd.Wait()
		}
	}()
	out, err := cmd.StdoutPipe()
	if err != nil {
		return macPermissions{}, err
	}
	defer out.Close()
	if err = cmd.Start(); err != nil {
		return macPermissions{}, err
	}
	scanner := bufio.NewScanner(out)
	encoder := json.NewEncoder(in)
	method := "permissionStatus"
	params := map[string]any{}
	for n := 1; ; n++ {
		id := strconv.Itoa(n)
		if encoder.Encode(map[string]any{"id": id, "method": method, "params": params}) != nil || !scanner.Scan() {
			return macPermissions{}, ErrBusy
		}
		var reply struct {
			ID     string
			Result struct {
				Accessibility   *bool
				ScreenRecording *bool
			}
		}
		if json.Unmarshal(scanner.Bytes(), &reply) != nil || reply.ID != id || reply.Result.Accessibility == nil || reply.Result.ScreenRecording == nil {
			return macPermissions{}, ErrInvalid
		}
		status := macPermissions{Accessibility: *reply.Result.Accessibility, ScreenRecording: *reply.Result.ScreenRecording}
		if permission == "" || permission == "accessibility" && status.Accessibility || permission == "screenRecording" && status.ScreenRecording {
			return status, nil
		}
		if n == 1 {
			method = "requestPermission"
			params = map[string]any{
				"permission": permission, "pollIntervalMs": 500,
				"instruction": "将 {application} 拖入系统设置列表并开启" + label,
				"backLabel":   "返回", "finderLabel": "在访达中显示",
				"unavailableMessage": "未找到随包应用，请检查 TeamX 安装。",
				"settingsMessage":    "请在系统设置的隐私与安全性中打开" + label,
			}
			continue
		}
		method = "permissionStatus"
		params = map[string]any{}
		select {
		case <-ctx.Done():
			return macPermissions{}, ErrBusy
		case <-time.After(time.Second):
		}
	}
}
