package main

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"fmt"

	"net/http"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"runtime"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/builtin/agents/codex"
	"github.com/go-aie/teamx/internal/collaboration/workerlink"
)

var version = "dev"

func main() {
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := run(ctx, os.Args[1:]); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, flag.ErrHelp) {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

type identity struct {
	Origin, Key string
	Scope       workerlink.Scope
	Isolated    bool `json:",omitempty"`
}

func run(ctx context.Context, args []string) error {
	full := len(args) == 2 && args[0] == "doctor" && args[1] == "--full"
	if full || len(args) == 1 && (args[0] == "version" || args[0] == "doctor") {
		fmt.Printf("teamx-worker %s %s/%s protocol=%d\n", version, runtime.GOOS, runtime.GOARCH, workerlink.Protocol)
		if args[0] == "version" {
			return nil
		}
		if !(workerlink.Hello{OS: runtime.GOOS, Arch: runtime.GOARCH, MaxWorkers: 1}).SupportsCodex() {
			return errors.New("Codex execution unavailable on this OS")
		}
		dir, err := os.MkdirTemp("", "teamx-worker-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		slot, err := lockDevice(dir)
		if err != nil {
			return err
		}
		defer slot.Close()
		tree := workerlink.Tree{"检查 目录/tool": {Data: []byte("test\r\n"), Executable: true}}
		if err := tree.Materialize(dir); err != nil {
			return err
		}
		binary, auth := codex.Paths()
		prefs, err := codex.ReadPreferences()
		if err != nil {
			return err
		}
		checked, err := prefs.Check(ctx, binary, auth, full)
		if err != nil {
			return err
		}
		fmt.Println(preferenceSummary(prefs))
		fmt.Printf("Codex %s model=%s local preflight passed（预检线程已核验模型）\n", checked.Version(), prefs.Model)
		if full {
			fmt.Println("模型调用和线程恢复检查通过。")
		} else {
			fmt.Println("未调用模型。如需验证模型访问和线程恢复，请运行 teamx-worker doctor --full。")
		}
		return nil
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") || len(args) == 2 && (args[0] == "connect" || args[0] == "doctor") && (args[1] == "--help" || args[1] == "-h") {
		args = []string{"connect", "https://host", "-h"}
	}
	if len(args) < 2 || args[0] != "connect" {
		return errors.New("usage: teamx-worker version | doctor [--full] | connect ORIGIN [--pair ID] [--quiet] [-h]")
	}
	origin := args[1]
	if !workerlink.ValidOrigin(origin) {
		return errors.New("expected a TeamX HTTPS origin or numeric HTTP loopback or private LAN address with port, without a path")
	}
	var scope workerlink.Scope
	flags := flag.NewFlagSet("connect", flag.ContinueOnError)
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "teamx-worker version | doctor [--full] | connect ORIGIN [options]\ndoctor 和 connect 启动时只采用 CODEX_HOME（默认 ~/.codex）下 config.toml 顶层的 model 和 model_reasoning_effort。修改后重启连接，已有会话保留原选择。预检不调用模型。doctor --full 会调用模型并验证线程恢复，消耗模型额度。\n使用 TeamX 主服务地址，例如 https://teamx.example.com 或同机 http://127.0.0.1:8088。个人版开启局域网访问后，可在可信网络使用面板列出的私有 IP 和端口（HTTP 明文）。\n首次连接或解除绑定后重新配对时，在「设置 → 协作」添加设备，复制带 --pair 的命令。将终端显示的配对码填回原网页并确认绑定。已有绑定时不会生成新配对码，授权过期请先在网页续期。重连时沿用原服务地址和私有目录，无需 --pair。")
		flags.PrintDefaults()
	}
	quiet := flags.Bool("quiet", false, "隐藏日常连接和任务进度，保留必要提示与异常")
	pairID := flags.String("pair", "", "网页生成的申请标识，用于首次绑定或解绑后重新配对")
	limit := flags.Int("max-workers", 4, "设备跨所有 Room 的 Codex 并发上限（1–31，旧白名单模式默认 1）")
	dir := flags.String("state", "", "private device directory (default ~/.teamx-worker/<server fingerprint>)")
	ca := flags.String("ca", "", "trusted server CA PEM")
	flags.StringVar(&scope.Account, "account", "", "approved account")
	flags.StringVar(&scope.Space, "space", "", "approved Space")
	flags.StringVar(&scope.Repository, "repo", "", "approved repository (execution requires provider|instance|scope)")
	flags.BoolVar(&scope.Execution, "execute", false, "legacy whitelist only: execute Codex with explicit -account -space -repo -state")
	if e := flags.Parse(args[2:]); e != nil {
		return e
	}
	if workerlink.LANOrigin(origin) {
		fmt.Fprintln(os.Stderr, "警告：局域网 HTTP 不验证服务器身份，设备密钥、源码和任务数据会明文传输。仅在可信网络中测试。")
	}
	interactive := scope == (workerlink.Scope{})
	if flags.NArg() != 0 || !interactive && (*pairID != "" || *dir == "" || !scope.Valid()) {
		return errors.New("legacy mode requires -state -account -space -repo")
	}
	if !interactive {
		explicit := false
		flags.Visit(func(f *flag.Flag) {
			if f.Name == "max-workers" {
				explicit = true
			}
		})
		if !explicit {
			*limit = 1
		}
	} else {
		scope.Execution = true
		if *dir == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return err
			}
			*dir = filepath.Join(home, ".teamx-worker", workerlink.Fingerprint(origin))
		}
	}
	hello := workerlink.Hello{Protocol: workerlink.Protocol, Scope: scope, MaxWorkers: *limit, OS: runtime.GOOS, Arch: runtime.GOARCH, Adapter: "codex/v1", Capability: workerlink.Inspect}
	if !hello.ValidLimit() {
		return errors.New("--max-workers must be 1–31 for execution or 1 for inspection")
	}
	if scope.Execution && !hello.SupportsCodex() {
		return errors.New("Codex execution requires macOS or Linux (amd64 or arm64)")
	}
	config := &tls.Config{MinVersion: tls.VersionTLS12}
	if *ca != "" {
		b, e := os.ReadFile(*ca)
		if e != nil {
			return e
		}
		config.RootCAs = x509.NewCertPool()
		if !config.RootCAs.AppendCertsFromPEM(b) {
			return errors.New("invalid CA")
		}
	}
	if e := workerlink.PrivateDirectory(*dir); e != nil {
		return e
	}
	display, flush := terminalProgress(os.Stderr, *quiet)
	defer flush()
	var checked atomic.Pointer[codex.CheckedRuntime]
	var loginChanged func() bool
	var prefs codex.Preferences
	var prefErr error
	if scope.Execution {
		prefs, prefErr = codex.ReadPreferences()
	}
	c := workerlink.Connector{Origin: origin, Session: rand.Text(),
		Client: &http.Client{
			Timeout:       12 * time.Second,
			Transport:     &http.Transport{TLSClientConfig: config},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		Hello:      hello,
		NeedsProbe: func() bool { return loginChanged != nil && loginChanged() },
		Probe: func(ctx context.Context, server workerlink.State) workerlink.Report {
			r := workerlink.Report{Agent: "codex"}
			binary, auth := codex.Paths()
			var err error
			if scope.Execution {
				loginChanged = codex.LoginChanged(auth)
				var runtime codex.CheckedRuntime
				err = prefErr
				if err == nil {
					r, err = preferenceReport(server, prefs)
				}
				if err == nil {
					runtime, err = connectPreflight(ctx, binary, auth, func(ctx context.Context, binary, auth string) (codex.CheckedRuntime, error) {
						return prefs.Check(ctx, binary, auth, false)
					})
				}
				if err == nil {
					checked.Store(&runtime)
				} else {
					checked.Store(nil)
				}
				r.Version = runtime.Version()
			} else {
				info, e := codex.NewFactory(binary, auth, nil).InspectRuntime(ctx, agent.Launch{})
				r.Version, err = info.Version, e
				r.Model = codex.Model
			}
			if err != nil {
				fmt.Fprintln(os.Stderr, err)
				r = workerlink.Report{Agent: "codex"}
			}
			switch {
			case errors.Is(err, codex.ErrNetwork):
				r.Failure = "network"
			case errors.Is(err, codex.ErrLogin):
				r.Failure = "login"
			case errors.Is(err, codex.ErrRuntimeTimeout), errors.Is(err, codex.ErrRuntime), errors.Is(err, codex.ErrCodeModeHost):
				r.Failure = "runtime"
			case err != nil:
				r.Failure = "preflight"
			}
			if !*quiet || r.Failure != "" {
				if scope.Execution && err == nil {
					fmt.Println(preferenceSummary(prefs))
				}
				fmt.Printf("inspection version=%q model=%q failure=%q\n", r.Version, r.Model, r.Failure)
			}
			return r
		}}
	var root string
	if scope.Execution {
		account, e := user.Current()
		if e != nil {
			return e
		}
		host, e := os.Hostname()
		if e != nil {
			return e
		}
		root, e = filepath.Abs(*dir)
		if e != nil {
			return e
		}
		slot, e := lockDevice(root)
		if errors.Is(e, errWorkerRunning) && interactive && *pairID != "" {
			return duplicatePairing(ctx, &c, root, *pairID)
		}
		if e != nil {
			return e
		}
		defer slot.Close()
		c.Hello.Host = account.Username + "@" + host
		c.Hello.Capability = workerlink.Execute
	}
	id, err := deviceIdentity(ctx, &c, *dir, interactive, *pairID)
	if err != nil {
		return err
	}
	c.Key, c.Hello.Scope = id.Key, id.Scope
	if id.Scope.Execution {
		root = id.executionRoot(root)
		if err := workerlink.PrivateDirectory(root); err != nil {
			return err
		}
		if id.Scope.Members || id.Scope.PerCollaboration {
			c.Hello.MemberTools = workerlink.MemberTools
			c.MemberRead = true
		}
		c.Execute = scopedExecutor(root, &checked, display, c.Hello.ExecutionScope(), roomMemberFactory)
		c.OnReceipt = display.receipt
		c.Recover = func(turn workerlink.Turn) (agent.TurnResult, error) {
			if turn.Member != "" {
				return recoverMember(root, turn.Member, turn, "")
			}
			r, err := recoverTurn(root, turn.ID, turn.Assignment)
			if errors.Is(err, workerlink.ErrUnsettled) {
				display.print(turn.ID, "未找到可补传的完整回执，本轮结果待核对", true)
			}
			return r, err
		}
	}
	var retrying bool
	c.OnConnection = func(online bool) {
		switch {
		case !online:
			display.print("", "暂时无法连接服务，正在自动重连", true)
		case retrying:
			display.print("", "连接已恢复", true)
		default:
			display.print("", "已连接 TeamX", false)
		}
		retrying = !online
	}
	if interactive {
		if !*quiet {
			fmt.Printf("正在连接服务，设备并发上限为 %d。临时断线会自动重连，请保持终端运行。\n", *limit)
		}
		err := c.Run(ctx)
		if errors.Is(err, workerlink.ErrAuthorization) {
			// A definitive refusal must still end the session if the diagnostic fails.
			diagnostic, stop := context.WithTimeout(ctx, c.Client.Timeout)
			defer stop()
			state, _ := checkBinding(diagnostic, &c, id, "")
			switch state {
			case workerlink.BindingRevoked:
				return errors.New("设备已解除绑定。请在「设置 → 协作」重新添加设备，运行带 --pair 的新命令")
			case workerlink.BindingExpired:
				return errExpired
			}
			return errors.New("服务端未接受当前设备授权。请核对服务地址、账号、空间和授权状态，原设备记录已保留")
		}
		return err
	}
	mode := "inspect only"
	if id.Scope.Execution {
		mode = "execute Codex (source, text and model access)"
	}
	fmt.Printf("%s %s account=%q space=%q", mode, origin, id.Scope.Account, id.Scope.Space)
	if id.Scope.PerCollaboration {
		fmt.Println(" repository selected per collaboration")
	} else {
		fmt.Printf(" repo=%q\n", id.Scope.Repository)
	}
	fmt.Printf("allow %s\n", workerlink.Fingerprint(id.Key))
	return c.Run(ctx)
}

// Older servers strictly decode Report. Keep their fixed choice and still
// submit a failure report on mismatch so outstanding exits can reconcile.
func preferenceReport(server workerlink.State, p codex.Preferences) (workerlink.Report, error) {
	r := workerlink.Report{Agent: "codex", Model: p.Model}
	if !server.ModelPreferences {
		if p.Selection != codex.DefaultSelection() {
			return workerlink.Report{}, errors.New("请先升级 TeamX 服务端以确认设备的 model 和 model_reasoning_effort，当前仅可核对旧回执")
		}
		return r, nil
	}
	r.Effort, r.ModelFromFile, r.EffortFromFile = p.Effort, p.ModelFromFile, p.EffortFromFile
	return r, nil
}

func preferenceSummary(p codex.Preferences) string {
	source := func(file bool) string {
		if file {
			return "config.toml 顶层"
		}
		return "TeamX 默认"
	}
	return fmt.Sprintf("新会话模型 %s（%s），推理强度配置值 %s（%s）。不合并 Profile 或项目配置。", p.Model, source(p.ModelFromFile), p.Effort, source(p.EffortFromFile))
}

// Retry only preflight's disposable thread. A dispatched job must never
// be replayed just because a model connection was interrupted.
func connectPreflight(ctx context.Context, binary, auth string, check func(context.Context, string, string) (codex.CheckedRuntime, error)) (codex.CheckedRuntime, error) {
	for attempt := 0; ; attempt++ {
		result, err := check(ctx, binary, auth)
		retryable := errors.Is(err, codex.ErrNetwork) || errors.Is(err, codex.ErrRuntimeTimeout)
		if ctx.Err() != nil || !retryable || attempt >= 2 {
			return result, err
		}
		delay := 5 * time.Second << attempt
		fmt.Fprintf(os.Stderr, "%v。%s 后自动重试（%d/2）。\n", err, delay, attempt+1)
		select {
		case <-ctx.Done():
			return codex.CheckedRuntime{}, ctx.Err()
		case <-time.After(delay):
		}
	}
}
