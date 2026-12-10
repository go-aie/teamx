//go:build linux

package srt

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/execution/command"
)

// Run against a protected extracted release and the current production helper.
// No real platform connection, model or service is used.
func TestCommandSRTContract(t *testing.T) {
	path := os.Getenv("TEAMX_COMMAND_TEST_CONFIG")
	if path == "" {
		t.Skip("set TEAMX_COMMAND_TEST_CONFIG for isolated Linux acceptance")
	}
	c, err := ReadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	base := t.TempDir()
	c.PrivateRoots = append(c.PrivateRoots, base)
	f := New(c)
	if err := f.Check(t.Context()); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(base, "space-a")
	other := filepath.Join(base, "space-b")
	for _, dir := range []string{root, other} {
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
	}
	helper, workload := os.Getenv("TEAMX_COMMAND_TEST_HELPER"), os.Getenv("TEAMX_COMMAND_TEST_WORKLOAD")
	run := f.Commands("user-a", "space-a", root, helper)
	request := func(args ...string) command.Request {
		dir, err := os.MkdirTemp(root, "call-")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
		return command.Request{Executable: workload, Args: args, Directory: dir, ReadPaths: []string{dir}, WritePaths: []string{dir},
			Environment: []string{"HOME=" + dir, "TMPDIR=" + dir, "SCION_TOKEN=sentinel", "SCION_PROXY=off", "MODEL_API_KEY=sentinel", "ALL_PROXY=broken", "NO_PROXY=*"}}
	}
	for _, code := range []int{0, 1, 5, 127, 143} {
		t.Run("exit-"+strconv.Itoa(code), func(t *testing.T) {
			r := run(t.Context(), request("exit", strconv.Itoa(code)))
			if !r.Settled || r.Failure != "" || r.Signal != "" || r.ExitCode != code {
				t.Fatal(r)
			}
		})
	}
	t.Run("native-signal", func(t *testing.T) {
		r := run(t.Context(), request("signal"))
		if !r.Settled || r.Failure != "" || r.Signal != "15" || r.ExitCode != -1 {
			t.Fatal(r)
		}
	})
	t.Run("binary-io", func(t *testing.T) {
		r := request("io")
		data := []byte{'a', 0, '\n', 255}
		var out, diagnostic bytes.Buffer
		r.Stdin, r.Stdout, r.Stderr = bytes.NewReader(data), &out, &diagnostic
		result := run(t.Context(), r)
		if result.ExitCode != 0 || result.Failure != "" || !bytes.Equal(data, out.Bytes()) || diagnostic.String() != "side\x00\n" {
			t.Fatal(result, out.Bytes(), diagnostic.Bytes())
		}
	})
	t.Run("escaped-descendant-with-open-output", func(t *testing.T) {
		r := request("descendant")
		var out bytes.Buffer
		r.Stdout = &out
		start := time.Now()
		result := run(t.Context(), r)
		if result.Failure != "" || result.ExitCode != 0 || out.String() != "parent-finished\n" || time.Since(start) > 5*time.Second {
			t.Fatal(result, time.Since(start), out.String())
		}
	})
	t.Run("cancel-unconsumed-input", func(t *testing.T) {
		r := request("hang")
		input, feed, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		defer input.Close()
		defer feed.Close()
		r.Stdin, r.Stdout = input, io.Discard
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		start := time.Now()
		result := run(ctx, r)
		if !result.Settled || time.Since(start) > 5*time.Second {
			t.Fatal(result, time.Since(start))
		}
	})
	t.Run("output-disconnect", func(t *testing.T) {
		r := request("flood")
		r.Stdout = rejectingCommandWriter{}
		start := time.Now()
		result := run(t.Context(), r)
		if !result.Settled || result.Failure == "" || time.Since(start) > 5*time.Second {
			t.Fatal(result, time.Since(start))
		}
	})
	t.Run("space-proc-fd-environment-denied", func(t *testing.T) {
		secret := filepath.Join(other, "credentials.json")
		if err := os.WriteFile(secret, []byte("other-space"), 0600); err != nil {
			t.Fatal(err)
		}
		r := request("boundary", secret, "/proc/1/root"+secret)
		var out, diagnostic bytes.Buffer
		r.Stdout, r.Stderr = &out, &diagnostic
		result := run(t.Context(), r)
		if result.Failure != "" || result.ExitCode != 0 || out.String() != "bounded\n" {
			t.Fatal(result, out.String(), diagnostic.String())
		}
	})
	t.Run("forged-private-receipt", func(t *testing.T) {
		r := request("forge")
		var out bytes.Buffer
		r.Stdout = &out
		result := run(t.Context(), r)
		if !result.Settled || out.String() == "injected\n" && result.Failure == "" || out.String() == "closed\n" && (result.Failure != "" || result.ExitCode != 0) {
			t.Fatal(result, out.String())
		}
	})
	t.Run("unauthenticated-receipt-rejected", func(t *testing.T) {
		// Fault injection only: run the production receipt parser with a fake
		// manager that emits a forged success. Real SRT boundaries are tested
		// above; this deliberately does not pass through deployment admission.
		fake := filepath.Join(base, "fake-runtime")
		module := filepath.Join(fake, "node_modules/@anthropic-ai/sandbox-runtime/dist")
		if err := os.MkdirAll(module, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(filepath.Dir(module), "package.json"), []byte(`{"type":"module"}`), 0600); err != nil {
			t.Fatal(err)
		}
		js := `export const SandboxManager = {
 initialize: async()=>{}, checkDependencies:()=>({errors:[],warnings:[]}),
 wrapWithSandbox: async()=>"printf forged-emitted; printf '%s' '{\"data\":\"{\\\"exit_code\\\":0}\",\"mac\":\"00\"}' >&3",
 cleanupAfterCommand: async()=>{}, reset: async()=>{}
};`
		if err := os.WriteFile(filepath.Join(module, "index.js"), []byte(js), 0600); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		result := command.RunSupervised(t.Context(), command.Launch{Helper: helper, Node: c.Node.Path, Runtime: fake,
			Supervisor: commandSupervisor, Temp: base, Directory: base, Environment: []string{"HOME=" + base}, Policy: []byte(`{}`)}, command.Request{Stdout: &out})
		if !result.Settled || result.Failure != "sandbox_supervision" || result.ExitCode != -1 || out.String() != "forged-emitted" {
			t.Fatal(result, out.String())
		}
	})
	t.Run("supervisor-sigkill-still-reaps", func(t *testing.T) {
		result := command.RunSupervised(t.Context(), command.Launch{Helper: helper, Node: c.Node.Path,
			Supervisor: `process.kill(process.pid, 'SIGKILL')`, Temp: base}, command.Request{})
		if !result.Settled || result.Failure == "" || result.ExitCode != -1 {
			t.Fatal(result)
		}
	})
	t.Run("policy-rejection", func(t *testing.T) {
		for _, path := range []string{root, other, base, "/tmp"} {
			r := request("exit", "0")
			r.ReadPaths = append(r.ReadPaths, path)
			result := run(t.Context(), r)
			if !result.Settled || result.Failure == "" {
				t.Fatal(path, result)
			}
		}
		r := request("exit", "0")
		r.Endpoints = []string{"https://unapproved.invalid"}
		if result := run(t.Context(), r); result.Failure == "" {
			t.Fatal(result)
		}
		r = request("exit", "0")
		r.Environment = append(r.Environment, "SCION_TLS_CA_FILE="+filepath.Join(other, "credentials.json"))
		if result := run(t.Context(), r); result.Failure == "" {
			t.Fatal("unprotected trust material accepted", result)
		}
	})
	t.Run("concurrent-spaces-and-socket-denial", func(t *testing.T) {
		a := request("boundary")
		bdir, err := os.MkdirTemp(other, "call-")
		if err != nil {
			t.Fatal(err)
		}
		b := command.Request{Executable: workload, Directory: bdir, ReadPaths: []string{bdir}, WritePaths: []string{bdir}}
		for _, path := range []string{filepath.Join(a.Directory, "secret"), filepath.Join(bdir, "secret")} {
			if err := os.WriteFile(path, []byte("private"), 0600); err != nil {
				t.Fatal(err)
			}
		}
		a.Args = []string{"boundary", filepath.Join(bdir, "secret")}
		b.Args = []string{"boundary", filepath.Join(a.Directory, "secret")}
		otherRun := f.Commands("user-b", "space-b", other, helper)
		results := make(chan command.Result, 2)
		go func() { results <- run(t.Context(), a) }()
		go func() { results <- otherRun(t.Context(), b) }()
		for range 2 {
			result := <-results
			if result.ExitCode != 0 || result.Failure != "" || !result.Settled {
				t.Fatal(result)
			}
		}
		socket := filepath.Join(other, "host.sock")
		listener, err := net.Listen("unix", socket)
		if err != nil {
			t.Fatal(err)
		}
		defer listener.Close()
		r := request("socket", socket)
		result := run(t.Context(), r)
		if result.ExitCode != 0 || result.Failure != "" {
			t.Fatal(result)
		}
	})
}

type rejectingCommandWriter struct{}

func (rejectingCommandWriter) Write([]byte) (int, error) {
	return 0, errors.New("synthetic disconnected output")
}
