package codex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"

	"github.com/go-aie/teamx/agent"
)

// RunningInputVersion is the app-server protocol and rollout format
// verified for a restricted receive following turn/steer.
const RunningInputVersion = "0.179.0"

func SupportsRunningInput(version string) bool { return version == RunningInputVersion }

type RoomUpdate struct {
	Page    *agent.RoomPage
	Stream  string
	Through uint64
}

type CheckRoomUpdate func(context.Context) (*RoomUpdate, error)

// Exactly one attempt on this work turn. Use the normal packet loop for
// the reply: a synchronous RPC would swallow interleaved turn/completed
// or command-exit events. Neither a timeout nor EOF authorizes a retry.
type steering struct {
	check    CheckRoomUpdate
	pending  int
	update   *RoomUpdate
	workTurn string
}

func (s *server) checkUpdate(ctx context.Context, thread, turn string) error {
	st := &s.steer
	if st.check == nil {
		return nil
	}
	u, err := st.check(ctx)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, ErrMemberChannel) {
		return err
	}
	if err != nil || u == nil {
		// Best effort. The host still checks freshness before publication.
		return nil
	}
	st.check = nil
	st.update = u
	s.seq++
	st.pending = s.seq
	hint := fmt.Sprintf("Room stream %q has new user input through #%d. End this step privately now. The host will open a separate inbox_read step before work continues.", u.Stream, u.Through)
	return s.send(object{"id": s.seq, "method": "turn/steer", "params": object{"threadId": thread, "expectedTurnId": turn, "input": []object{{"type": "text", "text": hint}}}})
}

func (st *steering) response(m packet, turn string) error {
	if st.pending == 0 || string(m.ID) != strconv.Itoa(st.pending) {
		return errProof
	}
	st.pending = 0
	if m.Error != nil && m.Result == nil {
		st.update = nil
		return nil
	}
	var v struct{ TurnID string }
	if m.Error != nil || json.Unmarshal(m.Result, &v) != nil || v.TurnID != turn {
		return errProof
	}
	st.workTurn = turn
	return nil
}
