package dsh

import (
	"encoding/json"
	"errors"
	"strings"

	"github.com/go-aie/teamx/agent"
	"github.com/go-aie/teamx/internal/agent/dsh"
	"github.com/go-aie/teamx/internal/inputstream"
)

// Keep historical diagnostic text so persisted error recognition remains valid.
var ErrNoSession = errors.New("DSH did not open a session")
var ErrMemberPaused = errors.New("DSH member paused; inspect backend failure before continuing")
var ErrBackendDisabled = errors.New("DSH backend disabled; replacement execution is forbidden")

const receiptCancellation = "input result receipt confirmation failed: context canceled"

func matchesTurn(text string, turn agent.FailedTurn) bool {
	prompt, ok := strings.CutPrefix(text, "Member policy context (JSON):\n")
	line, _, found := strings.Cut(prompt, "\n")
	var policy struct {
		agent.MemberIdentity
		CurrentTurn uint64 `json:"current_turn"`
	}
	return ok && found && json.Unmarshal([]byte(line), &policy) == nil &&
		policy.MemberIdentity == turn.MemberIdentity && policy.CurrentTurn == turn.Turn
}

// The bridge's call ID and DSH's tool ID are independent. The cancellation
// names the host page, and the diagnostic must also identify the exact native
// call that produced the final, complete result in this generation.
func (factory) CheckInputReceipt(turn agent.FailedTurn, page agent.InputReceiptCheck, load func() (agent.ToolDiagnostic, bool)) bool {
	if load == nil || !strings.Contains(turn.Failure, receiptCancellation) {
		return false
	}
	d, ok := load()
	if !ok || d.Turn != 0 && d.Turn != turn.Turn ||
		!strings.Contains(d.Error, "input read failed (stage=result, page="+page.Page+", reason=canceled)") {
		return false
	}
	h, ok := dsh.LastSingleToolResult(turn.StateDir)
	if !ok || !matchesTurn(h.Prompt, turn) || h.Name != "mcp__teamx__inbox_read" {
		return false
	}
	q, err := inputstream.DecodeStreamRead([]byte(h.Arguments))
	if err != nil || q.Stream != page.Stream || q.Limit != page.Limit || !json.Valid([]byte(h.Text)) {
		return false
	}
	actual, err := inputstream.BodyDigest([]byte(h.Text))
	if err != nil || actual != page.BodySHA256 {
		return false
	}
	for _, tool := range d.Tools {
		if tool.Status == "completed" && !tool.DetailsTruncated && tool.ID == h.CallID && tool.Title == h.Name && tool.Input == h.Arguments && tool.Output == h.Text {
			return true
		}
	}
	return false
}

// Require the precise shutdown diagnostic as well as the original member,
// turn and structured provider rejection in the closed DSH history.
func (factory) RejectedModelShutdown(turn agent.FailedTurn) string {
	const rpc = "ACP request failed (code -32603)"
	prefix := errors.Join(ErrMemberPaused, ErrBackendDisabled, dsh.ErrUncertain).Error() + "\n"
	rest, ok := strings.CutPrefix(turn.Failure, prefix)
	if !ok {
		return ""
	}
	request, closeErr, ok := strings.Cut(rest, "\n")
	if !ok || !(request == rpc || strings.HasPrefix(request, rpc+": ")) ||
		closeErr != dsh.ErrRecoveryUnsupported.Error()+": "+request {
		return ""
	}
	prompt, rejected := dsh.LastModelRejection(turn.StateDir)
	if !rejected || !matchesTurn(prompt, turn) {
		return ""
	}
	return closeErr
}
