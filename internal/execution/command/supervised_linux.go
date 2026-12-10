//go:build linux

package command

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const hostArg = "__teamx_command_host"
const childArg = "__teamx_command_child"

// Main handles only the private re-exec modes, before ordinary CLI assembly.
// The sandboxed child cannot inherit either host control descriptor.
func Main(args []string) bool {
	if len(args) != 1 || args[0] != hostArg && args[0] != childArg {
		return false
	}
	// Same-UID workloads must not inspect this process's /proc memory or FDs.
	if _, _, err := syscall.Syscall6(syscall.SYS_PRCTL, 4 /*PR_SET_DUMPABLE*/, 0, 0, 0, 0, 0); err != 0 {
		os.Exit(125)
	}
	if args[0] == hostArg {
		hostMain()
	} else {
		childMain()
	}
	os.Exit(0)
	return true
}

func RunSupervised(ctx context.Context, c Launch, r Request) Result {
	bad := Result{ExitCode: -1, Failure: "supervisor_start", Settled: true}
	data, err := json.Marshal(c)
	if err != nil {
		return bad
	}
	config, err := controlFile(data)
	if err != nil {
		return bad
	}
	defer config.Close()
	receipt, err := controlFile(nil)
	if err != nil {
		return bad
	}
	defer receipt.Close()
	observation := Observation{Phase: "starting"}
	recordFailed := false
	if Observed(ctx) {
		if c.RecoveryRoot == "" {
			return bad
		}
		dir, err := os.MkdirTemp(c.RecoveryRoot, "command-recovery-")
		if err != nil {
			return bad
		}
		_ = receipt.Close()
		observation.Receipt = filepath.Join(dir, "settled.json")
		receipt, err = os.OpenFile(observation.Receipt, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
		if err != nil {
			_ = os.RemoveAll(dir)
			return bad
		}
		defer receipt.Close()
		if f, err := os.Open(dir); err == nil {
			_ = f.Sync()
			_ = f.Close()
		}
		if err := observe(ctx, observation); err != nil {
			_ = os.RemoveAll(dir)
			return bad
		}
	}
	settled := func() {
		o := observation
		o.Phase = "settled"
		if observe(ctx, o) != nil {
			recordFailed = true
			return
		}
		if observation.Receipt != "" {
			_ = os.RemoveAll(filepath.Dir(observation.Receipt))
		}
	}
	use, cancel := context.WithCancel(ctx)
	defer cancel()
	ready, readyWriter, err := os.Pipe()
	if err != nil {
		settled()
		return bad
	}
	defer ready.Close()
	defer readyWriter.Close()
	cmd := exec.Command(c.Helper, hostArg)
	cmd.Env = []string{"PATH=/usr/bin:/bin", "LANG=C.UTF-8"}
	cmd.ExtraFiles = []*os.File{config, receipt, readyWriter}
	input, owned, err := inputFile(r.Stdin)
	if err != nil {
		settled()
		return bad
	}
	if owned {
		defer input.Close()
	}
	if input != nil {
		cmd.Stdin = input
	}
	if r.Stdout != nil {
		cmd.Stdout = cancelWriter{r.Stdout, cancel}
	}
	if r.Stderr != nil {
		cmd.Stderr = cancelWriter{r.Stderr, cancel}
	}
	if err := cmd.Start(); err != nil {
		settled()
		return bad
	}
	if Observed(ctx) {
		observation.Phase, observation.PID = "running", cmd.Process.Pid
		observation.BootID, observation.StartTime, err = processIdentity(cmd.Process.Pid)
		if err != nil || observe(ctx, observation) != nil {
			recordFailed = true
			cancel()
		}
	}
	_ = readyWriter.Close()
	done, watched := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(watched)
		// Do not deliver cancellation before the reaper has installed signal
		// handling. Cancellation during Go runtime startup is otherwise fatal.
		var b [1]byte
		if _, err := io.ReadFull(ready, b[:]); err != nil {
			return
		}
		select {
		case <-use.Done():
			_ = cmd.Process.Signal(syscall.SIGTERM)
		case <-done:
		}
	}()
	err = cmd.Wait() // includes all parent-side output copies
	close(done)
	_ = ready.Close()
	<-watched
	var result Result
	_, _ = receipt.Seek(0, 0)
	if json.NewDecoder(io.LimitReader(receipt, 4096)).Decode(&result) != nil || !result.Settled {
		// A killed/corrupt host reaper gives no proof of proxy/descendant
		// settlement. Retain this Call, credentials and admission capacity.
		select {}
	}
	if err != nil && result.Failure == "" {
		result.Failure = "supervisor_io"
	}
	settled()
	if recordFailed {
		result.Failure = "preparation_record"
	}
	return result
}

func readLaunch(fd uintptr) (Launch, error) {
	f := os.NewFile(fd, "command-config")
	defer f.Close()
	var c Launch
	err := json.NewDecoder(io.LimitReader(f, 1<<20)).Decode(&c)
	return c, err
}

func writeResult(fd uintptr, r Result) {
	f := os.NewFile(fd, "command-result")
	boot, start, err := processIdentity(os.Getpid())
	if err != nil {
		// Missing identity cannot become durable permission to recover.
		r.Settled = false
	}
	_ = json.NewEncoder(f).Encode(settlementReceipt{Result: r, PID: os.Getpid(), BootID: boot, StartTime: start})
	_ = f.Sync()
	_ = f.Close()
}

func childMain() {
	syscall.CloseOnExec(3)
	c, err := readLaunch(4)
	r := Result{ExitCode: -1, Failure: "command_start"}
	if err == nil {
		cmd := exec.Command(c.Executable, c.Args...)
		cmd.Dir, cmd.Env = c.Directory, os.Environ() // env -i from the trusted SRT supervisor
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		// os/exec closes both control descriptors in the actual workload.
		err = cmd.Run()
		if cmd.ProcessState != nil {
			r.Failure = ""
			s := cmd.ProcessState.Sys().(syscall.WaitStatus)
			if s.Signaled() {
				r.Signal = strconv.Itoa(int(s.Signal()))
			} else {
				r.ExitCode = s.ExitStatus()
			}
		} else if err == nil {
			r.Failure = "command_status"
		}
	}
	// SRT's trusted in-sandbox relays can retain FD copies. A workload may
	// write those copies via /proc, but cannot read this consumed pipe's
	// per-command key or our non-dumpable memory to authenticate a forgery.
	data, _ := json.Marshal(r)
	mac := hmac.New(sha256.New, []byte(c.ReceiptKey))
	_, _ = mac.Write(data)
	f := os.NewFile(3, "native-status")
	_ = json.NewEncoder(f).Encode(struct {
		Data string `json:"data"`
		MAC  string `json:"mac"`
	}{string(data), hex.EncodeToString(mac.Sum(nil))})
	_ = f.Close()
}

func hostMain() {
	syscall.CloseOnExec(4)
	// A separate process owns subreaping. Never change the server's global
	// wait semantics or reap another concurrent Call's descendants.
	if _, _, err := syscall.Syscall6(syscall.SYS_PRCTL, 36 /*PR_SET_CHILD_SUBREAPER*/, 1, 0, 0, 0, 0); err != 0 {
		os.Exit(125)
	}
	signals := make(chan os.Signal, 2)
	signal.Notify(signals, syscall.SIGTERM, syscall.SIGINT)
	ready := os.NewFile(5, "reaper-ready")
	_, _ = ready.Write([]byte{1})
	_ = ready.Close()
	c, err := readLaunch(3)
	r := Result{ExitCode: -1, Failure: "supervisor_start", Settled: true}
	if err != nil {
		writeResult(4, r)
		return
	}
	// The caller can disappear during preparation. The surviving reaper owns
	// supervisor scratch cleanup as well as descendant/proxy settlement.
	if c.RecoveryRoot != "" {
		defer os.RemoveAll(c.Temp)
	}
	data, _ := json.Marshal(c)
	config, err := controlFile(data)
	if err != nil {
		writeResult(4, r)
		return
	}
	defer config.Close()
	receipt, err := controlFile(nil)
	if err != nil {
		writeResult(4, r)
		return
	}
	defer receipt.Close()
	cmd := exec.Command(c.Node, "--input-type=module", "-e", c.Supervisor)
	cmd.Env = []string{"PATH=" + filepath.Dir(c.Node) + ":/usr/bin:/bin", "LANG=C.UTF-8", "TMPDIR=" + c.Temp}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	cmd.ExtraFiles = []*os.File{config, receipt}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
	if err = cmd.Start(); err != nil {
		writeResult(4, r)
		return
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err = <-done:
	case <-signals:
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		select {
		case err = <-done:
		case <-time.After(2 * time.Second):
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			err = <-done
		}
	}
	// All orphaned descendants, including setsid/forked proxies, are now ours.
	// Kill and reap recursively until the kernel proves ECHILD. No timeout may
	// turn an unconfirmed cleanup into permission to release credentials.
	for {
		var status syscall.WaitStatus
		_, waitErr := syscall.Wait4(-1, &status, syscall.WNOHANG, nil)
		if errors.Is(waitErr, syscall.ECHILD) {
			break
		}
		paths, _ := filepath.Glob("/proc/self/task/*/children")
		for _, path := range paths {
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				continue
			}
			for _, word := range strings.Fields(string(data)) {
				pid, e := strconv.Atoi(word)
				if e == nil {
					_ = syscall.Kill(pid, syscall.SIGKILL)
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	_, _ = receipt.Seek(0, 0)
	r = Result{}
	if json.NewDecoder(io.LimitReader(receipt, 4096)).Decode(&r) != nil {
		r = Result{ExitCode: -1, Failure: "supervisor_receipt"}
	}
	if err != nil && r.Failure == "" {
		r.Failure = "supervisor_exit"
	}
	r.Settled = true
	writeResult(4, r)
}
