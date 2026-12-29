package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/go-aie/teamx/builtin/agents/claude"
	"github.com/go-aie/teamx/builtin/agents/codex"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/persistence"
	"github.com/pelletier/go-toml/v2"
)

type instance struct {
	Credential *string `toml:"credential_file"`
	ID         string  `toml:"id"`
	Backend    string  `toml:"backend"`
	Home       *string `toml:"home"`
	Binary     *string `toml:"binary"`
	Model      *string `toml:"model"`
	Effort     *string `toml:"model_reasoning_effort"`
	Paused     bool    `toml:"paused"`
}

func loadInstances() ([]instance, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	path := filepath.Join(home, ".teamx-worker", "config.toml")
	if _, err = os.Lstat(path); os.IsNotExist(err) {
		return nil, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var config struct {
		Agents []instance `toml:"agents"`
	}
	if toml.NewDecoder(bytes.NewReader(data)).DisallowUnknownFields().Decode(&config) != nil || config.Agents == nil || len(config.Agents) > link.MaxRuntimes {
		return nil, fmt.Errorf("%s 无效，请检查 [[agents]]、字段和 TOML 语法，最多 %d 个实例；不接新工作请写 agents = []", path, link.MaxRuntimes)
	}
	seen := map[string]bool{}
	for i := range config.Agents {
		a := &config.Agents[i]
		if !link.ValidRuntime(a.ID) || seen[a.ID] || a.Backend != "codex" && a.Backend != link.Claude {
			return nil, fmt.Errorf("%s 实例 ID 无效或重复，或后端不受支持，请用唯一的小写 ID 和 backend = \"codex\" 或 \"claude\"", path)
		}
		if a.Backend == link.Claude {
			if a.Home != nil || a.Effort != nil || a.Model != nil && *a.Model != claude.Model {
				return nil, fmt.Errorf("%s 仅支持 Claude Code + OpenCSG %s，不使用 home 或 model_reasoning_effort", a.ID, claude.Model)
			}
			if a.Credential == nil {
				path := filepath.Join(home, ".teamx-worker", a.ID+".token")
				a.Credential = &path
			}
		} else if a.Credential != nil {
			return nil, fmt.Errorf("%s 的 Codex 实例不使用 credential_file", a.ID)
		}
		seen[a.ID] = true
		for _, p := range []*string{a.Home, a.Binary, a.Credential} {
			if p == nil {
				continue
			}
			if tail, ok := strings.CutPrefix(*p, "~/"); ok {
				*p = filepath.Join(home, tail)
			}
			if !filepath.IsAbs(*p) {
				return nil, fmt.Errorf("%s 的 home、binary 和 credential_file 须为绝对路径或以 ~/ 开头", a.ID)
			}
		}
	}
	return config.Agents, nil
}

func (a instance) inputs() (string, string, codex.Preferences, error) {
	var home, binary string
	if a.Home != nil {
		home = *a.Home
	}
	if a.Binary != nil {
		binary = *a.Binary
	}
	binary, auth := codex.InstancePaths(home, binary)
	prefs, err := codex.InstancePreferences(home, a.Model, a.Effort)
	return binary, auth, prefs, err
}

func doctor(ctx context.Context, instances []instance, full bool) error {
	if instances == nil {
		instances = []instance{{}}
	}
	var failures []error
	for _, a := range instances {
		if a.Paused {
			fmt.Println(a.ID, "已暂停")
			continue
		}
		if a.Backend == link.Claude {
			if _, err := a.checkClaude(ctx, full); err != nil {
				failures = append(failures, fmt.Errorf("Claude Code %s %w", a.ID, err))
			} else {
				fmt.Printf("[%s] Claude Code %s · OpenCSG %s · 本机安装与凭据文件检查通过\n", a.ID, claude.Version, claude.Model)
			}
			continue
		}
		binary, auth, prefs, err := a.inputs()
		var checked codex.CheckedRuntime
		if err == nil {
			checked, err = prefs.Check(ctx, binary, auth, full)
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("Codex %s %w", a.ID, err))
			continue
		}
		fmt.Println(instancePrefix(a.ID) + preferenceSummary(prefs))
		fmt.Printf("Codex %s model=%s local preflight passed（预检线程已核验模型）\n", checked.Version(), prefs.Model)
	}
	return errors.Join(failures...)
}

func runtimeRoot(root, id string) string {
	if id == "" {
		return root
	}
	return filepath.Join(root, "runtime-"+id)
}

var errAccountChanged = errors.New("实例账号已变化，请恢复原登录或为新账号使用其他 ID。")

// The device lock serializes starts. Keep the first checked account even
// across pauses and list edits, independently of native thread rotation.
func bindAccount(root, account string) error {
	if err := link.PrivateDirectory(root); err != nil {
		return err
	}
	path := filepath.Join(root, "account.json")
	var saved string
	err := persistence.ReadJSON(path, &saved, 1024)
	if errors.Is(err, os.ErrNotExist) {
		return persistence.NewWriter(persistence.DefaultOperations()).Save(path, account, 1024)
	}
	if err != nil {
		return err
	}
	if saved != account {
		return errAccountChanged
	}
	return nil
}

func configureInstances(c *link.Connector, instances []instance, root string, display progress, quiet bool) {
	if instances == nil {
		instances = []instance{{}}
	} else {
		c.Runtimes = map[string]link.Runtime{}
		c.OnIncompatible = func() {
			fmt.Fprintln(os.Stderr, "请检查成员用途授权并升级 TeamX 服务端。不兼容的实例仅核对旧回执。")
		}
		if len(instances) == 0 {
			fmt.Fprintln(os.Stderr, "实例列表为空，仅核对旧回执。")
		}
	}
	for _, a := range instances {
		dir := runtimeRoot(root, a.ID)
		if a.Backend == link.Claude {
			c.Runtimes[a.ID] = a.claudeRuntime(dir, display, c.Hello.ExecutionScope(), quiet)
			continue
		}
		var checked atomic.Pointer[codex.CheckedRuntime]
		var changed func() bool
		needs := func() bool { return changed != nil && changed() }
		execute := scopedExecutor(dir, &checked, display, c.Hello.ExecutionScope(), roomMemberFactory)
		binary, auth, prefs, prefErr := a.inputs()
		probe := func(ctx context.Context, state link.State) link.Report {
			if a.Paused {
				return link.Report{Agent: "codex", Failure: "paused"}
			}
			changed = codex.LoginChanged(auth)
			var report link.Report
			var runtime codex.CheckedRuntime
			err := prefErr
			if err == nil {
				report, err = preferenceReport(state, prefs)
			}
			if err == nil {
				runtime, err = connectPreflight(ctx, binary, auth, func(ctx context.Context, binary, auth string) (codex.CheckedRuntime, error) {
					return prefs.Check(ctx, binary, auth, false)
				})
			}
			if err == nil {
				err = bindAccount(dir, runtime.AccountFingerprint())
			}
			if err == nil {
				checked.Store(&runtime)
				report.Version = runtime.Version()
				report.Capabilities = codexCapabilities(report.Version)
				report.Images = runtime.SupportsImages()
				if !quiet {
					fmt.Println(instancePrefix(a.ID) + preferenceSummary(prefs))
				}
			} else {
				checked.Store(nil)
			}
			return logReport(a.ID, report, err, quiet)
		}
		if a.ID == "" {
			c.Execute, c.Probe, c.NeedsProbe = execute, probe, needs
			continue
		}
		c.Runtimes[a.ID] = link.Runtime{Execute: execute, NeedsProbe: needs, Probe: probe}
	}
}

func codexCapabilities(version string) link.MemberCapabilities {
	return link.MemberCapabilities{
		PageRecovery:         codex.SupportsPageRecovery(version),
		RunningInput:         codex.SupportsRunningInput(version),
		PrivateNotifications: codex.SupportsPrivateNotifications(version),
		Materials:            codex.SupportsRoomMaterials(version),
		UnifiedDM:            codex.SupportsUnifiedDM(version),
	}
}

func instancePrefix(id string) string {
	if id == "" {
		return ""
	}
	return "[" + id + "] "
}
func logReport(id string, r link.Report, err error, quiet bool) link.Report {
	if err != nil {
		fmt.Fprintln(os.Stderr, instancePrefix(id)+err.Error())
		if r.Agent == "" {
			r.Agent = "codex"
		}
		r = link.Report{Agent: r.Agent, Failure: "preflight"}
		switch {
		case errors.Is(err, codex.ErrNetwork):
			r.Failure = "network"
		case errors.Is(err, errAccountChanged), errors.Is(err, codex.ErrLogin), errors.Is(err, claude.ErrLogin):
			r.Failure = "login"
		case errors.Is(err, claude.ErrRuntime), errors.Is(err, codex.ErrRuntimeTimeout), errors.Is(err, codex.ErrRuntime), errors.Is(err, codex.ErrCodeModeHost):
			r.Failure = "runtime"
		}
	}
	if !quiet || err != nil {
		fmt.Printf("%sinspection version=%q model=%q failure=%q\n", instancePrefix(id), r.Version, r.Model, r.Failure)
	}
	return r
}

func (a instance) checkClaude(ctx context.Context, full bool) (claude.Runtime, error) {
	var binary string
	if a.Binary != nil {
		binary = *a.Binary
	}
	return claude.Check(ctx, binary, *a.Credential, full)
}

func (a instance) claudeRuntime(root string, display progress, scope link.Scope, quiet bool) link.Runtime {
	var current atomic.Pointer[claude.Runtime]
	var changed func() bool
	probe := func(ctx context.Context, _ link.State) link.Report {
		report := link.Report{Agent: link.Claude}
		if a.Paused {
			report.Failure = "paused"
			return report
		}
		changed = claude.LoginChanged(*a.Credential)
		runtime, err := a.checkClaude(ctx, false)
		if err == nil {
			err = bindAccount(root, runtime.AccountFingerprint())
		}
		if err == nil {
			current.Store(&runtime)
			report.Model, report.Version, report.ModelOverride = claude.Model, claude.Version, a.Model != nil
		} else {
			current.Store(nil)
		}
		return logReport(a.ID, report, err, quiet)
	}
	execute := deviceExecutor(root, display, scope, func(j link.Job) (turnFactory, error) {
		runtime := current.Load()
		if runtime == nil || j.Runtime != a.ID || j.Backend != link.Claude || j.Model != claude.Model || j.Member == "" || !scope.Members {
			return nil, link.ErrAuthorization
		}
		return func(t deviceTurn, request string) opener {
			return claude.Factory{
				Runtime: *runtime, Request: request, Updates: t.updates,
				Continuing: j.Recovery != nil && j.Recovery.Released,
				Tools:      t.definitions(), Call: t.memberTool,
				Authorize: func(ctx context.Context) error {
					_, err := t.call(ctx, link.Event{Kind: "authorize", Call: j.Call})
					return err
				},
			}
		}, nil
	})
	return link.Runtime{Backend: link.Claude, Probe: probe, NeedsProbe: func() bool { return changed != nil && changed() }, Execute: execute}
}
