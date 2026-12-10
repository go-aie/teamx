//go:build linux

package srt

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/execution/command"
)

func TestCommandSRTCallerKillRecovery(t *testing.T) {
	if os.Getenv("TEAMX_COMMAND_TEST_CONFIG") == "" {
		t.Skip("actual Linux SRT and isolated unit required")
	}
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "call"), 0700); err != nil {
		t.Fatal(err)
	}
	child := exec.Command(os.Args[0], "-test.run=^TestCommandSRTPreparationRecovery$", "-test.timeout=60s")
	child.Env = append(os.Environ(), "TEAMX_COMMAND_RECOVERY_ROOT="+root, "TEAMX_COMMAND_RECOVERY_SIGKILL=1")
	_, err := child.CombinedOutput()
	var exited *exec.ExitError
	if !errors.As(err, &exited) {
		t.Fatal("caller was not killed", err)
	}
	status, ok := exited.Sys().(syscall.WaitStatus)
	if !ok || !status.Signaled() || status.Signal() != syscall.SIGKILL {
		t.Fatal("wrong caller termination", err)
	}
	data, err := os.ReadFile(filepath.Join(root, "observation.json"))
	if err != nil {
		t.Fatal(err)
	}
	var observation command.Observation
	if json.Unmarshal(data, &observation) != nil || observation.Phase != "running" {
		t.Fatal("original starting/running identity lost")
	}
	deadline := time.Now().Add(15 * time.Second)
	for !command.Recovered(root, observation) && time.Now().Before(deadline) {
		time.Sleep(30 * time.Millisecond)
	}
	if !command.Recovered(root, observation) {
		t.Fatal("restarted owner could not prove surviving reaper settlement")
	}
	t.Log("caller SIGKILL verified; original durable identity recovered only after surviving reaper settled")
}
