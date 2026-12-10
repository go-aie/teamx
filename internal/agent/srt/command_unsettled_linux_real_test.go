//go:build linux

package srt

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/execution/command"
)

func TestCommandSRTMissingSettlementRetainsCaller(t *testing.T) {
	manifest := os.Getenv("TEAMX_COMMAND_TEST_CONFIG")
	if manifest == "" {
		t.Skip("actual Linux SRT and externally bounded isolated unit required")
	}
	if root := os.Getenv("TEAMX_COMMAND_UNSETTLED_CHILD"); root != "" {
		c, err := ReadConfig(manifest)
		if err != nil {
			t.Fatal(err)
		}
		c.PrivateRoots = append(c.PrivateRoots, root)
		f := New(c)
		if err := f.Check(t.Context()); err != nil {
			t.Fatal(err)
		}
		ctx := command.WithObserver(context.Background(), func(o command.Observation) error {
			data, _ := json.Marshal(o)
			return os.WriteFile(filepath.Join(root, "observation.json"), data, 0600)
		})
		dir := filepath.Join(root, "call")
		defer os.Remove(filepath.Join(root, "credential-held"))
		result := f.Commands("owner", "space", root, os.Getenv("TEAMX_COMMAND_TEST_HELPER"))(ctx, command.Request{Executable: os.Getenv("TEAMX_COMMAND_TEST_WORKLOAD"), Args: []string{"write-hang"}, Directory: dir, WritePaths: []string{dir}, Environment: []string{"HOME=" + dir, "TMPDIR=" + dir}})
		t.Fatal("unproven settlement returned", result)
	}
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "call"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "credential-held"), []byte("synthetic"), 0600); err != nil {
		t.Fatal(err)
	}
	child := exec.Command(os.Args[0], "-test.run=^TestCommandSRTMissingSettlementRetainsCaller$", "-test.timeout=60s")
	child.Env = append(os.Environ(), "TEAMX_COMMAND_UNSETTLED_CHILD="+root)
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- child.Wait() }()
	var descendants []int
	identities := map[int]string{}
	defer func() {
		for _, pid := range descendants {
			if identity := commandTestStartTime(pid); identity != "" && identity == identities[pid] {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
		_ = child.Process.Kill()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("isolated caller did not exit")
		}
	}()
	var o command.Observation
	deadline := time.Now().Add(15 * time.Second)
	for {
		data, _ := os.ReadFile(filepath.Join(root, "observation.json"))
		_ = json.Unmarshal(data, &o)
		_, started := os.Stat(filepath.Join(root, "call/started"))
		if o.Phase == "running" && started == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("tracked command never started")
		}
		time.Sleep(20 * time.Millisecond)
	}
	descendants = commandDescendants(o.PID)
	for _, pid := range descendants {
		identities[pid] = commandTestStartTime(pid)
	}
	if err := syscall.Kill(o.PID, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		t.Fatal("caller released unknown command", err)
	case <-time.After(700 * time.Millisecond):
	}
	if command.Recovered(root, o) {
		t.Fatal("reaper disappearance substituted for settlement")
	}
	if _, err := os.Stat(filepath.Join(root, "credential-held")); err != nil {
		t.Fatal("credentials released", err)
	}
	data, err := os.ReadFile(filepath.Join(root, "call/effect"))
	if err != nil || string(data) != "once\n" {
		t.Fatal("unknown write changed/replayed", err, string(data))
	}
	data, _ = os.ReadFile(filepath.Join(root, "observation.json"))
	var after command.Observation
	if json.Unmarshal(data, &after) != nil || after != o {
		t.Fatal("original running responsibility cleared")
	}
	t.Log("SIGKILL reaper: caller and synthetic credential retained; missing receipt denied; write inspected once; external test teardown only")
}

func commandTestStartTime(pid int) string {
	data, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return ""
	}
	end := strings.LastIndexByte(string(data), ')')
	if end < 0 {
		return ""
	}
	fields := strings.Fields(string(data[end+1:]))
	if len(fields) < 20 {
		return ""
	}
	return fields[19]
}
