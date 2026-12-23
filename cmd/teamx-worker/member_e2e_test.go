//go:build e2e && (darwin || linux)

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/builtin/agents/codex"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
	"github.com/go-aie/teamx/internal/hostboot"
	"github.com/go-aie/teamx/internal/persistence"
)

// Measure application bodies at the device, including retries and wait time.
// The harness never writes message content, credentials or native IDs to logs.
type memberMeter struct{ http.RoundTripper }

func (m memberMeter) RoundTrip(r *http.Request) (*http.Response, error) {
	kind := strings.TrimPrefix(r.URL.Path, link.Prefix)
	if kind == "operation" {
		b, err := r.GetBody()
		if err != nil {
			return nil, err
		}
		var event link.Event
		err = json.NewDecoder(b).Decode(&event)
		b.Close()
		if err != nil {
			return nil, err
		}
		kind = event.Kind
	}
	start := time.Now()
	resp, err := m.RoundTripper.RoundTrip(r)
	if err != nil {
		if r.Context().Err() == nil {
			fmt.Printf("wire %s %d 0 0 %d\n", kind, r.ContentLength, time.Since(start).Microseconds())
		}
		return nil, err
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, link.MaxTransfer+1))
	resp.Body.Close()
	fmt.Printf("wire %s %d %d %d %d\n", kind, r.ContentLength, len(data), resp.StatusCode, time.Since(start).Microseconds())
	if err != nil {
		return nil, err
	}
	resp.Body = io.NopCloser(bytes.NewReader(data))
	return resp, nil
}

// Stop between native process settlement and the executor's receipt save.
// The controller kills only this disposable device, with no tools left behind.
type beforeReceiptFactory struct {
	agent.Factory
	checkpoint func()
}

func (f beforeReceiptFactory) Open(ctx context.Context, l agent.Launch, resume bool) (agent.Component, error) {
	c, err := f.Factory.Open(ctx, l, resume)
	if err != nil {
		return c, err
	}
	return beforeReceiptComponent{c.(agent.PageComponent), f.checkpoint}, nil
}

type beforeReceiptComponent struct {
	agent.PageComponent
	checkpoint func()
}

func (c beforeReceiptComponent) Close(ctx context.Context) error {
	if err := c.PageComponent.Close(ctx); err != nil {
		return err
	}
	c.checkpoint()
	return nil
}

func TestRemoteCodexMemberDevice(t *testing.T) {
	if os.Getenv("TEAMX_R0A_MODEL") != "1" {
		t.Skip("isolated real Codex device")
	}
	in := json.NewDecoder(os.Stdin)
	var config struct {
		Root, Key, Interrupt, Inspect, Reaped string
		Observe, AfterBoot                    bool
		Boundary, Crash, BeforeReceipt        bool
	}
	if in.Decode(&config) != nil || !filepath.IsAbs(config.Root) || len(config.Key) < 26 {
		t.Fatal("device configuration")
	}
	if config.Inspect != "" {
		// Independent controller channel, never a new connection with a revoked key.
		lock, err := lockDevice(config.Root)
		if err != nil {
			t.Fatal(err)
		}
		defer lock.Close()
		var rec receipt
		if persistence.ReadJSON(filepath.Join(config.Root, link.Fingerprint(config.Inspect), "receipt.json"), &rec, 4<<20) != nil || !rec.Done || rec.Failed || link.Digest(rec.Result) != link.Digest(agent.TurnResult{StopReason: "end_turn"}) {
			t.Fatal("missing minimal receipt")
		}
		fmt.Print("EXIT_RECEIPT ")
		json.NewEncoder(os.Stdout).Encode(link.Event{Kind: "finish", Operation: rec.Operation, Request: rec.Request, Result: rec.Result})
		var end string
		_ = in.Decode(&end)
		return
	}
	host, err := os.Hostname()
	if err != nil {
		t.Fatal(err)
	}
	u, err := user.Current()
	if err != nil {
		t.Fatal(err)
	}
	hello := link.Hello{Host: link.Fingerprint(u.Username + "@" + host), OS: runtime.GOOS, Arch: runtime.GOARCH, Protocol: link.Protocol, MaxWorkers: 1, Capability: link.MemberCapability, Adapter: "codex/v1"}
	fmt.Print("DEVICE ")
	json.NewEncoder(os.Stdout).Encode(struct {
		Device string
		Hello  link.Hello
	}{link.Fingerprint(config.Key), hello})
	var conn struct {
		Origin      string
		Certificate []byte
		Scope       link.Scope
	}
	if in.Decode(&conn) != nil || !conn.Scope.Valid() || conn.Scope.Member == "" || !strings.HasPrefix(conn.Origin, "https://127.0.0.1:") {
		t.Fatal("member grant")
	}
	cert, err := x509.ParseCertificate(conn.Certificate)
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(cert)
	transport := &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}
	defer transport.CloseIdleConnections()
	hello.Scope = conn.Scope
	root := config.Root
	lock, err := lockDevice(root)
	if err != nil {
		t.Fatal(err)
	}
	defer lock.Close()
	if config.AfterBoot {
		var rec receipt
		path := filepath.Join(root, link.Fingerprint(conn.Scope.Member), "receipt.json")
		if persistence.ReadJSON(path, &rec, 4<<20) != nil || rec.Done {
			t.Fatal("missing pending device receipt")
		}
		if sameHost, sameBoot := rec.Boot.CompareCurrent(); !sameHost || sameBoot {
			t.Fatal("requires a different boot of the original Mac")
		}
	}
	var checked atomic.Pointer[codex.CheckedRuntime]
	client := link.Connector{Hello: hello, Origin: conn.Origin, Key: config.Key, Session: rand.Text(), Client: &http.Client{Transport: memberMeter{transport}, Timeout: 15 * time.Second}}
	client.Probe = func(ctx context.Context) link.Report {
		binary, auth := codex.Paths()
		v, err := codex.Preflight(ctx, binary, auth)
		if err != nil {
			t.Errorf("preflight: %v", err)
			return link.Report{Agent: "codex", Failure: "preflight"}
		}
		checked.Store(&v)
		return link.Report{Agent: "codex", Version: v.Version(), Model: codex.Model}
	}
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	go func() { var end string; _ = in.Decode(&end); stop() }()

	mode := os.Getenv("TEAMX_R0C4_MODE")
	execute := scopedExecutor(root, &checked, progress{quiet: true, emit: func(string) {}}, conn.Scope, func(v *codex.CheckedRuntime, d deviceTurn, request string) agent.Factory {
		f := v.MeasuredMemberFactory(mode, request, func(ctx context.Context, call, body string) (string, error) {
			r, e := d.call(ctx, link.Event{Kind: "cli", Call: call, Args: []string{"send"}, Input: body})
			return r.Output, e
		})
		if config.BeforeReceipt && config.Crash {
			return beforeReceiptFactory{f, func() {
				fmt.Println("CHECKPOINT", link.Fingerprint(d.progress.id))
				<-ctx.Done()
			}}
		}
		return f
	})
	client.Recover = func(turn link.Turn) (agent.TurnResult, error) {
		if config.BeforeReceipt && !config.Crash {
			if err := checkMissingMemberEvidence(root, conn.Scope.Member, turn); err != nil {
				t.Error(err)
				return agent.TurnResult{}, link.ErrUnsettled
			}
		}
		r, err := recoverMember(root, conn.Scope.Member, turn, config.Reaped)
		if config.Reaped != "" || config.AfterBoot {
			if err == nil || err.Error() != "worker_turn_failed" {
				t.Error("missing interrupted execution receipt")
			}
			return r, err
		}
		if config.Interrupt != "" && !config.Crash {
			var rec receipt
			path := filepath.Join(root, link.Fingerprint(conn.Scope.Member), "receipt.json")
			if !errors.Is(err, link.ErrUnsettled) || persistence.ReadJSON(path, &rec, 4<<20) != nil || rec.Operation != turn.ID || rec.Request != turn.Request || rec.Done {
				t.Error("unexpected device settlement")
			}
			if _, sameBoot := rec.Boot.CompareCurrent(); runtime.GOOS == "darwin" && !sameBoot {
				t.Error("device restart lost original boot identity")
			}
			fmt.Println("UNSETTLED", link.Fingerprint(turn.ID))
		}
		return r, err
	}
	client.Execute = func(ctx context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
		if (config.BeforeReceipt || config.Interrupt != "" || config.AfterBoot) && !config.Crash {
			t.Error("replayed work without exit receipt")
			return agent.TurnResult{}, link.ErrUnsettled
		}
		var bodyHash string
		var cancelled bool
		result, err := execute(ctx, j, func(ctx context.Context, e link.Event) (link.Reply, error) {
			if e.Kind == "proof" {
				bodyHash = link.Fingerprint(e.Body)
			}
			reply, err := send(ctx, e)
			if config.Crash && e.Kind == config.Interrupt && err == nil && reply.Failure == "" {
				if config.Observe {
					if e.Kind == "cli" {
						ws := filepath.Join(root, link.Fingerprint(j.Member), "workspace")
						if _, err := os.Stat(filepath.Join(ws, "started")); err != nil {
							return link.Reply{}, errors.New("missing command start")
						}
						if _, err := os.Stat(filepath.Join(ws, "finished")); !os.IsNotExist(err) {
							return link.Reply{}, errors.New("expected unfinished command")
						}
						fmt.Println("native command started before publication")
					}
					// Force a bounded descendant outside the device and app-server
					// process groups even when the model only sends text.
					child := exec.Command("/bin/sleep", "3")
					child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
					if err := child.Start(); err != nil {
						return link.Reply{}, err
					}
					fmt.Println("REAP_CHECKPOINT", link.Fingerprint(j.ID), reapedRequest(j.Member, j.Binding.Generation, link.Digest(j)), child.Process.Pid)
				} else {
					fmt.Println("CHECKPOINT", link.Fingerprint(j.ID))
				}
				<-ctx.Done()
				return link.Reply{}, ctx.Err()
			}
			if config.Boundary && e.Kind == "page" && reply.Page == nil && (reply.Failure == context.Canceled.Error() || errors.Is(err, context.Canceled)) {
				cancelled = true
			}
			return reply, err
		})
		dir := filepath.Join(root, link.Fingerprint(j.Member))
		if cancelled {
			var rec receipt
			if err == nil || bodyHash != "" || result.StopReason != "" || checked.Load().Factory(nil).CheckReset(filepath.Join(dir, "sessions", j.Binding.Generation)) != nil ||
				persistence.ReadJSON(filepath.Join(dir, "receipt.json"), &rec, 4<<20) != nil || rec.Operation != j.ID || rec.Request != link.Digest(j) || !rec.Done || !rec.Failed {
				t.Error("cancelled job did not settle on the original operation")
			}
			return result, err
		}
		if err != nil {
			t.Errorf("member turn: %v", err)
			return result, err
		}
		digest, err := codex.MemberThread(filepath.Join(dir, "sessions", j.Binding.Generation), j.Binding, j.Call, bodyHash, result.StopReason == "end_turn", mode == "combined" || mode == "inject")
		if err != nil {
			t.Error("native checkpoint", err)
			return result, err
		}
		var rec receipt
		saved, e := client.Recover(link.Turn{ID: j.ID, Request: link.Digest(j)})
		if e != nil || link.Digest(saved) != link.Digest(result) || persistence.ReadJSON(filepath.Join(dir, "receipt.json"), &rec, 4<<20) != nil || rec.Request != link.Digest(j) || !rec.Done || rec.Failed {
			t.Error("device checkpoint or receipt mismatch")
			return result, link.ErrProtocol
		}
		// The first successful receive pins the thread even across device process restarts.
		file := filepath.Join(root, "thread.digest")
		if j.Resume {
			data, err := os.ReadFile(file)
			if err != nil || string(data) != digest {
				t.Error("thread changed")
				return result, link.ErrProtocol
			}
		} else if err := os.WriteFile(file, []byte(digest), 0600); err != nil {
			return result, err
		}
		if config.Crash && config.Interrupt == "" {
			fmt.Println("CHECKPOINT", link.Fingerprint(j.ID))
			<-ctx.Done()
			return result, ctx.Err()
		}
		return result, nil
	}
	client.OnReceipt = func(turn link.Turn, ok bool) {
		if !ok || turn.Assignment != "" {
			t.Error("finish rejected")
			stop()
			return
		}
		fmt.Println("JOIN", link.Fingerprint(turn.ID))
	}
	if err := client.Run(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

// Bind the out-of-band observation to the exact local receipt and directory.
func reapedRequest(member, generation, request string) string {
	return link.Digest([]string{member, generation, request})
}

func recoverMember(root, member string, turn link.Turn, reaped string) (agent.TurnResult, error) {
	dir := filepath.Join(root, link.Fingerprint(member))
	path := filepath.Join(dir, "receipt.json")
	var rec receipt
	if turn.Assignment != "" || turn.Request == "" || persistence.ReadJSON(path, &rec, 4<<20) != nil || rec.Operation != turn.ID || rec.Request != turn.Request {
		return agent.TurnResult{}, link.ErrUnsettled
	}
	if rec.Done {
		return rec.outcome()
	}
	if !turn.Reconcile || rec.Failed || rec.Failure != "" || link.Digest(rec.Result) != link.Digest(agent.TurnResult{}) {
		return agent.TurnResult{}, link.ErrUnsettled
	}
	if !filepath.IsLocal(rec.Generation) || rec.Generation == "." || filepath.Base(rec.Generation) != rec.Generation {
		return agent.TurnResult{}, link.ErrUnsettled
	}
	session := filepath.Join("sessions", rec.Generation)
	if reaped != "" {
		// Only the isolated test controller supplies this after all descendants exit.
		// Quarantine the interrupted native state. Keep Room's publication.
		if reaped != reapedRequest(member, rec.Generation, rec.Request) {
			return agent.TurnResult{}, link.ErrUnsettled
		}
		if _, sameBoot := rec.Boot.CompareCurrent(); runtime.GOOS == "darwin" && !sameBoot {
			return agent.TurnResult{}, link.ErrUnsettled
		}
	} else {
		// A joined native result takes precedence even if the host rebooted.
		binding, err := codex.MemberExit(filepath.Join(dir, session), turn.Request)
		if err == nil {
			if link.MemberKey(binding) != member {
				return agent.TurnResult{}, link.ErrUnsettled
			}
			rec.Result = agent.TurnResult{StopReason: "end_turn"}
			fmt.Println("reconstructed minimal member receipt from settled native checkpoint")
		} else if sameHost, sameBoot := rec.Boot.CompareCurrent(); !sameHost || sameBoot {
			return agent.TurnResult{}, link.ErrUnsettled
		}
	}
	if rec.Result.StopReason != "end_turn" {
		owner, err := os.OpenRoot(dir)
		if err != nil {
			return agent.TurnResult{}, link.ErrUnsettled
		}
		defer owner.Close()
		if err := owner.Remove(filepath.Join(session, "native", "auth.json")); err != nil && !os.IsNotExist(err) {
			return agent.TurnResult{}, link.ErrUnsettled
		}
		rec.Failed, rec.Failure = true, "worker_turn_failed"
	}
	rec.Done, rec.Boot = true, nil
	if err := persistence.NewWriter(persistence.DefaultOperations()).Save(path, rec, 4<<20); err != nil {
		return agent.TurnResult{}, link.ErrUnsettled
	}
	return rec.outcome()
}

// Withhold the disposable rollout during recovery, then restore exactly
// those bytes. Neither an unrelated request nor a missing file may finish.
func checkMissingMemberEvidence(root, member string, turn link.Turn) error {
	dir := filepath.Join(root, link.Fingerprint(member))
	path := filepath.Join(dir, "receipt.json")
	var before, after receipt
	if persistence.ReadJSON(path, &before, 4<<20) != nil || before.Done || before.Operation != turn.ID || before.Request != turn.Request {
		return errors.New("expected the incomplete original receipt")
	}
	wrong := turn
	wrong.Request = link.Fingerprint("another request")
	if _, err := recoverMember(root, member, wrong, ""); !errors.Is(err, link.ErrUnsettled) {
		return errors.New("accepted wrong request")
	}
	files, err := filepath.Glob(filepath.Join(dir, "sessions", "*", "native", "sessions", "*", "*", "*", "rollout-*.jsonl"))
	if err != nil || len(files) != 1 {
		return errors.New("expected a single history")
	}
	original := files[0]
	if err := os.Rename(original, original+".held"); err != nil {
		return err
	}
	_, blocked := recoverMember(root, member, turn, "")
	if err := os.Rename(original+".held", original); err != nil {
		return err
	}
	if !errors.Is(blocked, link.ErrUnsettled) || persistence.ReadJSON(path, &after, 4<<20) != nil || link.Digest(before) != link.Digest(after) {
		return errors.New("wrongly completed without evidence")
	}
	fmt.Println("unrelated request and missing evidence rejected, original restored")
	return nil
}

func TestReapedMemberReceipt(t *testing.T) {
	t.Run("observer", func(t *testing.T) { checkInterruptedReceipt(t, false) })
	if runtime.GOOS == "darwin" {
		t.Run("previous boot", func(t *testing.T) { checkInterruptedReceipt(t, true) })
	}
}

func checkInterruptedReceipt(t *testing.T, reboot bool) {
	root, member, gen := t.TempDir(), rand.Text(), rand.Text()
	turn := link.Turn{ID: rand.Text(), Request: link.Fingerprint(rand.Text()), Reconcile: true}
	dir := filepath.Join(root, link.Fingerprint(member))
	native := filepath.Join(dir, "sessions", gen, "native")
	if err := os.MkdirAll(native, 0700); err != nil {
		t.Fatal(err)
	}
	login := filepath.Join(native, "auth.json")
	if err := os.WriteFile(login, []byte("temporary"), 0600); err != nil {
		t.Fatal(err)
	}
	rec := receipt{Operation: turn.ID, Request: turn.Request, Generation: gen, Boot: hostboot.Current()}
	if err := persistence.NewWriter(persistence.DefaultOperations()).Save(filepath.Join(dir, "receipt.json"), rec, 4<<20); err != nil {
		t.Fatal(err)
	}
	for _, evidence := range []string{"", reapedRequest(member, "other", turn.Request), reapedRequest(member, gen, "other")} {
		if _, err := recoverMember(root, member, turn, evidence); !errors.Is(err, link.ErrUnsettled) {
			t.Fatal("released without matching exit evidence")
		}
		if _, err := os.Stat(login); err != nil {
			t.Fatal("removed login before settlement")
		}
	}
	evidence := reapedRequest(member, gen, turn.Request)
	if reboot {
		if rec.Boot == nil {
			t.Fatal("missing host boot identity")
		}
		// Simulate a prior boot of this same Mac. Never reboot a test host.
		rec.Boot.ID = "0265A7C8-73AA-4AF3-8D43-C49034F24768"
		if err := persistence.NewWriter(persistence.DefaultOperations()).Save(filepath.Join(dir, "receipt.json"), rec, 4<<20); err != nil {
			t.Fatal(err)
		}
		evidence = ""
	}
	// After the first save, a lost finish response needs no new observer.
	for _, evidence := range []string{evidence, ""} {
		r, err := recoverMember(root, member, turn, evidence)
		if err == nil || err.Error() != "worker_turn_failed" || r.StopReason != "" {
			t.Fatal("lost interrupted result")
		}
		if _, err := os.Stat(login); !os.IsNotExist(err) {
			t.Fatal("retained temporary login")
		}
	}
}
