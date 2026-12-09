package room

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type inputUpdate struct {
	Status  string `json:"status"`
	Through string `json:"through_seq,omitempty"`
	Stream  string `json:"stream_ref,omitempty"`
}

// This route borrows only the execution identity. It never acquires a formal
// read lease or reserves, delivers or confirms a page.
func (a *serverAccess) serveInputUpdates(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		accessError(w, 405, "method_not_allowed")
		return
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || !validAccessToken(token) {
		accessError(w, 401, "unauthorized")
		return
	}
	a.mu.Lock()
	b := a.inputBindings[sha256.Sum256([]byte(token))]
	if b != nil {
		b.active.Add(1)
	}
	a.mu.Unlock()
	if b == nil {
		accessError(w, 401, "unauthorized")
		return
	}
	defer b.active.Done()
	if b.SpaceContext != a.space || !b.unified {
		accessError(w, 403, "identity_mismatch")
		return
	}
	r, err := a.bindSpaceRequest(r, b.Subject)
	if err != nil {
		accessError(w, 403, "identity_mismatch")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), time.Second)
	defer cancel()
	// A context alone cannot interrupt net/http's Body.Read. Bound even a
	// stalled request body, and unblock it when this execution is revoked.
	controller := http.NewResponseController(w)
	deadline, _ := ctx.Deadline()
	_ = controller.SetReadDeadline(deadline)
	interrupted := make(chan struct{})
	stopRead := context.AfterFunc(ctx, func() {
		_ = controller.SetReadDeadline(time.Now())
		close(interrupted)
	})
	defer func() {
		if !stopRead() {
			<-interrupted
		}
		_ = controller.SetReadDeadline(time.Time{})
	}()
	stop := context.AfterFunc(b.ctx, cancel)
	defer stop()
	if b.executionContext != nil {
		stopExecution := context.AfterFunc(b.executionContext, cancel)
		defer stopExecution()
	}
	deny := func() {
		if b.ctx.Err() == nil && ctx.Err() == context.DeadlineExceeded {
			accessError(w, 503, "query_timeout")
		} else {
			accessError(w, 403, "identity_mismatch")
		}
	}
	if b.ctx.Err() != nil || b.checkUpdates(ctx) != nil {
		deny()
		return
	}
	var q struct {
		After string `json:"after_seq"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if dec.Decode(&q) != nil || dec.Decode(new(any)) != io.EOF {
		accessError(w, 400, "invalid_request")
		return
	}
	after, err := strconv.ParseUint(q.After, 10, 64)
	if err != nil || strconv.FormatUint(after, 10) != q.After {
		accessError(w, 400, "invalid_request")
		return
	}
	// Recheck authority before projecting the latest committed read position.
	if b.ctx.Err() != nil || b.checkUpdates(ctx) != nil {
		deny()
		return
	}
	state, err := b.storage.store.LoadRoom()
	if err != nil {
		writeAPIError(w, err)
		return
	}
	result, err := b.inputSession.inputUpdates(state, after)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	// Projection can race with member removal or Session replacement. Validate
	// again after it, without borrowing the formal input owner's read lease.
	if b.ctx.Err() != nil || b.checkUpdates(ctx) != nil {
		deny()
		return
	}
	if ctx.Err() != nil || b.ctx.Err() != nil {
		if b.ctx.Err() == nil && ctx.Err() == context.DeadlineExceeded {
			accessError(w, 503, "query_timeout")
		} else {
			accessError(w, 410, "execution_closed")
		}
		return
	}
	_ = writeJSON(w, result)
}

func (s *inputSession) inputUpdates(state RoomSnapshot, after uint64) (inputUpdate, error) {
	id := s.storage.id
	if state.RoomIdentity != id.RoomIdentity {
		return inputUpdate{}, ErrIdentity
	}
	var read uint64
	found := false
	for _, member := range state.Members {
		if member.AgentID == id.AgentID && member.MembershipID == id.MembershipID {
			read, found = member.ReadThrough, true
			break
		}
	}
	if !found {
		return inputUpdate{}, ErrIdentity
	}
	bound := max(s.startSeq, read, after, state.ClearedThrough)
	var through uint64
	// Messages are stored in sequence order. Scan only the unread suffix,
	// backwards, and stop at the latest eligible user update.
	for i := len(state.Messages) - 1; i >= 0; i-- {
		m := state.Messages[i]
		if m.Seq <= bound {
			break
		}
		if m.Author.Kind == "human" && m.Event == nil && m.Source == nil && roomDeliverable(m, id) {
			through = m.Seq
			break
		}
	}
	if through == 0 {
		return inputUpdate{Status: "unchanged"}, nil
	}
	return inputUpdate{Status: "updated", Through: strconv.FormatUint(through, 10), Stream: roomStreamRef(id)}, nil
}
