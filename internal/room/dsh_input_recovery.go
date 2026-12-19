package room

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/inputstream"
)

// Only a failed, single-call private text read can be reconstructed without
// the live bridge. Shared, Room and rich results need their native proofs.
func (p *platformInputStorage) recoverInputReceipt(_ context.Context) error {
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
	if len(state.Attempts) != 1 || len(state.Calls) != 1 || state.SharedIntent != nil || state.Closed || !validSessionGeneration(e.Generation) {
		return inputstream.ErrBusy
	}
	a := state.Attempts[0]
	binding, ok := state.Calls[a.Request.ID]
	if !ok || binding.Request != a.Request || binding.Stream != a.Stream || binding.Limit != a.Request.Limit ||
		a.Request.Stream != a.Stream || a.ID != inputstream.Ref("page_", state.Owner, e, a.Request.ID) ||
		a.Kind != "" || a.Shared != nil || a.Phase != "awaiting_confirmation" || !a.ReceiptRequired || a.Received || len(a.Entries) == 0 {
		return inputstream.ErrBusy
	}
	p.store.mu.Lock()
	agent, err := p.loadContinuationAgentLocked()
	p.store.mu.Unlock()
	if err != nil {
		return err
	}
	t := agent.Turn
	if t == nil || t.Status != "failed" || t.WorkID != v.WorkID || workExecution(t) != e || t.StopIntent != stopIntentNone || !strings.Contains(t.Error, "input result receipt confirmation failed: context canceled") {
		return inputstream.ErrBusy
	}
	blocked := fmt.Errorf("%w (turn=%d, page=%s, receipt canceled; saved delivery could not be verified)", inputstream.ErrBusy, e.Turn, a.ID)
	dir := filepath.Join(p.store.dir, "agents", p.id.MembershipID)
	generation := filepath.Join(dir, e.Generation)
	if err := checkSessionGenerationSettled(generation); err != nil {
		return fmt.Errorf("%w: %w", blocked, err)
	}
	result, err := p.repository.Result(e, a.ID)
	if err != nil {
		return err
	}
	var saved inputPageResult
	if json.Unmarshal(result, &saved) != nil || len(saved.Images) != 0 {
		return blocked
	}
	var diagnostic backendDiagnostic
	if readSnapshot(filepath.Join(dir, "dsh-turn.json"), &diagnostic, maxPrivateFileBytes) != nil || !strings.Contains(diagnostic.Error, "stage=result, page="+a.ID+", reason=canceled") {
		return blocked
	}
	history, ok := dsh.LastSingleToolResult(generation)
	if !ok || !matchesSavedInput(history, diagnostic, p.id, a, saved.Body) {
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
	if latest.Turn == nil || latest.Turn.Status != "failed" || latest.Turn.WorkID != v.WorkID || workExecution(latest.Turn) != e || latest.Turn.StopIntent != stopIntentNone {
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
	if err := p.engine().Consumption.Confirm(e, a.ID); err != nil {
		return p.result(err)
	}
	return p.repository.Barrier(e)
}

func matchesSavedTurn(text string, id MemberIdentity, turn uint64) bool {
	prompt, ok := strings.CutPrefix(text, "Member policy context (JSON):\n")
	line, _, found := strings.Cut(prompt, "\n")
	var policy policyContext
	return ok && found && json.Unmarshal([]byte(line), &policy) == nil && policy.MemberIdentity == id && policy.CurrentTurn == turn
}

func matchesSavedInput(h dsh.SavedToolResult, diagnostic backendDiagnostic, id MemberIdentity, a inputstream.ReadAttempt, body []byte) bool {
	if !matchesSavedTurn(h.Prompt, id, a.Execution.Turn) || h.Name != "mcp__teamx__inbox_read" {
		return false
	}
	q, err := inputstream.DecodeStreamRead([]byte(h.Arguments))
	if err != nil || q.Stream != a.Stream || q.Limit != a.Request.Limit {
		return false
	}
	expected, err := inputBodyDigest(body)
	if err != nil || !json.Valid([]byte(h.Text)) {
		return false
	}
	actual, err := inputBodyDigest([]byte(h.Text))
	if err != nil || expected != actual {
		return false
	}
	for _, tool := range diagnostic.Result.Tools {
		if tool.Status == "completed" && !tool.DetailsTruncated && tool.ID == h.CallID && tool.Title == h.Name && tool.Input == h.Arguments && tool.Output == h.Text {
			return true
		}
	}
	return false
}

// Require the precise shutdown diagnostic as well as the original member,
// turn and structured provider rejection in the closed DSH history.
func rejectedModelShutdown(dir string, id MemberIdentity, t *TurnRecord) string {
	const rpc = "ACP request failed (code -32603)"
	prefix := errBackendPaused.Error() + "\n" + errBackendDisabled.Error() + "\n" + dsh.ErrUncertain.Error() + "\n"
	request, closeErr, ok := strings.Cut(strings.TrimPrefix(t.Error, prefix), "\n")
	if !strings.HasPrefix(t.Error, prefix) || !ok || !(request == rpc || strings.HasPrefix(request, rpc+": ")) ||
		closeErr != dsh.ErrRecoveryUnsupported.Error()+": "+request {
		return ""
	}
	prompt, rejected := dsh.LastModelRejection(dir)
	if !rejected || !matchesSavedTurn(prompt, id, t.Number) {
		return ""
	}
	return closeErr
}
