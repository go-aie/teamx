package local

import (
	"bufio"
	"context"
	"encoding/base64"
	"net"
	"testing"
	"time"
)

func TestMacMonitorProgress(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	turn := &Turn{device: &Device{}, ctx: ctx, cancel: cancel}
	turn.held.Store(true)
	turn.pending.Store(true)
	turn.browserCall.Store(true)
	turn.confirming.Store(true)
	reader, writer := net.Pipe()
	defer reader.Close()
	defer writer.Close()
	reader.SetReadDeadline(time.Now().Add(5 * time.Second))
	go func() { defer writer.Close(); turn.writeMonitor(writer, "member\nroom") }()
	lines := bufio.NewScanner(reader)
	expect := func(want string) {
		t.Helper()
		if !lines.Scan() || lines.Text() != want {
			t.Fatalf("want %q, got %q (%v)", want, lines.Text(), lines.Err())
		}
	}
	expect(base64.StdEncoding.EncodeToString([]byte("member\nroom")))
	expect("browser_confirming")
	turn.confirming.Store(false)
	expect("browser_running")
	turn.pending.Store(false)
	expect("waiting")
	turn.browserCall.Store(false)
	turn.confirming.Store(true)
	turn.pending.Store(true)
	expect("confirming")
	turn.confirming.Store(false)
	expect("confirm_or_running")
	cancel()
	if lines.Scan() || lines.Err() != nil {
		t.Fatalf("monitor still running: %v", lines.Err())
	}
}
