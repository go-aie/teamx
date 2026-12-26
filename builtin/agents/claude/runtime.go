// Package claude drives a private Claude Code session on a paired device.
// Only the device host can contact the configured model service.
package claude

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-aie/teamx/agent"
)

const (
	Version = "2.1.132"
	Model   = "deepseek-v4.1-flash-1017"
	gateway = "https://opencsg.com/aigateway/v1/messages"
)

var (
	ErrRuntime     = errors.New("请安装 Claude Code " + Version + " 并检查 binary")
	ErrLogin       = errors.New("请检查 Claude Code 实例的 OpenCSG 凭据文件及其私有权限")
	ErrPending     = fmt.Errorf("Claude Code process %w", agent.ErrExitPending)
	ErrWorkPending = errors.New("Claude Code input recorded before work release")
	errProof       = errors.New("Claude Code session or native receipt mismatch")
	errWork        = errors.New("Claude Code turn failed")
)

type Runtime struct {
	binary, credential, account string
	installation                os.FileInfo
}

func digest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

func readToken(path string) string {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 || info.Size() > 8192 {
		return ""
	}
	data, err := os.ReadFile(path)
	key := strings.TrimSpace(string(data))
	if err != nil || strings.ContainsAny(key, " \t\n\r") {
		return ""
	}
	return key
}

func LoginChanged(path string) func() bool {
	initial := digest(readToken(path))
	return func() bool { return digest(readToken(path)) != initial }
}

func (r Runtime) AccountFingerprint() string { return r.account }
func (r Runtime) token() (string, error) {
	key := readToken(r.credential)
	if key == "" || digest(gateway+"\x00"+key) != r.account {
		return "", ErrLogin
	}
	return key, nil
}
func (r Runtime) check() error {
	info, err := os.Stat(r.binary)
	if err != nil || !os.SameFile(info, r.installation) || info.ModTime() != r.installation.ModTime() || info.Size() != r.installation.Size() {
		return ErrRuntime
	}
	_, err = r.token()
	return err
}

// Check never loads the interactive user's settings, hooks, login or MCP.
func Check(ctx context.Context, binary, credential string, full bool) (Runtime, error) {
	var r Runtime
	if binary == "" {
		binary, _ = exec.LookPath("claude")
		if binary == "" {
			home, _ := os.UserHomeDir()
			binary = filepath.Join(home, ".local", "bin", "claude")
		}
	}
	info, err := os.Stat(binary)
	if !filepath.IsAbs(binary) || err != nil || !info.Mode().IsRegular() {
		return r, ErrRuntime
	}
	key := readToken(credential)
	if key == "" || !filepath.IsAbs(credential) {
		return r, ErrLogin
	}
	r = Runtime{binary: binary, credential: credential, account: digest(gateway + "\x00" + key), installation: info}
	home, err := os.MkdirTemp("", "teamx-claude-")
	if err != nil {
		return r, err
	}
	defer os.RemoveAll(home)
	use, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(use, binary, "--version")
	cmd.Dir, cmd.Env = home, environment(home)
	out, err := cmd.Output()
	if err != nil || strings.TrimSpace(string(out)) != Version+" (Claude Code)" {
		return r, ErrRuntime
	}
	if full {
		return r, r.diagnose(ctx, home)
	}
	return r, nil
}
