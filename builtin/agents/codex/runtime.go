package codex

import (
	"context"
	"crypto/sha256"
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

// Paths resolves host inputs before app-server gets its private HOME and CODEX_HOME.
// An explicit override must never silently select another installation or account.
func Paths() (binary, auth string) {
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		if user, err := os.UserHomeDir(); err == nil {
			home = filepath.Join(user, ".codex")
		}
	}
	auth = os.Getenv("TEAMX_CODEX_AUTH")
	if auth == "" && filepath.IsAbs(home) {
		auth = filepath.Join(home, "auth.json")
	}
	binary = os.Getenv("TEAMX_CODEX_BINARY")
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
	return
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

func inspect(ctx context.Context, binary string) (runtimeID, error) {
	var id runtimeID
	if !filepath.IsAbs(binary) {
		return id, ErrRuntime
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	host := hostPath(binary)
	if !trustedExecutable(ctx, binary, "codex") {
		return id, ErrRuntime
	}
	if !trustedExecutable(ctx, host, "codex-code-mode-host") {
		return id, ErrCodeModeHost
	}
	id.Binary = executableDigest(binary)
	id.Host = executableDigest(host)
	if id.Binary == "" {
		return id, ErrRuntime
	}
	if id.Host == "" {
		return id, ErrCodeModeHost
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
	match := cliVersion.FindStringSubmatch(strings.TrimSpace(string(out)))
	if err != nil || match == nil {
		return id, ErrRuntime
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
