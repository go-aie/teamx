//go:build linux

package srt

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/execution/command"
)

func TestCommandSRTPreparationRecovery(t *testing.T) {
	manifest := os.Getenv("TEAMX_COMMAND_TEST_CONFIG")
	if manifest == "" {
		t.Skip("set TEAMX_COMMAND_TEST_CONFIG for actual Linux SRT")
	}
	c, err := ReadConfig(manifest)
	if err != nil {
		t.Fatal(err)
	}
	root := os.Getenv("TEAMX_COMMAND_RECOVERY_ROOT")
	if root != "" {
		c.PrivateRoots = append(c.PrivateRoots, root)
		dir := filepath.Join(root, "call")
		ctx := command.WithObserver(context.Background(), func(o command.Observation) error {
			data, _ := json.Marshal(o)
			f, err := os.OpenFile(filepath.Join(root, "observation.json"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
			if err != nil {
				return err
			}
			_, err = f.Write(data)
			if err == nil {
				err = f.Sync()
			}
			_ = f.Close()
			if err == nil && o.Phase == "running" {
				if os.Getenv("TEAMX_COMMAND_RECOVERY_SIGKILL") == "1" {
					_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
					select {}
				}
				os.Exit(0)
			} // abrupt caller loss; reaper survives
			return err
		})
		factory := New(c)
		if err := factory.Check(t.Context()); err != nil {
			t.Fatal(err)
		}
		result := factory.Commands("user", "space", root, os.Getenv("TEAMX_COMMAND_TEST_HELPER"))(ctx, command.Request{Executable: os.Getenv("TEAMX_COMMAND_TEST_WORKLOAD"), Args: []string{"sleep"}, Directory: dir, WritePaths: []string{dir}, Environment: []string{"HOME=" + dir, "TMPDIR=" + dir}})
		t.Fatal("caller-loss fixture did not exit", result)
	}
	root = t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "call"), 0700); err != nil {
		t.Fatal(err)
	}
	child := exec.Command(os.Args[0], "-test.run=^TestCommandSRTPreparationRecovery$", "-test.v")
	child.Env = append(os.Environ(), "TEAMX_COMMAND_RECOVERY_ROOT="+root)
	if data, err := child.CombinedOutput(); err != nil {
		t.Fatal(err, string(data))
	}
	data, err := os.ReadFile(filepath.Join(root, "observation.json"))
	if err != nil {
		t.Fatal(err)
	}
	var o command.Observation
	if json.Unmarshal(data, &o) != nil || o.Phase != "running" || o.PID <= 0 || o.BootID == "" || o.StartTime == "" {
		t.Fatal("missing trusted identity", string(data))
	}
	if command.Recovered(root, o) {
		t.Fatal("live reaper accepted as settled")
	}
	deadline := time.Now().Add(10 * time.Second)
	for !command.Recovered(root, o) && time.Now().Before(deadline) {
		time.Sleep(30 * time.Millisecond)
	}
	if !command.Recovered(root, o) {
		t.Fatal("settled orphan reaper not recoverable", o)
	}
	if err := os.Chmod(root, 0755); err != nil {
		t.Fatal(err)
	}
	if command.Recovered(root, o) {
		t.Fatal("untrusted temporary root accepted during recovery")
	}
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	// A missing or damaged receipt must never be replaced by PID disappearance.
	if err := os.WriteFile(o.Receipt, []byte("{}"), 0600); err != nil {
		t.Fatal(err)
	}
	if command.Recovered(root, o) {
		t.Fatal("missing settlement proof accepted")
	}
	t.Log("abrupt caller exit: durable running identity retained; orphan reaper settled; restart observed receipt; missing proof refused")
}
