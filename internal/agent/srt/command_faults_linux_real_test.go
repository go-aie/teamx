//go:build linux

package srt

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/execution/command"
)

// All fault signals target descendants of this invocation's trusted reaper.
// Run only in an isolated, externally bounded unit, never a daily service.
func TestCommandSRTFaultCombinations(t *testing.T) {
	path := os.Getenv("TEAMX_COMMAND_TEST_CONFIG")
	if path == "" {
		t.Skip("actual Linux SRT and isolated unit required")
	}
	c, err := ReadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	if err := os.Chmod(base, 0700); err != nil {
		t.Fatal(err)
	}
	c.PrivateRoots = append(c.PrivateRoots, base)
	f := New(c)
	if err := f.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	helper, workload := os.Getenv("TEAMX_COMMAND_TEST_HELPER"), os.Getenv("TEAMX_COMMAND_TEST_WORKLOAD")
	type call struct {
		root, dir   string
		run         command.Run
		request     command.Request
		observation chan command.Observation
		result      chan command.Result
		cancel      context.CancelFunc
	}
	newCall := func(space, member, mode string, denied ...string) *call {
		t.Helper()
		root := filepath.Join(base, space, "private")
		dir := filepath.Join(base, space, member)
		for _, p := range []string{root, dir} {
			if err := os.MkdirAll(p, 0700); err != nil {
				t.Fatal(err)
			}
		}
		return &call{root: root, dir: dir, run: f.WorkspaceCommands("owner-"+space, space, root, helper, dir),
			request:     command.Request{Executable: workload, Args: append([]string{mode}, denied...), Directory: dir, WritePaths: []string{dir}, Environment: []string{"HOME=" + dir, "TMPDIR=" + dir}},
			observation: make(chan command.Observation, 1), result: make(chan command.Result, 1)}
	}
	start := func(v *call) {
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		v.cancel = cancel
		t.Cleanup(cancel)
		ctx = command.WithObserver(ctx, func(o command.Observation) error {
			if o.Phase == "running" {
				v.observation <- o
			}
			return nil
		})
		go func() { v.result <- v.run(ctx, v.request) }()
	}
	waitStarted := func(v *call) command.Observation {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(filepath.Join(v.dir, "started")); err == nil {
				return <-v.observation
			}
			select {
			case r := <-v.result:
				t.Fatal("workload not started", r)
			default:
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("workload readiness timed out")
		return command.Observation{}
	}
	finish := func(v *call) command.Result {
		t.Helper()
		select {
		case r := <-v.result:
			if !r.Settled {
				t.Fatal("unsettled command returned", r)
			}
			return r
		case <-time.After(10 * time.Second):
			t.Fatal("fault did not settle")
		}
		return command.Result{}
	}
	release := func(v *call) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(v.dir, "continue"), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("two-spaces-four-members-one-cancel", func(t *testing.T) {
		var calls []*call
		for _, space := range []string{"a", "b"} {
			for _, member := range []string{"one", "two"} {
				calls = append(calls, newCall(space, member, "hold"))
			}
		}
		for _, v := range calls {
			if err := os.WriteFile(filepath.Join(v.dir, "secret"), []byte("private"), 0600); err != nil {
				t.Fatal(err)
			}
			for _, peer := range calls {
				if peer != v {
					v.request.Args = append(v.request.Args, filepath.Join(peer.dir, "secret"))
				}
			}
			start(v)
		}
		for _, v := range calls {
			waitStarted(v)
		}
		calls[0].cancel()
		if r := finish(calls[0]); r.ExitCode == 0 && r.Signal == "" && r.Failure == "" {
			t.Fatal("cancellation reported success", r)
		}
		for _, v := range calls[1:] {
			select {
			case r := <-v.result:
				t.Fatal("peer cancellation affected another member", r)
			default:
			}
			release(v)
			if r := finish(v); r.ExitCode != 0 || r.Signal != "" || r.Failure != "" {
				t.Fatal(r)
			}
		}
	})
	for _, fault := range []string{"supervisor", "proxy"} {
		t.Run(fault+"-failure-no-write-replay", func(t *testing.T) {
			mode := "write-hang"
			if fault == "proxy" {
				mode = "proxy-fault"
			}
			v := newCall("fault-"+fault, "member", mode)
			start(v)
			o := waitStarted(v)
			pids := commandDescendants(o.PID)
			killed := false
			for _, pid := range pids {
				name, _ := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "comm"))
				args, _ := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
				match := fault == "proxy" && strings.TrimSpace(string(name)) == "socat" && strings.Contains(string(args), "claude-http-")
				if fault == "supervisor" {
					data, _ := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "cmdline"))
					match = strings.Contains(string(data), "--input-type=module")
				}
				if match {
					if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
						t.Fatal(err)
					}
					killed = true
					if fault == "supervisor" {
						break
					}
				}
			}
			if !killed {
				t.Fatal("targeted fault process not found", fault, pids)
			}
			if fault == "proxy" {
				release(v)
			}
			r := finish(v)
			if r.ExitCode == 0 && r.Failure == "" && r.Signal == "" {
				t.Fatal("fault reported success", r)
			}
			if fault == "supervisor" {
				data, err := os.ReadFile(filepath.Join(v.dir, "effect"))
				if err != nil || string(data) != "once\n" || r.Failure == "" {
					t.Fatal("unknown write replayed or hidden", r, err, string(data))
				}
			}
			if fault == "proxy" && (r.Failure != "sandbox_supervision" || r.ExitCode != -1) {
				t.Fatal("dead isolation relay disguised as business exit", r)
			}
			if children := commandDescendants(o.PID); len(children) != 0 {
				t.Fatal("reaper descendants remain", children)
			}
			entries, err := os.ReadDir(v.root)
			if err != nil || len(entries) != 0 {
				t.Fatal("settled private receipts retained", entries, err)
			}
			data, _ := json.Marshal(r)
			t.Log(fault, string(data), "settled; write outcome inspected without replay")
		})
	}
}

func commandDescendants(parent int) []int {
	var result []int
	paths, _ := filepath.Glob(filepath.Join("/proc", strconv.Itoa(parent), "task/*/children"))
	for _, path := range paths {
		data, _ := os.ReadFile(path)
		for _, word := range strings.Fields(string(data)) {
			pid, err := strconv.Atoi(word)
			if err == nil {
				result = append(result, pid)
				result = append(result, commandDescendants(pid)...)
			}
		}
	}
	return result
}
