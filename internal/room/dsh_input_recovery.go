package room

import (
	"encoding/json"
	"fmt"
	"path/filepath"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/inputstream"
)

// Managed Rooms hold the current source bindings through the local commit.
type receiptAuthorization func(MemberIdentity, []InboxEntry) (release func(), err error)

func (v workContinuation) matchesFailedTurn(t *TurnRecord) bool {
	return t != nil && t.Status == "failed" && t.WorkID == v.WorkID &&
		workExecution(t) == v.CurrentExecution && t.StopIntent == stopIntentNone
}

func pendingPrivateCall(state inputstream.CoordinatorState) (inputstream.ReadAttempt, bool) {
	e := state.Execution
	if len(state.Attempts) != 1 || len(state.Calls) != 1 || state.SharedIntent != nil || state.Closed || !validSessionGeneration(e.Generation) {
		return inputstream.ReadAttempt{}, false
	}
	a := state.Attempts[0]
	binding, ok := state.Calls[a.Request.ID]
	if !ok || a.Execution != e || a.Request.Turn != e.Turn ||
		binding.Request != a.Request || binding.Stream != a.Stream || binding.Limit != a.Request.Limit ||
		a.Request.Stream != a.Stream || a.ID != inputstream.Ref("page_", state.Owner, e, a.Request.ID) ||
		a.Kind != "" || a.Shared != nil || a.Phase != "awaiting_confirmation" || !a.ReceiptRequired || a.Received || len(a.Entries) == 0 {
		return inputstream.ReadAttempt{}, false
	}
	return a, true
}

// A text digest cannot attest to the image blocks of a rich result.
func savedTextDigest(result []byte) (string, bool) {
	var saved inputPageResult
	if json.Unmarshal(result, &saved) != nil || len(saved.Images) != 0 {
		return "", false
	}
	digest, err := inputBodyDigest(saved.Body)
	return digest, err == nil
}

// Only a failed, single-call private text read can be reconstructed without
// the live bridge. Shared, Room and rich results need their native proofs.
func (p *platformInputStorage) recoverInputReceipt(authorize receiptAuthorization) error {
	p.store.mu.Lock()
	v, err := p.loadContinuationLocked()
	if err != nil || v.Closure != nil {
		p.store.mu.Unlock()
		return err
	}
	state, exists, err := p.continuationInputStateLocked(v)
	p.store.mu.Unlock()
	if err != nil || !exists {
		return err
	}
	e := v.CurrentExecution
	if err := p.repository.Barrier(e); err != inputstream.ErrBusy {
		return err
	}
	a, ok := pendingPrivateCall(state)
	if !ok {
		return inputstream.ErrBusy
	}
	p.store.mu.Lock()
	snapshot, err := p.loadContinuationAgentLocked()
	p.store.mu.Unlock()
	if err != nil {
		return err
	}
	t := snapshot.Turn
	if !v.matchesFailedTurn(t) {
		return inputstream.ErrBusy
	}
	blocked := fmt.Errorf("%w (turn=%d, page=%s, saved delivery could not be verified)", inputstream.ErrBusy, e.Turn, a.ID)
	dir := filepath.Join(p.store.dir, "agents", p.id.MembershipID)
	generation := filepath.Join(dir, e.Generation)
	factory := savedFactory(generation)
	checker, ok := factory.(agent.InputReceiptChecker)
	if !ok {
		return inputstream.ErrBusy
	}
	if err := checkGenerationExit(generation, factory); err != nil {
		return fmt.Errorf("%w: %w", blocked, err)
	}
	result, err := p.repository.Result(e, a.ID)
	if err != nil {
		return fmt.Errorf("%w: %w", blocked, err)
	}
	digest, ok := savedTextDigest(result)
	if !ok {
		return blocked
	}
	turn := agent.FailedTurn{MemberIdentity: p.id, StateDir: generation, Turn: e.Turn, Failure: t.Error}
	page := agent.InputReceiptCheck{Page: a.ID, Stream: a.Stream, Limit: a.Request.Limit, BodySHA256: digest}
	if !checker.CheckInputReceipt(turn, page, func() (agent.ToolDiagnostic, bool) {
		return savedToolDiagnostic(dir)
	}) {
		return blocked
	}

	// The input owner serializes pages. Recheck mutable lifecycle and action
	// facts under the store lock after reading the bounded history outside it.
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	if err := p.checkLocked(); err != nil {
		return err
	}
	current, err := p.loadContinuationLocked()
	if err != nil {
		return err
	}
	if current.WorkID != v.WorkID || current.Revision != v.Revision || current.CurrentExecution != e || current.Closure != nil {
		return ErrConflict
	}
	latest, err := p.loadContinuationAgentLocked()
	if err != nil {
		return err
	}
	if !current.matchesFailedTurn(latest.Turn) || latest.Turn.Error != t.Error {
		return ErrConflict
	}
	control, err := p.store.loadSchedulingLocked(p.id)
	if err != nil {
		return err
	}
	if !control.Enabled || control.UserStop != nil && (control.UserStop.WorkID == v.WorkID || control.UserStop.Turn == e.Turn) {
		return blocked
	}
	if err := p.store.checkRecoveryBusinessLocked(p.id); err != nil {
		return err
	}
	if err := p.captureContinuationEvidenceLocked(&current); err != nil {
		return err
	}
	entries, err := p.admittedEntriesLocked(a)
	if err != nil {
		return fmt.Errorf("%w: %w", blocked, err)
	}
	if authorize != nil {
		release, err := authorize(p.id, entries)
		if err != nil {
			return fmt.Errorf("%w: %w", blocked, err)
		}
		defer release()
	}
	if err := p.engine().Consumption.Confirm(e, a.ID); err != nil {
		return p.result(err)
	}
	return p.repository.Barrier(e)
}
