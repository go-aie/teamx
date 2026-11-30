package dsh

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

func TestProcessObservationGraceRequiresReadyAndResets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		failure := errors.New("cannot inspect owned DSH processes: timeout")
		denied := false
		row := processIdentity{pid: 42, group: 42, started: "original"}
		p := &process{cmd: &exec.Cmd{Process: &os.Process{Pid: 42}}, waitDone: make(chan struct{}), owned: map[int]processIdentity{},
			inspect: func() (map[int]processIdentity, error) {
				if denied {
					return nil, failure
				}
				return map[int]processIdentity{42: row}, nil
			}}
		denied = true
		if err := p.Ready(); !errors.Is(err, failure) || observationRetry(err) {
			t.Fatal("startup received grace", err)
		}
		denied = false
		if err := p.Ready(); err != nil {
			t.Fatal(err)
		}
		denied = true
		if err := p.Check(); !observationRetry(err) {
			t.Fatal(err)
		}
		time.Sleep(observationGrace - time.Millisecond)
		if err := p.Check(); !observationRetry(err) {
			t.Fatal("window expired early", err)
		}
		denied = false
		if err := p.Check(); err != nil {
			t.Fatal(err)
		}
		denied = true
		if err := p.Check(); !observationRetry(err) {
			t.Fatal("successful sample did not reset window", err)
		}
		time.Sleep(observationGrace)
		if err := p.Check(); observationRetry(err) || !errors.Is(err, ErrUnavailable) || !errors.Is(err, failure) {
			t.Fatal("persistent unknown was not fatal", err)
		}
		denied = false
		row.started = "reused"
		if err := p.Check(); err == nil || observationRetry(err) {
			t.Fatal("identity loss received grace", err)
		}
		denied = true
		close(p.waitDone)
		if err := p.Check(); err == nil || observationRetry(err) || !strings.Contains(err.Error(), "root exited") {
			t.Fatal("confirmed root exit received observation grace", err)
		}
	})
}

func TestObservationFailureWaitsBeforePromptAndPreservesActiveWork(t *testing.T) {
	opts := fixtureOptions(t)
	observer := opts.inspect
	var denied atomic.Bool
	opts.inspect = func() (map[int]processIdentity, error) {
		if denied.Load() {
			return nil, errors.New("temporary observation timeout")
		}
		return observer()
	}
	s := openFixture(t, opts)
	denied.Store(true)
	done := make(chan error, 1)
	go func() { _, err := s.Run(t.Context(), "hello"); done <- err }()
	select {
	case err := <-done:
		t.Fatal("prompt was admitted while observation was unknown", err)
	case <-time.After(250 * time.Millisecond):
	}
	s.mu.Lock()
	disabled := s.disabled
	s.mu.Unlock()
	if disabled != nil {
		t.Fatal("transient failure disabled Session", disabled)
	}
	denied.Store(false)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	go func() { _, err := s.Run(t.Context(), "hold"); done <- err }()
	waitFor(t, func() bool { result, active := s.Activity(); return active && strings.Contains(result.Text, "started") })
	denied.Store(true)
	time.Sleep(250 * time.Millisecond)
	select {
	case err := <-done:
		t.Fatal("transient failure cancelled active work", err)
	default:
	}
	denied.Store(false)
	// A normal protocol close still owns cancellation and settlement.
	if err := s.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestSystemCleanupPreservesFirstCause(t *testing.T) {
	opts := fixtureOptions(t)
	s := openFixture(t, opts)
	done := make(chan error, 1)
	go func() { _, err := s.Run(t.Context(), "ignore-cancel"); done <- err }()
	waitFor(t, func() bool { result, active := s.Activity(); return active && strings.Contains(result.Text, "started") })
	first := errors.New("continuous process observation failed")
	s.disable(first)
	err := <-done
	if !errors.Is(err, first) || !strings.Contains(err.Error(), "ACP cancellation did not settle") {
		t.Fatal("cleanup replaced its initiating cause", err)
	}
}

func TestFailedOpenRetainsTransportAndSafeExitDiagnostic(t *testing.T) {
	opts := fixtureOptions(t)
	opts.ToolEnv["TEAMX_DSH_MODE"] = "open-eof"
	s, err := Open(t.Context(), opts)
	if s != nil || !errors.Is(err, ErrTransportClosed) || !errors.Is(err, io.EOF) || !strings.Contains(err.Error(), "initialize") || !strings.Contains(err.Error(), "exit status 7") {
		t.Fatal(s, err)
	}
	for _, secret := range []string{"secret-fixture-key", "private-command", "private-prompt"} {
		if strings.Contains(err.Error(), secret) {
			t.Fatal("open diagnostic exposed private output")
		}
	}
	if err := CheckReset(opts.StateDir); err != nil {
		t.Fatal("failed open did not settle", err)
	}
	if err := CheckResume(opts.StateDir); err == nil {
		t.Fatal("failed open authorized resume")
	}
}
