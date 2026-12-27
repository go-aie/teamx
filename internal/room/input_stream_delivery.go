package room

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/go-aie/teamx/internal/inputstream"
	"github.com/go-aie/teamx/internal/platform/notification"
	"github.com/mark3labs/mcp-go/mcp"
)

type inputCallKey struct{}
type inputSessionKey struct{}

func (s *inputSession) readStream(ctx context.Context, call string, data []byte) (*mcp.CallToolResult, func(context.Context) error, func(), error) {
	q, err := inputstream.DecodeStreamRead(data)
	if err != nil {
		return nil, nil, nil, err
	}
	return s.readBoundStream(ctx, call, q, s.renderInputPage, roomTextPageBytes)
}

func (s *inputSession) readBoundStream(ctx context.Context, call string, q inputstream.StreamReadRequest, render inputPageRenderer, roomBytes int) (*mcp.CallToolResult, func(context.Context) error, func(), error) {
	if call == "" {
		return nil, nil, nil, ErrIdentity
	}
	release, err := s.acquire(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	if err = s.checkStreamAdmission(ctx, q.Stream); err != nil {
		return nil, nil, release, err
	}
	var request inputstream.ReadRequest
	err = s.coordinate(ctx, func(r inputstream.ExecutionStorage) error {
		var err error
		request, err = r.BindCall(s.execution, call, q.Stream, q.Limit)
		return err
	})
	var result *mcp.CallToolResult
	if err == nil {
		result, _, err = s.deliverInputPage(ctx, request, render, roomBytes)
	}
	if err != nil {
		// No handoff means there may be no pending receipt to stop a false
		// success. Preserve the reason even if another stream succeeds later.
		if roomBytes > 0 && q.Stream == roomStreamRef(s.storage.id) && (errors.Is(err, ErrCapacity) || errors.Is(err, inputstream.ErrCapacity) || errors.Is(err, errWorkContextCapacity)) {
			s.receiptMu.Lock()
			s.roomReadStop = err
			s.receiptMu.Unlock()
		}
		return nil, nil, release, err
	}
	// A socket/stdout flush only hands off output. Native consumption waits
	// for the framework's proof of the durable Session result.
	return result, func(context.Context) error { return nil }, release, nil
}

// Admission is a local prerequisite. Saved readable bodies never require a
// live token, remote request or enabled platform tool to enter formal delivery.
func (s *inputSession) checkStreamAdmission(ctx context.Context, stream string) error {
	if !s.storage.owns(ctx) {
		return s.storage.run(ctx, "check_stream_admission", func(ctx context.Context) error { return s.checkStreamAdmission(ctx, stream) })
	}

	if s.unified && stream == roomStreamRef(s.storage.id) {
		return nil
	}
	p := s.storage
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	locations, err := p.repository.PendingStream(s.execution, stream)
	if err != nil {
		return err
	}
	for _, l := range locations {
		if err := ctx.Err(); err != nil {
			return err
		}
		entry, err := p.store.businessInputLocked(p.id, 0, &l)
		if err != nil {
			return err
		}
		ad, err := p.store.inboxAdmissionLocked(entry)
		if err != nil {
			return err
		}
		if !ad.Verified {
			return errors.New("Saved input is temporarily unavailable; retry this stream later")
		}
		if ad.Decision == notification.AdmissionExcluded {
			if err = p.result(p.engine().Consumption.Skip(s.execution, l, "admission_excluded:"+ad.ReasonCode)); err != nil {
				return err
			}
		}
	}
	return nil
}

// receiveCall replays and settles the exact page before recording the separate
// framework receipt. A lost native/coordinator acknowledgment is retried here.
func (s *inputSession) receiveCall(ctx context.Context, call string) error {
	state, err := s.inputState(ctx)
	if err != nil {
		return err
	}
	binding, ok := state.Calls[call]
	if !ok {
		return inputstream.ErrExpired
	}
	// Binding happens before sizing. A rejected Call has no handed-off
	// page and must never create one while processing a receipt.
	i := slices.IndexFunc(state.Attempts, func(a inputstream.ReadAttempt) bool { return a.Request == binding.Request })
	if i < 0 {
		return inputstream.ErrExpired
	}
	attempt := state.Attempts[i]
	if attempt.Phase != "awaiting_confirmation" && attempt.Phase != "settled" {
		return inputstream.ErrBlocked
	}
	if attempt.Received {
		shared := s.storage.store.sharedHandle.Load()
		if attempt.Shared == nil || shared == nil || shared.view.Load().root.Pages[attempt.ID].State != "protected" {
			return nil
		}
	}
	if attempt.Kind == "shared" {
		if err := s.confirmShared(ctx, attempt); err != nil {
			return err
		}
		return s.coordinate(ctx, func(r inputstream.ExecutionStorage) error { return r.Receive(s.execution, call) })
	}
	release, err := s.acquire(ctx)
	if release != nil {
		defer release()
	}
	if err != nil {
		return err
	}
	_, confirm, err := s.readPage(ctx, binding.Request, s.renderInputPage)
	if err != nil {
		return err
	}
	if err = confirm(ctx); err != nil {
		return err
	}
	return s.coordinate(ctx, func(r inputstream.ExecutionStorage) error { return r.Receive(s.execution, call) })
}

func (s *inputSession) rememberDirectory(v any) {
	if d, ok := v.(inputstream.Directory); ok {
		s.knownMu.Lock()
		defer s.knownMu.Unlock()
		if s.known == nil {
			s.known = map[string]bool{}
		}
		for _, stream := range d.Streams {
			s.known[stream.Ref] = !strings.Contains(stream.Hint, "标签已截断")
		}
	}
}
