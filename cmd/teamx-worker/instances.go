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

	"github.com/go-aie/teamx/builtin/agents/codex"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/persistence"
	"github.com/pelletier/go-toml/v2"
)

type instance struct {
	ID      string  `toml:"id"`
	Backend string  `toml:"backend"`
	Home    *string `toml:"home"`
	Binary  *string `toml:"binary"`
	Model   *string `toml:"model"`
	Effort  *string `toml:"model_reasoning_effort"`
	Paused  bool    `toml:"paused"`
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
	for _, a := range config.Agents {
		if !link.ValidRuntime(a.ID) || seen[a.ID] || a.Backend != "codex" {
			return nil, fmt.Errorf("%s 实例 ID 无效或重复，或后端不受支持，请用唯一的小写 ID 和 backend = \"codex\"", path)
		}
		seen[a.ID] = true
		for _, p := range []*string{a.Home, a.Binary} {
			if p == nil {
				continue
			}
			if tail, ok := strings.CutPrefix(*p, "~/"); ok {
				*p = filepath.Join(home, tail)
			}
			if !filepath.IsAbs(*p) {
				return nil, fmt.Errorf("%s 的 home 和 binary 须为绝对路径或以 ~/ 开头", a.ID)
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
		return fmt.Errorf("实例账号已变化，请恢复原登录或为新账号使用其他 ID。%w", codex.ErrLogin)
	}
	return nil
}

func configureInstances(c *link.Connector, instances []instance, root string, display progress, quiet bool) {
	if instances == nil {
		instances = []instance{{}}
	} else {
		c.Runtimes = map[string]link.Runtime{}
		c.OnIncompatible = func() {
			fmt.Fprintln(os.Stderr, "请先升级 TeamX 服务端以启用实例清单，当前仅核对旧回执。")
		}
		if len(instances) == 0 {
			fmt.Fprintln(os.Stderr, "实例列表为空，仅核对旧回执。")
		}
	}
	for _, a := range instances {
		dir := runtimeRoot(root, a.ID)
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
		c.Runtimes[a.ID] = link.Runtime{Execute: execute, NeedsProbe: needs, Probe: func(ctx context.Context) link.Report { return probe(ctx, link.State{ModelPreferences: true}) }}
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
		r = link.Report{Agent: "codex", Failure: "preflight"}
		switch {
		case errors.Is(err, codex.ErrNetwork):
			r.Failure = "network"
		case errors.Is(err, codex.ErrLogin):
			r.Failure = "login"
		case errors.Is(err, codex.ErrRuntimeTimeout), errors.Is(err, codex.ErrRuntime), errors.Is(err, codex.ErrCodeModeHost):
			r.Failure = "runtime"
		}
	}
	if !quiet || err != nil {
		fmt.Printf("%sinspection version=%q model=%q failure=%q\n", instancePrefix(id), r.Version, r.Model, r.Failure)
	}
	return r
}
