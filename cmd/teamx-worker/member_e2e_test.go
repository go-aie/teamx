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
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/builtin/agents/codex"
	link "github.com/go-aie/teamx/internal/collaboration/workerlink"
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
		Root, Key                      string
		Boundary, Crash, BeforeReceipt bool
	}
	if in.Decode(&config) != nil || !filepath.IsAbs(config.Root) || len(config.Key) < 26 {
		t.Fatal("device configuration")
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
	execute := scopedExecutor(root, &checked, progress{quiet: true, emit: func(string) {}}, conn.Scope, func(v *codex.CheckedRuntime, d deviceTurn) agent.Factory {
		f := v.MeasuredMemberFactory(mode, func(ctx context.Context, call, body string) (string, error) {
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
	client.Recover = func(id, assignment string) (agent.TurnResult, error) {
		if assignment != "" {
			return agent.TurnResult{}, link.ErrProtocol
		}
		r, err := recoverTurn(root, id, conn.Scope.Member)
		if config.BeforeReceipt && !config.Crash {
			var rec receipt
			path := filepath.Join(root, link.Fingerprint(conn.Scope.Member), "receipt.json")
			if !errors.Is(err, link.ErrUnsettled) || persistence.ReadJSON(path, &rec, 4<<20) != nil || rec.Operation != id || rec.Request == "" || rec.Done {
				t.Error("missing incomplete original device receipt")
			}
			fmt.Println("UNSETTLED", link.Fingerprint(id))
		}
		return r, err
	}
	client.Execute = func(ctx context.Context, j link.Job, send link.Send) (agent.TurnResult, error) {
		if config.BeforeReceipt && !config.Crash {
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
		saved, e := client.Recover(j.ID, "")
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
		if config.Crash {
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
