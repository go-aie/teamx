package room

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/mark3labs/mcp-go/mcp"
)

func TestInputPreparationCancellationReleasesOnlyUndeliveredPage(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		t.Run(map[bool]string{false: "cancel", true: "timeout"}[timeout], func(t *testing.T) {
			h, p, svc, id := platformReaderFixture(t)
			receivePlatform(t, p, storedGitLab(id, "pending", "events", "7", "42", "saved text"))
			s := startPlatformReader(t, h, p, svc, 1)
			ref := streamFor(t, s, "saved text")
			ctx, cancel := context.WithCancel(h.ctx)
			defer cancel()
			cause, reason := error(context.Canceled), "input_preparation_canceled"
			if timeout {
				cause, reason = context.DeadlineExceeded, "input_preparation_timeout"
			}
			svc.materialAttachments = &materialAttachments{checkInbox: func(context.Context, ServiceInfo, attachmentReader, []materialNotice) error {
				cancel()
				return cause
			}}
			args, _ := json.Marshal(map[string]any{"stream_ref": ref})
			_, _, release, err := s.readStream(ctx, "failed-call", args)
			if release != nil {
				release()
			}
			if !errors.Is(err, cause) {
				t.Fatal(err)
			}
			state, err := p.repository.State(s.execution)
			if err != nil || len(state.Attempts) != 1 || state.Attempts[0].Phase != "failed_before_output" || state.Attempts[0].Failure != reason || state.Used != 0 || s.confirmationError() != nil {
				t.Fatal("undelivered page did not settle", state, err)
			}
			pending, err := p.repository.PendingStream(s.execution, ref)
			if err != nil || len(pending) != 1 {
				t.Fatal("failed preparation consumed input", pending, err)
			}
			// Retry gets a new page. Failed preparations retain their material
			// reservations; a request retry cannot renew the turn's budget.
			svc.materialAttachments = nil
			body, _, release, err := s.readStream(h.ctx, "retry-call", args)
			if release != nil {
				release()
			}
			if err != nil {
				t.Fatal(err)
			}
			after, _ := p.repository.State(s.execution)
			if len(after.Attempts) != 2 || after.Attempts[1].Phase != "awaiting_confirmation" || after.MaterialBytes != state.MaterialBytes || after.MaterialNanos != state.MaterialNanos {
				t.Fatal("retry renewed the material budget", after)
			}
			digest, err := inputBodyDigest([]byte(body.Content[0].(mcp.TextContent).Text))
			if err != nil {
				t.Fatal(err)
			}
			if err = s.receiveGroupBodies(h.ctx, "retry-call", []string{digest}); err != nil || s.confirmationError() != nil {
				t.Fatal("verified retry did not settle", err, s.confirmationError())
			}
			pending, err = p.repository.PendingStream(s.execution, ref)
			if err != nil || len(pending) != 0 {
				t.Fatal(pending, err)
			}
		})
	}
}

func TestInputPreparationClosingAfterPrepareReleasesUndeliveredPage(t *testing.T) {
	for _, gate := range []string{"turn", "service", "restart"} {
		t.Run(gate, func(t *testing.T) {
			h, p, svc, id := platformReaderFixture(t)
			receivePlatform(t, p, storedGitLab(id, "pending", "events", "7", "42", "saved text"))
			s := startPlatformReader(t, h, p, svc, 1)
			ref := streamFor(t, s, "saved text")
			turn, cancel := context.WithCancel(h.ctx)
			defer cancel()
			s.executionContext = turn
			// Close the execution after the preparation check, while its owner
			// can still commit the prepared body. The next validation sees closing.
			svc.materialAttachments = &materialAttachments{checkInbox: func(context.Context, ServiceInfo, attachmentReader, []materialNotice) error {
				switch gate {
				case "turn":
					cancel()
				case "service":
					svc.closing.Store(true)
				case "restart":
					svc.restarting.Store(true)
				}
				return nil
			}}
			args, _ := json.Marshal(map[string]any{"stream_ref": ref})
			body, _, release, err := s.readStream(h.ctx, "closing-call", args)
			if release != nil {
				release()
			}
			if body != nil || !errors.Is(err, ErrClosing) {
				t.Fatal("closing read handed off output", body, err)
			}
			state, err := p.repository.State(s.execution)
			if err != nil || len(state.Attempts) != 1 {
				t.Fatal(state, err)
			}
			a := state.Attempts[0]
			if a.ResultDigest == "" || a.Phase != "failed_before_output" || a.Failure != "input_preparation_closing" || state.Used != 0 || s.finishDelivery() != nil {
				t.Fatal("prepared page did not settle", state, s.confirmationError())
			}
			pending, err := p.repository.PendingStream(s.execution, ref)
			if err != nil || len(pending) != 1 {
				t.Fatal("closing consumed input", pending, err)
			}
			s.receiptMu.Lock()
			diagnostic := s.readErr
			s.receiptMu.Unlock()
			if !errors.Is(diagnostic, ErrClosing) || !strings.Contains(diagnostic.Error(), "stage=validate") || !strings.Contains(diagnostic.Error(), "reason=closing") {
				t.Fatal("missing closing diagnostic", diagnostic)
			}
		})
	}
}

func TestInputPreparationFailurePreservesSafeTerminalDiagnostic(t *testing.T) {
	h, p, svc, id := platformReaderFixture(t)
	receivePlatform(t, p, storedGitLab(id, "pending", "events", "7", "42", "saved text"))
	s := startPlatformReader(t, h, p, svc, 1)
	ref := streamFor(t, s, "saved text")
	cause := errors.New("private provider body secret=never-publish")
	svc.materialAttachments = &materialAttachments{checkInbox: func(context.Context, ServiceInfo, attachmentReader, []materialNotice) error { return cause }}
	args, _ := json.Marshal(map[string]any{"stream_ref": ref})
	_, _, release, err := s.readStream(h.ctx, "failed-call", args)
	if release != nil {
		release()
	}
	if !errors.Is(err, cause) {
		t.Fatal(err)
	}
	state, _ := p.repository.State(s.execution)
	diagnostic := s.confirmationError()
	if !errors.Is(diagnostic, cause) || !errors.Is(diagnostic, inputstream.ErrBusy) || !strings.Contains(diagnostic.Error(), "stage=prepare") || !strings.Contains(diagnostic.Error(), state.Attempts[0].ID) || strings.Contains(diagnostic.Error(), "never-publish") {
		t.Fatal("unsafe or missing preparation diagnostic", diagnostic)
	}
	// The normal failed checkpoint preserves this safe diagnostic across restart.
	agent, _ := h.store.LoadAgent(id)
	agent.Turn.Status, agent.Turn.Error = "failed", diagnostic.Error()
	if err := h.store.SaveAgent(agent); err != nil {
		t.Fatal(err)
	}
	agent, err = h.store.LoadAgent(id)
	if err != nil || agent.Turn.Error != diagnostic.Error() {
		t.Fatal(agent, err)
	}
}

func TestInputPreparationCancellationPreservesHandoffAndUnknownCommit(t *testing.T) {
	for _, mode := range []string{"handoff", "unknown", "closing_handoff", "closing_unknown"} {
		t.Run(mode, func(t *testing.T) {
			h, s := unifiedReaderFixture(t, 1)
			args, _ := json.Marshal(map[string]any{"stream_ref": roomStreamRef(s.storage.id)})
			if strings.HasSuffix(mode, "handoff") {
				_, _, release, err := s.readStream(h.ctx, "first-call", args)
				if release != nil {
					release()
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			cause := error(context.DeadlineExceeded)
			if strings.HasPrefix(mode, "closing_") {
				cause = ErrClosing
			}
			if strings.HasSuffix(mode, "unknown") {
				cause = errors.Join(cause, inputstream.ErrCommitUnknown)
			}
			s.service.materialAttachments = &materialAttachments{check: func(context.Context, ServiceInfo, attachmentReader, TurnRecord, []materialNotice, []*attachmentAccess) error {
				return cause
			}}
			_, _, release, err := s.readStream(h.ctx, "retry-call", args)
			if release != nil {
				release()
			}
			if !errors.Is(err, cause) {
				t.Fatal(err)
			}
			state, _ := s.storage.repository.State(s.execution)
			want := "reserved"
			if strings.HasSuffix(mode, "handoff") {
				want = "awaiting_confirmation"
			}
			if len(state.Attempts) != 1 || state.Attempts[0].Phase != want || !errors.Is(s.confirmationError(), inputstream.ErrBusy) || h.list(t).Members[0].ReadThrough != 0 {
				t.Fatal("unsafe page release", state, s.confirmationError())
			}
		})
	}
}

func TestInputPreparationCancellationReleasesSharedProtection(t *testing.T) {
	h, s, _, shared := sharedReaders(t)
	receiveSharedFixture(t, s, "timeout", "42")
	ref := sharedRef(t, s)
	s.service.materialAttachments = &materialAttachments{checkInbox: func(context.Context, ServiceInfo, attachmentReader, []materialNotice) error {
		return context.DeadlineExceeded
	}}
	args, _ := json.Marshal(map[string]any{"stream_ref": ref})
	_, _, release, err := s.readStream(h.ctx, "shared-timeout", args)
	if release != nil {
		release()
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	state, _ := s.storage.repository.State(s.execution)
	if len(state.Attempts) != 1 || state.Attempts[0].Phase != "failed_before_output" || s.confirmationError() != nil {
		t.Fatal(state, s.confirmationError())
	}
	if shared.view.Load().root.Pages[state.Attempts[0].ID].State != "aborted" {
		t.Fatal("shared body protection was not released")
	}
	grant, _ := shared.view.Load().grant(inputMember(s.storage.id))
	consumption, err := inputstream.LoadSharedConsumption(h.store.dir, inputMember(s.storage.id), shared.view.Load().root.Inbox, grant.ID)
	if err != nil || len(consumption.Through) != 0 || len(consumption.Proofs) != 0 {
		t.Fatal("failed preparation consumed shared input", consumption, err)
	}
}

func TestInputPreparationTerminalCheckJoinsTimedOutRead(t *testing.T) {
	h, p, svc, id := platformReaderFixture(t)
	receivePlatform(t, p, storedGitLab(id, "pending", "events", "7", "42", "saved text"))
	s := startPlatformReader(t, h, p, svc, 1)
	ref := streamFor(t, s, "saved text")
	entered, unblock := make(chan struct{}), make(chan struct{})
	resume := sync.OnceFunc(func() { close(unblock) })
	defer resume()
	svc.materialAttachments = &materialAttachments{checkInbox: func(context.Context, ServiceInfo, attachmentReader, []materialNotice) error {
		close(entered)
		<-unblock
		return context.DeadlineExceeded
	}}
	read := make(chan error, 1)
	go func() {
		args, _ := json.Marshal(map[string]any{"stream_ref": ref})
		_, _, release, err := s.readStream(h.ctx, "slow-read", args)
		if release != nil {
			release()
		}
		read <- err
	}()
	<-entered
	finished := make(chan error, 1)
	go func() { finished <- s.finishDelivery() }()
	// The closing flag proves Finish entered the actual operation join.
	for {
		h.store.mcpOperations.mu.Lock()
		closing := h.store.mcpOperations.turns[id].closing
		h.store.mcpOperations.mu.Unlock()
		if closing {
			break
		}
		select {
		case <-h.ctx.Done():
			t.Fatal(h.ctx.Err())
		case <-time.After(time.Millisecond):
		}
	}
	select {
	case err := <-finished:
		t.Fatal("terminal check preceded accepted preparation cleanup", err)
	default:
	}
	resume()
	if err := <-read; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	if err := <-finished; err != nil {
		t.Fatal("settled preparation left a false terminal failure", err)
	}
	pending, err := p.repository.PendingStream(s.execution, ref)
	if err != nil || len(pending) != 1 {
		t.Fatal("terminal check consumed input", pending, err)
	}
}
