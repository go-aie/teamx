package codex

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/membertools"
)

const PreflightPhaseTimeout = 35 * time.Second

// Only enable native protocols verified against the CLI and its rollout
// format. WorkerLink negotiates each operation separately per instance.
func supportsMemberText(version string) bool {
	return version == "0.179.0" || version == "0.180.0"
}

func SupportsPrivateNotifications(version string) bool { return supportsMemberText(version) }

func SupportsUnifiedDM(version string) bool { return version == "0.180.0" }

func SupportsRoomMaterials(version string) bool {
	return version == "0.180.0"
}

// Preflight checks both permission profiles without sending a model turn.
func Preflight(ctx context.Context, binary, auth string) (CheckedRuntime, error) {
	return checkRuntime(ctx, binary, auth, false, DefaultSelection())
}

// FullPreflight also verifies model access and resuming a nonempty thread.
func FullPreflight(ctx context.Context, binary, auth string) (CheckedRuntime, error) {
	return checkRuntime(ctx, binary, auth, true, DefaultSelection())
}

func checkRuntime(ctx context.Context, binary, auth string, full bool, choice Selection) (CheckedRuntime, error) {
	checked := CheckedRuntime{choice: choice}
	err := checked.run(ctx, binary, auth, full)
	if err == nil {
		return checked, nil
	}
	switch {
	case errors.Is(err, ErrPending):
		return CheckedRuntime{}, ErrPending
	case errors.Is(err, ErrWorkspace):
		return CheckedRuntime{}, ErrWorkspace
	case ctx.Err() == context.Canceled:
		return CheckedRuntime{}, ctx.Err()
	case errors.Is(err, errRoutingTimeout):
		return CheckedRuntime{}, probeTimeout("account/read")
	case errors.Is(err, errModelConnection):
		return CheckedRuntime{}, fmt.Errorf("Codex 模型连接中断，%w", ErrNetwork)
	}
	return CheckedRuntime{}, err
}

// A deadline closes the app-server pipe. Report the interrupted phase instead
// of treating its EOF as a second failure or retrying a local sandbox check.
func probeTimeout(method string) error {
	switch method {
	case "account/read":
		return fmt.Errorf("Codex 账号检查超时，%w", ErrNetwork)
	case "thread/start":
		return fmt.Errorf("Codex 线程初始化超时，%w", ErrNetwork)
	case "thread/resume":
		return fmt.Errorf("Codex 线程恢复超时，%w", ErrNetwork)
	case "turn/start":
		return fmt.Errorf("Codex 模型响应超时，%w", ErrNetwork)
	case "command/exec":
		return ErrCommand
	default:
		return fmt.Errorf("Codex 本地预检超时（%s）", method)
	}
}

// CheckedRuntime keeps dispatch on the exact installation that passed preflight.
type CheckedRuntime struct {
	images                bool
	choice                Selection
	required              Selection
	binary, auth, account string
	id                    runtimeID
}

// AccountFingerprint is local to the device. It must not enter a report.
func (r CheckedRuntime) AccountFingerprint() string { return r.account }
func (r CheckedRuntime) SupportsImages() bool       { return r.images && SupportsRoomMaterials(r.Version()) }
func (r CheckedRuntime) Version() string            { return r.id.Version }
func (r CheckedRuntime) Factory(bind func(agent.Launch) CLI) agent.Factory {
	return factory{choice: r.choice, required: r.required, binary: r.binary, auth: r.auth, expected: r.id, checkedAccount: r.account, bind: bind}
}

// MemberFactory explicitly selects native page injection and one app-server
// per page. The host must bind send to the authorized member operation.
// Assignment workers always use Factory and the separate receive turn.
func (r CheckedRuntime) MemberFactory(send func(context.Context, string, string) (string, error)) agent.Factory {
	return factory{choice: r.choice, required: r.required, binary: r.binary, auth: r.auth, expected: r.id, checkedAccount: r.account, send: send, inject: true, reuse: true, images: r.SupportsImages()}
}

func (r *CheckedRuntime) run(ctx context.Context, binary, auth string, full bool) (err error) {
	root, e := os.MkdirTemp("", "teamx-codex-")
	if e != nil {
		return ErrWorkspace
	}
	defer func() {
		if os.RemoveAll(root) != nil {
			err = ErrWorkspace
		}
	}()
	ws := filepath.Join(root, "workspace")
	if os.Mkdir(ws, 0700) != nil {
		return ErrWorkspace
	}
	f := factory{choice: r.choice, binary: binary, auth: auth, bind: func(agent.Launch) CLI { return nil }}
	l := agent.Launch{Workspace: ws, StateDir: filepath.Join(root, "probe"), ExecutionBinding: agent.ExecutionBinding{Generation: "probe", Probe: true}, ToolEnv: map[string]string{"TEAMX_ASSIGNMENT_ID": "probe"}, Instructions: "Preflight only. Do not use tools."}
	start, cancelStart := context.WithTimeout(ctx, PreflightPhaseTimeout)
	defer cancelStart()
	c, e := f.Open(start, l, false)
	if c != nil {
		defer func() {
			if c.Close(context.Background()) != nil {
				err = ErrPending
			}
		}()
	}
	if e != nil {
		return e
	}
	w := c.(*worker)
	r.binary, r.auth, r.account, r.id = binary, auth, w.v.Account, w.v.runtimeID()
	checkWorker := func(s *server) error {
		if _, e := w.attach(s, "worker"); e != nil {
			if full {
				return errors.Join(ErrResume, e)
			}
			return e
		}
		var result struct{ ExitCode *int }
		if e := s.call("command/exec", object{"command": []string{"/usr/bin/true"}, "permissionProfile": "worker", "timeoutMs": 5000}, &result); e != nil || result.ExitCode == nil || *result.ExitCode != 0 {
			return errors.Join(ErrCommand, e)
		}
		return nil
	}
	err = w.withServer(start, func(s *server) error {
		native, e := w.attach(s, "receive")
		if e != nil {
			return e
		}
		if r.choice != DefaultSelection() || SupportsRoomMaterials(r.Version()) {
			// The built-in default already passed thread/start. An unavailable
			// catalog only disables image input for that selection.
			images, err := r.choice.checkAvailable(s)
			if err != nil && r.choice != DefaultSelection() {
				return err
			}
			r.images = images
		}
		if !full {
			// Use a separate empty thread. Resuming requires a real turn.
			return checkWorker(s)
		}
		w.v.Thread = native.ID
		_, _, e = s.run(start, native.ID, "receive", rand.Text(), "Reply READY only. Do not use tools.", nil)
		return e
	})
	if err != nil || !full {
		return err
	}
	resume, cancelResume := context.WithTimeout(ctx, PreflightPhaseTimeout)
	defer cancelResume()
	return w.withServer(resume, checkWorker)
}

var (
	ErrNetwork        = errors.New("请检查模型服务的网络连接和代理设置（https_proxy）")
	ErrWorkspace      = errors.New("Codex private probe directory unavailable")
	ErrResume         = errors.New("Codex thread resume or worker permissions unavailable")
	ErrCommand        = errors.New("Codex sandbox command unavailable")
	ErrLogin          = errors.New("请运行 codex login 登录 ChatGPT，如已设置 TEAMX_CODEX_AUTH，请核对登录文件路径")
	ErrCodeModeHost   = errors.New("请确认 codex-code-mode-host 与 codex 来自同一官方安装包，且在同一目录中可执行")
	ErrRuntimeTimeout = errors.New("Codex 本地运行环境检查超时")
	ErrRuntime        = errors.New("请检查 Codex 安装，或用 TEAMX_CODEX_BINARY 指定可信原生程序的绝对路径")
)

// MemberTool forwards one native dynamic call, including its original identity.
// The host owns argument validation, permissions and publication receipts.
type MemberTool = membertools.Call

var ErrMemberChannel = membertools.ErrChannel

func (r CheckedRuntime) RoomMemberFactory(request string, tools []membertools.Definition, tool MemberTool, updates agent.CheckRoomUpdate) agent.Factory {
	f := r.MemberFactory(nil).(factory)
	f.request, f.tools, f.tool, f.updates = request, slices.Clone(tools), tool, updates
	return f
}

// UnifiedDMFactory fixes registration for this thread, independently of
// whether the current page uses direct delivery, selection or an update.
func (r CheckedRuntime) UnifiedDMFactory(request string, tool MemberTool, updates agent.CheckRoomUpdate) agent.Factory {
	f := r.RoomMemberFactory(request, membertools.RoomMaterialsV1(), tool, updates).(factory)
	f.unifiedDM = true
	return f
}

// ForSession binds the Server's confirmed selection. A resumed generation
// checks it against its own snapshot, independently of today's preferences.
func (r CheckedRuntime) ForSession(s Selection) CheckedRuntime {
	r.required = s
	return r
}
