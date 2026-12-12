//go:build darwin || linux

package local

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/computer"
	"github.com/go-aie/teamx/internal/persistence"
)

// Re-exec the test binary as a real, bidirectional stdio peer.
func TestMain(m *testing.M) {
	if len(os.Args) < 2 || os.Args[1] != "--profile" {
		os.Exit(m.Run())
	}
	if os.Getenv("DSH_CUA_CONSENT") != "elicit" || os.Getenv("DSH_HOME") != os.Getenv("HOME") {
		os.Exit(1)
	}
	in := bufio.NewScanner(os.Stdin)
	out := json.NewEncoder(os.Stdout)
	for in.Scan() {
		var q struct {
			ID     int
			Method string
			Params struct {
				Name      string
				Arguments struct{ Code string }
			}
		}
		if json.Unmarshal(in.Bytes(), &q) != nil {
			os.Exit(2)
		}
		result := object{}
		switch q.Method {
		case "initialize":
			result["protocolVersion"] = revision
		case "tools/list":
			var tools []object
			for _, name := range []string{reference, "cua_run_code", "cua_reset"} {
				tools = append(tools, object{"name": name, "inputSchema": object{"type": "object"}})
			}
			result["tools"] = tools
		case "tools/call":
			code := q.Params.Arguments.Code
			text := "ok"
			if strings.Contains(code, "getCapabilities") {
				text = `{"locked":false,"permissions":{"accessibility":true,"screenRecording":true}}`
			} else if q.Params.Name != reference {
				f, _ := os.OpenFile("../../calls", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
				fmt.Fprintln(f, q.Params.Name)
				_ = f.Close()
				switch code {
				case "exit":
					os.Exit(3)
				case "block":
					time.Sleep(time.Minute)
				case "oversize":
					text = strings.Repeat("x", computer.ResponseLimit)
				case "wrong":
					q.ID++
				case "ask":
					_ = out.Encode(object{"jsonrpc": "2.0", "id": 42, "method": "elicitation/create", "params": object{"message": "App?", "requestedSchema": object{"properties": object{"decision": object{"enum": []string{sessionConsent, "Always allow"}}}}}})
					if !in.Scan() || !strings.Contains(in.Text(), sessionConsent) || strings.Contains(in.Text(), "Always allow") {
						os.Exit(4)
					}
				}
			}
			result["content"] = []object{{"type": "text", "text": text}}
		default:
			continue
		}
		_ = out.Encode(object{"jsonrpc": "2.0", "id": q.ID, "result": result})
	}
	os.Exit(0)
}

func device(t *testing.T, root string, confirm Confirm) *Device {
	t.Helper()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	d, err := Open(t.Context(), root, binary, confirm)
	if err != nil {
		t.Fatal(err)
	}
	return d
}
func begin(t *testing.T, d *Device, space string) *Turn {
	t.Helper()
	b := computer.Binding{Owner: computer.Owner{InstallationID: "i", OwnerID: "owner", ComputerID: space}, Member: computer.Member{AgentID: space, MembershipID: "generation"}, Service: "service", Lease: "1"}
	b.Member.RoomID = "room"
	b.Member.RoomInstance = "instance"
	turn, err := d.Begin(t.Context(), b, computer.Scope{Session: "session", Turn: "1"}, func() bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := turn.Stop(context.Background()); err != nil {
			t.Error(err)
		}
	})
	return turn
}
func call(t *Turn, code string) computer.Call {
	args, _ := json.Marshal(object{"code": code})
	return computer.Call{Scope: t.scope, ID: t.binding.Member.AgentID + "-id", Arguments: args, Tool: "cua_run_code", ContractDigest: t.device.contract.Digest}
}
func yes(context.Context, computer.Binding, computer.Scope, string) bool { return true }
func count(t *testing.T, root string, n int) {
	data, _ := os.ReadFile(filepath.Join(root, "calls"))
	if strings.Count(string(data), "\n") != n {
		t.Fatalf("calls=%q want %d", data, n)
	}
}
func TestComputerLocalLease(t *testing.T) {
	root := t.TempDir()
	var prompts []string
	a := begin(t, device(t, root, func(_ context.Context, _ computer.Binding, _ computer.Scope, s string) bool {
		prompts = append(prompts, s)
		return true
	}), "a")
	b := begin(t, device(t, root, yes), "b")
	q := call(a, "ask")
	if _, err := a.Call(t.Context(), q); err != nil || strings.Join(prompts, ",") != ",App?" {
		t.Fatal(err, prompts)
	}
	if _, err := b.Call(t.Context(), call(b, "busy")); !computer.Is(err, computer.Busy) {
		t.Fatal(err)
	}
	if _, err := a.Call(t.Context(), q); !computer.Is(err, computer.Stale) {
		t.Fatal(err)
	}
	if _, err := a.Call(t.Context(), call(a, "changed")); !computer.Is(err, computer.Invalid) {
		t.Fatal(err)
	}
	count(t, root, 1)
	if err := a.Stop(t.Context()); err != nil || !absent(a.dir()) || !absent(a.device.active()) {
		t.Fatal("release", err)
	}
	if _, err := a.Call(t.Context(), q); err == nil {
		t.Fatal("stale turn")
	}
}
func TestComputerLocalFailure(t *testing.T) {
	for _, code := range []string{"block", "wrong", "exit", "oversize", "ask", "save"} {
		t.Run(code, func(t *testing.T) {
			root := t.TempDir()
			d := device(t, root, func(_ context.Context, _ computer.Binding, _ computer.Scope, s string) bool { return s == "" })
			a := begin(t, d, "a")
			if code == "save" {
				ops := persistence.DefaultOperations()
				rename := ops.Rename
				ops.Rename = func(from, to string) error {
					if strings.Contains(to, "receipts") && !absent(to) {
						return os.ErrPermission
					}
					return rename(from, to)
				}
				d.writer = persistence.NewWriter(ops)
			}
			if code == "block" {
				go func() {
					select {
					case <-a.done:
						return
					case <-time.After(2 * time.Second):
						_ = os.WriteFile(filepath.Join(root, "STOP"), nil, 0600)
					}
				}()
			}
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			if _, err := a.Call(ctx, call(a, code)); !computer.Is(err, computer.Unknown) {
				t.Fatal(err)
			}
			if err := a.Stop(ctx); err != nil {
				t.Fatal(err)
			}
			if absent(d.active()) || !absent(a.dir()) {
				t.Fatal("unfenced or retained Home")
			}
			b := begin(t, device(t, root, yes), "a")
			if _, err := b.Call(ctx, call(b, code)); err == nil {
				t.Fatal("unexpected replay")
			}
			count(t, root, 1)
		})
	}
}
func TestComputerLocalDenied(t *testing.T) {
	root := t.TempDir()
	n := 0
	a := begin(t, device(t, root, func(context.Context, computer.Binding, computer.Scope, string) bool { n++; return false }), "a")
	for range 2 {
		if _, err := a.Call(t.Context(), call(a, "deny")); err == nil {
			t.Fatal("accepted")
		}
	}
	if n != 1 {
		t.Fatal(n)
	}
	count(t, root, 0)
}

func TestComputerLocalCrashReview(t *testing.T) {
	root := t.TempDir()
	d := device(t, root, yes)
	a := begin(t, d, "a")
	q := call(a, "exit")
	if _, err := a.Call(t.Context(), q); !computer.Is(err, computer.Unknown) {
		t.Fatal(err)
	}
	if err := a.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	restarted := device(t, root, yes)
	if !restarted.Status(nil).Unknown {
		t.Fatal("missing recovery barrier")
	}
	if err := os.WriteFile(filepath.Join(root, "reviewed-"+a.lease.Lease), nil, 0600); err != nil {
		t.Fatal(err)
	}
	if s := restarted.Status(nil); s.Reason != "" {
		t.Fatal(s)
	}
	b := begin(t, restarted, "a")
	if _, err := b.Call(t.Context(), q); !computer.Is(err, computer.Unknown) {
		t.Fatal(err)
	}
	count(t, root, 1)
}

// Both the desktop owner and its CUA peer run out of process. Simulate
// abrupt loss of the owner without calling Stop or any test cleanup.
func TestComputerLocalProcessCrash(t *testing.T) {
	if root := os.Getenv("TEAMX_TEST_LOCAL_CRASH_ROOT"); root != "" {
		a := begin(t, device(t, root, yes), "space-one")
		if _, err := a.Call(t.Context(), call(a, "once")); err != nil {
			t.Fatal(err)
		}
		fmt.Println("held")
		_, _ = bufio.NewReader(os.Stdin).ReadByte()
		os.Exit(0)
	}
	root := t.TempDir()
	b := begin(t, device(t, root, yes), "space-two")
	binary, _ := os.Executable()
	cmd := exec.CommandContext(t.Context(), binary, "-test.run=^TestComputerLocalProcessCrash$")
	cmd.Env = append(os.Environ(), "TEAMX_TEST_LOCAL_CRASH_ROOT="+root)
	in, _ := cmd.StdinPipe()
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || line != "held\n" {
		t.Fatal(line, err)
	}
	if _, err := b.Call(t.Context(), call(b, "conflict")); !computer.Is(err, computer.Busy) {
		t.Fatal(err)
	}
	_ = in.Close()
	if err := cmd.Wait(); err != nil {
		t.Fatal(err)
	}
	fresh := device(t, root, yes)
	if !fresh.Status(nil).Unknown {
		t.Fatal("crashed owner silently released")
	}
	again := begin(t, fresh, "space-one")
	if _, err := again.Call(t.Context(), call(again, "once")); !computer.Is(err, computer.Stale) {
		t.Fatal("crash replay")
	}
	count(t, root, 1)
}

func TestComputerLocalLateConsentAndAdmissionFailure(t *testing.T) {
	for _, mode := range []string{"late", "pending", "revoked"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			entered, reply := make(chan struct{}), make(chan struct{})
			d := device(t, root, func(_ context.Context, _ computer.Binding, _ computer.Scope, _ string) bool {
				close(entered)
				<-reply
				return true
			})
			if mode == "pending" {
				ops := persistence.DefaultOperations()
				rename := ops.Rename
				ops.Rename = func(from, to string) error {
					if filepath.Base(filepath.Dir(to)) == "receipts" {
						return os.ErrPermission
					}
					return rename(from, to)
				}
				d.writer = persistence.NewWriter(ops)
			}
			a := begin(t, d, "a")
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			result := make(chan error, 1)
			go func() { _, err := a.Call(ctx, call(a, "one")); result <- err }()
			select {
			case <-entered:
			case <-time.After(5 * time.Second):
				close(reply)
				t.Fatal("no prompt")
			}
			_, busy := a.Call(ctx, call(a, "another"))
			if mode == "late" {
				cancel()
			}
			if mode == "revoked" {
				a.cancel()
			}
			close(reply)
			if !computer.Is(busy, computer.Busy) {
				t.Fatal("parallel call admitted", busy)
			}
			if err := <-result; err == nil || computer.Is(err, computer.Unknown) {
				t.Fatal("expected pre-dispatch refusal", err)
			}
			if err := a.Stop(t.Context()); err != nil {
				t.Fatal(err)
			}
			count(t, root, 0)
		})
	}
}

func TestComputerLocalStopAndAuthenticatedRecovery(t *testing.T) {
	root := t.TempDir()
	d := device(t, root, yes)
	a := begin(t, d, "one")
	if _, err := a.Call(t.Context(), call(a, "exit")); !computer.Is(err, computer.Unknown) {
		t.Fatal(err)
	}
	if err := a.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := EmergencyStop(root); err != nil {
		t.Fatal(err)
	}
	restarted := device(t, root, yes)
	if err := restarted.Recover(func() bool { return false }); err == nil || restarted.Status(nil).Reason != "stopped" {
		t.Fatal("failed confirmation released stop")
	}
	if err := restarted.Recover(func() bool { return true }); err != nil || restarted.Status(nil).Reason != "" {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "reviews", a.lease.Lease+".json")); err != nil {
		t.Fatal(err)
	}
	count(t, root, 1)
}

func TestComputerLocalMonitorUnavailable(t *testing.T) {
	root := t.TempDir()
	d := device(t, root, yes)
	d.monitor = func(*Turn) bool { return false }
	a := begin(t, d, "one")
	if _, err := a.Call(t.Context(), call(a, "input")); !computer.Is(err, computer.Unavailable) {
		t.Fatal(err)
	}
	if d.Status(a).Reason != "locked" {
		t.Fatal("missing desktop failure")
	}
	count(t, root, 0)
}
