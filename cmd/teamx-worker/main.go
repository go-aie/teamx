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
}

func run(ctx context.Context, args []string) error {
	if len(args) == 1 && (args[0] == "version" || args[0] == "doctor") {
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
		if err := codex.Preflight(ctx, os.Getenv("TEAMX_CODEX_BINARY"), os.Getenv("TEAMX_CODEX_AUTH")); err != nil {
			return err
		}
		fmt.Printf("Codex 0.178.0 model=%s local preflight passed\n", codex.Model)
		return nil
	}
	if len(args) == 1 && (args[0] == "--help" || args[0] == "-h") || len(args) == 2 && args[0] == "connect" && (args[1] == "--help" || args[1] == "-h") {
		args = []string{"connect", "https://host", "-h"}
	}
	if len(args) < 2 || args[0] != "connect" {
		return errors.New("usage: teamx-worker version | doctor | connect ORIGIN [-h] (enter the code from 设置 → 协作 when prompted, reconnect with the same command)")
	}
	origin := args[1]
	if !workerlink.ValidOrigin(origin) {
		return errors.New("expected a TeamX HTTPS origin or a numeric HTTP loopback origin, without a path")
	}
	var scope workerlink.Scope
	flags := flag.NewFlagSet("connect", flag.ContinueOnError)
	flags.Usage = func() {
		fmt.Fprintln(flags.Output(), "teamx-worker version | doctor | connect ORIGIN [options]\n使用 TeamX 主服务地址，例如 https://teamx.example.com 或同机 http://127.0.0.1:8088。\n首次连接时，在「设置 → 协作」添加设备。按提示输入配对码，核对仓库和指纹后在网页确认。重连时使用原命令和私有目录。")
		flags.PrintDefaults()
	}
	limit := flags.Int("max-workers", 1, "this device’s concurrent Codex assignments across all Rooms (1–31, multiple workers on Apple Silicon only)")
	dir := flags.String("state", "", "private device directory (default ~/.teamx-worker/<server fingerprint>)")
	ca := flags.String("ca", "", "trusted server CA PEM")
	flags.StringVar(&scope.Account, "account", "", "approved account")
	flags.StringVar(&scope.Space, "space", "", "approved Space")
	flags.StringVar(&scope.Repository, "repo", "", "approved repository (execution requires provider|instance|scope)")
	flags.BoolVar(&scope.Execution, "execute", false, "legacy whitelist only: execute Codex with explicit -account -space -repo -state")
	if e := flags.Parse(args[2:]); e != nil {
		return e
	}
	interactive := scope == (workerlink.Scope{})
	if flags.NArg() != 0 || !interactive && (*dir == "" || !scope.Valid()) {
		return errors.New("legacy mode requires -state -account -space -repo")
	}
	if interactive {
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
		return workerlink.ErrProtocol
	}
	if scope.Execution && !hello.SupportsCodex() {
		return errors.New("Codex execution requires macOS or Linux (amd64 or arm64). Only macOS arm64 supports -max-workers above 1")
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
	factory := codex.NewFactory(os.Getenv("TEAMX_CODEX_BINARY"), os.Getenv("TEAMX_CODEX_AUTH"), nil)
	c := workerlink.Connector{Origin: origin, Session: rand.Text(),
		Client: &http.Client{
			Timeout:       12 * time.Second,
			Transport:     &http.Transport{TLSClientConfig: config},
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		Hello: hello,
		Probe: func(ctx context.Context) workerlink.Report {
			r := workerlink.Report{Agent: "codex"}
			info, err := factory.InspectRuntime(ctx, agent.Launch{})
			switch {
			case errors.Is(err, codex.ErrLogin):
				r.Failure = "login"
			case err != nil:
				fmt.Fprintln(os.Stderr, err)
				r.Failure = "runtime"
			default:
				r.Version = info.Version
				r.Model = codex.Model
			}
			fmt.Printf("inspection version=%q model=%q failure=%q\n", r.Version, r.Model, r.Failure)
			return r
		}}
	if scope.Execution {
		account, e := user.Current()
		if e != nil {
			return e
		}
		host, e := os.Hostname()
		if e != nil {
			return e
		}
		root, e := filepath.Abs(*dir)
		if e != nil {
			return e
		}
		slot, e := lockDevice(root)
		if e != nil {
			return fmt.Errorf("device execution slot unavailable: %w", e)
		}
		defer slot.Close()
		c.Hello.Host = account.Username + "@" + host
		c.Hello.Capability = workerlink.Execute
		c.Execute = executor(root)
		c.Recover = func(id, assignment string) (agent.TurnResult, error) { return recoverTurn(root, id, assignment) }
		probe := c.Probe
		c.Probe = func(ctx context.Context) workerlink.Report {
			r := probe(ctx)
			if r.Failure == "" {
				if err := codex.Preflight(ctx, os.Getenv("TEAMX_CODEX_BINARY"), os.Getenv("TEAMX_CODEX_AUTH")); err != nil {
					r.Failure = "preflight"
					fmt.Fprintln(os.Stderr, "Codex preflight failed", err)
				}
			}
			return r
		}
	}
	id, err := deviceIdentity(ctx, &c, *dir, interactive)
	if err != nil {
		return err
	}
	c.Key, c.Hello.Scope = id.Key, id.Scope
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
