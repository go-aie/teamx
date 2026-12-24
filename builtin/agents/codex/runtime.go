package codex

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/go-aie/teamx/agent"
)

func hostHome() string {
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		if user, err := os.UserHomeDir(); err == nil {
			home = filepath.Join(user, ".codex")
		}
	}
	return home
}

// Paths resolves host inputs before app-server gets its private HOME and CODEX_HOME.
// An explicit override must never silently select another installation or account.
func Paths() (binary, auth string) {
	return InstancePaths("", "")
}

// An explicit home is a distinct login source. Never borrow the process
// login override when its own auth.json is missing.
func InstancePaths(home, binary string) (string, string) {
	var auth string
	if home == "" {
		home = hostHome()
		auth = os.Getenv("TEAMX_CODEX_AUTH")
		if binary == "" {
			binary = os.Getenv("TEAMX_CODEX_BINARY")
		}
	}
	if auth == "" && filepath.IsAbs(home) {
		auth = filepath.Join(home, "auth.json")
	}
	if binary == "" && filepath.IsAbs(home) {
		current := filepath.Join(home, "packages/app-server-daemon/current/bin/codex")
		if _, err := os.Stat(current); err == nil {
			binary = current
		}
	}
	if binary == "" {
		if path, err := exec.LookPath("codex"); err == nil {
			binary = path
			if real, e := filepath.EvalSymlinks(path); e == nil && strings.HasSuffix(real, "/@openai/codex/bin/codex.js") {
				binary = npmBinary(filepath.Dir(filepath.Dir(real)))
			}
		}
	}
	if filepath.IsAbs(binary) {
		if real, err := filepath.EvalSymlinks(binary); err == nil {
			binary = real
		}
	}
	return binary, auth
}

// Resolve the platform package without executing npm, node or the JS launcher.
func npmBinary(pkg string) string {
	arch, cpu := "arm64", "aarch64"
	if runtime.GOARCH == "amd64" {
		arch, cpu = "x64", "x86_64"
	}
	target := cpu + "-apple-darwin"
	if runtime.GOOS == "linux" {
		target = cpu + "-unknown-linux-musl"
	}
	name := "codex-" + runtime.GOOS + "-" + arch
	for _, root := range []string{filepath.Join(pkg, "node_modules/@openai", name), filepath.Join(filepath.Dir(pkg), name), pkg} {
		path := filepath.Join(root, "vendor", target, "bin/codex")
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}

type runtimeID struct{ Binary, Host, Version string }

var sha256Digest = regexp.MustCompile(`^[a-f0-9]{64}$`)

func (id runtimeID) valid() bool {
	return sha256Digest.MatchString(id.Binary) && sha256Digest.MatchString(id.Host) && cliVersion.MatchString("codex-cli "+id.Version)
}

func executableDigest(path string) string {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return ""
	}
	file, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer file.Close()
	h := sha256.New()
	if _, err = io.Copy(h, file); err != nil {
		return ""
	}
	return fmt.Sprintf("%x", h.Sum(nil))
}

func hostPath(binary string) string {
	return filepath.Join(filepath.Dir(binary), "codex-code-mode-host")
}

func (id runtimeID) check(binary string) error {
	if id.Binary == "" || executableDigest(binary) != id.Binary {
		return ErrRuntime
	}
	if id.Host == "" || executableDigest(hostPath(binary)) != id.Host {
		return ErrCodeModeHost
	}
	return nil
}

var cliVersion = regexp.MustCompile(`^codex-cli ([0-9]+\.[0-9]+\.[0-9]+[-+.a-zA-Z0-9]{0,48})$`)

func inspectionDeadline(ctx context.Context, phase string) error {
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("%w（%s）", ErrRuntimeTimeout, phase)
	}
	return ctx.Err()
}

func verifyNative(ctx context.Context, path, name string, failure error) error {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return fmt.Errorf("%s 文件不存在。%w", name, failure)
	case err != nil:
		return fmt.Errorf("无法读取 %s 文件信息。%w", name, failure)
	case !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0:
		return fmt.Errorf("%s 不是可执行的普通文件。%w", name, failure)
	}
	phase := name + " 原生程序信任校验"
	if runtime.GOOS == "darwin" {
		phase = name + " 代码签名校验"
	}
	ok := trustedExecutable(ctx, path, name)
	if err := inspectionDeadline(ctx, phase); err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%s失败。%w", phase, failure)
	}
	return nil
}

func inspect(ctx context.Context, binary string) (runtimeID, error) {
	var id runtimeID
	if binary == "" {
		return id, fmt.Errorf("未找到原生 codex。%w", ErrRuntime)
	}
	if !filepath.IsAbs(binary) {
		return id, fmt.Errorf("codex 路径必须为绝对路径。%w", ErrRuntime)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	host := hostPath(binary)
	if err := verifyNative(ctx, binary, "codex", ErrRuntime); err != nil {
		return id, err
	}
	if err := verifyNative(ctx, host, "codex-code-mode-host", ErrCodeModeHost); err != nil {
		return id, err
	}
	id.Binary = executableDigest(binary)
	if id.Binary == "" {
		return id, fmt.Errorf("无法读取 codex 计算 SHA-256。%w", ErrRuntime)
	}
	if err := inspectionDeadline(ctx, "计算 codex SHA-256"); err != nil {
		return id, err
	}
	id.Host = executableDigest(host)
	if id.Host == "" {
		return id, fmt.Errorf("无法读取 codex-code-mode-host 计算 SHA-256。%w", ErrCodeModeHost)
	}
	if err := inspectionDeadline(ctx, "计算 codex-code-mode-host SHA-256"); err != nil {
		return id, err
	}
	dir, err := os.MkdirTemp("", "teamx-version-")
	if err != nil {
		return id, ErrWorkspace
	}
	defer os.RemoveAll(dir)
	cmd := exec.CommandContext(ctx, binary, "--version")
	cmd.Dir = dir
	cmd.Env = []string{"HOME=" + dir, "CODEX_HOME=" + dir, "PATH=/usr/bin:/bin"}
	out, err := cmd.Output()
	if deadline := inspectionDeadline(ctx, "codex --version"); deadline != nil {
		return id, deadline
	}
	if err != nil {
		return id, fmt.Errorf("执行 codex --version 失败。%w", ErrRuntime)
	}
	match := cliVersion.FindStringSubmatch(strings.TrimSpace(string(out)))
	if match == nil {
		return id, fmt.Errorf("codex --version 输出格式不支持。%w", ErrRuntime)
	}
	id.Version = match[1]
	return id, nil
}

func (f factory) InspectRuntime(ctx context.Context, _ agent.Launch) (agent.RuntimeIdentity, error) {
	id, err := inspect(ctx, f.binary)
	if err != nil {
		return agent.RuntimeIdentity{}, err
	}
	_, _, err = f.login()
	return agent.RuntimeIdentity{BinaryPath: f.binary, BinarySHA256: id.Binary, Version: id.Version}, err
}
