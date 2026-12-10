//go:build linux

package command

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

func TestRecoveredRequiresExactSettlementIdentity(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(root, "command-recovery-")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "settled.json")
	// A live unrelated process occupies the recorded PID, as after PID reuse.
	process := exec.Command("sleep", "30")
	if err := process.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = process.Process.Kill(); _ = process.Wait() }()
	boot, start, err := processIdentity(process.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	o := Observation{Phase: "running", PID: process.Process.Pid, BootID: boot, StartTime: start, Receipt: path}
	write := func(value any) {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	r := settlementReceipt{Result: Result{Settled: true}, PID: o.PID, BootID: boot, StartTime: start}
	write(r)
	if Recovered(root, o) {
		t.Fatal("live exact reaper released")
	}
	o.StartTime = "1" // simulated prior incarnation; never signal this PID
	if Recovered(root, o) {
		t.Fatal("another incarnation's receipt accepted")
	}
	r.StartTime = o.StartTime
	write(r)
	if !Recovered(root, o) {
		t.Fatal("settled prior incarnation blocked by reused PID")
	}
	if err := process.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatal("recovery signaled reused PID", err)
	}
	for _, value := range []any{
		Result{Settled: true}, // old/unbound or truncated record
		settlementReceipt{Result: Result{Settled: true}, PID: o.PID + 1, BootID: boot, StartTime: o.StartTime},
		settlementReceipt{Result: Result{Settled: true}, PID: o.PID, BootID: "other-boot", StartTime: o.StartTime},
		settlementReceipt{Result: Result{Settled: false}, PID: o.PID, BootID: boot, StartTime: o.StartTime},
	} {
		write(value)
		if Recovered(root, o) {
			t.Fatal("missing or mismatched proof released", value)
		}
	}
	write(r)
	o.Phase, o.PID, o.BootID, o.StartTime = "starting", 0, "", ""
	if Recovered(root, o) {
		t.Fatal("spawn/record gap guessed settled")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if Recovered(root, o) {
		t.Fatal("missing receipt guessed settled")
	}
}
